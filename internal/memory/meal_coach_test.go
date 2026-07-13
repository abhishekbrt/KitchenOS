package memory

import (
	"context"
	"strings"
	"testing"
	"time"

	"kitchenos/internal/profile"
)

func TestMealRecordCreatesConfirmablePantryDeduction(t *testing.T) {
	store := testStore(t)
	now := time.Date(2026, 7, 13, 12, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }
	ctx := context.Background()
	if err := store.applyOperations(ctx, "user-1", "inventory", []Operation{{Name: OpUpsertPantryItem, Value: "paneer", Quantity: "500 g", Evidence: "command"}}); err != nil {
		t.Fatal(err)
	}
	meal := Operation{Name: OpAddRecentMeal, Value: "paneer bhurji", Evidence: "I ate paneer bhurji", Servings: 1, CaloriesKcal: 520, ProteinGrams: 31, EstimateNotes: "one serving", Deductions: []profile.PantryDeduction{{Name: "paneer", Quantity: "150 g"}}}
	if err := store.applyOperations(ctx, "user-1", "meal", []Operation{meal}); err != nil {
		t.Fatal(err)
	}
	before, err := store.loadSnapshot(ctx, "user-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(before.WhatIAteRecently) != 1 || before.WhatIAteRecently[0].CaloriesKcal != 520 || before.PendingPantry == nil {
		t.Fatalf("meal state = %#v", before)
	}
	handled, reply, err := NewCommands(store, nil).Handle(ctx, "user-1", "confirm", "yes")
	if err != nil || !handled || !strings.Contains(reply, "350 g") {
		t.Fatalf("handled=%v reply=%q err=%v", handled, reply, err)
	}
	after, err := store.loadSnapshot(ctx, "user-1")
	if err != nil {
		t.Fatal(err)
	}
	if after.PendingPantry != nil || len(after.WhatIAteRecently) != 1 || after.WhatIHave[0].Quantity != "350 g" {
		t.Fatalf("confirmed state = %#v", after)
	}
	handled, _, err = NewCommands(store, nil).Handle(ctx, "user-1", "duplicate", "yes")
	if err != nil || handled {
		t.Fatalf("duplicate handled=%v err=%v", handled, err)
	}
}

func TestRejectPantryDeductionKeepsMeal(t *testing.T) {
	store := testStore(t)
	ctx := context.Background()
	meal := Operation{Name: OpAddRecentMeal, Value: "poha", Evidence: "I ate poha", CaloriesKcal: 300, ProteinGrams: 8, Deductions: []profile.PantryDeduction{{Name: "poha", Quantity: "100 g"}}}
	if err := store.applyOperations(ctx, "user-1", "meal", []Operation{meal}); err != nil {
		t.Fatal(err)
	}
	handled, _, err := NewCommands(store, nil).Handle(ctx, "user-1", "reject", "no")
	if err != nil || !handled {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	p, err := store.loadSnapshot(ctx, "user-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.WhatIAteRecently) != 1 || p.PendingPantry != nil {
		t.Fatalf("state = %#v", p)
	}
}

func TestPantryConfirmationRejectsChangedInventory(t *testing.T) {
	store := testStore(t)
	ctx := context.Background()
	if err := store.applyOperations(ctx, "user-1", "inventory", []Operation{{Name: OpUpsertPantryItem, Value: "paneer", Quantity: "500 g", Evidence: "command"}}); err != nil {
		t.Fatal(err)
	}
	meal := Operation{Name: OpAddRecentMeal, Value: "paneer bhurji", Evidence: "I ate paneer bhurji", Deductions: []profile.PantryDeduction{{Name: "paneer", Quantity: "150 g"}}}
	if err := store.applyOperations(ctx, "user-1", "meal", []Operation{meal}); err != nil {
		t.Fatal(err)
	}
	if err := store.applyOperations(ctx, "user-1", "shopping", []Operation{{Name: OpUpsertPantryItem, Value: "paneer", Quantity: "600 g", Evidence: "command"}}); err != nil {
		t.Fatal(err)
	}
	handled, reply, err := NewCommands(store, nil).Handle(ctx, "user-1", "confirm", "yes")
	if err != nil || !handled || !strings.Contains(reply, "changed since estimate") {
		t.Fatalf("handled=%v reply=%q err=%v", handled, reply, err)
	}
	p, err := store.loadSnapshot(ctx, "user-1")
	if err != nil {
		t.Fatal(err)
	}
	if p.WhatIHave[0].Quantity != "600 g" {
		t.Fatalf("quantity = %q", p.WhatIHave[0].Quantity)
	}
}

func TestNutritionSummaryUsesLoggedEstimates(t *testing.T) {
	now := time.Date(2026, 7, 13, 12, 0, 0, 0, time.UTC)
	got := nutritionSummary([]profile.RecentMeal{{At: now.Add(-time.Hour), CaloriesKcal: 500, ProteinGrams: 30}, {At: now.Add(-48 * time.Hour), CaloriesKcal: 700, ProteinGrams: 40}}, now)
	if !strings.Contains(got, "1 meals, 500 kcal, 30.0 g protein") || !strings.Contains(got, "2 meals, 1200 kcal, 70.0 g protein") {
		t.Fatalf("summary = %q", got)
	}
}
