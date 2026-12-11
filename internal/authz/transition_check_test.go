package authz_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
)

// transitionBody is a publish body of each format holding one rule with the
// given ops and to members (to is left out when empty).
func transitionBody(format int, ops, to string) (body, rule string) {
	if to != "" {
		to = `"to": ` + to + `, `
	}
	if format == 1 {
		return `{"rules": [{"id": "reopen", "ops": ` + ops + `, ` + to + `"who": {"requester": true},
			"where": [{"column": "state", "op": "in", "values": ["resolved"]}]}]}`, "/rules/0"
	}
	return `{"rules": {"format": 2, "conditions": [], "policies": [{"name": "reopen", "ops": ` + ops + `, ` + to + `"when":
		{"cmp": {"column": "requester_id", "op": "eq", "caller": "self"}}}]}}`, "/rules/policies/0"
}

// ADR-010-A6 A6-3, test 1: the publish check accepts a transition rule and
// refuses each malformed shape, at its pointer, in both formats.
func TestPublishCheckOfTransitionRules(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, ops, to, at, code string }{
		{"a transition rule", `["transition"]`, `["in_progress", "cancelled"]`, "", ""},
		{"to with read", `["read"]`, `["in_progress"]`, "/to", "value"},
		{"an empty to with read", `["read"]`, `[]`, "/to", "value"},
		{"transition beside write", `["transition", "write"]`, `["in_progress"]`, "/ops", "value"},
		{"transition without to", `["transition"]`, ``, "/to", "required"},
		{"transition with an empty to", `["transition"]`, `[]`, "/to", "empty"},
		{"to that is null", `["transition"]`, `null`, "/to", "type"},
		{"to that is a string", `["transition"]`, `"in_progress"`, "/to", "type"},
		{"a to entry that is a number", `["transition"]`, `["in_progress", 1]`, "/to/1", "type"},
	}
	for _, c := range cases {
		for _, format := range []int{1, 2} {
			body, rule := transitionBody(format, c.ops, c.to)
			prep, got := authz.Prepare([]byte(body), authz.DefaultMaxDocumentBytes)
			var want []authz.Problem
			if c.code != "" {
				want = []authz.Problem{{Pointer: rule + c.at, Rule: c.code}}
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s, format %d: problems %v, want %v", c.name, format, got, want)
			}
			if c.code == "" && (prep == nil || !strings.Contains(string(prep.Rules), `"to": ["in_progress", "cancelled"]`)) {
				t.Errorf("%s, format %d: the stored text does not hold to", c.name, format)
			}
		}
	}
}

// A6-3: to entries count towards the leaf caps of ADR-010-A1.
func TestTransitionTargetsCountAsLeaves(t *testing.T) {
	t.Parallel()
	body := func(n int) string {
		// One leaf in the condition, n in to.
		b, _ := transitionBody(2, `["transition"]`, `[`+strings.TrimSuffix(strings.Repeat(`"s",`, n), ",")+`]`)
		return b
	}
	if _, got := authz.Prepare([]byte(body(authz.MaxPolicyLeaves-1)), authz.DefaultMaxDocumentBytes); len(got) != 0 {
		t.Errorf("%d leaves: %v", authz.MaxPolicyLeaves, got)
	}
	_, got := authz.Prepare([]byte(body(authz.MaxPolicyLeaves)), authz.DefaultMaxDocumentBytes)
	for _, want := range []authz.Problem{
		{Pointer: "/rules/policies/0/when", Rule: authz.RulePolicyLeavesExceeded},
		{Pointer: "/rules/policies", Rule: authz.RuleDocLeavesExceeded},
	} {
		if !slices.Contains(got, want) {
			t.Errorf("%d leaves: %v, want %v", authz.MaxPolicyLeaves+1, got, want)
		}
	}
}
