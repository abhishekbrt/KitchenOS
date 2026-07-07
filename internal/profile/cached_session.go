package profile

import (
	"context"
	"errors"
	"sync"
	"time"

	"kitchenos/internal/agent"
)

const (
	// DefaultActiveSessionTimeout is how long a session stays in RAM after activity.
	DefaultActiveSessionTimeout = 15 * time.Minute
	// DefaultSessionCleanupInterval controls how often idle RAM sessions are removed.
	DefaultSessionCleanupInterval = time.Minute
)

// CachedSessionStore keeps active chat history in RAM and writes through to durable storage.
type CachedSessionStore struct {
	store       agent.SessionStore
	maxMessages int
	idleTimeout time.Duration
	now         func() time.Time

	mu       sync.Mutex
	sessions map[string]cachedSession
}

type cachedSession struct {
	messages []agent.Message
	activeAt time.Time
}

var _ agent.SessionStore = (*CachedSessionStore)(nil)

// NewCachedSessionStore wraps store with an in-memory active-session cache.
func NewCachedSessionStore(store agent.SessionStore, maxMessages int, idleTimeout time.Duration) *CachedSessionStore {
	return newCachedSessionStoreWithClock(store, maxMessages, idleTimeout, time.Now)
}

func newCachedSessionStoreWithClock(store agent.SessionStore, maxMessages int, idleTimeout time.Duration, now func() time.Time) *CachedSessionStore {
	if maxMessages <= 0 {
		maxMessages = agent.DefaultMaxSessionMessages
	}
	if idleTimeout <= 0 {
		idleTimeout = DefaultActiveSessionTimeout
	}
	if now == nil {
		now = time.Now
	}
	return &CachedSessionStore{
		store:       store,
		maxMessages: maxMessages,
		idleTimeout: idleTimeout,
		now:         now,
		sessions:    make(map[string]cachedSession),
	}
}

// Load returns active RAM history or loads the latest bounded history from durable storage.
func (s *CachedSessionStore) Load(ctx context.Context, sessionID string) ([]agent.Message, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.store == nil {
		return nil, errors.New("cached session store is not configured")
	}
	if cleanFact(sessionID) == "" {
		return nil, nil
	}

	now := s.now()
	s.mu.Lock()
	if session, ok := s.sessions[sessionID]; ok {
		session.activeAt = now
		s.sessions[sessionID] = session
		messages := cloneSessionMessages(session.messages)
		s.mu.Unlock()
		return messages, nil
	}
	s.mu.Unlock()

	messages, err := s.store.Load(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	normalized := normalizeChatMessages(messages, s.maxMessages)

	s.mu.Lock()
	s.sessions[sessionID] = cachedSession{
		messages: cloneSessionMessages(normalized),
		activeAt: now,
	}
	s.mu.Unlock()

	return cloneSessionMessages(normalized), nil
}

// Save writes bounded history to durable storage and updates the active RAM session.
func (s *CachedSessionStore) Save(ctx context.Context, sessionID string, messages []agent.Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s == nil || s.store == nil {
		return errors.New("cached session store is not configured")
	}
	if cleanFact(sessionID) == "" {
		return nil
	}

	normalized := normalizeChatMessages(messages, s.maxMessages)
	if err := s.store.Save(ctx, sessionID, normalized); err != nil {
		return err
	}

	s.mu.Lock()
	s.sessions[sessionID] = cachedSession{
		messages: cloneSessionMessages(normalized),
		activeAt: s.now(),
	}
	s.mu.Unlock()
	return nil
}

// StartCleanup removes idle RAM sessions until ctx is canceled.
func (s *CachedSessionStore) StartCleanup(ctx context.Context, interval time.Duration) {
	if s == nil {
		return
	}
	if interval <= 0 {
		interval = DefaultSessionCleanupInterval
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				s.cleanupIdle()
			case <-ctx.Done():
				return
			}
		}
	}()
}

func (s *CachedSessionStore) cleanupIdle() {
	if s == nil {
		return
	}
	cutoff := s.now().Add(-s.idleTimeout)
	s.mu.Lock()
	defer s.mu.Unlock()
	for sessionID, session := range s.sessions {
		if session.activeAt.Before(cutoff) || session.activeAt.Equal(cutoff) {
			delete(s.sessions, sessionID)
		}
	}
}

func (s *CachedSessionStore) cachedCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.sessions)
}

func cloneSessionMessages(messages []agent.Message) []agent.Message {
	if len(messages) == 0 {
		return nil
	}
	out := make([]agent.Message, len(messages))
	copy(out, messages)
	return out
}
