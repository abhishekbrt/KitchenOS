package profile

import "time"

const OnboardingBatchSize = 2

// NextOnboardingFields returns the next missing onboarding fields in sequence.
func NextOnboardingFields(profile Profile, limit int) []string {
	if limit <= 0 {
		limit = OnboardingBatchSize
	}
	done := onboardingFieldSet(profile.Onboarding.CompletedFields, profile.Onboarding.SkippedFields)
	next := make([]string, 0, limit)
	for _, field := range onboardingFields {
		if _, ok := done[field]; ok {
			continue
		}
		if hasProfileField(profile, field) {
			continue
		}
		next = append(next, field)
		if len(next) == limit {
			break
		}
	}
	return next
}

// OnboardingComplete reports whether every onboarding field is answered or skipped.
func OnboardingComplete(profile Profile) bool {
	return len(NextOnboardingFields(profile, len(onboardingFields))) == 0
}

func normalizeOnboarding(status *OnboardingStatus, now time.Time) {
	status.CompletedFields = normalizeOnboardingFields(status.CompletedFields)
	status.SkippedFields = normalizeOnboardingFields(status.SkippedFields)
	status.LastPrompted = normalizeOnboardingFields(status.LastPrompted)

	completed := onboardingFieldSet(status.CompletedFields, status.SkippedFields)
	allDone := true
	for _, field := range onboardingFields {
		if _, ok := completed[field]; !ok {
			allDone = false
			break
		}
	}
	if allDone && status.CompletedAt == nil {
		completedAt := now
		status.CompletedAt = &completedAt
	}
}

func syncCompletedOnboardingFields(profile *Profile) {
	for _, field := range onboardingFields {
		if hasProfileField(*profile, field) {
			profile.Onboarding.CompletedFields = append(profile.Onboarding.CompletedFields, field)
		}
	}
}

func normalizeOnboardingFields(fields []string) []string {
	seen := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		field = cleanFact(field)
		if field == "" {
			continue
		}
		seen[field] = struct{}{}
	}

	out := make([]string, 0, len(fields))
	for _, field := range onboardingFields {
		if _, ok := seen[field]; ok {
			out = append(out, field)
		}
	}
	return out
}

func onboardingFieldSet(groups ...[]string) map[string]struct{} {
	set := make(map[string]struct{})
	for _, group := range groups {
		for _, field := range group {
			field = cleanFact(field)
			if field == "" {
				continue
			}
			set[field] = struct{}{}
		}
	}
	return set
}

func hasProfileField(profile Profile, field string) bool {
	switch field {
	case "preferred_name":
		return profile.PreferredName != ""
	case "household":
		return profile.Household != ""
	case "dietary_preferences":
		return len(profile.DietaryPreferences) > 0
	case "what_i_cant_eat":
		return len(profile.WhatICantEat) > 0
	case "what_i_have":
		return len(profile.WhatIHave) > 0
	case "cooking_time_preference":
		return profile.CookingTimePreference != ""
	case "cooking_skill_level":
		return profile.CookingSkillLevel != ""
	case "kitchen_equipment":
		return len(profile.KitchenEquipment) > 0
	default:
		return false
	}
}
