package profile

import (
	"strings"
	"time"
)

// Update describes deterministic changes to a profile.
type Update struct {
	Household                  string
	AddDietaryPreferences      []string
	RemoveDietaryPreferences   []string
	AddFoodPreferences         []string
	RemoveFoodPreferences      []string
	AddGoals                   []string
	RemoveGoals                []string
	AddWhatIHave               IngredientList
	SetWhatIHave               IngredientList
	RemoveWhatIHave            []string
	AddWhatICantEat            []string
	RemoveWhatICantEat         []string
	AddWhatIAteRecently        []string
	RemoveWhatIAteRecently     []string
	CookingTimePreference      string
	CookingSkillLevel          string
	AddKitchenEquipment        []string
	RemoveKitchenEquipment     []string
	GrantHealthProfileConsent  bool
	RevokeHealthProfileConsent bool
	ClearHealthProfile         bool
	HealthHeight               string
	HealthWeight               string
	HealthAge                  string
	HealthGender               string
	HealthActivityLevel        string
	ClearHealthHeight          bool
	ClearHealthWeight          bool
	ClearHealthAge             bool
	ClearHealthGender          bool
	ClearHealthActivityLevel   bool
}

func applyUpdate(profile *Profile, update Update, now time.Time) {
	if value := cleanFact(update.Household); value != "" {
		profile.Household = value
	}
	profile.DietaryPreferences = addFacts(profile.DietaryPreferences, update.AddDietaryPreferences)
	profile.DietaryPreferences = removeFacts(profile.DietaryPreferences, update.RemoveDietaryPreferences)
	profile.FoodPreferences = addFacts(profile.FoodPreferences, update.AddFoodPreferences)
	profile.FoodPreferences = removeFacts(profile.FoodPreferences, update.RemoveFoodPreferences)
	profile.Goals = addFacts(profile.Goals, update.AddGoals)
	profile.Goals = removeFacts(profile.Goals, update.RemoveGoals)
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
	applyHealthUpdate(profile, update)
}

func applyHealthUpdate(profile *Profile, update Update) {
	if update.GrantHealthProfileConsent {
		profile.HealthProfileConsent = true
	}
	if update.ClearHealthProfile {
		clearHealthProfile(profile)
	}
	if profile.HealthProfileConsent {
		if update.ClearHealthHeight {
			profile.HealthHeight = ""
		}
		if update.ClearHealthWeight {
			profile.HealthWeight = ""
		}
		if update.ClearHealthAge {
			profile.HealthAge = ""
		}
		if update.ClearHealthGender {
			profile.HealthGender = ""
		}
		if update.ClearHealthActivityLevel {
			profile.HealthActivityLevel = ""
		}
		if value := cleanFact(update.HealthHeight); value != "" {
			profile.HealthHeight = value
		}
		if value := cleanFact(update.HealthWeight); value != "" {
			profile.HealthWeight = value
		}
		if value := cleanFact(update.HealthAge); value != "" {
			profile.HealthAge = value
		}
		if value := cleanFact(update.HealthGender); value != "" {
			profile.HealthGender = value
		}
		if value := cleanFact(update.HealthActivityLevel); value != "" {
			profile.HealthActivityLevel = value
		}
	}
	if update.RevokeHealthProfileConsent {
		clearHealthProfile(profile)
		profile.HealthProfileConsent = false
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
