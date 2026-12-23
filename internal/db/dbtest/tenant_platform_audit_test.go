//go:build integration

package dbtest

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
)

// TICK-1270 (S33 T-A3-4; ADR-004-A3 A3-10, A3-11, A3-14, A3-15): the tenant
// lifecycle triggers, the onboarding steps' entries, and CI-A3 rules (i), (ii).

// tenantChecksMigration attaches the tenant lifecycle triggers (TICK-1270).
const tenantChecksMigration = "20261205120000_tenant_platform_audit_commit_checks.sql"

// wantTenantMissing checks err is the platform commit check's 23514 at COMMIT.
func wantTenantMissing(t *testing.T, what string, err error) {
	t.Helper()
	code, _ := pgErrDetail(err)
	if code != "23514" || err == nil || !strings.Contains(err.Error(), "platform_audit_missing") {
		t.Errorf("%s: err = %v, want 23514 platform_audit_missing", what, err)
	}
}

// PA-4 (B): the tenant triggers, one statement at a time, with no entry.
func TestTick1270PA4TenantCommitChecks(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	id := uuid.NewString()

	// platform-entry: refused (23514)
	_, err := execIn(super, "", "INSERT INTO tenants (id, state) VALUES ($1, 'provisioning')", id)
	wantTenantMissing(t, "tenants INSERT with no entry", err)
	execTenant(t, super, platformtest.Create, id, "INSERT INTO tenants (id, state) VALUES ($1, 'provisioning')", id)

	// A same-state update is refused before any commit check (ADR-016 D3,
	// which replaces PA-4 (B)'s "SET state = state with no entry commits").
	// platform-entry: refused (42501)
	_, err = execIn(super, "", "UPDATE tenants SET state = state WHERE id = $1", id)
	wantSQLState(t, "SET state = state with no entry", err, "42501")
	// platform-entry: refused (23514)
	_, err = execIn(super, "", "UPDATE tenants SET state = 'active' WHERE id = $1", id)
	wantTenantMissing(t, "a real state change with no entry", err)

	// nava_app's time_zone update is not a lifecycle change (mirror_exempt).
	app := asRole(t, "nava_app")
	if n, err := execIn(app, id, "UPDATE tenants SET time_zone = 'Europe/Paris' WHERE id = $1", id); err != nil || n != 1 {
		t.Errorf("nava_app time_zone update: %d rows, %v; want 1, nil", n, err)
	}

	for _, w := range []string{
		// platform-entry: refused (23514)
		"INSERT INTO tenant_identity_binding (tenant_id, issuer, org_id) VALUES ($1, 'https://kc/realms/nava', 'org-x')",
		// platform-entry: refused (23514)
		"INSERT INTO tenant_email_domain (tenant_id, domain) VALUES ($1, 'pa4.test')",
	} {
		_, err := execIn(super, "", w, id)
		wantTenantMissing(t, w, err)
		execTenant(t, super, platformtest.Update, id, w, id)
	}
	_, err = execIn(super, "", "DELETE FROM tenant_email_domain WHERE tenant_id = $1", id)
	wantTenantMissing(t, "domain DELETE with no entry", err)

	// The pointer tables: INSERT is checked, a group-sync DELETE is not.
	seedTenants(t, super, []string{tenantA}, nil)
	seedIdentity(t, super, tenantA)
	for _, table := range pointerTables {
		ins := "INSERT INTO " + table + " (tenant_id, group_id) VALUES ($1, $1)"
		_, err := execIn(super, "", ins, tenantA)
		wantTenantMissing(t, table+" INSERT with no entry", err)
		execTenant(t, super, platformtest.Update, tenantA, ins, tenantA)
	}
	// Directly, as the tombstone test does; the cascade through groups next.
	exec(t, super, "DELETE FROM group_members WHERE tenant_id = $1", tenantA)
	exec(t, super, tombstoneGroup, tenantA, tenantA)
	sync := asRole(t, "nava_groupsync")
	if n, err := execIn(sync, tenantA, "DELETE FROM tenant_admin_group WHERE tenant_id = $1", tenantA); err != nil || n != 1 {
		t.Errorf("group sync pointer DELETE with no entry: %d rows, %v; want 1, nil", n, err)
	}
	if n, err := execIn(super, "", "DELETE FROM groups WHERE tenant_id = $1", tenantA); err != nil || n != 1 {
		t.Errorf("groups DELETE cascading to the auditor pointer with no entry: %d rows, %v; want 1, nil", n, err)
	}
	if got := queryString(t, super, "SELECT count(*)::text FROM tenant_auditor_group WHERE tenant_id = $1", tenantA); got != "0" {
		t.Errorf("auditor pointer rows after the cascade = %s, want 0", got)
	}
}

