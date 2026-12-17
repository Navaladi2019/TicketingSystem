package authz

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// The change classifier (ADR-012-A1 A1-6, PLAN-013-A1 C1, TICK-1418).
//
// ClassifyChange says whether publishing new over old can only take access
// away (narrowing) or might give someone access they did not have (widening).
// It reads the two prepared documents and masks only: no record, no group
// membership, no database. It fails closed: whatever it cannot prove
// narrowing is widening, with reason undecidable when nothing more precise
// applies.
//
// Policies are allow-only and OR per op, and masks on a field combine by AND
// (mask.go). So new is narrowing when every new policy matches one old policy
// that grants at least as much, and every old mask is covered by a new mask
// that admits no one the old one did not. New policy P matches old policy Q
// when:
//
//   - P's ops are a subset of Q's;
//   - P's when is Q's, or all[Q.when, extra...]: every top-level conjunct of Q
//     is a conjunct of P, or, for a conjunct that is a set of subjects
//     (groups, users, requester, assignee, shared), P has a subset of it;
//   - for transition, P's to is a subset of Q's (ADR-010-A6);
//   - for write, P's fields are a subset of Q's, where none means every field
//     (ADR-010-A7 A7-9).
//
// The comparison is on a normal form with every ref expanded and member_of, a
// cmp's values and an under's units written as the any of their single
// members, so id lists compare as sets, a ref equals its inlined condition,
// and a policy's name is never read. There is no hierarchy expansion: a group
// never implies another. The match is sound, never complete, and is kept to
// what A1-6 accepts: other changes that are narrowing in fact (a shorter list
// of states, two old policies merged into one) are called widening (R2).
//
// An old policy the save-time checks void (a stored version older than a
// lowered cap, an unresolved ref) grants nothing, so it never matches.

// ChangeKind is the class of a change.
type ChangeKind string

// The change kinds.
const (
	// ChangeInitial is the first version of an entity type's access: old is
	// nil. Whether it is exempt from approval is the caller's decision, made
	// under the definition lock (have == 0), not this function's.
	ChangeInitial ChangeKind = "initial"
	// ChangeNarrowing can only take access away (or changes nothing).
	ChangeNarrowing ChangeKind = "narrowing"
	// ChangeWidening may give someone access they did not have.
	ChangeWidening ChangeKind = "widening"
)

// The reason codes of a widening change (contract C1).
const (
	// ReasonPolicyAdded: a new policy has no old counterpart (see
	// counterpart).
	ReasonPolicyAdded = "policy_added"
	// ReasonOpAdded: the counterpart of a new policy does not grant the op,
	// or (Op write) the policy writes a field, Field, or every field, the
	// counterpart does not.
	ReasonOpAdded = "op_added"
	// ReasonConditionRelaxed: a non-subject conjunct of the counterpart's when
	// was dropped, or gained alternatives.
	ReasonConditionRelaxed = "condition_relaxed"
	// ReasonTransitionToAdded: a transition policy names a target state its
	// counterpart does not.
	ReasonTransitionToAdded = "transition_to_added"
	// ReasonSubjectAdded: every non-subject conjunct of the counterpart still
	// holds, so the subject set grew (a group, a user, or a requester,
	// assignee or shared member).
	ReasonSubjectAdded = "subject_added"
	// ReasonMaskRemoved: a field keeps some mask, but fewer than before, and
	// an old mask on it is no longer covered.
	ReasonMaskRemoved = "mask_removed"
	// ReasonMaskRelaxed: a field keeps as many masks, but an old mask is not
	// covered: a read or write subject set grew.
	ReasonMaskRelaxed = "mask_relaxed"
	// ReasonMaskPropertyDropped: a field that was masked has no mask at all.
	ReasonMaskPropertyDropped = "mask_property_dropped"
	// ReasonUndecidable: the classifier cannot prove the part narrowing: a
	// condition changed in a way A1-6 does not compare, or a document it
	// cannot normalize.
	ReasonUndecidable = "undecidable"
)

