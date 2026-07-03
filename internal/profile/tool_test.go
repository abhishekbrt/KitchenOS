package profile

import (
	"context"
	"strings"
	"testing"
	"time"

	"kitchenos/internal/agent"
)

func TestUpdateToolExecuteAddsAndRemovesFacts(t *testing.T) {
	now := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	store := newFileStoreWithClock(t.TempDir(), func() time.Time { return now })
	if err := store.Update(context.Background(), "user-1", func(profile *Profile) error {
		profile.WhatIHave = IngredientList{{Name: "eggs", Quantity: "6"}}
		profile.WhatICantEat = []string{"dairy"}
		return nil
	}); err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	tool := NewUpdateTool(store)

	result, err := tool.Execute(context.Background(), agent.ToolRequest{
		SessionID: "user-1",
		Call: agent.ToolCall{
			ID:   "call-1",
			Name: UpdateToolName,
			Arguments: map[string]any{
				"preferred_name":                  "Asha",
				"household":                       "family of four",
				"add_dietary_preferences":         []any{"vegetarian"},
				"add_what_i_have":                 []any{map[string]any{"name": "rice", "quantity": "2 kg"}},
				"set_what_i_have":                 []any{map[string]any{"name": "rice", "quantity": "1.5 kg"}},
				"remove_what_i_have":              []any{"eggs"},
				"add_what_i_cant_eat":             []any{"peanuts"},
				"remove_what_i_cant_eat":          []any{"dairy"},
				"add_what_i_ate_recently":         []any{"pasta"},
				"remove_what_i_ate_recently":      []any{"old meal"},
				"cooking_time_preference":         "30 minutes",
				"cooking_skill_level":             "beginner",
				"add_kitchen_equipment":           []any{"pressure cooker"},
				"completed_onboarding_fields":     []any{"preferred_name", "household", "dietary_preferences", "what_i_have", "what_i_cant_eat", "cooking_time_preference", "cooking_skill_level", "kitchen_equipment"},
				"last_prompted_onboarding_fields": []any{"preferred_name", "household"},
			},
		},
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if result.CallID != "call-1" {
		t.Fatalf("CallID = %q, want call-1", result.CallID)
	}
	if !strings.Contains(result.Content, "What I have: rice (1.5 kg)") {
		t.Fatalf("result content = %q, want rice", result.Content)
	}
	if strings.Contains(result.Content, "Pantry accounting") {
		t.Fatalf("result content = %q, want saved facts without trusted guidance", result.Content)
	}

	profile, err := store.Load(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if profile.PreferredName != "Asha" {
		t.Fatalf("PreferredName = %q, want Asha", profile.PreferredName)
	}
	if profile.Household != "family of four" {
		t.Fatalf("Household = %q, want family of four", profile.Household)
	}
	assertStrings(t, profile.DietaryPreferences, []string{"vegetarian"})
	assertIngredients(t, profile.WhatIHave, IngredientList{{Name: "rice", Quantity: "1.5 kg"}})
	assertStrings(t, profile.WhatICantEat, []string{"peanuts"})
	if len(profile.WhatIAteRecently) != 1 || profile.WhatIAteRecently[0].Text != "pasta" {
		t.Fatalf("recent meals = %#v, want pasta", profile.WhatIAteRecently)
	}
	if profile.CookingTimePreference != "30 minutes" {
		t.Fatalf("CookingTimePreference = %q, want 30 minutes", profile.CookingTimePreference)
	}
	if profile.CookingSkillLevel != "beginner" {
		t.Fatalf("CookingSkillLevel = %q, want beginner", profile.CookingSkillLevel)
	}
	assertStrings(t, profile.KitchenEquipment, []string{"pressure cooker"})
	assertStrings(t, profile.Onboarding.LastPrompted, []string{"preferred_name", "household"})
	if profile.Onboarding.CompletedAt.IsZero() {
		t.Fatal("CompletedAt is zero, want onboarding complete")
	}
}

func TestUpdateToolExecuteSetsTrackedIngredientQuantity(t *testing.T) {
	store := newFileStoreWithClock(t.TempDir(), func() time.Time {
		return time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	})
	if err := store.Save(context.Background(), "user-1", Profile{
		WhatIHave: IngredientList{
			{Name: "tomato", Quantity: "1 kg"},
			{Name: "potato", Quantity: "2 kg"},
		},
	}); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	_, err := NewUpdateTool(store).Execute(context.Background(), agent.ToolRequest{
		SessionID: "user-1",
		Call: agent.ToolCall{
			ID:   "call-1",
			Name: UpdateToolName,
			Arguments: map[string]any{
				"set_what_i_have":             []any{map[string]any{"name": "tomato", "quantity": "750 g"}},
				"add_what_i_ate_recently":     []any{"tomato potato curry"},
				"completed_onboarding_fields": []any{"what_i_have"},
			},
		},
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	profile, err := store.Load(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	assertIngredients(t, profile.WhatIHave, IngredientList{
		{Name: "potato", Quantity: "2 kg"},
		{Name: "tomato", Quantity: "750 g"},
	})
	if len(profile.WhatIAteRecently) != 1 || profile.WhatIAteRecently[0].Text != "tomato potato curry" {
		t.Fatalf("recent meals = %#v, want cooked meal", profile.WhatIAteRecently)
	}
}

func TestUpdateToolExecuteSkipsOnboardingFields(t *testing.T) {
	store := newFileStoreWithClock(t.TempDir(), func() time.Time {
		return time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	})
	tool := NewUpdateTool(store)

	_, err := tool.Execute(context.Background(), agent.ToolRequest{
		SessionID: "user-1",
		Call: agent.ToolCall{
			ID:   "call-1",
			Name: UpdateToolName,
			Arguments: map[string]any{
				"skipped_onboarding_fields": []any{"preferred_name", "household"},
			},
		},
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	profile, err := store.Load(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	assertStrings(t, profile.Onboarding.SkippedFields, []string{"preferred_name", "household"})
	next := NextOnboardingFields(profile, OnboardingBatchSize)
	assertStrings(t, next, []string{"dietary_preferences", "what_i_cant_eat"})
}

func TestUpdateToolExecuteRequiresSessionID(t *testing.T) {
	tool := NewUpdateTool(newFileStoreWithClock(t.TempDir(), time.Now))

	_, err := tool.Execute(context.Background(), agent.ToolRequest{
		Call: agent.ToolCall{Name: UpdateToolName},
	})
	if err == nil {
		t.Fatal("Execute() error = nil, want error")
	}
}

func TestUpdateToolSpec(t *testing.T) {
	spec := NewUpdateTool(newFileStoreWithClock(t.TempDir(), time.Now)).Spec()
	if spec.Name != UpdateToolName {
		t.Fatalf("Name = %q, want %q", spec.Name, UpdateToolName)
	}
	if spec.Description == "" || spec.Parameters == nil {
		t.Fatalf("Spec() = %#v, want description and parameters", spec)
	}
}
