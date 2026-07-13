package profile

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "github.com/mattn/go-sqlite3"

	"kitchenos/internal/sqlitemigrate"
)

const sqliteTimeFormat = time.RFC3339Nano

//go:embed migrations/001_initial_schema.sql
var initialSchemaMigration string

// SQLiteStore stores food profiles in the KitchenOS application database.
type SQLiteStore struct {
	db  *sql.DB
	now func() time.Time
	mu  sync.Mutex
}

var _ Store = (*SQLiteStore)(nil)

// NewSQLiteStore opens a SQLite-backed profile store and applies v1 migrations.
func NewSQLiteStore(path string) (*SQLiteStore, error) {
	return newSQLiteStoreWithClock(path, time.Now)
}

func newSQLiteStoreWithClock(path string, now func() time.Time) (*SQLiteStore, error) {
	if path == "" {
		return nil, errors.New("profile database path is required")
	}
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create profile database directory: %w", err)
		}
	}
	db, err := sql.Open("sqlite3", sqliteDSN(path))
	if err != nil {
		return nil, fmt.Errorf("open profile database: %w", err)
	}
	store := &SQLiteStore{db: db, now: now}
	if store.now == nil {
		store.now = time.Now
	}
	if err := store.migrate(context.Background()); err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}

// Close closes the underlying SQLite connection pool.
func (s *SQLiteStore) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Load returns the profile for sessionID, creating the user row if missing.
func (s *SQLiteStore) Load(ctx context.Context, sessionID string) (Profile, error) {
	if err := ctx.Err(); err != nil {
		return Profile{}, err
	}
	if s == nil || s.db == nil {
		return Profile{}, errors.New("profile store is not configured")
	}
	if cleanFact(sessionID) == "" {
		return Profile{}, errors.New("profile session ID is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Profile{}, fmt.Errorf("begin profile load: %w", err)
	}
	defer rollback(tx)

	profile, ok, err := s.loadUnlocked(ctx, tx, sessionID)
	if err != nil {
		return Profile{}, err
	}
	if !ok {
		now := s.now().UTC()
		profile = Profile{
			Version:       Version,
			SessionIDHash: hashSessionID(sessionID),
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		normalizeProfile(&profile, sessionID, s.now().UTC())
		if err := s.saveUnlocked(ctx, tx, sessionID, profile); err != nil {
			return Profile{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Profile{}, fmt.Errorf("commit profile load: %w", err)
	}
	return cloneProfile(profile), nil
}

// Save stores profile for sessionID after normalization.
func (s *SQLiteStore) Save(ctx context.Context, sessionID string, profile Profile) error {
	return s.Update(ctx, sessionID, func(current *Profile) error {
		*current = cloneProfile(profile)
		return nil
	})
}

// Update loads, mutates, normalizes, and saves a profile transactionally.
func (s *SQLiteStore) Update(ctx context.Context, sessionID string, update func(*Profile) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s == nil || s.db == nil {
		return errors.New("profile store is not configured")
	}
	if cleanFact(sessionID) == "" {
		return errors.New("profile session ID is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin profile update: %w", err)
	}
	defer rollback(tx)

	profile, ok, err := s.loadUnlocked(ctx, tx, sessionID)
	if err != nil {
		return err
	}
	if !ok {
		now := s.now().UTC()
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
	normalizeProfile(&profile, sessionID, s.now().UTC())
	if err := s.saveUnlocked(ctx, tx, sessionID, profile); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit profile update: %w", err)
	}
	return nil
}

func (s *SQLiteStore) migrate(ctx context.Context) error {
	return sqlitemigrate.Apply(ctx, s.db, "profile", []sqlitemigrate.Migration{{
		Version: 1,
		Name:    "initial profile schema",
		SQL:     initialSchemaMigration,
	}})
}

func (s *SQLiteStore) loadUnlocked(ctx context.Context, tx *sql.Tx, sessionID string) (Profile, bool, error) {
	var (
		userID     int64
		createdRaw string
	)
	err := tx.QueryRowContext(ctx, `
		SELECT id, created_at
		FROM users
		WHERE session_id_hash = ?
	`, hashSessionID(sessionID)).Scan(&userID, &createdRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return Profile{}, false, nil
	}
	if err != nil {
		return Profile{}, false, fmt.Errorf("load profile user: %w", err)
	}

	createdAt, err := parseSQLiteTime(createdRaw)
	if err != nil {
		return Profile{}, false, fmt.Errorf("parse user created_at: %w", err)
	}
	profile := Profile{
		Version:       Version,
		SessionIDHash: hashSessionID(sessionID),
		CreatedAt:     createdAt,
		UpdatedAt:     createdAt,
	}

	if err := s.loadMemories(ctx, tx, userID, &profile); err != nil {
		return Profile{}, false, err
	}
	if err := s.loadIngredients(ctx, tx, userID, &profile); err != nil {
		return Profile{}, false, err
	}
	if err := s.loadMeals(ctx, tx, userID, &profile); err != nil {
		return Profile{}, false, err
	}
	normalizeProfile(&profile, sessionID, s.now().UTC())
	return profile, true, nil
}

func (s *SQLiteStore) loadMemories(ctx context.Context, tx *sql.Tx, userID int64, profile *Profile) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT category, value
		FROM user_memories
		WHERE user_id = ?
		ORDER BY id
	`, userID)
	if err != nil {
		return fmt.Errorf("load user memories: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var category, value string
		if err := rows.Scan(&category, &value); err != nil {
			return fmt.Errorf("scan user memory: %w", err)
		}
		switch category {
		case "household":
			profile.Household = value
		case "dietary_rule":
			profile.DietaryPreferences = append(profile.DietaryPreferences, value)
		case "preference":
			profile.FoodPreferences = append(profile.FoodPreferences, value)
		case "goal":
			profile.Goals = append(profile.Goals, value)
		case "dislike":
			profile.WhatICantEat = append(profile.WhatICantEat, value)
		case "time_preference":
			profile.CookingTimePreference = value
		case "skill_level":
			profile.CookingSkillLevel = value
		case "equipment":
			profile.KitchenEquipment = append(profile.KitchenEquipment, value)
		case "health_consent":
			profile.HealthProfileConsent = strings.EqualFold(cleanFact(value), "granted")
		case "health_height":
			profile.HealthHeight = value
		case "health_weight":
			profile.HealthWeight = value
		case "health_age":
			profile.HealthAge = value
		case "health_gender":
			profile.HealthGender = value
		case "health_activity_level":
			profile.HealthActivityLevel = value
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate user memories: %w", err)
	}
	return nil
}

func (s *SQLiteStore) loadIngredients(ctx context.Context, tx *sql.Tx, userID int64, profile *Profile) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT name, quantity_text, updated_at
		FROM ingredients
		WHERE user_id = ?
		ORDER BY name
	`, userID)
	if err != nil {
		return fmt.Errorf("load ingredients: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var name, confirmedRaw string
		var quantity sql.NullString
		if err := rows.Scan(&name, &quantity, &confirmedRaw); err != nil {
			return fmt.Errorf("scan ingredient: %w", err)
		}
		confirmedAt, err := parseSQLiteTime(confirmedRaw)
		if err != nil {
			return fmt.Errorf("parse ingredient updated_at: %w", err)
		}
		ingredient := Ingredient{Name: name, ConfirmedAt: confirmedAt}
		if quantity.Valid {
			ingredient.Quantity = quantity.String
		}
		profile.WhatIHave = append(profile.WhatIHave, ingredient)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate ingredients: %w", err)
	}
	return nil
}

func (s *SQLiteStore) loadMeals(ctx context.Context, tx *sql.Tx, userID int64, profile *Profile) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT meal_name, cooked_at
		FROM cooked_meals
		WHERE user_id = ?
		ORDER BY cooked_at DESC, id DESC
		LIMIT ?
	`, userID, MaxRecentMeals)
	if err != nil {
		return fmt.Errorf("load cooked meals: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var name, cookedRaw string
		if err := rows.Scan(&name, &cookedRaw); err != nil {
			return fmt.Errorf("scan cooked meal: %w", err)
		}
		cookedAt, err := parseSQLiteTime(cookedRaw)
		if err != nil {
			return fmt.Errorf("parse cooked_at: %w", err)
		}
		profile.WhatIAteRecently = append(profile.WhatIAteRecently, RecentMeal{Text: name, At: cookedAt})
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate cooked meals: %w", err)
	}
	return nil
}

func (s *SQLiteStore) saveUnlocked(ctx context.Context, tx *sql.Tx, sessionID string, profile Profile) error {
	userID, err := s.upsertUser(ctx, tx, sessionID, profile)
	if err != nil {
		return err
	}

	for _, table := range []string{"user_memories", "ingredients", "cooked_meals"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE user_id = ?", userID); err != nil {
			return fmt.Errorf("clear %s: %w", table, err)
		}
	}
	nowRaw := formatSQLiteTime(profile.UpdatedAt)
	if err := s.insertProfileMemories(ctx, tx, userID, profile, nowRaw); err != nil {
		return err
	}
	if err := s.insertIngredients(ctx, tx, userID, profile, nowRaw); err != nil {
		return err
	}
	if err := s.insertMeals(ctx, tx, userID, profile); err != nil {
		return err
	}
	return nil
}

func (s *SQLiteStore) upsertUser(ctx context.Context, tx *sql.Tx, sessionID string, profile Profile) (int64, error) {
	hash := hashSessionID(sessionID)
	createdRaw := formatSQLiteTime(profile.CreatedAt)
	_, err := tx.ExecContext(ctx, `
		INSERT INTO users(session_id_hash, created_at)
		VALUES(?, ?)
		ON CONFLICT(session_id_hash) DO NOTHING
	`, hash, createdRaw)
	if err != nil {
		return 0, fmt.Errorf("save profile user: %w", err)
	}

	var userID int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM users WHERE session_id_hash = ?`, hash).Scan(&userID); err != nil {
		return 0, fmt.Errorf("load saved profile user: %w", err)
	}
	return userID, nil
}

func (s *SQLiteStore) insertProfileMemories(ctx context.Context, tx *sql.Tx, userID int64, profile Profile, nowRaw string) error {
	add := func(category, value string) error {
		value = cleanFact(value)
		if value == "" {
			return nil
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO user_memories(user_id, category, value, created_at)
			VALUES(?, ?, ?, ?)
		`, userID, category, value, nowRaw)
		if err != nil {
			return fmt.Errorf("insert user memory %s: %w", category, err)
		}
		return nil
	}
	if err := add("household", profile.Household); err != nil {
		return err
	}
	for _, value := range profile.DietaryPreferences {
		if err := add("dietary_rule", value); err != nil {
			return err
		}
	}
	for _, value := range profile.FoodPreferences {
		if err := add("preference", value); err != nil {
			return err
		}
	}
	for _, value := range profile.Goals {
		if err := add("goal", value); err != nil {
			return err
		}
	}
	for _, value := range profile.WhatICantEat {
		if err := add("dislike", value); err != nil {
			return err
		}
	}
	if err := add("time_preference", profile.CookingTimePreference); err != nil {
		return err
	}
	if err := add("skill_level", profile.CookingSkillLevel); err != nil {
		return err
	}
	for _, value := range profile.KitchenEquipment {
		if err := add("equipment", value); err != nil {
			return err
		}
	}
	if profile.HealthProfileConsent {
		if err := add("health_consent", "granted"); err != nil {
			return err
		}
		if err := add("health_height", profile.HealthHeight); err != nil {
			return err
		}
		if err := add("health_weight", profile.HealthWeight); err != nil {
			return err
		}
		if err := add("health_age", profile.HealthAge); err != nil {
			return err
		}
		if err := add("health_gender", profile.HealthGender); err != nil {
			return err
		}
		if err := add("health_activity_level", profile.HealthActivityLevel); err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLiteStore) insertIngredients(ctx context.Context, tx *sql.Tx, userID int64, profile Profile, nowRaw string) error {
	for _, ingredient := range profile.WhatIHave {
		ingredient = normalizeIngredient(ingredient)
		if ingredient.Name == "" {
			continue
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO ingredients(user_id, name, quantity_text, updated_at)
			VALUES(?, ?, ?, ?)
		`, userID, ingredient.Name, nullableString(ingredient.Quantity), nowRaw)
		if err != nil {
			return fmt.Errorf("insert ingredient %q: %w", ingredient.Name, err)
		}
	}
	return nil
}

func (s *SQLiteStore) insertMeals(ctx context.Context, tx *sql.Tx, userID int64, profile Profile) error {
	for _, meal := range profile.WhatIAteRecently {
		meal.Text = cleanFact(meal.Text)
		if meal.Text == "" || meal.At.IsZero() {
			continue
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO cooked_meals(user_id, meal_name, cooked_at)
			VALUES(?, ?, ?)
		`, userID, meal.Text, formatSQLiteTime(meal.At))
		if err != nil {
			return fmt.Errorf("insert cooked meal %q: %w", meal.Text, err)
		}
	}
	return nil
}

func sqliteDSN(path string) string {
	return fmt.Sprintf("file:%s?_foreign_keys=on&_busy_timeout=5000", path)
}

func rollback(tx *sql.Tx) {
	if tx != nil {
		_ = tx.Rollback()
	}
}

func formatSQLiteTime(value time.Time) string {
	return value.UTC().Format(sqliteTimeFormat)
}

func parseSQLiteTime(value string) (time.Time, error) {
	parsed, err := time.Parse(sqliteTimeFormat, value)
	if err == nil {
		return parsed, nil
	}
	return time.Parse("2006-01-02 15:04:05", value)
}

func nullableString(value string) any {
	value = cleanFact(value)
	if value == "" {
		return nil
	}
	return value
}
