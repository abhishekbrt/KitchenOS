// Package memory stores encrypted, typed kitchen memory.
package memory

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "github.com/mattn/go-sqlite3"

	"kitchenos/internal/profile"
	"kitchenos/internal/sqlitemigrate"
)

const (
	keyVersion             = 1
	mealRetention          = 90 * 24 * time.Hour
	pantryFreshness        = 14 * 24 * time.Hour
	pantryRetention        = 30 * 24 * time.Hour
	healthFreshness        = 90 * 24 * time.Hour
	healthRetention        = 180 * 24 * time.Hour
	healthConsentRetention = 365 * 24 * time.Hour
	receiptRetention       = 7 * 24 * time.Hour
)

//go:embed migrations/001_initial_schema.sql
var initialSchemaMigration string

//go:embed migrations/002_itemized_events.sql
var itemizedEventsMigration string

//go:embed migrations/003_delivery_and_owner_keys.sql
var deliveryAndOwnerKeysMigration string

//go:embed migrations/004_telegram_access.sql
var telegramAccessMigration string

// Store is the encrypted durable source of truth for one-chat kitchens.
type Store struct {
	db  *sql.DB
	key []byte
	now func() time.Time
	mu  sync.Mutex
}

// Open validates key and opens the encrypted kitchen-memory database.
func Open(path, encodedKey string) (*Store, error) {
	key, err := decodeKey(encodedKey)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("memory database path is required")
	}
	if err := prepareSQLitePath(path); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite3", fmt.Sprintf("file:%s?_foreign_keys=on&_busy_timeout=5000&_secure_delete=on", path))
	if err != nil {
		return nil, fmt.Errorf("open memory database: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.PingContext(context.Background()); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("initialize memory database: %w", err)
	}
	if err := restrictSQLiteFiles(path); err != nil {
		_ = db.Close()
		return nil, err
	}
	if _, err := db.ExecContext(context.Background(), `PRAGMA secure_delete = ON`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("enable secure memory deletion: %w", err)
	}
	if err := checkpointAndUseDeleteJournal(context.Background(), db); err != nil {
		_ = db.Close()
		return nil, err
	}
	legacyPlaintext, err := hasLegacyPlaintextTables(context.Background(), db)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	store := &Store{db: db, key: key, now: time.Now}
	if err := store.migrate(context.Background()); err != nil {
		_ = db.Close()
		return nil, err
	}
	if legacyPlaintext {
		if _, err := db.ExecContext(context.Background(), `VACUUM`); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("vacuum migrated plaintext memory: %w", err)
		}
	}
	if err := checkpointSQLite(context.Background(), db); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := restrictSQLiteFiles(path); err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}

func prepareSQLitePath(path string) error {
	dir := filepath.Dir(path)
	if dir != "." {
		_, statErr := os.Stat(dir)
		created := errors.Is(statErr, os.ErrNotExist)
		if statErr != nil && !created {
			return fmt.Errorf("inspect memory database directory: %w", statErr)
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create memory database directory: %w", err)
		}
		if created {
			if err := os.Chmod(dir, 0o700); err != nil {
				return fmt.Errorf("restrict memory database directory: %w", err)
			}
		}
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("create restricted memory database: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close restricted memory database: %w", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("restrict memory database file: %w", err)
	}
	return restrictSQLiteFiles(path)
}

func restrictSQLiteFiles(path string) error {
	for _, candidate := range []string{path, path + "-wal", path + "-shm", path + "-journal"} {
		if err := os.Chmod(candidate, 0o600); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("restrict SQLite file %s: %w", filepath.Base(candidate), err)
		}
	}
	return nil
}

func checkpointAndUseDeleteJournal(ctx context.Context, db *sql.DB) error {
	if err := checkpointSQLite(ctx, db); err != nil {
		return err
	}
	var mode string
	if err := db.QueryRowContext(ctx, `PRAGMA journal_mode = DELETE`).Scan(&mode); err != nil {
		return fmt.Errorf("switch memory database to DELETE journal mode: %w", err)
	}
	if !strings.EqualFold(mode, "delete") {
		return fmt.Errorf("memory database journal mode is %q, want delete", mode)
	}
	return nil
}

