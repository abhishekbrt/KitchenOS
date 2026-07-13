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
	AddMealRecords             []RecentMeal
	AddWeightCheckIns          []WeightCheckIn
	SetPendingPantry           *PendingPantryAdjustment
	ClearPendingPantry         bool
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
	profile.WhatIHave = addIngredients(profile.WhatIHave, update.AddWhatIHave, now)
	profile.WhatIHave = addIngredients(profile.WhatIHave, update.SetWhatIHave, now)
	profile.WhatIHave = removeIngredients(profile.WhatIHave, update.RemoveWhatIHave)
	profile.WhatICantEat = addFacts(profile.WhatICantEat, update.AddWhatICantEat)
	profile.WhatICantEat = removeFacts(profile.WhatICantEat, update.RemoveWhatICantEat)
	profile.WhatIAteRecently = addRecentMeals(profile.WhatIAteRecently, update.AddWhatIAteRecently, now)
	for _, meal := range update.AddMealRecords {
		if meal.At.IsZero() {
			meal.At = now
		}
		profile.WhatIAteRecently = append(profile.WhatIAteRecently, meal)
	}
	for _, checkIn := range update.AddWeightCheckIns {
		if checkIn.At.IsZero() {
			checkIn.At = now
		}
		profile.WeightCheckIns = append(profile.WeightCheckIns, checkIn)
	}
	if update.SetPendingPantry != nil {
		for i := range update.SetPendingPantry.Deductions {
			for _, item := range profile.WhatIHave {
				if strings.EqualFold(cleanFact(item.Name), cleanFact(update.SetPendingPantry.Deductions[i].Name)) {
					update.SetPendingPantry.Deductions[i].ExpectedRevision = item.Revision
					break
				}
			}
		}
		if update.SetPendingPantry.CreatedAt.IsZero() {
			update.SetPendingPantry.CreatedAt = now
		}
		if update.SetPendingPantry.ExpiresAt.IsZero() {
			update.SetPendingPantry.ExpiresAt = now.Add(24 * time.Hour)
		}
		profile.PendingPantry = update.SetPendingPantry
	}
	if update.ClearPendingPantry {
		profile.PendingPantry = nil
	}
	profile.WhatIAteRecently = removeRecentMeals(profile.WhatIAteRecently, update.RemoveWhatIAteRecently)
	if value := cleanFact(update.CookingTimePreference); value != "" {
		profile.CookingTimePreference = value
	}
	if value := cleanFact(update.CookingSkillLevel); value != "" {
		profile.CookingSkillLevel = value
	}
	profile.KitchenEquipment = addFacts(profile.KitchenEquipment, update.AddKitchenEquipment)
	profile.KitchenEquipment = removeFacts(profile.KitchenEquipment, update.RemoveKitchenEquipment)
	applyHealthUpdate(profile, update, now)
}

// ApplyUpdate applies deterministic profile changes. It is shared by the
// encrypted memory store while the legacy profile store remains available for
// one-time migration.
func ApplyUpdate(profile *Profile, update Update, now time.Time) {
	applyUpdate(profile, update, now)
}

// NormalizeProfile applies the canonical profile normalization rules.
func NormalizeProfile(profile *Profile, sessionID string, now time.Time) {
	normalizeProfile(profile, sessionID, now)
}

func applyHealthUpdate(profile *Profile, update Update, now time.Time) {
	if update.GrantHealthProfileConsent {
		profile.HealthProfileConsent = true
		profile.HealthConsentGrantedAt = now
		profile.HealthConsentExpiresAt = now.Add(365 * 24 * time.Hour)
	}
	if update.ClearHealthProfile {
		clearHealthProfile(profile)
		profile.WeightCheckIns = nil
	}
	if profile.HealthProfileConsent {
		if update.ClearHealthHeight {
			profile.HealthHeight = ""
			profile.HealthHeightConfirmedAt = time.Time{}
		}
		if update.ClearHealthWeight {
			profile.HealthWeight = ""
			profile.HealthWeightConfirmedAt = time.Time{}
		}
		if update.ClearHealthAge {
			profile.HealthAge = ""
			profile.HealthAgeConfirmedAt = time.Time{}
		}
		if update.ClearHealthGender {
			profile.HealthGender = ""
			profile.HealthGenderConfirmedAt = time.Time{}
		}
		if update.ClearHealthActivityLevel {
			profile.HealthActivityLevel = ""
			profile.HealthActivityConfirmedAt = time.Time{}
		}
		if value := cleanFact(update.HealthHeight); value != "" {
			profile.HealthHeight = value
			profile.HealthHeightConfirmedAt = now
		}
		if value := cleanFact(update.HealthWeight); value != "" {
			profile.HealthWeight = value
			profile.HealthWeightConfirmedAt = now
		}
		if value := cleanFact(update.HealthAge); value != "" {
			profile.HealthAge = value
			profile.HealthAgeConfirmedAt = now
		}
		if value := cleanFact(update.HealthGender); value != "" {
			profile.HealthGender = value
			profile.HealthGenderConfirmedAt = now
		}
		if value := cleanFact(update.HealthActivityLevel); value != "" {
			profile.HealthActivityLevel = value
			profile.HealthActivityConfirmedAt = now
		}
	}
	if update.RevokeHealthProfileConsent {
		clearHealthProfile(profile)
		profile.WeightCheckIns = nil
		profile.HealthProfileConsent = false
		clearHealthConsent(profile)
	}
}

func addFacts(existing, additions []string) []string {
	next := append([]string(nil), existing...)
	next = append(next, additions...)
	return next
}

func addIngredients(existing, additions IngredientList, now time.Time) IngredientList {
	next := append(IngredientList(nil), existing...)
	for _, addition := range additions {
		if addition.ConfirmedAt.IsZero() {
			addition.ConfirmedAt = now
		}
		addition.Revision = 1
		for _, current := range existing {
			if strings.EqualFold(cleanFact(current.Name), cleanFact(addition.Name)) {
				addition.Revision = current.Revision + 1
				break
			}
		}
		next = append(next, addition)
	}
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
