package memory

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"kitchenos/internal/profile"
)

// OperationName identifies one deterministic kitchen-memory mutation.
type OperationName string

const (
	OpSetHousehold            OperationName = "set_household"
	OpAddDietaryPreference    OperationName = "add_dietary_preference"
	OpRemoveDietaryPreference OperationName = "remove_dietary_preference"
	OpAddFoodPreference       OperationName = "add_food_preference"
	OpRemoveFoodPreference    OperationName = "remove_food_preference"
	OpAddGoal                 OperationName = "add_goal"
	OpRemoveGoal              OperationName = "remove_goal"
	OpUpsertPantryItem        OperationName = "upsert_pantry_item"
	OpRemovePantryItem        OperationName = "remove_pantry_item"
	OpAddCannotEat            OperationName = "add_cannot_eat"
	OpRemoveCannotEat         OperationName = "remove_cannot_eat"
	OpAddRecentMeal           OperationName = "add_recent_meal"
	OpRemoveRecentMeal        OperationName = "remove_recent_meal"
	OpSetCookingTime          OperationName = "set_cooking_time"
	OpSetCookingSkill         OperationName = "set_cooking_skill"
	OpAddEquipment            OperationName = "add_equipment"
	OpRemoveEquipment         OperationName = "remove_equipment"
	OpSetHealthHeight         OperationName = "set_health_height"
	OpSetHealthWeight         OperationName = "set_health_weight"
	OpSetHealthAge            OperationName = "set_health_age"
	OpSetHealthGender         OperationName = "set_health_gender"
	OpSetHealthActivity       OperationName = "set_health_activity"
	OpAddWeightCheckIn        OperationName = "add_weight_check_in"
	OpClearHealthProfile      OperationName = "clear_health_profile"
	OpRevokeHealthConsent     OperationName = "revoke_health_consent"
	OpGrantHealthConsent      OperationName = "grant_health_consent"
)

// Operation is one evidence-grounded durable memory change.
type Operation struct {
	Name          OperationName             `json:"name"`
	Value         string                    `json:"value,omitempty"`
	Quantity      string                    `json:"quantity,omitempty"`
	Evidence      string                    `json:"evidence"`
	Servings      float64                   `json:"servings,omitempty"`
	CaloriesKcal  float64                   `json:"calories_kcal,omitempty"`
	ProteinGrams  float64                   `json:"protein_grams,omitempty"`
	EstimateNotes string                    `json:"estimate_notes,omitempty"`
	Deductions    []profile.PantryDeduction `json:"deductions,omitempty"`
}

func (o Operation) validate(source string) error {
	o.Evidence = clean(o.Evidence)
	o.Value = clean(o.Value)
	o.Quantity = clean(o.Quantity)
	if o.Name == "" {
		return errors.New("memory operation name is required")
	}
	if o.Evidence == "" {
		return errors.New("memory operation evidence is required")
	}
	if !containsFold(clean(source), o.Evidence) {
		return errors.New("memory operation evidence is not present in the current message")
	}
	if operationNeedsValue(o.Name) {
		if o.Value == "" {
			return fmt.Errorf("memory operation %s requires a value", o.Name)
		}
		if !groundedValue(o.Evidence, o.Value) {
			return fmt.Errorf("memory operation %s value is not grounded in its evidence", o.Name)
		}
	}
	if o.Quantity != "" && !groundedValue(o.Evidence, o.Quantity) {
		return fmt.Errorf("memory operation %s quantity is not grounded in its evidence", o.Name)
	}
	if !knownOperation(o.Name) {
		return fmt.Errorf("unknown memory operation %q", o.Name)
	}
	if o.Servings < 0 || o.CaloriesKcal < 0 || o.CaloriesKcal > 5000 || o.ProteinGrams < 0 || o.ProteinGrams > 500 {
		return errors.New("meal nutrition estimate is outside allowed bounds")
	}
	if o.Name != OpAddRecentMeal && (o.Servings != 0 || o.CaloriesKcal != 0 || o.ProteinGrams != 0 || len(o.Deductions) != 0) {
		return errors.New("nutrition and deductions are allowed only for recent meals")
	}
	return nil
}

func containsFold(value, part string) bool {
	return strings.Contains(strings.ToLower(value), strings.ToLower(part))
}

func groundedValue(evidence, value string) bool {
	evidenceTokens := tokenSet(evidence)
	valueTokens := tokenSet(value)
	if len(valueTokens) == 0 {
		return false
	}
	for token := range valueTokens {
		if _, ok := evidenceTokens[token]; !ok {
			return false
		}
	}
	return true
}

func tokenSet(value string) map[string]struct{} {
	fields := strings.FieldsFunc(strings.ToLower(value), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
	tokens := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		if field != "" {
			tokens[field] = struct{}{}
		}
	}
	return tokens
}

func operationNeedsValue(name OperationName) bool {
	switch name {
	case OpClearHealthProfile, OpRevokeHealthConsent, OpGrantHealthConsent:
		return false
	default:
		return true
	}
}

