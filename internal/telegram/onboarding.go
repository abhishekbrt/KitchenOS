package telegram

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"kitchenos/internal/chat"
)

const (
	requestAccessCallback = "access:request"
	approvePrefix         = "approve:"
	rejectPrefix          = "reject:"
)

func (b *Bot) authorization(ctx context.Context, userID int64) (bool, error) {
	if userID <= 0 {
		return false, nil
	}
	if userID == b.adminID || b.allowed.Allows(userID) {
		return true, nil
	}
	if b.access == nil {
		return false, nil
	}
	approved, err := b.access.IsTelegramApproved(ctx, userID)
	if err != nil {
		b.logger.Error("telegram.access.lookup_failed")
		return false, fmt.Errorf("look up Telegram access: %w", err)
	}
	return approved, nil
}

func isUnknownStart(update Update, authorized bool) bool {
	message := update.Message
	return message != nil && message.From != nil && !message.From.IsBot && message.Chat.Type == "private" &&
		!authorized && strings.TrimSpace(message.Text) == "/start"
}

func (b *Bot) handleUnknownStart(ctx context.Context, update Update) updateResult {
	result := updateResult{updateID: update.UpdateID, disposition: dispositionCompleted}
	message := update.Message
	if message == nil || message.From == nil || message.Chat.Type != "private" {
		return result
	}
	markup := &InlineKeyboardMarkup{InlineKeyboard: [][]InlineKeyboardButton{{{Text: "Request access", CallbackData: requestAccessCallback}}}}
	_, err := b.onboarding.SendMessageWithKeyboard(ctx, message.Chat.ID, "Welcome to KitchenOS 👋\n\nThis is a private bot. Tap below to request access.", markup)
	return classifyOnboardingResult(result, err)
}

func (b *Bot) handleAccessCallback(ctx context.Context, update Update) updateResult {
	result := updateResult{updateID: update.UpdateID, disposition: dispositionCompleted}
	query := update.CallbackQuery
	if query == nil || query.Message == nil || query.Message.Chat.Type != "private" || query.From.IsBot {
		return result
	}
	if query.Data == requestAccessCallback {
		return b.handleAccessRequest(ctx, result, query)
	}
	approve := strings.HasPrefix(query.Data, approvePrefix)
	reject := strings.HasPrefix(query.Data, rejectPrefix)
	if !approve && !reject {
		return classifyOnboardingResult(result, b.onboarding.AnswerCallbackQuery(ctx, query.ID, "This action is no longer available."))
	}
	if query.From.ID != b.adminID {
		return classifyOnboardingResult(result, b.onboarding.AnswerCallbackQuery(ctx, query.ID, "You are not authorized to do that."))
	}
	prefix := rejectPrefix
	if approve {
		prefix = approvePrefix
	}
	token := strings.TrimPrefix(query.Data, prefix)
	decision, err := b.access.DecideTelegramAccess(ctx, token, approve)
	if err != nil {
		_ = b.onboarding.AnswerCallbackQuery(ctx, query.ID, "This request is invalid or expired.")
		return result
	}
	if decision.State == AccessExpired {
		_ = b.onboarding.AnswerCallbackQuery(ctx, query.ID, "This request has expired.")
		return result
	}
	status := "Access rejected"
	userText := "Your KitchenOS access request was not approved."
	if decision.State == AccessApproved {
		status = "Access approved"
		userText = "You are approved! 🎉\n\nYou can now send a message or food photo to KitchenOS."
	}
	if err := b.onboarding.AnswerCallbackQuery(ctx, query.ID, status); err != nil {
		return classifyOnboardingResult(result, err)
	}
	if decision.AlreadyDecided && decision.UserID == 0 {
		return result
	}
	if decision.UserID > 0 && !decision.ApplicantNotified {
		if _, err := b.onboarding.SendMessageWithKeyboard(ctx, decision.UserID, userText, nil); err != nil {
			return classifyOnboardingResult(result, err)
		}
		if err := b.access.MarkTelegramApplicantNotified(ctx, token); err != nil {
			return classifyOnboardingResult(result, err)
		}
	}
	messageID := decision.AdminMessageID
	if messageID == 0 {
		messageID = query.Message.MessageID
	}
	if err := b.onboarding.EditMessageText(ctx, b.adminID, messageID, status); err != nil {
		return classifyOnboardingResult(result, err)
	}
	if err := b.access.CompleteTelegramDecisionNotification(ctx, token); err != nil {
		return classifyOnboardingResult(result, err)
	}
	b.logger.Info("telegram.access.decided", "decision", decision.State)
	return result
}

func (b *Bot) handleAccessRequest(ctx context.Context, result updateResult, query *CallbackQuery) updateResult {
	authorized, err := b.authorization(ctx, query.From.ID)
	if err != nil {
		return classifyOnboardingResult(result, err)
	}
	if authorized {
		return classifyOnboardingResult(result, b.onboarding.AnswerCallbackQuery(ctx, query.ID, "You already have access."))
	}
	name := safeDisplayName(query.From.FirstName)
	request, err := b.access.RequestTelegramAccess(ctx, query.From.ID, name)
	if err != nil {
		return classifyOnboardingResult(result, err)
	}
	if request.RetryAfter > 0 {
		return classifyOnboardingResult(result, b.onboarding.AnswerCallbackQuery(ctx, query.ID, "Please wait before requesting access again."))
	}
	if !request.AdminNotified {
		markup := &InlineKeyboardMarkup{InlineKeyboard: [][]InlineKeyboardButton{{
			{Text: "Approve", CallbackData: approvePrefix + request.Token},
			{Text: "Reject", CallbackData: rejectPrefix + request.Token},
		}}}
		message, err := b.onboarding.SendMessageWithKeyboard(ctx, b.adminID, fmt.Sprintf("New KitchenOS access request\n\nName: %s", name), markup)
		if err != nil {
			return classifyOnboardingResult(result, err)
		}
		if err := b.access.RecordTelegramAdminMessage(ctx, request.Token, message.MessageID); err != nil {
			return classifyOnboardingResult(result, err)
		}
	}
	return classifyOnboardingResult(result, b.onboarding.AnswerCallbackQuery(ctx, query.ID, "Your access request was sent."))
}

func safeDisplayName(value string) string {
	value = strings.Join(strings.Fields(value), " ")
	if value == "" {
		return "Telegram user"
	}
	runes := []rune(value)
	if len(runes) > 80 {
		value = string(runes[:80])
	}
	return value
}

func classifyOnboardingResult(result updateResult, err error) updateResult {
	if err == nil {
		return result
	}
	result.err = fmt.Errorf("%w: onboarding delivery: %w", chat.ErrDelivery, err)
	result.disposition, result.retryAfter = classifyTelegramError(err)
	if errors.Is(err, context.Canceled) {
		result.disposition = dispositionCanceled
	}
	return result
}
