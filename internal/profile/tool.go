package profile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"kitchenos/internal/agent"
)

const UpdateToolName = "update_food_profile"

// UpdateTool persists explicit food profile facts for the current user/session.
type UpdateTool struct {
	store Store
	now   func() time.Time
}

var _ agent.Tool = (*UpdateTool)(nil)

// NewUpdateTool creates a profile update tool.
func NewUpdateTool(store Store) *UpdateTool {
	return &UpdateTool{store: store, now: time.Now}
}

// Spec returns the model-visible tool definition.
func (t *UpdateTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:        UpdateToolName,
		Description: "Update this KitchenOS user's saved food profile only when they explicitly provide cooking-relevant facts, pantry items, goals, recent meals, direct corrections, or consent-gated basic health profile facts for food suggestions.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"household": map[string]any{
					"type":        "string",
					"description": "Household/family size or members this user cooks for.",
				},
				"add_dietary_preferences": map[string]any{
					"type":        "array",
					"description": "Dietary preferences the user explicitly states, such as vegetarian, high protein, Jain, or low spice.",
					"items":       map[string]any{"type": "string"},
				},
				"remove_dietary_preferences": map[string]any{
					"type":        "array",
					"description": "Dietary preferences the user explicitly says no longer apply.",
					"items":       map[string]any{"type": "string"},
				},
				"add_food_preferences": map[string]any{
					"type":        "array",
					"description": "Foods, cuisines, flavors, or cooking styles the user explicitly says they like.",
					"items":       map[string]any{"type": "string"},
				},
				"remove_food_preferences": map[string]any{
					"type":        "array",
					"description": "Foods, cuisines, flavors, or cooking styles the user explicitly says they no longer like.",
					"items":       map[string]any{"type": "string"},
				},
				"add_goals": map[string]any{
					"type":        "array",
					"description": "Cooking or eating goals the user explicitly states, such as lose weight, high protein, save money, or quick dinners.",
					"items":       map[string]any{"type": "string"},
				},
				"remove_goals": map[string]any{
					"type":        "array",
					"description": "Cooking or eating goals the user explicitly says no longer apply.",
					"items":       map[string]any{"type": "string"},
				},
				"add_what_i_have": map[string]any{
					"type":        "array",
					"description": "Ingredients or foods the user explicitly says they currently have. Split quantities from names, for example '1 kg tomato' becomes name 'tomato' and quantity '1 kg'.",
					"items":       ingredientSchema(),
				},
				"set_what_i_have": map[string]any{
					"type":        "array",
					"description": "Set current quantities for tracked ingredients after shopping, cooking, or correction. Use this when reducing ingredients after the user cooked or ate a meal.",
					"items":       ingredientSchema(),
				},
				"remove_what_i_have": map[string]any{
					"type":        "array",
					"description": "Ingredient names the user explicitly says they no longer have.",
					"items":       map[string]any{"type": "string"},
				},
				"add_what_i_cant_eat": map[string]any{
					"type":        "array",
					"description": "Foods, ingredients, dislikes, or dietary restrictions the user explicitly says they cannot or does not want to eat.",
					"items":       map[string]any{"type": "string"},
				},
				"remove_what_i_cant_eat": map[string]any{
					"type":        "array",
					"description": "Foods or restrictions the user explicitly says no longer apply.",
					"items":       map[string]any{"type": "string"},
				},
				"add_what_i_ate_recently": map[string]any{
					"type":        "array",
					"description": "Meals or foods the user explicitly says they ate recently.",
					"items":       map[string]any{"type": "string"},
				},
				"remove_what_i_ate_recently": map[string]any{
					"type":        "array",
					"description": "Recent meal entries the user explicitly corrects or removes.",
					"items":       map[string]any{"type": "string"},
				},
				"cooking_time_preference": map[string]any{
					"type":        "string",
					"description": "How much time the user usually wants to spend cooking.",
				},
				"cooking_skill_level": map[string]any{
					"type":        "string",
					"description": "The user's cooking comfort level, such as beginner, intermediate, or advanced.",
				},
				"add_kitchen_equipment": map[string]any{
					"type":        "array",
					"description": "Kitchen equipment the user explicitly says they have.",
					"items":       map[string]any{"type": "string"},
				},
				"remove_kitchen_equipment": map[string]any{
					"type":        "array",
					"description": "Kitchen equipment the user explicitly says they do not have or no longer use.",
					"items":       map[string]any{"type": "string"},
				},
				"grant_health_profile_consent": map[string]any{
					"type":        "boolean",
					"description": "Set true only when the user explicitly agrees that KitchenOS may remember their basic health profile for future food suggestions.",
				},
				"revoke_health_profile_consent": map[string]any{
					"type":        "boolean",
					"description": "Set true when the user asks to stop remembering health profile data; this clears saved health profile fields.",
				},
				"clear_health_profile": map[string]any{
					"type":        "boolean",
					"description": "Set true when the user asks to clear saved health profile fields while keeping health profile opt-in active.",
				},
				"health_height": map[string]any{
					"type":        "string",
					"description": "User-provided height with units, such as '172 cm' or '5 ft 8 in'. Requires health profile consent.",
				},
				"health_weight": map[string]any{
					"type":        "string",
					"description": "User-provided weight with units, such as '78 kg'. Requires health profile consent.",
				},
				"health_age": map[string]any{
					"type":        "string",
					"description": "User-provided age, such as '32'. Requires health profile consent.",
				},
				"health_gender": map[string]any{
					"type":        "string",
					"description": "User-provided gender. Requires health profile consent.",
				},
				"health_activity_level": map[string]any{
					"type":        "string",
					"description": "User-provided activity level, such as sedentary, lightly active, moderately active, or very active. Requires health profile consent.",
				},
				"clear_health_height": map[string]any{
					"type":        "boolean",
					"description": "Set true when the user asks to remove saved height.",
				},
				"clear_health_weight": map[string]any{
					"type":        "boolean",
					"description": "Set true when the user asks to remove saved weight.",
				},
				"clear_health_age": map[string]any{
					"type":        "boolean",
					"description": "Set true when the user asks to remove saved age.",
				},
				"clear_health_gender": map[string]any{
					"type":        "boolean",
					"description": "Set true when the user asks to remove saved gender.",
				},
				"clear_health_activity_level": map[string]any{
					"type":        "boolean",
					"description": "Set true when the user asks to remove saved activity level.",
				},
			},
			"additionalProperties": false,
		},
	}
}

