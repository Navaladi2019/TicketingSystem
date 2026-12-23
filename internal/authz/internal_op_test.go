package authz_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// S12 D-3-22 (TICK-902, folding TICK-903): the op internal grants reading and
// adding work notes. A rule granting it allows OpInternal and nothing else; a
// policy that does not name it denies it; a rule whose only op is unknown,
// such as "internals", matches nothing (validation refuses publishing it). CompileOp agrees with Allows on "no rule can
// match".
func TestInternalOp(t *testing.T) {
	t.Parallel()
	row := authz.Row{ID: uuid.New(), State: "open", RequesterID: new(caller())}
	only := func(ops ...string) *authz.Policy {
		return pol(authz.Rule{ID: "r", Ops: ops, Who: everyone()})
	}
	requester := pol(
		authz.Rule{ID: "req", Ops: []string{authz.OpRead}, Who: authz.Subject{Requester: true}},
		authz.Rule{ID: "req-new", Ops: []string{authz.OpRead, authz.OpWrite}, Who: authz.Subject{Requester: true}},
	)
	cases := []struct {
		name string
		pol  *authz.Policy
		want map[string]bool
	}{
		{"internal only", only(authz.OpInternal), map[string]bool{authz.OpInternal: true}},
		{"read and internal", only(authz.OpRead, authz.OpInternal), map[string]bool{authz.OpRead: true, authz.OpInternal: true}},
		{"read and write", only(authz.OpRead, authz.OpWrite), map[string]bool{authz.OpRead: true, authz.OpWrite: true}},
		{"requester rules only", requester, map[string]bool{authz.OpRead: true, authz.OpWrite: true}},
		{"internals", only("internals"), map[string]bool{}},
		{"Internal", only("Internal"), map[string]bool{}},
	}
	for _, c := range cases {
		for _, op := range []string{authz.OpRead, authz.OpWrite, authz.OpInternal} {
			_, _, got := authz.Allows(c.pol, me(), op, row)
			if got != c.want[op] {
				t.Errorf("%s: Allows(%s) = %v, want %v", c.name, op, got, c.want[op])
			}
			sql, _ := authz.CompileOp(c.pol, me(), op, "r", 0)
			if (sql == "false") == c.want[op] {
				t.Errorf("%s: CompileOp(%s) = %q, want false exactly when Allows denies", c.name, op, sql)
			}
		}
	}
	// A caller the internal rule does not name is denied.
	stranger := identity.Principal{TenantID: tenant(), PrincipalID: other(), Kind: identity.PrincipalKindUser}
	if _, _, ok := authz.Allows(only(authz.OpInternal), stranger, authz.OpInternal, row); ok {
		t.Error("Allows(internal) for a principal the rule does not name = true")
	}
	if sql, _ := authz.CompileOp(only(authz.OpInternal), me(), "nonsense", "r", 0); sql != "false" {
		t.Errorf("CompileOp of an unknown op = %q, want false", sql)
	}
	if sql, _ := authz.CompileRead(only(authz.OpInternal), me(), "r", 0); sql != "false" {
		t.Errorf("CompileRead of an internal-only policy = %q, want false", sql)
	}
}

func TestValidOp(t *testing.T) {
	t.Parallel()
	for _, op := range []string{authz.OpRead, authz.OpWrite, authz.OpInternal, authz.OpTransition} {
		if !authz.ValidOp(op) {
			t.Errorf("ValidOp(%q) = false", op)
		}
	}
	for _, op := range []string{"", "internals", "Internal", "READ", "admin", "transitions", "transition:new"} {
		if authz.ValidOp(op) {
			t.Errorf("ValidOp(%q) = true", op)
		}
	}
}

// Policy validation accepts internal in a format-1 rule's ops and in a
// format-2 policy's ops, and still refuses an unknown op.
func TestInternalOpValidation(t *testing.T) {
	t.Parallel()
	ok1 := `{"rules": [{"id": "desk", "ops": ["read", "internal"], "who": {"requester": true}}]}`
	if _, _, _, problems := authz.ParsePolicy([]byte(ok1)); len(problems) != 0 {
		t.Errorf("format 1 with internal: problems %v", problems)
	}
	bad1 := `{"rules": [{"id": "desk", "ops": ["read", "internals"], "who": {"requester": true}}]}`
	if _, _, _, problems := authz.ParsePolicy([]byte(bad1)); !slices.Contains(problems, authz.Problem{Pointer: "/rules/0/ops/1", Rule: authz.RuleValue}) {
		t.Errorf("format 1 with internals: problems %v, want value at /rules/0/ops/1", problems)
	}
	ok2 := `{"rules": {"format": 2, "conditions": [], "policies": [{"name": "desk", "ops": ["internal"], "when": {"shared": true}}]}, "masks": []}`
	if _, problems := authz.Prepare([]byte(ok2), 1<<20); len(problems) != 0 {
		t.Errorf("format 2 with internal: problems %v", problems)
	}
	bad2 := `{"rules": {"format": 2, "conditions": [], "policies": [{"name": "desk", "ops": ["internals"], "when": {"shared": true}}]}, "masks": []}`
	if _, problems := authz.Prepare([]byte(bad2), 1<<20); !slices.Contains(problems, authz.Problem{Pointer: "/rules/policies/0/ops/0", Rule: authz.RuleValue}) {
		t.Errorf("format 2 with internals: problems %v, want value at /rules/policies/0/ops/0", problems)
	}
}

// The explainer reports internal with the same Allows a comment read uses.
func TestExplainReportsInternal(t *testing.T) {
	t.Parallel()
	row := authz.Row{ID: uuid.New(), State: "open"}
	desk := pol(authz.Rule{ID: "desk", Ops: []string{authz.OpRead, authz.OpInternal}, Who: everyone()})
	if ex := authz.Explain(desk, me(), me(), row); !ex.Allow || !ex.Internal {
		t.Errorf("Explain(desk) = allow %v, internal %v; want true, true", ex.Allow, ex.Internal)
	}
	readOnly := pol(authz.Rule{ID: "read", Ops: []string{authz.OpRead}, Who: everyone()})
	if ex := authz.Explain(readOnly, me(), me(), row); !ex.Allow || ex.Internal {
		t.Errorf("Explain(read only) = allow %v, internal %v; want true, false", ex.Allow, ex.Internal)
	}
}
