package telegram

import (
	"context"
	"errors"
	"testing"
	"time"

	"kitchenos/internal/agent"
	"kitchenos/internal/chat"
)

type botTestResponder struct{}

func (botTestResponder) Run(context.Context, agent.RunRequest) (agent.RunResponse, error) {
	return agent.RunResponse{Output: agent.Message{Content: "reply"}}, nil
}

type fakeBotAPI struct {
	getMeErr     error
	getMeCalls   int
	deleteCalls  int
	updateCalls  int
	offsets      []int64
	cancel       context.CancelFunc
	sentMessages []string
	sendErr      error
}

func (f *fakeBotAPI) GetMe(context.Context) (User, error) {
	f.getMeCalls++
	return User{ID: 1, IsBot: true}, f.getMeErr
}
func (f *fakeBotAPI) DeleteWebhook(context.Context) error { f.deleteCalls++; return nil }
func (f *fakeBotAPI) GetUpdates(ctx context.Context, offset int64, _ int) ([]Update, error) {
	f.updateCalls++
	f.offsets = append(f.offsets, offset)
	if f.updateCalls == 1 {
		return []Update{{UpdateID: 5}}, nil
	}
	f.cancel()
	return nil, ctx.Err()
}
func (f *fakeBotAPI) GetFile(context.Context, string) (File, error) { return File{}, nil }
func (f *fakeBotAPI) DownloadFile(context.Context, string, int64) ([]byte, error) {
	return nil, nil
}
func (f *fakeBotAPI) SendMessage(_ context.Context, _ int64, text string) error {
	f.sentMessages = append(f.sentMessages, text)
	return f.sendErr
}

func TestBotAdvancesOffsetAfterProcessedBatch(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	api := &fakeBotAPI{cancel: cancel}
	service, _ := chat.NewService(botTestResponder{}, nil, nil, nil)
	bot, err := NewBot(api, service, &AllowedUsers{ids: map[int64]struct{}{42: {}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := bot.Run(ctx); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if api.getMeCalls != 1 || api.deleteCalls != 1 || len(api.offsets) != 2 || api.offsets[1] != 6 {
		t.Fatalf("calls/offsets = getMe %d delete %d offsets %#v", api.getMeCalls, api.deleteCalls, api.offsets)
	}
}

func TestBotFailsAuthentication(t *testing.T) {
	api := &fakeBotAPI{getMeErr: &APIError{Code: 401, Description: "unauthorized"}}
	service, _ := chat.NewService(botTestResponder{}, nil, nil, nil)
	bot, _ := NewBot(api, service, &AllowedUsers{ids: map[int64]struct{}{42: {}}}, nil)
	if err := bot.Run(context.Background()); err == nil {
		t.Fatal("Run() error = nil")
	}
	if api.deleteCalls != 0 {
		t.Fatal("DeleteWebhook called after failed authentication")
	}
}

func TestRetryDelayHonorsTelegramAndBoundsBackoff(t *testing.T) {
	if got := retryDelay(&APIError{RetryAfter: 7 * time.Second}, 1, 0); got != 7*time.Second {
		t.Fatalf("retry delay = %s", got)
	}
	if got := retryDelay(errors.New("network"), 100, 1); got > 30*time.Second || got <= 0 {
		t.Fatalf("bounded delay = %s", got)
	}
}

func TestBotKeepsUpdatePendingWhenReplyDeliveryFails(t *testing.T) {
	api := &fakeBotAPI{sendErr: errors.New("send failed")}
	service, _ := chat.NewService(botTestResponder{}, nil, nil, nil)
	bot, _ := NewBot(api, service, &AllowedUsers{ids: map[int64]struct{}{42: {}}}, nil)
	complete := bot.handleUpdate(context.Background(), Update{UpdateID: 1, Message: &Message{MessageID: 2, From: &User{ID: 42}, Chat: Chat{ID: 42, Type: "private"}, Text: "hello"}})
	if complete {
		t.Fatal("handleUpdate() completed despite failed reply delivery")
	}
}
