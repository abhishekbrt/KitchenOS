package telegram

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSplitReplyRespectsRuneLimit(t *testing.T) {
	segments := splitReply(strings.Repeat("🍲", 12), 5)
	if len(segments) != 3 {
		t.Fatalf("segments = %#v", segments)
	}
	for _, segment := range segments {
		if utf8.RuneCountInString(segment) > 5 {
			t.Fatalf("segment exceeds limit: %q", segment)
		}
	}
}

type fakeMessageAPI struct {
	messages []string
	errAt    int
}

func (f *fakeMessageAPI) SendMessage(_ context.Context, _ int64, text string) error {
	f.messages = append(f.messages, text)
	if f.errAt > 0 && len(f.messages) == f.errAt {
		return errors.New("send failed")
	}
	return nil
}

func TestSenderStopsAfterSegmentFailure(t *testing.T) {
	api := &fakeMessageAPI{errAt: 2}
	err := (sender{api: api, chatID: 42}).Send(context.Background(), "run", strings.Repeat("a", maxMessageRunes+20))
	if err == nil || len(api.messages) != 2 {
		t.Fatalf("Send() messages = %d, error = %v", len(api.messages), err)
	}
}
