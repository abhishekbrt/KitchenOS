package whatsapp

import (
	"context"
	"fmt"
	"strings"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

// IsBotMessage reports whether a message ID was sent by this bot instance.
type IsBotMessage func(types.MessageID) bool

// Input is an accepted private WhatsApp message payload.
type Input struct {
	Text      string
	Image     *waE2E.ImageMessage
	Phone     string
	SessionID string
}

// LIDResolver resolves WhatsApp LID JIDs to phone-number JIDs.
type LIDResolver interface {
	GetPNForLID(ctx context.Context, lid types.JID) (types.JID, error)
}

// ExtractPrivateText returns trimmed text from accepted allowlisted private messages.
func ExtractPrivateText(ctx context.Context, evt *events.Message, allowed *AllowedPhones, resolver LIDResolver, selfJIDs []types.JID, isBotMessage IsBotMessage) (string, bool, error) {
	input, ok, err := ExtractPrivateInput(ctx, evt, allowed, resolver, selfJIDs, isBotMessage)
	if err != nil || !ok || input.Image != nil || input.Text == "" {
		return "", false, err
	}
	return input.Text, true, nil
}

// ExtractPrivateInput returns accepted allowlisted private text or image input.
func ExtractPrivateInput(ctx context.Context, evt *events.Message, allowed *AllowedPhones, resolver LIDResolver, selfJIDs []types.JID, isBotMessage IsBotMessage) (Input, bool, error) {
	if evt == nil || evt.Message == nil {
		return Input{}, false, nil
	}
	if evt.Info.IsGroup {
		return Input{}, false, nil
	}
	if isBotMessage != nil && isBotMessage(evt.Info.ID) {
		return Input{}, false, nil
	}
	if evt.Info.IsFromMe && !isSelfChat(evt.Info.Chat, selfJIDs) {
		return Input{}, false, nil
	}

	phone, ok, err := allowedPrivatePhone(ctx, evt.Info.Chat, allowed, resolver)
	if err != nil || !ok {
		return Input{}, false, err
	}

	input, ok := extractMessageInput(evt.Message)
	if !ok {
		return Input{}, false, nil
	}
	input.Phone = phone
	input.SessionID = sessionIDForPhone(phone)
	return input, true, nil
}

func extractMessageInput(message *waE2E.Message) (Input, bool) {
	if message == nil {
		return Input{}, false
	}

	text := message.GetConversation()
	if text == "" {
		if extended := message.GetExtendedTextMessage(); extended != nil {
			text = extended.GetText()
		}
	}

	text = strings.TrimSpace(text)
	if image := message.GetImageMessage(); image != nil {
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

func allowedPrivatePhone(ctx context.Context, chat types.JID, allowed *AllowedPhones, resolver LIDResolver) (string, bool, error) {
	phone, err := phoneForChat(ctx, chat, resolver)
	if err != nil || phone == "" {
		return "", false, err
	}
	if !allowed.Contains(phone) {
		return "", false, nil
	}
	return phone, true, nil
}

func phoneForChat(ctx context.Context, chat types.JID, resolver LIDResolver) (string, error) {
	chat = chat.ToNonAD()
	switch chat.Server {
	case types.DefaultUserServer, types.LegacyUserServer:
		return normalizePhone(chat.User), nil
	case types.HiddenUserServer:
		if resolver == nil {
			return "", fmt.Errorf("cannot resolve LID chat %s without resolver", chat.String())
		}
		pn, err := resolver.GetPNForLID(ctx, chat)
		if err != nil {
			return "", fmt.Errorf("resolve LID %s to phone number: %w", chat.String(), err)
		}
		return normalizePhone(pn.User), nil
	default:
		return "", nil
	}
}

func sessionIDForPhone(phone string) string {
	return "whatsapp:" + normalizePhone(phone)
}

func isSelfChat(chat types.JID, selfJIDs []types.JID) bool {
	chat = chat.ToNonAD()
	for _, self := range selfJIDs {
		if self.IsEmpty() {
			continue
		}
		if chat == self.ToNonAD() {
			return true
		}
	}
	return false
}
