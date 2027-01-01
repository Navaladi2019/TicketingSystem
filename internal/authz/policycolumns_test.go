package authz_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
)

func TestPolicyColumns(t *testing.T) {
	cmp := func(column string) authz.Node { return authz.Node{Cmp: &authz.Cond{Column: column, Op: "eq"}} }
	ref := func(name string) authz.Node { return authz.Node{Ref: name} }
	not := func(n authz.Node) authz.Node { return authz.Node{Not: &n} }
	pol := &authz.Policy{Document: authz.Document{
		Conditions: []authz.Condition{
			{Name: "open", Expr: cmp("state")},
			{Name: "nested", Expr: authz.Node{All: []authz.Node{ref("open"), not(cmp("assignee_id"))}}},
			{Name: "loop", Expr: ref("loop_back")},
			{Name: "loop_back", Expr: ref("loop")},
		},
		Policies: []authz.NamedPolicy{
			{Name: "nothing", When: authz.Node{Any: []authz.Node{{MemberOf: &authz.MemberOf{Users: []uuid.UUID{uuid.New()}}}, {Shared: true}}}},
			{Name: "through_refs", When: authz.Node{Any: []authz.Node{ref("nested"), ref("open"), cmp("requester_id")}}},
			{Name: "under", When: authz.Node{Under: &authz.Under{Caller: true}}},
			{Name: "ghost_ref", When: authz.Node{Any: []authz.Node{cmp("state"), ref("ghost")}}},
			{Name: "cycle", When: ref("loop")},
			{Name: "empty_node", When: authz.Node{}},
		},
	}}
	for _, tc := range []struct {
		policy string
		want   []string
		ok     bool
	}{
		{"nothing", nil, true},
		{"through_refs", []string{"assignee_id", "requester_id", "state"}, true},
		{"under", []string{"org_unit_id"}, true},
		{"ghost_ref", nil, false},
		{"cycle", nil, false},
		{"empty_node", nil, false},
		{"no_such_policy", nil, false},
	} {
		t.Run(tc.policy, func(t *testing.T) {
			got, ok := authz.PolicyColumns(pol, tc.policy)
			if ok != tc.ok || !slices.Equal(got, tc.want) {
				t.Errorf("PolicyColumns = %v, %v, want %v, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
	if _, ok := authz.PolicyColumns(nil, "nothing"); ok {
		t.Error("PolicyColumns of no policy is known")
	}
}