// ChangeReason is one reason a change is widening. Pointer is a JSON pointer
// into the publish body of new: /rules/policies/3/to/1 (/rules/3/to/1 for a
// format-1 body), /masks/2, or /masks for a mask that is gone. Op names the op
// and Field the field (a masked property, or a write field), when relevant.
// It never carries an id or a value from either document.
type ChangeReason struct {
	Code    string `json:"code"`
	Pointer string `json:"pointer"`
	Op      string `json:"op,omitempty"`
	Field   string `json:"field,omitempty"`
}

// Change is the class of a change and, when it is widening, every reason,
// sorted by pointer then code. Reasons is empty unless Kind is widening.
type Change struct {
	Kind    ChangeKind
	Reasons []ChangeReason
}

// classifyBudget bounds the normal-form nodes one classification builds (refs
// to refs expand exponentially). Above it, the policy being expanded is
// undecidable: the classifier answers in bounded time and fails closed.
const classifyBudget = 1 << 20

// errUndecidable is a document the classifier cannot put in normal form, or a
// budget exhausted.
var errUndecidable = errors.New("authz: change undecidable")

// ClassifyChange classifies publishing new over old (A1-6). old == nil is the
// first version (initial). new == nil is widening, undecidable.
func ClassifyChange(old, new *Prepared) Change {
	if old == nil {
		return Change{Kind: ChangeInitial}
	}
	if new == nil {
		return widening([]ChangeReason{{Code: ReasonUndecidable}})
	}
	c := &classifier{budget: classifyBudget, at: new.policiesAt()}
	reasons := c.policies(old.Document, new.Document)
	reasons = append(reasons, c.masks(old.MaskList, new.MaskList)...)
	if len(reasons) == 0 {
		return Change{Kind: ChangeNarrowing}
	}
	return widening(reasons)
}

func widening(rs []ChangeReason) Change {
	slices.SortFunc(rs, func(a, b ChangeReason) int {
		return cmpJoin(a.Pointer, b.Pointer, a.Code, b.Code, a.Op, b.Op, a.Field, b.Field)
	})
	return Change{Kind: ChangeWidening, Reasons: slices.Compact(rs)}
}

func cmpJoin(pairs ...string) int {
	for i := 0; i+1 < len(pairs); i += 2 {
		if x := strings.Compare(pairs[i], pairs[i+1]); x != 0 {
			return x
		}
	}
	return 0
}

// classifier is one classification: its remaining budget and the pointer of
// the new body's policy list.
type classifier struct {
	budget int
	at     string
}

func (c *classifier) spend() bool {
	c.budget--
	return c.budget >= 0
}

// cpol is one policy in normal form; when is nil when it has none (invalid).
type cpol struct {
	name   string
	ops    []string
	to     []string
	fields []string
	when   *cnode
}

func (c *classifier) normalizePolicies(d Document, voided func(i int) bool) ([]cpol, []int) {
	conds := make(map[string]Node, len(d.Conditions))
	for _, cd := range d.Conditions {
		conds[cd.Name] = cd.Expr
	}
	out := make([]cpol, len(d.Policies))
	var bad []int
	for i, p := range d.Policies {
		out[i] = cpol{name: p.Name, ops: p.Ops, to: p.To, fields: p.Fields}
		if voided(i) {
			bad = append(bad, i)
			continue
		}
		w, err := c.normalize(p.When, conds, map[string]bool{})
		if err != nil {
			bad = append(bad, i)
			continue
		}
		out[i].when = w
	}
	return out, bad
}

// invalidPolicies is the set of policies of d that the save-time checks
// refuse or the planner voids: they grant nothing. A problem outside a policy
// (a condition, the policy count) voids every policy. The planner is asked too
// because a stored document is decoded, not prepared again, so it can hold
// what only the planner voids. It probes: with no caller bound, every under
// leaf would otherwise count as void.
func invalidPolicies(d Document) func(i int) bool {
	ck := checkDocument(d)
	all := false
	bad := map[int]bool{}
	for _, p := range ck.problems {
		rest, ok := strings.CutPrefix(p.Pointer, "/policies/")
		if !ok {
			all = true
			continue
		}
		seg, _, _ := strings.Cut(rest, "/")
		n, err := strconv.Atoi(seg)
		if err != nil {
			all = true
			continue
		}
		bad[n] = true
	}
	pl := newPlanner(d, identity.Principal{})
	pl.probe = true
	for i, np := range d.Policies {
		if pl.policy(np).err != nil {
			bad[i] = true
		}
	}
	return func(i int) bool { return all || bad[i] }
}

