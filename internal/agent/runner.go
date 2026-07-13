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
		runID = NewRunID()
	}
	req.RunID = runID
	agentName := req.AgentName
	if agentName == "" {
		agentName = r.spec.Name
	}
	transactions := make([]RunTransaction, 0, len(r.spec.Transactions))
	committed := false
	defer func() {
		if committed {
			return
		}
		for _, transaction := range transactions {
			transaction.Rollback(ctx, req)
		}
	}()
	for _, transaction := range r.spec.Transactions {
		if transaction == nil {
			continue
		}
		start, err := transaction.Begin(ctx, req)
		if err != nil {
			return RunResponse{RunID: runID, Output: Message{Role: RoleAssistant, Content: r.spec.Fallback}, FinishReason: FinishReasonError}, fmt.Errorf("begin run transaction: %w", err)
		}
		if start.Completed {
			return RunResponse{RunID: runID, Output: start.Output, FinishReason: FinishReasonStop}, nil
		}
		transactions = append(transactions, transaction)
	}

	runStartedAt := time.Now()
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

	inputStats := collectMessageStats(req.Input)
	startAttrs := eventAttrs(
		"input_messages", inputStats.messages,
		"input_chars", inputStats.chars,
		"attachment_count", inputStats.attachments,
		"image_attachment_count", inputStats.imageAttachments,
		"attachment_bytes", inputStats.attachmentBytes,
	)
	if req.SessionID != "" {
		startAttrs["session_id"] = req.SessionID
	}
	emit(RunEvent{Type: EventRunStarted, Message: "agent run started", Metadata: req.Metadata, Attrs: startAttrs})

	var usage Usage
	var toolCalls []ToolCall
	var output Message
	var finishReason FinishReason
	modelCalls := 0
	runSummaryAttrs := func(reason FinishReason, replyChars int, failurePhase string) map[string]any {
		attrs := eventAttrs(
			"model_calls", modelCalls,
			"tool_calls", len(toolCalls),
			"finish_reason", string(reason),
			"reply_chars", replyChars,
		)
		if failurePhase != "" {
			attrs["failure_phase"] = failurePhase
		}
		addUsageAttrs(attrs, usage)
		return attrs
	}

	input, err := normalizeInput(req.Input)
	if err != nil {
		emit(RunEvent{
			Type:     EventRunFailed,
			Message:  "agent input rejected",
			Error:    err.Error(),
			Duration: time.Since(runStartedAt),
			Metadata: req.Metadata,
			Attrs:    runSummaryAttrs(FinishReasonError, len(r.spec.Fallback), "input"),
		})
		return RunResponse{
			RunID:        runID,
			Output:       Message{Role: RoleAssistant, Content: r.spec.Fallback},
			FinishReason: FinishReasonError,
			Events:       events,
		}, err
	}

	history, err := r.loadHistory(ctx, req.SessionID)
	if err != nil {
		emit(RunEvent{
			Type:     EventRunFailed,
			Message:  "session history load failed",
			Error:    err.Error(),
			Duration: time.Since(runStartedAt),
			Metadata: req.Metadata,
			Attrs:    runSummaryAttrs(FinishReasonError, len(r.spec.Fallback), "session_load"),
		})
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
		emit(RunEvent{
			Type:     EventRunFailed,
			Message:  "agent context load failed",
			Error:    err.Error(),
			Duration: time.Since(runStartedAt),
			Metadata: req.Metadata,
			Attrs:    runSummaryAttrs(FinishReasonError, len(r.spec.Fallback), "context_load"),
		})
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

	for turn := 0; turn < r.spec.MaxTurns; turn++ {
		turnNumber := turn + 1
		modelAttrs := eventAttrs(
			"turn", turnNumber,
			"message_count", len(messages),
			"available_tools", len(toolSpecs),
		)
		if r.spec.ModelName != "" {
			modelAttrs["model"] = r.spec.ModelName
		}
		emit(RunEvent{Type: EventModelStarted, Message: "model generation started", Metadata: req.Metadata, Attrs: modelAttrs})
		modelStartedAt := time.Now()
		modelResp, err := r.spec.Model.Generate(ctx, ModelRequest{
			RunID:     runID,
			AgentName: agentName,
			Messages:  messages,
			Tools:     toolSpecs,
			Metadata:  req.Metadata,
		})
		modelCalls++
		usage = addUsage(usage, modelResp.Usage)
		modelDuration := time.Since(modelStartedAt)
		if err != nil {
			finishedAttrs := eventAttrs(
				"turn", turnNumber,
				"message_count", len(messages),
				"available_tools", len(toolSpecs),
				"finish_reason", string(FinishReasonError),
				"tool_call_count", len(modelResp.ToolCalls),
				"output_chars", len(modelResp.Message.Content),
			)
			if r.spec.ModelName != "" {
				finishedAttrs["model"] = r.spec.ModelName
			}
			addUsageAttrs(finishedAttrs, modelResp.Usage)
			emit(RunEvent{
				Type:     EventModelFinished,
				Message:  "model generation failed",
				Error:    err.Error(),
				Duration: modelDuration,
				Metadata: req.Metadata,
				Attrs:    finishedAttrs,
			})
			if errors.Is(err, ErrUnsupportedModality) {
				output := Message{Role: RoleAssistant, Content: DefaultUnsupportedModalityReply}
				emit(RunEvent{
					Type:     EventRunFinished,
					Message:  "model input modality unsupported",
					Duration: time.Since(runStartedAt),
					Metadata: req.Metadata,
					Attrs:    runSummaryAttrs(FinishReasonError, len(output.Content), "unsupported_modality"),
				})
				return RunResponse{
					RunID:        runID,
					Output:       output,
					Usage:        usage,
					FinishReason: FinishReasonError,
					Events:       events,
				}, nil
			}
			emit(RunEvent{
				Type:     EventRunFailed,
				Message:  "model generation failed",
				Error:    err.Error(),
				Duration: time.Since(runStartedAt),
				Metadata: req.Metadata,
				Attrs:    runSummaryAttrs(FinishReasonError, len(r.spec.Fallback), "model_generation"),
			})
			return RunResponse{
				RunID:        runID,
				Output:       Message{Role: RoleAssistant, Content: r.spec.Fallback},
				Usage:        usage,
				FinishReason: FinishReasonError,
				Events:       events,
			}, err
		}
		modelFinishReason := modelResp.FinishReason
		if len(modelResp.ToolCalls) > 0 {
			modelFinishReason = FinishReasonToolCalls
		} else if modelFinishReason == "" {
			modelFinishReason = FinishReasonStop
		}
		finishedAttrs := eventAttrs(
			"turn", turnNumber,
			"message_count", len(messages),
			"available_tools", len(toolSpecs),
			"finish_reason", string(modelFinishReason),
			"tool_call_count", len(modelResp.ToolCalls),
			"output_chars", len(modelResp.Message.Content),
		)
		if r.spec.ModelName != "" {
			finishedAttrs["model"] = r.spec.ModelName
		}
		addUsageAttrs(finishedAttrs, modelResp.Usage)
		emit(RunEvent{Type: EventModelFinished, Message: "model generation finished", Duration: modelDuration, Metadata: req.Metadata, Attrs: finishedAttrs})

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
				emit(RunEvent{
					Type:     EventRunFailed,
					Message:  "tool turn limit reached",
					Error:    err.Error(),
					Duration: time.Since(runStartedAt),
					Metadata: req.Metadata,
					Attrs:    runSummaryAttrs(FinishReasonError, len(r.spec.Fallback), "tool_turn_limit"),
				})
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
				toolAttrs := eventAttrs("turn", turnNumber)
				emit(RunEvent{Type: EventToolStarted, Message: "tool execution started", Metadata: toolMetadata, Attrs: toolAttrs})
				toolStartedAt := time.Now()
				result, err := executeToolCall(ctx, tools, runID, req.SessionID, req.InputID, input, call)
				if err != nil {
					emit(RunEvent{
						Type:     EventToolFinished,
						Message:  "tool execution failed",
						Error:    err.Error(),
						Duration: time.Since(toolStartedAt),
						Metadata: toolMetadata,
						Attrs:    toolAttrs,
					})
					emit(RunEvent{
						Type:     EventRunFailed,
						Message:  "tool execution failed",
						Error:    err.Error(),
						Duration: time.Since(runStartedAt),
						Metadata: req.Metadata,
						Attrs:    runSummaryAttrs(FinishReasonError, len(r.spec.Fallback), "tool_execution"),
					})
					return RunResponse{
						RunID:        runID,
						Output:       Message{Role: RoleAssistant, Content: r.spec.Fallback},
						ToolCalls:    toolCalls,
						Usage:        usage,
						FinishReason: FinishReasonError,
						Events:       events,
					}, err
				}
				finishedToolAttrs := eventAttrs("turn", turnNumber, "result_chars", len(result.Content))
				emit(RunEvent{
					Type:     EventToolFinished,
					Message:  "tool execution finished",
					Duration: time.Since(toolStartedAt),
					Metadata: toolMetadata,
					Attrs:    finishedToolAttrs,
				})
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
			emit(RunEvent{
				Type:     EventRunFailed,
				Message:  "model response rejected",
				Error:    err.Error(),
				Duration: time.Since(runStartedAt),
				Metadata: req.Metadata,
				Attrs:    runSummaryAttrs(FinishReasonError, len(r.spec.Fallback), "model_response"),
			})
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
		for _, transaction := range transactions {
			if err := transaction.Commit(ctx, req, output); err != nil {
				emit(RunEvent{
					Type:     EventRunFailed,
					Message:  "run transaction commit failed",
					Error:    err.Error(),
					Duration: time.Since(runStartedAt),
					Metadata: req.Metadata,
					Attrs:    runSummaryAttrs(FinishReasonError, len(r.spec.Fallback), "transaction_commit"),
				})
				return RunResponse{
					RunID:        runID,
					Output:       Message{Role: RoleAssistant, Content: r.spec.Fallback},
					ToolCalls:    toolCalls,
					Usage:        usage,
					FinishReason: FinishReasonError,
					Events:       events,
				}, err
			}
		}
		committed = true
		if err := r.saveHistory(ctx, req.SessionID, history, input, output); err != nil {
			emit(RunEvent{
				Type:     EventRunFailed,
				Message:  "session history save failed",
				Error:    err.Error(),
				Duration: time.Since(runStartedAt),
				Metadata: req.Metadata,
				Attrs:    runSummaryAttrs(FinishReasonError, len(output.Content), "session_save"),
			})
			return RunResponse{
				RunID:        runID,
				Output:       output,
				ToolCalls:    toolCalls,
				Usage:        usage,
				FinishReason: FinishReasonError,
				Events:       events,
			}, err
		}
		emit(RunEvent{
			Type:     EventRunFinished,
			Message:  "agent run finished",
			Duration: time.Since(runStartedAt),
			Metadata: req.Metadata,
			Attrs:    runSummaryAttrs(finishReason, len(output.Content), ""),
		})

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
	emit(RunEvent{
		Type:     EventRunFailed,
		Message:  "agent run failed",
		Error:    err.Error(),
		Duration: time.Since(runStartedAt),
		Metadata: req.Metadata,
		Attrs:    runSummaryAttrs(FinishReasonError, len(r.spec.Fallback), "runner"),
	})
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

func executeToolCall(ctx context.Context, tools map[string]Tool, runID, sessionID, inputID string, input []Message, call ToolCall) (ToolResult, error) {
	tool, ok := tools[call.Name]
	if !ok {
		return ToolResult{}, fmt.Errorf("unknown tool %q", call.Name)
	}
	result, err := tool.Execute(ctx, ToolRequest{RunID: runID, SessionID: sessionID, InputID: inputID, Input: cloneMessages(input), Call: call})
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

type messageStats struct {
	messages         int
	chars            int
	attachments      int
	imageAttachments int
	attachmentBytes  int
}

func collectMessageStats(messages []Message) messageStats {
	var stats messageStats
	stats.messages = len(messages)
	for _, message := range messages {
		stats.chars += len(message.Content)
		for _, attachment := range message.Attachments {
			stats.attachments++
			stats.attachmentBytes += len(attachment.Data)
			if attachment.Kind == AttachmentKindImage {
				stats.imageAttachments++
			}
		}
	}
	return stats
}

func eventAttrs(pairs ...any) map[string]any {
	attrs := make(map[string]any, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		key, ok := pairs[i].(string)
		if !ok || key == "" {
			continue
		}
		attrs[key] = pairs[i+1]
	}
	return attrs
}

func addUsageAttrs(attrs map[string]any, usage Usage) {
	attrs["input_tokens"] = usage.InputTokens
	attrs["output_tokens"] = usage.OutputTokens
	attrs["total_tokens"] = usage.TotalTokens
}

// NewRunID returns an opaque run identifier suitable for logs and transport metadata.
func NewRunID() string {
	return newRunID()
}

func newRunID() string {
	return fmt.Sprintf("run_%d", time.Now().UnixNano())
}
