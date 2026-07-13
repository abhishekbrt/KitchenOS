package agent

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

type fakeModel struct {
	resps []ModelResponse
	errs  []error
	resp  ModelResponse
	err   error
	req   ModelRequest
	reqs  []ModelRequest
}

func (f *fakeModel) Generate(_ context.Context, req ModelRequest) (ModelResponse, error) {
	f.req = req
	f.reqs = append(f.reqs, req)
	i := len(f.reqs) - 1
	if i < len(f.resps) || i < len(f.errs) {
		var resp ModelResponse
		var err error
		if i < len(f.resps) {
			resp = f.resps[i]
		}
		if i < len(f.errs) {
			err = f.errs[i]
		}
		return resp, err
	}
	return f.resp, f.err
}

type fakeTool struct {
	spec   ToolSpec
	result ToolResult
	err    error
	req    ToolRequest
}

func (f *fakeTool) Spec() ToolSpec {
	return f.spec
}

func (f *fakeTool) Execute(_ context.Context, req ToolRequest) (ToolResult, error) {
	f.req = req
	return f.result, f.err
}

type fakeContextProvider struct {
	messages []Message
	err      error
	req      RunRequest
}

func (f *fakeContextProvider) ContextMessages(_ context.Context, req RunRequest) ([]Message, error) {
	f.req = req
	return f.messages, f.err
}

type fakeEventSink struct {
	events []RunEvent
}

func (f *fakeEventSink) Emit(_ context.Context, event RunEvent) {
	f.events = append(f.events, event)
}

type fakeRunTransaction struct {
	start     RunTransactionStart
	beginErr  error
	commitErr error
	calls     []string
	order     *[]string
}

func (f *fakeRunTransaction) Begin(_ context.Context, _ RunRequest) (RunTransactionStart, error) {
	f.calls = append(f.calls, "begin")
	return f.start, f.beginErr
}

func (f *fakeRunTransaction) Commit(_ context.Context, _ RunRequest, _ Message) error {
	f.calls = append(f.calls, "commit")
	if f.order != nil {
		*f.order = append(*f.order, "commit")
	}
	return f.commitErr
}

func (f *fakeRunTransaction) Rollback(_ context.Context, _ RunRequest) {
	f.calls = append(f.calls, "rollback")
}

type orderedSessionStore struct {
	messages []Message
	order    *[]string
}

func (s *orderedSessionStore) Load(_ context.Context, _ string) ([]Message, error) {
	return cloneMessages(s.messages), nil
}

func (s *orderedSessionStore) Save(_ context.Context, _ string, messages []Message) error {
	if s.order != nil {
		*s.order = append(*s.order, "save")
	}
	s.messages = cloneMessages(messages)
	return nil
}

func TestOneStepRunnerRun(t *testing.T) {
	tests := []struct {
		name       string
		input      []Message
		model      fakeModel
		wantOutput string
		wantErr    bool
	}{
		{
			name:  "success trims output",
			input: []Message{{Role: RoleUser, Content: "  eggs and rice  "}},
			model: fakeModel{resp: ModelResponse{
				Message:      Message{Role: RoleAssistant, Content: "  make egg fried rice  "},
				FinishReason: FinishReasonStop,
			}},
			wantOutput: "make egg fried rice",
		},
		{
			name:       "model error returns fallback",
			input:      []Message{{Role: RoleUser, Content: "eggs"}},
			model:      fakeModel{err: errors.New("provider down")},
			wantOutput: DefaultFallbackReply,
			wantErr:    true,
		},
		{
			name:       "empty model reply returns fallback",
			input:      []Message{{Role: RoleUser, Content: "eggs"}},
			model:      fakeModel{resp: ModelResponse{Message: Message{Role: RoleAssistant, Content: "   "}}},
			wantOutput: DefaultFallbackReply,
			wantErr:    true,
		},
		{
			name:       "empty input returns fallback",
			input:      []Message{{Role: RoleUser, Content: "   "}},
			model:      fakeModel{},
			wantOutput: DefaultFallbackReply,
			wantErr:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model := tt.model
			sink := &fakeEventSink{}
			runner, err := NewOneStepRunner(AgentSpec{
				Name:   DefaultAgentName,
				Model:  &model,
				Events: sink,
			})
			if err != nil {
				t.Fatalf("NewOneStepRunner() error = %v", err)
			}

			resp, err := runner.Run(context.Background(), RunRequest{
				RunID: "test-run",
				Input: tt.input,
			})
			if (err != nil) != tt.wantErr {
				t.Fatalf("Run() error = %v, wantErr %v", err, tt.wantErr)
			}
			if resp.Output.Content != tt.wantOutput {
				t.Fatalf("Run() output = %q, want %q", resp.Output.Content, tt.wantOutput)
			}
			if len(sink.events) == 0 {
				t.Fatal("expected lifecycle events")
			}
			if !tt.wantErr {
				assertModelRequest(t, model.req)
				assertEvents(t, sink.events, []EventType{
					EventRunStarted,
					EventModelStarted,
					EventModelFinished,
					EventRunFinished,
				})
			}
		})
	}
}