func knownOperation(name OperationName) bool {
	switch name {
	case OpSetHousehold, OpAddDietaryPreference, OpRemoveDietaryPreference,
		OpAddFoodPreference, OpRemoveFoodPreference, OpAddGoal, OpRemoveGoal,
		OpUpsertPantryItem, OpRemovePantryItem, OpAddCannotEat, OpRemoveCannotEat,
		OpAddRecentMeal, OpRemoveRecentMeal, OpSetCookingTime, OpSetCookingSkill,
		OpAddEquipment, OpRemoveEquipment, OpSetHealthHeight, OpSetHealthWeight,
		OpSetHealthAge, OpSetHealthGender, OpSetHealthActivity, OpAddWeightCheckIn, OpClearHealthProfile,
		OpRevokeHealthConsent, OpGrantHealthConsent:
		return true
	default:
		return false
	}
}

func (o Operation) healthRelated() bool {
	switch o.Name {
	case OpSetHealthHeight, OpSetHealthWeight, OpSetHealthAge, OpSetHealthGender,
		OpSetHealthActivity, OpAddWeightCheckIn, OpClearHealthProfile, OpRevokeHealthConsent, OpGrantHealthConsent:
		return true
	default:
		return false
	}
}

func (o Operation) healthFact() bool {
	switch o.Name {
	case OpSetHealthHeight, OpSetHealthWeight, OpSetHealthAge, OpSetHealthGender, OpSetHealthActivity, OpAddWeightCheckIn:
		return true
	default:
		return false
	}
}

func (o Operation) update() profile.Update {
	var update profile.Update
	switch o.Name {
	case OpSetHousehold:
		update.Household = o.Value
	case OpAddDietaryPreference:
		update.AddDietaryPreferences = []string{o.Value}
	case OpRemoveDietaryPreference:
		update.RemoveDietaryPreferences = []string{o.Value}
	case OpAddFoodPreference:
		update.AddFoodPreferences = []string{o.Value}
	case OpRemoveFoodPreference:
		update.RemoveFoodPreferences = []string{o.Value}
	case OpAddGoal:
		update.AddGoals = []string{o.Value}
	case OpRemoveGoal:
		update.RemoveGoals = []string{o.Value}
	case OpUpsertPantryItem:
		update.SetWhatIHave = profile.IngredientList{{Name: o.Value, Quantity: o.Quantity}}
	case OpRemovePantryItem:
		update.RemoveWhatIHave = []string{o.Value}
	case OpAddCannotEat:
		update.AddWhatICantEat = []string{o.Value}
	case OpRemoveCannotEat:
		update.RemoveWhatICantEat = []string{o.Value}
	case OpAddRecentMeal:
		sum := sha256.Sum256([]byte(o.Value + "\x00" + o.Evidence))
		mealID := fmt.Sprintf("meal-%x", sum[:8])
		update.AddMealRecords = []profile.RecentMeal{{ID: mealID, Text: o.Value, Servings: o.Servings, CaloriesKcal: o.CaloriesKcal, ProteinGrams: o.ProteinGrams, EstimateNotes: o.EstimateNotes, Estimator: "gemini"}}
		if len(o.Deductions) > 0 {
			update.SetPendingPantry = &profile.PendingPantryAdjustment{ID: mealID, MealID: mealID, Deductions: o.Deductions}
		}
	case OpRemoveRecentMeal:
		update.RemoveWhatIAteRecently = []string{o.Value}
	case OpSetCookingTime:
		update.CookingTimePreference = o.Value
	case OpSetCookingSkill:
		update.CookingSkillLevel = o.Value
	case OpAddEquipment:
		update.AddKitchenEquipment = []string{o.Value}
	case OpRemoveEquipment:
		update.RemoveKitchenEquipment = []string{o.Value}
	case OpSetHealthHeight:
		update.HealthHeight = o.Value
	case OpSetHealthWeight:
		update.HealthWeight = o.Value
	case OpSetHealthAge:
		update.HealthAge = o.Value
	case OpSetHealthGender:
		update.HealthGender = o.Value
	case OpSetHealthActivity:
		update.HealthActivityLevel = o.Value
	case OpAddWeightCheckIn:
		update.AddWeightCheckIns = []profile.WeightCheckIn{{Value: o.Value}}
		update.HealthWeight = o.Value
	case OpClearHealthProfile:
		update.ClearHealthProfile = true
	case OpRevokeHealthConsent:
		update.RevokeHealthProfileConsent = true
	case OpGrantHealthConsent:
		update.GrantHealthProfileConsent = true
	}
	return update
}

