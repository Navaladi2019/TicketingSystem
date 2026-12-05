//go:build integration

package groupsync_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// TICK-821 (ADR-007 D4, spike S2): group sync records a Keycloak service
// account as a kind = integration principal with known, empty links, only
// when it belongs to exactly this one tenant. seedTenant(tid, 1) binds the
// tenant to organization "org-1".

const refusedSAMetric = "groupsync_integration_principals_refused"

// refusedSATotal reads the counter and fails on any attribute (T01).
func refusedSATotal(t *testing.T, r *sdkmetric.ManualReader) int64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := r.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	var n int64
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != refusedSAMetric {
				continue
			}
			sum, ok := m.Data.(metricdata.Sum[int64])
			if !ok {
				t.Fatalf("%s is %T, want a Sum[int64]", m.Name, m.Data)
			}
			for _, dp := range sum.DataPoints {
				if dp.Attributes.Len() != 0 {
					t.Errorf("%s carries attributes %v; a tenant id is never a metric attribute (T01)", m.Name, dp.Attributes.ToSlice())
				}
				n += dp.Value
			}
		}
	}
	return n
}

func (w *warnLog) refusedSA() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []string
	for _, m := range w.msgs {
		if strings.Contains(m, "not recorded as an integration principal") {
			out = append(out, m)
		}
	}
	return out
}

// serviceAccount is a user whose username is service-account-host-<kc>.
func serviceAccount(kc string, orgs ...string) identity.DirectoryUser {
	return identity.DirectoryUser{KeycloakUserID: kc, Enabled: true, ServiceAccountName: "host-" + kc, OrganizationIDs: orgs}
}

// register writes the operator's registry row for a client together with
// its platform_audit_log entry in one transaction, as the TICK-810 tests do
// (the registry's commit check refuses a write without one; ADR-004-A3).
func register(t *testing.T, super *pgx.Conn, clientID, kind, state string) {
	t.Helper()
	if _, err := platformtest.Exec(context.Background(), super, subjects.PlatformEmbeddingClientRegistry, clientID, platformtest.Create,
		`INSERT INTO embedding_client_registry (client_id, display_name, kind, state, created_by)
		VALUES ($1, $1, $2, $3, 'operator-test')`, clientID, kind, state); err != nil {
		t.Fatalf("register %s: %v", clientID, err)
	}
}

func agents(tid uuid.UUID, members ...string) identity.DirectoryGroup {
	return identity.DirectoryGroup{KeycloakGroupID: "g1", Path: path(tid, "/agents"), Name: "agents", MemberKeycloakUserIDs: members}
}

func TestServiceAccountRecordedAsIntegrationPrincipal(t *testing.T) {
	super, pool := cluster(t)
	tid := uuid.New()
	seedTenant(t, super, tid, 1)
	dir := &fakeDir{snaps: map[uuid.UUID]identity.DirectoryChanges{}}
	s, reader, wl := meteredSyncer(t, pool, dir)
	// The registry keys by the lowercased clientId, as Keycloak lowercases
	// the service account's username.
	register(t, super, "Host-SA1", "integration", "active")

	person := identity.DirectoryUser{KeycloakUserID: "p1", Email: "p1@a.test", Enabled: true}
	// An unregistered service-account-looking username is a person.
	lookalike := identity.DirectoryUser{KeycloakUserID: "p2", Enabled: true, ServiceAccountName: "not-registered", OrganizationIDs: []string{"org-1", "org-2"}}
	dir.set(tid, identity.DirectoryChanges{
		Users:  []identity.DirectoryUser{person, lookalike, serviceAccount("sa1", "org-1")},
		Groups: []identity.DirectoryGroup{agents(tid, "p1", "sa1")},
	})
	if r := once(t, s); r.Err != nil {
		t.Fatal(r.Err)
	}
	if n := count(t, super, `SELECT count(*) FROM principals WHERE tenant_id = $1 AND keycloak_user_id = 'sa1'
		AND kind = 'integration' AND federated_links = '[]'::jsonb AND email IS NULL AND enabled AND deleted_at IS NULL`, tid); n != 1 {
		t.Fatalf("integration principal rows for sa1 = %d, want 1 (kind integration, links [], no email)", n)
	}
	if n := count(t, super, "SELECT count(*) FROM principals WHERE tenant_id = $1 AND keycloak_user_id IN ('p1', 'p2') AND kind = 'user'", tid); n != 2 {
		t.Errorf("a person, and a username that only looks like an unregistered service account, must be recorded with kind = user")
	}
	if n := count(t, super, `SELECT count(*) FROM group_members gm JOIN principals p ON p.tenant_id = gm.tenant_id AND p.id = gm.principal_id
		WHERE gm.tenant_id = $1 AND p.keycloak_user_id = 'sa1'`, tid); n != 1 {
		t.Errorf("the integration principal must join its group")
	}
	if got := refusedSATotal(t, reader); got != 0 {
		t.Errorf("%s = %d after a clean sync, want 0", refusedSAMetric, got)
	}
	if w := wl.refusedSA(); len(w) != 0 {
		t.Errorf("unexpected warnings: %v", w)
	}
}

