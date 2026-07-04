package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// OneStepRunner calls the model and resolves any requested tool calls.
type OneStepRunner struct {
	spec AgentSpec
}

var _ Runner = (*OneStepRunner)(nil)

// NewOneStepRunner creates a one-step runner with safe defaults.
func NewOneStepRunner(spec AgentSpec) (*OneStepRunner, error) {
	if spec.Model == nil {
		return nil, ErrModelRequired
	}
	if spec.Name == "" {
		spec.Name = DefaultAgentName
	}
	if spec.Instructions == "" {
		spec.Instructions = DefaultSystemPrompt
	}
	if spec.Fallback == "" {
		spec.Fallback = DefaultFallbackReply
	}
	if spec.MaxTurns <= 0 {
		spec.MaxTurns = 1
	}
	if spec.Sessions == nil {
		spec.Sessions = NoopSessionStore{}
	}
	if spec.Events == nil {
		spec.Events = NoopEventSink{}
	}

	return &OneStepRunner{spec: spec}, nil
}

// Run executes a model call and resolves tool calls up to the configured turn limit.
func (r *OneStepRunner) Run(ctx context.Context, req RunRequest) (RunResponse, error) {
	runID := req.RunID
	if runID == "" {
		runID = newRunID()
	}
	agentName := req.AgentName
	if agentName == "" {
		agentName = r.spec.Name
	}

	events := make([]RunEvent, 0, 4)
	emit := func(event RunEvent) {
		event.RunID = runID
		event.AgentName = agentName
		if event.At.IsZero() {
			event.At = time.Now()
		}
		events = append(events, event)
		r.spec.Events.Emit(ctx, event)
	}

	emit(RunEvent{Type: EventRunStarted, Message: "agent run started", Metadata: req.Metadata})

	input, err := normalizeInput(req.Input)
	if err != nil {
		emit(RunEvent{Type: EventRunFailed, Message: "agent input rejected", Error: err.Error(), Metadata: req.Metadata})
		return RunResponse{
			RunID:        runID,
			Output:       Message{Role: RoleAssistant, Content: r.spec.Fallback},
			FinishReason: FinishReasonError,
			Events:       events,
		}, err
	}

	history, err := r.loadHistory(ctx, req.SessionID)
	if err != nil {
		emit(RunEvent{Type: EventRunFailed, Message: "session history load failed", Error: err.Error(), Metadata: req.Metadata})
		return RunResponse{
			RunID:        runID,
			Output:       Message{Role: RoleAssistant, Content: r.spec.Fallback},
			FinishReason: FinishReasonError,
			Events:       events,
		}, err
	}

	messages := make([]Message, 0, len(history)+len(input)+1)
	messages = append(messages, Message{Role: RoleSystem, Content: r.spec.Instructions})
	contextMessages, err := r.loadContext(ctx, req)
	if err != nil {
		emit(RunEvent{Type: EventRunFailed, Message: "agent context load failed", Error: err.Error(), Metadata: req.Metadata})
		return RunResponse{
			RunID:        runID,
			Output:       Message{Role: RoleAssistant, Content: r.spec.Fallback},
			FinishReason: FinishReasonError,
			Events:       events,
		}, err
	}
	messages = append(messages, contextMessages...)
	messages = append(messages, history...)
	messages = append(messages, input...)

	toolSpecs, tools := r.toolSpecs()
	var usage Usage
	var toolCalls []ToolCall
	var output Message
	var finishReason FinishReason

	for turn := 0; turn < r.spec.MaxTurns; turn++ {
		emit(RunEvent{Type: EventModelStarted, Message: "model generation started", Metadata: req.Metadata})
		modelResp, err := r.spec.Model.Generate(ctx, ModelRequest{
			RunID:     runID,
			AgentName: agentName,
			Messages:  messages,
			Tools:     toolSpecs,
			Metadata:  req.Metadata,
		})
		usage = addUsage(usage, modelResp.Usage)
		if err != nil {
			if errors.Is(err, ErrUnsupportedModality) {
				output := Message{Role: RoleAssistant, Content: DefaultUnsupportedModalityReply}
				emit(RunEvent{Type: EventRunFinished, Message: "model input modality unsupported", Metadata: req.Metadata})
				return RunResponse{
					RunID:        runID,
					Output:       output,
					Usage:        usage,
					FinishReason: FinishReasonError,
					Events:       events,
				}, nil
			}
			emit(RunEvent{Type: EventRunFailed, Message: "model generation failed", Error: err.Error(), Metadata: req.Metadata})
			return RunResponse{
				RunID:        runID,
				Output:       Message{Role: RoleAssistant, Content: r.spec.Fallback},
				Usage:        usage,
				FinishReason: FinishReasonError,
				Events:       events,
			}, err
		}
		emit(RunEvent{Type: EventModelFinished, Message: "model generation finished", Metadata: req.Metadata})

		output = modelResp.Message
		if output.Role == "" {
			output.Role = RoleAssistant
		}
		output.Content = strings.TrimSpace(output.Content)
		if len(modelResp.ToolCalls) > 0 {
			output.ToolCalls = modelResp.ToolCalls
			messages = append(messages, output)
			toolCalls = append(toolCalls, modelResp.ToolCalls...)
			if turn == r.spec.MaxTurns-1 {
				err := errors.New("model requested tool calls after max turns")
				emit(RunEvent{Type: EventRunFailed, Message: "tool turn limit reached", Error: err.Error(), Metadata: req.Metadata})
				return RunResponse{
					RunID:        runID,
					Output:       Message{Role: RoleAssistant, Content: r.spec.Fallback},
					ToolCalls:    toolCalls,
					Usage:        usage,
					FinishReason: FinishReasonError,
					Events:       events,
				}, err
			}

			for _, call := range modelResp.ToolCalls {
				toolMetadata := metadataWithTool(req.Metadata, call)
				emit(RunEvent{Type: EventToolStarted, Message: "tool execution started", Metadata: toolMetadata})
				result, err := executeToolCall(ctx, tools, runID, req.SessionID, call)
				if err != nil {
					emit(RunEvent{Type: EventToolFinished, Message: "tool execution failed", Error: err.Error(), Metadata: toolMetadata})
					emit(RunEvent{Type: EventRunFailed, Message: "tool execution failed", Error: err.Error(), Metadata: req.Metadata})
					return RunResponse{
						RunID:        runID,
						Output:       Message{Role: RoleAssistant, Content: r.spec.Fallback},
						ToolCalls:    toolCalls,
						Usage:        usage,
						FinishReason: FinishReasonError,
						Events:       events,
					}, err
				}
				emit(RunEvent{Type: EventToolFinished, Message: "tool execution finished", Metadata: toolMetadata})
				messages = append(messages, Message{
					Role:       RoleTool,
					Content:    result.Content,
					Name:       call.Name,
					ToolCallID: result.CallID,
				})
			}
			continue
		}

		if output.Content == "" {
			err := errors.New("model returned empty assistant message")
			emit(RunEvent{Type: EventRunFailed, Message: "model response rejected", Error: err.Error(), Metadata: req.Metadata})
			return RunResponse{
				RunID:        runID,
				Output:       Message{Role: RoleAssistant, Content: r.spec.Fallback},
				ToolCalls:    toolCalls,
				Usage:        usage,
				FinishReason: FinishReasonError,
				Events:       events,
			}, err
		}

		finishReason = modelResp.FinishReason
		if finishReason == "" {
			finishReason = FinishReasonStop
		}
		if err := r.saveHistory(ctx, req.SessionID, history, input, output); err != nil {
			emit(RunEvent{Type: EventRunFailed, Message: "session history save failed", Error: err.Error(), Metadata: req.Metadata})
			return RunResponse{
				RunID:        runID,
				Output:       output,
				ToolCalls:    toolCalls,
				Usage:        usage,
				FinishReason: FinishReasonError,
				Events:       events,
			}, err
		}
		emit(RunEvent{Type: EventRunFinished, Message: "agent run finished", Metadata: req.Metadata})

		return RunResponse{
			RunID:        runID,
			Output:       output,
			ToolCalls:    toolCalls,
			Usage:        usage,
			FinishReason: finishReason,
			Events:       events,
		}, nil
	}

	err = errors.New("agent stopped before producing a final answer")
	emit(RunEvent{Type: EventRunFailed, Message: "agent run failed", Error: err.Error(), Metadata: req.Metadata})
	return RunResponse{
		RunID:        runID,
		Output:       Message{Role: RoleAssistant, Content: r.spec.Fallback},
		ToolCalls:    toolCalls,
		Usage:        usage,
		FinishReason: FinishReasonError,
		Events:       events,
	}, err
}

