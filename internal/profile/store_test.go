package profile

import (
	"encoding/json"
	"testing"
	"time"
)

func TestNormalizeProfileNormalizesFields(t *testing.T) {
	now := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	profile := Profile{
		Household:          " family of four ",
		DietaryPreferences: []string{" vegetarian ", "Vegetarian"},
		FoodPreferences:    []string{" spicy food ", "Spicy Food"},
		Goals:              []string{" lose weight "},
		WhatIHave: IngredientList{
			{Name: " eggs ", Quantity: "6"},
			{Name: "rice"},
			{Name: "Eggs", Quantity: "12"},
		},
		WhatICantEat:          []string{" peanuts "},
		WhatIAteRecently:      []RecentMeal{{Text: " pasta ", At: now}},
		CookingTimePreference: " 30 minutes ",
		CookingSkillLevel:     " beginner ",
		KitchenEquipment:      []string{" pressure cooker ", "Pressure Cooker"},
	}

	normalizeProfile(&profile, "user-1", now)

	if profile.Version != Version {
		t.Fatalf("Version = %d, want %d", profile.Version, Version)
	}
	if profile.SessionIDHash == "" {
		t.Fatal("SessionIDHash is empty")
	}
	if profile.Household != "family of four" {
		t.Fatalf("Household = %q, want family of four", profile.Household)
	}
	assertStrings(t, profile.DietaryPreferences, []string{"vegetarian"})
	assertStrings(t, profile.FoodPreferences, []string{"spicy food"})
	assertStrings(t, profile.Goals, []string{"lose weight"})
	assertIngredients(t, profile.WhatIHave, IngredientList{
		{Name: "eggs", Quantity: "12"},
		{Name: "rice"},
	})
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

func TestIngredientListAcceptsLegacyStringArrays(t *testing.T) {
	var ingredients IngredientList
	data := []byte(`["rice", "1 kg tomato", "6 eggs"]`)
	if err := json.Unmarshal(data, &ingredients); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}

	assertIngredients(t, ingredients, IngredientList{
		{Name: "rice"},
		{Name: "tomato", Quantity: "1 kg"},
		{Name: "eggs", Quantity: "6"},
	})
}

func TestNormalizeProfileTrimsRecentMeals(t *testing.T) {
	base := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	meals := make([]RecentMeal, 0, MaxRecentMeals+5)
	for i := 0; i < MaxRecentMeals+5; i++ {
		meals = append(meals, RecentMeal{
			Text: "meal",
			At:   base.Add(time.Duration(i) * time.Minute),
		})
	}

	profile := Profile{WhatIAteRecently: meals}
	normalizeProfile(&profile, "user-1", base)

	if len(profile.WhatIAteRecently) != MaxRecentMeals {
		t.Fatalf("recent meals = %d, want %d", len(profile.WhatIAteRecently), MaxRecentMeals)
	}
	if !profile.WhatIAteRecently[0].At.After(profile.WhatIAteRecently[len(profile.WhatIAteRecently)-1].At) {
		t.Fatalf("recent meals not newest-first: %#v", profile.WhatIAteRecently)
	}
}

func assertStrings(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("strings = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("strings[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func assertIngredients(t *testing.T, got, want IngredientList) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("ingredients = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ingredients[%d] = %#v, want %#v", i, got[i], want[i])
		}
	}
}
