package whatsapp

import (
	"context"
	"errors"
	"testing"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

func TestExtractPrivateText(t *testing.T) {
	ctx := context.Background()
	conversation := "  hello kitchen  "
	extendedText := "  extended hello  "
	allowedJID := types.NewJID("12025550101", types.DefaultUserServer)
	otherJID := types.NewJID("12025550102", types.DefaultUserServer)
	groupJID := types.NewJID("120363000000000000", types.GroupServer)
	allowed := testAllowedPhones("12025550101")
	selfJIDs := []types.JID{allowedJID}

	tests := []struct {
		name         string
		evt          *events.Message
		botMessageID types.MessageID
		want         string
		ok           bool
	}{
		{
			name: "allowlisted private conversation",
			evt: &events.Message{
				Info: types.MessageInfo{
					MessageSource: types.MessageSource{Chat: allowedJID},
				},
				Message: &waE2E.Message{Conversation: &conversation},
			},
			want: "hello kitchen",
			ok:   true,
		},
		{
			name: "allowlisted private extended text",
			evt: &events.Message{
				Info: types.MessageInfo{
					MessageSource: types.MessageSource{Chat: allowedJID},
				},
				Message: &waE2E.Message{
					ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: &extendedText},
				},
			},
			want: "extended hello",
			ok:   true,
		},
		{
			name: "bot sent message ignored",
			evt: &events.Message{
				Info: types.MessageInfo{
					ID:            "bot-message-id",
					MessageSource: types.MessageSource{Chat: allowedJID},
				},
				Message: &waE2E.Message{Conversation: &conversation},
			},
			botMessageID: "bot-message-id",
		},
		{
			name: "manual outgoing self chat accepted",
			evt: &events.Message{
				Info: types.MessageInfo{
					MessageSource: types.MessageSource{
						Chat:     allowedJID,
						IsFromMe: true,
					},
				},
				Message: &waE2E.Message{Conversation: &conversation},
			},
			want: "hello kitchen",
			ok:   true,
		},
		{
			name: "manual outgoing other private chat ignored",
			evt: &events.Message{
				Info: types.MessageInfo{
					MessageSource: types.MessageSource{
						Chat:     otherJID,
						IsFromMe: true,
					},
				},
				Message: &waE2E.Message{Conversation: &conversation},
			},
		},
		{
			name: "unlisted private chat ignored",
			evt: &events.Message{
				Info: types.MessageInfo{
					MessageSource: types.MessageSource{Chat: otherJID},
				},
				Message: &waE2E.Message{Conversation: &conversation},
			},
		},
		{
			name: "group ignored",
			evt: &events.Message{
				Info: types.MessageInfo{
					MessageSource: types.MessageSource{
						Chat:    allowedJID,
						IsGroup: true,
					},
				},
				Message: &waE2E.Message{Conversation: &conversation},
			},
		},
		{
			name: "group jid ignored even without group flag",
			evt: &events.Message{
				Info: types.MessageInfo{
					MessageSource: types.MessageSource{Chat: groupJID},
				},
				Message: &waE2E.Message{Conversation: &conversation},
			},
		},
		{
			name: "media without text ignored by text helper",
			evt: &events.Message{
				Info: types.MessageInfo{
					MessageSource: types.MessageSource{Chat: allowedJID},
				},
				Message: &waE2E.Message{ImageMessage: &waE2E.ImageMessage{}},
			},
		},
		{
			name: "nil event ignored",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isBotMessage := func(id types.MessageID) bool {
				return id != "" && id == tt.botMessageID
			}
			got, ok, err := ExtractPrivateText(ctx, tt.evt, allowed, nil, selfJIDs, isBotMessage)
			if err != nil {
				t.Fatalf("ExtractPrivateText() error = %v", err)
			}
			if ok != tt.ok {
				t.Fatalf("ExtractPrivateText() ok = %v, want %v", ok, tt.ok)
			}
			if got != tt.want {
				t.Fatalf("ExtractPrivateText() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestExtractPrivateInputImage(t *testing.T) {
	ctx := context.Background()
	caption := "  pantry photo  "
	mimeType := "image/png"
	allowedJID := types.NewJID("12025550101", types.DefaultUserServer)
	otherJID := types.NewJID("12025550102", types.DefaultUserServer)
	allowed := testAllowedPhones("12025550101")

	tests := []struct {
		name string
		evt  *events.Message
		ok   bool
	}{
		{
			name: "allowlisted private image accepted",
			evt: &events.Message{
				Info: types.MessageInfo{
					MessageSource: types.MessageSource{Chat: allowedJID},
				},
				Message: &waE2E.Message{ImageMessage: &waE2E.ImageMessage{
					Caption:  &caption,
					Mimetype: &mimeType,
				}},
			},
			ok: true,
		},
		{
			name: "unlisted private image ignored",
			evt: &events.Message{
				Info: types.MessageInfo{
					MessageSource: types.MessageSource{Chat: otherJID},
				},
				Message: &waE2E.Message{ImageMessage: &waE2E.ImageMessage{
					Caption:  &caption,
					Mimetype: &mimeType,
				}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok, err := ExtractPrivateInput(ctx, tt.evt, allowed, nil, []types.JID{allowedJID}, nil)
			if err != nil {
				t.Fatalf("ExtractPrivateInput() error = %v", err)
			}
			if ok != tt.ok {
				t.Fatalf("ExtractPrivateInput() ok = %v, want %v", ok, tt.ok)
			}
			if !tt.ok {
				return
			}
			if got.Text != "pantry photo" {
				t.Fatalf("Text = %q, want caption", got.Text)
			}
			if got.Image == nil || got.Image.GetMimetype() != "image/png" {
				t.Fatalf("Image = %#v, want image/png", got.Image)
			}
			if got.Phone != "12025550101" {
				t.Fatalf("Phone = %q, want allowed phone", got.Phone)
			}
			if got.SessionID != "whatsapp:12025550101" {
				t.Fatalf("SessionID = %q, want canonical phone session", got.SessionID)
			}
		})
	}
}

func TestExtractPrivateInputWithReasonReportsIgnoredMessages(t *testing.T) {
	ctx := context.Background()
	text := "hello"
	allowedJID := types.NewJID("12025550101", types.DefaultUserServer)
	otherJID := types.NewJID("12025550102", types.DefaultUserServer)
	groupJID := types.NewJID("120363000000000000", types.GroupServer)
	allowed := testAllowedPhones("12025550101")

	tests := []struct {
		name         string
		evt          *events.Message
		botMessageID types.MessageID
		wantReason   IgnoreReason
	}{
		{
			name:       "nil event",
			wantReason: IgnoreReasonNilMessage,
		},
		{
			name: "group",
			evt: &events.Message{
				Info: types.MessageInfo{
					MessageSource: types.MessageSource{Chat: allowedJID, IsGroup: true},
				},
				Message: &waE2E.Message{Conversation: &text},
			},
			wantReason: IgnoreReasonGroup,
		},
		{
			name: "bot message",
			evt: &events.Message{
				Info: types.MessageInfo{
					ID:            "bot-message-id",
					MessageSource: types.MessageSource{Chat: allowedJID},
				},
				Message: &waE2E.Message{Conversation: &text},
			},
			botMessageID: "bot-message-id",
			wantReason:   IgnoreReasonBotMessage,
		},
		{
			name: "outgoing non self",
			evt: &events.Message{
				Info: types.MessageInfo{
					MessageSource: types.MessageSource{Chat: otherJID, IsFromMe: true},
				},
				Message: &waE2E.Message{Conversation: &text},
			},
			wantReason: IgnoreReasonOutgoingNonSelf,
		},
		{
			name: "not allowlisted",
			evt: &events.Message{
				Info: types.MessageInfo{
					MessageSource: types.MessageSource{Chat: otherJID},
				},
				Message: &waE2E.Message{Conversation: &text},
			},
			wantReason: IgnoreReasonNotAllowlisted,
		},
		{
			name: "unsupported chat",
			evt: &events.Message{
				Info: types.MessageInfo{
					MessageSource: types.MessageSource{Chat: groupJID},
				},
				Message: &waE2E.Message{Conversation: &text},
			},
			wantReason: IgnoreReasonUnsupportedChat,
		},
		{
			name: "empty or unsupported",
			evt: &events.Message{
				Info: types.MessageInfo{
					MessageSource: types.MessageSource{Chat: allowedJID},
				},
				Message: &waE2E.Message{},
			},
			wantReason: IgnoreReasonEmptyOrUnsupported,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isBotMessage := func(id types.MessageID) bool {
				return id != "" && id == tt.botMessageID
			}
			_, ok, reason, err := ExtractPrivateInputWithReason(ctx, tt.evt, allowed, nil, []types.JID{allowedJID}, isBotMessage)
			if err != nil {
				t.Fatalf("ExtractPrivateInputWithReason() error = %v", err)
			}
			if ok {
				t.Fatal("ExtractPrivateInputWithReason() ok = true, want false")
			}
			if reason != tt.wantReason {
				t.Fatalf("reason = %q, want %q", reason, tt.wantReason)
			}
		})
	}
}

func TestExtractPrivateInputResolvesLID(t *testing.T) {
	ctx := context.Background()
	text := "hello"
	lid := types.NewJID("1234567890", types.HiddenUserServer)
	phone := types.NewJID("12025550101", types.DefaultUserServer)
	resolver := fakeLIDResolver{phones: map[types.JID]types.JID{lid: phone}}

	got, ok, err := ExtractPrivateInput(ctx, &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{Chat: lid},
		},
		Message: &waE2E.Message{Conversation: &text},
	}, testAllowedPhones("12025550101"), resolver, []types.JID{phone}, nil)
	if err != nil {
		t.Fatalf("ExtractPrivateInput() error = %v", err)
	}
	if !ok {
		t.Fatal("ExtractPrivateInput() ok = false, want true")
	}
	if got.Phone != "12025550101" {
		t.Fatalf("Phone = %q, want resolved phone", got.Phone)
	}
	if got.SessionID != "whatsapp:12025550101" {
		t.Fatalf("SessionID = %q, want canonical phone session", got.SessionID)
	}
}

func TestExtractPrivateInputAllowsOutgoingSelfLID(t *testing.T) {
	ctx := context.Background()
	text := "hello"
	lid := types.NewJID("1234567890", types.HiddenUserServer)
	phone := types.NewJID("12025550101", types.DefaultUserServer)
	resolver := fakeLIDResolver{phones: map[types.JID]types.JID{lid: phone}}

	got, ok, err := ExtractPrivateInput(ctx, &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{
				Chat:     lid,
				IsFromMe: true,
			},
		},
		Message: &waE2E.Message{Conversation: &text},
	}, testAllowedPhones("12025550101"), resolver, []types.JID{phone, lid}, nil)
	if err != nil {
		t.Fatalf("ExtractPrivateInput() error = %v", err)
	}
	if !ok {
		t.Fatal("ExtractPrivateInput() ok = false, want true")
	}
	if got.Phone != "12025550101" {
		t.Fatalf("Phone = %q, want resolved phone", got.Phone)
	}
}

