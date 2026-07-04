package whatsapp

import (
	"strings"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

// IsBotMessage reports whether a message ID was sent by this bot instance.
type IsBotMessage func(types.MessageID) bool

// Input is an accepted private WhatsApp message payload.
type Input struct {
	Text  string
	Image *waE2E.ImageMessage
}

// ExtractPrivateText returns trimmed text from accepted self-chat messages.
func ExtractPrivateText(evt *events.Message, selfJIDs []types.JID, isBotMessage IsBotMessage) (string, bool) {
	input, ok := ExtractPrivateInput(evt, selfJIDs, isBotMessage)
	if !ok || input.Image != nil || input.Text == "" {
		return "", false
	}
	return input.Text, true
}

// ExtractPrivateInput returns accepted self-chat text or image input.
func ExtractPrivateInput(evt *events.Message, selfJIDs []types.JID, isBotMessage IsBotMessage) (Input, bool) {
	if evt == nil || evt.Message == nil {
		return Input{}, false
	}
	if evt.Info.IsGroup {
		return Input{}, false
	}
	if isBotMessage != nil && isBotMessage(evt.Info.ID) {
		return Input{}, false
	}
	if !isSelfChat(evt.Info.Chat, selfJIDs) {
		return Input{}, false
	}

	text := evt.Message.GetConversation()
	if text == "" {
		if extended := evt.Message.GetExtendedTextMessage(); extended != nil {
			text = extended.GetText()
		}
	}

	text = strings.TrimSpace(text)
	if image := evt.Message.GetImageMessage(); image != nil {
		if text == "" {
			text = strings.TrimSpace(image.GetCaption())
		}
		return Input{Text: text, Image: image}, true
	}
	if text == "" {
		return Input{}, false
	}
	return Input{Text: text}, true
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
