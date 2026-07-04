package whatsapp

import (
	"testing"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

func TestExtractPrivateText(t *testing.T) {
	conversation := "  hello kitchen  "
	extendedText := "  extended hello  "
	self := types.NewJID("919876543210", types.DefaultUserServer)
	other := types.NewJID("919123456789", types.DefaultUserServer)

	tests := []struct {
		name         string
		evt          *events.Message
		botMessageID types.MessageID
		want         string
		ok           bool
	}{
		{
			name: "self chat conversation",
			evt: &events.Message{
				Info: types.MessageInfo{
					MessageSource: types.MessageSource{
						Chat:     self,
						IsFromMe: true,
					},
				},
				Message: &waE2E.Message{Conversation: &conversation},
			},
			want: "hello kitchen",
			ok:   true,
		},
		{
			name: "self chat extended text",
			evt: &events.Message{
				Info: types.MessageInfo{
					MessageSource: types.MessageSource{
						Chat:     self,
						IsFromMe: true,
					},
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
					ID: "bot-message-id",
					MessageSource: types.MessageSource{
						Chat:     self,
						IsFromMe: true,
					},
				},
				Message: &waE2E.Message{
					Conversation: &conversation,
				},
			},
			botMessageID: "bot-message-id",
		},
		{
			name: "incoming other direct chat ignored",
			evt: &events.Message{
				Info: types.MessageInfo{
					MessageSource: types.MessageSource{
						Chat: other,
					},
				},
				Message: &waE2E.Message{
					Conversation: &conversation,
				},
			},
		},
		{
			name: "manual outgoing other direct chat ignored",
			evt: &events.Message{
				Info: types.MessageInfo{
					MessageSource: types.MessageSource{
						Chat:     other,
						IsFromMe: true,
					},
				},
				Message: &waE2E.Message{
					Conversation: &conversation,
				},
			},
		},
		{
			name: "incoming self chat accepted",
			evt: &events.Message{
				Info: types.MessageInfo{
					MessageSource: types.MessageSource{
						Chat: self,
					},
				},
				Message: &waE2E.Message{
					Conversation: &conversation,
				},
			},
			want: "hello kitchen",
			ok:   true,
		},
		{
			name: "group ignored",
			evt: &events.Message{
				Info: types.MessageInfo{
					MessageSource: types.MessageSource{
						Chat:     self,
						IsFromMe: true,
						IsGroup:  true,
					},
				},
				Message: &waE2E.Message{
					Conversation: &conversation,
				},
			},
		},
		{
			name: "media ignored",
			evt: &events.Message{
				Info: types.MessageInfo{
					MessageSource: types.MessageSource{
						Chat:     self,
						IsFromMe: true,
					},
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
			got, ok := ExtractPrivateText(tt.evt, []types.JID{self}, isBotMessage)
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
	caption := "  pantry photo  "
	mimeType := "image/png"
	self := types.NewJID("919876543210", types.DefaultUserServer)
	other := types.NewJID("919123456789", types.DefaultUserServer)

	tests := []struct {
		name string
		evt  *events.Message
		ok   bool
	}{
		{
			name: "self chat image accepted",
			evt: &events.Message{
				Info: types.MessageInfo{
					MessageSource: types.MessageSource{
						Chat:     self,
						IsFromMe: true,
					},
				},
				Message: &waE2E.Message{ImageMessage: &waE2E.ImageMessage{
					Caption:  &caption,
					Mimetype: &mimeType,
				}},
			},
			ok: true,
		},
		{
			name: "other direct chat image ignored",
			evt: &events.Message{
				Info: types.MessageInfo{
					MessageSource: types.MessageSource{
						Chat: other,
					},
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
			got, ok := ExtractPrivateInput(tt.evt, []types.JID{self}, nil)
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
		})
	}
}
