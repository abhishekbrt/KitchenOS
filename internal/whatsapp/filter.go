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

// IgnoreReason explains why a WhatsApp message was not accepted for the agent.
type IgnoreReason string

const (
	IgnoreReasonNone               IgnoreReason = ""
	IgnoreReasonNilMessage         IgnoreReason = "nil_message"
	IgnoreReasonGroup              IgnoreReason = "group"
	IgnoreReasonBotMessage         IgnoreReason = "bot_message"
	IgnoreReasonOutgoingNonSelf    IgnoreReason = "outgoing_non_self"
	IgnoreReasonLIDResolution      IgnoreReason = "lid_resolution_failed"
	IgnoreReasonUnsupportedChat    IgnoreReason = "unsupported_chat"
	IgnoreReasonNotAllowlisted     IgnoreReason = "not_allowlisted"
	IgnoreReasonEmptyOrUnsupported IgnoreReason = "empty_or_unsupported"
)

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
	input, ok, _, err := ExtractPrivateInputWithReason(ctx, evt, allowed, resolver, selfJIDs, isBotMessage)
	return input, ok, err
}

// ExtractPrivateInputWithReason returns accepted private input or the reason it was ignored.
func ExtractPrivateInputWithReason(ctx context.Context, evt *events.Message, allowed *AllowedPhones, resolver LIDResolver, selfJIDs []types.JID, isBotMessage IsBotMessage) (Input, bool, IgnoreReason, error) {
	if evt == nil || evt.Message == nil {
		return Input{}, false, IgnoreReasonNilMessage, nil
	}
	if evt.Info.IsGroup {
		return Input{}, false, IgnoreReasonGroup, nil
	}
	if isBotMessage != nil && isBotMessage(evt.Info.ID) {
		return Input{}, false, IgnoreReasonBotMessage, nil
	}
	if evt.Info.IsFromMe && !isSelfChat(evt.Info.Chat, selfJIDs) {
		return Input{}, false, IgnoreReasonOutgoingNonSelf, nil
	}

	phone, err := phoneForChat(ctx, evt.Info.Chat, resolver)
	if err != nil {
		return Input{}, false, IgnoreReasonLIDResolution, err
	}
	if phone == "" {
		return Input{}, false, IgnoreReasonUnsupportedChat, nil
	}
	if !allowed.Contains(phone) {
		return Input{}, false, IgnoreReasonNotAllowlisted, nil
	}

	input, ok := extractMessageInput(evt.Message)
	if !ok {
		return Input{}, false, IgnoreReasonEmptyOrUnsupported, nil
	}
	input.Phone = phone
	input.SessionID = sessionIDForPhone(phone)
	return input, true, IgnoreReasonNone, nil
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

func phoneForChat(ctx context.Context, chat types.JID, resolver LIDResolver) (string, error) {
	chat = chat.ToNonAD()
	switch chat.Server {
	case types.DefaultUserServer, types.LegacyUserServer:
		return normalizePhone(chat.User), nil
	case types.HiddenUserServer:
		if resolver == nil {
			return "", fmt.Errorf("cannot resolve LID chat without resolver")
		}
		pn, err := resolver.GetPNForLID(ctx, chat)
		if err != nil {
			return "", fmt.Errorf("resolve LID to phone number: %w", err)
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
