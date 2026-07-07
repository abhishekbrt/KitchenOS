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
	store := newTestSQLiteStore(t, now)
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
				"household":                  "family of four",
				"add_dietary_preferences":    []any{"vegetarian"},
				"add_food_preferences":       []any{"spicy food"},
				"add_goals":                  []any{"lose weight"},
				"add_what_i_have":            []any{map[string]any{"name": "rice", "quantity": "2 kg"}},
				"set_what_i_have":            []any{map[string]any{"name": "rice", "quantity": "1.5 kg"}},
				"remove_what_i_have":         []any{"eggs"},
				"add_what_i_cant_eat":        []any{"peanuts"},
				"remove_what_i_cant_eat":     []any{"dairy"},
				"add_what_i_ate_recently":    []any{"pasta"},
				"remove_what_i_ate_recently": []any{"old meal"},
				"cooking_time_preference":    "30 minutes",
				"cooking_skill_level":        "beginner",
				"add_kitchen_equipment":      []any{"pressure cooker"},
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
	if profile.Household != "family of four" {
		t.Fatalf("Household = %q, want family of four", profile.Household)
	}
	assertStrings(t, profile.DietaryPreferences, []string{"vegetarian"})
	assertStrings(t, profile.FoodPreferences, []string{"spicy food"})
	assertStrings(t, profile.Goals, []string{"lose weight"})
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
}

func TestUpdateToolExecuteSetsTrackedIngredientQuantity(t *testing.T) {
	store := newTestSQLiteStore(t, time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC))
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
				"set_what_i_have":         []any{map[string]any{"name": "tomato", "quantity": "750 g"}},
				"add_what_i_ate_recently": []any{"tomato potato curry"},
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

func TestUpdateToolBlocksHealthFactsWithoutConsent(t *testing.T) {
	store := newTestSQLiteStore(t, time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC))

	result, err := NewUpdateTool(store).Execute(context.Background(), agent.ToolRequest{
		SessionID: "user-1",
		Call: agent.ToolCall{
			ID:   "call-1",
			Name: UpdateToolName,
			Arguments: map[string]any{
				"health_height": "172 cm",
				"health_weight": "78 kg",
			},
		},
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if !strings.Contains(result.Content, "Health profile facts were not saved") {
		t.Fatalf("result content = %q, want blocked health save message", result.Content)
	}

	profile, err := store.Load(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if profile.HealthProfileConsent || profile.HealthHeight != "" || profile.HealthWeight != "" {
		t.Fatalf("health profile saved without consent: %#v", profile)
	}
}

func TestUpdateToolGrantsHealthConsentAndSavesFacts(t *testing.T) {
	store := newTestSQLiteStore(t, time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC))

	result, err := NewUpdateTool(store).Execute(context.Background(), agent.ToolRequest{
		SessionID: "user-1",
		Call: agent.ToolCall{
			ID:   "call-1",
			Name: UpdateToolName,
			Arguments: map[string]any{
				"grant_health_profile_consent": true,
				"health_height":                " 172 cm ",
				"health_weight":                " 78 kg ",
				"health_age":                   " 32 ",
				"health_gender":                " male ",
				"health_activity_level":        " lightly active ",
			},
		},
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if !strings.Contains(result.Content, "Health profile consent: granted") || !strings.Contains(result.Content, "height 172 cm") {
		t.Fatalf("result content = %q, want saved health profile summary", result.Content)
	}

	profile, err := store.Load(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !profile.HealthProfileConsent {
		t.Fatal("HealthProfileConsent = false, want true")
	}
	if profile.HealthHeight != "172 cm" || profile.HealthWeight != "78 kg" || profile.HealthAge != "32" || profile.HealthGender != "male" || profile.HealthActivityLevel != "lightly active" {
		t.Fatalf("health profile = height %q weight %q age %q gender %q activity %q", profile.HealthHeight, profile.HealthWeight, profile.HealthAge, profile.HealthGender, profile.HealthActivityLevel)
	}
}

func TestUpdateToolClearsHealthFieldsAfterConsent(t *testing.T) {
	store := newTestSQLiteStore(t, time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC))
	if err := store.Save(context.Background(), "user-1", Profile{
		HealthProfileConsent: true,
		HealthHeight:         "172 cm",
		HealthWeight:         "78 kg",
		HealthAge:            "32",
		HealthGender:         "male",
	}); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	_, err := NewUpdateTool(store).Execute(context.Background(), agent.ToolRequest{
		SessionID: "user-1",
		Call: agent.ToolCall{
			ID:   "call-1",
			Name: UpdateToolName,
			Arguments: map[string]any{
				"clear_health_weight":   true,
				"health_activity_level": "moderately active",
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
	if !profile.HealthProfileConsent || profile.HealthWeight != "" || profile.HealthActivityLevel != "moderately active" {
		t.Fatalf("health profile after clear/update = %#v", profile)
	}

	_, err = NewUpdateTool(store).Execute(context.Background(), agent.ToolRequest{
		SessionID: "user-1",
		Call: agent.ToolCall{
			ID:   "call-2",
			Name: UpdateToolName,
			Arguments: map[string]any{
				"clear_health_profile": true,
			},
		},
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	profile, err = store.Load(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !profile.HealthProfileConsent || profile.HealthHeight != "" || profile.HealthAge != "" || profile.HealthGender != "" || profile.HealthActivityLevel != "" {
		t.Fatalf("health profile was not cleared while keeping consent: %#v", profile)
	}
}

func TestUpdateToolRevokesHealthConsentAndClearsFacts(t *testing.T) {
	store := newTestSQLiteStore(t, time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC))
	if err := store.Save(context.Background(), "user-1", Profile{
		HealthProfileConsent: true,
		HealthHeight:         "172 cm",
		HealthWeight:         "78 kg",
		HealthAge:            "32",
		HealthGender:         "male",
		HealthActivityLevel:  "lightly active",
	}); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	result, err := NewUpdateTool(store).Execute(context.Background(), agent.ToolRequest{
		SessionID: "user-1",
		Call: agent.ToolCall{
			ID:   "call-1",
			Name: UpdateToolName,
			Arguments: map[string]any{
				"revoke_health_profile_consent": true,
			},
		},
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if strings.Contains(result.Content, "Health profile consent: granted") {
		t.Fatalf("result content = %q, want revoked health consent omitted", result.Content)
	}

	profile, err := store.Load(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if profile.HealthProfileConsent || profile.HealthHeight != "" || profile.HealthWeight != "" || profile.HealthAge != "" || profile.HealthGender != "" || profile.HealthActivityLevel != "" {
		t.Fatalf("health profile was not revoked and cleared: %#v", profile)
	}
}

func TestUpdateToolExecuteRequiresSessionID(t *testing.T) {
	tool := NewUpdateTool(newTestSQLiteStore(t, time.Now()))

	_, err := tool.Execute(context.Background(), agent.ToolRequest{
		Call: agent.ToolCall{Name: UpdateToolName},
	})
	if err == nil {
		t.Fatal("Execute() error = nil, want error")
	}
}

func TestUpdateToolSpec(t *testing.T) {
	spec := NewUpdateTool(newTestSQLiteStore(t, time.Now())).Spec()
	if spec.Name != UpdateToolName {
		t.Fatalf("Name = %q, want %q", spec.Name, UpdateToolName)
	}
	if spec.Description == "" || spec.Parameters == nil {
		t.Fatalf("Spec() = %#v, want description and parameters", spec)
	}
}
