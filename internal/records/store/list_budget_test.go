package store

import (
	"testing"
	"time"
)

// ADR-006-A2 A2-2: the budget of a list count is the CountBudget constant.
func TestCountBudget(t *testing.T) {
	if CountBudget != 170*time.Millisecond {
		t.Errorf("CountBudget = %v, want 170ms (ADR-006-E2 E2-1)", CountBudget)
	}
}

// ADR-006-E2 E2-4: the (3e) override replaces the budget only when positive.
func TestCountBudgetFor(t *testing.T) {
	if got := CountBudgetFor(ListQuery{BudgetCount: true}); got != CountBudget {
		t.Errorf("default: %v, want %v", got, CountBudget)
	}
	if got := CountBudgetFor(ListQuery{BudgetCount: true, CountBudgetOverride: 90 * time.Millisecond}); got != 90*time.Millisecond {
		t.Errorf("override: %v, want 90ms", got)
	}
}
