package profile

import (
	"context"
	"sync"
	"testing"
	"time"

	"kitchenos/internal/agent"
)

func TestCachedSessionStoreLoadUsesRAMAfterFirstLoad(t *testing.T) {
	durable := newFakeSessionStore()
	durable.messages["user-1"] = []agent.Message{{Role: agent.RoleUser, Content: "from db"}}
	now := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	cache := newCachedSessionStoreWithClock(durable, 20, time.Minute, func() time.Time { return now })

	first, err := cache.Load(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("first Load() error = %v", err)
	}
	durable.messages["user-1"] = []agent.Message{{Role: agent.RoleUser, Content: "changed db"}}
	second, err := cache.Load(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("second Load() error = %v", err)
	}

	assertSessionMessages(t, first, []agent.Message{{Role: agent.RoleUser, Content: "from db"}})
	assertSessionMessages(t, second, []agent.Message{{Role: agent.RoleUser, Content: "from db"}})
	if durable.loadCount != 1 {
		t.Fatalf("loadCount = %d, want 1", durable.loadCount)
	}
}

func TestCachedSessionStoreSaveWritesThroughAndUpdatesRAM(t *testing.T) {
	durable := newFakeSessionStore()
	now := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	cache := newCachedSessionStoreWithClock(durable, 2, time.Minute, func() time.Time { return now })

	err := cache.Save(context.Background(), "user-1", []agent.Message{
		{Role: agent.RoleSystem, Content: "system"},
		{Role: agent.RoleUser, Content: "one"},
		{Role: agent.RoleAssistant, Content: "two"},
		{Role: agent.RoleUser, Content: "three"},
	})
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	want := []agent.Message{
		{Role: agent.RoleAssistant, Content: "two"},
		{Role: agent.RoleUser, Content: "three"},
	}
	assertSessionMessages(t, durable.messages["user-1"], want)
	loaded, err := cache.Load(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	assertSessionMessages(t, loaded, want)
	if durable.saveCount != 1 {
		t.Fatalf("saveCount = %d, want 1", durable.saveCount)
	}
	if durable.loadCount != 0 {
		t.Fatalf("loadCount = %d, want 0 for RAM hit after Save", durable.loadCount)
	}
}

func TestCachedSessionStoreCleanupDropsOnlyRAM(t *testing.T) {
	now := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)
	store := newTestSQLiteStore(t, now)
	sqliteSessions := NewSQLiteSessionStore(store, 20)
	cache := newCachedSessionStoreWithClock(sqliteSessions, 20, 15*time.Minute, func() time.Time { return now })

	err := cache.Save(context.Background(), "user-1", []agent.Message{{Role: agent.RoleUser, Content: "hello"}})
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if cache.cachedCount() != 1 {
		t.Fatalf("cachedCount = %d, want 1", cache.cachedCount())
	}

	now = now.Add(16 * time.Minute)
	cache.cleanupIdle()
	if cache.cachedCount() != 0 {
		t.Fatalf("cachedCount = %d, want 0", cache.cachedCount())
	}

	messages, err := sqliteSessions.Load(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("SQLite Load() error = %v", err)
	}
	assertSessionMessages(t, messages, []agent.Message{{Role: agent.RoleUser, Content: "hello"}})

	loaded, err := cache.Load(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("cache Load() after cleanup error = %v", err)
	}
	assertSessionMessages(t, loaded, []agent.Message{{Role: agent.RoleUser, Content: "hello"}})
	if cache.cachedCount() != 1 {
		t.Fatalf("cachedCount after reload = %d, want 1", cache.cachedCount())
	}
}

func assertSessionMessages(t *testing.T, got, want []agent.Message) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("messages = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i].Role != want[i].Role || got[i].Content != want[i].Content {
			t.Fatalf("messages[%d] = %#v, want %#v", i, got[i], want[i])
		}
	}
}

type fakeSessionStore struct {
	mu        sync.Mutex
	messages  map[string][]agent.Message
	loadCount int
	saveCount int
}

func newFakeSessionStore() *fakeSessionStore {
	return &fakeSessionStore{messages: make(map[string][]agent.Message)}
}

func (s *fakeSessionStore) Load(_ context.Context, sessionID string) ([]agent.Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadCount++
	return cloneSessionMessages(s.messages[sessionID]), nil
}

func (s *fakeSessionStore) Save(_ context.Context, sessionID string, messages []agent.Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saveCount++
	s.messages[sessionID] = cloneSessionMessages(messages)
	return nil
}