// fakeDirectory answers the Keycloak calls the reconcile makes.
type fakeDirectory struct{ calls int }

func (d *fakeDirectory) EnsureAuditorGroup(context.Context, uuid.UUID) (string, error) {
	d.calls++
	return "kc-auditors", nil
}

// PA-7: a full provision writes one entry per step that changed a row; a
// replay of every step, and the P5-23 reconcile on a linked tenant, none.
func TestTick1270PA7OnboardingWritesOneEntryPerChangingStep(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	ctx := t.Context()
	s := onboardStore(t, 4)
	id := uuid.New()
	entries := func() []platformtest.Entry {
		t.Helper()
		e, err := platformtest.Entries(ctx, super, subjects.PlatformTenant, id.String())
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	actions := func() string {
		var out []string
		for _, e := range entries() {
			if e.ActorSystem != "onboarding" || e.Source != "onboarding" {
				t.Errorf("entry %+v: want actor and source onboarding", e)
			}
			out = append(out, e.Action)
		}
		return strings.Join(out, ",")
	}
	steps := []struct {
		name string
		run  func() error
		want string // actions after the step
	}{
		{"Begin", func() error { _, err := s.Begin(ctx, id, []byte("h"), []string{"pa7.test"}, ""); return err }, "create"},
		{"Bind", func() error { return s.Bind(ctx, id, "https://kc/realms/nava", "org-pa7", "idp-x") }, "create,update"},
		{"RecordAdminGroup", func() error { return s.RecordAdminGroup(ctx, id, "kc-admins") }, "create,update,update"},
		{"RecordAuditorGroup", func() error { return s.RecordAuditorGroup(ctx, id, "kc-auditors") }, "create,update,update,update"},
		{"Activate", func() error { return s.Activate(ctx, id) }, "create,update,update,update,state_change"},
	}
	for _, st := range steps {
		if err := st.run(); err != nil {
			t.Fatalf("%s: %v", st.name, err)
		}
		if got := actions(); got != st.want {
			t.Fatalf("after %s: actions = %s, want %s", st.name, got, st.want)
		}
	}
	// A replay of every step changes no row and writes no entry.
	for _, st := range steps {
		_ = st.run() // Activate on an active tenant is ErrNotProvisioning, by design
		if got := actions(); got != steps[len(steps)-1].want {
			t.Fatalf("after the %s replay: actions = %s, want no new entry", st.name, got)
		}
	}
	// The detail holds domains and ids, never an address.
	for _, e := range entries() {
		if strings.Contains(e.Detail, "@") {
			t.Errorf("entry detail %s holds an address", e.Detail)
		}
	}

	// P5-23: an active tenant with no auditors pointer gets one entry; a
	// second reconcile, and one on a linked tenant, call nothing and write none.
	other := uuid.New()
	for _, f := range []func() error{
		func() error { _, err := s.Begin(ctx, other, []byte("h"), nil, ""); return err },
		func() error { return s.Bind(ctx, other, "https://kc/realms/nava", "org-other", "idp-y") },
		func() error { return s.RecordAdminGroup(ctx, other, "kc-admins-other") },
		func() error { return s.Activate(ctx, other) },
	} {
		if err := f(); err != nil {
			t.Fatal(err)
		}
	}
	count := func(k uuid.UUID) int {
		e, err := platformtest.Entries(ctx, super, subjects.PlatformTenant, k.String())
		if err != nil {
			t.Fatal(err)
		}
		return len(e)
	}
	before, dir := count(other), &fakeDirectory{}
	if created, err := onboard.ReconcileAuditorGroup(ctx, s, dir, other); err != nil || !created || count(other) != before+1 {
		t.Fatalf("reconcile: created %v, err %v, entries %d -> %d; want one new entry", created, err, before, count(other))
	}
	for _, k := range []uuid.UUID{other, id} {
		n := count(k)
		if created, err := onboard.ReconcileAuditorGroup(ctx, s, dir, k); err != nil || created || count(k) != n {
			t.Errorf("reconcile of a linked tenant: created %v, err %v, entries %d -> %d; want none", created, err, n, count(k))
		}
	}

	// ReleaseDomains: an entry only when a domain was deleted.
	stuck := uuid.New()
	if _, err := s.Begin(ctx, stuck, []byte("h"), []string{"stuck.test"}, ""); err != nil {
		t.Fatal(err)
	}
	// TICK-1522 (ADR-018 D9): only an abandoned tenant's domains are freed.
	execTenant(t, super, platformtest.StateChange, stuck, setState, stuck, "abandoned")
	n := count(stuck)
	for i, want := range []int{1, 0} {
		if got, err := s.ReleaseDomains(ctx, stuck, identity.Operator{PrincipalID: "op-1"}); err != nil || len(got) != want {
			t.Fatalf("ReleaseDomains #%d = %v, %v; want %d", i+1, got, err, want)
		}
		if i == 0 {
			n++
		}
		if count(stuck) != n {
			t.Errorf("ReleaseDomains #%d: entries = %d, want %d", i+1, count(stuck), n)
		}
	}
}

// PA-9 (B part): CI-A3 rules (i) and (ii) on write privileges of the tenant
// lifecycle tables.
func TestTick1270PA9WritePrivilegeRules(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	ctx := context.Background()
	m, a, g := manifest(t), auditedManifest(t), globalTables(t)
	if p, err := a.Check(ctx, super, m, g); err != nil || len(p) != 0 {
		t.Fatalf("CI-A3 on the migrated database: %q, %v", p, err)
	}
	// without returns a manifest copy whose platform table has its mirror_exempt edited.
	without := func(table string, edit func([]audited.MirrorExemption) []audited.MirrorExemption) *audited.Manifest {
		am := *a
		am.Platform = maps.Clone(a.Platform)
		p := am.Platform[table]
		p.MirrorExempt = edit(slices.Clone(p.MirrorExempt))
		am.Platform[table] = p
		return &am
	}
	problems := func(am *audited.Manifest, stmts ...string) []string {
		t.Helper()
		tx, err := super.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		for _, s := range stmts {
			if _, err := tx.Exec(ctx, s); err != nil {
				t.Fatalf("%s: %v", s, err)
			}
		}
		p, err := am.Check(ctx, tx, m, g)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	want := func(name string, p []string, prefix string) {
		t.Helper()
		if !slices.ContainsFunc(p, func(s string) bool { return strings.HasPrefix(s, prefix) }) {
			t.Errorf("%s: problems = %q, want one starting %q", name, p, prefix)
		}
	}
	// Rule (i): a checked write privilege held by a role but nava_onboard.
	want("rule (i): nava_app INSERT on the binding", problems(a, "GRANT INSERT ON tenant_identity_binding TO nava_app"),
		"CI-A3: platform table tenant_identity_binding: role nava_app holds INSERT, which a platform_audit_commit_check trigger checks")
	want("rule (i): nava_app UPDATE of state", problems(a, "GRANT UPDATE (state) ON tenants TO nava_app"),
		"CI-A3: platform table tenants: role nava_app holds UPDATE, which a platform_audit_commit_check trigger checks")
	// Rule (ii): a write privilege no trigger checks needs a mirror_exempt reason.
	// TICK-1522 (ADR-018 D9) checks the binding's DELETE; its UPDATE is
	// still unchecked.
	want("rule (ii): nava_onboard UPDATE on the binding", problems(a, "GRANT UPDATE (idp_aliases) ON tenant_identity_binding TO nava_onboard"),
		"CI-A3: platform table tenant_identity_binding: role nava_onboard holds UPDATE, which no platform_audit_commit_check trigger checks")
	noExempt := without("tenants", func([]audited.MirrorExemption) []audited.MirrorExemption { return nil })
	want("rule (ii): no mirror_exempt entry", problems(noExempt),
		"CI-A3: platform table tenants: role nava_app holds UPDATE, which no platform_audit_commit_check trigger checks")
	noReason := without("tenants", func(e []audited.MirrorExemption) []audited.MirrorExemption {
		for i := range e {
			e[i].Reason = "  "
		}
		return e
	})
	want("rule (ii): an empty reason", problems(noReason),
		"CI-A3: platform table tenants: role nava_app holds UPDATE, which no platform_audit_commit_check trigger checks")
	// TRUNCATE fires no row trigger: no runtime role may hold it on a platform table.
	for _, tbl := range []string{"tenants", "tenant_identity_binding"} {
		want("TRUNCATE on "+tbl+" to nava_onboard", problems(a, "GRANT TRUNCATE ON "+tbl+" TO nava_onboard"),
			"CI-A3: platform table "+tbl+": runtime role nava_onboard holds TRUNCATE")
	}
	want("TRUNCATE through PUBLIC", problems(a, "GRANT TRUNCATE ON tenants TO PUBLIC"),
		"CI-A3: platform table tenants: runtime role nava_app holds TRUNCATE")
	// A mirror_exempt UPDATE entry covers only the columns it names: nava_app is
	// exempt for time_zone alone, so UPDATE (onboarding_request_hash) fails until it is listed.
	const grantHash = "GRANT UPDATE (onboarding_request_hash) ON tenants TO nava_app"
	want("rule (ii): nava_app UPDATE of onboarding_request_hash, exempt for time_zone only", problems(a, grantHash),
		"CI-A3: platform table tenants: role nava_app holds UPDATE, which no platform_audit_commit_check trigger checks on column(s) onboarding_request_hash,")
	named := without("tenants", func(e []audited.MirrorExemption) []audited.MirrorExemption {
		for i := range e {
			if e[i].Role == "nava_app" {
				e[i].Columns = append(slices.Clone(e[i].Columns), "onboarding_request_hash")
			}
		}
		return e
	})
	if p := problems(named, grantHash); len(p) != 0 {
		t.Errorf("onboarding_request_hash listed in columns: problems = %q, want none", p)
	}
	// Per-column UPDATE: a column outside every UPDATE OF list is unchecked
	// even when the role also holds UPDATE on a checked column.
	const extra = "GRANT UPDATE (onboarding_request_hash) ON tenants TO nava_onboard"
	want("rule (ii): nava_onboard UPDATE of an uncovered column", problems(a, extra),
		"CI-A3: platform table tenants: role nava_onboard holds UPDATE, which no platform_audit_commit_check trigger checks on column(s) onboarding_request_hash")
	exempt := without("tenants", func(e []audited.MirrorExemption) []audited.MirrorExemption {
		return append(e, audited.MirrorExemption{Role: "nava_onboard", Privilege: "UPDATE", Columns: []string{"onboarding_request_hash"}, Reason: "idempotency record, not a state change"})
	})
	if p := problems(exempt, extra); len(p) != 0 {
		t.Errorf("uncovered column with a mirror_exempt reason: problems = %q, want none", p)
	}
	blank := without("tenants", func(e []audited.MirrorExemption) []audited.MirrorExemption {
		return append(e, audited.MirrorExemption{Role: "nava_onboard", Privilege: "UPDATE", Columns: []string{"onboarding_request_hash"}, Reason: " "})
	})
	want("rule (ii): uncovered column, empty reason", problems(blank, extra),
		"CI-A3: platform table tenants: role nava_onboard holds UPDATE, which no platform_audit_commit_check trigger checks on column(s) onboarding_request_hash")
}
