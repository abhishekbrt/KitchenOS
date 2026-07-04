package agent

import (
	"context"
	"fmt"
	"reflect"
	"sync"
	"testing"
)

func TestMemorySessionStoreLoadMissing(t *testing.T) {
	store := NewMemorySessionStore(2)

	messages, err := store.Load(context.Background(), "missing")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(messages) != 0 {
		t.Fatalf("Load() messages = %d, want 0", len(messages))
	}
}

func TestMemorySessionStoreSaveLoadCopiesMessages(t *testing.T) {
	store := NewMemorySessionStore(10)
	input := []Message{{Role: RoleUser, Content: "hello"}}

	if err := store.Save(context.Background(), "session", input); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	input[0].Content = "mutated input"

	loaded, err := store.Load(context.Background(), "session")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if loaded[0].Content != "hello" {
		t.Fatalf("loaded content = %q, want %q", loaded[0].Content, "hello")
	}

	loaded[0].Content = "mutated loaded"
	loadedAgain, err := store.Load(context.Background(), "session")
	if err != nil {
		t.Fatalf("Load() again error = %v", err)
	}
	if loadedAgain[0].Content != "hello" {
		t.Fatalf("loadedAgain content = %q, want %q", loadedAgain[0].Content, "hello")
	}
}

func TestMemorySessionStoreTrimsOldestMessages(t *testing.T) {
	store := NewMemorySessionStore(3)
	messages := []Message{
		{Role: RoleUser, Content: "one"},
		{Role: RoleAssistant, Content: "two"},
		{Role: RoleUser, Content: "three"},
		{Role: RoleAssistant, Content: "four"},
	}

	if err := store.Save(context.Background(), "session", messages); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	loaded, err := store.Load(context.Background(), "session")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	want := []string{"two", "three", "four"}
	if len(loaded) != len(want) {
		t.Fatalf("loaded = %d, want %d", len(loaded), len(want))
	}
	for i := range want {
		if loaded[i].Content != want[i] {
			t.Fatalf("loaded[%d] = %q, want %q", i, loaded[i].Content, want[i])
		}
	}
}

func TestMemorySessionStoreNormalizesStoredMessages(t *testing.T) {
	store := NewMemorySessionStore(10)

	if err := store.Save(context.Background(), "session", []Message{
		{Role: RoleSystem, Content: "system"},
		{Role: RoleUser, Content: "  user  "},
		{Role: RoleUser, Attachments: []Attachment{{Kind: AttachmentKindImage, MIMEType: "image/jpeg", Data: []byte("image bytes")}}},
		{Role: RoleTool, Content: "tool"},
		{Role: RoleAssistant, Content: "  assistant  ", Attachments: []Attachment{{Kind: AttachmentKindImage, MIMEType: "image/jpeg", Data: []byte("reply image")}}},
		{Role: RoleUser, Content: "   "},
	}); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	loaded, err := store.Load(context.Background(), "session")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	want := []Message{
		{Role: RoleUser, Content: "user"},
		{Role: RoleAssistant, Content: "assistant"},
	}
	if len(loaded) != len(want) {
		t.Fatalf("loaded = %#v, want %#v", loaded, want)
	}
	for i := range want {
		if !reflect.DeepEqual(loaded[i], want[i]) {
			t.Fatalf("loaded[%d] = %#v, want %#v", i, loaded[i], want[i])
		}
	}
}

func TestMemorySessionStoreConcurrentAccess(t *testing.T) {
	store := NewMemorySessionStore(20)
	ctx := context.Background()

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sessionID := fmt.Sprintf("session-%d", i%5)
			_ = store.Save(ctx, sessionID, []Message{{Role: RoleUser, Content: fmt.Sprintf("message-%d", i)}})
			_, _ = store.Load(ctx, sessionID)
		}(i)
	}
	wg.Wait()
}
