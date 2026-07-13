package memory

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"

	"kitchenos/internal/profile"
)

// ResolvePendingPantry handles a natural-language yes/no response when one
// pantry adjustment is awaiting confirmation.
func (s *Store) ResolvePendingPantry(ctx context.Context, sessionID, inputID string, accept bool) (bool, string, error) {
	if s == nil || clean(sessionID) == "" {
		return false, "", nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	owner := s.ownerKey(sessionID)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, "", err
	}
	defer func() { _ = tx.Rollback() }()
	p, err := s.snapshot(ctx, tx, owner)
	if err != nil {
		return false, "", err
	}
	if p.PendingPantry == nil {
		return false, "", nil
	}
	now := s.now().UTC()
	if !p.PendingPantry.ExpiresAt.IsZero() && !now.Before(p.PendingPantry.ExpiresAt) {
		p.PendingPantry = nil
		if err := s.saveSnapshot(ctx, tx, owner, p); err != nil {
			return true, "", err
		}
		if err := tx.Commit(); err != nil {
			return true, "", err
		}
		return true, "That pantry update expired, so nothing was deducted.", nil
	}
	if !accept {
		p.PendingPantry = nil
		if err := s.saveSnapshot(ctx, tx, owner, p); err != nil {
			return true, "", err
		}
		if err := tx.Commit(); err != nil {
			return true, "", err
		}
		return true, "Okay, I kept the meal in your history and did not change the pantry.", nil
	}

	updated, skipped := make([]string, 0), make([]string, 0)
	for _, deduction := range p.PendingPantry.Deductions {
		index := pantryIndex(p.WhatIHave, deduction.Name)
		if index < 0 {
			skipped = append(skipped, deduction.Name)
			continue
		}
		if deduction.ExpectedRevision != 0 && p.WhatIHave[index].Revision != deduction.ExpectedRevision {
			skipped = append(skipped, deduction.Name+" (changed since estimate)")
			continue
		}
		remaining, ok := subtractQuantity(p.WhatIHave[index].Quantity, deduction.Quantity)
		if !ok {
			skipped = append(skipped, deduction.Name)
			continue
		}
		op := Operation{Name: OpUpsertPantryItem, Value: p.WhatIHave[index].Name, Quantity: remaining, Evidence: "confirmed pantry deduction"}
		if err := s.applyOperationTx(ctx, tx, owner, s.sourceHash("pantry-confirm:"+inputID), sessionID, &p, op, now); err != nil {
			return true, "", err
		}
		updated = append(updated, op.Value+" "+remaining)
	}
	p.PendingPantry = nil
	if err := s.saveSnapshot(ctx, tx, owner, p); err != nil {
		return true, "", err
	}
	if err := tx.Commit(); err != nil {
		return true, "", err
	}
	reply := "Pantry updated."
	if len(updated) > 0 {
		reply += " Remaining: " + strings.Join(updated, ", ") + "."
	}
	if len(skipped) > 0 {
		reply += " I could not safely calculate " + strings.Join(skipped, ", ") + "; tell me the remaining quantity if you want it updated."
	}
	return true, reply, nil
}

func pantryIndex(items profile.IngredientList, name string) int {
	for i := range items {
		if strings.EqualFold(clean(items[i].Name), clean(name)) {
			return i
		}
	}
	return -1
}

func subtractQuantity(current, used string) (string, bool) {
	a, au, ok := parseQuantity(current)
	if !ok {
		return "", false
	}
	b, bu, ok := parseQuantity(used)
	if !ok || au != bu || b > a {
		return "", false
	}
	return formatQuantity(a-b, au), true
}

func parseQuantity(value string) (float64, string, bool) {
	fields := strings.Fields(strings.ToLower(clean(value)))
	if len(fields) == 0 || len(fields) > 2 {
		return 0, "", false
	}
	n, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || n < 0 {
		return 0, "", false
	}
	unit := "count"
	if len(fields) == 2 {
		unit = fields[1]
	}
	switch unit {
	case "kg", "kgs", "kilogram", "kilograms":
		n *= 1000
		unit = "g"
	case "g", "gm", "gms", "gram", "grams":
		unit = "g"
	case "l", "liter", "liters", "litre", "litres":
		n *= 1000
		unit = "ml"
	case "ml":
	case "piece", "pieces", "count":
		unit = "count"
	default:
		return 0, "", false
	}
	return n, unit, true
}

func formatQuantity(value float64, unit string) string {
	if math.Abs(value-math.Round(value)) < 0.000001 {
		return fmt.Sprintf("%.0f %s", value, unit)
	}
	return strconv.FormatFloat(value, 'f', 2, 64) + " " + unit
}
