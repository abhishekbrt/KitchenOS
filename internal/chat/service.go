package chat

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"kitchenos/internal/agent"
)

// Service handles commands, agent execution, sending, and delivery tracking.
type Service struct {
	responder  Responder
	commands   CommandHandler
	deliveries ReplyReceipts
	executor   SessionExecutor
	logger     *slog.Logger
}

// NewServiceWithExecutor creates message handling serialized across each complete session lifecycle.
func NewServiceWithExecutor(responder Responder, commands CommandHandler, deliveries ReplyReceipts, executor SessionExecutor, logger *slog.Logger) (*Service, error) {
	service, err := NewService(responder, commands, deliveries, logger)
	if err != nil {
		return nil, err
	}
	if executor == nil {
		return nil, errors.New("chat session executor is required")
	}
	service.executor = executor
	return service, nil
}

// NewService creates transport-neutral message handling.
func NewService(responder Responder, commands CommandHandler, deliveries ReplyReceipts, logger *slog.Logger) (*Service, error) {
	if responder == nil {
		return nil, errors.New("chat responder is required")
	}
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Service{responder: responder, commands: commands, deliveries: deliveries, logger: logger}, nil
}

// Handle processes one accepted message and delivers its reply.
func (s *Service) Handle(ctx context.Context, input Input, sender Sender) error {
	if s == nil || s.responder == nil {
		return errors.New("chat service is required")
	}
	if strings.TrimSpace(input.SessionID) == "" {
		return errors.New("chat session ID is required")
	}
	if strings.TrimSpace(input.InputID) == "" {
		return errors.New("chat input ID is required")
	}
	if sender == nil {
		return errors.New("chat sender is required")
	}
	if s.executor != nil {
		var err error
		s.executor.Do(input.SessionID, func() {
			err = s.handle(ctx, input, sender)
		})
		return err
	}
	return s.handle(ctx, input, sender)
}

func (s *Service) handle(ctx context.Context, input Input, sender Sender) error {
	if s.deliveries != nil {
		receipt, err := s.deliveries.LookupReply(ctx, input.SessionID, input.InputID)
		if err != nil {
			return fmt.Errorf("look up chat reply receipt: %w", err)
		}
		if receipt.Found {
			if receipt.Delivered {
				return nil
			}
			if receipt.Reply != "" {
				if err := sender.Send(ctx, agent.NewRunID(), receipt.Reply); err != nil {
					return fmt.Errorf("%w: replay chat reply: %w", ErrDelivery, err)
				}
			}
			if err := s.deliveries.MarkDelivered(ctx, input.SessionID, input.InputID); err != nil {
				return fmt.Errorf("%w: mark replayed reply delivered: %w", ErrDelivery, err)
			}
			s.logger.Info("chat.reply.replayed")
			return nil
		}
	}

	if s.commands != nil {
		handled, reply, err := s.commands.Handle(ctx, input.SessionID, input.InputID, input.Text)
		if err != nil {
			return fmt.Errorf("handle chat command: %w", err)
		}
		if handled {
			if s.deliveries != nil {
				// The command side effect and receipt write are not atomic across a
				// process crash; command-specific transactions would be needed to
				// close that residual interval.
				if err := s.deliveries.RecordReply(ctx, input.SessionID, input.InputID, reply); err != nil {
					return fmt.Errorf("record command reply: %w", err)
				}
			}
			if reply != "" {
				if err := sender.Send(ctx, agent.NewRunID(), reply); err != nil {
					return fmt.Errorf("%w: send command reply: %w", ErrDelivery, err)
				}
			}
			if s.deliveries != nil {
				if err := s.deliveries.MarkDelivered(ctx, input.SessionID, input.InputID); err != nil {
					return fmt.Errorf("%w: mark command reply delivered: %w", ErrDelivery, err)
				}
			}
			return nil
		}
	}

	runID := input.RunID
	if runID == "" {
		runID = agent.NewRunID()
	}
	message := input.Message
	if message.Role == "" {
		message.Role = agent.RoleUser
	}
	if message.Content == "" {
		message.Content = input.Text
	}
	resp, runErr := s.responder.Run(ctx, agent.RunRequest{
		RunID:     runID,
		SessionID: input.SessionID,
		InputID:   input.InputID,
		AgentName: agent.DefaultAgentName,
		Input:     []agent.Message{message},
		Metadata:  cloneMetadata(input.Metadata),
	})
	if runErr != nil {
		s.logger.Error("agent.reply_failed", "run_id", runID, "session_id", input.SessionID, "error", runErr)
	}
	if resp.Output.Content == "" {
		s.logger.Warn("chat.reply.skipped", "run_id", runID, "session_id", input.SessionID, "reason", "empty_agent_reply")
		return runErr
	}
	if err := sender.Send(ctx, runID, resp.Output.Content); err != nil {
		return fmt.Errorf("%w: send chat reply: %w", ErrDelivery, err)
	}
	if runErr == nil && s.deliveries != nil {
		if err := s.deliveries.MarkDelivered(ctx, input.SessionID, input.InputID); err != nil {
			return fmt.Errorf("%w: mark chat reply delivered: %w", ErrDelivery, err)
		}
	}
	return runErr
}

func cloneMetadata(metadata map[string]string) map[string]string {
	if metadata == nil {
		return nil
	}
	cloned := make(map[string]string, len(metadata))
	for key, value := range metadata {
		cloned[key] = value
	}
	return cloned
}
