package datesweep

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// The annex says 10 minutes. Changing DeadAfter or the interval in
// DeadPredicate fails here; changing DeadPolicyQual or the migration fails
// the catalog guard and TestP1902PurgePolicyIsDeadPredicate (integration).
func TestDeadPredicateIsTenMinutes(t *testing.T) {
	if DeadAfter != 10*time.Minute {
		t.Fatalf("DeadAfter = %s, want ADR-019 annex 2's 10m", DeadAfter)
	}
	want := fmt.Sprintf("next_at < now() - interval '%d minutes'", int(DeadAfter/time.Minute))
	if DeadPredicate != want {
		t.Fatalf("DeadPredicate = %q, want %q (DeadAfter)", DeadPredicate, want)
	}
	if want := "'00:10:00'::interval"; !strings.Contains(DeadPolicyQual, want) {
		t.Fatalf("DeadPolicyQual = %q, want it to hold %s", DeadPolicyQual, want)
	}
}
