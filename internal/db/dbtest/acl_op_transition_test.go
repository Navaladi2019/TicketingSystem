//go:build integration

package dbtest

import (
	"fmt"
	"strings"
	"testing"
)

// TICK-1404 (ADR-010-A6 A6-3): acl_versions_rules_check accepts a transition
// rule with its to in format 1, and refuses every malformed pair. The format-2
// side is in the shared fixtures (TestTICK940Format2Fixtures).
func TestTick1404ACLOpTransition(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedACL(t, super, tenantA)
	app := asRole(t, "nava_app")

	version := 1
	insert := func(rules string) error {
		version++
		_, err := execIn(app, tenantA, insertACLShape, tenantA, version, rules, `[]`)
		return err
	}
	rule := func(members string) string { return `[{"id": "r", ` + members + `, "who": {"requester": true}}]` }
	if err := insert(rule(`"ops": ["transition"], "to": ["in_progress"]`)); err != nil {
		t.Errorf("format 1 with transition: %v", err)
	}
	for _, bad := range []string{
		`"ops": ["read"], "to": ["in_progress"]`,
		`"ops": ["read"], "to": []`,
		`"ops": ["transition"]`,
		`"ops": ["transition"], "to": []`,
		`"ops": ["transition"], "to": null`,
		`"ops": ["transition"], "to": "in_progress"`,
		`"ops": ["transition"], "to": [1]`,
		`"ops": ["transition"], "to": [["in_progress"]]`,
		`"ops": ["transition"], "to": [[]]`,
		`"ops": ["transition", "read"], "to": ["in_progress"]`,
		`"ops": ["transitions"], "to": ["in_progress"]`,
	} {
		err := insert(rule(bad))
		if code, con := pgErrDetail(err); code != "23514" || con != "acl_versions_rules_check" {
			t.Errorf("format 1 %s: err = %v (constraint %q), want 23514 on acl_versions_rules_check", bad, err, con)
		}
	}
	// The to entries count towards the 128 leaves of a policy: one leaf in
	// the condition leaves room for 127.
	doc := func(n int) string {
		return fmt.Sprintf(`{"format": 2, "conditions": [], "policies": [{"name": "p", "ops": ["transition"], "to": [%s], "when": {"shared": true}}]}`,
			strings.TrimSuffix(strings.Repeat(`"s",`, n), ","))
	}
	if err := insert(doc(127)); err != nil {
		t.Errorf("128 leaves: %v", err)
	}
	if pe := refusal(t, "129 leaves", insert(doc(128))); pe != nil {
		if d := detailOf(t, "129 leaves", pe); d.Code != "policy_leaves_exceeded" || d.Pointer != "/policies/0/when" {
			t.Errorf("129 leaves: DETAIL %+v", d)
		}
	}
}