func (o Operation) itemIdentity() string {
	switch o.Name {
	case OpSetHousehold:
		return "household"
	case OpAddDietaryPreference, OpRemoveDietaryPreference:
		return "dietary_preference:" + strings.ToLower(clean(o.Value))
	case OpAddFoodPreference, OpRemoveFoodPreference:
		return "food_preference:" + strings.ToLower(clean(o.Value))
	case OpAddGoal, OpRemoveGoal:
		return "goal:" + strings.ToLower(clean(o.Value))
	case OpUpsertPantryItem, OpRemovePantryItem:
		return "pantry:" + strings.ToLower(clean(o.Value))
	case OpAddCannotEat, OpRemoveCannotEat:
		return "cannot_eat:" + strings.ToLower(clean(o.Value))
	case OpAddRecentMeal, OpRemoveRecentMeal:
		return "recent_meal:" + strings.ToLower(clean(o.Value))
	case OpSetCookingTime:
		return "cooking_time"
	case OpSetCookingSkill:
		return "cooking_skill"
	case OpAddEquipment, OpRemoveEquipment:
		return "equipment:" + strings.ToLower(clean(o.Value))
	case OpSetHealthHeight:
		return "health:height"
	case OpSetHealthWeight:
		return "health:weight"
	case OpSetHealthAge:
		return "health:age"
	case OpSetHealthGender:
		return "health:gender"
	case OpSetHealthActivity:
		return "health:activity"
	case OpAddWeightCheckIn:
		return "health:weight_check_ins"
	case OpGrantHealthConsent, OpRevokeHealthConsent:
		return "health:consent"
	case OpClearHealthProfile:
		return "health:profile"
	default:
		return string(o.Name)
	}
}

func (o Operation) removal() bool {
	switch o.Name {
	case OpRemoveDietaryPreference, OpRemoveFoodPreference, OpRemoveGoal,
		OpRemovePantryItem, OpRemoveCannotEat, OpRemoveRecentMeal,
		OpRemoveEquipment, OpClearHealthProfile, OpRevokeHealthConsent:
		return true
	default:
		return false
	}
}

func (o Operation) appendHistory() bool {
	return o.Name == OpAddRecentMeal
}

func operationsFromUpdate(update profile.Update, evidence string) []Operation {
	operations := make([]Operation, 0)
	add := func(name OperationName, values []string) {
		for _, value := range values {
			if clean(value) != "" {
				operations = append(operations, Operation{Name: name, Value: value, Evidence: evidence})
			}
		}
	}
	if clean(update.Household) != "" {
		operations = append(operations, Operation{Name: OpSetHousehold, Value: update.Household, Evidence: evidence})
	}
	add(OpAddDietaryPreference, update.AddDietaryPreferences)
	add(OpRemoveDietaryPreference, update.RemoveDietaryPreferences)
	add(OpAddFoodPreference, update.AddFoodPreferences)
	add(OpRemoveFoodPreference, update.RemoveFoodPreferences)
	add(OpAddGoal, update.AddGoals)
	add(OpRemoveGoal, update.RemoveGoals)
	for _, ingredient := range append(append(profile.IngredientList(nil), update.AddWhatIHave...), update.SetWhatIHave...) {
		if clean(ingredient.Name) != "" {
			operations = append(operations, Operation{Name: OpUpsertPantryItem, Value: ingredient.Name, Quantity: ingredient.Quantity, Evidence: evidence})
		}
	}
	add(OpRemovePantryItem, update.RemoveWhatIHave)
	add(OpAddCannotEat, update.AddWhatICantEat)
	add(OpRemoveCannotEat, update.RemoveWhatICantEat)
	add(OpAddRecentMeal, update.AddWhatIAteRecently)
	add(OpRemoveRecentMeal, update.RemoveWhatIAteRecently)
	if clean(update.CookingTimePreference) != "" {
		operations = append(operations, Operation{Name: OpSetCookingTime, Value: update.CookingTimePreference, Evidence: evidence})
	}
	if clean(update.CookingSkillLevel) != "" {
		operations = append(operations, Operation{Name: OpSetCookingSkill, Value: update.CookingSkillLevel, Evidence: evidence})
	}
	add(OpAddEquipment, update.AddKitchenEquipment)
	add(OpRemoveEquipment, update.RemoveKitchenEquipment)
	if update.GrantHealthProfileConsent {
		operations = append(operations, Operation{Name: OpGrantHealthConsent, Evidence: evidence})
	}
	if update.ClearHealthProfile {
		operations = append(operations, Operation{Name: OpClearHealthProfile, Evidence: evidence})
	}
	if clean(update.HealthHeight) != "" {
		operations = append(operations, Operation{Name: OpSetHealthHeight, Value: update.HealthHeight, Evidence: evidence})
	}
	if clean(update.HealthWeight) != "" {
		operations = append(operations, Operation{Name: OpSetHealthWeight, Value: update.HealthWeight, Evidence: evidence})
	}
	if clean(update.HealthAge) != "" {
		operations = append(operations, Operation{Name: OpSetHealthAge, Value: update.HealthAge, Evidence: evidence})
	}
	if clean(update.HealthGender) != "" {
		operations = append(operations, Operation{Name: OpSetHealthGender, Value: update.HealthGender, Evidence: evidence})
	}
	if clean(update.HealthActivityLevel) != "" {
		operations = append(operations, Operation{Name: OpSetHealthActivity, Value: update.HealthActivityLevel, Evidence: evidence})
	}
	if update.RevokeHealthProfileConsent {
		operations = append(operations, Operation{Name: OpRevokeHealthConsent, Evidence: evidence})
	}
	return operations
}
