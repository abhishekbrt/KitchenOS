package chat

import (
	"context"
	"errors"
	"testing"

	"kitchenos/internal/agent"
)

type fakeResponder struct {
	calls int
	req   agent.RunRequest
	resp  agent.RunResponse
	err   error
}

func (f *fakeResponder) Run(_ context.Context, req agent.RunRequest) (agent.RunResponse, error) {
	f.calls++
	f.req = req
	return f.resp, f.err
}

type fakeCommands struct {
	handled bool
	reply   string
	err     error
	calls   int
}

func (f *fakeCommands) Handle(_ context.Context, _, _, _ string) (bool, string, error) {
	f.calls++
	return f.handled, f.reply, f.err
}

type fakeDeliveries struct{ calls int }

func (f *fakeDeliveries) MarkDelivered(_ context.Context, _, _ string) error {
	f.calls++
	return nil
}

type fakeExecutor struct {
	calls     int
	sessionID string
}

func (f *fakeExecutor) Do(sessionID string, fn func()) {
	f.calls++
	f.sessionID = sessionID
	fn()
}

func TestServiceRunsAgentAndTracksSuccessfulDelivery(t *testing.T) {
	responder := &fakeResponder{resp: agent.RunResponse{Output: agent.Message{Content: "reply"}}}
	deliveries := &fakeDeliveries{}
	service, err := NewService(responder, nil, deliveries, nil)
	if err != nil {
		t.Fatal(err)
	}
	var sent string
	err = service.Handle(context.Background(), Input{
		SessionID: "telegram:1",
		InputID:   "telegram:1:2",
		Text:      "hello",
		Metadata:  map[string]string{"transport": "telegram"},
	}, SenderFunc(func(_ context.Context, _ string, reply string) error {
		sent = reply
		return nil
	}))
	if err != nil {
		t.Fatalf("Handle() error = %v", err)
	}
	if responder.calls != 1 || sent != "reply" || deliveries.calls != 1 {
		t.Fatalf("calls/reply/deliveries = %d/%q/%d", responder.calls, sent, deliveries.calls)
	}
	if responder.req.SessionID != "telegram:1" || responder.req.Input[0].Content != "hello" || responder.req.Metadata["transport"] != "telegram" {
		t.Fatalf("request = %#v", responder.req)
	}
}

func TestServiceHandlesCommandsBeforeAgent(t *testing.T) {
	responder := &fakeResponder{}
	commands := &fakeCommands{handled: true, reply: "memory"}
	service, _ := NewService(responder, commands, nil, nil)
	var sent string
	err := service.Handle(context.Background(), Input{SessionID: "s", InputID: "i", Text: "/memory"}, SenderFunc(func(_ context.Context, _ string, reply string) error {
		sent = reply
		return nil
	}))
	if err != nil || sent != "memory" || responder.calls != 0 {
		t.Fatalf("Handle() = sent %q, responder calls %d, error %v", sent, responder.calls, err)
	}
}

func TestServiceSendsFallbackWithoutDeliveryOnRunError(t *testing.T) {
	runErr := errors.New("run failed")
	responder := &fakeResponder{resp: agent.RunResponse{Output: agent.Message{Content: "fallback"}}, err: runErr}
	deliveries := &fakeDeliveries{}
	service, _ := NewService(responder, nil, deliveries, nil)
	var sent string
	err := service.Handle(context.Background(), Input{SessionID: "s", InputID: "i", Text: "hello"}, SenderFunc(func(_ context.Context, _ string, reply string) error {
		sent = reply
		return nil
	}))
	if !errors.Is(err, runErr) || sent != "fallback" || deliveries.calls != 0 {
		t.Fatalf("Handle() = sent %q, deliveries %d, error %v", sent, deliveries.calls, err)
	}
}

func TestServiceSendFailureLeavesDeliveryPending(t *testing.T) {
	sendErr := errors.New("send failed")
	responder := &fakeResponder{resp: agent.RunResponse{Output: agent.Message{Content: "reply"}}}
	deliveries := &fakeDeliveries{}
	service, _ := NewService(responder, nil, deliveries, nil)
	err := service.Handle(context.Background(), Input{SessionID: "s", InputID: "i", Text: "hello"}, SenderFunc(func(context.Context, string, string) error { return sendErr }))
	if !errors.Is(err, sendErr) || deliveries.calls != 0 {
		t.Fatalf("Handle() deliveries = %d, error %v", deliveries.calls, err)
	}
}

func TestServiceWrapsCompleteHandlingInSessionExecutor(t *testing.T) {
	responder := &fakeResponder{resp: agent.RunResponse{Output: agent.Message{Content: "reply"}}}
	executor := &fakeExecutor{}
	service, err := NewServiceWithExecutor(responder, nil, nil, executor, nil)
	if err != nil {
		t.Fatal(err)
	}
	err = service.Handle(context.Background(), Input{SessionID: "session", InputID: "input", Text: "hello"}, SenderFunc(func(context.Context, string, string) error { return nil }))
	if err != nil || executor.calls != 1 || executor.sessionID != "session" || responder.calls != 1 {
		t.Fatalf("Handle() executor=%d/%q responder=%d error=%v", executor.calls, executor.sessionID, responder.calls, err)
	}
}
