package authz

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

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
// (mask.go). So new is narrowing when every grant of new is implied by some
// grant of old, and every old mask is covered by a new mask that admits no
// one the old one did not. The proof is per grant:
//
//   - for every op o of every new policy P, P's when implies the any of the
//     whens of the old policies granting o (P.when ⇒ any[Q.when…]): a match
//     with one old policy Q, as A6 states it, is the case of one, and since
//     grants OR per op, P may also be covered by several together;
//   - for transition, the same holds for each state of P.to over the old
//     policies whose to names it (A6: new to ⊆ old to);
//   - for write, the same holds for each field P lets its subject write
//     (nil: all) over the old policies whose fields cover it (A7, the fields
//     of the write policies union).
//
// P.when ⇒ Q.when is proved structurally, after expanding every ref, on a
// normal form where member_of, a cmp's value list and an under's unit list
// are the any of their single members (exactly their meaning: two-valued
// leaves, NULL false). So an id list compares as a set, requester, assignee
// and shared are members of the subject any, a policy's name is never read,
// a ref and its inlined condition are the same, and all[Q.when, extra…]
// implies Q.when. There is no hierarchy expansion: a group never implies
// another, a unit never implies its parent. The proof is sound, never
// complete: an equivalent rewrite it cannot see through is widening (R2).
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
	// ReasonPolicyAdded: a new policy grants an op and no old policy is its
	// counterpart (none has its name or an equal when).
	ReasonPolicyAdded = "policy_added"
	// ReasonOpAdded: the counterpart of a new policy does not grant the op,
	// or (Op write, Field set) a new write policy covers a field no old
	// write policy with an implied when covers.
	ReasonOpAdded = "op_added"
	// ReasonConditionRelaxed: the counterpart grants the op, but a non-
	// subject conjunct of its when is no longer implied (dropped, relaxed).
	ReasonConditionRelaxed = "condition_relaxed"
	// ReasonTransitionToAdded: a transition policy lets its subject move to a
	// state no old transition policy with an implied when names.
	ReasonTransitionToAdded = "transition_to_added"
	// ReasonSubjectAdded: the counterpart grants the op and every non-subject
	// conjunct still holds, so the subject set grew (a group, a user, or a
	// requester, assignee or shared member).
	ReasonSubjectAdded = "subject_added"
	// ReasonMaskRemoved: a field keeps some mask, but fewer than before, and
	// an old mask on it is no longer covered.
	ReasonMaskRemoved = "mask_removed"
	// ReasonMaskRelaxed: a field keeps as many masks, but an old mask is not
	// covered: a read or write subject set grew.
	ReasonMaskRelaxed = "mask_relaxed"
	// ReasonMaskPropertyDropped: a field that was masked has no mask at all.
	ReasonMaskPropertyDropped = "mask_property_dropped"
	// ReasonUndecidable: the classifier cannot prove the part narrowing (a
	// document it cannot normalize, or a proof above its budget).
	ReasonUndecidable = "undecidable"
)

// ChangeReason is one reason a change is widening. Pointer is a JSON pointer
// into the publish body of new: /rules/policies/3/to/1 (/rules/3/to/1 for a
// format-1 body), /masks/2, or /masks for a mask that is gone. Op names the op
// and Field the field (a masked property, or a write field), when relevant.
// It never carries an id or a value from either document.
type ChangeReason struct {
	Code    string
	Pointer string
	Op      string
	Field   string
}

// Change is the class of a change and, when it is widening, every reason,
// sorted by pointer then code. Reasons is empty unless Kind is widening.
type Change struct {
	Kind    ChangeKind
	Reasons []ChangeReason
}

// classifyBudget bounds the work of one classification (normal-form nodes
// built plus implication steps). Above it, the part being proved is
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
// refuse: they grant nothing (the planner voids them). A problem outside a
// policy (a condition, the policy count) voids every policy.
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
		if p.when == nil {
			continue
		}
		for _, op := range uniqueStrings(p.ops) {
			out = append(out, c.grant(olds, p, i, op)...)
		}
	}
	return out
}

func uniqueStrings(s []string) []string {
	out := slices.Clone(s)
	slices.Sort(out)
	return slices.Compact(out)
}

func (c *classifier) ptr(i int, rest ...any) string {
	p := c.at + "/" + strconv.Itoa(i)
	for _, r := range rest {
		p += "/" + fmt.Sprint(r)
	}
	return p
}

