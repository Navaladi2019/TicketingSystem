//go:build integration

package dbtest

import (
	"strings"
	"testing"
)

// TICK-1684, Security: nava_app now holds INSERT and UPDATE on principals, so an
// upsert is a way to a row that a plain UPDATE does not reach. It must not take
// over a member of staff, and no upsert may reach tenant B.
func TestTICK1684UpsertReachesNoForeignRow(t *testing.T) {
	super, app := appFixture(t)
	exec(t, super, insertOutside, tenantA, outsideA)
	state := func() string {
		return queryString(t, super, `SELECT (SELECT string_agg(p::text, E'\n' ORDER BY tenant_id, id) FROM principals p)
			|| (SELECT string_agg(i::text, E'\n' ORDER BY tenant_id, id) FROM app_installation i)
			|| (SELECT string_agg(k::text, E'\n' ORDER BY tenant_id, id) FROM scoped_token k)`)
	}
	before := state()
	const account = insertAppAccount + ` ON CONFLICT (tenant_id, id) DO UPDATE SET enabled = false, email = 'x@evil.test', deleted_at = now()`
	for _, c := range []struct {
		what, sql string
		args      []any
	}{
		{"a member of staff", account, []any{tenantA, tenantA}},
		{"tenant B's member of staff", account, []any{tenantB, tenantB}},
		{"tenant B's app account", account, []any{tenantB, appB}},
		{"tenant B's installation", insertInstallation + ` ON CONFLICT (tenant_id, id) DO UPDATE SET state = 'disabled'`,
			[]any{tenantB, appB, appB, "app", "numbers", nil, numberApp}},
		{"tenant B's key", insertKey + ` ON CONFLICT (tenant_id, token_hash) DO UPDATE SET revoked_at = now()`, []any{tenantB, appB, appB, "key"}},
	} {
		_, err := execIn(app, tenantA, c.sql, c.args...)
		wantSQLState(t, "upsert on "+c.what, err, "42501")
		if err != nil && !strings.Contains(err.Error(), "row-level security") {
			t.Errorf("upsert on %s: %v, want the policy's refusal", c.what, err)
		}
	}
	if got := state(); got != before {
		t.Errorf("rows changed:\n before %s\n after  %s", before, got)
	}
}

// An app or an agent stays unnameable however deep the id sits, and tenant A
// gets the same answer for its own app, tenant B's app and an unknown id, so
// the refusal says nothing about which ids exist.
func TestTICK1684AccessRuleRefusalIsNoOracle(t *testing.T) {
	migratedPlatform(t)
	super, app := superNava(t), asRole(t, "nava_app")
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedACL(t, super, tenantA)
	seedIdentity(t, super, tenantB)
	install(t, app, tenantA, agentA, "agent", nil, "triage", agentScope)
	install(t, app, tenantB, agentB, "agent", nil, "triage", agentScope)
	version, want := 10, ""
	for _, id := range []string{"00000000-0000-4000-8000-0000000016ff", agentB, agentA} {
		version++
		rule := doc2(nil, []any{policy("p", map[string]any{"not": map[string]any{"all": []any{
			map[string]any{"member_of": map[string]any{"users": []string{id}}}}}})})
		_, err := execIn(app, tenantA, insertACLShape, tenantA, version, rule, `[]`)
		pe := refusal(t, "a rule that names "+id, err)
		if pe == nil {
			continue
		}
		got := strings.Join([]string{pe.Code, pe.Message, pe.Detail}, "|")
		if strings.Contains(got, id) {
			t.Errorf("the refusal repeats the id: %s", got)
		}
		if want == "" {
			want = got
		} else if got != want {
			t.Errorf("naming %s: %s, want the unknown id's answer %s", id, got, want)
		}
	}
	if want == "" || !strings.Contains(want, "foreign_id") {
		t.Errorf("answer for an unknown id = %q, want foreign_id", want)
	}
}
