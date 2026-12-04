package metadata

import (
	"slices"
	"strconv"
)

// Widget form hints (ADR-007 D8, PLAN-008 contract C8). The widget renderer
// reads them; the syntax is in widget/README.md. Both are annotations: the
// server never evaluates them, so adding, changing or removing one is
// Compatible.
const (
	// WidgetKeyword picks an input for a property, e.g. "textarea".
	WidgetKeyword = "x-nava-widget"
	// RuleKeyword shows or hides a property in the form:
	// {"effect": "SHOW"|"HIDE", "when": {"field": "<sibling>", "const": v | "enum": [v, ...]}}.
	RuleKeyword = "x-nava-rule"
)

// isFormHint reports whether kw is a widget form hint.
func isFormHint(kw string) bool { return kw == WidgetKeyword || kw == RuleKeyword }

// ruleSite is one x-nava-rule found by the walker.
type ruleSite struct {
	path  []string // the subschema carrying the rule, from /schema
	value any
}

// ruleWhenField returns the rule's when.field, if it is a string.
func ruleWhenField(rule any) (string, bool) {
	r, _ := rule.(map[string]any)
	when, _ := r["when"].(map[string]any)
	f, ok := when["field"].(string)
	return f, ok
}

// recordRule records a rule and its const and enum as value sites, so
// checkMarked refuses them where they could set a marked value (C8).
func (w *walker) recordRule(v any, path []string) {
	w.rules = append(w.rules, ruleSite{path: slices.Clone(path), value: v})
	r, _ := v.(map[string]any)
	when, ok := r["when"].(map[string]any)
	if !ok {
		return
	}
	for _, kw := range []string{"const", "enum"} {
		if _, ok := when[kw]; ok {
			w.valueSites = append(w.valueSites, append(slices.Clone(path), RuleKeyword, "when", kw))
		}
	}
}

// checkRules enforces contract C8 on every rule that sits on a property
// (path ends in properties/<name>), against the object schema holding it.
// The rule is refused, at its own pointer, when its property is in that
// object's "required" (the server does not evaluate rules, so a hidden
// required field could never be submitted), when when.field names a sibling
// marked x-nava-secret or writeOnly (the rule's value would spell out the
// secret, ADR-004 R6), or when that sibling carries a rule itself (no chains).
// Outside every top-level property's subtree (e.g. in a root allOf) a rule
// that names a marked property is refused as well, since its object may be
// the root instance. A rule not on a property has no sibling to check; its
// const and enum are value sites, so checkMarked still sees them.
func (w *walker) checkRules(doc map[string]any) {
	for _, r := range w.rules {
		n := len(r.path)
		if n < 3 || r.path[n-2] != "properties" {
			continue
		}
		name := r.path[n-1]
		parent, _ := nodeAt(doc, r.path[1:n-2]).(map[string]any)
		at := append(slices.Clone(r.path), RuleKeyword)
		if stringSet(parent["required"])[name] {
			w.bad.add(at...)
			continue
		}
		field, ok := ruleWhenField(r.value)
		if !ok {
			continue
		}
		siblings, _ := parent["properties"].(map[string]any)
		sib, _ := siblings[field].(map[string]any)
		_, chained := sib[RuleKeyword]
		// A rule outside every top-level property's subtree sits on an object
		// that may be the root instance, whose marked members it could name.
		secret := w.marked[field] && (n <= 3 || r.path[1] != "properties")
		for kw, v := range sib {
			if b, _ := v.(bool); b && isSecretKeyword(kw) {
				secret = true
			}
		}
		if secret || chained {
			w.bad.add(at...)
		}
	}
}

// nodeAt returns the value at the JSON pointer tokens below doc, or nil.
func nodeAt(doc any, tokens []string) any {
	cur := doc
	for _, t := range tokens {
		switch v := cur.(type) {
		case map[string]any:
			cur = v[t]
		case []any:
			i, err := strconv.Atoi(t)
			if err != nil || i < 0 || i >= len(v) {
				return nil
			}
			cur = v[i]
		default:
			return nil
		}
	}
	return cur
}

// withoutHints returns the value of keyword kw with every widget form hint
// removed from the subschemas it holds, so Classify can compare the rest.
// Data keywords and unknown keywords are returned unchanged.
func withoutHints(kw string, v any) any {
	switch subschemaKind(kw) {
	case oneSubschema:
		return schemaWithoutHints(v)
	case subschemaArray:
		arr, ok := v.([]any)
		if !ok {
			return v
		}
		out := make([]any, len(arr))
		for i, s := range arr {
			out[i] = schemaWithoutHints(s)
		}
		return out
	case subschemaByName:
		m, ok := v.(map[string]any)
		if !ok {
			return v
		}
		out := make(map[string]any, len(m))
		for name, s := range m {
			out[name] = schemaWithoutHints(s)
		}
		return out
	default:
		return v
	}
}

// schemaWithoutHints copies one subschema without its form hints.
func schemaWithoutHints(s any) any {
	obj, ok := s.(map[string]any)
	if !ok {
		return s // boolean schema
	}
	out := make(map[string]any, len(obj))
	for kw, v := range obj {
		if !isFormHint(kw) {
			out[kw] = withoutHints(kw, v)
		}
	}
	return out
}
