// Package condition is the condition tree of ADR-019 D7: the `when` of a
// workflow trigger (Parse), and the criteria of an action (ParseCriteria,
// ADR-019-A3). It is pure Go, with no database and no Temporal import.
//
// A node is a JSON object with exactly one key:
//
//	{"all": [node, …]}   every child holds
//	{"any": [node, …]}   at least one child holds
//	{"not": node}        the child does not hold
//	{"field": {"path": "/status", "op": "eq", "value": "active"}}
//
// all, any and not have the shape of ADR-010's expression tree
// (internal/authz/document.go). An action's criteria may also use
//
//	{"param": {"name": "team", "op": "eq", "value": "x"}}
//	{"member_of": {"groups": [id, …], "users": [id, …]}}
//	{"in_group_param": {"principal": "person", "group": "team"}}
//
// which a when never accepts. linked is not built yet: both answer
// RuleNotAvailable.
//
// A field leaf compares one record field with a literal, with the contract
// def.Condition.Holds has always had (see Field.Holds). It is the only leaf
// that reads the record, so Properties names everything a tree reads (A3-8).
// Parse and ParseCriteria check the shape and the limits and report every
// problem as an RFC 6901 pointer into the node and a rule; a problem never
// carries a value.
package condition

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// Limits of one tree.
const (
	// MaxChildren is the most children of an all or any node; it has at
	// least one.
	MaxChildren = 16
	// MaxLeaves is the most leaves in a tree.
	MaxLeaves = 64
	// MaxDepth is the most levels: the top node is level 1, and every all,
	// any, not and leaf is a level.
	MaxDepth = 8
	// MaxInValues is the most values of an in leaf, and the most ids of a
	// member_of leaf, groups and users together; each has at least one.
	MaxInValues = 100
	// MaxPathLength is the longest path, in bytes.
	MaxPathLength = 512
)

// Node keys.
const (
	KeyAll   = "all"
	KeyAny   = "any"
	KeyNot   = "not"
	KeyField = "field"
	// Criteria only.
	KeyParam        = "param"
	KeyMemberOf     = "member_of"
	KeyInGroupParam = "in_group_param"
	// KeyLinked is known and refused until links are built (ADR-019 D3).
	KeyLinked = "linked"
)

// Rules of a Problem.
const (
	// RuleInvalid is the only rule of Parse beside RuleNotAvailable.
	RuleInvalid      = "invalid"
	RuleNotAvailable = "not_available"
	// The rest are ParseCriteria's.
	RuleRequired      = "required"
	RuleUnknownMember = "unknown_member"
	// RuleUnknownCondition: a key that is no condition at all.
	RuleUnknownCondition = "unknown_condition"
	// RuleConditionNotAllowed: a condition of ADR-010 that reads the record
	// without naming a field as a mask names it (A3-8).
	RuleConditionNotAllowed = "condition_not_allowed"
	// RuleInputFieldComparison: a leaf that compares an input with a stored
	// field (ADR-019 D6).
	RuleInputFieldComparison = "input_field_comparison"
	// RuleNullComparison: a field or param leaf that compares with null. A
	// missing value equals nothing, not even null, so such a leaf never says
	// "is empty". Parse and ParseCriteria accept it, so that what is stored
	// stays readable; publishing refuses it.
	RuleNullComparison = "null_comparison"
)

// Leaf operators.
const (
	OpEq = "eq"
	OpNe = "ne"
	OpIn = "in"
)

// Node is one node of the tree. Exactly one member is set in a node Parse or
// ParseCriteria returns; Parse never sets the last three.
type Node struct {
	All          []Node
	Any          []Node
	Not          *Node
	Field        *Field
	Param        *Param
	MemberOf     *MemberOf
	InGroupParam *InGroupParam
}

// Field is a leaf: the record field at Path compared with Value by Op.
type Field struct {
	Path  string          `json:"path"`
	Op    string          `json:"op"`
	Value json.RawMessage `json:"value"`
}

// Param is a leaf: the action input Name compared with Value by Op, as Field
// compares. An optional input that was not given is as a missing field.
type Param struct {
	Name  string          `json:"name"`
	Op    string          `json:"op"`
	Value json.RawMessage `json:"value"`
}

