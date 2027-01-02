package authz

import (
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// TICK-1684 (ADR-007-E4 E4-2, E4-T1): the planner gives an account of kind app
// nothing, for any op, whether a rule is open to everyone or names it. A
// person with the same id is the control.
func TestKindAppGetsNothingFromThePlanner(t *testing.T) {
	t.Parallel()
	id := ptCaller()
	everyone := everyRow()
	names := fmt.Sprintf(`{"all":[{"any":[{"member_of":{"users":[%q]}}]}]}`, id)
	row := Row{ID: uuid.New(), State: "open", RequesterID: &id, AssigneeID: &id}
	for name, when := range map[string]string{"open to everyone": everyone, "names the app": names} {
		for _, op := range []string{OpRead, OpWrite, OpInternal, OpTransition} {
			to := ""
			if op == OpTransition {
				to = `"to":["closed"],`
			}
			pol := ptDoc(t, fmt.Sprintf(`{"format":2,"conditions":[],"policies":[{"name":"p","ops":[%q],%s"when":%s}]}`, op, to, when))
			for kind, want := range map[string]bool{identity.PrincipalKindApp: false, identity.PrincipalKindUser: true} {
				p := identity.Principal{PrincipalID: id, Kind: kind}
				if got := len(plan(pol, p, op)) > 0; got != want {
					t.Errorf("rule %s, op %s, kind %s: planned = %v, want %v", name, op, kind, got, want)
				}
				_, _, got := Allows(pol, p, op, row)
				if op == OpTransition {
					_, _, got = AllowsTo(pol, p, row, "closed")
				}
				if got != want {
					t.Errorf("rule %s, op %s, kind %s: allowed = %v, want %v", name, op, kind, got, want)
				}
			}
		}
	}
}