// grant returns the reasons op of new policy p (index i) is not covered.
func (c *classifier) grant(olds []cpol, p cpol, i int, op string) []ChangeReason {
	undecidable := []ChangeReason{{Code: ReasonUndecidable, Pointer: c.ptr(i), Op: op}}
	// covered proves p's when implies the any of the whens of the old
	// policies that grant op and pass keep: grants OR per op, so p may be
	// covered by several old policies together.
	covered := func(keep func(q cpol) bool) (bool, error) {
		var ws []*cnode
		for _, q := range olds {
			if q.when != nil && slices.Contains(q.ops, op) && keep(q) {
				ws = append(ws, q.when)
			}
		}
		if len(ws) == 0 {
			return false, nil
		}
		return c.implies(p.when, group(cAny, ws))
	}
	ok, err := covered(func(cpol) bool { return true })
	if err != nil {
		return undecidable
	}
	if !ok {
		return []ChangeReason{c.why(olds, p, i, op)}
	}
	var out []ChangeReason
	check := func(keep func(q cpol) bool, r ChangeReason) bool {
		ok, err := covered(keep)
		if err != nil {
			out = undecidable
			return false
		}
		if !ok {
			out = append(out, r)
		}
		return true
	}
	switch op {
	case OpTransition:
		for k, s := range p.to {
			if !check(func(q cpol) bool { return slices.Contains(q.to, s) },
				ChangeReason{Code: ReasonTransitionToAdded, Pointer: c.ptr(i, "to", k), Op: op}) {
				return out
			}
		}
	case OpWrite:
		if p.fields == nil {
			check(func(q cpol) bool { return q.fields == nil }, ChangeReason{Code: ReasonOpAdded, Pointer: c.ptr(i), Op: op})
			break
		}
		for k, f := range p.fields {
			if !check(func(q cpol) bool { return q.fields == nil || slices.Contains(q.fields, f) },
				ChangeReason{Code: ReasonOpAdded, Pointer: c.ptr(i, "fields", k), Op: op, Field: f}) {
				return out
			}
		}
	}
	return out
}

// why names the reason op of p is matched by no old policy. It only picks the
// code: the decision (widening) is already made, by content alone. The
// counterpart is the old policy of the same name, else the first whose when
// is equal to p's.
func (c *classifier) why(olds []cpol, p cpol, i int, op string) ChangeReason {
	var cp *cpol
	for k := range olds {
		if olds[k].when != nil && olds[k].name == p.name {
			cp = &olds[k]
			break
		}
	}
	if cp == nil {
		for k := range olds {
			if olds[k].when != nil && olds[k].when.key == p.when.key {
				cp = &olds[k]
				break
			}
		}
	}
	if cp == nil {
		return ChangeReason{Code: ReasonPolicyAdded, Pointer: c.ptr(i), Op: op}
	}
	if !slices.Contains(cp.ops, op) {
		k := slices.Index(p.ops, op)
		return ChangeReason{Code: ReasonOpAdded, Pointer: c.ptr(i, "ops", k), Op: op}
	}
	// The counterpart grants op, so its when is not implied. If every one of
	// its non-subject conjuncts still is, the subject set grew.
	for _, k := range conjuncts(cp.when) {
		if isSubject(k) {
			continue
		}
		ok, err := c.implies(p.when, k)
		if err != nil || !ok {
			return ChangeReason{Code: ReasonConditionRelaxed, Pointer: c.ptr(i, "when"), Op: op}
		}
	}
	return ChangeReason{Code: ReasonSubjectAdded, Pointer: c.ptr(i, "when"), Op: op}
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
	return idsWithin(a.Groups, b.Groups) && idsWithin(a.Users, b.Users) &&
		(!a.Requester || b.Requester) && (!a.Assignee || b.Assignee) && (!a.Shared || b.Shared)
}

func idsWithin(a, b []uuid.UUID) bool {
	for _, id := range a {
		if !slices.Contains(b, id) {
			return false
		}
	}
	return true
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

// implies reports whether a ⇒ b is proved: on every row and for every caller
// where a holds, b holds. false means not proved, never "proved false".
func (c *classifier) implies(a, b *cnode) (bool, error) {
	if !c.spend() {
		return false, errUndecidable
	}
	if a.key == b.key {
		return true, nil
	}
	if b.op == cAll {
		for _, k := range b.kids {
			if ok, err := c.implies(a, k); err != nil || !ok {
				return false, err
			}
		}
		return true, nil
	}
	if a.op == cAny {
		for _, k := range a.kids {
			if ok, err := c.implies(k, b); err != nil || !ok {
				return false, err
			}
		}
		return true, nil
	}
	if b.op == cAny {
		for _, k := range b.kids {
			if ok, err := c.implies(a, k); err != nil || ok {
				return ok, err
			}
		}
	}
	if a.op == cAll {
		for _, k := range a.kids {
			if ok, err := c.implies(k, b); err != nil || ok {
				return ok, err
			}
		}
	}
	if a.op == cNot && b.op == cNot {
		return c.implies(b.kids[0], a.kids[0])
	}
	return false, nil
}

// conjuncts is n's top-level conjuncts: its children for an all, n otherwise.
func conjuncts(n *cnode) []*cnode {
	if n.op == cAll {
		return n.kids
	}
	return []*cnode{n}
}

// isSubjectLeaf reports whether key is a leaf that names who the caller is, not what the row
// holds beyond the caller: member_of members, shared, and the caller-self
// comparisons a format-1 who converts to.
func isSubjectLeaf(key string) bool {
	return strings.HasPrefix(key, "g:") || strings.HasPrefix(key, "u:") || key == "s" ||
		key == "c:"+metadata.ColumnRequesterID+":@"+CallerSelf ||
		key == "c:"+metadata.ColumnAssigneeID+":@"+CallerSelf
}

// isSubject reports whether n is built of subject leaves alone, with no not.
func isSubject(n *cnode) bool {
	switch n.op {
	case cLeaf:
		return isSubjectLeaf(n.key)
	case cAll, cAny:
		for _, k := range n.kids {
			if !isSubject(k) {
				return false
			}
		}
		return true
	}
	return false
}