// MemberOf is a leaf: the caller is one of Users, or is in one of Groups.
type MemberOf struct {
	Groups []uuid.UUID `json:"groups,omitempty"`
	Users  []uuid.UUID `json:"users,omitempty"`
}

// InGroupParam is a leaf: the person named by the input Principal is in the
// team named by the input Group (A3-9).
type InGroupParam struct {
	Principal string `json:"principal"`
	Group     string `json:"group"`
}

// Problem is one refused position: an RFC 6901 pointer relative to the node,
// and a rule. It never carries a value.
type Problem struct {
	Pointer string
	Rule    string
}

// PathRef names the record property a leaf reads: the first segment of the
// leaf's path, unescaped, and the pointer to that leaf's "path" in the node.
type PathRef struct {
	Property string
	Pointer  string
}

// Error is the error UnmarshalJSON returns for a node Parse refuses.
type Error struct {
	// Pointers are Parse's problems: RFC 6901 pointers relative to the node.
	Pointers []string
}

func (e *Error) Error() string {
	quoted := make([]string, len(e.Pointers))
	for i, p := range e.Pointers {
		quoted[i] = fmt.Sprintf("%q", p)
	}
	return "condition: invalid at " + strings.Join(quoted, ", ")
}

// Parse decodes and checks one node of a workflow's when. It returns every
// problem with its pointer relative to the node ("" is the node itself),
// sorted, one for each pointer and within the limits of Problems; the node is
// the zero Node when there is any.
//
// Problems: anything that is not JSON, a node that is not an object or does
// not have exactly one key (none, two, or one repeated), an unknown key
// (reported at the key), an all or any without 1 to MaxChildren children, a
// node deeper than MaxDepth (reported at that node), more than MaxLeaves
// leaves (reported at ""), and a leaf without exactly path, op and value: a
// path that is not a pointer with a non-empty segment, an op other than eq,
// ne and in, or an in value that is not an array of 1 to MaxInValues values.
// The rule is RuleNotAvailable for a linked key and RuleInvalid otherwise.
func Parse(raw json.RawMessage) (Node, []Problem) {
	return parse(raw, false)
}

// ParseCriteria is Parse for the criteria of an action: it also accepts the
// leaves param, member_of and in_group_param, uses every rule and returns every
// problem. The
// caller refuses repeated members first, with its own rule; here they are
// RuleInvalid. Whether a named input exists is the caller's check too.
func ParseCriteria(raw json.RawMessage) (Node, []Problem) {
	return parse(raw, true)
}

func parse(raw json.RawMessage, criteria bool) (Node, []Problem) {
	p := parser{criteria: criteria}
	n := p.node(raw, "", 1)
	if p.leaves > MaxLeaves {
		p.fail("", RuleInvalid)
	}
	if !criteria {
		if bad := p.when.List(); len(bad) > 0 {
			return Node{}, bad
		}
		return n, nil
	}
	if len(p.bad) > 0 {
		slices.SortFunc(p.bad, func(a, b Problem) int {
			return cmp.Or(strings.Compare(a.Pointer, b.Pointer), strings.Compare(a.Rule, b.Rule))
		})
		return Node{}, slices.Compact(p.bad)
	}
	return n, nil
}

type parser struct {
	criteria bool
	bad      []Problem // of criteria
	when     Problems  // of a when
	leaves   int
}

// fail records a problem. A when knows only two rules.
func (p *parser) fail(ptr, rule string) {
	if !p.criteria {
		if rule != RuleNotAvailable {
			rule = RuleInvalid
		}
		p.when.Add(ptr, rule)
		return
	}
	p.bad = append(p.bad, Problem{ptr, rule})
}

