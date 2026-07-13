package telegram

import (
	"fmt"
	"strings"

	"kitchenos/internal/agent"
	"kitchenos/internal/chat"
)

// IgnoreReason explains why a Telegram update was not accepted.
type IgnoreReason string

const (
	IgnoreNone           IgnoreReason = ""
	IgnoreNoMessage      IgnoreReason = "no_message"
	IgnoreNonPrivate     IgnoreReason = "non_private_chat"
	IgnoreMissingSender  IgnoreReason = "missing_sender"
	IgnoreBotSender      IgnoreReason = "bot_sender"
	IgnoreNotAllowlisted IgnoreReason = "not_allowlisted"
	IgnoreUnsupported    IgnoreReason = "empty_or_unsupported"
)

const captionlessPhotoPrompt = "Please analyze this food or kitchen image."

// AcceptedUpdate is a filtered, normalized Telegram input.
type AcceptedUpdate struct {
	Input    chat.Input
	ChatID   int64
	UpdateID int64
	Photo    *PhotoSize
}

// ExtractAcceptedUpdate applies private-chat authorization and normalization.
func ExtractAcceptedUpdate(update Update, allowed *AllowedUsers) (AcceptedUpdate, bool, IgnoreReason) {
	return extractAcceptedUpdate(update, func(id int64) bool { return allowed.Allows(id) })
}

func extractAcceptedUpdate(update Update, allows func(int64) bool) (AcceptedUpdate, bool, IgnoreReason) {
	message := update.Message
	if message == nil {
		return AcceptedUpdate{}, false, IgnoreNoMessage
	}
	if message.Chat.Type != "private" {
		return AcceptedUpdate{}, false, IgnoreNonPrivate
	}
	if message.From == nil {
		return AcceptedUpdate{}, false, IgnoreMissingSender
	}
	if message.From.IsBot {
		return AcceptedUpdate{}, false, IgnoreBotSender
	}
	if !allows(message.From.ID) {
		return AcceptedUpdate{}, false, IgnoreNotAllowlisted
	}

	text := strings.TrimSpace(message.Text)
	var photo *PhotoSize
	if len(message.Photo) > 0 {
		selected := largestPhoto(message.Photo)
		photo = &selected
		text = strings.TrimSpace(message.Caption)
		if text == "" {
			text = captionlessPhotoPrompt
		}
	}
	if text == "" && photo == nil {
		return AcceptedUpdate{}, false, IgnoreUnsupported
	}

	sessionID := fmt.Sprintf("telegram:%d", message.From.ID)
	inputID := fmt.Sprintf("telegram:%d:%d", message.Chat.ID, message.MessageID)
	return AcceptedUpdate{
		ChatID:   message.Chat.ID,
		UpdateID: update.UpdateID,
		Photo:    photo,
		Input: chat.Input{
			SessionID: sessionID,
			InputID:   inputID,
			Text:      text,
			Message:   agent.Message{Role: agent.RoleUser, Content: text},
			Metadata: map[string]string{
				"transport":  "telegram",
				"chat_id":    fmt.Sprint(message.Chat.ID),
				"user_id":    fmt.Sprint(message.From.ID),
				"message_id": fmt.Sprint(message.MessageID),
				"update_id":  fmt.Sprint(update.UpdateID),
			},
		},
	}, true, IgnoreNone
}

func largestPhoto(photos []PhotoSize) PhotoSize {
	best := photos[0]
	for _, candidate := range photos[1:] {
		if candidate.FileSize > best.FileSize || (candidate.FileSize == best.FileSize && candidate.Width*candidate.Height > best.Width*best.Height) {
			best = candidate
		}
	}
	return best
}
