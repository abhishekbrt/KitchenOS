package telegram

import (
	"context"
	"strings"
	"testing"

	"kitchenos/internal/agent"
	"kitchenos/internal/chat"
)

type onboardingResponder struct{ calls int }

func (r *onboardingResponder) Run(context.Context, agent.RunRequest) (agent.RunResponse, error) {
	r.calls++
	return agent.RunResponse{Output: agent.Message{Content: "reply"}}, nil
}

type onboardingAPIFake struct {
	messages []onboardingMessage
	answers  []string
	edits    []string
}

type onboardingMessage struct {
	chatID int64
	text   string
	markup *InlineKeyboardMarkup
}

func (*onboardingAPIFake) GetMe(context.Context) (User, error)                      { return User{ID: 9, IsBot: true}, nil }
func (*onboardingAPIFake) DeleteWebhook(context.Context) error                      { return nil }
func (*onboardingAPIFake) GetUpdates(context.Context, int64, int) ([]Update, error) { return nil, nil }
func (*onboardingAPIFake) GetFile(context.Context, string) (File, error)            { return File{}, nil }
func (*onboardingAPIFake) DownloadFile(context.Context, string, int64) ([]byte, error) {
	return nil, nil
}
func (f *onboardingAPIFake) SendMessage(_ context.Context, chatID int64, text string) error {
	_, err := f.SendMessageWithKeyboard(context.Background(), chatID, text, nil)
	return err
}
func (f *onboardingAPIFake) SendMessageWithKeyboard(_ context.Context, chatID int64, text string, markup *InlineKeyboardMarkup) (Message, error) {
	f.messages = append(f.messages, onboardingMessage{chatID: chatID, text: text, markup: markup})
	return Message{MessageID: int64(100 + len(f.messages)), Chat: Chat{ID: chatID, Type: "private"}}, nil
}
func (f *onboardingAPIFake) AnswerCallbackQuery(_ context.Context, _ string, text string) error {
	f.answers = append(f.answers, text)
	return nil
}
func (f *onboardingAPIFake) EditMessageText(_ context.Context, _ int64, _ int64, text string) error {
	f.edits = append(f.edits, text)
	return nil
}

type accessStoreFake struct {
	approved map[int64]bool
	request  AccessRequestResult
	decision AccessDecision
	decides  int
	recorded int64
}

func (f *accessStoreFake) IsTelegramApproved(_ context.Context, id int64) (bool, error) {
	return f.approved[id], nil
}
func (f *accessStoreFake) RequestTelegramAccess(context.Context, int64, string) (AccessRequestResult, error) {
	return f.request, nil
}
func (f *accessStoreFake) RecordTelegramAdminMessage(_ context.Context, _ string, messageID int64) error {
	f.recorded = messageID
	return nil
}
func (f *accessStoreFake) DecideTelegramAccess(context.Context, string, bool) (AccessDecision, error) {
	f.decides++
	return f.decision, nil
}
func (f *accessStoreFake) MarkTelegramApplicantNotified(context.Context, string) error { return nil }
func (f *accessStoreFake) CompleteTelegramDecisionNotification(context.Context, string) error {
	return nil
}

func newOnboardingTestBot(t *testing.T, api *onboardingAPIFake, access *accessStoreFake, responder *onboardingResponder) *Bot {
	t.Helper()
	service, _ := chat.NewService(responder, nil, nil, nil)
	bot, err := NewBotWithOnboarding(api, service, &AllowedUsers{ids: map[int64]struct{}{}}, 1, access, nil)
	if err != nil {
		t.Fatal(err)
	}
	return bot
}

func TestUnknownUserCanOnlyEnterAccessRequestFlow(t *testing.T) {
	api := &onboardingAPIFake{}
	access := &accessStoreFake{approved: map[int64]bool{}, request: AccessRequestResult{Token: "opaque-token", State: AccessPending, Created: true}}
	responder := &onboardingResponder{}
	bot := newOnboardingTestBot(t, api, access, responder)

	ordinary := bot.handleUpdate(context.Background(), textUpdate(1, 42, "hello"))
	if ordinary.disposition != dispositionCompleted || responder.calls != 0 || len(api.messages) != 0 {
		t.Fatalf("ordinary unknown update reached service: result=%#v calls=%d messages=%d", ordinary, responder.calls, len(api.messages))
	}
	bot.handleUpdate(context.Background(), textUpdate(2, 42, "/start"))
	if len(api.messages) != 1 || api.messages[0].markup == nil || api.messages[0].markup.InlineKeyboard[0][0].CallbackData != requestAccessCallback {
		t.Fatalf("start response = %#v", api.messages)
	}

	query := &CallbackQuery{ID: "callback", From: User{ID: 42, FirstName: "Grandma"}, Message: &Message{MessageID: 2, Chat: Chat{ID: 42, Type: "private"}}, Data: requestAccessCallback}
	bot.handleUpdate(context.Background(), Update{UpdateID: 3, CallbackQuery: query})
	if len(api.messages) != 2 || api.messages[1].chatID != 1 || access.recorded == 0 {
		t.Fatalf("administrator notification = %#v, recorded=%d", api.messages, access.recorded)
	}
	callbackData := api.messages[1].markup.InlineKeyboard[0][0].CallbackData
	if strings.Contains(callbackData, "42") || !strings.Contains(callbackData, "opaque-token") {
		t.Fatalf("unsafe or missing callback data %q", callbackData)
	}
}

func TestOnlyConfiguredAdministratorCanApprove(t *testing.T) {
	api := &onboardingAPIFake{}
	access := &accessStoreFake{approved: map[int64]bool{}, decision: AccessDecision{UserID: 42, State: AccessApproved, AdminMessageID: 50}}
	bot := newOnboardingTestBot(t, api, access, &onboardingResponder{})
	message := &Message{MessageID: 50, Chat: Chat{ID: 1, Type: "private"}}

	bot.handleUpdate(context.Background(), Update{UpdateID: 1, CallbackQuery: &CallbackQuery{ID: "forged", From: User{ID: 2}, Message: message, Data: approvePrefix + "token"}})
	if access.decides != 0 {
		t.Fatal("non-administrator callback reached decision store")
	}
	bot.handleUpdate(context.Background(), Update{UpdateID: 2, CallbackQuery: &CallbackQuery{ID: "valid", From: User{ID: 1}, Message: message, Data: approvePrefix + "token"}})
	if access.decides != 1 || len(api.messages) != 1 || api.messages[0].chatID != 42 || len(api.edits) != 1 {
		t.Fatalf("approval result decides=%d messages=%#v edits=%#v", access.decides, api.messages, api.edits)
	}
}