func (p *parser) node(raw json.RawMessage, ptr string, level int) Node {
	if level > MaxDepth {
		p.fail(ptr, RuleInvalid)
		return Node{}
	}
	ms, ok := members(raw)
	if !ok || len(ms) != 1 {
		p.fail(ptr, RuleInvalid)
		return Node{}
	}
	key, val := ms[0].key, ms[0].raw
	at := ptr + "/" + escape(key)
	switch key {
	case KeyAll, KeyAny:
		var children []json.RawMessage
		if err := json.Unmarshal(val, &children); err != nil || len(children) < 1 || len(children) > MaxChildren {
			p.fail(at, RuleInvalid)
			return Node{}
		}
		out := make([]Node, len(children))
		for i, c := range children {
			out[i] = p.node(c, fmt.Sprintf("%s/%d", at, i), level+1)
		}
		if key == KeyAll {
			return Node{All: out}
		}
		return Node{Any: out}
	case KeyNot:
		child := p.node(val, at, level+1)
		return Node{Not: &child}
	case KeyLinked:
		p.fail(at, RuleNotAvailable)
		return Node{}
	case KeyField:
		p.leaves++
		return Node{Field: p.field(val, at)}
	}
	if p.criteria {
		switch key {
		case KeyParam:
			p.leaves++
			return Node{Param: p.param(val, at)}
		case KeyMemberOf:
			p.leaves++
			return Node{MemberOf: p.memberOf(val, at)}
		case KeyInGroupParam:
			p.leaves++
			return Node{InGroupParam: p.inGroupParam(val, at)}
		case "cmp", "ref", "under", "shared":
			p.fail(at, RuleConditionNotAllowed)
			return Node{}
		}
	}
	p.fail(at, RuleUnknownCondition)
	return Node{}
}

// leaf decodes a leaf's members. It fails for a leaf that is not an object or
// repeats a member, and, in criteria, for one with a member of comparison:
// that leaf compares an input with a stored field, and nothing else about it
// is reported. Otherwise it reports every member that is not in names.
func (p *parser) leaf(raw json.RawMessage, at string, names, comparison []string) (map[string]json.RawMessage, bool) {
	ms, ok := members(raw)
	if !ok {
		p.fail(at, RuleInvalid)
		return nil, false
	}
	got := map[string]json.RawMessage{}
	for _, m := range ms {
		if _, dup := got[m.key]; dup {
			p.fail(at, RuleInvalid)
			return nil, false
		}
		got[m.key] = m.raw
	}
	if p.criteria {
		for _, name := range comparison {
			if _, has := got[name]; has {
				p.fail(at, RuleInputFieldComparison)
				return nil, false
			}
		}
	}
	for _, m := range ms {
		if !slices.Contains(names, m.key) {
			p.fail(at+"/"+escape(m.key), RuleUnknownMember)
		}
	}
	return got, true
}

// str reads the required string member name; valid says whether it is good.
func (p *parser) str(got map[string]json.RawMessage, at, name string, valid func(string) bool) string {
	v, ok := got[name]
	if !ok {
		p.fail(at+"/"+name, RuleRequired)
		return ""
	}
	var s *string
	if json.Unmarshal(v, &s) != nil || s == nil || !valid(*s) {
		p.fail(at+"/"+name, RuleInvalid)
		return ""
	}
	return *s
}

// comparison reads the op and value of a field or param leaf. The value is
// not judged when the op is bad: which values fit depends on it.
func (p *parser) comparison(got map[string]json.RawMessage, at string) (string, json.RawMessage) {
	op := p.str(got, at, "op", func(s string) bool { return s == OpEq || s == OpNe || s == OpIn })
	v, ok := got["value"]
	if !ok {
		p.fail(at+"/value", RuleRequired)
		return op, nil
	}
	if op == OpIn {
		var list []json.RawMessage
		if json.Unmarshal(v, &list) != nil || len(list) < 1 || len(list) > MaxInValues {
			p.fail(at+"/value", RuleInvalid)
		}
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, v); err != nil { // members() decoded it, so never
		p.fail(at+"/value", RuleInvalid)
	}
	return op, buf.Bytes()
}

func (p *parser) field(raw json.RawMessage, at string) *Field {
	got, ok := p.leaf(raw, at, []string{"path", "op", "value"}, []string{"param"})
	if !ok {
		return nil
	}
	f := Field{Path: p.str(got, at, "path", validPath)}
	f.Op, f.Value = p.comparison(got, at)
	return &f
}

func (p *parser) param(raw json.RawMessage, at string) *Param {
	got, ok := p.leaf(raw, at, []string{"name", "op", "value"}, []string{"field", "path"})
	if !ok {
		return nil
	}
	f := Param{Name: p.str(got, at, "name", notEmpty)}
	f.Op, f.Value = p.comparison(got, at)
	return &f
}

