package agent

import (
	"context"
	"strings"
	"sync"
)

// MemorySessionStore stores bounded conversation history in process memory.
type MemorySessionStore struct {
	mu          sync.RWMutex
	maxMessages int
	sessions    map[string][]Message
}

var _ SessionStore = (*MemorySessionStore)(nil)

// NewMemorySessionStore creates an in-memory session store.
func NewMemorySessionStore(maxMessages int) *MemorySessionStore {
	if maxMessages <= 0 {
		maxMessages = DefaultMaxSessionMessages
	}
	return &MemorySessionStore{
		maxMessages: maxMessages,
		sessions:    make(map[string][]Message),
	}
}

// Load returns a copy of the stored messages for sessionID.
func (s *MemorySessionStore) Load(_ context.Context, sessionID string) ([]Message, error) {
	if sessionID == "" {
		return nil, nil
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	return cloneMessages(s.sessions[sessionID]), nil
}

// Save stores a bounded copy of user and assistant messages for sessionID.
func (s *MemorySessionStore) Save(_ context.Context, sessionID string, messages []Message) error {
	if sessionID == "" {
		return nil
	}

	normalized := normalizeSessionMessages(messages)
	if len(normalized) > s.maxMessages {
		normalized = normalized[len(normalized)-s.maxMessages:]
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.sessions[sessionID] = cloneMessages(normalized)
	return nil
}

func normalizeSessionMessages(messages []Message) []Message {
	normalized := make([]Message, 0, len(messages))
	for _, message := range messages {
		switch message.Role {
		case RoleUser, RoleAssistant:
		default:
			continue
		}

		message.Content = strings.TrimSpace(message.Content)
		if message.Content == "" {
			continue
		}
		message.Attachments = nil
		normalized = append(normalized, message)
	}
	return normalized
}

func cloneMessages(messages []Message) []Message {
	if len(messages) == 0 {
		return nil
	}
	cloned := make([]Message, len(messages))
	copy(cloned, messages)
	for i := range cloned {
		cloned[i].Attachments = cloneAttachments(cloned[i].Attachments)
		cloned[i].ToolCalls = cloneToolCalls(cloned[i].ToolCalls)
	}
	return cloned
}

func cloneAttachments(attachments []Attachment) []Attachment {
	if len(attachments) == 0 {
		return nil
	}
	cloned := make([]Attachment, len(attachments))
	copy(cloned, attachments)
	for i := range cloned {
		cloned[i].Data = cloneBytes(cloned[i].Data)
	}
	return cloned
}

func cloneToolCalls(calls []ToolCall) []ToolCall {
	if len(calls) == 0 {
		return nil
	}
	cloned := make([]ToolCall, len(calls))
	copy(cloned, calls)
	for i := range cloned {
		cloned[i].ThoughtSignature = cloneBytes(cloned[i].ThoughtSignature)
		if len(cloned[i].Arguments) == 0 {
			continue
		}
		args := make(map[string]any, len(cloned[i].Arguments))
		for key, value := range cloned[i].Arguments {
			args[key] = value
		}
		cloned[i].Arguments = args
	}
	return cloned
}

func cloneBytes(value []byte) []byte {
	if len(value) == 0 {
		return nil
	}
	cloned := make([]byte, len(value))
	copy(cloned, value)
	return cloned
}
