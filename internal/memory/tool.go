package memory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"kitchenos/internal/agent"
)

const UpdateToolName = "propose_kitchen_memory"

// Tool stages explicit, itemized user-provided kitchen facts.
type Tool struct {
	transaction *Transaction
	challenges  *HealthChallenges
}

var _ agent.Tool = (*Tool)(nil)

// NewTool creates a staged kitchen-memory tool.
func NewTool(transaction *Transaction, managers ...*HealthChallenges) *Tool {
	var challenges *HealthChallenges
	if len(managers) > 0 {
		challenges = managers[0]
	} else if transaction != nil {
		challenges = NewHealthChallenges(transaction.store)
	}
	return &Tool{transaction: transaction, challenges: challenges}
}

// Spec returns the model-visible proposal schema.
func (t *Tool) Spec() agent.ToolSpec {
	operationNames := []any{
		OpSetHousehold, OpAddDietaryPreference, OpRemoveDietaryPreference,
		OpAddFoodPreference, OpRemoveFoodPreference, OpAddGoal, OpRemoveGoal,
		OpUpsertPantryItem, OpRemovePantryItem, OpAddCannotEat, OpRemoveCannotEat,
		OpAddRecentMeal, OpRemoveRecentMeal, OpSetCookingTime, OpSetCookingSkill,
		OpAddEquipment, OpRemoveEquipment, OpSetHealthHeight, OpSetHealthWeight,
		OpSetHealthAge, OpSetHealthGender, OpSetHealthActivity,
		OpAddWeightCheckIn,
		OpClearHealthProfile, OpRevokeHealthConsent,
	}
	return agent.ToolSpec{
		Name:        UpdateToolName,
		Description: "Propose itemized durable kitchen-memory changes for facts explicitly stated in the current user message. A recorded meal may additionally carry model-estimated nutrition and pantry usage, which remains pending user confirmation. Each operation needs its own exact evidence quote. Health facts may require a user confirmation challenge; never propose consent grants.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"operations": map[string]any{
					"type": "array", "minItems": 1,
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"name":           map[string]any{"type": "string", "enum": operationNames},
							"value":          map[string]any{"type": "string", "description": "The exact user-provided value. Omit only for clear or revoke operations."},
							"quantity":       map[string]any{"type": "string", "description": "Optional exact pantry quantity from the evidence."},
							"evidence":       map[string]any{"type": "string", "description": "Exact short quote from the current user message supporting only this operation."},
							"servings":       map[string]any{"type": "number", "description": "Estimated servings eaten; only for add_recent_meal."},
							"calories_kcal":  map[string]any{"type": "number", "description": "Estimated calories for the recorded serving(s); only for add_recent_meal."},
							"protein_grams":  map[string]any{"type": "number", "description": "Estimated protein grams for the recorded serving(s); only for add_recent_meal."},
							"estimate_notes": map[string]any{"type": "string", "description": "Short assumptions behind the estimate."},
							"deductions":     map[string]any{"type": "array", "description": "Estimated pantry usage to ask the user to confirm after recording a meal.", "items": map[string]any{"type": "object", "properties": map[string]any{"name": map[string]any{"type": "string"}, "quantity": map[string]any{"type": "string"}}, "required": []string{"name", "quantity"}, "additionalProperties": false}},
						},
						"required": []string{"name", "evidence"}, "additionalProperties": false,
					},
				},
			},
			"required": []string{"operations"}, "additionalProperties": false,
		},
	}
}

// Execute validates proposals, stages ordinary changes, and challenges new health consent.
func (t *Tool) Execute(ctx context.Context, req agent.ToolRequest) (agent.ToolResult, error) {
	if t == nil || t.transaction == nil {
		return agent.ToolResult{}, errors.New("memory transaction is not configured")
	}
	data, err := json.Marshal(req.Call.Arguments)
	if err != nil {
		return rejectedProposal(req.Call.ID, fmt.Errorf("marshal memory arguments: %w", err)), nil
	}
	var args struct {
		Operations []Operation `json:"operations"`
	}
	if err := json.Unmarshal(data, &args); err != nil {
		return rejectedProposal(req.Call.ID, fmt.Errorf("parse memory arguments: %w", err)), nil
	}
	if len(args.Operations) == 0 {
		return rejectedProposal(req.Call.ID, errors.New("at least one memory operation is required")), nil
	}
	source := requestInputText(req.Input)
	usedEvidence := make(map[string]struct{}, len(args.Operations))
	for _, operation := range args.Operations {
		if operation.Name == OpGrantHealthConsent {
			return rejectedProposal(req.Call.ID, errors.New("health consent cannot be granted by the model")), nil
		}
		if err := operation.validate(source); err != nil {
			return rejectedProposal(req.Call.ID, err), nil
		}
		evidenceKey := strings.ToLower(clean(operation.Evidence))
		if _, exists := usedEvidence[evidenceKey]; exists {
			return rejectedProposal(req.Call.ID, errors.New("each memory operation requires separate supporting evidence")), nil
		}
		usedEvidence[evidenceKey] = struct{}{}
	}
	consent, err := t.transaction.store.healthConsentActive(ctx, req.SessionID)
	if err != nil {
		return agent.ToolResult{}, fmt.Errorf("check health memory consent: %w", err)
	}
	var pendingHealth []Operation
	staged := 0
	pantryConfirmation := false
	for _, operation := range args.Operations {
		if operation.healthFact() && !consent {
			pendingHealth = append(pendingHealth, operation)
			continue
		}
		if err := t.transaction.Stage(req.RunID, Change{Operation: operation}); err != nil {
			return agent.ToolResult{}, err
		}
		staged++
		pantryConfirmation = pantryConfirmation || len(operation.Deductions) > 0
	}
	parts := make([]string, 0, 2)
	if staged > 0 {
		parts = append(parts, "Kitchen-memory updates are staged and will be saved after the final reply.")
	}
	if pantryConfirmation {
		parts = append(parts, "The meal will be recorded. Show the estimated ingredient usage and ask the user to reply yes or no before changing pantry quantities.")
	}
	if len(pendingHealth) > 0 {
		if t.challenges == nil {
			return agent.ToolResult{}, errors.New("health confirmation is not configured")
		}
		token := t.challenges.Create(req.SessionID, req.InputID, pendingHealth)
		parts = append(parts, "Health details were not saved. Ask the user to confirm with /confirm-health "+token+" within 5 minutes.")
	}
	return agent.ToolResult{CallID: req.Call.ID, Content: strings.Join(parts, " ")}, nil
}

func rejectedProposal(callID string, cause error) agent.ToolResult {
	return agent.ToolResult{
		CallID:  callID,
		Content: "Kitchen-memory proposal rejected: " + cause.Error() + ". No memory was changed. Answer the user's current request without claiming this update was saved.",
	}
}

func requestInputText(messages []agent.Message) string {
	parts := make([]string, 0, len(messages))
	for _, message := range messages {
		if message.Role == agent.RoleUser {
			parts = append(parts, message.Content)
		}
	}
	return clean(strings.Join(parts, " "))
}
