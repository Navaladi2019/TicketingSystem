package catalog

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// The two membership inserts that refuse an outside user.
//
//nolint:gochecknoglobals // read-only, set once
var membersInserts = []string{
	"public.group_members.group_members_insert",
	"public.org_unit_members.org_unit_members_insert",
}

// TICK-1534 (ADR-017 D3, ADR-017-E2 E2-1): the portal's cross-tenant policies
// and TICK-1639's login state are these nine, and no other listed policy admits nava_portal.
func TestPortalPoliciesAllowListed(t *testing.T) {
	t.Parallel()
	day, expired := "(created_at < (now() - '24:00:00'::interval))", "(expires_at < now())"
	want := map[string]Policy{
		"public.portal_address.portal_address_lookup":                   {"SELECT", "nava_portal", "(retired_at IS NULL)", ""},
		"public.external_challenge.external_challenge_purge":            {"DELETE", "nava_purge", day, ""},
		"public.external_challenge.external_challenge_purge_select":     {"SELECT", "nava_purge", day, ""},
		"public.external_bot_proof.external_bot_proof_purge":            {"DELETE", "nava_purge", expired, ""},
		"public.external_bot_proof.external_bot_proof_purge_select":     {"SELECT", "nava_purge", expired, ""},
		"public.external_session.external_session_purge":                {"DELETE", "nava_purge", expired, ""},
		"public.external_session.external_session_purge_select":         {"SELECT", "nava_purge", expired, ""},
		"public.external_login_state.external_login_state_purge":        {"DELETE", "nava_purge", expired, ""},
		"public.external_login_state.external_login_state_purge_select": {"SELECT", "nava_purge", expired, ""},
	}
	allow := AllowList()
	for key, p := range want {
		if allow[key] != p {
			t.Errorf("%s = %+v, want %+v", key, allow[key], p)
		}
	}
	for key, p := range allow {
		_, listed := want[key]
		if !listed && (strings.Contains(p.Roles, "nava_portal") || strings.HasPrefix(key, "public.external_") || strings.HasPrefix(key, "public.portal_")) {
			t.Errorf("%s = %+v is allow-listed and not expected", key, p)
		}
	}
}

// The three policies on principals name outside users only, and are due once
// the portal tables exist.
func TestPortalPoliciesPinned(t *testing.T) {
	t.Parallel()
	external := "(" + TenantPred("tenant_id") + " AND (kind = 'external'::text))"
	pinned := PinnedTenantPolicies()
	for key, p := range map[string]Policy{
		"public.principals.principals_external_select": {"SELECT", "nava_portal", external, ""},
		"public.principals.principals_external_insert": {"INSERT", "nava_portal", "", external},
		"public.principals.principals_external_update": {"UPDATE", "nava_app", external, external},
	} {
		if pinned[key] != p {
			t.Errorf("%s = %+v, want %+v", key, pinned[key], p)
		}
		if pinnedRequires[key] != "public.external_identity" {
			t.Errorf("%s is due with %q, want public.external_identity", key, pinnedRequires[key])
		}
	}
	for _, key := range membersInserts {
		if p := pinned[key]; p.Cmd != "INSERT" || p.Roles != "nava_groupsync" || p.Qual != "" || !strings.Contains(p.Check, "<> 'external'::text") {
			t.Errorf("%s = %+v, want group sync's insert, refusing external principals", key, p)
		}
	}
}

// TICK-1639 (ADR-017-E2 E2-2): nava_onboard writes and reads back the audit
// entries of a company sign-in, whatever the tenant's state, and no others.
func TestConnectionAuditPoliciesPinned(t *testing.T) {
	t.Parallel()
	own := "(" + TenantPred("tenant_id") + " AND (subject_type = 'external_connection'::text))"
	for key, p := range map[string]Policy{
		"public.audit_log.audit_log_connection_onboard_insert": {"INSERT", "nava_onboard", "", own},
		"public.audit_log.audit_log_connection_onboard_select": {"SELECT", "nava_onboard", own, ""},
	} {
		if got := PinnedTenantPolicies()[key]; got != p {
			t.Errorf("%s = %+v, want %+v", key, got, p)
		}
		if pinnedRequires[key] != "public.external_connection" {
			t.Errorf("%s is due with %q, want public.external_connection", key, pinnedRequires[key])
		}
	}
}