func TestExtractPrivateInputLIDResolutionError(t *testing.T) {
	ctx := context.Background()
	text := "hello"
	lid := types.NewJID("1234567890", types.HiddenUserServer)
	wantErr := errors.New("missing mapping")
	resolver := fakeLIDResolver{err: wantErr}

	_, ok, reason, err := ExtractPrivateInputWithReason(ctx, &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{Chat: lid},
		},
		Message: &waE2E.Message{Conversation: &text},
	}, testAllowedPhones("12025550101"), resolver, nil, nil)
	if err == nil {
		t.Fatal("ExtractPrivateInput() error = nil, want resolution error")
	}
	if ok {
		t.Fatal("ExtractPrivateInput() ok = true, want false")
	}
	if reason != IgnoreReasonLIDResolution {
		t.Fatalf("reason = %q, want %q", reason, IgnoreReasonLIDResolution)
	}
}

func testAllowedPhones(phones ...string) *AllowedPhones {
	allowed := &AllowedPhones{phones: make(map[string]struct{})}
	for _, phone := range phones {
		allowed.phones[normalizePhone(phone)] = struct{}{}
	}
	return allowed
}

type fakeLIDResolver struct {
	phones map[types.JID]types.JID
	err    error
}

func (r fakeLIDResolver) GetPNForLID(_ context.Context, lid types.JID) (types.JID, error) {
	if r.err != nil {
		return types.EmptyJID, r.err
	}
	phone, ok := r.phones[lid.ToNonAD()]
	if !ok {
		return types.EmptyJID, errors.New("missing mapping")
	}
	return phone, nil
}
