package profile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	Version        = 1
	MaxRecentMeals = 20
)

var onboardingFields = []string{
	"preferred_name",
	"household",
	"dietary_preferences",
	"what_i_cant_eat",
	"what_i_have",
	"cooking_time_preference",
	"cooking_skill_level",
	"kitchen_equipment",
}

// Profile stores food facts for one WhatsApp user/session.
type Profile struct {
	Version               int              `json:"version"`
	SessionIDHash         string           `json:"session_id_hash"`
	PreferredName         string           `json:"preferred_name,omitempty"`
	Household             string           `json:"household,omitempty"`
	DietaryPreferences    []string         `json:"dietary_preferences,omitempty"`
	WhatIHave             IngredientList   `json:"what_i_have"`
	WhatICantEat          []string         `json:"what_i_cant_eat"`
	WhatIAteRecently      []RecentMeal     `json:"what_i_ate_recently"`
	CookingTimePreference string           `json:"cooking_time_preference,omitempty"`
	CookingSkillLevel     string           `json:"cooking_skill_level,omitempty"`
	KitchenEquipment      []string         `json:"kitchen_equipment,omitempty"`
	Onboarding            OnboardingStatus `json:"onboarding"`
	CreatedAt             time.Time        `json:"created_at"`
	UpdatedAt             time.Time        `json:"updated_at"`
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

// IngredientList accepts both the current structured JSON shape and old string arrays.
type IngredientList []Ingredient

// UnmarshalJSON preserves compatibility with older profiles that stored ingredients as strings.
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

// OnboardingStatus tracks soft onboarding progress.
type OnboardingStatus struct {
	CompletedFields []string   `json:"completed_fields,omitempty"`
	SkippedFields   []string   `json:"skipped_fields,omitempty"`
	LastPrompted    []string   `json:"last_prompted_fields,omitempty"`
	CompletedAt     *time.Time `json:"completed_at,omitempty"`
}

// FileStore stores one JSON profile file per session.
type FileStore struct {
	dir string
	now func() time.Time
	mu  sync.Mutex
}

// NewFileStore creates a file-backed profile store.
func NewFileStore(dir string) *FileStore {
	if dir == "" {
		dir = "data/users"
	}
	return &FileStore{
		dir: dir,
		now: time.Now,
	}
}

func newFileStoreWithClock(dir string, now func() time.Time) *FileStore {
	store := NewFileStore(dir)
	if now != nil {
		store.now = now
	}
	return store
}

// Load returns the profile for sessionID, creating the JSON file if missing.
func (s *FileStore) Load(ctx context.Context, sessionID string) (Profile, error) {
	if err := ctx.Err(); err != nil {
		return Profile{}, err
	}
	if strings.TrimSpace(sessionID) == "" {
		return Profile{}, errors.New("profile session ID is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	missing := false
	profile, err := s.loadUnlocked(sessionID)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return Profile{}, err
		}
		missing = true
		now := s.now()
		profile = Profile{
			Version:       Version,
			SessionIDHash: hashSessionID(sessionID),
			CreatedAt:     now,
			UpdatedAt:     now,
		}
	}
	s.normalize(&profile, sessionID)
	if missing {
		if err := s.saveUnlocked(sessionID, profile); err != nil {
			return Profile{}, err
		}
	}
	return cloneProfile(profile), nil
}

// Save stores profile for sessionID after normalization.
func (s *FileStore) Save(ctx context.Context, sessionID string, profile Profile) error {
	return s.Update(ctx, sessionID, func(current *Profile) error {
		*current = cloneProfile(profile)
		return nil
	})
}

// Update loads, mutates, normalizes, and saves a profile.
func (s *FileStore) Update(ctx context.Context, sessionID string, update func(*Profile) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(sessionID) == "" {
		return errors.New("profile session ID is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	profile, err := s.loadUnlocked(sessionID)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		now := s.now()
		profile = Profile{
			Version:       Version,
			SessionIDHash: hashSessionID(sessionID),
			CreatedAt:     now,
			UpdatedAt:     now,
		}
	}
	if update != nil {
		if err := update(&profile); err != nil {
			return err
		}
	}
	s.normalize(&profile, sessionID)
	return s.saveUnlocked(sessionID, profile)
}

func (s *FileStore) loadUnlocked(sessionID string) (Profile, error) {
	path := s.path(sessionID)
	data, err := os.ReadFile(path)
	if err != nil {
		return Profile{}, err
	}

	var profile Profile
	if err := json.Unmarshal(data, &profile); err != nil {
		return Profile{}, fmt.Errorf("parse profile: %w", err)
	}
	return profile, nil
}

func (s *FileStore) saveUnlocked(sessionID string, profile Profile) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("create profile dir: %w", err)
	}

	data, err := json.MarshalIndent(profile, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal profile: %w", err)
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(s.dir, ".profile-*.json")
	if err != nil {
		return fmt.Errorf("create temp profile: %w", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write temp profile: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close temp profile: %w", err)
	}
	if err := os.Rename(tmpPath, s.path(sessionID)); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("save profile: %w", err)
	}
	return nil
}

func (s *FileStore) normalize(profile *Profile, sessionID string) {
	now := s.now()
	if profile.Version == 0 {
		profile.Version = Version
	}
	profile.SessionIDHash = hashSessionID(sessionID)
	profile.PreferredName = cleanFact(profile.PreferredName)
	profile.Household = cleanFact(profile.Household)
	profile.DietaryPreferences = normalizeList(profile.DietaryPreferences)
	profile.WhatIHave = normalizeIngredients(profile.WhatIHave)
	profile.WhatICantEat = normalizeList(profile.WhatICantEat)
	profile.WhatIAteRecently = normalizeRecentMeals(profile.WhatIAteRecently)
	profile.CookingTimePreference = cleanFact(profile.CookingTimePreference)
	profile.CookingSkillLevel = cleanFact(profile.CookingSkillLevel)
	profile.KitchenEquipment = normalizeList(profile.KitchenEquipment)
	syncCompletedOnboardingFields(profile)
	normalizeOnboarding(&profile.Onboarding, now)
	if profile.CreatedAt.IsZero() {
		profile.CreatedAt = now
	}
	profile.UpdatedAt = now
}

func (s *FileStore) path(sessionID string) string {
	return filepath.Join(s.dir, hashSessionID(sessionID)+".json")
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
	profile.WhatIHave = append(IngredientList(nil), profile.WhatIHave...)
	profile.WhatICantEat = append([]string(nil), profile.WhatICantEat...)
	profile.WhatIAteRecently = append([]RecentMeal(nil), profile.WhatIAteRecently...)
	profile.KitchenEquipment = append([]string(nil), profile.KitchenEquipment...)
	profile.Onboarding.CompletedFields = append([]string(nil), profile.Onboarding.CompletedFields...)
	profile.Onboarding.SkippedFields = append([]string(nil), profile.Onboarding.SkippedFields...)
	profile.Onboarding.LastPrompted = append([]string(nil), profile.Onboarding.LastPrompted...)
	if profile.Onboarding.CompletedAt != nil {
		completedAt := *profile.Onboarding.CompletedAt
		profile.Onboarding.CompletedAt = &completedAt
	}
	return profile
}
