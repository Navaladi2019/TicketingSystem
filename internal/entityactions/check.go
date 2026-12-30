package entityactions

import (
	"bytes"
	"encoding/json"
	"fmt"
	"iter"
	"math/big"
	"slices"
	"strconv"
	"strings"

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
// member_of, in start_workflow, as literals that the type's team and person
// fields are set to or compared with, and as literals an x-nava-ref input is
// compared with or limited to. One that is no id at all is left to Check.
func (d *Document) References(t *metadata.Compiled) References {
	var out References
	columns := t.FixedColumns()
	add := func(kind RefKind, literal json.RawMessage) {
		id, ok := condition.ParseID(asString(literal))
		switch {
		case !ok:
		case kind == RefGroup:
			out.Groups = append(out.Groups, id)
		case kind == RefPrincipal:
			out.Principals = append(out.Principals, id)
		}
	}
	for _, a := range d.Actions {
		for _, l := range a.compared(columns) {
			add(l.kind, l.value)
		}
		if a.Criteria != nil {
			a.Criteria.Leaves(func(_ string, leaf condition.Node) {
				if leaf.MemberOf != nil {
					out.Groups = append(out.Groups, leaf.MemberOf.Groups...)
					out.Principals = append(out.Principals, leaf.MemberOf.Users...)
				}
			})
		}
		for _, e := range a.Edits {
			add(refKindOf(columns[e.Field]), e.Value)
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

// comparedLiteral is a literal the criteria compare with a state, team or
// person, or one that the enum of an x-nava-ref input allows. A null the
// criteria compare with is none: Check refuses it wherever it stands.
type comparedLiteral struct {
	at     string // pointer in the action
	column string // of the field compared with, or that the input sets if it is the state; else ""
	kind   RefKind
	value  json.RawMessage
}

// compared lists those literals, each value of an "in" on its own. A path that
// goes below the field doesn't read its state or id, so it isn't one.
func (a *Action) compared(columns map[string]string) []comparedLiteral {
	var out []comparedLiteral
	add := func(at, column string, kind RefKind, op string, value json.RawMessage) {
		for ptr, literal := range literals(op, value) {
			if isNull(literal) {
				continue
			}
			out = append(out, comparedLiteral{at + ptr, column, kind, literal})
		}
	}
	if a.Criteria != nil {
		a.Criteria.Leaves(func(ptr string, leaf condition.Node) {
			at := "/criteria" + ptr + "/value"
			switch {
			case leaf.Field != nil:
				column := columns[leaf.Properties()[0].Property]
				if column != "" && strings.Count(leaf.Field.Path, "/") == 1 {
					add(at, column, refKindOf(column), leaf.Field.Op, leaf.Field.Value)
				}
			case leaf.Param != nil:
				if kind := a.input(leaf.Param.Name).Ref; kind != "" {
					add(at, "", kind, leaf.Param.Op, leaf.Param.Value)
				}
				if a.setsState(leaf.Param.Name, columns) {
					add(at, metadata.ColumnState, "", leaf.Param.Op, leaf.Param.Value)
				}
			}
		})
	}
	for _, in := range a.Inputs {
		if in.Ref == "" {
			continue
		}
		for i, v := range in.enum {
			out = append(out, comparedLiteral{fmt.Sprintf("/params/properties/%s/enum/%d", escape(in.Name), i), "", in.Ref, v})
		}
	}
	return out
}

// setsState reports whether an edit sets the state from the input. What the
// input is compared with must then be a state: "to is not closd" is always true.
func (a *Action) setsState(input string, columns map[string]string) bool {
	return slices.ContainsFunc(a.Edits, func(e Edit) bool {
		return e.Param == input && columns[e.Field] == metadata.ColumnState
	})
}

// literals are the values a leaf compares with, by pointer below its "value":
// each element for "in", the value itself for the others.
func literals(op string, value json.RawMessage) iter.Seq2[string, json.RawMessage] {
	return func(yield func(string, json.RawMessage) bool) {
		if op != condition.OpIn {
			yield("", value)
			return
		}
		var list []json.RawMessage
		_ = json.Unmarshal(value, &list) // Parse accepted it as a list
		for i, v := range list {
			if !yield("/"+strconv.Itoa(i), v) {
				return
			}
		}
	}
}

func isNull(literal json.RawMessage) bool { return string(literal) == "null" }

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
			at := at + "/criteria" + ptr
			switch {
			case leaf.MemberOf != nil:
				c.ids(at+"/groups", leaf.MemberOf.Groups, c.known.Groups)
				c.ids(at+"/users", leaf.MemberOf.Users, c.known.Principals)
			case leaf.Field != nil:
				c.notNull(at+"/value", leaf.Field.Op, leaf.Field.Value)
			case leaf.Param != nil:
				c.notNull(at+"/value", leaf.Param.Op, leaf.Param.Value)
			}
		})
		for _, ref := range a.Criteria.Properties() {
			c.field(at+"/criteria"+ref.Pointer, ref.Property)
		}
	}
	for _, l := range a.compared(c.columns) {
		c.compared(at+l.at, l)
	}
	for i, e := range a.Edits {
		set := fmt.Sprintf("%s/edits/%d/set", at, i)
		if !c.field(set+"/field", e.Field) {
			continue
		}
		if e.Param == "" {
			c.literal(set+"/value", e)
		} else if kind := refKindOf(c.columns[e.Field]); kind != "" {
			if a.input(e.Param).Ref != kind {
				c.add(set+"/param", RuleRequiredReferenceInput)
			}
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

// notNull refuses null as a value a leaf compares with. A missing field or
// input equals nothing, not even null: "ne null" would hold for every record.
func (c checker) notNull(at, op string, value json.RawMessage) {
	for ptr, literal := range literals(op, value) {
		if isNull(literal) {
			c.add(at+ptr, RuleNullComparison)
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

// compared checks a literal of Action.compared. A record holds the id of its
// team or person in lower case.
func (c checker) compared(at string, l comparedLiteral) {
	switch {
	case l.column == metadata.ColumnState:
		c.state(at, l.value)
	case l.column == "":
		c.reference(at, l.kind, l.value)
	case asString(l.value) != lowerID(asString(l.value)):
		c.add(at, RuleUnknownReference)
	default:
		c.reference(at, l.kind, l.value)
	}
}

// reference checks that a literal is the id of a known team or person.
func (c checker) reference(at string, kind RefKind, literal json.RawMessage) {
	known := c.known.Groups
	if kind == RefPrincipal {
		known = c.known.Principals
	}
	if id, ok := condition.ParseID(asString(literal)); !ok || !known[id] {
		c.add(at, RuleUnknownReference)
	}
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
	if isNull(e.Value) {
		return
	}
	if !fits(e.Value, c.types[e.Field]) {
		c.add(at, RuleInvalidValue)
		return
	}
	if kind := refKindOf(column); kind != "" {
		c.reference(at, kind, e.Value)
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
