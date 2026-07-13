package telegram

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"kitchenos/internal/agent"
	"kitchenos/internal/chat"
)

type botTestResponder struct{}

func (botTestResponder) Run(context.Context, agent.RunRequest) (agent.RunResponse, error) {
	return agent.RunResponse{Output: agent.Message{Content: "reply"}}, nil
}

type scriptedBotAPI struct {
	mu         sync.Mutex
	sendErrors map[int64]error
	sendCalls  map[int64]int
	download   func(context.Context, string, int64) ([]byte, error)
}

func (f *scriptedBotAPI) GetMe(context.Context) (User, error)                      { return User{ID: 1, IsBot: true}, nil }
func (f *scriptedBotAPI) DeleteWebhook(context.Context) error                      { return nil }
func (f *scriptedBotAPI) GetUpdates(context.Context, int64, int) ([]Update, error) { return nil, nil }
func (f *scriptedBotAPI) GetFile(_ context.Context, fileID string) (File, error) {
	return File{FileID: fileID, FilePath: fileID}, nil
}
func (f *scriptedBotAPI) DownloadFile(ctx context.Context, path string, limit int64) ([]byte, error) {
	if f.download != nil {
		return f.download(ctx, path, limit)
	}
	return []byte{0xff, 0xd8, 0xff, 0xe0, 0, 16, 'J', 'F', 'I', 'F', 0, 1}, nil
}
func (f *scriptedBotAPI) SendMessage(_ context.Context, chatID int64, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sendCalls == nil {
		f.sendCalls = make(map[int64]int)
	}
	f.sendCalls[chatID]++
	return f.sendErrors[chatID]
}

func textUpdate(updateID, userID int64, text string) Update {
	return Update{UpdateID: updateID, Message: &Message{MessageID: int64(updateID), From: &User{ID: userID}, Chat: Chat{ID: userID, Type: "private"}, Text: text}}
}

func photoUpdate(updateID, userID int64) Update {
	update := textUpdate(updateID, userID, "")
	update.Message.Photo = []PhotoSize{{FileID: "photo", FileSize: 4, Width: 1, Height: 1}}
	return update
}

