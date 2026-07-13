package memory

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"kitchenos/internal/profile"
)

// SessionForgetter clears short-lived working memory after durable deletion.
type SessionForgetter interface{ Delete(sessionID string) }

// SessionExecutor shares per-chat ordering with agent execution.
type SessionExecutor interface {
	Do(sessionID string, fn func())
}

// Commands implements deterministic private-chat memory controls.
type Commands struct {
	store      *Store
	sessions   SessionForgetter
	executor   SessionExecutor
	challenges *HealthChallenges
	mu         sync.Mutex
	pending    map[string]deleteRequest
}

type deleteRequest struct {
	token     string
	expiresAt time.Time
}

// NewCommands creates deterministic user-memory controls.
func NewCommands(store *Store, sessions SessionForgetter, managers ...*HealthChallenges) *Commands {
	var challenges *HealthChallenges
	if len(managers) > 0 {
		challenges = managers[0]
	} else {
		challenges = NewHealthChallenges(store)
	}
	return &Commands{store: store, sessions: sessions, challenges: challenges, pending: make(map[string]deleteRequest)}
}

// NewCommandsWithExecutor creates commands ordered with normal chat runs.
func NewCommandsWithExecutor(store *Store, sessions SessionForgetter, executor SessionExecutor, managers ...*HealthChallenges) *Commands {
	commands := NewCommands(store, sessions, managers...)
	commands.executor = executor
	return commands
}

// Handle handles a slash command. It returns handled=false for ordinary chat.
func (c *Commands) Handle(ctx context.Context, sessionID, inputID, text string) (bool, string, error) {
	if c != nil && c.executor != nil {
		var handled bool
		var reply string
		var err error
		c.executor.Do(sessionID, func() { handled, reply, err = c.handle(ctx, sessionID, inputID, text) })
		return handled, reply, err
	}
	return c.handle(ctx, sessionID, inputID, text)
}

func (c *Commands) handle(ctx context.Context, sessionID, inputID, text string) (bool, string, error) {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 1 && c != nil && c.store != nil {
		switch strings.ToLower(fields[0]) {
		case "yes", "y":
			return c.store.ResolvePendingPantry(ctx, sessionID, inputID, true)
		case "no", "n":
			return c.store.ResolvePendingPantry(ctx, sessionID, inputID, false)
		}
	}
	if len(fields) == 0 || !strings.HasPrefix(fields[0], "/") {
		return false, "", nil
	}
	switch strings.ToLower(fields[0]) {
	case "/memory":
		if c == nil || c.store == nil {
			return true, "", errors.New("memory commands are not configured")
		}
		summary, err := c.store.Summary(ctx, sessionID)
		return true, summary, err
	case "/delete-my-data":
		token := randomID()[:8]
		c.mu.Lock()
		c.pending[sessionID] = deleteRequest{token: token, expiresAt: time.Now().Add(5 * time.Minute)}
		c.mu.Unlock()
		return true, "This will erase your saved kitchen memory. Reply /confirm-delete " + token + " within 5 minutes to continue.", nil
	case "/confirm-delete":
		if len(fields) != 2 {
			return true, "Use the confirmation command shown after /delete-my-data.", nil
		}
		c.mu.Lock()
		pending, ok := c.pending[sessionID]
		delete(c.pending, sessionID)
		c.mu.Unlock()
		if !ok || time.Now().After(pending.expiresAt) || fields[1] != pending.token {
			return true, "That deletion confirmation is invalid or expired.", nil
		}
		if err := c.store.DeleteAll(ctx, sessionID); err != nil {
			return true, "", err
		}
		if c.sessions != nil {
			c.sessions.Delete(sessionID)
		}
		if c.challenges != nil {
			c.challenges.Delete(sessionID)
		}
		return true, "Your saved kitchen memory has been deleted.", nil
	case "/confirm-health":
		if len(fields) != 2 {
			return true, "Use the confirmation command shown when health memory was requested.", nil
		}
		if c == nil || c.challenges == nil {
			return true, "Health confirmation is not configured.", nil
		}
		if err := c.challenges.Confirm(ctx, sessionID, inputID, fields[1]); err != nil {
			return true, "That health-memory confirmation is invalid or expired.", nil
		}
		return true, "Health-memory consent was confirmed and the provided health details were saved.", nil
	case "/forget":
		if len(fields) < 2 {
			return true, "Use /forget health, /forget pantry <item>, or /forget preference <value>.", nil
		}
		return true, c.forget(ctx, sessionID, inputID, fields[1:]), nil
	default:
		return false, "", nil
	}
}

func (c *Commands) forget(ctx context.Context, sessionID, inputID string, args []string) string {
	if c == nil || c.store == nil {
		return "Memory commands are not configured."
	}
	var operation Operation
	switch strings.ToLower(args[0]) {
	case "health":
		operation = Operation{Name: OpRevokeHealthConsent, Evidence: "command"}
	case "pantry":
		if len(args) < 2 {
			return "Use /forget pantry <ingredient>."
		}
		operation = Operation{Name: OpRemovePantryItem, Value: strings.Join(args[1:], " "), Evidence: "command"}
	case "preference":
		if len(args) < 2 {
			return "Use /forget preference <value>."
		}
		operation = Operation{Name: OpRemoveFoodPreference, Value: strings.Join(args[1:], " "), Evidence: "command"}
	case "goal":
		if len(args) < 2 {
			return "Use /forget goal <value>."
		}
		operation = Operation{Name: OpRemoveGoal, Value: strings.Join(args[1:], " "), Evidence: "command"}
	default:
		return "Use /forget health, /forget pantry <item>, /forget preference <value>, or /forget goal <value>."
	}
	if err := c.store.applyOperations(ctx, sessionID, inputID, []Operation{operation}); err != nil {
		return "I couldn't update your memory right now."
	}
	if operation.Name == OpRevokeHealthConsent && c.challenges != nil {
		c.challenges.Delete(sessionID)
	}
	return "That saved memory has been removed."
}

// ApplyCommand writes a deterministic command mutation without model input.
func (s *Store) ApplyCommand(ctx context.Context, sessionID, inputID string, update profile.Update) error {
	operations := operationsFromUpdate(update, "command")
	if len(operations) == 0 {
		return errors.New("memory command has no changes")
	}
	return s.applyOperations(ctx, sessionID, "command:"+inputID, operations)
}

// DeleteAll removes all durable typed memory and inbound receipts for one owner.
func (s *Store) DeleteAll(ctx context.Context, sessionID string) error {
	if s == nil || strings.TrimSpace(sessionID) == "" {
		return errors.New("memory session ID is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	owner := s.ownerKey(sessionID)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin memory deletion: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, table := range []string{"kitchen_events", "kitchen_snapshots", "inbound_receipts"} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE owner_key = ?`, owner); err != nil {
			return fmt.Errorf("delete %s: %w", table, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit memory deletion: %w", err)
	}
	return nil
}
