package profile

import (
	"context"
	"strings"
	"testing"
	"time"

	"kitchenos/internal/agent"
)

func TestContextProviderCreatesProfileAndReturnsOnboardingGuidance(t *testing.T) {
	store := newFileStoreWithClock(t.TempDir(), func() time.Time {
		return time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	})
	provider := NewContextProvider(store)

	messages, err := provider.ContextMessages(context.Background(), agent.RunRequest{SessionID: "user-1"})
	if err != nil {
		t.Fatalf("ContextMessages() error = %v", err)
	}
	if len(messages) != 1 {
		t.Fatalf("messages = %#v, want one onboarding context message", messages)
	}
	if !strings.Contains(messages[0].Content, "Onboarding is incomplete") {
		t.Fatalf("summary = %q, want onboarding guidance", messages[0].Content)
	}
	if !strings.Contains(messages[0].Content, "Pantry accounting") {
		t.Fatalf("summary = %q, want pantry accounting guidance", messages[0].Content)
	}
	if !strings.Contains(messages[0].Content, "preferred_name, household") {
		t.Fatalf("summary = %q, want first onboarding fields", messages[0].Content)
	}

	profile, err := store.Load(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if profile.SessionIDHash == "" {
		t.Fatal("profile was not created")
	}
}

func TestContextProviderReturnsProfileSummary(t *testing.T) {
	now := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	store := newFileStoreWithClock(t.TempDir(), func() time.Time { return now })
	if err := store.Update(context.Background(), "user-1", func(profile *Profile) error {
		profile.PreferredName = "Asha"
		profile.Household = "family of four"
		profile.DietaryPreferences = []string{"vegetarian"}
		profile.WhatIHave = IngredientList{{Name: "rice", Quantity: "2 kg"}}
		profile.WhatICantEat = []string{"peanuts"}
		profile.WhatIAteRecently = []RecentMeal{{Text: "pasta", At: now}}
		profile.CookingTimePreference = "30 minutes"
		profile.CookingSkillLevel = "beginner"
		profile.KitchenEquipment = []string{"pressure cooker"}
		return nil
	}); err != nil {
		t.Fatalf("Update() error = %v", err)
	}

	messages, err := NewContextProvider(store).ContextMessages(context.Background(), agent.RunRequest{SessionID: "user-1"})
	if err != nil {
		t.Fatalf("ContextMessages() error = %v", err)
	}
	if len(messages) != 1 || messages[0].Role != agent.RoleSystem {
		t.Fatalf("messages = %#v, want one system message", messages)
	}
	for _, want := range []string{"Preferred name: Asha", "Household/family: family of four", "Dietary preferences: vegetarian", "What I have: rice (2 kg)", "What I can't eat: peanuts", "What I ate recently: pasta", "Cooking time preference: 30 minutes", "Cooking skill level: beginner", "Kitchen equipment: pressure cooker", "Onboarding is complete"} {
		if !strings.Contains(messages[0].Content, want) {
			t.Fatalf("summary = %q, want %q", messages[0].Content, want)
		}
	}
}

func TestContextProviderReturnsNextMissingOnboardingFields(t *testing.T) {
	store := newFileStoreWithClock(t.TempDir(), func() time.Time {
		return time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	})
	if err := store.Update(context.Background(), "user-1", func(profile *Profile) error {
		profile.PreferredName = "Asha"
		profile.Household = "family of four"
		return nil
	}); err != nil {
		t.Fatalf("Update() error = %v", err)
	}

	messages, err := NewContextProvider(store).ContextMessages(context.Background(), agent.RunRequest{SessionID: "user-1"})
	if err != nil {
		t.Fatalf("ContextMessages() error = %v", err)
	}
	if len(messages) != 1 {
		t.Fatalf("messages = %#v, want one context message", messages)
	}
	if !strings.Contains(messages[0].Content, "dietary_preferences, what_i_cant_eat") {
		t.Fatalf("summary = %q, want next missing fields", messages[0].Content)
	}
}
