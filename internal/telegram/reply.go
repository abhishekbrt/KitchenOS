package telegram

import (
	"context"
	"strings"
	"unicode"
)

const maxMessageRunes = 4096

type messageAPI interface {
	SendMessage(ctx context.Context, chatID int64, text string) error
}

type sender struct {
	api    messageAPI
	chatID int64
}

func (s sender) Send(ctx context.Context, _, reply string) error {
	for _, segment := range splitReply(reply, maxMessageRunes) {
		if err := s.api.SendMessage(ctx, s.chatID, segment); err != nil {
			return err
		}
	}
	return nil
}

func splitReply(text string, limit int) []string {
	text = strings.TrimSpace(text)
	if text == "" || limit <= 0 {
		return nil
	}
	runes := []rune(text)
	segments := make([]string, 0, len(runes)/limit+1)
	for len(runes) > limit {
		cut := preferredBoundary(runes[:limit+1], limit)
		segment := strings.TrimSpace(string(runes[:cut]))
		if segment != "" {
			segments = append(segments, segment)
		}
		runes = []rune(strings.TrimSpace(string(runes[cut:])))
	}
	if tail := strings.TrimSpace(string(runes)); tail != "" {
		segments = append(segments, tail)
	}
	return segments
}

func preferredBoundary(runes []rune, limit int) int {
	for i := limit; i > 0; i-- {
		if i >= 2 && runes[i-2] == '\n' && runes[i-1] == '\n' {
			return i
		}
	}
	for i := limit; i > 0; i-- {
		if runes[i-1] == '\n' {
			return i
		}
	}
	for i := limit; i > 1; i-- {
		if unicode.IsSpace(runes[i-1]) && strings.ContainsRune(".!?", runes[i-2]) {
			return i
		}
	}
	for i := limit; i > 0; i-- {
		if unicode.IsSpace(runes[i-1]) {
			return i
		}
	}
	return limit
}