// Each membership insert keeps its older, plain tenant form only while the
// portal tables are absent; any other form is drift at any time.
func TestMembershipInsertsAreDueWithThePortalTables(t *testing.T) {
	t.Parallel()
	for _, key := range membersInserts {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			testInsertDueWithPortal(t, key)
		})
	}
}

func testInsertDueWithPortal(t *testing.T, key string) {
	t.Helper()
	pinned := PinnedTenantPolicies()[key]
	name := key[strings.LastIndex(key, ".")+1:]
	older := Policy{Cmd: "INSERT", Roles: "nava_groupsync", Check: TenantPred("tenant_id")}
	open := Policy{Cmd: "INSERT", Roles: "nava_groupsync", Check: "true"}
	identity := policyRow("public.external_identity.external_identity_select",
		Policy{Cmd: "SELECT", Qual: TenantPred("tenant_id")}, "nava_app")
	for _, c := range []struct {
		name   string
		policy Policy
		portal bool
		bad    bool
	}{
		{"older form before the portal", older, false, false},
		{"older form with the portal", older, true, true},
		{"new form with the portal", pinned, true, false},
		{"no tenant test before the portal", open, false, true},
		{"no tenant test with the portal", open, true, true},
	} {
		rows := [][]any{policyRow(key, c.policy, "nava_groupsync")}
		if c.portal {
			rows = append(rows, identity)
		}
		q := newFakeQ(fault{})
		q.rows = map[string][][]any{"pg_catalog.pg_policies": rows}
		problems, _, err := PolicyProblems(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		if got := slices.ContainsFunc(problems, func(p string) bool { return strings.HasPrefix(p, name+" = ") }); got != c.bad {
			t.Errorf("%s: reported %v, want %v: %q", c.name, got, c.bad, problems)
		}
	}
}

// TICK-1836 (ADR-017-E5 E5-3): at a company sign-in nava_portal updates the
// address of that sign-in's people only, never staff, guests or people who
// sign in with a code. Both policies are due with the column grant they serve:
// their migration creates no table or function to look for.
func TestAddressUpdatePoliciesPinned(t *testing.T) {
	t.Parallel()
	identity := "(" + TenantPred("tenant_id") + " AND (method = 'oidc'::text))"
	principal := "(" + TenantPred("tenant_id") + " AND (kind = 'external'::text) AND (EXISTS ( SELECT 1\n" +
		"   FROM external_identity i\n" +
		"  WHERE ((i.tenant_id = principals.tenant_id) AND (i.principal_id = principals.id) AND (i.method = 'oidc'::text)))))"
	for key, want := range map[string]Policy{
		"public.external_identity.external_identity_address_update": {"UPDATE", "nava_portal", identity, identity},
		"public.principals.principals_external_address_update":      {"UPDATE", "nava_portal", principal, principal},
	} {
		if got := PinnedTenantPolicies()[key]; got != want {
			t.Errorf("%s = %+v, want %+v", key, got, want)
		}
		for _, c := range []struct {
			name    string
			granted [][]any
			due     bool
		}{
			{"with the grant", [][]any{{true}}, true},
			{"without the grant", [][]any{{false}}, false},
			{"with no answer", nil, true},
		} {
			q := newFakeQ(fault{})
			q.rows = map[string][][]any{
				"pg_catalog.pg_policies": {policyRow("public.external_identity.external_identity_select",
					Policy{Cmd: "SELECT", Qual: TenantPred("tenant_id")}, "nava_app")},
				"has_column_privilege": c.granted,
			}
			problems, _, err := PolicyProblems(context.Background(), q)
			if err != nil {
				t.Fatal(err)
			}
			if got := slices.Contains(problems, key+" is missing"); got != c.due {
				t.Errorf("%s %s: reported missing = %v, want %v", key, c.name, got, c.due)
			}
		}
	}
}
