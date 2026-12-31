package authz

import (
	"slices"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// PolicyColumns returns, sorted, the fixed columns the policy name of pol can
// read of a record, through its named conditions too: what someone learns
// about who sees the policy's yes or no. A record's shares are no column. It
// returns false when that cannot be told: pol is nil or has no such policy, or
// an expression has a ref to nothing or to itself, or a node of no known kind.
func PolicyColumns(pol *Policy, name string) ([]string, bool) {
	if pol == nil {
		return nil, false
	}
	i := slices.IndexFunc(pol.Document.Policies, func(np NamedPolicy) bool { return np.Name == name })
	if i < 0 {
		return nil, false
	}
	w := columnWalk{conditions: pol.Document.Conditions, state: map[string]walkState{}}
	if !w.node(pol.Document.Policies[i].When) {
		return nil, false
	}
	slices.Sort(w.columns)
	return slices.Compact(w.columns), true
}

type walkState int

const (
	walkOpen walkState = iota + 1 // the condition is being walked: a ref to it is a cycle
	walkDone
)

type columnWalk struct {
	conditions []Condition
	state      map[string]walkState
	columns    []string
}

func (w *columnWalk) node(n Node) bool {
	switch n.Kind() {
	case NodeAll:
		return w.nodes(n.All)
	case NodeAny:
		return w.nodes(n.Any)
	case NodeNot:
		return w.node(*n.Not)
	case NodeRef:
		return w.ref(n.Ref)
	case NodeCmp:
		w.columns = append(w.columns, n.Cmp.Column)
		return true
	case NodeUnder:
		w.columns = append(w.columns, metadata.ColumnOrgUnitID)
		return true
	case NodeMemberOf, NodeShared:
		return true
	}
	return false
}

func (w *columnWalk) nodes(list []Node) bool {
	return !slices.ContainsFunc(list, func(n Node) bool { return !w.node(n) })
}

func (w *columnWalk) ref(name string) bool {
	if s := w.state[name]; s != 0 {
		return s == walkDone
	}
	i := slices.IndexFunc(w.conditions, func(c Condition) bool { return c.Name == name })
	if i < 0 {
		return false
	}
	w.state[name] = walkOpen
	if !w.node(w.conditions[i].Expr) {
		return false
	}
	w.state[name] = walkDone
	return true
}
