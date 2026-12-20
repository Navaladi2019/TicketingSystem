//go:build integration

package groupsync_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// CI-10, the group sync part (ADR-016): sync never stops for a suspended
// tenant, so a user removed while it is suspended has lost their access by the
// time it is reactivated.
func TestSyncRemovesAUserOfASuspendedTenant(t *testing.T) {
	super, pool := cluster(t)
	tid := uuid.New()
	seedTenant(t, super, tid, 1)
	dir := &fakeDir{snaps: map[uuid.UUID]identity.DirectoryChanges{}}
	s := newSyncer(t, pool, dir)
	user := func(id string) identity.DirectoryUser {
		return identity.DirectoryUser{KeycloakUserID: id, Email: id + "@example.test", Enabled: true}
	}
	group := func(members ...string) []identity.DirectoryGroup {
		return []identity.DirectoryGroup{{KeycloakGroupID: "g1", Path: path(tid, "/agents"), Name: "agents", MemberKeycloakUserIDs: members}}
	}
	live := func(id string) int {
		return count(t, super, "SELECT count(*) FROM principals WHERE tenant_id = $1 AND keycloak_user_id = $2 AND enabled AND deleted_at IS NULL", tid, id)
	}

	dir.set(tid, identity.DirectoryChanges{Users: []identity.DirectoryUser{user("stays"), user("leaves")}, Groups: group("stays", "leaves")})
	if r := once(t, s); r.Err != nil {
		t.Fatal(r.Err)
	}
	if live("stays") != 1 || live("leaves") != 1 {
		t.Fatal("seed: both users must be live")
	}

	cfg := pool.Config()
	cfg.ConnConfig.User, cfg.ConnConfig.Password = "nava_onboard", password("nava_onboard")
	onboard, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer onboard.Close()
	if err := platformtest.SetTenantState(context.Background(), onboard, tid, "suspended"); err != nil {
		t.Fatal(err)
	}

	dir.set(tid, identity.DirectoryChanges{Users: []identity.DirectoryUser{user("stays")}, Groups: group("stays")})
	if r := once(t, s); r.Err != nil {
		t.Fatal(r.Err)
	}
	if live("stays") != 1 || live("leaves") != 0 {
		t.Errorf("live after the sync: stays %d, leaves %d; want 1 and 0", live("stays"), live("leaves"))
	}
	if n := count(t, super, `SELECT count(*) FROM group_members m JOIN principals p ON p.tenant_id = m.tenant_id AND p.id = m.principal_id
		WHERE m.tenant_id = $1 AND p.keycloak_user_id = 'leaves'`, tid); n != 0 {
		t.Errorf("the removed user is still in %d groups", n)
	}
	if n := count(t, super, "SELECT count(*) FROM tenants WHERE id = $1 AND state = 'suspended'", tid); n != 1 {
		t.Error("sync changed the tenant's state")
	}
}