func TestServiceAccountNotInExactlyOneTenantIsRefused(t *testing.T) {
	for _, tc := range []struct {
		name string
		sa   identity.DirectoryUser
	}{
		{"client retired", serviceAccount("sa1", "org-1")},
		{"client registered as browser", serviceAccount("sa1", "org-1")},
		{"client id registered twice ignoring case", serviceAccount("sa1", "org-1")},
		{"keycloak denied the service account's facts", func() identity.DirectoryUser {
			u := serviceAccount("sa1")
			u.ServiceAccountFactsDenied = true
			return u
		}()},
		{"federated links", func() identity.DirectoryUser {
			u := serviceAccount("sa1", "org-1")
			u.FederatedLinks = []identity.FederatedLink{{IdPAlias: "idp-x", ExternalUserID: "e1"}}
			return u
		}()},
		{"two organizations", serviceAccount("sa1", "org-1", "org-2")},
		{"no organization", serviceAccount("sa1")},
		{"organization not bound to the tenant", serviceAccount("sa1", "org-2")},
		{"also in another tenant's group", func() identity.DirectoryUser {
			u := serviceAccount("sa1", "org-1")
			u.InOtherTenantGroup = true
			return u
		}()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			super, pool := cluster(t)
			tid := uuid.New()
			seedTenant(t, super, tid, 1)
			dir := &fakeDir{snaps: map[uuid.UUID]identity.DirectoryChanges{}}
			s, reader, wl := meteredSyncer(t, pool, dir)
			switch tc.name {
			case "client retired":
				register(t, super, "host-sa1", "integration", "retired")
			case "client registered as browser":
				register(t, super, "host-sa1", "browser", "active")
			case "client id registered twice ignoring case":
				// Both rows are active integration clients: neither wins,
				// the name fails closed (TICK-821 review decision).
				register(t, super, "host-sa1", "integration", "active")
				register(t, super, "Host-SA1", "integration", "active")
			default:
				register(t, super, "host-sa1", "integration", "active")
			}
			person := identity.DirectoryUser{KeycloakUserID: "p1", Email: "p1@a.test", Enabled: true}
			dir.set(tid, identity.DirectoryChanges{
				Users:  []identity.DirectoryUser{person, tc.sa},
				Groups: []identity.DirectoryGroup{agents(tid, "p1", "sa1")},
			})
			if r := once(t, s); r.Err != nil {
				t.Fatalf("a refused service account must not fail the tenant's sync: %v", r.Err)
			}
			if n := count(t, super, "SELECT count(*) FROM principals WHERE tenant_id = $1 AND keycloak_user_id = 'sa1'", tid); n != 0 {
				t.Fatalf("principals rows for the refused service account = %d, want 0", n)
			}
			if n := count(t, super, "SELECT count(*) FROM group_members WHERE tenant_id = $1", tid); n != 1 {
				t.Errorf("memberships = %d, want 1 (the person only)", n)
			}
			if got := refusedSATotal(t, reader); got != 1 {
				t.Errorf("%s = %d, want 1", refusedSAMetric, got)
			}
			w := wl.refusedSA()
			if len(w) != 1 || !strings.HasPrefix(w[0], tid.String()+": ") {
				t.Errorf("warnings = %v, want one naming tenant %s", w, tid)
			}
		})
	}
}

