package server

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
)

// A record written under an old version is shaped for an outside user by that
// version's own mapping (E1-6): the current type (listTestDef) maps group and
// assignee, but the record's version named its person fields owner, team and
// opened_by, and the tenant's read list holds those names, as a later version
// may reuse them for ordinary fields. owner and team are still removed;
// opened_by stays only while it holds the caller's own id; the record's
// assignment group is never shown. A staff caller sees them all.
func TestOutsideOldVersionRecordDropsItsOwnPersonFields(t *testing.T) {
	t.Parallel()
	x := identity.Principal{TenantID: uuid.New(), PrincipalID: uuid.New(), Kind: identity.PrincipalKindExternal}
	staff := identity.Principal{TenantID: x.TenantID, PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}
	oldFixed := map[string]string{"state": metadata.ColumnState, "owner": metadata.ColumnAssigneeID,
		"team": metadata.ColumnAssignmentGroupID, "opened_by": metadata.ColumnRequesterID}
	listed := []string{"title", "owner", "team", "opened_by"}
	pol := authz.BindExternal(maskPolicy("other"), listed, nil, listTestDef(t))
	group := uuid.New()
	rec := &pipeline.Record{ID: uuid.New(), Version: 3, SchemaVersion: 1, State: "new", AssignmentGroupID: &group}
	data := func(requester uuid.UUID) map[string]any {
		return map[string]any{"title": "printer", "owner": uuid.NewString(), "team": group.String(), "opened_by": requester.String()}
	}
	keys := func(m map[string]any) []string {
		out := make([]string, 0, len(m))
		for k := range m {
			out = append(out, k)
		}
		slices.Sort(out)
		return out
	}

	own := shapeRecord(pol, x, rec, data(x.PrincipalID), oldFixed)
	if got := keys(own.Data); !slices.Equal(got, []string{"opened_by", "title"}) {
		t.Errorf("own old record data = %v, want [opened_by title]: owner and team are the old version's assignee and group", got)
	}
	if own.AssignmentGroup != nil {
		t.Error("an outside user's record shows its assignment group")
	}
	other := shapeRecord(pol, x, rec, data(uuid.New()), oldFixed)
	if got := keys(other.Data); !slices.Equal(got, []string{"title"}) {
		t.Errorf("old record with another requester = %v, want [title]: opened_by is readable only as the caller's own id", got)
	}
	seen := shapeRecord(maskPolicy("other"), staff, rec, data(x.PrincipalID), oldFixed)
	if got := keys(seen.Data); !slices.Equal(got, []string{"opened_by", "owner", "team", "title"}) || seen.AssignmentGroup == nil {
		t.Errorf("staff old record = %v (group %v): staff shaping changed", got, seen.AssignmentGroup)
	}
}
