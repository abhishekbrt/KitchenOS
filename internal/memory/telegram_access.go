package memory

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"time"

	"kitchenos/internal/telegram"
)

const (
	telegramRequestTTL     = 24 * time.Hour
	telegramRejectCooldown = 10 * time.Minute
	telegramAccessOwner    = "telegram-access"
)

type telegramRequestPayload struct {
	UserID      int64  `json:"user_id"`
	DisplayName string `json:"display_name"`
	Token       string `json:"token"`
}

var _ telegram.AccessStore = (*Store)(nil)

func (s *Store) telegramUserKey(userID int64) string {
	return s.sourceHash("telegram-user:" + strconv.FormatInt(userID, 10))
}

func (s *Store) telegramTokenKey(token string) string {
	return s.sourceHash("telegram-token:" + token)
}

// IsTelegramApproved checks a durable HMAC-keyed Telegram grant.
func (s *Store) IsTelegramApproved(ctx context.Context, userID int64) (bool, error) {
	if s == nil || userID <= 0 {
		return false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM telegram_access_grants WHERE user_key = ?`, s.telegramUserKey(userID)).Scan(&count); err != nil {
		return false, fmt.Errorf("check Telegram access grant: %w", err)
	}
	return count == 1, nil
}

// RequestTelegramAccess creates or reuses an applicant's pending request.
func (s *Store) RequestTelegramAccess(ctx context.Context, userID int64, displayName string) (telegram.AccessRequestResult, error) {
	if s == nil || userID <= 0 {
		return telegram.AccessRequestResult{}, errors.New("valid Telegram applicant is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().UTC()
	userKey := s.telegramUserKey(userID)
	var nonce, encrypted []byte
	var state, expiresText string
	var decided sql.NullString
	var adminMessage sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT payload_nonce, payload, state, expires_at, decided_at, admin_message_id FROM telegram_access_requests WHERE user_key = ?`, userKey).Scan(&nonce, &encrypted, &state, &expiresText, &decided, &adminMessage)
	if err == nil {
		expires, _ := time.Parse(time.RFC3339Nano, expiresText)
		if state == telegram.AccessPending && now.Before(expires) {
			var payload telegramRequestPayload
			if err := s.decrypt(telegramAccessOwner, nonce, encrypted, &payload); err != nil {
				return telegram.AccessRequestResult{}, fmt.Errorf("load Telegram access request: %w", err)
			}
			return telegram.AccessRequestResult{Token: payload.Token, State: state, AdminNotified: adminMessage.Valid}, nil
		}
		if state == telegram.AccessRejected && decided.Valid {
			decisionTime, _ := time.Parse(time.RFC3339Nano, decided.String)
			if remaining := telegramRejectCooldown - now.Sub(decisionTime); remaining > 0 {
				return telegram.AccessRequestResult{State: state, RetryAfter: remaining}, nil
			}
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return telegram.AccessRequestResult{}, fmt.Errorf("load Telegram access request: %w", err)
	}
	token, err := randomTelegramAccessToken()
	if err != nil {
		return telegram.AccessRequestResult{}, err
	}
	payload := telegramRequestPayload{UserID: userID, DisplayName: displayName, Token: token}
	nonce, encrypted, err = s.encrypt(telegramAccessOwner, payload)
	if err != nil {
		return telegram.AccessRequestResult{}, fmt.Errorf("encrypt Telegram access request: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO telegram_access_requests(user_key, token_key, payload_nonce, payload, state, created_at, expires_at) VALUES(?, ?, ?, ?, ?, ?, ?) ON CONFLICT(user_key) DO UPDATE SET token_key=excluded.token_key, payload_nonce=excluded.payload_nonce, payload=excluded.payload, state=excluded.state, created_at=excluded.created_at, expires_at=excluded.expires_at, decided_at=NULL, admin_message_id=NULL`, userKey, s.telegramTokenKey(token), nonce, encrypted, telegram.AccessPending, now.Format(time.RFC3339Nano), now.Add(telegramRequestTTL).Format(time.RFC3339Nano))
	if err != nil {
		return telegram.AccessRequestResult{}, fmt.Errorf("record Telegram access request: %w", err)
	}
	return telegram.AccessRequestResult{Token: token, State: telegram.AccessPending, Created: true}, nil
}

// RecordTelegramAdminMessage associates an approval prompt with its request.
func (s *Store) RecordTelegramAdminMessage(ctx context.Context, token string, messageID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	result, err := s.db.ExecContext(ctx, `UPDATE telegram_access_requests SET admin_message_id = ? WHERE token_key = ? AND state = ?`, messageID, s.telegramTokenKey(token), telegram.AccessPending)
	if err != nil {
		return fmt.Errorf("record Telegram administrator message: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows != 1 {
		return errors.New("pending Telegram access request was not found")
	}
	return nil
}

// DecideTelegramAccess atomically records the first administrator decision.
func (s *Store) DecideTelegramAccess(ctx context.Context, token string, approve bool) (telegram.AccessDecision, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return telegram.AccessDecision{}, fmt.Errorf("begin Telegram access decision: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var userKey, state, expiresText string
	var nonce, encrypted []byte
	var adminMessage sql.NullInt64
	var applicantNotified sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT user_key, payload_nonce, payload, state, expires_at, admin_message_id, applicant_notified_at FROM telegram_access_requests WHERE token_key = ?`, s.telegramTokenKey(token)).Scan(&userKey, &nonce, &encrypted, &state, &expiresText, &adminMessage, &applicantNotified)
	if errors.Is(err, sql.ErrNoRows) {
		return telegram.AccessDecision{}, errors.New("Telegram access request was not found")
	}
	if err != nil {
		return telegram.AccessDecision{}, fmt.Errorf("load Telegram access decision: %w", err)
	}
	decision := telegram.AccessDecision{State: state, AdminMessageID: adminMessage.Int64, ApplicantNotified: applicantNotified.Valid}
	if state != telegram.AccessPending {
		decision.AlreadyDecided = true
		if len(nonce) > 0 && len(encrypted) > 0 {
			var payload telegramRequestPayload
			if err := s.decrypt(telegramAccessOwner, nonce, encrypted, &payload); err != nil {
				return telegram.AccessDecision{}, fmt.Errorf("decrypt Telegram access request: %w", err)
			}
			decision.UserID = payload.UserID
			decision.DisplayName = payload.DisplayName
		}
		return decision, nil
	}
	var payload telegramRequestPayload
	if err := s.decrypt(telegramAccessOwner, nonce, encrypted, &payload); err != nil {
		return telegram.AccessDecision{}, fmt.Errorf("decrypt Telegram access request: %w", err)
	}
	decision.UserID = payload.UserID
	decision.DisplayName = payload.DisplayName
	now := s.now().UTC()
	expires, _ := time.Parse(time.RFC3339Nano, expiresText)
	if !now.Before(expires) {
		if _, err := tx.ExecContext(ctx, `UPDATE telegram_access_requests SET state = ? WHERE token_key = ?`, telegram.AccessExpired, s.telegramTokenKey(token)); err != nil {
			return telegram.AccessDecision{}, err
		}
		if err := tx.Commit(); err != nil {
			return telegram.AccessDecision{}, err
		}
		decision.State = telegram.AccessExpired
		return decision, nil
	}
	newState := telegram.AccessRejected
	if approve {
		newState = telegram.AccessApproved
		if _, err := tx.ExecContext(ctx, `INSERT INTO telegram_access_grants(user_key, created_at) VALUES(?, ?) ON CONFLICT(user_key) DO NOTHING`, userKey, now.Format(time.RFC3339Nano)); err != nil {
			return telegram.AccessDecision{}, fmt.Errorf("grant Telegram access: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE telegram_access_requests SET state = ?, decided_at = ? WHERE token_key = ? AND state = ?`, newState, now.Format(time.RFC3339Nano), s.telegramTokenKey(token), telegram.AccessPending); err != nil {
		return telegram.AccessDecision{}, fmt.Errorf("record Telegram access decision: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return telegram.AccessDecision{}, fmt.Errorf("commit Telegram access decision: %w", err)
	}
	decision.State = newState
	return decision, nil
}

// MarkTelegramApplicantNotified makes decision notification retries idempotent.
func (s *Store) MarkTelegramApplicantNotified(ctx context.Context, token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.ExecContext(ctx, `UPDATE telegram_access_requests SET applicant_notified_at = COALESCE(applicant_notified_at, ?) WHERE token_key = ? AND state IN (?, ?)`, s.now().UTC().Format(time.RFC3339Nano), s.telegramTokenKey(token), telegram.AccessApproved, telegram.AccessRejected)
	if err != nil {
		return fmt.Errorf("mark Telegram applicant notified: %w", err)
	}
	return nil
}

// CompleteTelegramDecisionNotification removes no-longer-needed encrypted applicant data.
func (s *Store) CompleteTelegramDecisionNotification(ctx context.Context, token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.ExecContext(ctx, `UPDATE telegram_access_requests SET payload_nonce = NULL, payload = NULL, admin_message_id = NULL WHERE token_key = ? AND state IN (?, ?)`, s.telegramTokenKey(token), telegram.AccessApproved, telegram.AccessRejected)
	if err != nil {
		return fmt.Errorf("complete Telegram decision notification: %w", err)
	}
	return nil
}

func randomTelegramAccessToken() (string, error) {
	data := make([]byte, 16)
	if _, err := rand.Read(data); err != nil {
		return "", fmt.Errorf("generate Telegram access token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}
