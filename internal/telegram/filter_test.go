package telegram

import "testing"

func TestExtractAcceptedUpdate(t *testing.T) {
	allowed := &AllowedUsers{ids: map[int64]struct{}{42: {}}}
	update := Update{UpdateID: 9, Message: &Message{MessageID: 7, From: &User{ID: 42}, Chat: Chat{ID: 42, Type: "private"}, Text: " hello "}}
	got, ok, reason := ExtractAcceptedUpdate(update, allowed)
	if !ok || reason != IgnoreNone {
		t.Fatalf("accepted = %v, reason = %q", ok, reason)
	}
	if got.Input.SessionID != "telegram:42" || got.Input.InputID != "telegram:42:7" || got.Input.Text != "hello" {
		t.Fatalf("input = %#v", got.Input)
	}
}

func TestExtractAcceptedUpdateSelectsLargestPhoto(t *testing.T) {
	allowed := &AllowedUsers{ids: map[int64]struct{}{42: {}}}
	update := Update{Message: &Message{MessageID: 7, From: &User{ID: 42}, Chat: Chat{ID: 42, Type: "private"}, Photo: []PhotoSize{{FileID: "small", FileSize: 100}, {FileID: "large", FileSize: 200}}}}
	got, ok, _ := ExtractAcceptedUpdate(update, allowed)
	if !ok || got.Photo == nil || got.Photo.FileID != "large" || got.Input.Text != captionlessPhotoPrompt {
		t.Fatalf("accepted update = %#v", got)
	}
}

func TestExtractAcceptedUpdateRejectsUnauthorizedInputs(t *testing.T) {
	allowed := &AllowedUsers{ids: map[int64]struct{}{42: {}}}
	tests := []struct {
		name   string
		update Update
		reason IgnoreReason
	}{
		{name: "no message", reason: IgnoreNoMessage},
		{name: "group", update: Update{Message: &Message{From: &User{ID: 42}, Chat: Chat{Type: "group"}, Text: "x"}}, reason: IgnoreNonPrivate},
		{name: "missing sender", update: Update{Message: &Message{Chat: Chat{Type: "private"}, Text: "x"}}, reason: IgnoreMissingSender},
		{name: "bot", update: Update{Message: &Message{From: &User{ID: 42, IsBot: true}, Chat: Chat{Type: "private"}, Text: "x"}}, reason: IgnoreBotSender},
		{name: "not allowed", update: Update{Message: &Message{From: &User{ID: 99}, Chat: Chat{Type: "private"}, Text: "x"}}, reason: IgnoreNotAllowlisted},
		{name: "empty", update: Update{Message: &Message{From: &User{ID: 42}, Chat: Chat{Type: "private"}}}, reason: IgnoreUnsupported},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, ok, reason := ExtractAcceptedUpdate(tt.update, allowed)
			if ok || reason != tt.reason {
				t.Fatalf("accepted = %v, reason = %q, want %q", ok, reason, tt.reason)
			}
		})
	}
}
