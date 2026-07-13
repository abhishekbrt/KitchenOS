package memory

import (
	"context"
	"database/sql"
	"encoding/base64"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kitchenos/internal/agent"
	"kitchenos/internal/profile"
)

const testKey = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="

func TestOpenRejectsInvalidKey(t *testing.T) {
	if _, err := Open(filepath.Join(t.TempDir(), "memory.db"), "invalid"); err == nil {
		t.Fatal("Open() error = nil, want invalid key error")
	}
	decoded, err := base64.StdEncoding.DecodeString(testKey)
	if err != nil || len(decoded) != 32 {
		t.Fatal("test key is invalid")
	}
}

func TestTransactionStagesAndCommitsEncryptedMemory(t *testing.T) {
	store := testStore(t)
	transaction := NewTransaction(store)
	req := agent.RunRequest{RunID: "run-1", SessionID: "whatsapp:12025550101", InputID: "message-1", Input: []agent.Message{{Role: agent.RoleUser, Content: "I am vegetarian"}}}
	start, err := transaction.Begin(context.Background(), req)
	if err != nil || start.Completed {
		t.Fatalf("Begin() start=%#v err=%v", start, err)
	}
	if err := transaction.Stage(req.RunID, Change{Operation: Operation{Name: OpAddDietaryPreference, Value: "vegetarian", Evidence: "I am vegetarian"}}); err != nil {
		t.Fatalf("Stage() error = %v", err)
	}
	if err := transaction.Commit(context.Background(), req, agent.Message{Role: agent.RoleAssistant, Content: "Noted"}); err != nil {
		t.Fatalf("Commit() error = %v", err)
	}
	store.mu.Lock()
	snapshot, err := store.snapshot(context.Background(), nil, store.ownerKey(req.SessionID))
	store.mu.Unlock()
	if err != nil {
		t.Fatalf("snapshot() error = %v", err)
	}
	if len(snapshot.DietaryPreferences) != 1 || snapshot.DietaryPreferences[0] != "vegetarian" {
		t.Fatalf("snapshot = %#v", snapshot)
	}
	var payload string
	if err := store.db.QueryRow(`SELECT CAST(payload AS TEXT) FROM kitchen_snapshots LIMIT 1`).Scan(&payload); err != nil {
		t.Fatalf("read payload: %v", err)
	}
	if strings.Contains(payload, "vegetarian") {
		t.Fatalf("snapshot payload contains plaintext: %q", payload)
	}
	start, err = transaction.Begin(context.Background(), req)
	if err != nil || !start.Completed {
		t.Fatalf("duplicate Begin() start=%#v err=%v", start, err)
	}
}

func TestTransactionRejectsInventedEvidenceAndRollsBack(t *testing.T) {
	store := testStore(t)
	transaction := NewTransaction(store)
	req := agent.RunRequest{RunID: "run-1", SessionID: "whatsapp:12025550101", InputID: "message-1", Input: []agent.Message{{Role: agent.RoleUser, Content: "I like dosa"}}}
	if _, err := transaction.Begin(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if err := transaction.Stage(req.RunID, Change{Operation: Operation{Name: OpAddDietaryPreference, Value: "vegetarian", Evidence: "I am vegetarian"}}); err == nil {
		t.Fatal("Stage() error = nil, want evidence failure")
	}
	transaction.Rollback(context.Background(), req)
	store.mu.Lock()
	defer store.mu.Unlock()
	var count int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM inbound_receipts`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("receipts = %d, want 0", count)
	}
}

func TestContextOmitsExpiredHealthAndStalePantry(t *testing.T) {
	store := testStore(t)
	store.now = func() time.Time { return time.Date(2026, 7, 10, 0, 0, 0, 0, time.UTC) }
	transaction := NewTransaction(store)
	req := agent.RunRequest{RunID: "run-1", SessionID: "whatsapp:12025550101", InputID: "message-1", Input: []agent.Message{{Role: agent.RoleUser, Content: "remember my weight is 70 kg and I have tomato"}}}
	if _, err := transaction.Begin(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	for _, operation := range []Operation{
		{Name: OpGrantHealthConsent, Evidence: "remember my weight is 70 kg"},
		{Name: OpSetHealthWeight, Value: "70 kg", Evidence: "my weight is 70 kg"},
		{Name: OpUpsertPantryItem, Value: "tomato", Evidence: "I have tomato"},
	} {
		if err := transaction.Stage(req.RunID, Change{Operation: operation}); err != nil {
			t.Fatal(err)
		}
	}
	if err := transaction.Commit(context.Background(), req, agent.Message{}); err != nil {
		t.Fatal(err)
	}
	store.now = func() time.Time { return time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC) }
	messages, err := NewContextProvider(store).ContextMessages(context.Background(), agent.RunRequest{SessionID: req.SessionID, Input: []agent.Message{{Role: agent.RoleUser, Content: "what should I cook"}}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(messages[1].Content, "70 kg") || strings.Contains(messages[1].Content, "tomato") {
		t.Fatalf("expired context = %q", messages[1].Content)
	}
}

func TestCommandsConfirmDeletion(t *testing.T) {
	store := testStore(t)
	transaction := NewTransaction(store)
	req := agent.RunRequest{RunID: "run-1", SessionID: "whatsapp:12025550101", InputID: "message-1", Input: []agent.Message{{Role: agent.RoleUser, Content: "I am vegetarian"}}}
	if _, err := transaction.Begin(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if err := transaction.Stage(req.RunID, Change{Operation: Operation{Name: OpAddDietaryPreference, Value: "vegetarian", Evidence: "I am vegetarian"}}); err != nil {
		t.Fatal(err)
	}
	if err := transaction.Commit(context.Background(), req, agent.Message{}); err != nil {
		t.Fatal(err)
	}
	commands := NewCommands(store, nil)
	handled, reply, err := commands.Handle(context.Background(), req.SessionID, "command-1", "/delete-my-data")
	if err != nil || !handled || !strings.Contains(reply, "/confirm-delete ") {
		t.Fatalf("delete command handled=%v reply=%q err=%v", handled, reply, err)
	}
	token := strings.TrimPrefix(strings.Split(reply, " within")[0], "This will erase your saved kitchen memory. Reply /confirm-delete ")
	handled, reply, err = commands.Handle(context.Background(), req.SessionID, "command-2", "/confirm-delete "+token)
	if err != nil || !handled || !strings.Contains(reply, "deleted") {
		t.Fatalf("confirm command handled=%v reply=%q err=%v", handled, reply, err)
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	var count int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM kitchen_snapshots`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("snapshots = %d, want 0", count)
	}
}

