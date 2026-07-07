package profile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
	"time"
)

const (
	Version        = 1
	MaxRecentMeals = 20
)

// Store persists food profiles for one transport session.
type Store interface {
	Load(ctx context.Context, sessionID string) (Profile, error)
	Save(ctx context.Context, sessionID string, profile Profile) error
	Update(ctx context.Context, sessionID string, update func(*Profile) error) error
}

// Profile stores food facts for one WhatsApp user/session.
type Profile struct {
	Version               int            `json:"version"`
	SessionIDHash         string         `json:"session_id_hash"`
	Household             string         `json:"household,omitempty"`
	DietaryPreferences    []string       `json:"dietary_preferences,omitempty"`
	FoodPreferences       []string       `json:"food_preferences,omitempty"`
	Goals                 []string       `json:"goals,omitempty"`
	WhatIHave             IngredientList `json:"what_i_have"`
	WhatICantEat          []string       `json:"what_i_cant_eat"`
	WhatIAteRecently      []RecentMeal   `json:"what_i_ate_recently"`
	CookingTimePreference string         `json:"cooking_time_preference,omitempty"`
	CookingSkillLevel     string         `json:"cooking_skill_level,omitempty"`
	KitchenEquipment      []string       `json:"kitchen_equipment,omitempty"`
	HealthProfileConsent  bool           `json:"health_profile_consent,omitempty"`
	HealthHeight          string         `json:"health_height,omitempty"`
	HealthWeight          string         `json:"health_weight,omitempty"`
	HealthAge             string         `json:"health_age,omitempty"`
	HealthGender          string         `json:"health_gender,omitempty"`
	HealthActivityLevel   string         `json:"health_activity_level,omitempty"`
	CreatedAt             time.Time      `json:"created_at"`
	UpdatedAt             time.Time      `json:"updated_at"`
}