func testBot(t *testing.T, api botAPI, responder chat.Responder, users ...int64) *Bot {
	t.Helper()
	allowed := &AllowedUsers{ids: make(map[int64]struct{}, len(users))}
	for _, user := range users {
		allowed.ids[user] = struct{}{}
	}
	service, err := chat.NewService(responder, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	bot, err := NewBot(api, service, allowed, nil)
	if err != nil {
		t.Fatal(err)
	}
	return bot
}

type fakeBotAPI struct {
	getMeErr     error
	getMeCalls   int
	deleteCalls  int
	updateCalls  int
	updateErr    error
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
	if f.updateErr != nil {
		return nil, f.updateErr
	}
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

func TestBotFailsOnMissingMethodOrCompetingPoller(t *testing.T) {
	tests := []struct {
		name     string
		getMeErr error
		pollErr  error
	}{
		{name: "missing method", getMeErr: &APIError{Method: "getMe", Code: 404}},
		{name: "competing poller", pollErr: &APIError{Method: "getUpdates", Code: 409}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			api := &fakeBotAPI{getMeErr: tt.getMeErr, updateErr: tt.pollErr}
			service, _ := chat.NewService(botTestResponder{}, nil, nil, nil)
			bot, _ := NewBot(api, service, &AllowedUsers{ids: map[int64]struct{}{42: {}}}, nil)
			if err := bot.Run(context.Background()); err == nil {
				t.Fatal("Run() error = nil")
			}
		})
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
	result := bot.handleUpdate(context.Background(), Update{UpdateID: 1, Message: &Message{MessageID: 2, From: &User{ID: 42}, Chat: Chat{ID: 42, Type: "private"}, Text: "hello"}})
	if result.disposition != dispositionRetryable || !errors.Is(result.err, api.sendErr) {
		t.Fatalf("handleUpdate() = %#v", result)
	}
}

func TestBatchPermanentFailureDoesNotBlockLaterUpdates(t *testing.T) {
	api := &scriptedBotAPI{sendErrors: map[int64]error{1: &APIError{Method: "sendMessage", Code: 403}}}
	bot := testBot(t, api, botTestResponder{}, 1, 2)
	outcome := bot.processBatch(context.Background(), 0, []Update{textUpdate(2, 2, "ok"), textUpdate(1, 1, "blocked")})
	if outcome.nextOffset != 3 || outcome.retryErr != nil || outcome.fatalErr != nil {
		t.Fatalf("processBatch() = %#v", outcome)
	}
}

func TestBatchPreservesRetryAfterAndCachesLaterTerminalWork(t *testing.T) {
	rateLimit := &APIError{Method: "sendMessage", Code: 429, RetryAfter: 13 * time.Second}
	api := &scriptedBotAPI{sendErrors: map[int64]error{1: rateLimit}}
	bot := testBot(t, api, botTestResponder{}, 1, 2)
	updates := []Update{textUpdate(1, 1, "retry"), textUpdate(2, 2, "complete")}

	first := bot.processBatch(context.Background(), 0, updates)
	if first.nextOffset != 1 || first.retryAfter != 13*time.Second || !errors.Is(first.retryErr, rateLimit) || api.sendCalls[2] != 1 {
		t.Fatalf("first processBatch() = %#v, sends=%#v", first, api.sendCalls)
	}
	api.sendErrors[1] = nil
	second := bot.processBatch(context.Background(), first.nextOffset, updates)
	if second.nextOffset != 3 || second.retryErr != nil || api.sendCalls[2] != 1 {
		t.Fatalf("second processBatch() = %#v, sends=%#v", second, api.sendCalls)
	}
}

func TestBatchAbandonsRetryableUpdateAtAttemptLimit(t *testing.T) {
	api := &scriptedBotAPI{sendErrors: map[int64]error{1: errors.New("network")}}
	bot := testBot(t, api, botTestResponder{}, 1)
	update := []Update{textUpdate(7, 1, "retry")}
	for attempt := 1; attempt <= maxDeliveryAttempts; attempt++ {
		outcome := bot.processBatch(context.Background(), 0, update)
		if attempt < maxDeliveryAttempts && (outcome.nextOffset != 7 || outcome.retryErr == nil) {
			t.Fatalf("attempt %d outcome = %#v", attempt, outcome)
		}
		if attempt == maxDeliveryAttempts && (outcome.nextOffset != 8 || outcome.retryErr != nil) {
			t.Fatalf("final attempt outcome = %#v", outcome)
		}
	}
}

func TestBatchDoesNotAdvancePastCanceledUpdate(t *testing.T) {
	api := &scriptedBotAPI{sendErrors: map[int64]error{}}
	bot := testBot(t, api, botTestResponder{}, 1, 2)
	bot.terminalCache[2] = updateResult{updateID: 2, disposition: dispositionCompleted}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	outcome := bot.processBatch(ctx, 0, []Update{textUpdate(1, 1, "canceled"), textUpdate(2, 2, "cached")})
	if outcome.nextOffset != 1 {
		t.Fatalf("processBatch() acknowledged canceled work: %#v", outcome)
	}
}

type recordingResponder struct {
	mu    sync.Mutex
	texts []string
}

func (r *recordingResponder) Run(_ context.Context, req agent.RunRequest) (agent.RunResponse, error) {
	r.mu.Lock()
	r.texts = append(r.texts, req.Input[0].Content)
	r.mu.Unlock()
	return agent.RunResponse{Output: agent.Message{Content: "reply"}}, nil
}

func TestBatchPreservesSameSessionOrderAcrossPhotoDownload(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	api := &scriptedBotAPI{sendErrors: map[int64]error{}, download: func(ctx context.Context, _ string, _ int64) ([]byte, error) {
		close(started)
		select {
		case <-release:
			return []byte{0xff, 0xd8, 0xff, 0xe0, 0, 16, 'J', 'F', 'I', 'F', 0, 1}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}}
	responder := &recordingResponder{}
	bot := testBot(t, api, responder, 1)
	done := make(chan batchOutcome, 1)
	go func() {
		done <- bot.processBatch(context.Background(), 0, []Update{photoUpdate(1, 1), textUpdate(2, 1, "second")})
	}()
	<-started
	responder.mu.Lock()
	beforeRelease := len(responder.texts)
	responder.mu.Unlock()
	if beforeRelease != 0 {
		t.Fatalf("later message ran while first download was blocked: %#v", responder.texts)
	}
	close(release)
	if outcome := <-done; outcome.nextOffset != 3 {
		t.Fatalf("processBatch() = %#v", outcome)
	}
	responder.mu.Lock()
	defer responder.mu.Unlock()
	if len(responder.texts) != 2 || responder.texts[1] != "second" {
		t.Fatalf("processed order = %#v", responder.texts)
	}
}

func TestBatchLimitsConcurrentPhotoDownloads(t *testing.T) {
	started := make(chan struct{}, 100)
	release := make(chan struct{})
	var active atomic.Int32
	var maximum atomic.Int32
	api := &scriptedBotAPI{sendErrors: map[int64]error{}, download: func(ctx context.Context, _ string, _ int64) ([]byte, error) {
		current := active.Add(1)
		defer active.Add(-1)
		for {
			old := maximum.Load()
			if current <= old || maximum.CompareAndSwap(old, current) {
				break
			}
		}
		started <- struct{}{}
		select {
		case <-release:
			return []byte{0xff, 0xd8, 0xff, 0xe0, 0, 16, 'J', 'F', 'I', 'F', 0, 1}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}}
	users := make([]int64, 100)
	updates := make([]Update, 100)
	for i := range users {
		users[i] = int64(i + 1)
		updates[i] = photoUpdate(int64(i+1), users[i])
	}
	bot := testBot(t, api, botTestResponder{}, users...)
	done := make(chan batchOutcome, 1)
	go func() { done <- bot.processBatch(context.Background(), 0, updates) }()
	for i := 0; i < maxSessionWorkers; i++ {
		<-started
	}
	select {
	case <-started:
		t.Fatal("more than eight downloads started before a worker was released")
	case <-time.After(25 * time.Millisecond):
	}
	close(release)
	if outcome := <-done; outcome.nextOffset != 101 {
		t.Fatalf("processBatch() = %#v", outcome)
	}
	if maximum.Load() > maxSessionWorkers {
		t.Fatalf("maximum concurrent downloads = %d", maximum.Load())
	}
}
