package whatsapp

import (
	"strings"

	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

// IsBotMessage reports whether a message ID was sent by this bot instance.
type IsBotMessage func(types.MessageID) bool

// ExtractPrivateText returns trimmed text from accepted private self-chat messages.
func ExtractPrivateText(evt *events.Message, selfJIDs []types.JID, isBotMessage IsBotMessage) (string, bool) {
	if evt == nil || evt.Message == nil {
		return "", false
	}
	if evt.Info.IsGroup || !evt.Info.IsFromMe {
		return "", false
	}
	if isBotMessage != nil && isBotMessage(evt.Info.ID) {
		return "", false
	}
	if !isSelfChat(evt.Info.Chat, selfJIDs) {
		return "", false
	}

	text := evt.Message.GetConversation()
	if text == "" {
		if extended := evt.Message.GetExtendedTextMessage(); extended != nil {
			text = extended.GetText()
		}
	}

	text = strings.TrimSpace(text)
	if text == "" {
		return "", false
	}
	return text, true
}

func isSelfChat(chat types.JID, selfJIDs []types.JID) bool {
	for _, self := range selfJIDs {
		if self.IsEmpty() {
			continue
		}
		if chat.ToNonAD().User == self.ToNonAD().User {
			return true
		}
	}
	return false
}
