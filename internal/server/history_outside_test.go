package server

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/read"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// E1-7 and the 12:07 allow-list: an outside user's history keeps only the
// fields it may read, minus every person field by the names any version
// used. owner was the assignee under an old version; the current lists hold
// "owner" as if a later version reused the name for an ordinary field, and
// the old entries must still show no assignee id. An entry with nothing
// visible left is dropped before paging; comment entries stay.
func TestOutsideHistoryKeepsOnlyVisibleFieldsAndEntries(t *testing.T) {
	t.Parallel()
	me := identity.Principal{TenantID: uuid.New(), PrincipalID: uuid.New(), Kind: identity.PrincipalKindExternal}
	staff, other := uuid.NewString(), uuid.NewString()
	people := map[string]string{"owner": metadata.ColumnAssigneeID, "team": metadata.ColumnAssignmentGroupID, "opened_by": metadata.ColumnRequesterID}
	pol := authz.BindExternal(maskPolicy("other"), []string{"title", "owner", "team", "opened_by"}, nil, listTestDef(t))
	entry := func(subject string) read.Entry { return read.Entry{ID: uuid.New(), SubjectType: subject} }
	changes := []read.Change{
		{Entry: entry("record"), Known: true, After: map[string]any{"title": "printer", "owner": staff, "team": uuid.NewString(), "opened_by": me.PrincipalID.String(), "cost": 3, metadata.ColumnOrgUnitID: uuid.NewString()}},
		{Entry: entry("record"), Known: true, Before: map[string]any{"title": "printer", "owner": staff}, After: map[string]any{"title": "printer", "owner": other}},
		{Entry: entry("record"), Known: true, Before: map[string]any{"title": "printer", "cost": 3}, After: map[string]any{"title": "printer", "cost": 4}},
		{Entry: entry("record"), Known: false},
		{Entry: entry("comment"), Known: true, After: map[string]any{"body": "hello", "visibility": "public"}},
		{Entry: entry("record"), Known: true, Before: map[string]any{"title": "printer", "opened_by": other}, After: map[string]any{"title": "printer", "opened_by": me.PrincipalID.String()}},
		{Entry: entry("record"), Known: true, Before: map[string]any{"title": "printer"}, After: map[string]any{"title": "scanner"}},
		{Entry: entry("record"), Known: true, After: map[string]any{"owner": staff, "cost": 1}},
	}
	got := outsideHistory(changes, pol, me, people)
	want := []read.Change{changes[0], changes[4], changes[5], changes[6]}
	if len(got) != len(want) {
		t.Fatalf("kept %d entries, want %d (create, comment, requester change, title change)", len(got), len(want))
	}
	for i := range want {
		if got[i].Entry.ID != want[i].Entry.ID {
			t.Errorf("entry %d is not the expected one", i)
		}
	}
	keys := func(m map[string]any) []string {
		out := []string{}
		for k := range m {
			out = append(out, k)
		}
		slices.Sort(out)
		return out
	}
	if k := keys(got[0].After); !slices.Equal(k, []string{"opened_by", "title"}) {
		t.Errorf("create after = %v, want [opened_by title]: owner and team were the assignee and group", k)
	}
	if got[2].Before["opened_by"] != nil || got[2].After["opened_by"] != me.PrincipalID.String() {
		t.Errorf("requester change = %v -> %v, want null -> the caller's own id", got[2].Before["opened_by"], got[2].After["opened_by"])
	}
	if changes[0].After["owner"] != staff {
		t.Error("outsideHistory changed the replayed payload")
	}

	staffP := identity.Principal{TenantID: me.TenantID, PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}
	actor := uuid.New()
	if historyActor(&actor, me) != nil {
		t.Error("an outside user sees a staff actor id")
	}
	if a := historyActor(&me.PrincipalID, me); a == nil || *a != me.PrincipalID {
		t.Error("an outside user does not see their own actor id")
	}
	if a := historyActor(&actor, staffP); a == nil || *a != actor {
		t.Error("staff no longer see the actor id")
	}
}