// A service account recorded in one cycle that joins a second organization
// is tombstoned on the next, so its next token is refused (401).
func TestServiceAccountJoiningSecondOrganizationIsTombstoned(t *testing.T) {
	super, pool := cluster(t)
	tid := uuid.New()
	seedTenant(t, super, tid, 1)
	dir := &fakeDir{snaps: map[uuid.UUID]identity.DirectoryChanges{}}
	s, reader, _ := meteredSyncer(t, pool, dir)
	register(t, super, "host-sa1", "integration", "active")
	step := func(sa identity.DirectoryUser) {
		t.Helper()
		dir.set(tid, identity.DirectoryChanges{Users: []identity.DirectoryUser{sa}, Groups: []identity.DirectoryGroup{agents(tid, "sa1")}})
		if r := once(t, s); r.Err != nil {
			t.Fatal(r.Err)
		}
	}
	step(serviceAccount("sa1", "org-1"))
	step(serviceAccount("sa1", "org-1", "org-2"))
	if n := count(t, super, `SELECT count(*) FROM principals WHERE tenant_id = $1 AND keycloak_user_id = 'sa1'
		AND NOT enabled AND deleted_at IS NOT NULL AND kind = 'integration'`, tid); n != 1 {
		t.Fatalf("tombstoned integration principal rows = %d, want 1", n)
	}
	if n := count(t, super, "SELECT count(*) FROM group_members WHERE tenant_id = $1", tid); n != 0 {
		t.Errorf("a tombstoned integration principal keeps %d memberships", n)
	}
	if got := refusedSATotal(t, reader); got != 1 {
		t.Errorf("%s = %d, want 1", refusedSAMetric, got)
	}
}

// A service account recorded as a person (synced before its client was
// registered) is never rewritten as an integration principal: kind is
// INSERT-only, so the next sync tombstones the row, drops its memberships,
// and reports it. It stays refused until an operator resolves the row.
func TestServiceAccountKindMismatchIsTombstoned(t *testing.T) {
	super, pool := cluster(t)
	tid := uuid.New()
	seedTenant(t, super, tid, 1)
	dir := &fakeDir{snaps: map[uuid.UUID]identity.DirectoryChanges{}}
	s, reader, wl := meteredSyncer(t, pool, dir)
	step := func() {
		t.Helper()
		dir.set(tid, identity.DirectoryChanges{Users: []identity.DirectoryUser{serviceAccount("sa1", "org-1")},
			Groups: []identity.DirectoryGroup{agents(tid, "sa1")}})
		if r := once(t, s); r.Err != nil {
			t.Fatal(r.Err)
		}
	}
	step() // not registered yet: a person
	if n := count(t, super, "SELECT count(*) FROM principals WHERE tenant_id = $1 AND keycloak_user_id = 'sa1' AND kind = 'user' AND deleted_at IS NULL", tid); n != 1 {
		t.Fatalf("setup: unregistered service account rows with kind user = %d, want 1", n)
	}
	register(t, super, "host-sa1", "integration", "active")
	step()
	if n := count(t, super, `SELECT count(*) FROM principals WHERE tenant_id = $1 AND keycloak_user_id = 'sa1'
		AND kind = 'user' AND NOT enabled AND deleted_at IS NOT NULL`, tid); n != 1 {
		t.Fatalf("a kind-mismatched row must stay kind user and be tombstoned; rows = %d", n)
	}
	if n := count(t, super, "SELECT count(*) FROM group_members WHERE tenant_id = $1", tid); n != 0 {
		t.Errorf("a kind-mismatched principal keeps %d memberships", n)
	}
	if got := refusedSATotal(t, reader); got != 1 {
		t.Errorf("%s = %d, want 1", refusedSAMetric, got)
	}
	if w := wl.refusedSA(); len(w) != 1 {
		t.Errorf("warnings = %v, want one", w)
	}
	// Later cycles leave it tombstoned and never revive it as either kind.
	dir.set(tid, identity.DirectoryChanges{Users: []identity.DirectoryUser{serviceAccount("sa1", "org-1")},
		Groups: []identity.DirectoryGroup{agents(tid, "sa1"), {KeycloakGroupID: "g2", Path: path(tid, "/other"), Name: "other"}}})
	if r := once(t, s); r.Err != nil {
		t.Fatal(r.Err)
	}
	if n := count(t, super, "SELECT count(*) FROM principals WHERE tenant_id = $1 AND keycloak_user_id = 'sa1' AND deleted_at IS NULL", tid); n != 0 {
		t.Errorf("a kind-mismatched row was revived")
	}
}

