package telegram

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	rand "math/rand/v2"
	"sort"
	"sync"
	"time"

	"kitchenos/internal/agent"
	"kitchenos/internal/chat"
)

const (
	defaultPollTimeoutSeconds = 30
	maxSessionWorkers         = 8
	maxDeliveryAttempts       = 10
)

type botAPI interface {
	GetMe(ctx context.Context) (User, error)
	DeleteWebhook(ctx context.Context) error
	GetUpdates(ctx context.Context, offset int64, timeoutSeconds int) ([]Update, error)
	fileAPI
	messageAPI
}

type acceptedWork struct {
	accepted AcceptedUpdate
}

type batchOutcome struct {
	nextOffset int64
	retryErr   error
	retryAfter time.Duration
	retryCount int
	fatalErr   error
}

// Bot receives Telegram updates and delegates accepted inputs to the chat service.
type Bot struct {
	api           botAPI
	service       *chat.Service
	allowed       *AllowedUsers
	logger        *slog.Logger
	pollTimeout   int
	wait          func(context.Context, time.Duration) error
	jitter        func() float64
	terminalCache map[int64]updateResult
	attempts      map[int64]int
	adminID       int64
	access        AccessStore
	onboarding    onboardingAPI
}

// NewBotWithOnboarding creates a bot with durable user-requested access approval.
func NewBotWithOnboarding(api interface {
	botAPI
	onboardingAPI
}, service *chat.Service, allowed *AllowedUsers, adminID int64, access AccessStore, logger *slog.Logger) (*Bot, error) {
	bot, err := NewBot(api, service, allowed, logger)
	if err != nil {
		return nil, err
	}
	if adminID <= 0 {
		return nil, errors.New("Telegram administrator user ID is required")
	}
	if access == nil {
		return nil, errors.New("Telegram access store is required")
	}
	bot.adminID = adminID
	bot.access = access
	bot.onboarding = api
	return bot, nil
}

// NewBot creates a private allowlist-gated Telegram long poller.
func NewBot(api botAPI, service *chat.Service, allowed *AllowedUsers, logger *slog.Logger) (*Bot, error) {
	if api == nil {
		return nil, errors.New("Telegram API client is required")
	}
	if service == nil {
		return nil, errors.New("chat service is required")
	}
	if allowed == nil {
		return nil, errors.New("allowed Telegram users are required")
	}
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Bot{
		api:           api,
		service:       service,
		allowed:       allowed,
		logger:        logger,
		pollTimeout:   defaultPollTimeoutSeconds,
		wait:          waitContext,
		jitter:        rand.Float64,
		terminalCache: make(map[int64]updateResult),
		attempts:      make(map[int64]int),
	}, nil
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
	pollAttempt := 0
	for ctx.Err() == nil {
		updates, err := b.api.GetUpdates(ctx, offset, b.pollTimeout)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			disposition, _ := classifyTelegramError(err)
			if disposition == dispositionFatal {
				return fmt.Errorf("poll Telegram updates: %w", err)
			}
			delay := retryDelay(err, pollAttempt, b.jitter())
			pollAttempt++
			b.logger.Warn("telegram.poll.retry", "delay_ms", delay.Milliseconds(), "error", err)
			if err := b.wait(ctx, delay); err != nil {
				break
			}
			continue
		}
		pollAttempt = 0
		outcome := b.processBatch(ctx, offset, updates)
		if outcome.fatalErr != nil {
			return fmt.Errorf("process Telegram update: %w", outcome.fatalErr)
		}
		offset = outcome.nextOffset
		if outcome.retryErr != nil {
			delay := outcome.retryAfter
			if delay <= 0 {
				delay = retryDelay(outcome.retryErr, outcome.retryCount-1, b.jitter())
			}
			b.logger.Warn("telegram.delivery.retry", "attempt", outcome.retryCount, "delay_ms", delay.Milliseconds())
			if err := b.wait(ctx, delay); err != nil {
				break
			}
		}
	}
	b.logger.Info("app.shutdown", "transport", "telegram", "reason", ctx.Err())
	return nil
}

