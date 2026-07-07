package profile

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"kitchenos/internal/agent"
)

// SQLiteSessionStore stores bounded chat history in the application database.
type SQLiteSessionStore struct {
	store       *SQLiteStore
	maxMessages int
}

var _ agent.SessionStore = (*SQLiteSessionStore)(nil)

// NewSQLiteSessionStore creates a chat history store backed by store.
func NewSQLiteSessionStore(store *SQLiteStore, maxMessages int) *SQLiteSessionStore {
	if maxMessages <= 0 {
		maxMessages = agent.DefaultMaxSessionMessages
	}
	return &SQLiteSessionStore{store: store, maxMessages: maxMessages}
}

// Load returns the stored message history for sessionID.
func (s *SQLiteSessionStore) Load(ctx context.Context, sessionID string) ([]agent.Message, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.store == nil || s.store.db == nil {
		return nil, errors.New("sqlite session store is not configured")
	}
	if cleanFact(sessionID) == "" {
		return nil, nil
	}

	s.store.mu.Lock()
	defer s.store.mu.Unlock()

	tx, err := s.store.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin session load: %w", err)
	}
	defer rollback(tx)

	userID, err := s.ensureUser(ctx, tx, sessionID)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT role, content
		FROM (
			SELECT id, role, content
			FROM chat_messages
			WHERE user_id = ?
			ORDER BY id DESC
			LIMIT ?
		)
		ORDER BY id ASC
	`, userID, s.maxMessages)
	if err != nil {
		return nil, fmt.Errorf("load chat messages: %w", err)
	}
	defer rows.Close()

	messages := make([]agent.Message, 0, s.maxMessages)
	for rows.Next() {
		var roleRaw, content string
		if err := rows.Scan(&roleRaw, &content); err != nil {
			return nil, fmt.Errorf("scan chat message: %w", err)
		}
		role := agent.Role(roleRaw)
		if role != agent.RoleUser && role != agent.RoleAssistant {
			continue
		}
		content = strings.TrimSpace(content)
		if content == "" {
			continue
		}
		messages = append(messages, agent.Message{Role: role, Content: content})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate chat messages: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit session load: %w", err)
	}
	return messages, nil
}

// Save replaces the stored bounded text history for sessionID.
func (s *SQLiteSessionStore) Save(ctx context.Context, sessionID string, messages []agent.Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s == nil || s.store == nil || s.store.db == nil {
		return errors.New("sqlite session store is not configured")
	}
	if cleanFact(sessionID) == "" {
		return nil
	}

	normalized := normalizeChatMessages(messages, s.maxMessages)

	s.store.mu.Lock()
	defer s.store.mu.Unlock()

	tx, err := s.store.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin session save: %w", err)
	}
	defer rollback(tx)

	userID, err := s.ensureUser(ctx, tx, sessionID)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM chat_messages WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("clear chat messages: %w", err)
	}
	now := s.store.now().UTC()
	for i, message := range normalized {
		at := now.Add(time.Duration(i) * time.Nanosecond)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO chat_messages(user_id, role, content, created_at)
			VALUES(?, ?, ?, ?)
		`, userID, string(message.Role), message.Content, formatSQLiteTime(at)); err != nil {
			return fmt.Errorf("insert chat message: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit session save: %w", err)
	}
	return nil
}

func (s *SQLiteSessionStore) ensureUser(ctx context.Context, tx *sql.Tx, sessionID string) (int64, error) {
	hash := hashSessionID(sessionID)
	nowRaw := formatSQLiteTime(s.store.now().UTC())
	_, err := tx.ExecContext(ctx, `
		INSERT INTO users(session_id_hash, created_at)
		VALUES(?, ?)
		ON CONFLICT(session_id_hash) DO NOTHING
	`, hash, nowRaw)
	if err != nil {
		return 0, fmt.Errorf("ensure session user: %w", err)
	}
	var userID int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM users WHERE session_id_hash = ?`, hash).Scan(&userID); err != nil {
		return 0, fmt.Errorf("load session user: %w", err)
	}
	return userID, nil
}

func normalizeChatMessages(messages []agent.Message, max int) []agent.Message {
	normalized := make([]agent.Message, 0, len(messages))
	for _, message := range messages {
		if message.Role != agent.RoleUser && message.Role != agent.RoleAssistant {
			continue
		}
		content := strings.TrimSpace(message.Content)
		if content == "" {
			continue
		}
		normalized = append(normalized, agent.Message{Role: message.Role, Content: content})
	}
	if max > 0 && len(normalized) > max {
		normalized = normalized[len(normalized)-max:]
	}
	return normalized
}
