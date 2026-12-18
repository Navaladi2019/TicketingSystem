//go:build integration

package groupsync_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric/noop"

	"github.com/Navaladi2019/TicketingSystem/internal/groupsync"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// TICK-1419 (ADR-012-A1 A6, D-13A1-6): the two-person approval compares an
// approver's admin membership group_members.added_at with the request's
// created_at, so sync must never rewrite an unchanged membership. A re-sync of
// the same snapshot, and one that changes only other memberships, keep
// added_at; removing and re-adding the member gives a newer one.
func TestA6AddedAtSurvivesResync(t *testing.T) {
	super, pool := cluster(t)
	tid := uuid.New()
	seedTenant(t, super, tid, 1)
	dir := &fakeDir{snaps: map[uuid.UUID]identity.DirectoryChanges{}}
	s, err := groupsync.New(pool, dir, noop.NewMeterProvider(), slog.New(slog.DiscardHandler), groupsync.Options{MaxOrgUnitDepth: 8})
	if err != nil {
		t.Fatal(err)
	}
	users := []identity.DirectoryUser{
		{KeycloakUserID: "u1", Email: "a@example.test", Enabled: true},
		{KeycloakUserID: "u2", Email: "b@example.test", Enabled: true},
		{KeycloakUserID: "u3", Email: "c@example.test", Enabled: true},
	}
	snapshot := func(admins, agents []string) identity.DirectoryChanges {
		return identity.DirectoryChanges{
			Users: users,
			Groups: []identity.DirectoryGroup{
				{KeycloakGroupID: "gadm", Path: path(tid, "/admins"), Name: "admins", MemberKeycloakUserIDs: admins},
				{KeycloakGroupID: "g1", Path: path(tid, "/agents"), Name: "agents", MemberKeycloakUserIDs: agents},
			},
		}
	}
	sync := func(what string, snap identity.DirectoryChanges) {
		t.Helper()
		dir.set(tid, snap)
		if r := once(t, s); r.Err != nil {
			t.Fatalf("%s: %v", what, r.Err)
		}
	}
	// addedAt is u1's admins membership added_at; ok is false when u1 is no
	// member.
	addedAt := func() (time.Time, bool) {
		t.Helper()
		var at *time.Time
		err := super.QueryRow(context.Background(), `SELECT m.added_at FROM group_members m
			JOIN groups g ON g.tenant_id = m.tenant_id AND g.id = m.group_id
			JOIN principals p ON p.tenant_id = m.tenant_id AND p.id = m.principal_id
			WHERE m.tenant_id = $1 AND g.keycloak_group_id = 'gadm' AND p.keycloak_user_id = 'u1'`, tid).Scan(&at)
		if err != nil {
			return time.Time{}, false
		}
		if at == nil {
			t.Fatal("u1's admins membership has a NULL added_at")
		}
		return *at, true
	}

	sync("first sync", snapshot([]string{"u1"}, []string{"u2"}))
	first, ok := addedAt()
	if !ok {
		t.Fatal("u1 is not an admin after the first sync")
	}

	sync("same snapshot", snapshot([]string{"u1"}, []string{"u2"}))
	if got, _ := addedAt(); !got.Equal(first) {
		t.Errorf("added_at after re-syncing the same snapshot = %v, want %v", got, first)
	}
	sync("other memberships change", snapshot([]string{"u1", "u3"}, []string{"u3"}))
	if got, _ := addedAt(); !got.Equal(first) {
		t.Errorf("added_at after a sync that changes only other memberships = %v, want %v", got, first)
	}

	sync("u1 removed", snapshot([]string{"u3"}, []string{"u3"}))
	if _, ok := addedAt(); ok {
		t.Fatal("u1 is still an admin after removal")
	}
	sync("u1 re-added", snapshot([]string{"u1", "u3"}, []string{"u3"}))
	again, ok := addedAt()
	if !ok {
		t.Fatal("u1 is not an admin after re-adding")
	}
	if !again.After(first) {
		t.Errorf("added_at after remove and re-add = %v, want later than %v", again, first)
	}
}
