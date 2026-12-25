package metadata

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
)

// VisibleSchema rewrites the subschemas of one compiled schema so that they
// name none of its hidden top-level properties (ADR-017-E1 E1-6). It keeps an
// allow-list of keywords, so one the platform does not know, which could name
// a field, never passes.
//
// The copy is for rendering a form, not for deciding whether a value is
// valid. Without what is left out it is usually looser than the schema, but it
// can be stricter where a dropped reference sat under "not", "oneOf" or "if"
// ("not": {} refuses every value). The server checks every write against the
// whole schema. The same schema and visible names always give the same copy.
type VisibleSchema struct {
	root    map[string]any
	anchors map[string]string // anchor name -> pointer of its subschema
	visible func(string) bool
	budget  int // bytes of referenced subschemas it may still copy in
	order   memberOrder
}

// NewVisibleSchema reads schema, a stored version's (it compiled once).
// visible reports whether a top-level property may be named.
func NewVisibleSchema(schema json.RawMessage, visible func(string) bool) (*VisibleSchema, error) {
	doc, err := decodeNumbers(schema)
	if err != nil {
		return nil, fmt.Errorf("metadata: visible schema: %w", err)
	}
	root, ok := doc.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("metadata: visible schema: not an object")
	}
	w := walker{bad: &problems{}, schemas: map[string]bool{}, anchors: map[string]bool{}, anchorAt: map[string]string{}, marked: map[string]bool{}}
	w.walk(root, []string{"schema"})
	order := memberOrder{}
	order.read(schema, doc)
	return &VisibleSchema{root: root, anchors: w.anchorAt, visible: visible, budget: MaxSchemaBytes, order: order}, nil
}

// Property returns the subschema of a visible top-level property, the members
// of every "properties" object in the order they were written:
//
//   - an x-nava-rule stays only when its field may be named: a visible
//     top-level property or, inside a nested object, one of its own members;
//   - every $ref and $dynamicRef is replaced by a copy of its target, pruned
//     the same way, because the caller sees neither $defs nor hidden
//     properties. A reference to anything else than $defs or a visible
//     property, into itself, or past the size budget is left out.
func (s *VisibleSchema) Property(raw json.RawMessage) (json.RawMessage, error) {
	node, err := decodeNumbers(raw)
	if err != nil {
		return nil, fmt.Errorf("metadata: visible schema: %w", err)
	}
	s.order.read(raw, node)
	return json.Marshal(s.prune(node, s.visible, nil))
}

// prune copies one subschema. named reports the names a rule here may use;
// open holds the references being copied in around it.
func (s *VisibleSchema) prune(node any, named func(string) bool, open []string) any {
	obj, ok := node.(map[string]any)
	if !ok {
		return node // boolean schema
	}
	out := map[string]any{}
	var refs []any
	for _, kw := range slices.Sorted(maps.Keys(obj)) {
		v := obj[kw]
		switch {
		case kw == "$ref" || kw == "$dynamicRef":
			if t, ok := s.target(v, open); ok {
				refs = append(refs, t)
			}
		case kw == RuleKeyword:
			if r, ok := visibleRule(v, named); ok {
				out[kw] = r
			}
		case kw == "$defs": // copied in where it is used
		case subschemaKind(kw) != notSubschema:
			out[kw] = s.pruneApplicator(kw, v, named, open)
		case slices.Contains(visibleKeywords(), kw):
			out[kw] = v
		}
	}
	if len(refs) == 1 && len(out) == 0 {
		return refs[0]
	}
	if len(refs) > 0 {
		all, _ := out["allOf"].([]any)
		out["allOf"] = append(refs, all...)
	}
	return out
}

// pruneApplicator copies the subschemas keyword kw holds.
func (s *VisibleSchema) pruneApplicator(kw string, v any, named func(string) bool, open []string) any {
	switch v := v.(type) {
	case []any:
		out := make([]any, len(v))
		for i, sub := range v {
			out[i] = s.prune(sub, named, open)
		}
		return out
	case map[string]any:
		if subschemaKind(kw) != subschemaByName {
			return s.prune(v, named, open)
		}
		var names []string
		if kw == "properties" { // a rule in a nested object names its siblings
			members := v
			names = s.order[reflect.ValueOf(members).Pointer()]
			named = func(name string) bool { _, ok := members[name]; return ok }
		}
		out := make(map[string]any, len(v))
		for _, name := range slices.Sorted(maps.Keys(v)) { // in order: they share the budget
			out[name] = s.prune(v[name], named, open)
		}
		if kw == "properties" {
			return orderedObject{names, out}
		}
		return out
	default:
		return v // boolean schema
	}
}

// target returns a pruned copy of what the local reference ref points at,
// without the keywords that only mean something on the property itself; false
// when the reference is to be left out.
func (s *VisibleSchema) target(ref any, open []string) (any, bool) {
	str, _ := ref.(string)
	at, ok := percentDecode(strings.TrimPrefix(str, "#"))
	if !ok {
		return nil, false
	}
	if at != "" && at[0] != '/' {
		at = s.anchors[at]
	}
	if at == "" || slices.Contains(open, at) {
		return nil, false
	}
	tokens := strings.Split(at[1:], "/")
	for i, t := range tokens {
		tokens[i] = strings.ReplaceAll(strings.ReplaceAll(t, "~1", "/"), "~0", "~")
	}
	if len(tokens) < 2 || tokens[0] != "$defs" && (tokens[0] != "properties" || !s.visible(tokens[1])) {
		return nil, false
	}
	node := nodeAt(s.root, tokens)
	obj, ok := node.(map[string]any)
	if !ok {
		_, isBool := node.(bool)
		return node, isBool
	}
	b, err := json.Marshal(obj)
	if err != nil || len(b) > s.budget {
		return nil, false
	}
	s.budget -= len(b)
	obj = maps.Clone(obj)
	maps.DeleteFunc(obj, func(kw string, _ any) bool {
		return kw == "default" || strings.HasPrefix(kw, "x-nava-") && kw != WidgetKeyword
	})
	return s.prune(obj, s.visible, append(slices.Clone(open), at)), true
}

// visibleRule returns the closed form of an x-nava-rule whose field may be
// named; false for any other rule.
func visibleRule(rule any, named func(string) bool) (any, bool) {
	field, ok := ruleWhenField(rule)
	if !ok || !named(field) {
		return nil, false
	}
	r, _ := rule.(map[string]any)
	src, _ := r["when"].(map[string]any)
	when := map[string]any{"field": field}
	for _, kw := range []string{"const", "enum"} {
		if v, ok := src[kw]; ok {
			when[kw] = v
		}
	}
	return map[string]any{"effect": r["effect"], "when": when}, true
}

// visibleKeywords are the keywords, besides the applicators, references and
// x-nava-rule, a visible subschema keeps: they describe the value itself.
// $comment (a note to the author) and anchors are left out.
func visibleKeywords() []string {
	return []string{
		"title", "description", "default", "examples", "deprecated", "readOnly", "writeOnly",
		"type", "enum", "const", "format", "contentEncoding", "contentMediaType",
		"multipleOf", "maximum", "exclusiveMaximum", "minimum", "exclusiveMinimum",
		"maxLength", "minLength", "pattern", "maxItems", "minItems", "uniqueItems", "maxContains", "minContains",
		"maxProperties", "minProperties", "required", "dependentRequired",
		WidgetKeyword, UniqueKeyword, ImmutableKeyword, FilterableKeyword, SearchableKeyword, "x-nava-secret",
	}
}

// decodeNumbers decodes JSON keeping every number as written.
func decodeNumbers(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}
