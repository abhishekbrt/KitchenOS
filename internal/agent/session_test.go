package agent

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestSerializedRunnerOrdersOneSession(t *testing.T) {
	base := &blockingRunner{entered: make(chan string, 2), release: make(chan struct{})}
	runner := NewSerializedRunner(base)
	var wg sync.WaitGroup
	for _, id := range []string{"one", "two"} {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			_, _ = runner.Run(context.Background(), RunRequest{SessionID: "same", RunID: id})
		}(id)
	}
	select {
	case <-base.entered:
	case <-time.After(time.Second):
		t.Fatal("first run did not enter")
	}
	select {
	case second := <-base.entered:
		t.Fatalf("second same-session run entered early: %q", second)
	case <-time.After(25 * time.Millisecond):
	}
	base.release <- struct{}{}
	select {
	case <-base.entered:
	case <-time.After(time.Second):
		t.Fatal("second run did not enter")
	}
	base.release <- struct{}{}
	wg.Wait()
}

func TestNewExpiringSessionStoreUsesDefaults(t *testing.T) {
	store := NewExpiringSessionStore(0, 0)
	if store.maxMessages != DefaultMaxSessionMessages {
		t.Fatalf("max messages = %d, want %d", store.maxMessages, DefaultMaxSessionMessages)
	}
	if store.idleTimeout != 15*time.Minute {
		t.Fatalf("idle timeout = %s, want 15m", store.idleTimeout)
	}
	if store.now == nil {
		t.Fatal("clock is nil")
	}
}

func TestExpiringSessionStoreBoundsClonesAndDeletes(t *testing.T) {
	now := time.Date(2026, time.July, 13, 12, 0, 0, 0, time.UTC)
	store := newExpiringSessionStoreWithClock(2, time.Hour, func() time.Time { return now })
	messages := []Message{
		{Role: RoleSystem, Content: "ignore"},
		{Role: RoleUser, Content: "first"},
		{Role: RoleAssistant, Content: " second "},
		{Role: RoleUser, Content: "third", Attachments: []Attachment{{Kind: AttachmentKindImage, Data: []byte("private image")}}},
	}
	if err := store.Save(context.Background(), "session", messages); err != nil {
		t.Fatal(err)
	}
	messages[2].Content = "mutated"

	loaded, err := store.Load(context.Background(), "session")
	if err != nil {
		t.Fatal(err)
	}
	want := []Message{{Role: RoleAssistant, Content: "second"}, {Role: RoleUser, Content: "third"}}
	assertMessages(t, loaded, want)
	loaded[0].Content = "changed after load"

	loadedAgain, err := store.Load(context.Background(), "session")
	if err != nil {
		t.Fatal(err)
	}
	assertMessages(t, loadedAgain, want)
	store.Delete("session")
	deleted, err := store.Load(context.Background(), "session")
	if err != nil {
		t.Fatal(err)
	}
	if len(deleted) != 0 {
		t.Fatalf("deleted session = %#v, want empty", deleted)
	}
}

func TestExpiringSessionStoreExpiresAfterIdleTimeout(t *testing.T) {
	now := time.Date(2026, time.July, 13, 12, 0, 0, 0, time.UTC)
	store := newExpiringSessionStoreWithClock(20, 15*time.Minute, func() time.Time { return now })
	if err := store.Save(context.Background(), "session", []Message{{Role: RoleUser, Content: "hello"}}); err != nil {
		t.Fatal(err)
	}

	now = now.Add(14 * time.Minute)
	active, err := store.Load(context.Background(), "session")
	if err != nil || len(active) != 1 {
		t.Fatalf("active session = %#v, err=%v", active, err)
	}
	now = now.Add(15 * time.Minute)
	expired, err := store.Load(context.Background(), "session")
	if err != nil {
		t.Fatal(err)
	}
	if len(expired) != 0 {
		t.Fatalf("expired session = %#v, want empty", expired)
	}
}

func TestSerializedRunnerAllowsDifferentSessionsConcurrently(t *testing.T) {
	base := &blockingRunner{entered: make(chan string, 2), release: make(chan struct{})}
	runner := NewSerializedRunner(base)
	var wg sync.WaitGroup
	for _, sessionID := range []string{"one", "two"} {
		wg.Add(1)
		go func(sessionID string) {
			defer wg.Done()
			_, _ = runner.Run(context.Background(), RunRequest{SessionID: sessionID, RunID: sessionID})
		}(sessionID)
	}

	entered := make(map[string]bool)
	for len(entered) < 2 {
		select {
		case id := <-base.entered:
			entered[id] = true
		case <-time.After(time.Second):
			t.Fatalf("different sessions did not enter concurrently: %#v", entered)
		}
	}
	base.release <- struct{}{}
	base.release <- struct{}{}
	wg.Wait()
}

type blockingRunner struct {
	entered chan string
	release chan struct{}
}

func (r *blockingRunner) Run(ctx context.Context, req RunRequest) (RunResponse, error) {
	select {
	case r.entered <- req.RunID:
	case <-ctx.Done():
		return RunResponse{}, ctx.Err()
	}
	select {
	case <-r.release:
		return RunResponse{}, nil
	case <-ctx.Done():
		return RunResponse{}, ctx.Err()
	}
}
