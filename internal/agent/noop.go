package agent

import "context"

// NoopSessionStore is a SessionStore that intentionally stores nothing.
type NoopSessionStore struct{}

// Load returns no messages.
func (NoopSessionStore) Load(_ context.Context, _ string) ([]Message, error) {
	return nil, nil
}

// Save discards messages.
func (NoopSessionStore) Save(_ context.Context, _ string, _ []Message) error {
	return nil
}

// NoopEventSink discards runner events.
type NoopEventSink struct{}

// Emit discards an event.
func (NoopEventSink) Emit(_ context.Context, _ RunEvent) {}
