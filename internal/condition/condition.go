// Package condition is the condition tree of ADR-019 D7: the `when` of a
// workflow trigger. It is pure Go, with no database and no Temporal import.
//
// A node is a JSON object with exactly one key:
//
//	{"all": [node, …]}   every child holds
//	{"any": [node, …]}   at least one child holds
//	{"not": node}        the child does not hold
//	{"field": {"path": "/status", "op": "eq", "value": "active"}}
//
// all, any and not have the shape of ADR-010's expression tree
// (internal/authz/document.go), so phase 2 adds leaves (param, linked, …)
// without changing these. Until then every other key is unknown.
//
// A field leaf compares one record field with a literal, with the contract
// def.Condition.Holds has always had (see Field.Holds). Parse checks the
// shape and the limits and reports every problem as an RFC 6901 pointer into
// the node; a problem never carries a value.
package condition

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// Limits of one tree.
const (
	// MaxChildren is the most children of an all or any node; it has at
	// least one.
	MaxChildren = 16
	// MaxLeaves is the most field leaves in a tree.
	MaxLeaves = 64
	// MaxDepth is the most levels: the top node is level 1, and every all,
	// any, not and leaf is a level.
	MaxDepth = 8
	// MaxInValues is the most values of an in leaf; it has at least one.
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
)

// Leaf operators.
const (
	OpEq = "eq"
	OpNe = "ne"
	OpIn = "in"
)

// Node is one node of the tree. Exactly one of All, Any, Not and Field is set
// in a node Parse returns.
type Node struct {
	All   []Node
	Any   []Node
	Not   *Node
	Field *Field
}

// Field is a leaf: the record field at Path compared with Value by Op.
type Field struct {
	Path  string          `json:"path"`
	Op    string          `json:"op"`
	Value json.RawMessage `json:"value"`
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

// Parse decodes and checks one node. It returns the pointer of every problem,
// relative to the node ("" is the node itself), sorted and without
// duplicates; the node
// is the zero Node when there is any. A problem never carries a value.
//
// Problems: anything that is not JSON, a node that is not an object or does
// not have exactly one key (none, two, or one repeated), an unknown key
// (reported at the key), an all or any without 1 to MaxChildren children, a
// node deeper than MaxDepth (reported at that node), more than MaxLeaves
// leaves (reported at ""), and a leaf without exactly path, op and value: a
// path that is not a pointer with a non-empty segment, an op other than eq,
// ne and in, or an in value that is not an array of 1 to MaxInValues values.
func Parse(raw json.RawMessage) (Node, []string) {
	p := parser{}
	n := p.node(raw, "", 1)
	if p.leaves > MaxLeaves {
		p.bad = append([]string{""}, p.bad...)
	}
	if len(p.bad) > 0 {
		slices.Sort(p.bad)
		return Node{}, slices.Compact(p.bad)
	}
	return n, nil
}

type parser struct {
	bad    []string
	leaves int
}

func (p *parser) fail(ptr string) { p.bad = append(p.bad, ptr) }

func (p *parser) node(raw json.RawMessage, ptr string, level int) Node {
	if level > MaxDepth {
		p.fail(ptr)
		return Node{}
	}
	ms, ok := members(raw)
	if !ok || len(ms) != 1 {
		p.fail(ptr)
		return Node{}
	}
	key, val := ms[0].key, ms[0].raw
	at := ptr + "/" + escape(key)
	switch key {
	case KeyAll, KeyAny:
		var children []json.RawMessage
		if err := json.Unmarshal(val, &children); err != nil || len(children) < 1 || len(children) > MaxChildren {
			p.fail(at)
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
	case KeyField:
		p.leaves++
		f, ok := p.field(val, at)
		if !ok {
			return Node{}
		}
		return Node{Field: f}
	}
	p.fail(at)
	return Node{}
}

func (p *parser) field(raw json.RawMessage, at string) (*Field, bool) {
	ms, ok := members(raw)
	if !ok {
		p.fail(at)
		return nil, false
	}
	got := map[string]json.RawMessage{}
	for _, m := range ms {
		if _, dup := got[m.key]; dup {
			p.fail(at)
			return nil, false
		}
		got[m.key] = m.raw
	}
	before := len(p.bad)
	for _, m := range ms {
		if m.key != "path" && m.key != "op" && m.key != "value" {
			p.fail(at + "/" + escape(m.key))
		}
	}
	var f Field
	if v, ok := got["path"]; !ok || json.Unmarshal(v, &f.Path) != nil || !validPath(f.Path) {
		p.fail(at + "/path")
	}
	opOK := false
	if v, ok := got["op"]; ok && json.Unmarshal(v, &f.Op) == nil {
		opOK = f.Op == OpEq || f.Op == OpNe || f.Op == OpIn
	}
	if !opOK {
		p.fail(at + "/op")
	}
	v, ok := got["value"]
	if ok && opOK && f.Op == OpIn {
		var list []json.RawMessage
		ok = json.Unmarshal(v, &list) == nil && len(list) >= 1 && len(list) <= MaxInValues
	}
	if !ok {
		p.fail(at + "/value")
	} else {
		var buf bytes.Buffer
		if err := json.Compact(&buf, v); err != nil { // members() decoded it, so never
			p.fail(at + "/value")
		}
		f.Value = buf.Bytes()
	}
	return &f, len(p.bad) == before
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

// Holds evaluates the node against a decoded record: all, any and not as
// their names say, and a leaf with Field.Holds.
func (n Node) Holds(record map[string]any) bool {
	switch {
	case n.All != nil:
		for _, c := range n.All {
			if !c.Holds(record) {
				return false
			}
		}
		return true
	case n.Any != nil:
		for _, c := range n.Any {
			if c.Holds(record) {
				return true
			}
		}
		return false
	case n.Not != nil:
		return !n.Not.Holds(record)
	case n.Field != nil:
		return n.Field.Holds(record)
	}
	return false
}

// Properties returns one PathRef per leaf, in document order.
func (n Node) Properties() []PathRef {
	var out []PathRef
	n.properties("", &out)
	return out
}

func (n Node) properties(ptr string, out *[]PathRef) {
	switch {
	case n.All != nil:
		for i, c := range n.All {
			c.properties(fmt.Sprintf("%s/%s/%d", ptr, KeyAll, i), out)
		}
	case n.Any != nil:
		for i, c := range n.Any {
			c.properties(fmt.Sprintf("%s/%s/%d", ptr, KeyAny, i), out)
		}
	case n.Not != nil:
		n.Not.properties(ptr+"/"+KeyNot, out)
	case n.Field != nil:
		first, _, _ := strings.Cut(strings.TrimPrefix(n.Field.Path, "/"), "/")
		*out = append(*out, PathRef{Property: unescape(first), Pointer: ptr + "/" + KeyField + "/path"})
	}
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
	}
	return nil, errors.New("condition: marshal of an empty node")
}

// UnmarshalJSON parses b with Parse and returns *Error when it has problems.
func (n *Node) UnmarshalJSON(b []byte) error {
	v, bad := Parse(b)
	if len(bad) > 0 {
		return &Error{Pointers: bad}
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