func TestNewOneStepRunnerRequiresModel(t *testing.T) {
	_, err := NewOneStepRunner(AgentSpec{})
	if !errors.Is(err, ErrModelRequired) {
		t.Fatalf("NewOneStepRunner() error = %v, want %v", err, ErrModelRequired)
	}
}

func TestOneStepRunnerIncludesSessionHistory(t *testing.T) {
	model := &fakeModel{resp: ModelResponse{
		Message: Message{Role: RoleAssistant, Content: "new answer"},
	}}
	store := NewMemorySessionStore(20)
	if err := store.Save(context.Background(), "session", []Message{
		{Role: RoleUser, Content: "old question"},
		{Role: RoleAssistant, Content: "old answer"},
	}); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	runner, err := NewOneStepRunner(AgentSpec{
		Model:    model,
		Sessions: store,
	})
	if err != nil {
		t.Fatalf("NewOneStepRunner() error = %v", err)
	}

	resp, err := runner.Run(context.Background(), RunRequest{
		RunID:     "test-run",
		SessionID: "session",
		Input:     []Message{{Role: RoleUser, Content: "new question"}},
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if resp.Output.Content != "new answer" {
		t.Fatalf("Run() output = %q, want %q", resp.Output.Content, "new answer")
	}

	wantModelMessages := []Message{
		{Role: RoleSystem, Content: DefaultSystemPrompt},
		{Role: RoleUser, Content: "old question"},
		{Role: RoleAssistant, Content: "old answer"},
		{Role: RoleUser, Content: "new question"},
	}
	assertMessages(t, model.req.Messages, wantModelMessages)

	history, err := store.Load(context.Background(), "session")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	wantHistory := []Message{
		{Role: RoleUser, Content: "old question"},
		{Role: RoleAssistant, Content: "old answer"},
		{Role: RoleUser, Content: "new question"},
		{Role: RoleAssistant, Content: "new answer"},
	}
	assertMessages(t, history, wantHistory)
}

func TestOneStepRunnerAcceptsImageOnlyInputWithoutSavingImageBytes(t *testing.T) {
	model := &fakeModel{resp: ModelResponse{
		Message: Message{Role: RoleAssistant, Content: "that looks like tomatoes"},
	}}
	store := NewMemorySessionStore(20)
	runner, err := NewOneStepRunner(AgentSpec{
		Model:    model,
		Sessions: store,
	})
	if err != nil {
		t.Fatalf("NewOneStepRunner() error = %v", err)
	}

	resp, err := runner.Run(context.Background(), RunRequest{
		RunID:     "test-run",
		SessionID: "session",
		Input: []Message{{
			Role: RoleUser,
			Attachments: []Attachment{{
				Kind:     AttachmentKindImage,
				MIMEType: "image/jpeg",
				Data:     []byte("image bytes"),
			}},
		}},
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if resp.Output.Content != "that looks like tomatoes" {
		t.Fatalf("Run() output = %q, want image analysis", resp.Output.Content)
	}
	if len(model.req.Messages) != 2 {
		t.Fatalf("model messages = %#v, want system and user image", model.req.Messages)
	}
	gotAttachments := model.req.Messages[1].Attachments
	if len(gotAttachments) != 1 || gotAttachments[0].Kind != AttachmentKindImage {
		t.Fatalf("model attachments = %#v, want one image", gotAttachments)
	}

	history, err := store.Load(context.Background(), "session")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	assertMessages(t, history, []Message{{Role: RoleAssistant, Content: "that looks like tomatoes"}})
}

func TestOneStepRunnerIncludesContextBeforeSessionHistory(t *testing.T) {
	model := &fakeModel{resp: ModelResponse{
		Message: Message{Role: RoleAssistant, Content: "make dal"},
	}}
	contextProvider := &fakeContextProvider{messages: []Message{
		{Role: RoleSystem, Content: "Additional app context"},
		{Role: RoleUser, Content: "Saved food profile facts\nPantry: lentils"},
	}}
	store := NewMemorySessionStore(20)
	if err := store.Save(context.Background(), "session", []Message{
		{Role: RoleUser, Content: "old question"},
	}); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	runner, err := NewOneStepRunner(AgentSpec{
		Model:    model,
		Context:  []ContextProvider{contextProvider},
		Sessions: store,
	})
	if err != nil {
		t.Fatalf("NewOneStepRunner() error = %v", err)
	}

	_, err = runner.Run(context.Background(), RunRequest{
		RunID:     "test-run",
		SessionID: "session",
		Input:     []Message{{Role: RoleUser, Content: "what can I cook?"}},
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	want := []Message{
		{Role: RoleSystem, Content: DefaultSystemPrompt},
		{Role: RoleSystem, Content: "Additional app context"},
		{Role: RoleUser, Content: "Saved food profile facts\nPantry: lentils"},
		{Role: RoleUser, Content: "old question"},
		{Role: RoleUser, Content: "what can I cook?"},
	}
	assertMessages(t, model.req.Messages, want)
	if contextProvider.req.SessionID != "session" {
		t.Fatalf("context SessionID = %q, want session", contextProvider.req.SessionID)
	}
}

func TestOneStepRunnerReturnsCapabilityReplyForUnsupportedModality(t *testing.T) {
	model := &fakeModel{err: ErrUnsupportedModality}
	runner, err := NewOneStepRunner(AgentSpec{Model: model})
	if err != nil {
		t.Fatalf("NewOneStepRunner() error = %v", err)
	}

	resp, err := runner.Run(context.Background(), RunRequest{
		RunID: "test-run",
		Input: []Message{{
			Role: RoleUser,
			Attachments: []Attachment{{
				Kind:     AttachmentKindImage,
				MIMEType: "image/jpeg",
				Data:     []byte("image bytes"),
			}},
		}},
	})
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
	if resp.Output.Content != DefaultUnsupportedModalityReply {
		t.Fatalf("Run() output = %q, want capability reply", resp.Output.Content)
	}
	if resp.FinishReason != FinishReasonError {
		t.Fatalf("finish reason = %q, want error", resp.FinishReason)
	}
}

func TestOneStepRunnerReturnsFallbackForContextError(t *testing.T) {
	model := &fakeModel{resp: ModelResponse{Message: Message{Role: RoleAssistant, Content: "answer"}}}
	runner, err := NewOneStepRunner(AgentSpec{
		Model:   model,
		Context: []ContextProvider{&fakeContextProvider{err: errors.New("profile failed")}},
	})
	if err != nil {
		t.Fatalf("NewOneStepRunner() error = %v", err)
	}

	resp, err := runner.Run(context.Background(), RunRequest{
		RunID: "test-run",
		Input: []Message{{Role: RoleUser, Content: "question"}},
	})
	if err == nil {
		t.Fatal("Run() error = nil, want error")
	}
	if resp.Output.Content != DefaultFallbackReply {
		t.Fatalf("Run() output = %q, want fallback", resp.Output.Content)
	}
	if len(model.reqs) != 0 {
		t.Fatalf("model calls = %d, want 0", len(model.reqs))
	}
}

func TestOneStepRunnerDoesNotSaveFailedModelResponse(t *testing.T) {
	model := &fakeModel{err: errors.New("model failed")}
	store := NewMemorySessionStore(20)
	if err := store.Save(context.Background(), "session", []Message{
		{Role: RoleUser, Content: "old question"},
	}); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	runner, err := NewOneStepRunner(AgentSpec{
		Model:    model,
		Sessions: store,
	})
	if err != nil {
		t.Fatalf("NewOneStepRunner() error = %v", err)
	}

	_, err = runner.Run(context.Background(), RunRequest{
		RunID:     "test-run",
		SessionID: "session",
		Input:     []Message{{Role: RoleUser, Content: "new question"}},
	})
	if err == nil {
		t.Fatal("Run() error = nil, want error")
	}

	history, err := store.Load(context.Background(), "session")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	assertMessages(t, history, []Message{{Role: RoleUser, Content: "old question"}})
}

func TestOneStepRunnerExecutesToolCalls(t *testing.T) {
	model := &fakeModel{resps: []ModelResponse{
		{
			ToolCalls: []ToolCall{{ID: "call-1", Name: "current_time"}},
			Usage:     Usage{InputTokens: 1, OutputTokens: 2, TotalTokens: 3},
		},
		{
			Message: Message{Role: RoleAssistant, Content: "It is 10:00."},
			Usage:   Usage{InputTokens: 4, OutputTokens: 5, TotalTokens: 9},
		},
	}}
	tool := &fakeTool{
		spec:   ToolSpec{Name: "current_time", Description: "time"},
		result: ToolResult{Content: `{"time":"2026-07-03T10:00:00+05:30"}`},
	}
	sink := &fakeEventSink{}
	store := NewMemorySessionStore(20)
	runner, err := NewOneStepRunner(AgentSpec{
		Model:    model,
		Tools:    []Tool{tool},
		Sessions: store,
		Events:   sink,
		MaxTurns: 2,
	})
	if err != nil {
		t.Fatalf("NewOneStepRunner() error = %v", err)
	}

	resp, err := runner.Run(context.Background(), RunRequest{
		RunID:     "test-run",
		SessionID: "session",
		Input:     []Message{{Role: RoleUser, Content: "what time is it?"}},
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if resp.Output.Content != "It is 10:00." {
		t.Fatalf("Run() output = %q, want %q", resp.Output.Content, "It is 10:00.")
	}
	if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Name != "current_time" {
		t.Fatalf("Run() tool calls = %#v, want current_time", resp.ToolCalls)
	}
	if resp.Usage.TotalTokens != 12 {
		t.Fatalf("Run() usage total = %d, want 12", resp.Usage.TotalTokens)
	}
	if tool.req.RunID != "test-run" || tool.req.SessionID != "session" || tool.req.Call.Name != "current_time" {
		t.Fatalf("tool request = %#v", tool.req)
	}
	if len(model.reqs) != 2 {
		t.Fatalf("model calls = %d, want 2", len(model.reqs))
	}
	if len(model.reqs[0].Tools) != 1 || model.reqs[0].Tools[0].Name != "current_time" {
		t.Fatalf("model tools = %#v, want current_time", model.reqs[0].Tools)
	}
	secondMessages := model.reqs[1].Messages
	if len(secondMessages) != 4 {
		t.Fatalf("second model messages = %#v, want system/user/assistant/tool", secondMessages)
	}
	if len(secondMessages[2].ToolCalls) != 1 || secondMessages[2].ToolCalls[0].Name != "current_time" {
		t.Fatalf("assistant tool calls = %#v", secondMessages[2].ToolCalls)
	}
	if secondMessages[3].Role != RoleTool || secondMessages[3].Name != "current_time" {
		t.Fatalf("tool result message = %#v", secondMessages[3])
	}
	assertEvents(t, sink.events, []EventType{
		EventRunStarted,
		EventModelStarted,
		EventModelFinished,
		EventToolStarted,
		EventToolFinished,
		EventModelStarted,
		EventModelFinished,
		EventRunFinished,
	})
	if sink.events[3].Metadata["tool"] != "current_time" || sink.events[3].Metadata["tool_call_id"] != "call-1" {
		t.Fatalf("tool started metadata = %#v", sink.events[3].Metadata)
	}
	if sink.events[4].Metadata["tool"] != "current_time" || sink.events[4].Metadata["tool_call_id"] != "call-1" {
		t.Fatalf("tool finished metadata = %#v", sink.events[4].Metadata)
	}
	assertEventAttr(t, sink.events, 0, "input_messages", 1)
	assertEventAttr(t, sink.events, 0, "input_chars", len("what time is it?"))
	assertEventAttr(t, sink.events, 1, "turn", 1)
	assertEventAttr(t, sink.events, 1, "available_tools", 1)
	assertEventAttr(t, sink.events, 2, "finish_reason", string(FinishReasonToolCalls))
	assertEventAttr(t, sink.events, 2, "tool_call_count", 1)
	assertEventAttr(t, sink.events, 2, "total_tokens", 3)
	assertEventAttr(t, sink.events, 4, "result_chars", len(`{"time":"2026-07-03T10:00:00+05:30"}`))
	assertEventAttr(t, sink.events, 5, "turn", 2)
	assertEventAttr(t, sink.events, 6, "total_tokens", 9)
	assertEventAttr(t, sink.events, 7, "model_calls", 2)
	assertEventAttr(t, sink.events, 7, "tool_calls", 1)
	assertEventAttr(t, sink.events, 7, "total_tokens", 12)
	assertEventAttr(t, sink.events, 7, "reply_chars", len("It is 10:00."))

	history, err := store.Load(context.Background(), "session")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	assertMessages(t, history, []Message{
		{Role: RoleUser, Content: "what time is it?"},
		{Role: RoleAssistant, Content: "It is 10:00."},
	})
}

func TestOneStepRunnerSupportsRetrieveUpdateAndReplyInThreeTurns(t *testing.T) {
	model := &fakeModel{resps: []ModelResponse{
		{ToolCalls: []ToolCall{{ID: "call-1", Name: "get_kitchen_memory"}}},
		{ToolCalls: []ToolCall{{ID: "call-2", Name: "propose_kitchen_memory"}}},
		{Message: Message{Role: RoleAssistant, Content: "Try tomato dal."}},
	}}
	retrieval := &fakeTool{spec: ToolSpec{Name: "get_kitchen_memory"}, result: ToolResult{Content: "Pantry: tomato"}}
	update := &fakeTool{spec: ToolSpec{Name: "propose_kitchen_memory"}, result: ToolResult{Content: "Update staged"}}
	runner, err := NewOneStepRunner(AgentSpec{Model: model, Tools: []Tool{retrieval, update}, MaxTurns: 3})
	if err != nil {
		t.Fatal(err)
	}
	input := []Message{{Role: RoleUser, Content: "I have tomato, what should I cook?"}}
	response, err := runner.Run(context.Background(), RunRequest{RunID: "run-1", SessionID: "user-1", InputID: "message-1", Input: input})
	if err != nil {
		t.Fatal(err)
	}
	if response.Output.Content != "Try tomato dal." || len(model.reqs) != 3 {
		t.Fatalf("response=%#v model calls=%d", response, len(model.reqs))
	}
	for name, request := range map[string]ToolRequest{"retrieval": retrieval.req, "update": update.req} {
		if request.InputID != "message-1" || len(request.Input) != 1 || request.Input[0].Content != input[0].Content {
			t.Fatalf("%s tool request = %#v", name, request)
		}
	}
}

func TestOneStepRunnerCommitFailureReturnsFallbackWithoutSavingHistory(t *testing.T) {
	model := &fakeModel{resp: ModelResponse{Message: Message{Role: RoleAssistant, Content: "I saved your preference."}}}
	transaction := &fakeRunTransaction{commitErr: errors.New("database unavailable")}
	sessions := &orderedSessionStore{}
	runner, err := NewOneStepRunner(AgentSpec{
		Model:        model,
		Sessions:     sessions,
		Transactions: []RunTransaction{transaction},
	})
	if err != nil {
		t.Fatal(err)
	}

	response, err := runner.Run(context.Background(), RunRequest{
		RunID:     "run-1",
		SessionID: "user-1",
		InputID:   "message-1",
		Input:     []Message{{Role: RoleUser, Content: "Remember that I like spicy food."}},
	})
	if err == nil {
		t.Fatal("Run() error = nil, want transaction commit error")
	}
	if response.Output.Content != DefaultFallbackReply {
		t.Fatalf("Run() output = %q, want safe fallback", response.Output.Content)
	}
	if len(sessions.messages) != 0 {
		t.Fatalf("session history = %#v, want unchanged", sessions.messages)
	}
	if want := []string{"begin", "commit", "rollback"}; !reflect.DeepEqual(transaction.calls, want) {
		t.Fatalf("transaction calls = %#v, want %#v", transaction.calls, want)
	}
}

func TestOneStepRunnerCommitsBeforeSavingHistory(t *testing.T) {
	model := &fakeModel{resp: ModelResponse{Message: Message{Role: RoleAssistant, Content: "Saved."}}}
	var order []string
	transaction := &fakeRunTransaction{order: &order}
	sessions := &orderedSessionStore{order: &order}
	runner, err := NewOneStepRunner(AgentSpec{
		Model:        model,
		Sessions:     sessions,
		Transactions: []RunTransaction{transaction},
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = runner.Run(context.Background(), RunRequest{
		RunID:     "run-1",
		SessionID: "user-1",
		InputID:   "message-1",
		Input:     []Message{{Role: RoleUser, Content: "Remember this."}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"commit", "save"}; !reflect.DeepEqual(order, want) {
		t.Fatalf("operation order = %#v, want %#v", order, want)
	}
	if want := []string{"begin", "commit"}; !reflect.DeepEqual(transaction.calls, want) {
		t.Fatalf("transaction calls = %#v, want %#v", transaction.calls, want)
	}
}

func TestOneStepRunnerTransactionBeginFailurePreventsModelExecution(t *testing.T) {
	model := &fakeModel{resp: ModelResponse{Message: Message{Role: RoleAssistant, Content: "unexpected"}}}
	transaction := &fakeRunTransaction{beginErr: errors.New("receipt lookup failed")}
	runner, err := NewOneStepRunner(AgentSpec{Model: model, Transactions: []RunTransaction{transaction}})
	if err != nil {
		t.Fatal(err)
	}

	response, err := runner.Run(context.Background(), RunRequest{
		RunID: "run-1",
		Input: []Message{{Role: RoleUser, Content: "question"}},
	})
	if err == nil {
		t.Fatal("Run() error = nil, want transaction begin error")
	}
	if response.Output.Content != DefaultFallbackReply {
		t.Fatalf("Run() output = %q, want fallback", response.Output.Content)
	}
	if len(model.reqs) != 0 {
		t.Fatalf("model calls = %d, want 0", len(model.reqs))
	}
	if want := []string{"begin"}; !reflect.DeepEqual(transaction.calls, want) {
		t.Fatalf("transaction calls = %#v, want %#v", transaction.calls, want)
	}
}

func TestOneStepRunnerRollsBackTransactionAfterModelFailure(t *testing.T) {
	model := &fakeModel{err: errors.New("provider unavailable")}
	transaction := &fakeRunTransaction{}
	runner, err := NewOneStepRunner(AgentSpec{Model: model, Transactions: []RunTransaction{transaction}})
	if err != nil {
		t.Fatal(err)
	}

	_, err = runner.Run(context.Background(), RunRequest{
		RunID: "run-1",
		Input: []Message{{Role: RoleUser, Content: "question"}},
	})
	if err == nil {
		t.Fatal("Run() error = nil, want model error")
	}
	if want := []string{"begin", "rollback"}; !reflect.DeepEqual(transaction.calls, want) {
		t.Fatalf("transaction calls = %#v, want %#v", transaction.calls, want)
	}
}

func TestOneStepRunnerRollsBackTransactionAfterToolFailure(t *testing.T) {
	model := &fakeModel{resp: ModelResponse{ToolCalls: []ToolCall{{ID: "call-1", Name: "broken_tool"}}}}
	tool := &fakeTool{spec: ToolSpec{Name: "broken_tool"}, err: errors.New("tool unavailable")}
	transaction := &fakeRunTransaction{}
	runner, err := NewOneStepRunner(AgentSpec{
		Model:        model,
		Tools:        []Tool{tool},
		Transactions: []RunTransaction{transaction},
		MaxTurns:     2,
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = runner.Run(context.Background(), RunRequest{
		RunID: "run-1",
		Input: []Message{{Role: RoleUser, Content: "question"}},
	})
	if err == nil {
		t.Fatal("Run() error = nil, want tool error")
	}
	if want := []string{"begin", "rollback"}; !reflect.DeepEqual(transaction.calls, want) {
		t.Fatalf("transaction calls = %#v, want %#v", transaction.calls, want)
	}
}

func TestOneStepRunnerCompletedTransactionBypassesModel(t *testing.T) {
	model := &fakeModel{resp: ModelResponse{Message: Message{Role: RoleAssistant, Content: "unexpected"}}}
	transaction := &fakeRunTransaction{start: RunTransactionStart{
		Completed: true,
		Output:    Message{Role: RoleAssistant, Content: "replayed reply"},
	}}
	runner, err := NewOneStepRunner(AgentSpec{Model: model, Transactions: []RunTransaction{transaction}})
	if err != nil {
		t.Fatal(err)
	}

	response, err := runner.Run(context.Background(), RunRequest{RunID: "run-1"})
	if err != nil {
		t.Fatal(err)
	}
	if response.Output.Content != "replayed reply" {
		t.Fatalf("Run() output = %q, want replayed reply", response.Output.Content)
	}
	if len(model.reqs) != 0 {
		t.Fatalf("model calls = %d, want 0", len(model.reqs))
	}
	if want := []string{"begin"}; !reflect.DeepEqual(transaction.calls, want) {
		t.Fatalf("transaction calls = %#v, want %#v", transaction.calls, want)
	}
}

func TestOneStepRunnerReturnsFallbackForUnknownTool(t *testing.T) {
	model := &fakeModel{resp: ModelResponse{
		ToolCalls: []ToolCall{{ID: "call-1", Name: "missing_tool"}},
	}}
	runner, err := NewOneStepRunner(AgentSpec{
		Model:    model,
		MaxTurns: 2,
	})
	if err != nil {
		t.Fatalf("NewOneStepRunner() error = %v", err)
	}

	resp, err := runner.Run(context.Background(), RunRequest{
		RunID: "test-run",
		Input: []Message{{Role: RoleUser, Content: "call a tool"}},
	})
	if err == nil {
		t.Fatal("Run() error = nil, want error")
	}
	if resp.Output.Content != DefaultFallbackReply {
		t.Fatalf("Run() output = %q, want fallback", resp.Output.Content)
	}
	if resp.FinishReason != FinishReasonError {
		t.Fatalf("Run() finish reason = %q, want error", resp.FinishReason)
	}
}

func TestOneStepRunnerReturnsFallbackForToolError(t *testing.T) {
	model := &fakeModel{resp: ModelResponse{
		ToolCalls: []ToolCall{{ID: "call-1", Name: "current_time"}},
	}}
	tool := &fakeTool{
		spec: ToolSpec{Name: "current_time"},
		err:  errors.New("clock failed"),
	}
	runner, err := NewOneStepRunner(AgentSpec{
		Model:    model,
		Tools:    []Tool{tool},
		MaxTurns: 2,
	})
	if err != nil {
		t.Fatalf("NewOneStepRunner() error = %v", err)
	}

	resp, err := runner.Run(context.Background(), RunRequest{
		RunID: "test-run",
		Input: []Message{{Role: RoleUser, Content: "what time is it?"}},
	})
	if err == nil {
		t.Fatal("Run() error = nil, want error")
	}
	if resp.Output.Content != DefaultFallbackReply {
		t.Fatalf("Run() output = %q, want fallback", resp.Output.Content)
	}
}

func TestOneStepRunnerDoesNotSaveEmptyInput(t *testing.T) {
	model := &fakeModel{resp: ModelResponse{Message: Message{Role: RoleAssistant, Content: "answer"}}}
	store := NewMemorySessionStore(20)
	runner, err := NewOneStepRunner(AgentSpec{
		Model:    model,
		Sessions: store,
	})
	if err != nil {
		t.Fatalf("NewOneStepRunner() error = %v", err)
	}

	_, err = runner.Run(context.Background(), RunRequest{
		RunID:     "test-run",
		SessionID: "session",
		Input:     []Message{{Role: RoleUser, Content: "   "}},
	})
	if err == nil {
		t.Fatal("Run() error = nil, want error")
	}

	history, err := store.Load(context.Background(), "session")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(history) != 0 {
		t.Fatalf("history = %#v, want empty", history)
	}
}

func TestOneStepRunnerEmptySessionIDIsStateless(t *testing.T) {
	model := &fakeModel{resp: ModelResponse{Message: Message{Role: RoleAssistant, Content: "answer"}}}
	store := NewMemorySessionStore(20)
	runner, err := NewOneStepRunner(AgentSpec{
		Model:    model,
		Sessions: store,
	})
	if err != nil {
		t.Fatalf("NewOneStepRunner() error = %v", err)
	}

	_, err = runner.Run(context.Background(), RunRequest{
		RunID: "test-run",
		Input: []Message{{Role: RoleUser, Content: "question"}},
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	if len(model.req.Messages) != 2 {
		t.Fatalf("model messages = %d, want 2", len(model.req.Messages))
	}
}

func assertModelRequest(t *testing.T, req ModelRequest) {
	t.Helper()

	if req.RunID != "test-run" {
		t.Fatalf("model RunID = %q, want %q", req.RunID, "test-run")
	}
	if len(req.Messages) != 2 {
		t.Fatalf("model messages = %d, want 2", len(req.Messages))
	}
	if req.Messages[0].Role != RoleSystem || req.Messages[0].Content == "" {
		t.Fatalf("first model message = %#v, want system instructions", req.Messages[0])
	}
	if req.Messages[1].Role != RoleUser || req.Messages[1].Content == "" {
		t.Fatalf("second model message = %#v, want user input", req.Messages[1])
	}
}

func assertEvents(t *testing.T, got []RunEvent, want []EventType) {
	t.Helper()

	if len(got) != len(want) {
		t.Fatalf("events = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Type != want[i] {
			t.Fatalf("event[%d] = %q, want %q", i, got[i].Type, want[i])
		}
	}
}

func assertEventAttr(t *testing.T, events []RunEvent, index int, key string, want any) {
	t.Helper()

	if index >= len(events) {
		t.Fatalf("event index %d out of range for %d events", index, len(events))
	}
	got, ok := events[index].Attrs[key]
	if !ok {
		t.Fatalf("event[%d].Attrs[%q] missing in %#v", index, key, events[index].Attrs)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("event[%d].Attrs[%q] = %#v, want %#v", index, key, got, want)
	}
}

func assertMessages(t *testing.T, got []Message, want []Message) {
	t.Helper()

	if len(got) != len(want) {
		t.Fatalf("messages = %#v, want %#v", got, want)
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Fatalf("messages[%d] = %#v, want %#v", i, got[i], want[i])
		}
	}
}