// RecentMeal records a meal the user said they ate.
type RecentMeal struct {
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

// Ingredient describes one available pantry item.
type Ingredient struct {
	Name     string `json:"name"`
	Quantity string `json:"quantity,omitempty"`
}

// IngredientList accepts both structured tool input and older string arrays.
type IngredientList []Ingredient

// UnmarshalJSON accepts either structured ingredients or simple ingredient strings.
func (l *IngredientList) UnmarshalJSON(data []byte) error {
	var structured []Ingredient
	if err := json.Unmarshal(data, &structured); err == nil {
		*l = structured
		return nil
	}

	var legacy []string
	if err := json.Unmarshal(data, &legacy); err != nil {
		return err
	}
	ingredients := make([]Ingredient, 0, len(legacy))
	for _, value := range legacy {
		ingredients = append(ingredients, parseIngredientString(value))
	}
	*l = ingredients
	return nil
}

func normalizeProfile(profile *Profile, sessionID string, now time.Time) {
	if profile.Version == 0 {
		profile.Version = Version
	}
	profile.SessionIDHash = hashSessionID(sessionID)
	profile.Household = cleanFact(profile.Household)
	profile.DietaryPreferences = normalizeList(profile.DietaryPreferences)
	profile.FoodPreferences = normalizeList(profile.FoodPreferences)
	profile.Goals = normalizeList(profile.Goals)
	profile.WhatIHave = normalizeIngredients(profile.WhatIHave)
	profile.WhatICantEat = normalizeList(profile.WhatICantEat)
	profile.WhatIAteRecently = normalizeRecentMeals(profile.WhatIAteRecently)
	profile.CookingTimePreference = cleanFact(profile.CookingTimePreference)
	profile.CookingSkillLevel = cleanFact(profile.CookingSkillLevel)
	profile.KitchenEquipment = normalizeList(profile.KitchenEquipment)
	if !profile.HealthProfileConsent {
		clearHealthProfile(profile)
	} else {
		profile.HealthHeight = cleanFact(profile.HealthHeight)
		profile.HealthWeight = cleanFact(profile.HealthWeight)
		profile.HealthAge = cleanFact(profile.HealthAge)
		profile.HealthGender = cleanFact(profile.HealthGender)
		profile.HealthActivityLevel = cleanFact(profile.HealthActivityLevel)
	}
	if profile.CreatedAt.IsZero() {
		profile.CreatedAt = now
	}
	profile.UpdatedAt = now
}

func clearHealthProfile(profile *Profile) {
	profile.HealthHeight = ""
	profile.HealthWeight = ""
	profile.HealthAge = ""
	profile.HealthGender = ""
	profile.HealthActivityLevel = ""
}

func hashSessionID(sessionID string) string {
	sum := sha256.Sum256([]byte(sessionID))
	return hex.EncodeToString(sum[:])
}

func normalizeList(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = cleanFact(value)
		if value == "" {
			continue
		}
		key := strings.ToLower(value)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func normalizeIngredients(values IngredientList) IngredientList {
	byName := make(map[string]Ingredient, len(values))
	for _, value := range values {
		ingredient := normalizeIngredient(value)
		if ingredient.Name == "" {
			continue
		}
		existing := byName[ingredient.Name]
		if ingredient.Quantity == "" && existing.Quantity != "" {
			ingredient.Quantity = existing.Quantity
		}
		byName[ingredient.Name] = ingredient
	}

	names := make([]string, 0, len(byName))
	for name := range byName {
		names = append(names, name)
	}
	sort.Strings(names)

	out := make(IngredientList, 0, len(names))
	for _, name := range names {
		out = append(out, byName[name])
	}
	return out
}

func normalizeIngredient(value Ingredient) Ingredient {
	name := strings.ToLower(cleanFact(value.Name))
	quantity := strings.ToLower(cleanFact(value.Quantity))
	return Ingredient{Name: name, Quantity: quantity}
}

func parseIngredientString(value string) Ingredient {
	value = strings.ToLower(cleanFact(value))
	if value == "" {
		return Ingredient{}
	}

	parts := strings.Fields(value)
	if len(parts) < 2 || !isQuantityToken(parts[0]) {
		return Ingredient{Name: value}
	}

	nameStart := 1
	quantityParts := []string{parts[0]}
	if len(parts) > 2 && isUnitToken(parts[1]) {
		quantityParts = append(quantityParts, parts[1])
		nameStart = 2
	}
	if nameStart >= len(parts) {
		return Ingredient{Name: value}
	}

	return Ingredient{
		Name:     strings.Join(parts[nameStart:], " "),
		Quantity: strings.Join(quantityParts, " "),
	}
}

func isQuantityToken(value string) bool {
	if value == "" {
		return false
	}
	if value[0] >= '0' && value[0] <= '9' {
		return true
	}
	switch value {
	case "half", "quarter", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "some", "few", "couple":
		return true
	default:
		return false
	}
}

func isUnitToken(value string) bool {
	switch value {
	case "kg", "kgs", "kilogram", "kilograms", "g", "gm", "gms", "gram", "grams", "l", "liter", "liters", "litre", "litres", "ml", "cup", "cups", "tbsp", "tsp", "packet", "packets", "piece", "pieces", "dozen":
		return true
	default:
		return false
	}
}

func normalizeRecentMeals(meals []RecentMeal) []RecentMeal {
	out := make([]RecentMeal, 0, len(meals))
	for _, meal := range meals {
		meal.Text = cleanFact(meal.Text)
		if meal.Text == "" || meal.At.IsZero() {
			continue
		}
		out = append(out, meal)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].At.After(out[j].At)
	})
	if len(out) > MaxRecentMeals {
		out = out[:MaxRecentMeals]
	}
	return out
}

func cleanFact(value string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(value)), " ")
}

func cloneProfile(profile Profile) Profile {
	profile.DietaryPreferences = append([]string(nil), profile.DietaryPreferences...)
	profile.FoodPreferences = append([]string(nil), profile.FoodPreferences...)
	profile.Goals = append([]string(nil), profile.Goals...)
	profile.WhatIHave = append(IngredientList(nil), profile.WhatIHave...)
	profile.WhatICantEat = append([]string(nil), profile.WhatICantEat...)
	profile.WhatIAteRecently = append([]RecentMeal(nil), profile.WhatIAteRecently...)
	profile.KitchenEquipment = append([]string(nil), profile.KitchenEquipment...)
	return profile
}
