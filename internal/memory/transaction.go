package memory

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"kitchenos/internal/agent"
	"kitchenos/internal/profile"
)

// Transaction stages model-proposed changes and commits them only after a
// completed agent response.
type Transaction struct {
	store *Store
	mu    sync.Mutex
	runs  map[string]*pendingRun
}

type pendingRun struct {
	owner      string
	sourceHash string
	sourceText string
	changes    []Change
}

// Change is a typed kitchen-memory update with source evidence.
type Change struct {
	Operation Operation `json:"operation"`
}

var _ agent.RunTransaction = (*Transaction)(nil)

// NewTransaction creates a run transaction backed by store.
func NewTransaction(store *Store) *Transaction {
	return &Transaction{store: store, runs: make(map[string]*pendingRun)}
}

// Begin rejects already committed transport input IDs before model execution.
func (t *Transaction) Begin(ctx context.Context, req agent.RunRequest) (agent.RunTransactionStart, error) {
	if t == nil || t.store == nil || req.SessionID == "" || req.InputID == "" {
		return agent.RunTransactionStart{}, nil
	}
	if err := ctx.Err(); err != nil {
		return agent.RunTransactionStart{}, err
	}
	owner := t.store.ownerKey(req.SessionID)
	sourceHash := t.store.sourceHash(req.InputID)
	t.store.mu.Lock()
	var replyNonce, replyPayload []byte
	var deliveredAt sql.NullString
	err := t.store.db.QueryRowContext(ctx, `SELECT reply_nonce, reply_payload, delivered_at FROM inbound_receipts WHERE owner_key = ? AND source_hash = ?`, owner, sourceHash).Scan(&replyNonce, &replyPayload, &deliveredAt)
	t.store.mu.Unlock()
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	} else if err == nil {
		if deliveredAt.Valid || len(replyNonce) == 0 || len(replyPayload) == 0 {
			return agent.RunTransactionStart{Completed: true}, nil
		}
		var output agent.Message
		if err := t.store.decrypt(owner, replyNonce, replyPayload, &output); err != nil {
			return agent.RunTransactionStart{}, fmt.Errorf("load pending reply: %w", err)
		}
		return agent.RunTransactionStart{Completed: true, Output: output}, nil
	}
	if err != nil {
		return agent.RunTransactionStart{}, fmt.Errorf("check input receipt: %w", err)
	}
	sourceText := ""
	for _, message := range req.Input {
		if message.Role == agent.RoleUser {
			sourceText = strings.TrimSpace(message.Content)
			break
		}
	}
	t.mu.Lock()
	t.runs[req.RunID] = &pendingRun{owner: owner, sourceHash: sourceHash, sourceText: sourceText}
	t.mu.Unlock()
	return agent.RunTransactionStart{}, nil
}

// Stage validates evidence against the current user message and holds a
// proposed mutation in RAM until Commit.
func (t *Transaction) Stage(runID string, change Change) error {
	if t == nil {
		return errors.New("memory transaction is not configured")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	pending := t.runs[runID]
	if pending == nil {
		return errors.New("memory update has no active run")
	}
	if err := change.Operation.validate(pending.sourceText); err != nil {
		return err
	}
	pending.changes = append(pending.changes, change)
	return nil
}

// Commit writes the receipt, encrypted events, and encrypted snapshot in one
// SQLite transaction after the runner has a final answer.
func (t *Transaction) Commit(ctx context.Context, req agent.RunRequest, output agent.Message) error {
	if t == nil || t.store == nil || req.SessionID == "" || req.InputID == "" {
		return nil
	}
	t.mu.Lock()
	pending := t.runs[req.RunID]
	delete(t.runs, req.RunID)
	t.mu.Unlock()
	if pending == nil {
		return nil
	}
	t.store.mu.Lock()
	defer t.store.mu.Unlock()
	tx, err := t.store.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin memory commit: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	replyNonce, replyPayload, err := t.store.encrypt(pending.owner, output)
	if err != nil {
		return fmt.Errorf("encrypt pending reply: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO inbound_receipts(owner_key, source_hash, reply_nonce, reply_payload, created_at) VALUES(?, ?, ?, ?, ?)`, pending.owner, pending.sourceHash, replyNonce, replyPayload, t.store.now().UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("record processed input: %w", err)
	}
	p, err := t.store.snapshot(ctx, tx, pending.owner)
	if err != nil {
		return err
	}
	now := t.store.now().UTC()
	for _, change := range pending.changes {
		if err := t.store.applyOperationTx(ctx, tx, pending.owner, pending.sourceHash, req.SessionID, &p, change.Operation, now); err != nil {
			return err
		}
	}
	trimMeals(&p, t.store.now())
	if err := t.store.saveSnapshot(ctx, tx, pending.owner, p); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM inbound_receipts WHERE created_at < ?`, t.store.now().Add(-receiptRetention).UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("expire input receipts: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit kitchen memory: %w", err)
	}
	return nil
}

// MarkDelivered records successful transport delivery for a completed input.
func (t *Transaction) MarkDelivered(ctx context.Context, sessionID, inputID string) error {
	if t == nil || t.store == nil || sessionID == "" || inputID == "" {
		return errors.New("delivery receipt is not configured")
	}
	owner := t.store.ownerKey(sessionID)
	sourceHash := t.store.sourceHash(inputID)
	t.store.mu.Lock()
	result, err := t.store.db.ExecContext(ctx, `UPDATE inbound_receipts SET delivered_at = ?, reply_nonce = NULL, reply_payload = NULL WHERE owner_key = ? AND source_hash = ?`, t.store.now().UTC().Format(time.RFC3339Nano), owner, sourceHash)
	t.store.mu.Unlock()
	if err != nil {
		return fmt.Errorf("mark reply delivered: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read delivered receipt result: %w", err)
	}
	if rows != 1 {
		return errors.New("pending delivery receipt was not found")
	}
	return nil
}

// Rollback discards staged data after a failed agent run.
func (t *Transaction) Rollback(_ context.Context, req agent.RunRequest) {
	if t == nil {
		return
	}
	t.mu.Lock()
	delete(t.runs, req.RunID)
	t.mu.Unlock()
}

func eventExpiry(operation Operation, now time.Time) any {
	switch operation.Name {
	case OpAddRecentMeal, OpRemoveRecentMeal:
		return now.Add(mealRetention).Format(time.RFC3339Nano)
	case OpUpsertPantryItem, OpRemovePantryItem:
		return now.Add(pantryRetention).Format(time.RFC3339Nano)
	case OpSetHealthHeight, OpSetHealthWeight, OpSetHealthAge, OpSetHealthGender, OpSetHealthActivity:
		return now.Add(healthRetention).Format(time.RFC3339Nano)
	case OpAddWeightCheckIn:
		return now.Add(365 * 24 * time.Hour).Format(time.RFC3339Nano)
	case OpGrantHealthConsent:
		return now.Add(healthConsentRetention).Format(time.RFC3339Nano)
	}
	return nil
}

func trimMeals(p *profile.Profile, now time.Time) {
	cutoff := now.Add(-mealRetention)
	meals := p.WhatIAteRecently[:0]
	for _, meal := range p.WhatIAteRecently {
		if meal.At.After(cutoff) {
			meals = append(meals, meal)
		}
	}
	p.WhatIAteRecently = meals
}

func randomID() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("event_%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

func clean(value string) string { return strings.Join(strings.Fields(strings.TrimSpace(value)), " ") }

// MarshalChange is used by tests and event readers to preserve the encrypted
// event payload's public shape without exposing raw source messages.
func MarshalChange(change Change) ([]byte, error) { return json.Marshal(change) }
