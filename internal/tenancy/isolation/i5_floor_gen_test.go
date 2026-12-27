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

// i5External is p as an outside user who signed in by method: its id, and no
// groups.
func i5External(p identity.Principal, method string) identity.Principal {
	return identity.Principal{TenantID: p.TenantID, PrincipalID: p.PrincipalID, Kind: identity.PrincipalKindExternal, ExternalMethod: method}
}

// i5Methods are the methods of a case's external callers, in turn: customers
// and guests, one of them with its method lost.
func i5Methods() []string { return []string{"email", "guest", "oidc", ""} }

// i5FloorCases are the wide documents an external caller must not be able to
// use, then the format-2 run's, for each case's first n principals as external
// callers.
func i5FloorCases(w *i5World, cases []i5F2Case, n int) []i5F2Case {
	external := func(ps []identity.Principal) []identity.Principal {
		out := make([]identity.Principal, 0, n)
		for i, p := range ps[:n] {
			out = append(out, i5External(p, i5Methods()[i%len(i5Methods())]))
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

// TestI5FloorAllowsMatchesTheReference: on every op, every document and every
// record, an external caller gets what the reference says, and only on records
// it requested.
func TestI5FloorAllowsMatchesTheReference(t *testing.T) {
	i5Quiet(t)
	w, cases := i5F2Generate(i5DefaultSeed)
	granted, refused, named := 0, 0, 0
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
					case got && i5Guest(p) && (row.CreatedBy == nil || *row.CreatedBy != p.PrincipalID):
						t.Fatalf("doc #%d principal #%d %s record %s: a guest got a record it did not raise", ci, ki, op, row.ID)
					case got:
						granted++
						if !i5Guest(p) && (row.CreatedBy == nil || *row.CreatedBy != p.PrincipalID) {
							named++
						}
					case asStaff:
						refused++
					}
				}
			}
		}
	}
	if granted == 0 || refused == 0 || named == 0 {
		t.Fatalf("%d granted (%d to a customer who did not raise it), %d refused that staff would get: the run does not discriminate", granted, named, refused)
	}
	t.Logf("%d granted; %d refused by the floor alone", granted, refused)
}

// i5Guest reports whether p has the guest's floor.
func i5Guest(p identity.Principal) bool {
	return p.Kind == identity.PrincipalKindExternal && p.ExternalMethod != "email" && p.ExternalMethod != "oidc"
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
		{"a customer's own record", me, identity.PrincipalKindExternal, authz.OpRead, &me, true},
		{"another's record", me, identity.PrincipalKindExternal, authz.OpRead, &other, false},
		{"no requester", me, identity.PrincipalKindExternal, authz.OpRead, nil, false},
		{"internal on own", me, identity.PrincipalKindExternal, authz.OpInternal, &me, false},
		{"no id", uuid.Nil, identity.PrincipalKindExternal, authz.OpRead, nil, false},
		{"staff", me, identity.PrincipalKindUser, authz.OpRead, &other, true},
		{"kind unset", me, "", authz.OpRead, &me, false},
		{"kind unknown", me, "guest", authz.OpRead, &me, false},
	} {
		if got := i5Reference(pol, identity.Principal{PrincipalID: tc.id, Kind: tc.kind, ExternalMethod: "email"}, tc.op, authz.Row{State: "open", RequesterID: tc.requester}); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	for _, tc := range []struct {
		name, method string
		creator      *uuid.UUID
		want         bool
	}{
		{"a customer, raised by staff", "oidc", &other, true},
		{"a guest, raised by them", "guest", &me, true},
		{"a guest, raised by staff", "guest", &other, false},
		{"a guest, raised by nobody known", "guest", nil, false},
		{"no method, raised by staff", "", &other, false},
	} {
		p := identity.Principal{PrincipalID: me, Kind: identity.PrincipalKindExternal, ExternalMethod: tc.method}
		if got := i5Reference(pol, p, authz.OpRead, authz.Row{State: "open", RequesterID: &me, CreatedBy: tc.creator}); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}
