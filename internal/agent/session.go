package agent

import (
	"context"
	"sync"
	"time"
)

// ExpiringSessionStore keeps short-lived conversation context only in RAM.
type ExpiringSessionStore struct {
	mu          sync.Mutex
	maxMessages int
	idleTimeout time.Duration
	sessions    map[string]expiringSession
	now         func() time.Time
}

type expiringSession struct {
	messages []Message
	activeAt time.Time
}

var _ SessionStore = (*ExpiringSessionStore)(nil)

// NewExpiringSessionStore creates a non-durable session store.
func NewExpiringSessionStore(maxMessages int, idleTimeout time.Duration) *ExpiringSessionStore {
	return newExpiringSessionStoreWithClock(maxMessages, idleTimeout, time.Now)
}

func newExpiringSessionStoreWithClock(maxMessages int, idleTimeout time.Duration, now func() time.Time) *ExpiringSessionStore {
	if maxMessages <= 0 {
		maxMessages = DefaultMaxSessionMessages
	}
	if idleTimeout <= 0 {
		idleTimeout = 15 * time.Minute
	}
	if now == nil {
		now = time.Now
	}
	return &ExpiringSessionStore{maxMessages: maxMessages, idleTimeout: idleTimeout, sessions: make(map[string]expiringSession), now: now}
}

// Load returns active history and drops it after idle expiry.
func (s *ExpiringSessionStore) Load(_ context.Context, sessionID string) ([]Message, error) {
	if sessionID == "" {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.sessions[sessionID]
	now := s.now()
	if !ok || now.Sub(session.activeAt) >= s.idleTimeout {
		delete(s.sessions, sessionID)
		return nil, nil
	}
	session.activeAt = now
	s.sessions[sessionID] = session
	return cloneMessages(session.messages), nil
}

// Save stores bounded text-only history in RAM.
func (s *ExpiringSessionStore) Save(_ context.Context, sessionID string, messages []Message) error {
	if sessionID == "" {
		return nil
	}
	normalized := normalizeSessionMessages(messages)
	if len(normalized) > s.maxMessages {
		normalized = normalized[len(normalized)-s.maxMessages:]
	}
	s.mu.Lock()
	s.sessions[sessionID] = expiringSession{messages: cloneMessages(normalized), activeAt: s.now()}
	s.mu.Unlock()
	return nil
}

// Delete forgets active working memory for one session.
func (s *ExpiringSessionStore) Delete(sessionID string) {
	s.mu.Lock()
	delete(s.sessions, sessionID)
	s.mu.Unlock()
}

// SessionCoordinator serializes work for one session while allowing unrelated
// chats to proceed concurrently.
type SessionCoordinator struct {
	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

// NewSessionCoordinator creates shared per-session serialization.
func NewSessionCoordinator() *SessionCoordinator {
	return &SessionCoordinator{locks: make(map[string]*sync.Mutex)}
}

// Do runs fn while holding the lock for sessionID.
func (c *SessionCoordinator) Do(sessionID string, fn func()) {
	if c == nil || sessionID == "" {
		fn()
		return
	}
	c.mu.Lock()
	lock := c.locks[sessionID]
	if lock == nil {
		lock = &sync.Mutex{}
		c.locks[sessionID] = lock
	}
	c.mu.Unlock()
	lock.Lock()
	defer lock.Unlock()
	fn()
}

// SerializedRunner preserves order within a session while allowing unrelated
// chats to call the wrapped runner concurrently.
type SerializedRunner struct {
	runner      Runner
	coordinator *SessionCoordinator
}

var _ Runner = (*SerializedRunner)(nil)

// NewSerializedRunner wraps runner with per-session serialization.
func NewSerializedRunner(runner Runner) *SerializedRunner {
	return NewSerializedRunnerWithCoordinator(runner, NewSessionCoordinator())
}

// NewSerializedRunnerWithCoordinator shares ordering with command handlers.
func NewSerializedRunnerWithCoordinator(runner Runner, coordinator *SessionCoordinator) *SerializedRunner {
	return &SerializedRunner{runner: runner, coordinator: coordinator}
}

// Run serializes work for req.SessionID.
func (s *SerializedRunner) Run(ctx context.Context, req RunRequest) (RunResponse, error) {
	if s == nil || s.runner == nil {
		return RunResponse{}, ErrModelRequired
	}
	if req.SessionID == "" {
		return s.runner.Run(ctx, req)
	}
	var response RunResponse
	var err error
	s.coordinator.Do(req.SessionID, func() {
		response, err = s.runner.Run(ctx, req)
	})
	return response, err
}