func (p *parser) inGroupParam(raw json.RawMessage, at string) *InGroupParam {
	got, ok := p.leaf(raw, at, []string{"principal", "group"}, nil)
	if !ok {
		return nil
	}
	return &InGroupParam{Principal: p.str(got, at, "principal", notEmpty), Group: p.str(got, at, "group", notEmpty)}
}

func notEmpty(s string) bool { return s != "" }

func (p *parser) memberOf(raw json.RawMessage, at string) *MemberOf {
	got, ok := p.leaf(raw, at, []string{"groups", "users"}, nil)
	if !ok {
		return nil
	}
	total := 0
	ids := func(name string) []uuid.UUID {
		v, ok := got[name]
		if !ok {
			return nil
		}
		var list []json.RawMessage
		if json.Unmarshal(v, &list) != nil || list == nil {
			p.fail(at+"/"+name, RuleInvalid)
			total++ // already refused: no second problem for the count
			return nil
		}
		total += len(list)
		if len(list) > MaxInValues {
			return nil // refused below; its ids are not read
		}
		var out []uuid.UUID
		for i, item := range list {
			var s string
			_ = json.Unmarshal(item, &s) // not a string leaves "", which is no id
			id, ok := ParseID(s)
			if !ok {
				p.fail(fmt.Sprintf("%s/%s/%d", at, name, i), RuleInvalid)
			}
			out = append(out, id)
		}
		return out
	}
	m := MemberOf{Groups: ids("groups"), Users: ids("users")}
	if total < 1 || total > MaxInValues {
		p.fail(at, RuleInvalid)
	}
	return &m
}

// ParseID reads an id in the 36-character form only; uuid.Parse alone also
// takes a URN, braces and bare hex.
func ParseID(s string) (uuid.UUID, bool) {
	if len(s) != 36 {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(s)
	return id, err == nil
}

// validPath reports whether s is an RFC 6901 pointer of at most MaxPathLength
// bytes with at least one non-empty segment.
func validPath(s string) bool {
	if len(s) > MaxPathLength || !strings.HasPrefix(s, "/") {
		return false
	}
	nonEmpty := false
	for seg := range strings.SplitSeq(s[1:], "/") {
		for i := 0; i < len(seg); i++ {
			if seg[i] == '~' && (i+1 == len(seg) || (seg[i+1] != '0' && seg[i+1] != '1')) {
				return false
			}
		}
		nonEmpty = nonEmpty || seg != ""
	}
	return nonEmpty
}

type member struct {
	key string
	raw json.RawMessage
}

// members decodes a JSON object into its members in document order, keeping
// repeated keys, so Parse can refuse them (encoding/json keeps the last).
func members(raw json.RawMessage) ([]member, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, false
	}
	var out []member
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, false
		}
		key, ok := tok.(string)
		if !ok {
			return nil, false
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, false
		}
		out = append(out, member{key, v})
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return nil, false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, false // trailing data
	}
	return out, true
}

// Pair is a person and a team that an in_group_param leaf asks about.
type Pair struct {
	Principal uuid.UUID
	Group     uuid.UUID
}

// Env is everything a tree is evaluated from.
type Env struct {
	// Record is the decoded record (see Field.Holds).
	Record map[string]any
	// Inputs are an action's input values, decoded as Record is. An input
	// that was not given is absent.
	Inputs map[string]any
	// Caller and Groups are the caller's own id and the teams they are in.
	Caller uuid.UUID
	Groups []uuid.UUID
	// Members holds the pairs that are true: the person is in the team, as
	// A3-9 defines it. A pair that is absent is false.
	Members map[Pair]bool
}

// Holds evaluates a when against a decoded record: all, any and not as their
// names say, and a leaf with Field.Holds.
func (n Node) Holds(record map[string]any) bool {
	return n.Eval(Env{Record: record})
}

// Eval evaluates the node. The empty node, which no parser returns, is false.
func (n Node) Eval(env Env) bool {
	return n.eval(env, new(reader))
}

