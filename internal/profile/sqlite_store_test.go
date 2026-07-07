package profile

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kitchenos/internal/agent"
)

func TestSQLiteStoreUpdateNormalizesAndRoundTrips(t *testing.T) {
	now := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	store := newTestSQLiteStore(t, now)

	err := store.Update(context.Background(), "whatsapp:919876543210", func(profile *Profile) error {
		profile.Household = " family of four "
		profile.DietaryPreferences = []string{" vegetarian ", "Vegetarian"}
		profile.FoodPreferences = []string{" spicy food ", "Spicy Food"}
		profile.Goals = []string{" lose weight "}
		profile.WhatIHave = IngredientList{
			{Name: " Paneer ", Quantity: "500 g"},
			{Name: "rice", Quantity: "2 kg"},
		}
		profile.WhatICantEat = []string{" mushrooms "}
		profile.WhatIAteRecently = []RecentMeal{{Text: " dal tadka ", At: now.Add(-24 * time.Hour)}}
		profile.CookingTimePreference = " 30 minutes "
		profile.CookingSkillLevel = " beginner "
		profile.KitchenEquipment = []string{" pressure cooker "}
		profile.HealthProfileConsent = true
		profile.HealthHeight = " 172 cm "
		profile.HealthWeight = " 78 kg "
		profile.HealthAge = " 32 "
		profile.HealthGender = " male "
		profile.HealthActivityLevel = " lightly active "
		return nil
	})
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}

	profile, err := store.Load(context.Background(), "whatsapp:919876543210")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if profile.SessionIDHash == "" || strings.Contains(profile.SessionIDHash, "919876543210") {
		t.Fatalf("SessionIDHash = %q, want hash without raw phone", profile.SessionIDHash)
	}
	if profile.Household != "family of four" {
		t.Fatalf("Household = %q, want family of four", profile.Household)
	}
	assertStrings(t, profile.DietaryPreferences, []string{"vegetarian"})
	assertStrings(t, profile.FoodPreferences, []string{"spicy food"})
	assertStrings(t, profile.Goals, []string{"lose weight"})
	assertIngredients(t, profile.WhatIHave, IngredientList{
		{Name: "paneer", Quantity: "500 g"},
		{Name: "rice", Quantity: "2 kg"},
	})
	assertStrings(t, profile.WhatICantEat, []string{"mushrooms"})
	if len(profile.WhatIAteRecently) != 1 || profile.WhatIAteRecently[0].Text != "dal tadka" {
		t.Fatalf("recent meals = %#v, want dal tadka", profile.WhatIAteRecently)
	}
	assertStrings(t, profile.KitchenEquipment, []string{"pressure cooker"})
	if !profile.HealthProfileConsent {
		t.Fatal("HealthProfileConsent = false, want true")
	}
	if profile.HealthHeight != "172 cm" || profile.HealthWeight != "78 kg" || profile.HealthAge != "32" || profile.HealthGender != "male" || profile.HealthActivityLevel != "lightly active" {
		t.Fatalf("health profile = height %q weight %q age %q gender %q activity %q", profile.HealthHeight, profile.HealthWeight, profile.HealthAge, profile.HealthGender, profile.HealthActivityLevel)
	}

	var userCount, memoryCount, ingredientCount, mealCount int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&userCount); err != nil {
		t.Fatalf("count users: %v", err)
	}
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM user_memories`).Scan(&memoryCount); err != nil {
		t.Fatalf("count memories: %v", err)
	}
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM ingredients`).Scan(&ingredientCount); err != nil {
		t.Fatalf("count ingredients: %v", err)
	}
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM cooked_meals`).Scan(&mealCount); err != nil {
		t.Fatalf("count meals: %v", err)
	}
	if userCount != 1 || memoryCount == 0 || ingredientCount != 2 || mealCount != 1 {
		t.Fatalf("row counts users=%d memories=%d ingredients=%d meals=%d", userCount, memoryCount, ingredientCount, mealCount)
	}

	var healthCount int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM user_memories WHERE category LIKE 'health_%'`).Scan(&healthCount); err != nil {
		t.Fatalf("count health memories: %v", err)
	}
	if healthCount != 6 {
		t.Fatalf("health memories = %d, want 6", healthCount)
	}
}

