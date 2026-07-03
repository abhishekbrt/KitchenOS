package profile

import (
	"strings"
	"time"
)

// Update describes deterministic changes to a profile.
type Update struct {
	PreferredName                string
	Household                    string
	AddDietaryPreferences        []string
	RemoveDietaryPreferences     []string
	AddWhatIHave                 IngredientList
	SetWhatIHave                 IngredientList
	RemoveWhatIHave              []string
	AddWhatICantEat              []string
	RemoveWhatICantEat           []string
	AddWhatIAteRecently          []string
	RemoveWhatIAteRecently       []string
	CookingTimePreference        string
	CookingSkillLevel            string
	AddKitchenEquipment          []string
	RemoveKitchenEquipment       []string
	CompletedOnboardingFields    []string
	SkippedOnboardingFields      []string
	LastPromptedOnboardingFields []string
}

func applyUpdate(profile *Profile, update Update, now time.Time) {
	if value := cleanFact(update.PreferredName); value != "" {
		profile.PreferredName = value
	}
	if value := cleanFact(update.Household); value != "" {
		profile.Household = value
	}
	profile.DietaryPreferences = addFacts(profile.DietaryPreferences, update.AddDietaryPreferences)
	profile.DietaryPreferences = removeFacts(profile.DietaryPreferences, update.RemoveDietaryPreferences)
	profile.WhatIHave = addIngredients(profile.WhatIHave, update.AddWhatIHave)
	profile.WhatIHave = addIngredients(profile.WhatIHave, update.SetWhatIHave)
	profile.WhatIHave = removeIngredients(profile.WhatIHave, update.RemoveWhatIHave)
	profile.WhatICantEat = addFacts(profile.WhatICantEat, update.AddWhatICantEat)
	profile.WhatICantEat = removeFacts(profile.WhatICantEat, update.RemoveWhatICantEat)
	profile.WhatIAteRecently = addRecentMeals(profile.WhatIAteRecently, update.AddWhatIAteRecently, now)
	profile.WhatIAteRecently = removeRecentMeals(profile.WhatIAteRecently, update.RemoveWhatIAteRecently)
	if value := cleanFact(update.CookingTimePreference); value != "" {
		profile.CookingTimePreference = value
	}
	if value := cleanFact(update.CookingSkillLevel); value != "" {
		profile.CookingSkillLevel = value
	}
	profile.KitchenEquipment = addFacts(profile.KitchenEquipment, update.AddKitchenEquipment)
	profile.KitchenEquipment = removeFacts(profile.KitchenEquipment, update.RemoveKitchenEquipment)
	profile.Onboarding.CompletedFields = addFacts(profile.Onboarding.CompletedFields, update.CompletedOnboardingFields)
	profile.Onboarding.SkippedFields = addFacts(profile.Onboarding.SkippedFields, update.SkippedOnboardingFields)
	if len(update.LastPromptedOnboardingFields) > 0 {
		profile.Onboarding.LastPrompted = update.LastPromptedOnboardingFields
	}
}

func addFacts(existing, additions []string) []string {
	next := append([]string(nil), existing...)
	next = append(next, additions...)
	return next
}

func addIngredients(existing, additions IngredientList) IngredientList {
	next := append(IngredientList(nil), existing...)
	next = append(next, additions...)
	return next
}

func removeIngredients(existing IngredientList, removals []string) IngredientList {
	if len(removals) == 0 {
		return existing
	}
	remove := ingredientRemovalSet(removals)
	next := make(IngredientList, 0, len(existing))
	for _, value := range existing {
		ingredient := normalizeIngredient(value)
		if _, ok := remove[ingredient.Name]; ok {
			continue
		}
		next = append(next, value)
	}
	return next
}

func ingredientRemovalSet(values []string) map[string]struct{} {
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		ingredient := normalizeIngredient(parseIngredientString(value))
		if ingredient.Name == "" {
			continue
		}
		set[ingredient.Name] = struct{}{}
	}
	return set
}

func removeFacts(existing, removals []string) []string {
	if len(removals) == 0 {
		return existing
	}
	remove := normalizedSet(removals)
	next := make([]string, 0, len(existing))
	for _, value := range existing {
		if _, ok := remove[strings.ToLower(cleanFact(value))]; ok {
			continue
		}
		next = append(next, value)
	}
	return next
}

func addRecentMeals(existing []RecentMeal, additions []string, now time.Time) []RecentMeal {
	next := append([]RecentMeal(nil), existing...)
	for _, addition := range additions {
		addition = cleanFact(addition)
		if addition == "" {
			continue
		}
		next = append(next, RecentMeal{Text: addition, At: now})
	}
	return next
}

func removeRecentMeals(existing []RecentMeal, removals []string) []RecentMeal {
	if len(removals) == 0 {
		return existing
	}
	remove := normalizedSet(removals)
	next := make([]RecentMeal, 0, len(existing))
	for _, meal := range existing {
		if _, ok := remove[strings.ToLower(cleanFact(meal.Text))]; ok {
			continue
		}
		next = append(next, meal)
	}
	return next
}

func normalizedSet(values []string) map[string]struct{} {
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.ToLower(cleanFact(value))
		if value == "" {
			continue
		}
		set[value] = struct{}{}
	}
	return set
}
