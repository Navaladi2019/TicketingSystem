package authz

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

func TestOpsOf(t *testing.T) {
	me := identity.Principal{TenantID: uuid.New(), PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}
	shape := NewRecordShape{InitialState: "new", FixedColumns: map[string]string{
		"state": metadata.ColumnState, "requester": metadata.ColumnRequesterID,
	}}
	state := func(v string) Node {
		return Node{Cmp: &Cond{Column: metadata.ColumnState, Op: CondEq, Values: []string{v}}}
	}
	self := func(col string) Node { return Node{Cmp: &Cond{Column: col, Op: CondEq, Caller: CallerSelf}} }
	shared := Node{Shared: true}
	not := func(n Node) Node { return Node{Not: &n} }
	mine := Node{MemberOf: &MemberOf{Users: []uuid.UUID{me.PrincipalID}}}
	grant := func(when Node, ops ...string) NamedPolicy {
		return NamedPolicy{Name: "p" + ops[0], Ops: ops, When: when}
	}

	for _, tc := range []struct {
		name     string
		policies []NamedPolicy
		want     []string
	}{
		{"no policy grants nothing", nil, []string{}},
		{"all ops", []NamedPolicy{grant(mine, OpRead, OpWrite, OpInternal)}, []string{"read", "create", "write", "internal"}},
		{"read only", []NamedPolicy{grant(mine, OpRead)}, []string{"read"}},
		{"someone else", []NamedPolicy{grant(Node{MemberOf: &MemberOf{Users: []uuid.UUID{uuid.New()}}}, OpRead, OpWrite)}, []string{}},
		{"write without read is create only", []NamedPolicy{grant(mine, OpWrite)}, []string{"create"}},
		{"internal without read is nothing", []NamedPolicy{grant(mine, OpInternal)}, []string{}},
		{"write in a later state is not create", []NamedPolicy{grant(mine, OpRead), grant(state("closed"), OpWrite)}, []string{"read", "write"}},
		{"write in the initial state", []NamedPolicy{grant(state("new"), OpWrite)}, []string{"create"}},
		{"a new record has no shares", []NamedPolicy{grant(mine, OpRead), grant(shared, OpWrite)}, []string{"read", "write"}},
		{"not shared holds on a new record", []NamedPolicy{grant(not(shared), OpWrite)}, []string{"create"}},
		{"a mapped column may be the caller", []NamedPolicy{grant(self(metadata.ColumnRequesterID), OpWrite)}, []string{"create"}},
		{"an unmapped column is NULL", []NamedPolicy{grant(self(metadata.ColumnAssigneeID), OpWrite)}, []string{}},
		{"all with one impossible child", []NamedPolicy{grant(Node{All: []Node{self(metadata.ColumnRequesterID), shared}}, OpWrite)}, []string{}},
		{"any with one possible child", []NamedPolicy{grant(Node{Any: []Node{shared, state("new")}}, OpWrite)}, []string{"create"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pol := &Policy{Document: Document{Policies: tc.policies}}
			if got := opsOf(pol, me, shape); !slices.Equal(got, tc.want) {
				t.Errorf("opsOf = %v, want %v", got, tc.want)
			}
		})
	}
	if got := opsOf(nil, me, shape); len(got) != 0 {
		t.Errorf("opsOf(nil) = %v, want none", got)
	}
}
