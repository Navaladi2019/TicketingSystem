package isolation

// The I5 agreement for external callers (ADR-017 D1, D8; TICK-1513, CI-X3):
// the format-2 run's documents, each checked for the same people as outside
// users. The database half is i5_floor_isolation_test.go.

import (
	"slices"
	"strconv"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// i5External is p as an outside user: its id, and no groups.
func i5External(p identity.Principal) identity.Principal {
	return identity.Principal{TenantID: p.TenantID, PrincipalID: p.PrincipalID, Kind: identity.PrincipalKindExternal}
}

// i5FloorCases are the wide documents an external caller must not be able to
// use, then the format-2 run's, for each case's first n principals as external
// callers.
func i5FloorCases(w *i5World, cases []i5F2Case, n int) []i5F2Case {
	external := func(ps []identity.Principal) []identity.Principal {
		out := make([]identity.Principal, 0, n)
		for _, p := range ps[:n] {
			out = append(out, i5External(p))
		}
		return out
	}
	self := authz.Node{Cmp: &authz.Cond{Column: "assignee_id", Op: authz.CondEq, Caller: authz.CallerSelf}}
	everyone := i5True()
	shared, under := authz.Node{Shared: true}, authz.Node{Under: &authz.Under{Caller: true}}
	named := authz.Node{MemberOf: &authz.MemberOf{Users: slices.Clone(w.Users), Groups: slices.Clone(w.Groups)}}
	notUnder := authz.Node{Not: &under}
	out := make([]i5F2Case, 0, len(cases)+8)
	for _, whens := range [][]authz.Node{{everyone}, {everyone, self}, {named}, {shared}, {under}, {notUnder}, {self, shared, under},
		{{Any: []authz.Node{self, shared, notUnder}}}} {
		doc := authz.Document{Format: authz.FormatV2, Conditions: []authz.Condition{}}
		for i, when := range whens {
			doc.Policies = append(doc.Policies, authz.NamedPolicy{Name: "wide" + strconv.Itoa(i), Ops: []string{authz.OpRead, authz.OpWrite, authz.OpInternal}, When: when})
		}
		out = append(out, i5F2Case{Policy: &authz.Policy{EntityDefinitionID: w.Definition, Version: 1, Document: doc},
			Principals: external(cases[0].Principals), World: w, boundMemo: &sync.Map{}})
	}
	for _, c := range cases {
		out = append(out, i5F2Case{Policy: c.Policy, Prev: c.Prev, Principals: external(c.Principals), World: w, boundMemo: &sync.Map{}})
	}
	return out
}

// i5FloorMutants are the ADR's two mutants as list compilers. Each reads the
// plan the same person has as staff.
func i5FloorMutants() map[string]i5F2Compiler {
	staff := func(p identity.Principal) identity.Principal {
		p.Kind = identity.PrincipalKindUser
		return p
	}
	return map[string]i5F2Compiler{
		"floor_removed": func(c *i5F2Case, p identity.Principal, alias string, argBase int) (string, []any) {
			return authz.CompileRead(c.bound(staff(p)), staff(p), alias, argBase)
		},
		// A list with AllRows set drops the access predicate, so a floor
		// applied after it narrows nothing.
		"floor_after_all_rows": func(c *i5F2Case, p identity.Principal, alias string, argBase int) (string, []any) {
			if authz.ReadList(c.bound(staff(p)), staff(p), alias, argBase).AllRows {
				return "true", nil
			}
			return authz.CompileRead(c.bound(p), p, alias, argBase)
		},
	}
}

// TestI5FloorAllowsMatchesTheReference: on every op, every document and every
// record, an external caller gets what the reference says, and only on records
// it requested.
func TestI5FloorAllowsMatchesTheReference(t *testing.T) {
	i5Quiet(t)
	w, cases := i5F2Generate(i5DefaultSeed)
	granted, refused := 0, 0
	for ci, c := range i5FloorCases(w, cases, i5F2UnitPrincipals) {
		for ki, p := range c.Principals {
			staff := p
			staff.Kind = identity.PrincipalKindUser
			for _, rec := range w.Records {
				row := rec.row(p)
				for _, op := range []string{authz.OpRead, authz.OpWrite, authz.OpInternal} {
					_, _, got := authz.Allows(c.bound(p), p, op, row)
					if want := i5Reference(c.Policy, p, op, row); got != want {
						t.Fatalf("doc #%d principal #%d %s record %s: Allows %v, reference %v", ci, ki, op, row.ID, got, want)
					}
					switch _, _, asStaff := authz.Allows(c.bound(staff), staff, op, row); {
					case got && (op == authz.OpInternal || row.RequesterID == nil || *row.RequesterID != p.PrincipalID):
						t.Fatalf("doc #%d principal #%d %s record %s: an external caller got a record it did not request, or internal", ci, ki, op, row.ID)
					case got:
						granted++
					case asStaff:
						refused++
					}
				}
			}
		}
	}
	if granted == 0 || refused == 0 {
		t.Fatalf("%d granted, %d refused that staff would get: the run does not discriminate", granted, refused)
	}
	t.Logf("%d granted; %d refused by the floor alone", granted, refused)
}

// TestI5FloorListIsOneTerm: every external list is one term, never AllRows.
func TestI5FloorListIsOneTerm(t *testing.T) {
	i5Quiet(t)
	w, cases := i5F2Generate(i5DefaultSeed)
	for ci, c := range i5FloorCases(w, cases, i5F2UnitPrincipals) {
		for ki, p := range c.Principals {
			if err := i5FloorListFault(authz.ReadList(c.bound(p), p, "r", 2)); err != "" {
				t.Fatalf("doc #%d principal #%d: %s", ci, ki, err)
			}
		}
	}
}

// i5FloorListFault is what is wrong with an external caller's list, or "".
func i5FloorListFault(lr authz.ListRead) string {
	switch {
	case lr.AllRows:
		return "AllRows is true"
	case len(lr.Branches)+len(lr.CountBranches) > 0:
		return "the list has branches"
	case lr.Where == "" || lr.CountWhere == "":
		return "a list term is empty"
	}
	return ""
}

func TestI5ReferenceKnowsTheFloor(t *testing.T) {
	me, other := uuid.MustParse("0e000000-0000-4000-8000-0000000000e1"), uuid.MustParse("0e000000-0000-4000-8000-0000000000e2")
	pol := &authz.Policy{Document: authz.Document{Format: 2, Policies: []authz.NamedPolicy{{Name: "p", Ops: []string{authz.OpRead, authz.OpInternal}, When: i5True()}}}}
	for _, tc := range []struct {
		name      string
		id        uuid.UUID
		kind, op  string
		requester *uuid.UUID
		want      bool
	}{
		{"own record", me, identity.PrincipalKindExternal, authz.OpRead, &me, true},
		{"another's record", me, identity.PrincipalKindExternal, authz.OpRead, &other, false},
		{"no requester", me, identity.PrincipalKindExternal, authz.OpRead, nil, false},
		{"internal on own", me, identity.PrincipalKindExternal, authz.OpInternal, &me, false},
		{"no id", uuid.Nil, identity.PrincipalKindExternal, authz.OpRead, nil, false},
		{"staff", me, identity.PrincipalKindUser, authz.OpRead, &other, true},
		{"kind unset", me, "", authz.OpRead, &me, false},
		{"kind unknown", me, "guest", authz.OpRead, &me, false},
	} {
		if got := i5Reference(pol, identity.Principal{PrincipalID: tc.id, Kind: tc.kind}, tc.op, authz.Row{State: "open", RequesterID: tc.requester}); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}