func (r *OneStepRunner) toolSpecs() ([]ToolSpec, map[string]Tool) {
	toolSpecs := make([]ToolSpec, 0, len(r.spec.Tools))
	tools := make(map[string]Tool, len(r.spec.Tools))
	for _, tool := range r.spec.Tools {
		if tool == nil {
			continue
		}
		spec := tool.Spec()
		if spec.Name == "" {
			continue
		}
		toolSpecs = append(toolSpecs, spec)
		tools[spec.Name] = tool
	}
	return toolSpecs, tools
}

func (r *OneStepRunner) loadContext(ctx context.Context, req RunRequest) ([]Message, error) {
	if len(r.spec.Context) == 0 {
		return nil, nil
	}
	messages := make([]Message, 0, len(r.spec.Context))
	for _, provider := range r.spec.Context {
		if provider == nil {
			continue
		}
		provided, err := provider.ContextMessages(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("load context: %w", err)
		}
		for _, message := range provided {
			message.Content = strings.TrimSpace(message.Content)
			if message.Content == "" {
				continue
			}
			if message.Role == "" {
				message.Role = RoleSystem
			}
			messages = append(messages, message)
		}
	}
	return messages, nil
}

func (r *OneStepRunner) loadHistory(ctx context.Context, sessionID string) ([]Message, error) {
	if sessionID == "" {
		return nil, nil
	}
	history, err := r.spec.Sessions.Load(ctx, sessionID)
	if err != nil {
		return nil, fmt.Errorf("load session history: %w", err)
	}
	return normalizeSessionMessages(history), nil
}

