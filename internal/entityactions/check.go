package entityactions

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/big"
	"slices"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/condition"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// refKindOf says what a fixed column's value names, "" for the state.
func refKindOf(column string) RefKind {
	switch column {
	case metadata.ColumnAssignmentGroupID:
		return RefGroup
	case metadata.ColumnAssigneeID, metadata.ColumnRequesterID:
		return RefPrincipal
	}
	return ""
}

// References lists the teams, people and workflows the document names: in
// member_of, in start_workflow, and as literals set on the type's team and
// person fields. A literal there that is no id at all is left to Check.
func (d *Document) References(t *metadata.Compiled) References {
	var out References
	columns := t.FixedColumns()
	for _, a := range d.Actions {
		if a.Criteria != nil {
			a.Criteria.Leaves(func(_ string, leaf condition.Node) {
				if leaf.MemberOf != nil {
					out.Groups = append(out.Groups, leaf.MemberOf.Groups...)
					out.Principals = append(out.Principals, leaf.MemberOf.Users...)
				}
			})
		}
		for _, e := range a.Edits {
			id, ok := condition.ParseID(asString(e.Value))
			if !ok {
				continue
			}
			switch refKindOf(columns[e.Field]) {
			case RefGroup:
				out.Groups = append(out.Groups, id)
			case RefPrincipal:
				out.Principals = append(out.Principals, id)
			}
		}
		for _, s := range a.SideEffects {
			out.Workflows = append(out.Workflows, s.Workflow)
		}
	}
	out.Groups, out.Principals = distinctIDs(out.Groups), distinctIDs(out.Principals)
	slices.Sort(out.Workflows)
	out.Workflows = slices.Compact(out.Workflows)
	return out
}

func distinctIDs(ids []uuid.UUID) []uuid.UUID {
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	return slices.Compact(ids)
}

// asString is the string a JSON literal holds, "" for any other literal.
func asString(literal json.RawMessage) string {
	var s string
	_ = json.Unmarshal(literal, &s) // another type leaves ""
	return s
}

// Check checks the document against the record type and against what the
// caller found of References. Its problems are ordered as Parse's are.
func (d *Document) Check(t *metadata.Compiled, known Known) []Problem {
	var bad problems
	c := checker{
		problems: &bad,
		known:    known,
		types:    t.PropertyTypes(),
		secret:   t.SecretProperties(),
		columns:  t.FixedColumns(),
		states:   t.States(),
	}
	for key, a := range d.Actions {
		c.action("/actions/"+escape(key), a)
	}
	return bad.list
}

type checker struct {
	*problems
	known   Known
	types   map[string]string // JSON type of each field
	secret  []string
	columns map[string]string
	states  []string
}

func (c checker) action(at string, a *Action) {
	if a.Criteria != nil {
		a.Criteria.Leaves(func(ptr string, leaf condition.Node) {
			if m := leaf.MemberOf; m != nil {
				c.ids(at+"/criteria"+ptr+"/groups", m.Groups, c.known.Groups)
				c.ids(at+"/criteria"+ptr+"/users", m.Users, c.known.Principals)
			}
		})
		for _, ref := range a.Criteria.Properties() {
			c.field(at+"/criteria"+ref.Pointer, ref.Property)
		}
	}
	for i, e := range a.Edits {
		set := fmt.Sprintf("%s/edits/%d/set", at, i)
		if !c.field(set+"/field", e.Field) {
			continue
		}
		if e.Param == "" {
			c.literal(set+"/value", e)
		} else if c.columns[e.Field] == metadata.ColumnState {
			for j, v := range a.input(e.Param).enum {
				c.state(fmt.Sprintf("%s/params/properties/%s/enum/%d", at, escape(e.Param), j), v)
			}
		}
	}
	for i, s := range a.SideEffects {
		if !c.known.Workflows[s.Workflow] {
			c.add(fmt.Sprintf("%s/side_effects/%d/start_workflow/workflow", at, i), RuleUnknownWorkflow)
		}
	}
}

func (c checker) ids(at string, ids []uuid.UUID, known map[uuid.UUID]bool) {
	for i, id := range ids {
		if !known[id] {
			c.add(fmt.Sprintf("%s/%d", at, i), RuleUnknownReference)
		}
	}
}

// field reports whether the name is a field an action may use.
func (c checker) field(at, name string) bool {
	if _, ok := c.types[name]; !ok {
		c.add(at, RuleUnknownField)
		return false
	}
	if slices.Contains(c.secret, name) {
		c.add(at, RuleSecretField)
		return false
	}
	return true
}

func (c checker) state(at string, v json.RawMessage) {
	if s := asString(v); s == "" || !slices.Contains(c.states, s) {
		c.add(at, RuleUnknownState)
	}
}

// literal checks a value written in the document. null clears the field, and
// fits every one but the state.
func (c checker) literal(at string, e Edit) {
	column := c.columns[e.Field]
	if column == metadata.ColumnState {
		c.state(at, e.Value)
	}
	if string(e.Value) == "null" {
		return
	}
	if !fits(e.Value, c.types[e.Field]) {
		c.add(at, RuleInvalidValue)
		return
	}
	known := c.known.Groups
	switch refKindOf(column) {
	case RefGroup:
	case RefPrincipal:
		known = c.known.Principals
	default:
		return
	}
	if id, ok := condition.ParseID(asString(e.Value)); !ok || !known[id] {
		c.add(at, RuleUnknownReference)
	}
}

// fits reports whether a literal has the JSON Schema type; "" is any.
func fits(v json.RawMessage, typ string) bool {
	switch typ {
	case "":
		return true
	case "string":
		return v[0] == '"'
	case "boolean":
		return v[0] == 't' || v[0] == 'f'
	case "array":
		return v[0] == '['
	case "object":
		return v[0] == '{'
	case "number", "integer":
		// Parse bounded the number, so it is cheap to expand.
		n, ok := new(big.Rat).SetString(string(v))
		return ok && (typ == "number" || n.IsInt())
	}
	return false // "null": only null itself fits
}

// CriteriaFields lists every top-level field the criteria read, wherever it
// stands in the tree, sorted and without duplicates.
func (a *Action) CriteriaFields() []string {
	if a.Criteria == nil {
		return nil
	}
	var out []string
	for _, ref := range a.Criteria.Properties() {
		out = append(out, ref.Property)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// HiddenFields lists the CriteriaFields that are among hidden, the names of
// fields a mask hides. If there is one, the action is refused for that caller
// whatever the rest of the criteria says (A3-8). It compares names only, so
// the answer never depends on a value. Evaluate uses it, and publish uses it
// for its warning criterion_field_masked.
func (a *Action) HiddenFields(hidden []string) []string {
	return slices.DeleteFunc(a.CriteriaFields(), func(f string) bool { return !slices.Contains(hidden, f) })
}

// EditedFields lists every field the edits name, sorted, whether or not their
// inputs are given: the caller's write right is checked on all of them.
func (a *Action) EditedFields() []string {
	var out []string
	for _, e := range a.Edits {
		out = append(out, e.Field)
	}
	slices.Sort(out)
	return out
}

// InputFields maps every declared input to the fields it sets, sorted; nil
// for an input that sets none.
func (a *Action) InputFields() map[string][]string {
	out := make(map[string][]string, len(a.Inputs))
	for _, in := range a.Inputs {
		out[in.Name] = nil
	}
	for _, e := range a.Edits {
		if e.Param != "" {
			out[e.Param] = append(out[e.Param], e.Field)
		}
	}
	for _, fields := range out {
		slices.Sort(fields)
	}
	return out
}
