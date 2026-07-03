package profile

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFileStoreLoadMissingCreatesProfileFile(t *testing.T) {
	now := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	store := newFileStoreWithClock(t.TempDir(), func() time.Time { return now })

	profile, err := store.Load(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if profile.Version != Version {
		t.Fatalf("Version = %d, want %d", profile.Version, Version)
	}
	if profile.SessionIDHash == "" || strings.Contains(profile.SessionIDHash, "user-1") {
		t.Fatalf("SessionIDHash = %q, want non-empty hash", profile.SessionIDHash)
	}
	if profile.CreatedAt != now || profile.UpdatedAt != now {
		t.Fatalf("timestamps = %s/%s, want %s", profile.CreatedAt, profile.UpdatedAt, now)
	}

	files, err := os.ReadDir(store.dir)
	if err != nil {
		t.Fatalf("ReadDir() error = %v", err)
	}
	if len(files) != 1 || filepath.Ext(files[0].Name()) != ".json" {
		t.Fatalf("profile files = %#v, want one JSON file", files)
	}
}

func TestFileStoreUpdateNormalizesAndRoundTrips(t *testing.T) {
	now := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	store := newFileStoreWithClock(t.TempDir(), func() time.Time { return now })

	err := store.Update(context.Background(), "user-1", func(profile *Profile) error {
		profile.PreferredName = " Asha "
		profile.Household = " family of four "
		profile.DietaryPreferences = []string{" vegetarian ", "Vegetarian"}
		profile.WhatIHave = IngredientList{
			{Name: " eggs ", Quantity: "6"},
			{Name: "rice"},
			{Name: "Eggs", Quantity: "12"},
		}
		profile.WhatICantEat = []string{" peanuts "}
		profile.WhatIAteRecently = []RecentMeal{{Text: " pasta ", At: now}}
		profile.CookingTimePreference = " 30 minutes "
		profile.CookingSkillLevel = " beginner "
		profile.KitchenEquipment = []string{" pressure cooker ", "Pressure Cooker"}
		return nil
	})
	if err != nil {
		t.Fatalf("Update() error = %v", err)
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
	if len(profile.Onboarding.CompletedFields) == 0 {
		t.Fatalf("CompletedFields = %#v, want profile fields marked complete", profile.Onboarding.CompletedFields)
	}
	if profile.Onboarding.CompletedAt == nil {
		t.Fatal("CompletedAt = nil, want onboarding completion timestamp")
	}
}

func TestFileStoreSaveNormalizesProfile(t *testing.T) {
	now := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	store := newFileStoreWithClock(t.TempDir(), func() time.Time { return now })

	err := store.Save(context.Background(), "user-1", Profile{
		WhatIHave: IngredientList{
			{Name: " rice "},
			{Name: "Rice", Quantity: "2 kg"},
		},
	})
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	profile, err := store.Load(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	assertIngredients(t, profile.WhatIHave, IngredientList{{Name: "rice", Quantity: "2 kg"}})
}

func TestFileStoreLoadMalformedJSONReturnsError(t *testing.T) {
	store := newFileStoreWithClock(t.TempDir(), time.Now)
	if err := os.MkdirAll(store.dir, 0o700); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(store.path("user-1"), []byte("{not-json"), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	_, err := store.Load(context.Background(), "user-1")
	if err == nil {
		t.Fatal("Load() error = nil, want error")
	}
}

func TestFileStoreLoadOldProfileWithoutOnboardingFields(t *testing.T) {
	store := newFileStoreWithClock(t.TempDir(), time.Now)
	if err := os.MkdirAll(store.dir, 0o700); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	oldJSON := `{
  "version": 1,
  "session_id_hash": "old",
  "what_i_have": ["rice", "1 kg tomato", "6 eggs"],
  "what_i_cant_eat": ["peanuts"],
  "what_i_ate_recently": [],
  "created_at": "2026-07-03T10:00:00Z",
  "updated_at": "2026-07-03T10:00:00Z"
}`
	if err := os.WriteFile(store.path("user-1"), []byte(oldJSON), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	profile, err := store.Load(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	assertIngredients(t, profile.WhatIHave, IngredientList{
		{Name: "eggs", Quantity: "6"},
		{Name: "rice"},
		{Name: "tomato", Quantity: "1 kg"},
	})
	assertStrings(t, profile.WhatICantEat, []string{"peanuts"})
}

func TestFileStoreStructuredIngredientsRoundTripJSON(t *testing.T) {
	store := newFileStoreWithClock(t.TempDir(), time.Now)
	if err := store.Save(context.Background(), "user-1", Profile{
		WhatIHave: IngredientList{
			{Name: "tomato", Quantity: "1 kg"},
			{Name: "brinjal", Quantity: "2"},
			{Name: "potato", Quantity: "2 kg"},
		},
	}); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	data, err := os.ReadFile(store.path("user-1"))
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	for _, want := range []string{`"name": "tomato"`, `"quantity": "1 kg"`, `"name": "brinjal"`, `"quantity": "2"`} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("profile JSON = %s, want %s", data, want)
		}
	}
}

func TestFileStoreIncompleteOnboardingOmitsCompletedAt(t *testing.T) {
	store := newFileStoreWithClock(t.TempDir(), func() time.Time {
		return time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	})
	if err := store.Save(context.Background(), "user-1", Profile{
		PreferredName: "Asha",
	}); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	data, err := os.ReadFile(store.path("user-1"))
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if strings.Contains(string(data), "completed_at") {
		t.Fatalf("profile JSON = %s, want no completed_at for incomplete onboarding", data)
	}
}

func TestFileStoreCompleteOnboardingWritesCompletedAt(t *testing.T) {
	now := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	store := newFileStoreWithClock(t.TempDir(), func() time.Time { return now })
	if err := store.Save(context.Background(), "user-1", Profile{
		PreferredName:         "Asha",
		Household:             "family of four",
		DietaryPreferences:    []string{"vegetarian"},
		WhatICantEat:          []string{"peanuts"},
		WhatIHave:             IngredientList{{Name: "rice"}},
		CookingTimePreference: "30 minutes",
		CookingSkillLevel:     "beginner",
		KitchenEquipment:      []string{"pressure cooker"},
	}); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	profile, err := store.Load(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if profile.Onboarding.CompletedAt == nil || !profile.Onboarding.CompletedAt.Equal(now) {
		t.Fatalf("CompletedAt = %v, want %v", profile.Onboarding.CompletedAt, now)
	}
}

func TestFileStoreLoadExistingDoesNotRewriteProfile(t *testing.T) {
	store := newFileStoreWithClock(t.TempDir(), func() time.Time {
		return time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	})
	if err := store.Save(context.Background(), "user-1", Profile{
		PreferredName: "Asha",
	}); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	path := store.path("user-1")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() before error = %v", err)
	}

	_, err = store.Load(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() after error = %v", err)
	}
	if string(before) != string(after) {
		t.Fatalf("profile changed after Load()\nbefore=%s\nafter=%s", before, after)
	}
}

func TestFileStoreTrimsRecentMeals(t *testing.T) {
	base := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	store := newFileStoreWithClock(t.TempDir(), func() time.Time { return base })
	meals := make([]RecentMeal, 0, MaxRecentMeals+5)
	for i := 0; i < MaxRecentMeals+5; i++ {
		meals = append(meals, RecentMeal{
			Text: "meal",
			At:   base.Add(time.Duration(i) * time.Minute),
		})
	}

	if err := store.Update(context.Background(), "user-1", func(profile *Profile) error {
		profile.WhatIAteRecently = meals
		return nil
	}); err != nil {
		t.Fatalf("Update() error = %v", err)
	}

	profile, err := store.Load(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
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
