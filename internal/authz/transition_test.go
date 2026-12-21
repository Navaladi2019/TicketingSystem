package authz

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// reopenRule is ADR-010-A6's example: the requester may reopen their own
// resolved record.
func reopenRule() Rule {
	return Rule{ID: "reopen", Ops: []string{OpTransition}, To: []string{"in_progress"}, Who: Subject{Requester: true},
		Where: []Cond{{Column: metadata.ColumnState, Op: CondIn, Values: []string{"resolved"}}}}
}

// A6 test 2, A6-7: AllowsTo needs the where on the before-row, to in the list
// and the who. Nothing else a rule grants counts, and the rule grants nothing
// else.
func TestAllowsTo(t *testing.T) {
	t.Parallel()
	me, other := uuid.New(), uuid.New()
	p := identity.Principal{TenantID: uuid.New(), PrincipalID: me, Kind: identity.PrincipalKindUser}
	row := func(state string, requester *uuid.UUID) Row {
		return Row{ID: uuid.New(), State: state, RequesterID: requester}
	}
	policy := func(rules ...Rule) *Policy { return &Policy{Document: ConvertFormat1(rules)} }
	write := Rule{ID: "w", Ops: []string{OpRead, OpWrite}, Who: Subject{Users: []uuid.UUID{me}}}
	cancelRule := Rule{ID: "cancel", Ops: []string{OpTransition}, To: []string{"cancelled"}, Who: Subject{Requester: true}}
	cases := []struct {
		name string
		pol  *Policy
		row  Row
		to   string
		want string
	}{
		{"the edge", policy(reopenRule()), row("resolved", &me), "in_progress", "reopen"},
		{"to outside the list", policy(reopenRule()), row("resolved", &me), "closed", ""},
		{"an empty to", policy(reopenRule()), row("resolved", &me), "", ""},
		{"where does not hold", policy(reopenRule()), row("closed", &me), "in_progress", ""},
		{"another user's row", policy(reopenRule()), row("resolved", &other), "in_progress", ""},
		{"a row with no requester", policy(reopenRule()), row("resolved", nil), "in_progress", ""},
		{"a write rule is no transition grant", policy(write), row("resolved", &me), "in_progress", ""},
		{"to of another rule", policy(cancelRule, reopenRule()), row("closed", &me), "in_progress", ""},
		{"the second rule", policy(cancelRule, reopenRule()), row("resolved", &me), "in_progress", "reopen"},
		{"no policy", nil, row("resolved", &me), "in_progress", ""},
	}
	for _, c := range cases {
		got, _, ok := AllowsTo(c.pol, p, c.row, c.to)
		if got != c.want || ok != (c.want != "") {
			t.Errorf("%s: AllowsTo = %q, %v; want %q", c.name, got, ok, c.want)
		}
	}
	// A caller with no id is nobody's requester, not even a NULL one's.
	if _, _, ok := AllowsTo(policy(reopenRule()), identity.Principal{TenantID: p.TenantID, Kind: identity.PrincipalKindUser}, row("resolved", nil), "in_progress"); ok {
		t.Error("a principal with no id was granted")
	}
	// The other ops are closed to the rule, and the op without a target is
	// closed to everyone.
	r := row("resolved", &me)
	for _, op := range []string{OpRead, OpWrite, OpInternal, OpTransition} {
		if _, _, ok := Allows(policy(reopenRule()), p, op, r); ok {
			t.Errorf("a transition rule granted Allows(%s)", op)
		}
	}
	if sql, args := CompileOp(policy(reopenRule()), p, OpTransition, "r", 0); sql != "false" || args != nil {
		t.Errorf("CompileOp(transition) = %q %v, want false: it has no SQL form", sql, args)
	}
}

// A6-1: a transition rule may name a region; its under leaf is bound with the
// others, so the rule is not voided.
func TestAllowsToUnder(t *testing.T) {
	t.Parallel()
	pol := &Policy{Document: Document{Format: 2, Policies: []NamedPolicy{
		{Name: "region", Ops: []string{OpTransition}, To: []string{"open"}, When: Node{Under: &Under{Caller: true}}}}}}
	p := identity.Principal{TenantID: uuid.New(), PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}
	if !UnderNeeded(pol, p) {
		t.Error("UnderNeeded does not see the transition rule's under leaf")
	}
	mine, below, outside, unread := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	bound := BindUnder(pol, p, []uuid.UUID{mine}, map[uuid.UUID][]uuid.UUID{below: {below, mine}, outside: {outside}})
	for _, c := range []struct {
		name       string
		pol        *Policy
		unit       uuid.UUID
		ok, voided bool
	}{
		{"inside the region", bound, below, true, false},
		{"outside the region", bound, outside, false, false},
		{"a unit the binding did not read", bound, unread, false, true},
		{"not bound", pol, below, false, true},
	} {
		row := Row{ID: uuid.New(), State: "new", OrgUnitID: &c.unit}
		if _, _, ok := AllowsTo(c.pol, p, row, "open"); ok != c.ok {
			t.Errorf("%s: AllowsTo = %v, want %v", c.name, ok, c.ok)
		}
		if planned := planRow(c.pol, p, OpTransition, row); len(planned) != 1 || (planned[0].err != nil) != c.voided {
			t.Errorf("%s: planned %+v, want voided %v", c.name, planned, c.voided)
		}
	}
	// A not over the leaf would turn an unread unit into a grant if the rule
	// were not voided.
	not := &Policy{Document: Document{Format: 2, Policies: []NamedPolicy{
		{Name: "elsewhere", Ops: []string{OpTransition}, To: []string{"open"}, When: Node{Not: &Node{Under: &Under{Caller: true}}}}}}}
	not = BindUnder(not, p, []uuid.UUID{mine}, map[uuid.UUID][]uuid.UUID{outside: {outside}})
	for unit, want := range map[uuid.UUID]bool{outside: true, unread: false} {
		if _, _, ok := AllowsTo(not, p, Row{ID: uuid.New(), State: "new", OrgUnitID: &unit}, "open"); ok != want {
			t.Errorf("not under, unit read %v: AllowsTo = %v", want, ok)
		}
	}
}