// Execute applies the requested profile update.
func (t *UpdateTool) Execute(ctx context.Context, req agent.ToolRequest) (agent.ToolResult, error) {
	if t == nil || t.store == nil {
		return agent.ToolResult{}, errors.New("profile store is not configured")
	}
	if req.SessionID == "" {
		return agent.ToolResult{}, errors.New("profile session ID is required")
	}

	var args updateArgs
	data, err := json.Marshal(req.Call.Arguments)
	if err != nil {
		return agent.ToolResult{}, fmt.Errorf("marshal profile update arguments: %w", err)
	}
	if err := json.Unmarshal(data, &args); err != nil {
		return agent.ToolResult{}, fmt.Errorf("parse profile update arguments: %w", err)
	}

	healthSaveBlocked := false
	err = t.store.Update(ctx, req.SessionID, func(profile *Profile) error {
		now := time.Now
		if t.now != nil {
			now = t.now
		}
		if args.hasHealthFacts() && !args.GrantHealthProfileConsent && !args.RevokeHealthProfileConsent && !profile.HealthProfileConsent {
			healthSaveBlocked = true
		}
		applyUpdate(profile, args.toUpdate(), now())
		return nil
	})
	if err != nil {
		return agent.ToolResult{}, err
	}
	updated, err := t.store.Load(ctx, req.SessionID)
	if err != nil {
		return agent.ToolResult{}, err
	}

	content := FactsSummary(updated)
	if healthSaveBlocked {
		content = "Health profile facts were not saved because health profile consent is not granted.\n" + content
	}
	return agent.ToolResult{
		CallID:  req.Call.ID,
		Content: content,
	}, nil
}

