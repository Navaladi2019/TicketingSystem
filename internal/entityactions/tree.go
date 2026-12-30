package entityactions

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// node is one JSON value of a submitted document. Unlike encoding/json's
// maps it keeps where it is, and tree has already refused what a decoder
// would hide: a repeated member, U+0000 and a lone surrogate.
type node struct {
	parent *node
	token  string // the name or index under parent
	ptr    string // see pointer

	kind    byte // '{', '[', '"', '0', 't' (either boolean) or 'n'
	raw     json.RawMessage
	members []*node // of an object, in document order
	items   []*node // of an array
	text    string  // of a string
}

// pointer is the node's RFC 6901 pointer. It is worked out only when a
// problem needs it, and kept: thousands of problems may share one long parent.
func (n *node) pointer() string {
	if n.parent != nil && n.ptr == "" {
		n.ptr = n.parent.at(n.token)
	}
	return n.ptr
}

func (n *node) at(member string) string { return n.pointer() + "/" + escape(member) }

// pointers adds up the length of the pointer of n, which is given, and those
// of all values inside n. It builds none of them.
func (n *node) pointers(length int) int {
	sum := length
	for _, children := range [][]*node{n.members, n.items} {
		for _, c := range children {
			sum += c.pointers(length + 1 + len(escape(c.token)))
		}
	}
	return sum
}

func (n *node) member(name string) *node {
	for _, m := range n.members {
		if m.token == name {
			return m
		}
	}
	return nil
}

// tree reads a document. It returns nil, with the problems in bad, for bytes
// that are not JSON in UTF-8, for what PostgreSQL's json column accepts but
// its jsonb form, which the audit entry is built from, does not (U+0000 and a
// lone surrogate), and for a number outside comparableNumber. A document with any of
// these, or with a repeated member, has no single meaning, so nothing else
// about it is checked.
func tree(b []byte, bad *problems) *node {
	if !utf8.Valid(b) || !json.Valid(b) {
		bad.add("", RuleInvalid)
		return nil
	}
	r := reader{b: b, bad: bad}
	root := r.value(nil, "", 1)
	if bad.seen > 0 {
		return nil
	}
	return root
}

// reader walks bytes json.Valid accepted, so it checks no syntax.
type reader struct {
	b   []byte
	i   int
	bad *problems
}

func (r *reader) space() {
	for r.i < len(r.b) && bytes.IndexByte([]byte(" \t\r\n"), r.b[r.i]) >= 0 {
		r.i++
	}
}

// value reads the next value. level is its level if it is an object or array.
func (r *reader) value(parent *node, token string, level int) *node {
	r.space()
	n := &node{parent: parent, token: token, kind: r.b[r.i]}
	start := r.i
	switch n.kind {
	case '{', '[':
		if level > MaxNesting {
			r.bad.add(n.pointer(), RuleInvalid)
			r.skip()
			break
		}
		r.container(n, level)
	case '"':
		var rule string
		if n.text, rule = r.str(); rule != "" {
			r.bad.add(n.pointer(), rule)
		}
	case 't', 'f', 'n':
		if n.kind == 'f' {
			n.kind = 't'
			r.i++
		}
		r.i += len("true")
		// "null" has the length of "true"; "false" was one longer.
	default:
		n.kind = '0'
		for r.i < len(r.b) && bytes.IndexByte([]byte("+-.eE0123456789"), r.b[r.i]) >= 0 {
			r.i++
		}
		if !comparableNumber(string(r.b[start:r.i])) {
			r.bad.add(n.pointer(), RuleInvalid)
		}
	}
	n.raw = r.b[start:r.i]
	return n
}

// container reads an object or an array, from its opening bracket, or as far
// as the last problem that is reported.
func (r *reader) container(n *node, level int) {
	seen := map[string]bool{}
	r.i++
	// After MaxProblems problems the document is refused with those, so
	// reading more would only build pointers that nobody sees.
	for r.bad.seen < MaxProblems {
		r.space()
		switch r.b[r.i] {
		case '}', ']':
			r.i++
			return
		case ',':
			r.i++
			continue
		}
		if n.kind == '[' {
			n.items = append(n.items, r.value(n, strconv.Itoa(len(n.items)), level+1))
			continue
		}
		name, rule := r.str()
		if rule == "" && len(name) > MaxName {
			rule = RuleInvalid
		}
		if rule != "" {
			r.bad.add(n.pointer(), rule)
			name = "" // refused already; not to be repeated in a pointer
		} else if seen[name] {
			r.bad.add(n.at(name), RuleDuplicateKey)
		}
		seen[name] = rule == ""
		r.space()
		r.i++ // the colon
		n.members = append(n.members, r.value(n, name, level+1))
	}
}

// skip passes over an object or array without reading it.
func (r *reader) skip() {
	depth := 0
	for {
		switch r.b[r.i] {
		case '{', '[':
			depth++
		case '}', ']':
			depth--
		case '"':
			_, _ = r.str()
			continue
		}
		r.i++
		if depth == 0 {
			return
		}
	}
}

// str reads a string, and returns the rule it breaks: RuleNulCharacter for
// U+0000, RuleInvalid for half a surrogate pair, which encoding/json would
// quietly replace.
func (r *reader) str() (s, rule string) {
	start := r.i
	r.i++
	high := false // the last thing read was the first half of a pair
	for {
		c := r.b[r.i]
		var unit uint64
		if c == '\\' && r.b[r.i+1] == 'u' {
			unit, _ = strconv.ParseUint(string(r.b[r.i+2:r.i+6]), 16, 16)
			r.i += 6
			if unit == 0 {
				rule = RuleNulCharacter
			}
		} else if c == '\\' {
			r.i += 2
		} else {
			r.i++
		}
		// Surrogates are D800 to DFFF, the second half from DC00.
		second := utf16.IsSurrogate(rune(unit)) && unit >= 0xDC00
		if high != second && rule == "" {
			rule = RuleInvalid
		}
		high = utf16.IsSurrogate(rune(unit)) && !second
		if c == '"' {
			break
		}
	}
	_ = json.Unmarshal(r.b[start:r.i], &s) // json.Valid accepted it
	return s, rule
}

// smallNumber reports whether a JSON number is within MaxNumber and
// MaxExponent. Such a number is a comparableNumber too.
func smallNumber(number string) bool {
	if len(number) > MaxNumber {
		return false
	}
	i := strings.IndexAny(number, "eE")
	if i < 0 {
		return true
	}
	exp, err := strconv.Atoi(number[i+1:])
	return err == nil && exp >= -MaxExponent && exp <= MaxExponent
}

// comparableNumber reports whether Go compares the number safely and cheaply: it is
// within the range of a float64, with an exponent of at most 308 either way,
// and at most 1,000 characters. The limit is ours: jsonb holds larger ones.
func comparableNumber(number string) bool {
	if len(number) > 1000 {
		return false
	}
	if i := strings.IndexAny(number, "eE"); i >= 0 {
		exp, err := strconv.Atoi(number[i+1:])
		if err != nil || exp > 308 || exp < -308 {
			return false
		}
	}
	_, err := strconv.ParseFloat(number, 64)
	return err == nil
}
