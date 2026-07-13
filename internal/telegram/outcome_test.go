package telegram

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestClassifyTelegramError(t *testing.T) {
	tests := []struct {
		name      string
		err       error
		want      disposition
		wantDelay time.Duration
	}{
		{name: "canceled", err: context.Canceled, want: dispositionCanceled},
		{name: "retry after", err: &APIError{Method: "sendMessage", Code: 400, RetryAfter: 7 * time.Second}, want: dispositionRetryable, wantDelay: 7 * time.Second},
		{name: "rate limited", err: &APIError{Method: "sendMessage", Code: 429}, want: dispositionRetryable},
		{name: "server failure", err: &APIError{Method: "sendMessage", Code: 503}, want: dispositionRetryable},
		{name: "authentication", err: &APIError{Method: "getMe", Code: 401}, want: dispositionFatal},
		{name: "missing method", err: &APIError{Method: "getUpdates", Code: 404}, want: dispositionFatal},
		{name: "competing poller", err: &APIError{Method: "getUpdates", Code: 409}, want: dispositionFatal},
		{name: "blocked recipient", err: &APIError{Method: "sendMessage", Code: 403}, want: dispositionPermanent},
		{name: "bad recipient request", err: &APIError{Method: "sendMessage", Code: 400}, want: dispositionPermanent},
		{name: "network", err: errors.New("connection reset"), want: dispositionRetryable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, delay := classifyTelegramError(tt.err)
			if got != tt.want || delay != tt.wantDelay {
				t.Fatalf("classifyTelegramError() = %q, %s; want %q, %s", got, delay, tt.want, tt.wantDelay)
			}
		})
	}
}
