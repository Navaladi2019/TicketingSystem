//go:build integration

// TICK-1510 (P17-01, ADR-017 D2): an outside user (a principals row of kind
// external, with no Keycloak id) neither stops its tenant's group sync nor is
// changed by it.

package groupsync_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// rowsText is every column of the rows of table where holds, and the
// transaction that last wrote each.
func rowsText(t *testing.T, super *pgx.Conn, table, where string, args ...any) string {
	t.Helper()
	var s string
	if err := super.QueryRow(context.Background(), "SELECT coalesce(string_agg(x::text || ' ' || x.xmin::text, E'\\n' ORDER BY x::text), '') FROM "+
		table+" x WHERE "+where, args...).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func outsideUsersSync(t *testing.T, super *pgx.Conn, dir *fakeDir, a, b uuid.UUID, sync func() map[uuid.UUID]error) {
	t.Helper()
	ctx := context.Background()
	staff := func(tid uuid.UUID, ids ...string) identity.DirectoryChanges {
		c := identity.DirectoryChanges{Groups: []identity.DirectoryGroup{
			{KeycloakGroupID: "g1", Path: path(tid, "/agents"), Name: "agents", MemberKeycloakUserIDs: ids},
		}}
		for _, id := range ids {
			c.Users = append(c.Users, identity.DirectoryUser{KeycloakUserID: id, Email: id + "@example.test", Enabled: true})
		}
		return c
	}
	must := func(what string) {
		t.Helper()
		errs := sync()
		for _, tid := range []uuid.UUID{a, b} {
			if err := errs[tid]; err != nil {
				t.Fatalf("%s: tenant %s: %v", what, tid, err)
			}
		}
	}
	dir.set(a, staff(a, "stays", "leaves"))
	dir.set(b, staff(b, "stays"))
	must("first sync")

	// Today's schema refuses an outside user; P17-03 (S69) allows one.
	for _, q := range []string{
		"ALTER TABLE principals DROP CONSTRAINT principals_kind_check",
		"ALTER TABLE principals ALTER COLUMN keycloak_user_id DROP NOT NULL",
	} {
		if _, err := super.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	for _, tid := range []uuid.UUID{a, a, b} {
		if _, err := super.Exec(ctx, `INSERT INTO principals (tenant_id, id, kind, keycloak_user_id, email, enabled, synced_at)
			VALUES ($1, $2, 'external', NULL, 'outside@example.test', true, now())`, tid, uuid.New()); err != nil {
			t.Fatal(err)
		}
	}
	outside := rowsText(t, super, "principals", "x.kind = 'external'")
	staffB := rowsText(t, super, "principals", "x.kind <> 'external' AND x.tenant_id = $1", b)

	dir.set(a, staff(a, "stays", "joins"))
	must("sync with outside users")
	if n := count(t, super, `SELECT count(*) FROM principals WHERE tenant_id = $1 AND keycloak_user_id = 'leaves'
		AND NOT enabled AND deleted_at IS NOT NULL`, a); n != 1 {
		t.Errorf("the leaver is not tombstoned")
	}
	if n := count(t, super, `SELECT count(*) FROM group_members m JOIN principals p ON p.tenant_id = m.tenant_id AND p.id = m.principal_id
		WHERE m.tenant_id = $1 AND p.keycloak_user_id = 'leaves'`, a); n != 0 {
		t.Errorf("the leaver keeps %d group memberships", n)
	}
	if n := count(t, super, `SELECT count(*) FROM group_members m JOIN principals p ON p.tenant_id = m.tenant_id AND p.id = m.principal_id
		WHERE m.tenant_id = $1 AND p.keycloak_user_id = 'stays' AND p.enabled`, a); n != 1 {
		t.Errorf("the member of staff who stays has %d memberships, want 1", n)
	}
	if n := count(t, super, `SELECT count(*) FROM group_members m JOIN principals p ON p.tenant_id = m.tenant_id AND p.id = m.principal_id
		WHERE m.tenant_id = $1 AND p.keycloak_user_id = 'joins' AND p.kind = 'user' AND p.enabled`, a); n != 1 {
		t.Errorf("the joiner has %d memberships as enabled staff, want 1", n)
	}
	if got := rowsText(t, super, "principals", "x.kind = 'external'"); got != outside {
		t.Errorf("the sync changed outside users:\n before %s\n after  %s", outside, got)
	}
	if got := rowsText(t, super, "principals", "x.kind <> 'external' AND x.tenant_id = $1", b); got != staffB {
		t.Errorf("A's leaver changed B's staff:\n before %s\n after  %s", staffB, got)
	}

	// must's syncer is new each time, so it applies the snapshot again
	// instead of skipping it as unchanged.
	tables := []string{"principals", "groups", "group_members"}
	before := make([]string, len(tables))
	for i, tbl := range tables {
		before[i] = rowsText(t, super, tbl, "true")
	}
	must("second sync")
	for i, tbl := range tables {
		if got := rowsText(t, super, tbl, "true"); got != before[i] {
			t.Errorf("a second sync wrote %s:\n before %s\n after  %s", tbl, before[i], got)
		}
	}
}

func TestTICK1510SyncWithOutsideUsers(t *testing.T) {
	for _, c := range []struct {
		name        string
		oldPolicies bool
	}{
		{"policies of TICK-1510", false},
		// A new build before the migration, or after its Down: the query's
		// own filter keeps the sync going.
		{"policies before TICK-1510", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			super, pool := cluster(t)
			a, b := twoTenants()
			seedTenant(t, super, a, 1)
			seedTenant(t, super, b, 2)
			if c.oldPolicies {
				owner := superConfig(t).Copy()
				owner.User, owner.Password, owner.Database = "nava_migrator", password("nava_migrator"), "nava"
				conn := stdlib.OpenDB(*owner)
				defer func() { _ = conn.Close() }()
				p, err := goose.NewProvider(goose.DialectPostgres, conn, db.Migrations(),
					goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
				if err != nil {
					t.Fatal(err)
				}
				if _, err := p.ApplyVersion(context.Background(), 20261210205000, false); err != nil {
					t.Fatalf("down: %v", err)
				}
			}
			dir := &fakeDir{snaps: map[uuid.UUID]identity.DirectoryChanges{}}
			outsideUsersSync(t, super, dir, a, b, func() map[uuid.UUID]error {
				out := map[uuid.UUID]error{}
				for id, r := range syncAll(t, newSyncer(t, pool, dir)) {
					out[id] = r.Err
				}
				return out
			})
		})
	}
}