func TestOpenMigratesLegacyProfileAndPurgesChat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	legacy, err := profile.NewSQLiteStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := legacy.Update(context.Background(), "whatsapp:12025550101", func(p *profile.Profile) error {
		p.DietaryPreferences = []string{"vegetarian"}
		p.WhatIHave = profile.IngredientList{{Name: "tomato", Quantity: "2 kg"}}
		p.HealthProfileConsent = true
		p.HealthWeight = "70 kg"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	legacySessions := profile.NewSQLiteSessionStore(legacy, 20)
	if err := legacySessions.Save(context.Background(), "whatsapp:12025550101", []agent.Message{{Role: agent.RoleUser, Content: "my private health detail"}}); err != nil {
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := Open(path, testKey)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	store.mu.Lock()
	snapshot, err := store.snapshot(context.Background(), nil, store.ownerKey("whatsapp:12025550101"))
	store.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.DietaryPreferences) != 1 || snapshot.DietaryPreferences[0] != "vegetarian" {
		t.Fatalf("migrated snapshot = %#v", snapshot)
	}
	if snapshot.HealthProfileConsent || snapshot.HealthWeight != "" {
		t.Fatalf("legacy health must require fresh consent: %#v", snapshot)
	}
	if len(snapshot.WhatIHave) != 1 || snapshot.WhatIHave[0].Quantity != "" {
		t.Fatalf("legacy pantry must be stale: %#v", snapshot.WhatIHave)
	}
	var count int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'chat_messages'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("legacy chat_messages table remains")
	}
}

func TestOpenUpgradesInlineMemorySchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "inline-memory.db")
	key, err := base64.StdEncoding.DecodeString(testKey)
	if err != nil {
		t.Fatal(err)
	}
	confirmedAt := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	encoder := &Store{key: key, now: func() time.Time { return confirmedAt }}
	nonce, payload, err := encoder.encrypt("owner", profile.Profile{
		Version: 1, PantryConfirmedAt: confirmedAt,
		WhatIHave:            profile.IngredientList{{Name: "tomato"}},
		HealthProfileConsent: true, HealthConfirmedAt: confirmedAt, HealthWeight: "70 kg",
	})
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	statements := []string{
		`CREATE TABLE memory_schema (version INTEGER NOT NULL)`,
		`INSERT INTO memory_schema(version) VALUES(2)`,
		`CREATE TABLE kitchen_snapshots (owner_key TEXT PRIMARY KEY, nonce BLOB NOT NULL, payload BLOB NOT NULL, key_version INTEGER NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE kitchen_events (id TEXT PRIMARY KEY, owner_key TEXT NOT NULL, source_hash TEXT NOT NULL, nonce BLOB NOT NULL, payload BLOB NOT NULL, key_version INTEGER NOT NULL, created_at TEXT NOT NULL, expires_at TEXT)`,
		`CREATE TABLE inbound_receipts (owner_key TEXT NOT NULL, source_hash TEXT NOT NULL, created_at TEXT NOT NULL, PRIMARY KEY(owner_key, source_hash))`,
		`INSERT INTO kitchen_events(id, owner_key, source_hash, nonce, payload, key_version, created_at) VALUES('event', 'owner', 'source', X'00', X'01', 1, '2026-07-10T00:00:00Z')`,
		`INSERT INTO inbound_receipts(owner_key, source_hash, created_at) VALUES('owner', 'source', '2026-07-10T00:00:00Z')`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			_ = db.Close()
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO kitchen_snapshots(owner_key, nonce, payload, key_version, updated_at) VALUES('owner', ?, ?, 1, '2026-07-10T00:00:00Z')`, nonce, payload); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := Open(path, testKey)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	for _, table := range []string{"kitchen_snapshots", "inbound_receipts"} {
		var count int
		if err := store.db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("%s count = %d, want 1", table, count)
		}
	}
	var eventCount int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM kitchen_events`).Scan(&eventCount); err != nil {
		t.Fatal(err)
	}
	if eventCount != 0 {
		t.Fatalf("kitchen_events count = %d, want discarded legacy events", eventCount)
	}
	snapshot, err := store.snapshot(context.Background(), nil, "owner")
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Version != profile.Version || len(snapshot.WhatIHave) != 1 || snapshot.WhatIHave[0].ConfirmedAt != confirmedAt || snapshot.HealthWeightConfirmedAt != confirmedAt || snapshot.HealthConsentExpiresAt != confirmedAt.Add(healthConsentRetention) {
		t.Fatalf("migrated snapshot = %#v", snapshot)
	}
	var markerCount, migrationCount int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'memory_schema'`).Scan(&markerCount); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE namespace = 'memory' AND version = 1`).Scan(&migrationCount); err != nil {
		t.Fatal(err)
	}
	if markerCount != 0 || migrationCount != 1 {
		t.Fatalf("marker=%d migrations=%d, want 0/1", markerCount, migrationCount)
	}
}

