package entityactions

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/Navaladi2019/TicketingSystem/internal/condition"
)

// namePattern is the shape of an action key and of an input name.
var namePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,47}$`)

// Parse reads a document and makes every check that needs only the document.
// It returns the document, or nil and the problems: sorted by pointer, then
// by rule, without duplicates, the first MaxProblems. The same bytes always
// give the same list.
func Parse(b []byte) (*Document, []Problem) {
	var bad problems
	if len(b) > MaxBytes {
		bad.add("", RuleLimitExceeded)
		return nil, bad.list
	}
	root := tree(b, &bad)
	if root == nil {
		return nil, bad.list
	}
	p := parser{&bad}
	d := p.document(root)
	if len(bad.list) > 0 {
		return nil, bad.list
	}
	return d, nil
}

type parser struct{ *problems }

// is reports whether n is of the kind, and refuses it otherwise. A nil n is
// an optional member that is absent.
func (p parser) is(n *node, kind byte) bool {
	if n == nil {
		return false
	}
	if n.kind != kind {
		p.add(n.pointer(), RuleInvalid)
		return false
	}
	return true
}

// required returns the member, and refuses its absence.
func (p parser) required(n *node, name string) *node {
	m := n.member(name)
	if m == nil {
		p.add(n.at(name), RuleRequired)
	}
	return m
}

// only refuses, with rule, every member that is not in names.
func (p parser) only(n *node, rule string, names ...string) {
	for _, m := range n.members {
		if !slices.Contains(names, m.token) {
			p.add(m.pointer(), rule)
		}
	}
}

// text reads an optional string of 1 to limit characters.
func (p parser) text(n *node, limit int) string {
	if !p.is(n, '"') {
		return ""
	}
	if n.text == "" || utf8.RuneCountInString(n.text) > limit {
		p.add(n.pointer(), RuleInvalid)
	}
	return n.text
}

// name reads a required string that is not empty.
func (p parser) name(n *node, member string) string {
	m := p.required(n, member)
	if !p.is(m, '"') {
		return ""
	}
	if m.text == "" {
		p.add(m.pointer(), RuleInvalid)
	}
	return m.text
}

// within refuses a container of more than limit elements.
func (p parser) within(n *node, limit int) bool {
	if len(n.members) > limit || len(n.items) > limit {
		p.add(n.pointer(), RuleLimitExceeded)
		return false
	}
	return true
}

func (p parser) document(root *node) *Document {
	d := &Document{Actions: map[string]*Action{}}
	if !p.is(root, '{') {
		return d
	}
	p.only(root, RuleUnknownMember, "format", "actions", "rule_sets", "finished_states", "paused_states")
	if f := p.required(root, "format"); p.is(f, '"') && f.text != Format {
		p.add(f.pointer(), RuleInvalid)
	}
	// These arrive with S82; until then only "none" is accepted.
	if n := root.member("rule_sets"); p.is(n, '{') && len(n.members) > 0 {
		p.add(n.pointer(), RuleNotAvailable)
	}
	for _, list := range []string{"finished_states", "paused_states"} {
		if n := root.member(list); p.is(n, '[') && len(n.items) > 0 {
			p.add(n.pointer(), RuleNotAvailable)
		}
	}
	actions := p.required(root, "actions")
	if !p.is(actions, '{') || !p.within(actions, MaxActions) {
		return d
	}
	for _, n := range actions.members {
		if !namePattern.MatchString(n.token) {
			p.add(n.pointer(), RuleInvalid)
		}
		d.Actions[n.token] = p.action(n)
	}
	return d
}

func (p parser) action(n *node) *Action {
	a := &Action{Key: n.token}
	if !p.is(n, '{') {
		return a
	}
	p.only(n, RuleUnknownMember, "title", "description", "params", "criteria", "edits", "side_effects")
	a.Title = p.text(n.member("title"), MaxTitle)
	a.Description = p.text(n.member("description"), MaxDescription)

	before := p.seen
	declared := p.params(a, p.required(n, "params"))
	sound := p.seen == before // else a wrong input would be reported twice

	edits, effects := p.required(n, "edits"), n.member("side_effects")
	hasEdits, hasEffects := p.is(edits, '['), p.is(effects, '[')
	if hasEdits && len(edits.items) == 0 && (effects == nil || hasEffects && len(effects.items) == 0) {
		p.add(n.pointer(), RuleEmpty)
	}
	if hasEdits && p.within(edits, MaxEdits) {
		p.edits(a, edits, declared)
	}
	if hasEffects && p.within(effects, MaxSideEffects) {
		p.sideEffects(a, effects)
	}
	if c := n.member("criteria"); c != nil {
		p.criteria(a, c, declared, sound)
	}
	return a
}

// params reads the inputs of an action. It returns the declared names, or nil
// when they can't be read, so that no input is called unknown then.
func (p parser) params(a *Action, n *node) map[string]bool {
	if !p.is(n, '{') {
		return nil
	}
	if n.pointers(0) > MaxParamsPointers { // before compile, whose cost it limits
		p.add(n.pointer(), RuleLimitExceeded)
		return nil
	}
	before := p.seen
	for _, m := range n.members {
		switch m.token {
		case "type", "additionalProperties", "properties", "required":
		case "default":
			p.add(m.pointer(), RuleInputDefault)
		default:
			p.add(m.pointer(), RuleUnsupportedKeyword)
		}
	}
	if t := p.required(n, "type"); p.is(t, '"') && t.text != "object" {
		p.add(t.pointer(), RuleInvalid)
	}
	p.closed(n)
	props := p.required(n, "properties")
	if !p.is(props, '{') || !p.within(props, MaxInputs) {
		return nil
	}
	declared := map[string]bool{}
	for _, m := range props.members {
		if !namePattern.MatchString(m.token) {
			p.add(m.pointer(), RuleInvalid)
		}
		declared[m.token] = true
		p.schema(m, true)
	}
	required := p.names(n.member("required"), declared, RuleUnknownInput)
	if p.seen > before {
		return declared
	}

	a.Params = n.raw
	for _, m := range props.members {
		in := Input{Name: m.token, Required: slices.Contains(required, m.token)}
		if f := m.member("format"); f != nil && f.text == "uuid" && m.member("type").text == "string" {
			in.uuid = true
		}
		if ref := m.member("x-nava-ref"); ref != nil {
			in.Ref = RefKind(ref.text)
		}
		if enum := m.member("enum"); enum != nil {
			for _, v := range enum.items {
				in.enum = append(in.enum, v.raw)
			}
		}
		a.Inputs = append(a.Inputs, in)
	}
	slices.SortFunc(a.Inputs, func(x, y Input) int { return cmp.Compare(x.Name, y.Name) })
	var err error
	if a.schema, err = compile(n.raw, a.Inputs); err != nil {
		p.add(n.pointer(), RuleInvalid) // the checks above leave nothing to refuse
	}
	return declared
}

// closed refuses an object schema that lacks "additionalProperties": false.
func (p parser) closed(n *node) {
	if m := p.required(n, "additionalProperties"); p.is(m, 't') && string(m.raw) != "false" {
		p.add(m.pointer(), RuleInvalid)
	}
}

// names reads a required list: distinct names of declared properties.
func (p parser) names(n *node, declared map[string]bool, unknown string) []string {
	if !p.is(n, '[') {
		return nil
	}
	var out []string
	for _, item := range n.items {
		switch {
		case !p.is(item, '"'):
		case !declared[item.text]:
			p.add(item.pointer(), unknown)
		case slices.Contains(out, item.text):
			p.add(item.pointer(), RuleInvalid)
		default:
			out = append(out, item.text)
		}
	}
	return out
}

// schema checks the schema of an input (top) or of a value inside one. As in
// JSON Schema, a keyword that doesn't concern the type has no effect.
func (p parser) schema(n *node, top bool) {
	if !p.is(n, '{') {
		return
	}
	typ := p.required(n, "type")
	if p.is(typ, '"') && !slices.Contains([]string{"string", "integer", "number", "boolean", "array", "object"}, typ.text) {
		p.add(typ.pointer(), RuleInvalid)
	}
	object := typ != nil && typ.text == "object"
	if object {
		p.closed(n)
	}
	declared := map[string]bool{}
	for _, m := range n.members {
		switch m.token {
		case "type":
		case "title", "description":
			p.is(m, '"')
		case "enum":
			if p.is(m, '[') && (len(m.items) < 1 || len(m.items) > MaxEnum) {
				p.add(m.pointer(), RuleInvalid)
			}
			for _, v := range m.items {
				if v.kind == '[' || v.kind == '{' {
					// With these, each level of nesting would compare the
					// same input values again.
					p.add(v.pointer(), RuleInvalid)
				}
				p.compared(v)
			}
		case "format":
			if p.is(m, '"') && !slices.Contains([]string{"uuid", "date", "date-time"}, m.text) {
				p.add(m.pointer(), RuleInvalid)
			}
		case "minLength", "maxLength", "minItems", "maxItems":
			if _, err := strconv.ParseUint(string(m.raw), 10, 31); err != nil {
				p.add(m.pointer(), RuleInvalid)
			}
		case "minimum", "maximum":
			if p.is(m, '0') {
				p.compared(m)
			}
		case "items":
			p.schema(m, false)
		case "properties":
			if p.is(m, '{') {
				for _, prop := range m.members {
					declared[prop.token] = true
					p.schema(prop, false)
				}
			}
		case "additionalProperties":
			if !object {
				p.closed(n)
			}
		case "required": // below: it needs every property
		case "default":
			p.add(m.pointer(), RuleInputDefault)
		case "x-nava-ref":
			p.reference(n, m, top)
		default:
			p.add(m.pointer(), RuleUnsupportedKeyword)
		}
	}
	p.names(n.member("required"), declared, RuleInvalid)
}

// compared refuses a number that the schema library would compare slowly.
func (p parser) compared(n *node) {
	if n.kind == '0' && !smallNumber(string(n.raw)) {
		p.add(n.pointer(), RuleLimitExceeded)
	}
}

func (p parser) reference(schema, ref *node, top bool) {
	if !p.is(ref, '"') {
		return
	}
	if k := RefKind(ref.text); k != RefGroup && k != RefPrincipal {
		p.add(ref.pointer(), RuleNotAvailable)
		return
	}
	typ, format := schema.member("type"), schema.member("format")
	if !top || typ == nil || typ.text != "string" || format == nil || format.text != "uuid" {
		p.add(ref.pointer(), RuleInvalid)
	}
}

func (p parser) edits(a *Action, n *node, declared map[string]bool) {
	fields := map[string]bool{}
	for _, item := range n.items {
		if !p.is(item, '{') {
			continue
		}
		for _, m := range item.members {
			switch m.token {
			case "set":
			case "link", "unlink":
				p.add(m.pointer(), RuleNotAvailable)
			default:
				p.add(m.pointer(), RuleUnknownMember)
			}
		}
		set := item.member("set")
		if set == nil && item.member("link") == nil && item.member("unlink") == nil {
			p.required(item, "set")
		}
		if !p.is(set, '{') {
			continue
		}
		p.only(set, RuleUnknownMember, "field", "param", "value")
		e := Edit{Field: p.name(set, "field")}
		if fields[e.Field] && e.Field != "" {
			p.add(set.at("field"), RuleDuplicateField)
		}
		fields[e.Field] = true
		value := set.member("value")
		switch {
		case set.member("param") == nil:
			if value = p.required(set, "value"); value != nil {
				e.Value = value.raw
			}
		case value != nil:
			p.add(value.pointer(), RuleInvalid) // one or the other
		default:
			e.Param = p.name(set, "param")
			p.declared(e.Param, declared, set.at("param"))
		}
		a.Edits = append(a.Edits, e)
	}
}

// declared refuses an input the action lacks. An empty name was refused
// already, and nil inputs can't be compared with.
func (p parser) declared(name string, inputs map[string]bool, pointer string) bool {
	if name == "" || inputs == nil {
		return false
	}
	if !inputs[name] {
		p.add(pointer, RuleUnknownInput)
	}
	return inputs[name]
}

func (p parser) sideEffects(a *Action, n *node) {
	seen := map[string]bool{}
	for _, item := range n.items {
		if !p.is(item, '{') {
			continue
		}
		p.only(item, RuleNotAvailable, "start_workflow")
		start := item.member("start_workflow")
		if len(item.members) == 0 {
			p.required(item, "start_workflow")
		}
		if !p.is(start, '{') {
			continue
		}
		p.only(start, RuleUnknownMember, "workflow")
		key := p.name(start, "workflow")
		if seen[key] && key != "" {
			p.add(start.at("workflow"), RuleDuplicateWorkflow)
		}
		seen[key] = true
		a.SideEffects = append(a.SideEffects, StartWorkflow{Workflow: key})
	}
}

// criteria reads the conditions. sound says that the inputs have no problem,
// so what in_group_param needs of them can be judged.
func (p parser) criteria(a *Action, n *node, declared map[string]bool, sound bool) {
	base := n.pointer()
	root, bad := condition.ParseCriteria(n.raw)
	for _, b := range bad {
		p.add(base+b.Pointer, b.Rule)
	}
	if len(bad) > 0 {
		return
	}
	a.Criteria = &root
	root.Leaves(func(ptr string, leaf condition.Node) {
		switch at := base + ptr; {
		case leaf.Param != nil:
			p.declared(leaf.Param.Name, declared, at+"/name")
			if a.input(leaf.Param.Name).uuid {
				leaf.Param.Value = lowerIDs(leaf.Param.Op, leaf.Param.Value)
			}
		case leaf.InGroupParam != nil:
			for _, ref := range []struct {
				member, name string
				kind         RefKind
			}{{"principal", leaf.InGroupParam.Principal, RefPrincipal}, {"group", leaf.InGroupParam.Group, RefGroup}} {
				if !p.declared(ref.name, declared, at+"/"+ref.member) || !sound {
					continue
				}
				if in := a.input(ref.name); !in.Required || in.Ref != ref.kind {
					p.add(at+"/"+ref.member, RuleRequiredReferenceInput)
				}
			}
		}
	})
}

// lowerIDs is a leaf's value with each id it compares with in lower case.
func lowerIDs(op string, value json.RawMessage) json.RawMessage {
	var out []json.RawMessage
	for _, literal := range literals(op, value) {
		if id, ok := condition.ParseID(asString(literal)); ok {
			literal = json.RawMessage(`"` + id.String() + `"`)
		}
		out = append(out, literal)
	}
	if op != condition.OpIn {
		return out[0]
	}
	list, _ := json.Marshal(out) // each is JSON that Parse accepted
	return list
}

// input is the declared input, or the zero Input.
func (a *Action) input(name string) Input {
	i, ok := slices.BinarySearchFunc(a.Inputs, name, func(in Input, name string) int { return cmp.Compare(in.Name, name) })
	if !ok {
		return Input{}
	}
	return a.Inputs[i]
}

// paramsURL is what an action's params are compiled under. It is absolute, so
// the library never looks at the working directory.
const paramsURL = "urn:nava:action-params"

type denyAll struct{}

func (denyAll) Load(string) (any, error) {
	return nil, errors.New("entityactions: schema loading is disabled")
}

// compile compiles params as metadata.Compile does a type's schema: draft
// 2020-12, "format" enforced, no loading, one compiler per schema. The enum of
// an id input is compiled in lower case, as ValidateInputs compares it.
func compile(params []byte, inputs []Input) (*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(params))
	if err != nil {
		return nil, fmt.Errorf("entityactions: params: %w", err)
	}
	for _, in := range inputs {
		if in.uuid {
			lowerEnum(doc, in.Name)
		}
	}
	c := jsonschema.NewCompiler()
	c.UseLoader(denyAll{})
	c.DefaultDraft(jsonschema.Draft2020)
	c.AssertFormat()
	if err := c.AddResource(paramsURL, doc); err != nil {
		return nil, fmt.Errorf("entityactions: params: %w", err)
	}
	sch, err := c.Compile(paramsURL)
	if err != nil {
		return nil, fmt.Errorf("entityactions: params: %w", err)
	}
	return sch, nil
}

// lowerEnum puts the ids in the enum of an input in lower case. The document
// was checked, so what isn't there is simply absent.
func lowerEnum(params any, input string) {
	root, _ := params.(map[string]any)
	properties, _ := root["properties"].(map[string]any)
	schema, _ := properties[input].(map[string]any)
	enum, _ := schema["enum"].([]any)
	for i, v := range enum {
		if s, ok := v.(string); ok {
			enum[i] = lowerID(s)
		}
	}
}
