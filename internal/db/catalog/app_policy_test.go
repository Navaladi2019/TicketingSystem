package catalog

import (
	"context"
	"slices"
	"strings"
	"testing"
)

const (
	akDue = "conname = 'principals_kind_check'"

	// Deparsed principals_kind_check after and before 20261231200200.
	kindCheckApp    = "CHECK ((kind = ANY (ARRAY['user'::text, 'integration'::text, 'external'::text, 'app'::text])))"
	kindCheckBefore = "CHECK ((kind = ANY (ARRAY['user'::text, 'integration'::text, 'external'::text])))"
)

// staffForms are the five policies TICK-1684 narrowed (the CTO's list), each
// with its predicate for a given test of the principal's kind.
func staffForms(kindTest string) map[string]Policy {
	own := "(" + TenantPred("tenant_id") + " AND (" + kindTest + "))"
	member := func(table string) string {
		return "(" + TenantPred("tenant_id") + " AND (EXISTS ( SELECT 1\n   FROM principals p\n  WHERE ((p.tenant_id = " + table +
			".tenant_id) AND (p.id = " + table + ".principal_id) AND (p." + kindTest + ")))))"
	}
	return map[string]Policy{
		"public.principals.principals_groupsync_select":   {"SELECT", "nava_groupsync", own, ""},
		"public.principals.principals_insert":             {"INSERT", "nava_groupsync", "", own},
		"public.principals.principals_update":             {"UPDATE", "nava_groupsync", own, own},
		"public.group_members.group_members_insert":       {"INSERT", "nava_groupsync", "", member("group_members")},
		"public.org_unit_members.org_unit_members_insert": {"INSERT", "nava_groupsync", "", member("org_unit_members")},
	}
}

const (
	staffOnly   = "kind = ANY (ARRAY['user'::text, 'integration'::text])"
	notExternal = "kind <> 'external'::text"
)

// TICK-1684 (ADR-025): group sync reaches staff and integrations only, and
// nava_app creates and changes accounts of kind app only.
func TestAppPoliciesPinned(t *testing.T) {
	t.Parallel()
	app := "(" + TenantPred("tenant_id") + " AND (kind = 'app'::text))"
	want := staffForms(staffOnly)
	want["public.principals.principals_app_insert"] = Policy{"INSERT", "nava_app", "", app}
	want["public.principals.principals_app_update"] = Policy{"UPDATE", "nava_app", app, app}
	for key, p := range want {
		if got := PinnedTenantPolicies()[key]; got != p {
			t.Errorf("%s = %+v, want %+v", key, got, p)
		}
	}
	for key := range AllowList() {
		if strings.HasPrefix(key, "public.app_installation.") || strings.HasPrefix(key, "public.scoped_token.") {
			t.Errorf("%s reads across tenants; the purge of keys comes with TICK-1686", key)
		}
	}
}

// Each of the five passes in its older form only while principals_kind_check
// exists and has no 'app'; a dropped constraint keeps the new form due.
func TestStaffPoliciesAreDueWithKindApp(t *testing.T) {
	t.Parallel()
	portal := policyRow("public.external_identity.external_identity_select", Policy{Cmd: "SELECT", Qual: TenantPred("tenant_id")}, "nava_app")
	older, newer := staffForms(notExternal), staffForms(staffOnly)
	for key := range newer {
		name := key[strings.LastIndex(key, ".")+1:]
		for _, c := range []struct {
			name   string
			policy Policy
			check  [][]any
			bad    bool
		}{
			{"older form before", older[key], [][]any{{kindCheckBefore}}, false},
			{"older form after", older[key], [][]any{{kindCheckApp}}, true},
			{"older form with no constraint", older[key], nil, true},
			{"new form after", newer[key], [][]any{{kindCheckApp}}, false},
			{"new form before", newer[key], [][]any{{kindCheckBefore}}, true},
		} {
			q := newFakeQ(fault{})
			q.rows = map[string][][]any{"pg_catalog.pg_policies": {policyRow(key, c.policy, "nava_groupsync"), portal}, akDue: c.check}
			problems, _, err := PolicyProblems(context.Background(), q)
			if err != nil {
				t.Fatal(err)
			}
			if got := slices.ContainsFunc(problems, func(p string) bool { return strings.HasPrefix(p, name+" = ") }); got != c.bad {
				t.Errorf("%s, %s: reported %v, want %v: %q", name, c.name, got, c.bad, problems)
			}
		}
	}
}
