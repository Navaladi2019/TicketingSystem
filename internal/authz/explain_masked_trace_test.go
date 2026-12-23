package authz

import (
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// A condition whose value is folded out of the policy's tree is still in the
// trace, so it must count as read (ADR-012-A1 A1-10).
func TestReadsMaskedFieldCoversTheTrace(t *testing.T) {
	t.Parallel()
	admin := identity.Principal{PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}
	target := identity.Principal{PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}
	hr := Subject{Groups: []uuid.UUID{uuid.New()}}
	pol := &Policy{Version: 2, Masks: []Mask{{Field: "status", Read: hr, Write: hr}}, Document: Document{
		Format:     FormatV2,
		Conditions: []Condition{{Name: "is_new", Expr: Node{Cmp: &Cond{Column: "state", Op: CondEq, Values: []string{"new"}}}}},
		Policies: []NamedPolicy{{Name: "p", Ops: []string{OpRead}, When: Node{Any: []Node{
			{MemberOf: &MemberOf{Users: []uuid.UUID{target.PrincipalID}}}, {Ref: "is_new"},
		}}}},
	}}
	for _, state := range []string{"new", "closed"} {
		row := Row{ID: uuid.New(), State: state}
		if !ReadsMaskedField(pol, admin, target, row, map[string]string{"status": "state"}) {
			t.Errorf("state %s: not refused, and the trace says %+v", state, Explain(pol, admin, target, row).Trace)
		}
	}
}
