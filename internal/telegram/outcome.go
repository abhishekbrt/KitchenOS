package telegram

import (
	"context"
	"errors"
	"time"
)

type disposition string

const (
	dispositionCompleted disposition = "completed"
	dispositionRetryable disposition = "retryable"
	dispositionPermanent disposition = "permanent"
	dispositionAbandoned disposition = "abandoned"
	dispositionFatal     disposition = "fatal"
	dispositionCanceled  disposition = "canceled"
)

type updateResult struct {
	updateID    int64
	sessionID   string
	disposition disposition
	err         error
	retryAfter  time.Duration
	attempts    int
}

func (r updateResult) terminal() bool {
	return r.disposition == dispositionCompleted || r.disposition == dispositionPermanent || r.disposition == dispositionAbandoned
}

func classifyTelegramError(err error) (disposition, time.Duration) {
	if err == nil {
		return dispositionCompleted, 0
	}
	if errors.Is(err, context.Canceled) {
		return dispositionCanceled, 0
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return dispositionRetryable, 0
	}
	if apiErr.RetryAfter > 0 {
		return dispositionRetryable, apiErr.RetryAfter
	}
	if apiErr.Code == 429 || apiErr.Code >= 500 {
		return dispositionRetryable, 0
	}
	if apiErr.Code == 401 || apiErr.Code == 404 || (apiErr.Method == "getUpdates" && apiErr.Code == 409) {
		return dispositionFatal, 0
	}
	if apiErr.Method == "sendMessage" && (apiErr.Code == 400 || apiErr.Code == 403) {
		return dispositionPermanent, 0
	}
	return dispositionRetryable, 0
}