// policies returns the reasons new's policies are not covered by old's.
func (c *classifier) policies(old, new Document) []ChangeReason {
	olds, _ := c.normalizePolicies(old, invalidPolicies(old))
	news, bad := c.normalizePolicies(new, invalidPolicies(new))
	var out []ChangeReason
	for _, i := range bad {
		out = append(out, ChangeReason{Code: ReasonUndecidable, Pointer: c.ptr(i)})
	}
	for i, p := range news {
		if p.when == nil || slices.ContainsFunc(olds, func(q cpol) bool { return covers(q, p) }) {
			continue
		}
		out = append(out, c.why(olds, p, i)...)
	}
	return out
}

func (c *classifier) ptr(i int, rest ...any) string {
	p := c.at + "/" + strconv.Itoa(i)
	for _, r := range rest {
		p += "/" + fmt.Sprint(r)
	}
	return p
}

// covers reports whether old policy q grants everything new policy p does
// (A1-6): the one test that decides narrowing.
func covers(q, p cpol) bool {
	return q.when != nil && within(p.ops, q.ops) && len(unmatched(q.when, p.when)) == 0 &&
		within(p.to, q.to) && (q.fields == nil || p.fields != nil && within(p.fields, q.fields))
}

// within reports whether every member of a is a member of b.
func within[T comparable](a, b []T) bool {
	return !slices.ContainsFunc(a, func(x T) bool { return !slices.Contains(b, x) })
}

// unmatched is the top-level conjuncts of old that no conjunct of new matches:
// none when new is old, or all[old, extra...].
func unmatched(old, new *cnode) []*cnode {
	var out []*cnode
	for _, k := range conjuncts(old) {
		if !slices.ContainsFunc(conjuncts(new), func(n *cnode) bool { return matches(k, n) }) {
			out = append(out, k)
		}
	}
	return out
}

// matches reports whether new conjunct n is old conjunct k, or a subset of it
// when both are sets of subjects.
func matches(k, n *cnode) bool {
	return n.key == k.key || isSubject(k) && isSubject(n) && within(members(n), members(k))
}

// counterpart is the old policy new policy p is explained against: one whose
// when covers p's and shares an op, else the one of p's name, else one with
// the same when; nil when there is none. It only picks reasons: the decision
// is already made, and never by name.
func counterpart(olds []cpol, p cpol) *cpol {
	for _, ok := range []func(q cpol) bool{
		func(q cpol) bool {
			return len(unmatched(q.when, p.when)) == 0 &&
				slices.ContainsFunc(p.ops, func(op string) bool { return slices.Contains(q.ops, op) })
		},
		func(q cpol) bool { return q.name == p.name },
		func(q cpol) bool { return q.when.key == p.when.key },
	} {
		if k := slices.IndexFunc(olds, func(q cpol) bool { return q.when != nil && ok(q) }); k >= 0 {
			return &olds[k]
		}
	}
	return nil
}

// why names the reasons new policy p (index i) is covered by no old policy. It
// always returns at least one.
func (c *classifier) why(olds []cpol, p cpol, i int) []ChangeReason {
	var out []ChangeReason
	q := counterpart(olds, p)
	if q == nil {
		for _, op := range p.ops {
			out = append(out, ChangeReason{Code: ReasonPolicyAdded, Pointer: c.ptr(i), Op: op})
		}
		return out
	}
	relaxed := whyWhen(q.when, p.when)
	for k, op := range p.ops {
		switch {
		case !slices.Contains(q.ops, op):
			out = append(out, ChangeReason{Code: ReasonOpAdded, Pointer: c.ptr(i, "ops", k), Op: op})
			continue
		case relaxed != "":
			out = append(out, ChangeReason{Code: relaxed, Pointer: c.ptr(i, "when"), Op: op})
		}
		switch op {
		case OpTransition:
			for k, s := range p.to {
				if !slices.Contains(q.to, s) {
					out = append(out, ChangeReason{Code: ReasonTransitionToAdded, Pointer: c.ptr(i, "to", k), Op: op})
				}
			}
		case OpWrite:
			if q.fields != nil && p.fields == nil {
				out = append(out, ChangeReason{Code: ReasonOpAdded, Pointer: c.ptr(i), Op: op})
			}
			for k, f := range p.fields {
				if q.fields != nil && !slices.Contains(q.fields, f) {
					out = append(out, ChangeReason{Code: ReasonOpAdded, Pointer: c.ptr(i, "fields", k), Op: op, Field: f})
				}
			}
		}
	}
	if len(out) == 0 {
		out = append(out, ChangeReason{Code: ReasonUndecidable, Pointer: c.ptr(i)})
	}
	return out
}

