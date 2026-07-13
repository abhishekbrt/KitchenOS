package telegram

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	rand "math/rand/v2"
	"sync"
	"time"

	"kitchenos/internal/agent"
	"kitchenos/internal/chat"
)

const defaultPollTimeoutSeconds = 30

type botAPI interface {
	GetMe(ctx context.Context) (User, error)
	DeleteWebhook(ctx context.Context) error
	GetUpdates(ctx context.Context, offset int64, timeoutSeconds int) ([]Update, error)
	fileAPI
	messageAPI
}

// Bot receives Telegram updates and delegates accepted inputs to the chat service.
type Bot struct {
	api         botAPI
	service     *chat.Service
	allowed     *AllowedUsers
	logger      *slog.Logger
	pollTimeout int
	wait        func(context.Context, time.Duration) error
	jitter      func() float64
}

// NewBot creates a private allowlist-gated Telegram long poller.
func NewBot(api botAPI, service *chat.Service, allowed *AllowedUsers, logger *slog.Logger) (*Bot, error) {
	if api == nil {
		return nil, errors.New("Telegram API client is required")
	}
	if service == nil {
		return nil, errors.New("chat service is required")
	}
	if allowed == nil || len(allowed.ids) == 0 {
		return nil, errors.New("allowed Telegram users are required")
	}
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Bot{api: api, service: service, allowed: allowed, logger: logger, pollTimeout: defaultPollTimeoutSeconds, wait: waitContext, jitter: rand.Float64}, nil
}

// Run validates the bot and long-polls until ctx is canceled.
func (b *Bot) Run(ctx context.Context) error {
	if _, err := b.api.GetMe(ctx); err != nil {
		return fmt.Errorf("authenticate Telegram bot: %w", err)
	}
	if err := b.api.DeleteWebhook(ctx); err != nil {
		return fmt.Errorf("remove Telegram webhook: %w", err)
	}
	b.logger.Info("app.ready", "transport", "telegram")

	var offset int64
	attempt := 0
	for ctx.Err() == nil {
		updates, err := b.api.GetUpdates(ctx, offset, b.pollTimeout)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			if fatalTelegramError(err) {
				return fmt.Errorf("poll Telegram updates: %w", err)
			}
			delay := retryDelay(err, attempt, b.jitter())
			attempt++
			b.logger.Warn("telegram.poll.retry", "delay_ms", delay.Milliseconds(), "error", err)
			if err := b.wait(ctx, delay); err != nil {
				break
			}
			continue
		}
		if !b.processBatch(ctx, updates) {
			delay := retryDelay(errors.New("Telegram delivery incomplete"), attempt, b.jitter())
			attempt++
			b.logger.Warn("telegram.batch.retry", "delay_ms", delay.Milliseconds())
			if err := b.wait(ctx, delay); err != nil {
				break
			}
			continue
		}
		attempt = 0
		for _, update := range updates {
			if update.UpdateID >= offset {
				offset = update.UpdateID + 1
			}
		}
	}
	b.logger.Info("app.shutdown", "transport", "telegram", "reason", ctx.Err())
	return nil
}

func (b *Bot) processBatch(ctx context.Context, updates []Update) bool {
	var wg sync.WaitGroup
	results := make(chan bool, len(updates))
	for _, update := range updates {
		update := update
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- b.handleUpdate(ctx, update)
		}()
	}
	wg.Wait()
	close(results)
	complete := true
	for result := range results {
		complete = complete && result
	}
	return complete
}

func (b *Bot) handleUpdate(ctx context.Context, update Update) bool {
	accepted, ok, reason := ExtractAcceptedUpdate(update, b.allowed)
	if !ok {
		b.logger.Debug("telegram.update.ignored", "update_id", update.UpdateID, "reason", string(reason))
		return true
	}
	accepted.Input.RunID = agent.NewRunID()
	if accepted.Photo != nil {
		data, mimeType, err := downloadPhoto(ctx, b.api, *accepted.Photo, chat.MaxImageBytes)
		if err != nil {
			reply := chat.ImageDownloadReply
			if errors.Is(err, errImageTooLarge) {
				reply = chat.ImageTooLargeReply
			}
			if sendErr := (sender{api: b.api, chatID: accepted.ChatID}).Send(ctx, accepted.Input.RunID, reply); sendErr != nil {
				b.logger.Warn("telegram.reply.send_failed", "run_id", accepted.Input.RunID, "chat_id", accepted.ChatID, "error", sendErr)
				return false
			}
			return true
		}
		accepted.Input.Message.Attachments = []agent.Attachment{{Kind: agent.AttachmentKindImage, MIMEType: mimeType, Data: data}}
	}
	b.logger.Info("telegram.message.accepted", "run_id", accepted.Input.RunID, "session_id", accepted.Input.SessionID, "chat_id", accepted.ChatID, "update_id", accepted.UpdateID, "has_image", accepted.Photo != nil)
	if err := b.service.Handle(ctx, accepted.Input, sender{api: b.api, chatID: accepted.ChatID}); err != nil {
		b.logger.Warn("telegram.message.handle_failed", "run_id", accepted.Input.RunID, "chat_id", accepted.ChatID, "error", err)
		return !errors.Is(err, chat.ErrDelivery)
	}
	return true
}

func fatalTelegramError(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && (apiErr.Code == httpStatusUnauthorized || apiErr.Code == httpStatusNotFound)
}

const (
	httpStatusUnauthorized = 401
	httpStatusNotFound     = 404
)

func retryDelay(err error, attempt int, jitter float64) time.Duration {
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.RetryAfter > 0 {
		return apiErr.RetryAfter
	}
	if attempt > 5 {
		attempt = 5
	}
	base := time.Second * time.Duration(math.Pow(2, float64(attempt)))
	factor := 0.8 + 0.4*jitter
	delay := time.Duration(float64(base) * factor)
	if delay > 30*time.Second {
		return 30 * time.Second
	}
	return delay
}

func waitContext(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