func checkpointSQLite(ctx context.Context, db *sql.DB) error {
	var busy, logFrames, checkpointed int
	if err := db.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &logFrames, &checkpointed); err != nil {
		return fmt.Errorf("checkpoint memory database WAL: %w", err)
	}
	if busy != 0 {
		return fmt.Errorf("checkpoint memory database WAL: %d busy readers", busy)
	}
	return nil
}

func hasLegacyPlaintextTables(ctx context.Context, db *sql.DB) (bool, error) {
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name IN ('users', 'chat_messages', 'user_memories', 'ingredients', 'cooked_meals')`).Scan(&count); err != nil {
		return false, fmt.Errorf("check legacy plaintext tables: %w", err)
	}
	return count > 0, nil
}

func decodeKey(value string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(value))
	if err != nil || len(key) != 32 {
		return nil, errors.New("KITCHENOS_MEMORY_ENCRYPTION_KEY must be base64-encoded 32 bytes")
	}
	return key, nil
}

// Close closes the underlying SQLite database.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) migrate(ctx context.Context) error {
	return sqlitemigrate.Apply(ctx, s.db, "memory", []sqlitemigrate.Migration{
		{Version: 1, Name: "initial encrypted memory schema", SQL: initialSchemaMigration, Apply: s.migrateLegacy},
		{Version: 2, Name: "itemized encrypted memory events", SQL: itemizedEventsMigration},
		{Version: 3, Name: "delivery outbox and owner-bound item keys", SQL: deliveryAndOwnerKeysMigration, Apply: s.rekeyEventsByOwner},
		{Version: 4, Name: "telegram access requests and grants", SQL: telegramAccessMigration},
	})
}

func (s *Store) migrateLegacy(ctx context.Context, tx *sql.Tx) error {
	var markerCount int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'memory_schema'`).Scan(&markerCount); err != nil {
		return fmt.Errorf("check inline memory schema marker: %w", err)
	}
	if markerCount > 0 {
		var version int
		if err := tx.QueryRowContext(ctx, `SELECT version FROM memory_schema LIMIT 1`).Scan(&version); err != nil {
			return fmt.Errorf("load inline memory schema version: %w", err)
		}
		if version != 2 {
			return fmt.Errorf("unsupported inline memory schema version %d", version)
		}
		if _, err := tx.ExecContext(ctx, `DROP TABLE memory_schema`); err != nil {
			return fmt.Errorf("remove inline memory schema marker: %w", err)
		}
		return nil
	}
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'users'`).Scan(&exists); err != nil {
		return fmt.Errorf("check legacy profile tables: %w", err)
	}
	if exists == 0 {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, session_id_hash FROM users`)
	if err != nil {
		return fmt.Errorf("load legacy users: %w", err)
	}
	type legacyUser struct {
		id          int64
		sessionHash string
	}
	users := make([]legacyUser, 0)
	for rows.Next() {
		var id int64
		var sessionHash string
		if err := rows.Scan(&id, &sessionHash); err != nil {
			return fmt.Errorf("scan legacy user: %w", err)
		}
		users = append(users, legacyUser{id: id, sessionHash: sessionHash})
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate legacy users: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close legacy users: %w", err)
	}
	for _, user := range users {
		profile, err := s.loadLegacyProfile(ctx, tx, user.id)
		if err != nil {
			return err
		}
		for i := range profile.WhatIHave {
			profile.WhatIHave[i].Quantity = ""
		}
		profile.HealthProfileConsent = false
		profile.HealthHeight, profile.HealthWeight, profile.HealthAge = "", "", ""
		profile.HealthGender, profile.HealthActivityLevel = "", ""
		owner := s.ownerKeyFromHash(user.sessionHash)
		if err := s.saveSnapshot(ctx, tx, owner, profile); err != nil {
			return fmt.Errorf("migrate legacy profile: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `PRAGMA secure_delete = ON`); err != nil {
		return fmt.Errorf("enable secure delete: %w", err)
	}
	for _, table := range []string{"chat_messages", "user_memories", "ingredients", "cooked_meals", "users"} {
		if _, err := tx.ExecContext(ctx, `DROP TABLE IF EXISTS `+table); err != nil {
			return fmt.Errorf("remove legacy %s: %w", table, err)
		}
	}
	return nil
}

func (s *Store) loadLegacyProfile(ctx context.Context, tx *sql.Tx, userID int64) (profile.Profile, error) {
	var p profile.Profile
	rows, err := tx.QueryContext(ctx, `SELECT category, value FROM user_memories WHERE user_id = ? ORDER BY id`, userID)
	if err != nil {
		return p, fmt.Errorf("load legacy memories: %w", err)
	}
	for rows.Next() {
		var category, value string
		if err := rows.Scan(&category, &value); err != nil {
			_ = rows.Close()
			return p, fmt.Errorf("scan legacy memory: %w", err)
		}
		switch category {
		case "household":
			p.Household = value
		case "dietary_rule":
			p.DietaryPreferences = append(p.DietaryPreferences, value)
		case "preference":
			p.FoodPreferences = append(p.FoodPreferences, value)
		case "goal":
			p.Goals = append(p.Goals, value)
		case "dislike":
			p.WhatICantEat = append(p.WhatICantEat, value)
		case "time_preference":
			p.CookingTimePreference = value
		case "skill_level":
			p.CookingSkillLevel = value
		case "equipment":
			p.KitchenEquipment = append(p.KitchenEquipment, value)
		}
	}
	if err := rows.Close(); err != nil {
		return p, fmt.Errorf("close legacy memory rows: %w", err)
	}
	ingredients, err := tx.QueryContext(ctx, `SELECT name, COALESCE(quantity_text, ''), updated_at FROM ingredients WHERE user_id = ?`, userID)
	if err != nil {
		return p, fmt.Errorf("load legacy ingredients: %w", err)
	}
	for ingredients.Next() {
		var name, quantity, confirmedRaw string
		if err := ingredients.Scan(&name, &quantity, &confirmedRaw); err != nil {
			_ = ingredients.Close()
			return p, fmt.Errorf("scan legacy ingredient: %w", err)
		}
		confirmedAt, err := time.Parse(time.RFC3339Nano, confirmedRaw)
		if err != nil {
			confirmedAt, _ = time.Parse("2006-01-02 15:04:05", confirmedRaw)
		}
		p.WhatIHave = append(p.WhatIHave, profile.Ingredient{Name: name, Quantity: quantity, ConfirmedAt: confirmedAt})
	}
	if err := ingredients.Close(); err != nil {
		return p, fmt.Errorf("close legacy ingredient rows: %w", err)
	}
	meals, err := tx.QueryContext(ctx, `SELECT meal_name, cooked_at FROM cooked_meals WHERE user_id = ? ORDER BY cooked_at DESC`, userID)
	if err != nil {
		return p, fmt.Errorf("load legacy meals: %w", err)
	}
	cutoff := s.now().Add(-mealRetention)
	for meals.Next() {
		var name, atRaw string
		if err := meals.Scan(&name, &atRaw); err != nil {
			_ = meals.Close()
			return p, fmt.Errorf("scan legacy meal: %w", err)
		}
		at, err := time.Parse(time.RFC3339Nano, atRaw)
		if err != nil {
			continue
		}
		if at.After(cutoff) {
			p.WhatIAteRecently = append(p.WhatIAteRecently, profile.RecentMeal{Text: name, At: at})
		}
	}
	if err := meals.Close(); err != nil {
		return p, fmt.Errorf("close legacy meal rows: %w", err)
	}
	return p, nil
}

func (s *Store) ownerKey(sessionID string) string {
	sum := sha256.Sum256([]byte(sessionID))
	return s.ownerKeyFromHash(hex.EncodeToString(sum[:]))
}

func (s *Store) ownerKeyFromHash(sessionHash string) string {
	mac := hmac.New(sha256.New, s.key)
	_, _ = mac.Write([]byte("kitchenos-owner-v1:" + sessionHash))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Store) sourceHash(sourceID string) string {
	mac := hmac.New(sha256.New, s.key)
	_, _ = mac.Write([]byte("kitchenos-source-v1:" + sourceID))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Store) itemKey(owner, identity string) string {
	mac := hmac.New(sha256.New, s.key)
	_, _ = mac.Write([]byte("kitchenos-item-v2:" + owner + ":" + identity))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Store) rekeyEventsByOwner(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, owner_key, nonce, payload FROM kitchen_events ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return fmt.Errorf("load events for owner-key migration: %w", err)
	}
	type storedEvent struct {
		id, owner      string
		nonce, payload []byte
	}
	var events []storedEvent
	for rows.Next() {
		var event storedEvent
		if err := rows.Scan(&event.id, &event.owner, &event.nonce, &event.payload); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan event for owner-key migration: %w", err)
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("iterate events for owner-key migration: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close events for owner-key migration: %w", err)
	}
	seenSingletons := make(map[string]struct{})
	for _, event := range events {
		var change Change
		if err := s.decrypt(event.owner, event.nonce, event.payload, &change); err != nil {
			return fmt.Errorf("decrypt event for owner-key migration: %w", err)
		}
		itemKey := s.itemKey(event.owner, change.Operation.itemIdentity())
		singletonKey := event.owner + "\x00" + itemKey
		if !change.Operation.appendHistory() {
			if _, seen := seenSingletons[singletonKey]; seen {
				if _, err := tx.ExecContext(ctx, `DELETE FROM kitchen_events WHERE id = ?`, event.id); err != nil {
					return fmt.Errorf("remove superseded event during owner-key migration: %w", err)
				}
				continue
			}
			seenSingletons[singletonKey] = struct{}{}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE kitchen_events SET item_key = ? WHERE id = ?`, itemKey, event.id); err != nil {
			return fmt.Errorf("save owner-bound event key: %w", err)
		}
	}
	return nil
}

func (s *Store) encrypt(owner string, value any) ([]byte, []byte, error) {
	plain, err := json.Marshal(value)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal encrypted memory: %w", err)
	}
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return nil, nil, fmt.Errorf("create memory cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, fmt.Errorf("create memory gcm: %w", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, nil, fmt.Errorf("generate memory nonce: %w", err)
	}
	return nonce, gcm.Seal(nil, nonce, plain, []byte(owner)), nil
}

func (s *Store) decrypt(owner string, nonce, payload []byte, value any) error {
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return fmt.Errorf("create memory cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return fmt.Errorf("create memory gcm: %w", err)
	}
	plain, err := gcm.Open(nil, nonce, payload, []byte(owner))
	if err != nil {
		return fmt.Errorf("decrypt memory record: %w", err)
	}
	if err := json.Unmarshal(plain, value); err != nil {
		return fmt.Errorf("decode memory record: %w", err)
	}
	return nil
}

func (s *Store) snapshot(ctx context.Context, tx *sql.Tx, owner string) (profile.Profile, error) {
	query := `SELECT nonce, payload FROM kitchen_snapshots WHERE owner_key = ?`
	var nonce, payload []byte
	var err error
	if tx != nil {
		err = tx.QueryRowContext(ctx, query, owner).Scan(&nonce, &payload)
	} else {
		err = s.db.QueryRowContext(ctx, query, owner).Scan(&nonce, &payload)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return profile.Profile{}, nil
	}
	if err != nil {
		return profile.Profile{}, fmt.Errorf("load kitchen snapshot: %w", err)
	}
	var p profile.Profile
	if err := s.decrypt(owner, nonce, payload, &p); err != nil {
		return profile.Profile{}, err
	}
	profile.NormalizeProfile(&p, "", s.now().UTC())
	return p, nil
}

func (s *Store) saveSnapshot(ctx context.Context, tx *sql.Tx, owner string, p profile.Profile) error {
	nonce, payload, err := s.encrypt(owner, p)
	if err != nil {
		return err
	}
	query := `INSERT INTO kitchen_snapshots(owner_key, nonce, payload, key_version, updated_at) VALUES(?, ?, ?, ?, ?) ON CONFLICT(owner_key) DO UPDATE SET nonce=excluded.nonce, payload=excluded.payload, key_version=excluded.key_version, updated_at=excluded.updated_at`
	args := []any{owner, nonce, payload, keyVersion, s.now().UTC().Format(time.RFC3339Nano)}
	if tx != nil {
		_, err = tx.ExecContext(ctx, query, args...)
	} else {
		_, err = s.db.ExecContext(ctx, query, args...)
	}
	if err != nil {
		return fmt.Errorf("save kitchen snapshot: %w", err)
	}
	return nil
}