// whyWhen is the reason code for a new when that old does not cover, "" when
// it does.
func whyWhen(old, new *cnode) string {
	missing := unmatched(old, new)
	if len(missing) == 0 {
		return ""
	}
	// What new has in place of the missing conjuncts.
	added := unmatched(new, old)
	code := ReasonSubjectAdded
	for _, k := range missing {
		if isSubject(k) {
			continue
		}
		grown := slices.ContainsFunc(added, func(n *cnode) bool { return within(members(k), members(n)) })
		if grown || !slices.ContainsFunc(added, func(n *cnode) bool { return !isSubject(n) }) {
			return ReasonConditionRelaxed
		}
		code = ReasonUndecidable
	}
	return code
}

// masks returns the reasons new's masks do not cover old's: each old mask
// needs a new mask on its field whose read and write subjects are subsets of
// its own (masks on a field combine by AND, so one tighter mask suffices).
func (c *classifier) masks(old, new []Mask) []ChangeReason {
	count := func(ms []Mask, f string) int {
		n := 0
		for _, m := range ms {
			if m.Field == f {
				n++
			}
		}
		return n
	}
	var out []ChangeReason
	for _, m := range old {
		covered := slices.ContainsFunc(new, func(n Mask) bool {
			return n.Field == m.Field && subjectWithin(n.Read, m.Read) && subjectWithin(n.Write, m.Write)
		})
		if covered {
			continue
		}
		have := count(new, m.Field)
		switch {
		case have == 0:
			out = append(out, ChangeReason{Code: ReasonMaskPropertyDropped, Pointer: "/masks", Field: m.Field})
		case have < count(old, m.Field):
			out = append(out, ChangeReason{Code: ReasonMaskRemoved, Pointer: "/masks", Field: m.Field})
		default:
			k := slices.IndexFunc(new, func(n Mask) bool { return n.Field == m.Field })
			out = append(out, ChangeReason{Code: ReasonMaskRelaxed, Pointer: "/masks/" + strconv.Itoa(k), Field: m.Field})
		}
	}
	return out
}

// subjectWithin reports whether every member of a is a member of b: ids as
// sets, and the requester, assignee and shared flags as members.
func subjectWithin(a, b Subject) bool {
	return within(a.Groups, b.Groups) && within(a.Users, b.Users) &&
		(!a.Requester || b.Requester) && (!a.Assignee || b.Assignee) && (!a.Shared || b.Shared)
}

// cnode is an expression in the classifier's normal form: refs expanded,
// nested all (any) flattened into their parent, member_of, a cmp's values
// and an under's units split into the any of their single members. key is
// canonical: children sorted and without repeats, so equal keys mean equal
// expressions.
type cnode struct {
	op   byte // cAll, cAny, cNot, cLeaf
	kids []*cnode
	key  string
}

const (
	cAll  = 'A'
	cAny  = 'O'
	cNot  = 'N'
	cLeaf = 'L'
)

func leaf(key string) *cnode { return &cnode{op: cLeaf, key: key} }

// group builds an all or an any over kids, flattening children of the same
// kind and sorting by key. An all of one child is that child; so is an any.
// An any of none is false; an all of none never reaches here (the planner
// voids it, so the caller refuses it).
func group(op byte, kids []*cnode) *cnode {
	var flat []*cnode
	for _, k := range kids {
		if k.op == op {
			flat = append(flat, k.kids...)
		} else {
			flat = append(flat, k)
		}
	}
	slices.SortFunc(flat, func(a, b *cnode) int { return strings.Compare(a.key, b.key) })
	flat = slices.CompactFunc(flat, func(a, b *cnode) bool { return a.key == b.key })
	if len(flat) == 1 {
		return flat[0]
	}
	keys := make([]string, len(flat))
	for i, k := range flat {
		keys[i] = k.key
	}
	name := "all"
	if op == cAny {
		name = "any"
	}
	return &cnode{op: op, kids: flat, key: name + "(" + strings.Join(keys, ",") + ")"}
}

