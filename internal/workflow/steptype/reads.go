package steptype

import (
	"strings"

	"github.com/Navaladi2019/TicketingSystem/internal/condition"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

// Reads is what a step's way out depends on, and what decides whether its
// action runs at all: a list of fields, every field of the record type, or a
// named access policy. A type whose action runs only under a condition lists
// what the condition reads even if the step has one way out, because the
// action's effect tells how it was decided (ADR-012-A3). The zero value is
// nothing: neither depends on the record.
type Reads struct {
	// Fields are JSON pointers into the record.
	Fields []string
	// AllFields is true if it may depend on any field of the record type.
	AllFields bool
	// Policy is set for a policy test. Its decision gets an empty record and
	// the policy's yes or no.
	Policy *def.PolicyRef
}

// Of returns the part of record that r lists. record itself is not changed.
// The result answers every listed pointer as record does; any other field is
// missing from it.
func (r Reads) Of(record map[string]any) map[string]any {
	if r.AllFields {
		return record
	}
	out := map[string]any{}
	for i, ptr := range r.Fields {
		if r.covered(i) {
			continue
		}
		if v, ok := condition.Lookup(record, ptr); ok {
			put(out, ptr, v)
		}
	}
	return out
}

// covered reports whether another listed pointer already brings all of
// Fields[i]: one above it, or the same one earlier in the list.
func (r Reads) covered(i int) bool {
	for j, other := range r.Fields {
		if strings.HasPrefix(r.Fields[i], other+"/") || (j < i && other == r.Fields[i]) {
			return true
		}
	}
	return false
}

// put sets the value at ptr. An array on the way becomes an object keyed by the
// index as ptr spells it, which condition.Lookup resolves the same way, so the
// array's other elements stay missing.
func put(out map[string]any, ptr string, v any) {
	tokens := strings.Split(strings.TrimPrefix(ptr, "/"), "/")
	last := len(tokens) - 1
	for i, tok := range tokens {
		tok = condition.Unescape(tok)
		if i == last {
			out[tok] = v
			return
		}
		next, ok := out[tok].(map[string]any)
		if !ok {
			next = map[string]any{}
			out[tok] = next
		}
		out = next
	}
}
