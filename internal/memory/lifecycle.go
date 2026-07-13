package memory

import (
	"context"
	"fmt"
	"strings"
	"time"

	"kitchenos/internal/profile"
)

// CleanupExpired physically removes expired memory from snapshots and events.
func (s *Store) CleanupExpired(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin memory cleanup: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := s.now().UTC()
	if _, err := tx.ExecContext(ctx, `DELETE FROM kitchen_events WHERE expires_at IS NOT NULL AND expires_at <= ?`, now.Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("delete expired memory events: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM inbound_receipts WHERE created_at < ?`, now.Add(-receiptRetention).Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("delete expired input receipts: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE telegram_access_requests SET state = ? WHERE state = ? AND expires_at <= ?`, "expired", "pending", now.Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("expire Telegram access requests: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM telegram_access_requests WHERE state IN (?, ?, ?) AND COALESCE(decided_at, expires_at) < ?`, "approved", "rejected", "expired", now.Add(-30*24*time.Hour).Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("delete old Telegram access requests: %w", err)
	}
	rows, err := tx.QueryContext(ctx, `SELECT owner_key, nonce, payload FROM kitchen_snapshots`)
	if err != nil {
		return fmt.Errorf("load snapshots for cleanup: %w", err)
	}
	type encryptedSnapshot struct {
		owner          string
		nonce, payload []byte
	}
	var snapshots []encryptedSnapshot
	for rows.Next() {
		var value encryptedSnapshot
		if err := rows.Scan(&value.owner, &value.nonce, &value.payload); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan snapshot for cleanup: %w", err)
		}
		snapshots = append(snapshots, value)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("iterate snapshots for cleanup: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close snapshots for cleanup: %w", err)
	}
	for _, encrypted := range snapshots {
		var p profile.Profile
		if err := s.decrypt(encrypted.owner, encrypted.nonce, encrypted.payload, &p); err != nil {
			return err
		}
		needsMigration := p.Version < profile.Version || !p.PantryConfirmedAt.IsZero() || !p.HealthConfirmedAt.IsZero()
		profile.NormalizeProfile(&p, "", now)
		changed, identities := cleanExpiredProfile(&p, now)
		changed = changed || needsMigration
		if !changed {
			continue
		}
		for _, identity := range identities {
			if _, err := tx.ExecContext(ctx, `DELETE FROM kitchen_events WHERE owner_key = ? AND item_key = ?`, encrypted.owner, s.itemKey(encrypted.owner, identity)); err != nil {
				return fmt.Errorf("delete expired item events: %w", err)
			}
		}
		if err := s.saveSnapshot(ctx, tx, encrypted.owner, p); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit memory cleanup: %w", err)
	}
	return nil
}

func cleanExpiredProfile(p *profile.Profile, now time.Time) (bool, []string) {
	changed := false
	identities := make([]string, 0)
	pantry := p.WhatIHave[:0]
	for _, ingredient := range p.WhatIHave {
		if timestampDeleted(ingredient.ConfirmedAt, now, pantryRetention) {
			changed = true
			identities = append(identities, "pantry:"+strings.ToLower(clean(ingredient.Name)))
			continue
		}
		pantry = append(pantry, ingredient)
	}
	p.WhatIHave = pantry
	meals := p.WhatIAteRecently[:0]
	for _, meal := range p.WhatIAteRecently {
		if !meal.At.After(now.Add(-mealRetention)) {
			changed = true
			identities = append(identities, "recent_meal:"+strings.ToLower(clean(meal.Text)))
			continue
		}
		meals = append(meals, meal)
	}
	p.WhatIAteRecently = meals
	checkIns := p.WeightCheckIns[:0]
	for _, checkIn := range p.WeightCheckIns {
		if checkIn.At.After(now.Add(-365 * 24 * time.Hour)) {
			checkIns = append(checkIns, checkIn)
		} else {
			changed = true
		}
	}
	p.WeightCheckIns = checkIns
	if p.PendingPantry != nil && !now.Before(p.PendingPantry.ExpiresAt) {
		p.PendingPantry = nil
		changed = true
	}
	if p.HealthProfileConsent && (p.HealthConsentExpiresAt.IsZero() || !now.Before(p.HealthConsentExpiresAt)) {
		profile.ApplyUpdate(p, profile.Update{RevokeHealthProfileConsent: true}, now)
		changed = true
		identities = append(identities, "health:consent", "health:height", "health:weight", "health:age", "health:gender", "health:activity")
		return changed, identities
	}
	changed = expireHealthFact(&p.HealthHeight, &p.HealthHeightConfirmedAt, "health:height", now, &identities) || changed
	changed = expireHealthFact(&p.HealthWeight, &p.HealthWeightConfirmedAt, "health:weight", now, &identities) || changed
	changed = expireHealthFact(&p.HealthAge, &p.HealthAgeConfirmedAt, "health:age", now, &identities) || changed
	changed = expireHealthFact(&p.HealthGender, &p.HealthGenderConfirmedAt, "health:gender", now, &identities) || changed
	changed = expireHealthFact(&p.HealthActivityLevel, &p.HealthActivityConfirmedAt, "health:activity", now, &identities) || changed
	return changed, identities
}

func expireHealthFact(value *string, confirmedAt *time.Time, identity string, now time.Time, identities *[]string) bool {
	if *value == "" || !timestampDeleted(*confirmedAt, now, healthRetention) {
		return false
	}
	*value = ""
	*confirmedAt = time.Time{}
	*identities = append(*identities, identity)
	return true
}