func anyOf(keys []string) *cnode {
	kids := make([]*cnode, len(keys))
	for i, k := range keys {
		kids[i] = leaf(k)
	}
	return group(cAny, kids)
}

func idKeys(prefix string, ids []uuid.UUID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = prefix + id.String()
	}
	return out
}

// normalize puts n in normal form, expanding refs through conds. stack holds
// the conditions being expanded, so a cycle is undecidable.
func (c *classifier) normalize(n Node, conds map[string]Node, stack map[string]bool) (*cnode, error) {
	if !c.spend() {
		return nil, errUndecidable
	}
	kids := func(ns []Node) ([]*cnode, error) {
		out := make([]*cnode, 0, len(ns))
		for _, k := range ns {
			x, err := c.normalize(k, conds, stack)
			if err != nil {
				return nil, err
			}
			out = append(out, x)
		}
		return out, nil
	}
	switch n.Kind() {
	case NodeAll:
		if len(n.All) == 0 {
			return nil, errUndecidable
		}
		ks, err := kids(n.All)
		if err != nil {
			return nil, err
		}
		return group(cAll, ks), nil
	case NodeAny:
		ks, err := kids(n.Any)
		if err != nil {
			return nil, err
		}
		return group(cAny, ks), nil
	case NodeNot:
		k, err := c.normalize(*n.Not, conds, stack)
		if err != nil {
			return nil, err
		}
		return &cnode{op: cNot, kids: []*cnode{k}, key: "not(" + k.key + ")"}, nil
	case NodeRef:
		expr, ok := conds[n.Ref]
		if !ok || stack[n.Ref] {
			return nil, errUndecidable
		}
		stack[n.Ref] = true
		defer delete(stack, n.Ref)
		return c.normalize(expr, conds, stack)
	case NodeMemberOf:
		keys := append(idKeys("g:", n.MemberOf.Groups), idKeys("u:", n.MemberOf.Users)...)
		if len(keys) == 0 {
			return nil, errUndecidable
		}
		return anyOf(keys), nil
	case NodeCmp:
		cd := n.Cmp
		if cd.Op != CondEq && cd.Op != CondIn {
			return nil, errUndecidable
		}
		if cd.Caller != "" {
			if len(cd.Values) > 0 {
				return nil, errUndecidable
			}
			return leaf("c:" + cd.Column + ":@" + cd.Caller), nil
		}
		keys := make([]string, len(cd.Values))
		for i, v := range cd.Values {
			keys[i] = "c:" + cd.Column + "=" + strconv.Quote(v)
		}
		return anyOf(keys), nil
	case NodeShared:
		return leaf("s"), nil
	case NodeUnder:
		if n.Under.Caller {
			return leaf("un:@"), nil
		}
		if len(n.Under.Units) == 0 {
			return nil, errUndecidable
		}
		return anyOf(idKeys("un:", n.Under.Units)), nil
	}
	return nil, errUndecidable
}

// conjuncts is n's top-level conjuncts: its children for an all, n otherwise.
func conjuncts(n *cnode) []*cnode {
	if n.op == cAll {
		return n.kids
	}
	return []*cnode{n}
}

// members is the keys of n's alternatives: its children for an any, n itself
// otherwise.
func members(n *cnode) []string {
	if n.op != cAny {
		return []string{n.key}
	}
	out := make([]string, len(n.kids))
	for i, k := range n.kids {
		out[i] = k.key
	}
	return out
}

// isSubject reports whether n is a set of subjects: every alternative names
// who the caller is (a group, a user, shared, or the caller-self comparisons
// a format-1 who converts to), not what the record holds.
func isSubject(n *cnode) bool {
	return !slices.ContainsFunc(members(n), func(key string) bool {
		return !strings.HasPrefix(key, "g:") && !strings.HasPrefix(key, "u:") && key != "s" &&
			key != "c:"+metadata.ColumnRequesterID+":@"+CallerSelf &&
			key != "c:"+metadata.ColumnAssigneeID+":@"+CallerSelf
	})
}