func (b *Bot) processBatch(ctx context.Context, offset int64, updates []Update) batchOutcome {
	ordered := append([]Update(nil), updates...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].UpdateID < ordered[j].UpdateID })
	results := make(map[int64]updateResult, len(ordered))
	groups := make(map[string][]acceptedWork)
	groupOrder := make([]string, 0)

	for _, update := range ordered {
		if update.UpdateID < offset {
			continue
		}
		if cached, ok := b.terminalCache[update.UpdateID]; ok {
			results[update.UpdateID] = cached
			continue
		}
		if b.onboarding != nil && update.CallbackQuery != nil {
			results[update.UpdateID] = b.handleAccessCallback(ctx, update)
			continue
		}
		authorizedID := int64(0)
		authorized := false
		if update.Message != nil && update.Message.From != nil {
			authorizedID = update.Message.From.ID
			var authErr error
			authorized, authErr = b.authorization(ctx, authorizedID)
			if authErr != nil {
				results[update.UpdateID] = classifyOnboardingResult(updateResult{updateID: update.UpdateID}, authErr)
				continue
			}
		}
		if b.onboarding != nil && isUnknownStart(update, authorized) {
			results[update.UpdateID] = b.handleUnknownStart(ctx, update)
			continue
		}
		accepted, ok, reason := extractAcceptedUpdate(update, func(userID int64) bool { return userID == authorizedID && authorized })
		if !ok {
			b.logger.Debug("telegram.update.ignored", "reason", string(reason))
			results[update.UpdateID] = updateResult{updateID: update.UpdateID, disposition: dispositionCompleted}
			continue
		}
		if _, exists := groups[accepted.Input.SessionID]; !exists {
			groupOrder = append(groupOrder, accepted.Input.SessionID)
		}
		groups[accepted.Input.SessionID] = append(groups[accepted.Input.SessionID], acceptedWork{accepted: accepted})
	}

	resultCh := make(chan updateResult, len(ordered))
	semaphore := make(chan struct{}, maxSessionWorkers)
	var wg sync.WaitGroup
	for _, sessionID := range groupOrder {
		work := groups[sessionID]
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case semaphore <- struct{}{}:
				defer func() { <-semaphore }()
			case <-ctx.Done():
				for _, item := range work {
					resultCh <- updateResult{updateID: item.accepted.UpdateID, sessionID: item.accepted.Input.SessionID, disposition: dispositionCanceled, err: ctx.Err()}
				}
				return
			}
			for _, item := range work {
				if ctx.Err() != nil {
					resultCh <- updateResult{updateID: item.accepted.UpdateID, sessionID: item.accepted.Input.SessionID, disposition: dispositionCanceled, err: ctx.Err()}
					continue
				}
				resultCh <- b.handleAccepted(ctx, item.accepted)
			}
		}()
	}
	wg.Wait()
	close(resultCh)
	for result := range resultCh {
		results[result.updateID] = result
	}

	outcome := batchOutcome{nextOffset: offset}
	blocked := false
	for _, update := range ordered {
		if update.UpdateID < offset {
			continue
		}
		result, ok := results[update.UpdateID]
		if !ok {
			continue
		}
		if result.disposition == dispositionFatal {
			outcome.fatalErr = result.err
			return outcome
		}
		if result.disposition == dispositionRetryable {
			b.attempts[result.updateID]++
			result.attempts = b.attempts[result.updateID]
			if result.attempts >= maxDeliveryAttempts {
				result.disposition = dispositionAbandoned
				delete(b.attempts, result.updateID)
				b.logger.Error("telegram.delivery.abandoned", "attempts", result.attempts)
			} else {
				if !blocked {
					outcome.nextOffset = result.updateID
				}
				blocked = true
				if outcome.retryErr == nil {
					outcome.retryErr = result.err
				}
				if result.retryAfter > outcome.retryAfter {
					outcome.retryAfter = result.retryAfter
				}
				if result.attempts > outcome.retryCount {
					outcome.retryCount = result.attempts
				}
				continue
			}
		}
		if result.disposition == dispositionCanceled {
			if !blocked {
				outcome.nextOffset = result.updateID
			}
			blocked = true
			continue
		}
		if result.terminal() {
			delete(b.attempts, result.updateID)
			if blocked {
				b.terminalCache[result.updateID] = result
			} else {
				outcome.nextOffset = result.updateID + 1
				delete(b.terminalCache, result.updateID)
			}
			if result.disposition == dispositionPermanent {
				b.logger.Error("telegram.delivery.permanent")
			}
		}
	}
	for updateID := range b.terminalCache {
		if updateID < outcome.nextOffset {
			delete(b.terminalCache, updateID)
		}
	}
	return outcome
}

