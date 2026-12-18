package authz

import (
	"testing"

	"github.com/google/uuid"
)

// TestClassifyVoidedOldPolicyNeverCoversANewOne is an adversarial guard for
// ADR-012-A1 A1-6 (TICK-1418 security review): an old policy the planner voids
// grants nothing, so a new policy with the same content gives access that did
// not exist and must be widening. The classifier must void exactly what the
// planner voids, not only what checkDocument reports: a stored document is
// decoded, not re-Prepared, so it can hold what Prepare refuses today.
func TestClassifyVoidedOldPolicyNeverCoversANewOne(t *testing.T) {
	t.Parallel()
	me := utMe()
	me.TenantID = utTenant()
	who := Node{MemberOf: &MemberOf{Users: []uuid.UUID{me.PrincipalID}}}
	open := Node{Cmp: &Cond{Column: "state", Op: CondIn, Values: []string{"open"}}}
	read := func(conds []Condition, when Node) Document {
		return Document{Format: FormatV2, Conditions: conds, Policies: []NamedPolicy{{Name: "p", Ops: []string{OpRead}, When: when}}}
	}
	cases := []struct {
		name     string
		old, new Document
	}{
		{
			name: "duplicate condition name (planner: unresolved_ref)",
			old:  read([]Condition{{Name: "c", Expr: open}, {Name: "c", Expr: open}}, Node{All: []Node{who, {Ref: "c"}}}),
			new:  read([]Condition{{Name: "c", Expr: open}}, Node{All: []Node{who, {Ref: "c"}}}),
		},
		{
			name: "eq with two values (planner: condition)",
			old:  read(nil, Node{All: []Node{who, {Cmp: &Cond{Column: "state", Op: CondEq, Values: []string{"open", "closed"}}}}}),
			new:  read(nil, Node{All: []Node{who, {Cmp: &Cond{Column: "state", Op: CondIn, Values: []string{"open", "closed"}}}}}),
		},
	}
	row := Row{ID: uuid.New(), State: "open"}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, _, was := Allows(&Policy{EntityType: "adv", Document: tc.old}, me, OpRead, row)
			_, _, now := Allows(&Policy{EntityType: "adv", Document: tc.new}, me, OpRead, row)
			if was || !now {
				t.Fatalf("precondition: want old to deny and new to allow, got old %v new %v", was, now)
			}
			c := ClassifyChange(&Prepared{Format: FormatV2, Document: tc.old}, &Prepared{Format: FormatV2, Document: tc.new})
			if c.Kind != ChangeWidening {
				t.Fatalf("new grants read the old version never did, but ClassifyChange says %s %v", c.Kind, c.Reasons)
			}
		})
	}
}
