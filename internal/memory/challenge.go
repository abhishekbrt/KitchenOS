package memory

import (
	"context"
	"crypto/hmac"
	"errors"
	"sync"
	"time"
)

const healthChallengeTTL = 5 * time.Minute

type pendingHealthChallenge struct {
	token      string
	inputID    string
	operations []Operation
	expiresAt  time.Time
	confirming bool
}

// HealthChallenges holds short-lived health-memory proposals in RAM.
type HealthChallenges struct {
	store   *Store
	mu      sync.Mutex
	pending map[string]pendingHealthChallenge
	now     func() time.Time
}

// NewHealthChallenges creates a health-memory confirmation manager.
func NewHealthChallenges(store *Store) *HealthChallenges {
	return &HealthChallenges{store: store, pending: make(map[string]pendingHealthChallenge), now: time.Now}
}

// Create replaces any previous challenge for the session and returns a token.
func (c *HealthChallenges) Create(sessionID, inputID string, operations []Operation) string {
	if c == nil || sessionID == "" || len(operations) == 0 {
		return ""
	}
	token := randomID()[:16]
	c.mu.Lock()
	c.pending[sessionID] = pendingHealthChallenge{
		token: token, inputID: inputID, operations: append([]Operation(nil), operations...),
		expiresAt: c.now().Add(healthChallengeTTL),
	}
	c.mu.Unlock()
	time.AfterFunc(healthChallengeTTL, func() {
		c.expire(sessionID, token)
	})
	return token
}

// Confirm consumes a valid challenge and atomically saves consent and facts.
func (c *HealthChallenges) Confirm(ctx context.Context, sessionID, confirmationInputID, token string) error {
	if c == nil || c.store == nil {
		return errors.New("health confirmation is not configured")
	}
	c.mu.Lock()
	pending, ok := c.pending[sessionID]
	if ok && c.now().After(pending.expiresAt) {
		delete(c.pending, sessionID)
		ok = false
	} else if ok && !pending.confirming && hmac.Equal([]byte(token), []byte(pending.token)) {
		pending.confirming = true
		c.pending[sessionID] = pending
	} else {
		ok = false
	}
	c.mu.Unlock()
	if !ok {
		return errors.New("health confirmation is invalid or expired")
	}
	if err := c.store.applyHealthConfirmation(ctx, sessionID, confirmationInputID, pending.inputID, pending.operations); err != nil {
		c.mu.Lock()
		current, ok := c.pending[sessionID]
		if ok && hmac.Equal([]byte(current.token), []byte(pending.token)) {
			if c.now().After(current.expiresAt) {
				delete(c.pending, sessionID)
			} else {
				current.confirming = false
				c.pending[sessionID] = current
			}
		}
		c.mu.Unlock()
		return err
	}
	c.mu.Lock()
	current, ok := c.pending[sessionID]
	if ok && hmac.Equal([]byte(current.token), []byte(pending.token)) {
		delete(c.pending, sessionID)
	}
	c.mu.Unlock()
	return nil
}

func (c *HealthChallenges) expire(sessionID, token string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	pending, ok := c.pending[sessionID]
	if ok && hmac.Equal([]byte(token), []byte(pending.token)) && !pending.confirming {
		delete(c.pending, sessionID)
	}
	c.mu.Unlock()
}

// Delete removes any pending health proposal for a session.
func (c *HealthChallenges) Delete(sessionID string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	delete(c.pending, sessionID)
	c.mu.Unlock()
}