// A6-3, test 1: a malformed rule that reached storage grants nothing for any
// op, through any entry point, and leaves the other policies as they were,
// one that shares its condition included.
func TestMalformedTransitionRulesAreVoided(t *testing.T) {
	t.Parallel()
	me := uuid.New()
	p := identity.Principal{TenantID: uuid.New(), PrincipalID: me, Kind: identity.PrincipalKindUser}
	row := Row{ID: uuid.New(), State: "resolved", RequesterID: &me}
	mine := Node{Cmp: &Cond{Column: metadata.ColumnRequesterID, Op: CondEq, Caller: CallerSelf}}
	many := slices.Repeat([]string{"in_progress"}, MaxPolicyLeaves)
	for name, bad := range map[string]NamedPolicy{
		"to with read":          {Ops: []string{OpRead}, To: []string{"in_progress"}},
		"to with write":         {Ops: []string{OpWrite}, To: []string{"in_progress"}},
		"transition and read":   {Ops: []string{OpTransition, OpRead}, To: []string{"in_progress"}},
		"transition without to": {Ops: []string{OpTransition}},
		"transition, empty to":  {Ops: []string{OpTransition}, To: []string{}},
		"more to than the caps": {Ops: []string{OpTransition}, To: many},
	} {
		bad.Name, bad.When = "bad", Node{Ref: "mine"}
		doc := Document{Format: 2, Conditions: []Condition{{Name: "mine", Expr: mine}}, Policies: []NamedPolicy{bad}}
		pol := &Policy{Document: doc}
		for _, op := range []string{OpRead, OpWrite, OpInternal, OpTransition} {
			if _, _, ok := Allows(pol, p, op, row); ok {
				t.Errorf("%s: Allows(%s) granted", name, op)
			}
		}
		if _, _, ok := AllowsTo(pol, p, row, "in_progress"); ok {
			t.Errorf("%s: AllowsTo granted", name)
		}
		if sql, _ := CompileRead(pol, p, "r", 0); sql != "false" {
			t.Errorf("%s: CompileRead = %q, want false", name, sql)
		}
		for _, op := range []string{OpRead, OpWrite} {
			doc.Policies = []NamedPolicy{bad, {Name: "good", Ops: []string{op}, When: Node{Ref: "mine"}}}
			if got, _, ok := Allows(&Policy{Document: doc}, p, op, row); !ok || got != "good" {
				t.Errorf("%s: the valid %s policy beside it = %q, %v", name, op, got, ok)
			}
		}
	}
}

// A6 test 3: plan for read, write and internal is the same with or without
// transition rules, wherever in the document they are.
func TestPlanOfOtherOpsIgnoresTransitionRules(t *testing.T) {
	t.Parallel()
	me, group := uuid.New(), uuid.New()
	p := identity.Principal{TenantID: uuid.New(), PrincipalID: me, Kind: identity.PrincipalKindUser, Groups: []uuid.UUID{group}}
	rules := []Rule{
		{ID: "a", Ops: []string{OpRead, OpWrite}, Who: Subject{Groups: []uuid.UUID{group}}, Where: []Cond{{Column: metadata.ColumnState, Op: CondIn, Values: []string{"new"}}}},
		{ID: "b", Ops: []string{OpRead, OpInternal}, Who: Subject{Requester: true, Shared: true}},
	}
	with := []Rule{reopenRule()}
	for i, r := range rules {
		extra := reopenRule()
		extra.ID = fmt.Sprintf("reopen_%d", i)
		with = append(with, r, extra)
	}
	for _, op := range []string{OpRead, OpWrite, OpInternal} {
		got := plan(&Policy{Document: ConvertFormat1(with)}, p, op)
		want := plan(&Policy{Document: ConvertFormat1(rules)}, p, op)
		if len(want) == 0 || !reflect.DeepEqual(got, want) {
			t.Errorf("plan(%s) with transition rules = %+v, want %+v", op, got, want)
		}
	}
}

// A6-3: a to entry outside the published state model, at its pointer in the
// submitted body.
func TestCheckTargets(t *testing.T) {
	t.Parallel()
	for body, at := range map[string]string{
		`{"rules": [{"id": "reopen", "ops": ["transition"], "to": ["new", "gone"], "who": {"requester": true}}]}`:                                              "/rules/0/to/1",
		`{"rules": {"format": 2, "conditions": [], "policies": [{"name": "reopen", "ops": ["transition"], "to": ["new", "gone"], "when": {"shared": true}}]}}`: "/rules/policies/0/to/1",
	} {
		prep, problems := Prepare([]byte(body), DefaultMaxDocumentBytes)
		if len(problems) > 0 {
			t.Fatalf("%s: %v", body, problems)
		}
		if got, want := prep.CheckTargets([]string{"new"}), []Problem{{at, RuleUnknownState}}; !slices.Equal(got, want) {
			t.Errorf("CheckTargets = %v, want %v", got, want)
		}
		if got := prep.CheckTargets([]string{"new", "gone"}); len(got) != 0 {
			t.Errorf("CheckTargets with both states = %v", got)
		}
	}
}