func TestOpenRekeysV2EventsPerOwner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v2-memory.db")
	key, err := base64.StdEncoding.DecodeString(testKey)
	if err != nil {
		t.Fatal(err)
	}
	encoder := &Store{key: key, now: time.Now}
	owner := "owner-key"
	oldChange := Change{Operation: Operation{Name: OpSetHousehold, Value: "two people", Evidence: "two people"}}
	oldNonce, oldPayload, err := encoder.encrypt(owner, oldChange)
	if err != nil {
		t.Fatal(err)
	}
	change := Change{Operation: Operation{Name: OpSetHousehold, Value: "four people", Evidence: "four people"}}
	nonce, payload, err := encoder.encrypt(owner, change)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	statements := []string{
		`CREATE TABLE schema_migrations (namespace TEXT NOT NULL, version INTEGER NOT NULL, name TEXT NOT NULL, applied_at TEXT NOT NULL, PRIMARY KEY(namespace, version))`,
		`INSERT INTO schema_migrations(namespace, version, name, applied_at) VALUES('memory', 1, 'v1', '2026-07-10T00:00:00Z'), ('memory', 2, 'v2', '2026-07-10T00:00:00Z')`,
		`CREATE TABLE kitchen_snapshots (owner_key TEXT PRIMARY KEY, nonce BLOB NOT NULL, payload BLOB NOT NULL, key_version INTEGER NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE kitchen_events (id TEXT PRIMARY KEY, owner_key TEXT NOT NULL, source_hash TEXT NOT NULL, nonce BLOB NOT NULL, payload BLOB NOT NULL, key_version INTEGER NOT NULL, created_at TEXT NOT NULL, expires_at TEXT, item_key TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE inbound_receipts (owner_key TEXT NOT NULL, source_hash TEXT NOT NULL, created_at TEXT NOT NULL, PRIMARY KEY(owner_key, source_hash))`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			_ = db.Close()
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO kitchen_events(id, owner_key, item_key, source_hash, nonce, payload, key_version, created_at) VALUES('event-1', ?, 'legacy-global-key', 'source-1', ?, ?, 1, '2026-07-09T00:00:00Z'), ('event-2', ?, 'legacy-global-key', 'source-2', ?, ?, 1, '2026-07-10T00:00:00Z')`, owner, oldNonce, oldPayload, owner, nonce, payload); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := Open(path, testKey)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	var count int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM kitchen_events`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("migrated singleton event count = %d, want 1", count)
	}
	var itemKey string
	var storedNonce, storedPayload []byte
	if err := store.db.QueryRow(`SELECT item_key, nonce, payload FROM kitchen_events`).Scan(&itemKey, &storedNonce, &storedPayload); err != nil {
		t.Fatal(err)
	}
	want := store.itemKey(owner, change.Operation.itemIdentity())
	if itemKey != want || itemKey == "legacy-global-key" {
		t.Fatalf("migrated item_key = %q, want %q", itemKey, want)
	}
	var storedChange Change
	if err := store.decrypt(owner, storedNonce, storedPayload, &storedChange); err != nil {
		t.Fatal(err)
	}
	if storedChange.Operation.Value != "four people" {
		t.Fatalf("migrated current event = %#v", storedChange.Operation)
	}
}

func testStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "memory.db"), testKey)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})
	return store
}
