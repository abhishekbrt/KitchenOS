package telegram

import (
	"context"
	"time"
)

const (
	AccessPending  = "pending"
	AccessApproved = "approved"
	AccessRejected = "rejected"
	AccessExpired  = "expired"
)

// AccessRequestResult describes a newly created or reusable request.
type AccessRequestResult struct {
	Token         string
	State         string
	Created       bool
	RetryAfter    time.Duration
	AdminNotified bool
}

// AccessDecision is the durable result of an administrator action.
type AccessDecision struct {
	UserID            int64
	DisplayName       string
	State             string
	AlreadyDecided    bool
	AdminMessageID    int64
	ApplicantNotified bool
}

// AccessStore persists Telegram onboarding without exposing SQL to the transport.
type AccessStore interface {
	IsTelegramApproved(ctx context.Context, userID int64) (bool, error)
	RequestTelegramAccess(ctx context.Context, userID int64, displayName string) (AccessRequestResult, error)
	RecordTelegramAdminMessage(ctx context.Context, token string, messageID int64) error
	DecideTelegramAccess(ctx context.Context, token string, approve bool) (AccessDecision, error)
	MarkTelegramApplicantNotified(ctx context.Context, token string) error
	CompleteTelegramDecisionNotification(ctx context.Context, token string) error
}

type onboardingAPI interface {
	SendMessageWithKeyboard(ctx context.Context, chatID int64, text string, markup *InlineKeyboardMarkup) (Message, error)
	AnswerCallbackQuery(ctx context.Context, callbackID, text string) error
	EditMessageText(ctx context.Context, chatID, messageID int64, text string) error
}