func (b *Bot) handleUpdate(ctx context.Context, update Update) updateResult {
	if b.onboarding != nil && update.CallbackQuery != nil {
		return b.handleAccessCallback(ctx, update)
	}
	authorizedID := int64(0)
	authorized := false
	if update.Message != nil && update.Message.From != nil {
		authorizedID = update.Message.From.ID
		var err error
		authorized, err = b.authorization(ctx, authorizedID)
		if err != nil {
			return classifyOnboardingResult(updateResult{updateID: update.UpdateID}, err)
		}
	}
	if b.onboarding != nil && isUnknownStart(update, authorized) {
		return b.handleUnknownStart(ctx, update)
	}
	accepted, ok, reason := extractAcceptedUpdate(update, func(userID int64) bool { return userID == authorizedID && authorized })
	if !ok {
		b.logger.Debug("telegram.update.ignored", "reason", string(reason))
		return updateResult{updateID: update.UpdateID, disposition: dispositionCompleted}
	}
	return b.handleAccepted(ctx, accepted)
}

func (b *Bot) handleAccepted(ctx context.Context, accepted AcceptedUpdate) updateResult {
	result := updateResult{updateID: accepted.UpdateID, sessionID: accepted.Input.SessionID, disposition: dispositionCompleted}
	accepted.Input.RunID = agent.NewRunID()
	if accepted.Photo != nil {
		data, mimeType, err := downloadPhoto(ctx, b.api, *accepted.Photo, chat.MaxImageBytes)
		if err != nil {
			reply := chat.ImageDownloadReply
			if errors.Is(err, errImageTooLarge) {
				reply = chat.ImageTooLargeReply
			}
			if sendErr := (sender{api: b.api, chatID: accepted.ChatID}).Send(ctx, accepted.Input.RunID, reply); sendErr != nil {
				result.err = sendErr
				result.disposition, result.retryAfter = classifyTelegramError(sendErr)
			}
			return result
		}
		accepted.Input.Message.Attachments = []agent.Attachment{{Kind: agent.AttachmentKindImage, MIMEType: mimeType, Data: data}}
	}
	b.logger.Info("telegram.message.accepted", "has_image", accepted.Photo != nil)
	if err := b.service.Handle(ctx, accepted.Input, sender{api: b.api, chatID: accepted.ChatID}); err != nil {
		if !errors.Is(err, chat.ErrDelivery) {
			if errors.Is(err, context.Canceled) {
				result.disposition = dispositionCanceled
				result.err = err
			}
			return result
		}
		result.err = err
		result.disposition, result.retryAfter = classifyTelegramError(err)
	}
	return result
}

func retryDelay(err error, attempt int, jitter float64) time.Duration {
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.RetryAfter > 0 {
		return apiErr.RetryAfter
	}
	if attempt < 0 {
		attempt = 0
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