// The directory cursor does not cover the registry: retiring a client must
// take effect on the next cycle even when Keycloak is unchanged (fakeDir
// answers Unchanged for an equal snapshot).
func TestRegistryChangeAppliesWithUnchangedSnapshot(t *testing.T) {
	super, pool := cluster(t)
	tid := uuid.New()
	seedTenant(t, super, tid, 1)
	dir := &fakeDir{snaps: map[uuid.UUID]identity.DirectoryChanges{}}
	s, reader, _ := meteredSyncer(t, pool, dir)
	register(t, super, "host-sa1", "integration", "active")
	dir.set(tid, identity.DirectoryChanges{Users: []identity.DirectoryUser{serviceAccount("sa1", "org-1")},
		Groups: []identity.DirectoryGroup{agents(tid, "sa1")}})
	if r := once(t, s); r.Err != nil || r.Unchanged {
		t.Fatalf("first sync = %+v", r)
	}
	if r := once(t, s); r.Err != nil || !r.Unchanged {
		t.Fatalf("second sync with nothing changed = %+v, want Unchanged", r)
	}
	if _, err := platformtest.Exec(context.Background(), super, subjects.PlatformEmbeddingClientRegistry, "host-sa1", platformtest.StateChange,
		`UPDATE embedding_client_registry SET state = 'retired' WHERE client_id = 'host-sa1'`); err != nil {
		t.Fatalf("retire host-sa1: %v", err)
	}
	if r := once(t, s); r.Err != nil || r.Unchanged {
		t.Fatalf("sync after the registry changed = %+v, want an apply", r)
	}
	if n := count(t, super, `SELECT count(*) FROM principals WHERE tenant_id = $1 AND keycloak_user_id = 'sa1'
		AND NOT enabled AND deleted_at IS NOT NULL`, tid); n != 1 {
		t.Fatalf("a retired client's integration principal must be tombstoned on the next cycle; rows = %d", n)
	}
	if got := refusedSATotal(t, reader); got != 1 {
		t.Errorf("%s = %d, want 1", refusedSAMetric, got)
	}
}

