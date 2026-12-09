//go:build integration

// TICK-1375: group sync fills principals.display_name as nava_groupsync, on
// insert, rename, removal of the name and revival.

package groupsync_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

func TestSyncWritesDisplayName(t *testing.T) {
	super, pool := cluster(t)
	tid := uuid.New()
	seedTenant(t, super, tid, 1)
	dir := &fakeDir{snaps: map[uuid.UUID]identity.DirectoryChanges{}}
	s := newSyncer(t, pool, dir)
	step := func(name string, present bool, want *string) {
		t.Helper()
		c := identity.DirectoryChanges{}
		if present {
			c.Users = []identity.DirectoryUser{{KeycloakUserID: "u1", Email: "a@example.test", Enabled: true, DisplayName: name}}
			c.Groups = []identity.DirectoryGroup{{KeycloakGroupID: "g1", Path: path(tid, "/agents"), Name: "agents", MemberKeycloakUserIDs: []string{"u1"}}}
		}
		dir.set(tid, c)
		if r := once(t, s); r.Err != nil {
			t.Fatal(r.Err)
		}
		var got *string
		if err := super.QueryRow(context.Background(), "SELECT display_name FROM principals WHERE tenant_id = $1 AND keycloak_user_id = 'u1'", tid).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if (got == nil) != (want == nil) || (got != nil && *got != *want) {
			t.Fatalf("display_name = %v, want %v", got, want)
		}
	}
	ada, grace := "Ada Lovelace", "Grace Hopper"
	step(ada, true, &ada)
	step(grace, true, &grace)
	step("", true, nil)
	step(ada, true, &ada)
	step("", false, &ada) // removed: the name stays, so it still resolves
	step(grace, true, &grace)
}
