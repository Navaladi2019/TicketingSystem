package server

import (
	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/read"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// outsideHistory is an outside user's view of a record's replayed history
// (ADR-017-E1 E1-7), applied before paging so that a short page gives
// nothing away:
//
//   - each record entry's before and after keep only what the caller may
//     read (authz.Shape with the bound lists), and then lose every person
//     field by the names any version of the type used (people, from
//     entitytypes.Store.PersonFields): an entry stores its payload under the
//     names of the version it was written under, which a later version may
//     have renamed or reused. A field ever mapped to the assignee or the
//     group is removed; one ever mapped to the requester is null unless it
//     holds the caller's own id;
//   - an entry with nothing visible left is dropped: a create whose after is
//     empty, an update that changed nothing the caller may see, and an entry
//     whose payload cannot be rebuilt;
//   - comment and link entries stay: historyRelated has already limited them
//     to the ones the caller may see, and they carry no person id.
//
// The changes it returns carry the shaped payloads; changes itself is not
// modified.
func outsideHistory(changes []read.Change, pol *authz.Policy, p identity.Principal, people map[string]string) []read.Change {
	out := make([]read.Change, 0, len(changes))
	for _, c := range changes {
		if st := c.Entry.SubjectType; st == "comment" || st == "record_link" {
			out = append(out, c)
			continue
		}
		if !c.Known {
			continue
		}
		after := outsidePayload(authz.Shape(pol, p, c.After), p, people)
		if c.Before == nil {
			if len(after) == 0 {
				continue
			}
		} else {
			before := outsidePayload(authz.Shape(pol, p, c.Before), p, people)
			if len(ChangedPaths(before, after)) == 0 {
				continue
			}
			c.Before = before
		}
		c.After = after
		out = append(out, c)
	}
	return out
}

// outsidePayload removes from m, in place, what no outside user sees in a
// history payload: the org unit column, the fields people maps to the
// assignee or the group, and any requester field's value but the caller's
// own id (made null). m is a copy authz.Shape made.
func outsidePayload(m map[string]any, p identity.Principal, people map[string]string) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	delete(m, metadata.ColumnOrgUnitID)
	for prop, col := range people {
		v, ok := m[prop]
		if !ok {
			continue
		}
		switch col {
		case metadata.ColumnAssigneeID, metadata.ColumnAssignmentGroupID:
			delete(m, prop)
		case metadata.ColumnRequesterID:
			if v != p.PrincipalID.String() {
				m[prop] = nil
			}
		}
	}
	return m
}

// historyActor is the actor id a history entry shows p: the entry's own for
// staff; for an outside user, only the caller's own id, never a staff
// member's or another person's (E1-7), so a staff change shows no actor.
func historyActor(actor *uuid.UUID, p identity.Principal) *uuid.UUID {
	if p.Kind != identity.PrincipalKindExternal || actor == nil || *actor == p.PrincipalID {
		return actor
	}
	return nil
}
