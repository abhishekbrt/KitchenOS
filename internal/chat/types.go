// Package chat coordinates transport-neutral inbound message handling.
package chat

import (
	"context"
	"errors"

	"kitchenos/internal/agent"
)

// ErrDelivery marks send or delivery-receipt failures that a transport may retry.
var ErrDelivery = errors.New("chat delivery failed")

const (
	// MaxImageBytes bounds image inputs before they reach the model.
	MaxImageBytes = 10 * 1024 * 1024
	// ImageTooLargeReply is returned for images above the application limit.
	ImageTooLargeReply = "That image is too large for me to analyze. Please send an image under 10 MB."
	// ImageDownloadReply is returned when a transport cannot retrieve an image.
	ImageDownloadReply = "I couldn't download that image. Please try sending it again."
)

// Responder runs the agent for an accepted input message.
type Responder interface {
	Run(ctx context.Context, req agent.RunRequest) (agent.RunResponse, error)
}

// CommandHandler handles deterministic user commands before agent execution.
type CommandHandler interface {
	Handle(ctx context.Context, sessionID, inputID, text string) (handled bool, reply string, err error)
}

// ReplyReceipt is the durable delivery state for one transport input.
type ReplyReceipt struct {
	Found     bool
	Delivered bool
	Reply     string
}

// ReplyReceipts stores encrypted replies and their delivery state.
type ReplyReceipts interface {
	LookupReply(ctx context.Context, sessionID, inputID string) (ReplyReceipt, error)
	RecordReply(ctx context.Context, sessionID, inputID, reply string) error
	MarkDelivered(ctx context.Context, sessionID, inputID string) error
}

// SessionExecutor serializes complete message lifecycles for one session.
type SessionExecutor interface {
	Do(sessionID string, fn func())
}

// Sender delivers a complete logical reply through one transport.
type Sender interface {
	Send(ctx context.Context, runID, reply string) error
}

// SenderFunc adapts a function to Sender.
type SenderFunc func(ctx context.Context, runID, reply string) error

// Send calls f.
func (f SenderFunc) Send(ctx context.Context, runID, reply string) error {
	return f(ctx, runID, reply)
}

// Input is a provider-neutral accepted transport message.
type Input struct {
	RunID     string
	SessionID string
	InputID   string
	Text      string
	Message   agent.Message
	Metadata  map[string]string
}