func TestSQLiteMigrationUsesLeanV1Schema(t *testing.T) {
	store := newTestSQLiteStore(t, time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC))

	tests := []struct {
		table string
		want  []string
	}{
		{table: "users", want: []string{"id", "session_id_hash", "created_at"}},
		{table: "user_memories", want: []string{"id", "user_id", "category", "value", "created_at"}},
		{table: "ingredients", want: []string{"id", "user_id", "name", "quantity_text", "updated_at"}},
		{table: "cooked_meals", want: []string{"id", "user_id", "meal_name", "cooked_at"}},
		{table: "chat_messages", want: []string{"id", "user_id", "role", "content", "created_at"}},
	}
	for _, tt := range tests {
		t.Run(tt.table, func(t *testing.T) {
			got := sqliteColumns(t, store, tt.table)
			assertStrings(t, got, tt.want)
		})
	}
}

func TestSQLiteStoreLoadMissingCreatesUser(t *testing.T) {
	now := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	store := newTestSQLiteStore(t, now)

	profile, err := store.Load(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if profile.CreatedAt != now || profile.UpdatedAt != now {
		t.Fatalf("timestamps = %s/%s, want %s", profile.CreatedAt, profile.UpdatedAt, now)
	}
	var count int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM users WHERE session_id_hash = ?`, hashSessionID("user-1")).Scan(&count); err != nil {
		t.Fatalf("count user: %v", err)
	}
	if count != 1 {
		t.Fatalf("users = %d, want 1", count)
	}
}

func TestSQLiteSessionStorePersistsBoundedHistory(t *testing.T) {
	now := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	store := newTestSQLiteStore(t, now)
	sessions := NewSQLiteSessionStore(store, 3)

	err := sessions.Save(context.Background(), "user-1", []agent.Message{
		{Role: agent.RoleSystem, Content: "system"},
		{Role: agent.RoleUser, Content: "one"},
		{Role: agent.RoleAssistant, Content: "two"},
		{Role: agent.RoleUser, Content: "three"},
		{Role: agent.RoleAssistant, Content: "four"},
		{Role: agent.RoleTool, Content: "tool"},
	})
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	messages, err := sessions.Load(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	want := []agent.Message{
		{Role: agent.RoleAssistant, Content: "two"},
		{Role: agent.RoleUser, Content: "three"},
		{Role: agent.RoleAssistant, Content: "four"},
	}
	if len(messages) != len(want) {
		t.Fatalf("messages = %#v, want %#v", messages, want)
	}
	for i := range want {
		if messages[i].Role != want[i].Role || messages[i].Content != want[i].Content {
			t.Fatalf("messages[%d] = %#v, want %#v", i, messages[i], want[i])
		}
	}
}

func newTestSQLiteStore(t *testing.T, now time.Time) *SQLiteStore {
	t.Helper()
	store, err := newSQLiteStoreWithClock(filepath.Join(t.TempDir(), "kitchenos.db"), func() time.Time { return now })
	if err != nil {
		t.Fatalf("newSQLiteStoreWithClock() error = %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
	})
	return store
}

func sqliteColumns(t *testing.T, store *SQLiteStore, table string) []string {
	t.Helper()
	rows, err := store.db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		t.Fatalf("table_info(%s): %v", table, err)
	}
	defer rows.Close()

	var columns []string
	for rows.Next() {
		var (
			cid        int
			name       string
			columnType string
			notNull    int
			defaultVal any
			pk         int
		)
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultVal, &pk); err != nil {
			t.Fatalf("scan table_info(%s): %v", table, err)
		}
		columns = append(columns, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate table_info(%s): %v", table, err)
	}
	return columns
}