func (r *OneStepRunner) saveHistory(ctx context.Context, sessionID string, history, input []Message, output Message) error {
	if sessionID == "" {
		return nil
	}
	next := make([]Message, 0, len(history)+len(input)+1)
	next = append(next, history...)
	next = append(next, input...)
	next = append(next, output)
	if err := r.spec.Sessions.Save(ctx, sessionID, next); err != nil {
		return fmt.Errorf("save session history: %w", err)
	}
	return nil
}

func normalizeInput(messages []Message) ([]Message, error) {
	normalized := make([]Message, 0, len(messages))
	for _, message := range messages {
		message.Content = strings.TrimSpace(message.Content)
		message.Attachments = normalizeAttachments(message.Attachments)
		if message.Content == "" && len(message.Attachments) == 0 {
			continue
		}
		if message.Role == "" {
			message.Role = RoleUser
		}
		normalized = append(normalized, message)
	}
	if len(normalized) == 0 {
		return nil, ErrEmptyInput
	}
	return normalized, nil
}

func normalizeAttachments(attachments []Attachment) []Attachment {
	if len(attachments) == 0 {
		return nil
	}
	normalized := make([]Attachment, 0, len(attachments))
	for _, attachment := range attachments {
		attachment.MIMEType = strings.TrimSpace(attachment.MIMEType)
		if attachment.Kind == "" || attachment.MIMEType == "" || len(attachment.Data) == 0 {
			continue
		}
		attachment.Data = cloneBytes(attachment.Data)
		normalized = append(normalized, attachment)
	}
	return normalized
}

func metadataWithTool(metadata map[string]string, call ToolCall) map[string]string {
	next := make(map[string]string, len(metadata)+2)
	for key, value := range metadata {
		next[key] = value
	}
	next["tool"] = call.Name
	if call.ID != "" {
		next["tool_call_id"] = call.ID
	}
	return next
}

func executeToolCall(ctx context.Context, tools map[string]Tool, runID, sessionID string, call ToolCall) (ToolResult, error) {
	tool, ok := tools[call.Name]
	if !ok {
		return ToolResult{}, fmt.Errorf("unknown tool %q", call.Name)
	}
	result, err := tool.Execute(ctx, ToolRequest{RunID: runID, SessionID: sessionID, Call: call})
	if err != nil {
		return ToolResult{}, fmt.Errorf("execute tool %q: %w", call.Name, err)
	}
	if result.CallID == "" {
		result.CallID = call.ID
	}
	if result.Error != "" {
		return ToolResult{}, fmt.Errorf("execute tool %q: %s", call.Name, result.Error)
	}
	return result, nil
}

func addUsage(a, b Usage) Usage {
	return Usage{
		InputTokens:  a.InputTokens + b.InputTokens,
		OutputTokens: a.OutputTokens + b.OutputTokens,
		TotalTokens:  a.TotalTokens + b.TotalTokens,
	}
}

func newRunID() string {
	return fmt.Sprintf("run_%d", time.Now().UnixNano())
}