func (n Node) eval(env Env, r *reader) bool {
	switch {
	case n.All != nil:
		for _, c := range n.All {
			if !c.eval(env, r) {
				return false
			}
		}
		return true
	case n.Any != nil:
		for _, c := range n.Any {
			if c.eval(env, r) {
				return true
			}
		}
		return false
	case n.Not != nil:
		return !n.Not.eval(env, r)
	case n.Field != nil:
		got, found := Lookup(env.Record, n.Field.Path)
		return r.compare(got, found, n.Field.Op, n.Field.Value)
	case n.Param != nil:
		got, found := env.Inputs[n.Param.Name]
		return r.compare(got, found, n.Param.Op, n.Param.Value)
	case n.MemberOf != nil:
		return slices.Contains(n.MemberOf.Users, env.Caller) ||
			slices.ContainsFunc(n.MemberOf.Groups, func(g uuid.UUID) bool { return slices.Contains(env.Groups, g) })
	case n.InGroupParam != nil:
		pair, ok := n.InGroupParam.Pair(env.Inputs)
		return ok && env.Members[pair]
	}
	return false
}

// Pair is the pair the leaf asks about for these input values, and false when
// either input is missing or is not an id.
func (l InGroupParam) Pair(inputs map[string]any) (Pair, bool) {
	person, _ := inputs[l.Principal].(string)
	team, _ := inputs[l.Group].(string)
	p, okP := ParseID(person)
	g, okG := ParseID(team)
	return Pair{Principal: p, Group: g}, okP && okG
}

// Leaves calls visit for every leaf, in document order, with the leaf's
// pointer in the node ("/all/0/field").
func (n Node) Leaves(visit func(ptr string, leaf Node)) { n.walk("", visit) }

func (n Node) walk(ptr string, visit func(string, Node)) {
	switch {
	case n.All != nil:
		for i, c := range n.All {
			c.walk(fmt.Sprintf("%s/%s/%d", ptr, KeyAll, i), visit)
		}
	case n.Any != nil:
		for i, c := range n.Any {
			c.walk(fmt.Sprintf("%s/%s/%d", ptr, KeyAny, i), visit)
		}
	case n.Not != nil:
		n.Not.walk(ptr+"/"+KeyNot, visit)
	case n.Field != nil:
		visit(ptr+"/"+KeyField, n)
	case n.Param != nil:
		visit(ptr+"/"+KeyParam, n)
	case n.MemberOf != nil:
		visit(ptr+"/"+KeyMemberOf, n)
	case n.InGroupParam != nil:
		visit(ptr+"/"+KeyInGroupParam, n)
	}
}

// Properties returns one PathRef per field leaf, in document order. No other
// leaf reads the record.
func (n Node) Properties() []PathRef {
	var out []PathRef
	n.Leaves(func(ptr string, leaf Node) {
		if leaf.Field == nil {
			return
		}
		first, _, _ := strings.Cut(strings.TrimPrefix(leaf.Field.Path, "/"), "/")
		out = append(out, PathRef{Property: unescape(first), Pointer: ptr + "/path"})
	})
	return out
}

// MarshalJSON writes the node in its one-key form.
func (n Node) MarshalJSON() ([]byte, error) {
	switch {
	case n.All != nil:
		return json.Marshal(map[string][]Node{KeyAll: n.All})
	case n.Any != nil:
		return json.Marshal(map[string][]Node{KeyAny: n.Any})
	case n.Not != nil:
		return json.Marshal(map[string]*Node{KeyNot: n.Not})
	case n.Field != nil:
		return json.Marshal(map[string]*Field{KeyField: n.Field})
	case n.Param != nil:
		return json.Marshal(map[string]*Param{KeyParam: n.Param})
	case n.MemberOf != nil:
		return json.Marshal(map[string]*MemberOf{KeyMemberOf: n.MemberOf})
	case n.InGroupParam != nil:
		return json.Marshal(map[string]*InGroupParam{KeyInGroupParam: n.InGroupParam})
	}
	return nil, errors.New("condition: marshal of an empty node")
}

// UnmarshalJSON parses b with Parse, so as a when, and returns *Error when it
// has problems.
func (n *Node) UnmarshalJSON(b []byte) error {
	v, bad := Parse(b)
	if len(bad) > 0 {
		e := &Error{}
		for _, p := range bad {
			e.Pointers = append(e.Pointers, p.Pointer)
		}
		return e
	}
	*n = v
	return nil
}

func escape(token string) string {
	return strings.ReplaceAll(strings.ReplaceAll(token, "~", "~0"), "/", "~1")
}

func unescape(token string) string {
	return strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")
}
