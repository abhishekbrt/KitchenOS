package memory

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"kitchenos/internal/profile"
)

func (s *Store) applyOperationTx(ctx context.Context, tx *sql.Tx, owner, sourceHash, sessionID string, p *profile.Profile, operation Operation, now time.Time) error {
	profile.ApplyUpdate(p, operation.update(), now)
	profile.NormalizeProfile(p, sessionID, now)
	if operation.removal() {
		return s.deleteOperationEvents(ctx, tx, owner, operation)
	}
	itemKey := s.itemKey(owner, operation.itemIdentity())
	if !operation.appendHistory() {
		if _, err := tx.ExecContext(ctx, `DELETE FROM kitchen_events WHERE owner_key = ? AND item_key = ?`, owner, itemKey); err != nil {
			return fmt.Errorf("supersede previous kitchen event: %w", err)
		}
	}
	change := Change{Operation: operation}
	nonce, payload, err := s.encrypt(owner, change)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO kitchen_events(id, owner_key, item_key, source_hash, nonce, payload, key_version, created_at, expires_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`, randomID(), owner, itemKey, sourceHash, nonce, payload, keyVersion, now.Format(time.RFC3339Nano), eventExpiry(operation, now)); err != nil {
		return fmt.Errorf("save kitchen event: %w", err)
	}
	return nil
}

func (s *Store) deleteOperationEvents(ctx context.Context, tx *sql.Tx, owner string, operation Operation) error {
	identities := []string{operation.itemIdentity()}
	if operation.Name == OpClearHealthProfile {
		identities = []string{"health:profile", "health:height", "health:weight", "health:age", "health:gender", "health:activity", "health:weight_check_ins"}
	}
	if operation.Name == OpRevokeHealthConsent {
		identities = []string{
			"health:profile", "health:consent", "health:height", "health:weight",
			"health:age", "health:gender", "health:activity",
		}
		identities = append(identities, "health:weight_check_ins")
	}
	for _, identity := range identities {
		if _, err := tx.ExecContext(ctx, `DELETE FROM kitchen_events WHERE owner_key = ? AND item_key = ?`, owner, s.itemKey(owner, identity)); err != nil {
			return fmt.Errorf("remove forgotten kitchen events: %w", err)
		}
	}
	return nil
}

func (s *Store) applyOperations(ctx context.Context, sessionID, inputID string, operations []Operation) error {
	if s == nil || clean(sessionID) == "" {
		return fmt.Errorf("memory session ID is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	owner := s.ownerKey(sessionID)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin memory operation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	p, err := s.snapshot(ctx, tx, owner)
	if err != nil {
		return err
	}
	now := s.now().UTC()
	sourceHash := s.sourceHash(inputID)
	for _, operation := range operations {
		if err := s.applyOperationTx(ctx, tx, owner, sourceHash, sessionID, &p, operation, now); err != nil {
			return err
		}
	}
	trimMeals(&p, now)
	if err := s.saveSnapshot(ctx, tx, owner, p); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit memory operation: %w", err)
	}
	return nil
}

func (s *Store) applyHealthConfirmation(ctx context.Context, sessionID, confirmationInputID, healthInputID string, operations []Operation) error {
	if s == nil || clean(sessionID) == "" {
		return fmt.Errorf("memory session ID is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	owner := s.ownerKey(sessionID)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin health confirmation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	p, err := s.snapshot(ctx, tx, owner)
	if err != nil {
		return err
	}
	now := s.now().UTC()
	grant := Operation{Name: OpGrantHealthConsent, Evidence: "confirmed with /confirm-health"}
	if err := s.applyOperationTx(ctx, tx, owner, s.sourceHash(confirmationInputID), sessionID, &p, grant, now); err != nil {
		return err
	}
	for _, operation := range operations {
		if err := s.applyOperationTx(ctx, tx, owner, s.sourceHash(healthInputID), sessionID, &p, operation, now); err != nil {
			return err
		}
	}
	if err := s.saveSnapshot(ctx, tx, owner, p); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit health confirmation: %w", err)
	}
	return nil
}

func (s *Store) healthConsentActive(ctx context.Context, sessionID string) (bool, error) {
	if s == nil || clean(sessionID) == "" {
		return false, nil
	}
	s.mu.Lock()
	p, err := s.snapshot(ctx, nil, s.ownerKey(sessionID))
	s.mu.Unlock()
	if err != nil {
		return false, err
	}
	now := s.now()
	return p.HealthProfileConsent && !p.HealthConsentExpiresAt.IsZero() && now.Before(p.HealthConsentExpiresAt), nil
}