// A refusal tombstones a recorded integration principal; when the refusal
// ends, the next clean cycle revives the same row (same id, kind
// integration, enabled, memberships back) through the people's revive path.
// So losing view-organizations for one cycle is not a permanent outage
// (TICK-1287 M1). A kind-mismatch row does not revive: see
// TestServiceAccountKindMismatchIsTombstoned.
func TestRefusedIntegrationPrincipalRevives(t *testing.T) {
	for _, tc := range []struct {
		name    string
		refused identity.DirectoryUser
	}{
		{"keycloak denied the facts for one cycle", func() identity.DirectoryUser {
			u := serviceAccount("sa1")
			u.ServiceAccountFactsDenied = true
			return u
		}()},
		{"a second organization, then back to one", serviceAccount("sa1", "org-1", "org-2")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			super, pool := cluster(t)
			tid := uuid.New()
			seedTenant(t, super, tid, 1)
			dir := &fakeDir{snaps: map[uuid.UUID]identity.DirectoryChanges{}}
			s, reader, _ := meteredSyncer(t, pool, dir)
			register(t, super, "host-sa1", "integration", "active")
			step := func(sa identity.DirectoryUser) {
				t.Helper()
				dir.set(tid, identity.DirectoryChanges{Users: []identity.DirectoryUser{sa}, Groups: []identity.DirectoryGroup{agents(tid, "sa1")}})
				if r := once(t, s); r.Err != nil || r.Unchanged {
					t.Fatalf("sync = %+v, want an apply", r)
				}
			}
			idOf := func() uuid.UUID {
				t.Helper()
				var id uuid.UUID
				if err := super.QueryRow(context.Background(), "SELECT id FROM principals WHERE tenant_id = $1 AND keycloak_user_id = 'sa1'", tid).Scan(&id); err != nil {
					t.Fatal(err)
				}
				return id
			}

			step(serviceAccount("sa1", "org-1"))
			before := idOf()
			step(tc.refused)
			if n := count(t, super, "SELECT count(*) FROM principals WHERE tenant_id = $1 AND keycloak_user_id = 'sa1' AND deleted_at IS NOT NULL AND NOT enabled", tid); n != 1 {
				t.Fatalf("setup: the refusal must tombstone the row; tombstoned rows = %d", n)
			}
			step(serviceAccount("sa1", "org-1"))

			if n := count(t, super, "SELECT count(*) FROM principals WHERE tenant_id = $1 AND keycloak_user_id = 'sa1'", tid); n != 1 {
				t.Fatalf("rows for sa1 = %d, want exactly 1", n)
			}
			if after := idOf(); after != before {
				t.Fatalf("revived under id %s, want the same id %s", after, before)
			}
			if n := count(t, super, `SELECT count(*) FROM principals WHERE tenant_id = $1 AND id = $2
				AND kind = 'integration' AND enabled AND deleted_at IS NULL`, tid, before); n != 1 {
				t.Fatalf("the revived row must be a live integration principal")
			}
			if n := count(t, super, "SELECT count(*) FROM group_members WHERE tenant_id = $1 AND principal_id = $2", tid, before); n != 1 {
				t.Errorf("memberships of the revived principal = %d, want 1", n)
			}
			if got := refusedSATotal(t, reader); got != 1 {
				t.Errorf("%s = %d, want 1 (the refusal cycle only)", refusedSAMetric, got)
			}
		})
	}
}

// nava_groupsync may write kind only on INSERT, and the CHECK admits only the
// two kinds: no sync bug can turn a person into an integration principal.
func TestPrincipalKindIsInsertOnly(t *testing.T) {
	super, pool := cluster(t)
	tid := uuid.New()
	seedTenant(t, super, tid, 1)
	dir := &fakeDir{snaps: map[uuid.UUID]identity.DirectoryChanges{}}
	s := newSyncer(t, pool, dir)
	dir.set(tid, identity.DirectoryChanges{Users: []identity.DirectoryUser{{KeycloakUserID: "p1", Enabled: true}}})
	if r := once(t, s); r.Err != nil {
		t.Fatal(r.Err)
	}
	err := tenancy.InTenantTx(context.Background(), pool, tid, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), "UPDATE principals SET kind = 'integration' WHERE tenant_id = $1", tid)
		return err
	})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("nava_groupsync UPDATE of kind: err = %v, want insufficient_privilege (42501)", err)
	}
	_, err = super.Exec(context.Background(), `INSERT INTO principals (tenant_id, id, keycloak_user_id, enabled, federated_links, synced_at, kind)
		VALUES ($1, $2, 'x', true, '[]', now(), 'operator')`, tid, uuid.New())
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" || pgErr.ConstraintName != "principals_kind_check" {
		t.Fatalf("kind 'operator': err = %v, want principals_kind_check violation", err)
	}
}
