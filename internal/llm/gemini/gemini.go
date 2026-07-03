package gemini

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"google.golang.org/genai"

	"kitchenos/internal/agent"
)

// Config contains settings for the Gemini provider.
type Config struct {
	APIKey string
	Model  string
}

// Provider implements agent.Model with the Gemini Developer API.
type Provider struct {
	client *genai.Client
	model  string
}

var _ agent.Model = (*Provider)(nil)

// New creates a Gemini-backed provider.
func New(ctx context.Context, cfg Config) (*Provider, error) {
	if cfg.APIKey == "" {
		return nil, errors.New("gemini API key is required")
	}
	if cfg.Model == "" {
		return nil, errors.New("gemini model is required")
	}

	client, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey:  cfg.APIKey,
		Backend: genai.BackendGeminiAPI,
	})
	if err != nil {
		return nil, fmt.Errorf("create gemini client: %w", err)
	}

	return &Provider{
		client: client,
		model:  cfg.Model,
	}, nil
}

// Generate returns one assistant response for the given model request.
func (p *Provider) Generate(ctx context.Context, req agent.ModelRequest) (agent.ModelResponse, error) {
	contents, systemPrompt, err := buildContents(req.Messages)
	if err != nil {
		return agent.ModelResponse{}, err
	}

	config := &genai.GenerateContentConfig{
		MaxOutputTokens: 768,
	}
	if systemPrompt != "" {
		config.SystemInstruction = genai.NewContentFromText(systemPrompt, genai.RoleUser)
	}
	if tools := buildTools(req.Tools); len(tools) > 0 {
		config.Tools = tools
		config.ToolConfig = &genai.ToolConfig{
			FunctionCallingConfig: &genai.FunctionCallingConfig{
				Mode: genai.FunctionCallingConfigModeAuto,
			},
		}
	}

	resp, err := p.client.Models.GenerateContent(
		ctx,
		p.model,
		contents,
		config,
	)
	if err != nil {
		return agent.ModelResponse{}, fmt.Errorf("generate content: %w", err)
	}

	toolCalls := toolCallsFromResponse(resp)
	if len(toolCalls) > 0 {
		return agent.ModelResponse{
			Message: agent.Message{
				Role:      agent.RoleAssistant,
				ToolCalls: toolCalls,
			},
			ToolCalls:    toolCalls,
			Usage:        usageFromResponse(resp),
			FinishReason: agent.FinishReasonToolCalls,
		}, nil
	}

	text := strings.TrimSpace(textFromResponse(resp))
	if text == "" {
		return agent.ModelResponse{Usage: usageFromResponse(resp), FinishReason: finishReasonFromResponse(resp)}, errors.New("gemini returned empty response")
	}
	return agent.ModelResponse{
		Message: agent.Message{
			Role:    agent.RoleAssistant,
			Content: text,
		},
		Usage:        usageFromResponse(resp),
		FinishReason: finishReasonFromResponse(resp),
	}, nil
}

func buildContents(messages []agent.Message) ([]*genai.Content, string, error) {
	contents := make([]*genai.Content, 0, len(messages))
	systemParts := make([]string, 0, 1)

	for _, message := range messages {
		content := strings.TrimSpace(message.Content)
		switch message.Role {
		case agent.RoleSystem:
			if content == "" {
				continue
			}
			systemParts = append(systemParts, content)
		case agent.RoleAssistant:
			parts := make([]*genai.Part, 0, len(message.ToolCalls)+1)
			if content != "" {
				parts = append(parts, genai.NewPartFromText(content))
			}
			for _, call := range message.ToolCalls {
				parts = append(parts, &genai.Part{
					FunctionCall: &genai.FunctionCall{
						ID:   call.ID,
						Name: call.Name,
						Args: call.Arguments,
					},
					ThoughtSignature: call.ThoughtSignature,
				})
			}
			if len(parts) == 0 {
				continue
			}
			contents = append(contents, genai.NewContentFromParts(parts, genai.RoleModel))
		case agent.RoleTool:
			if message.Name == "" {
				continue
			}
			contents = append(contents, genai.NewContentFromParts([]*genai.Part{{
				FunctionResponse: &genai.FunctionResponse{
					ID:   message.ToolCallID,
					Name: message.Name,
					Response: map[string]any{
						"output": content,
					},
				},
			}}, genai.RoleUser))
		case agent.RoleUser, "":
			if content == "" {
				continue
			}
			contents = append(contents, genai.NewContentFromText(content, genai.RoleUser))
		default:
			if content == "" {
				continue
			}
			contents = append(contents, genai.NewContentFromText(content, genai.RoleUser))
		}
	}

	if len(contents) == 0 {
		return nil, "", errors.New("model request has no content messages")
	}
	return contents, strings.Join(systemParts, "\n\n"), nil
}