type updateArgs struct {
	Household                  string         `json:"household"`
	AddDietaryPreferences      []string       `json:"add_dietary_preferences"`
	RemoveDietaryPreferences   []string       `json:"remove_dietary_preferences"`
	AddFoodPreferences         []string       `json:"add_food_preferences"`
	RemoveFoodPreferences      []string       `json:"remove_food_preferences"`
	AddGoals                   []string       `json:"add_goals"`
	RemoveGoals                []string       `json:"remove_goals"`
	AddWhatIHave               IngredientList `json:"add_what_i_have"`
	SetWhatIHave               IngredientList `json:"set_what_i_have"`
	RemoveWhatIHave            []string       `json:"remove_what_i_have"`
	AddWhatICantEat            []string       `json:"add_what_i_cant_eat"`
	RemoveWhatICantEat         []string       `json:"remove_what_i_cant_eat"`
	AddWhatIAteRecently        []string       `json:"add_what_i_ate_recently"`
	RemoveWhatIAteRecently     []string       `json:"remove_what_i_ate_recently"`
	CookingTimePreference      string         `json:"cooking_time_preference"`
	CookingSkillLevel          string         `json:"cooking_skill_level"`
	AddKitchenEquipment        []string       `json:"add_kitchen_equipment"`
	RemoveKitchenEquipment     []string       `json:"remove_kitchen_equipment"`
	GrantHealthProfileConsent  bool           `json:"grant_health_profile_consent"`
	RevokeHealthProfileConsent bool           `json:"revoke_health_profile_consent"`
	ClearHealthProfile         bool           `json:"clear_health_profile"`
	HealthHeight               string         `json:"health_height"`
	HealthWeight               string         `json:"health_weight"`
	HealthAge                  string         `json:"health_age"`
	HealthGender               string         `json:"health_gender"`
	HealthActivityLevel        string         `json:"health_activity_level"`
	ClearHealthHeight          bool           `json:"clear_health_height"`
	ClearHealthWeight          bool           `json:"clear_health_weight"`
	ClearHealthAge             bool           `json:"clear_health_age"`
	ClearHealthGender          bool           `json:"clear_health_gender"`
	ClearHealthActivityLevel   bool           `json:"clear_health_activity_level"`
}

func (a updateArgs) toUpdate() Update {
	return Update{
		Household:                  a.Household,
		AddDietaryPreferences:      a.AddDietaryPreferences,
		RemoveDietaryPreferences:   a.RemoveDietaryPreferences,
		AddFoodPreferences:         a.AddFoodPreferences,
		RemoveFoodPreferences:      a.RemoveFoodPreferences,
		AddGoals:                   a.AddGoals,
		RemoveGoals:                a.RemoveGoals,
		AddWhatIHave:               a.AddWhatIHave,
		SetWhatIHave:               a.SetWhatIHave,
		RemoveWhatIHave:            a.RemoveWhatIHave,
		AddWhatICantEat:            a.AddWhatICantEat,
		RemoveWhatICantEat:         a.RemoveWhatICantEat,
		AddWhatIAteRecently:        a.AddWhatIAteRecently,
		RemoveWhatIAteRecently:     a.RemoveWhatIAteRecently,
		CookingTimePreference:      a.CookingTimePreference,
		CookingSkillLevel:          a.CookingSkillLevel,
		AddKitchenEquipment:        a.AddKitchenEquipment,
		RemoveKitchenEquipment:     a.RemoveKitchenEquipment,
		GrantHealthProfileConsent:  a.GrantHealthProfileConsent,
		RevokeHealthProfileConsent: a.RevokeHealthProfileConsent,
		ClearHealthProfile:         a.ClearHealthProfile,
		HealthHeight:               a.HealthHeight,
		HealthWeight:               a.HealthWeight,
		HealthAge:                  a.HealthAge,
		HealthGender:               a.HealthGender,
		HealthActivityLevel:        a.HealthActivityLevel,
		ClearHealthHeight:          a.ClearHealthHeight,
		ClearHealthWeight:          a.ClearHealthWeight,
		ClearHealthAge:             a.ClearHealthAge,
		ClearHealthGender:          a.ClearHealthGender,
		ClearHealthActivityLevel:   a.ClearHealthActivityLevel,
	}
}

func (a updateArgs) hasHealthFacts() bool {
	return cleanFact(a.HealthHeight) != "" ||
		cleanFact(a.HealthWeight) != "" ||
		cleanFact(a.HealthAge) != "" ||
		cleanFact(a.HealthGender) != "" ||
		cleanFact(a.HealthActivityLevel) != ""
}

func ingredientSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"name": map[string]any{
				"type":        "string",
				"description": "Ingredient name without quantity.",
			},
			"quantity": map[string]any{
				"type":        "string",
				"description": "Free-form quantity, such as '1 kg', '6', or 'half kg'. Omit when unknown.",
			},
		},
		"required":             []string{"name"},
		"additionalProperties": false,
	}
}
