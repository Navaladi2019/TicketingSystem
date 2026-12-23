package authz_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// seededDefault is the default incident ACL seed.sh publishes (admins,
// service desk, requester, requester while new), with g1 as admins and g2
// as the service desk.
func seededDefault(t *testing.T) *authz.Policy {
	t.Helper()
	doc, err := authz.Decode([]byte(`{"format":2,"conditions":[],"policies":[
	 {"name":"default_admins","ops":["read","write"],"when":{"all":[{"any":[{"member_of":{"groups":["` + g1().String() + `"]}}]}]}},
	 {"name":"default_service_desk","ops":["read","write"],"when":{"all":[{"any":[{"member_of":{"groups":["` + g2().String() + `"]}}]},
	   {"cmp":{"column":"assignment_group_id","op":"in","caller":"my_groups"}}]}},
	 {"name":"default_requester","ops":["read"],"when":{"all":[{"any":[{"cmp":{"column":"requester_id","op":"eq","caller":"self"}}]}]}},
	 {"name":"default_requester_new","ops":["read","write"],"when":{"all":[{"any":[{"cmp":{"column":"requester_id","op":"eq","caller":"self"}}]},
	   {"cmp":{"column":"state","op":"eq","values":["new"]}}]}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	return &authz.Policy{Version: 1, Document: doc}
}

// TICK-1231: AllRows is true only when a read policy admits every row for
// the caller. Under the seeded ACL the admin reads every incident although
// the requester policies still render a term, so the admin's list is not
// narrowed; the service desk and a requester are.
func TestReadListAllRows(t *testing.T) {
	who := func(groups ...uuid.UUID) identity.Principal {
		return identity.Principal{TenantID: tenant(), PrincipalID: caller(), Kind: identity.PrincipalKindUser, Groups: groups}
	}
	seeded := seededDefault(t)
	for _, tc := range []struct {
		name string
		pol  *authz.Policy
		p    identity.Principal
		want bool
	}{
		{"seeded, admin", seeded, who(g1()), true},
		{"seeded, admin and service desk", seeded, who(g1(), g2()), true},
		{"seeded, service desk", seeded, who(g2()), false},
		{"seeded, requester only", seeded, who(), false},
		{"seeded, a principal with no id", seeded, identity.Principal{TenantID: tenant(), Kind: identity.PrincipalKindUser}, false},
		{"everyone rule beside a requester rule", pol(rw("all", everyone()), rw("mine", authz.Subject{Requester: true})), me(), true},
		{"write-only everyone rule", pol(authz.Rule{ID: "w", Ops: []string{authz.OpWrite}, Who: everyone()}), me(), false},
		{"no rule can match", pol(), me(), false},
		{"nil policy", nil, me(), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lr := authz.ReadList(tc.pol, tc.p, "r", 2)
			if lr.AllRows != tc.want {
				t.Errorf("AllRows = %v, want %v (where %q, branches %q)", lr.AllRows, tc.want, lr.Where, lr.Branches)
			}
			shaped := authz.ReadListShaped(tc.pol, tc.p, "r", 2, authz.FixedListShapes(authz.ShapeRecords))
			if shaped.AllRows != tc.want {
				t.Errorf("shaped AllRows = %v, want %v", shaped.AllRows, tc.want)
			}
		})
	}
	// The bug's shape: the admin's read still renders the requester terms,
	// which the old SQL-text heuristic took for narrowing.
	if lr := authz.ReadList(seeded, who(g1()), "r", 2); len(lr.Args) == 0 {
		t.Errorf("admin read binds no argument (where %q): the fixture no longer has the bug's shape", lr.Where)
	}
}