func buildTools(specs []agent.ToolSpec) []*genai.Tool {
	declarations := make([]*genai.FunctionDeclaration, 0, len(specs))
	for _, spec := range specs {
		if spec.Name == "" {
			continue
		}
		declaration := &genai.FunctionDeclaration{
			Name:        spec.Name,
			Description: spec.Description,
		}
		if spec.Parameters != nil {
			declaration.ParametersJsonSchema = spec.Parameters
		}
		declarations = append(declarations, declaration)
	}
	if len(declarations) == 0 {
		return nil
	}
	return []*genai.Tool{{FunctionDeclarations: declarations}}
}

func toolCallsFromResponse(resp *genai.GenerateContentResponse) []agent.ToolCall {
	if resp == nil || len(resp.Candidates) == 0 || resp.Candidates[0].Content == nil {
		return nil
	}
	parts := resp.Candidates[0].Content.Parts
	toolCalls := make([]agent.ToolCall, 0, len(parts))
	for _, part := range parts {
		if part == nil || part.FunctionCall == nil || part.FunctionCall.Name == "" {
			continue
		}
		call := part.FunctionCall
		toolCalls = append(toolCalls, agent.ToolCall{
			ID:               call.ID,
			Name:             call.Name,
			Arguments:        call.Args,
			ThoughtSignature: cloneBytes(part.ThoughtSignature),
		})
	}
	return toolCalls
}

func textFromResponse(resp *genai.GenerateContentResponse) string {
	if resp == nil || len(resp.Candidates) == 0 || resp.Candidates[0].Content == nil {
		return ""
	}
	texts := make([]string, 0, len(resp.Candidates[0].Content.Parts))
	for _, part := range resp.Candidates[0].Content.Parts {
		if part == nil || part.Thought || part.Text == "" {
			continue
		}
		texts = append(texts, part.Text)
	}
	return strings.Join(texts, "")
}

func cloneBytes(value []byte) []byte {
	if len(value) == 0 {
		return nil
	}
	cloned := make([]byte, len(value))
	copy(cloned, value)
	return cloned
}

func usageFromResponse(resp *genai.GenerateContentResponse) agent.Usage {
	if resp == nil || resp.UsageMetadata == nil {
		return agent.Usage{}
	}
	return agent.Usage{
		InputTokens:  int(resp.UsageMetadata.PromptTokenCount),
		OutputTokens: int(resp.UsageMetadata.CandidatesTokenCount),
		TotalTokens:  int(resp.UsageMetadata.TotalTokenCount),
	}
}

func finishReasonFromResponse(resp *genai.GenerateContentResponse) agent.FinishReason {
	if resp == nil || len(resp.Candidates) == 0 {
		return ""
	}
	reason := resp.Candidates[0].FinishReason
	switch reason {
	case "":
		return agent.FinishReasonStop
	case genai.FinishReasonStop:
		return agent.FinishReasonStop
	case genai.FinishReasonMaxTokens:
		return agent.FinishReasonLength
	case genai.FinishReasonSafety, genai.FinishReasonBlocklist, genai.FinishReasonProhibitedContent, genai.FinishReasonSPII:
		return agent.FinishReasonContentFilter
	case genai.FinishReasonMalformedFunctionCall:
		return agent.FinishReasonError
	default:
		return agent.FinishReason(reason)
	}
}
