package metadata

import (
	"cmp"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The only Layout.Format.
const layoutFormat = 1

// Limits on a Layout (ADR-014 L2).
const (
	maxPinned        = 6
	maxSections      = 50
	maxSectionTitle  = 80
	maxLayoutProblem = 100 // errors one refusal reports
)

var sectionKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,40}$`)

// Layout arranges an entity type's form (ADR-014 L1): the fields pinned at
// the top, the named sections, and the requester's form. A field is a
// top-level property name of the same version's schema. A property no list
// names is legal: it renders in a trailing "Other" section.
type Layout struct {
	// Format is the shape's version, always 1.
	Format   int             `json:"format"`
	Pinned   []string        `json:"pinned"`
	Sections []LayoutSection `json:"sections"`
	Portal   *LayoutPortal   `json:"portal,omitempty"`
}

// LayoutSection is a named group of fields.
type LayoutSection struct {
	Key    string   `json:"key"`
	Title  string   `json:"title"`
	Fields []string `json:"fields"`
}

// LayoutPortal is the form a requester fills in. Steps, when not empty, are
// keys of sections, in order.
type LayoutPortal struct {
	Fields []string `json:"fields"`
	Steps  []string `json:"steps,omitempty"`
}

// ErrInvalidLayout is a layout that breaks a rule of ADR-014 L2. Each error's
// Path is a JSON pointer into the definition ("/layout/pinned/0"), sorted; at
// most 100 are reported.
type ErrInvalidLayout struct{ Errors []FieldError }

func (e *ErrInvalidLayout) Error() string {
	paths := make([]string, len(e.Errors))
	for i, fe := range e.Errors {
		paths[i] = fe.Path
	}
	return "metadata: invalid layout at " + strings.Join(paths, ", ")
}

// layoutProblems collects what a layout is refused for.
type layoutProblems []FieldError

// add refuses the value at tokens below /layout.
func (p *layoutProblems) add(code string, tokens ...string) {
	*p = append(*p, FieldError{Path: "/layout" + pointer(tokens...), Code: code})
}

func (p layoutProblems) err() error {
	if len(p) == 0 {
		return nil
	}
	slices.SortFunc(p, func(a, b FieldError) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Code, b.Code))
	})
	return &ErrInvalidLayout{Errors: p[:min(len(p), maxLayoutProblem)]}
}

// ParseLayout decodes a layout, refusing with *ErrInvalidLayout a value that
// does not have Layout's shape: a wrong type, a missing or unknown member, a
// format other than 1. CompileNew checks the rest, against the schema.
func ParseLayout(raw json.RawMessage) (*Layout, error) {
	var bad layoutProblems
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		doc = nil // not JSON: refused below as not an object
	}
	l := &Layout{Pinned: []string{}, Sections: []LayoutSection{}}
	top, ok := bad.object(doc, nil, []string{"format"}, "pinned", "sections", "portal")
	if !ok {
		return nil, bad.err()
	}
	if f, present := top["format"]; present {
		switch n, isNumber := f.(float64); {
		case !isNumber:
			bad.add("type", "format")
		case n != layoutFormat:
			bad.add("unsupported", "format")
		}
		l.Format = layoutFormat
	}
	if v, present := top["pinned"]; present {
		l.Pinned = bad.strings(v, "pinned")
	}
	if v, present := top["sections"]; present {
		items, isArray := v.([]any)
		if !isArray {
			bad.add("type", "sections")
		}
		for i, item := range items {
			at := []string{"sections", strconv.Itoa(i)}
			if m, ok := bad.object(item, at, []string{"key", "title", "fields"}); ok {
				l.Sections = append(l.Sections, LayoutSection{
					Key:    bad.string(m, at, "key"),
					Title:  bad.string(m, at, "title"),
					Fields: bad.members(m, at, "fields"),
				})
			}
		}
	}
	if v, present := top["portal"]; present {
		at := []string{"portal"}
		if m, ok := bad.object(v, at, []string{"fields"}, "steps"); ok {
			l.Portal = &LayoutPortal{Fields: bad.members(m, at, "fields"), Steps: bad.members(m, at, "steps")}
		}
	}
	if err := bad.err(); err != nil {
		return nil, err
	}
	return l, nil
}

// object reads v, the value at path at, as an object with every required
// member and no member outside required and optional.
func (p *layoutProblems) object(v any, at, required []string, optional ...string) (map[string]any, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		p.add("type", at...)
		return nil, false
	}
	for _, name := range required {
		if _, present := m[name]; !present {
			p.add("required", append(slices.Clone(at), name)...)
		}
	}
	for name := range m {
		if !slices.Contains(required, name) && !slices.Contains(optional, name) {
			p.add("unknown_member", append(slices.Clone(at), name)...)
		}
	}
	return m, true
}

// string reads member name of m; a missing one is object's to report.
func (p *layoutProblems) string(m map[string]any, at []string, name string) string {
	v, present := m[name]
	s, ok := v.(string)
	if present && !ok {
		p.add("type", append(slices.Clone(at), name)...)
	}
	return s
}

// members reads member name of m as an array of strings; nil when missing.
func (p *layoutProblems) members(m map[string]any, at []string, name string) []string {
	v, present := m[name]
	if !present {
		return nil
	}
	return p.strings(v, append(slices.Clone(at), name)...)
}

// strings reads v, the value at path at, as an array of strings.
func (p *layoutProblems) strings(v any, at ...string) []string {
	items, ok := v.([]any)
	if !ok {
		p.add("type", at...)
		return nil
	}
	out := make([]string, len(items))
	for i, item := range items {
		if out[i], ok = item.(string); !ok {
			p.add("type", append(slices.Clone(at), strconv.Itoa(i))...)
		}
	}
	return out
}

// CheckLayout checks l against the compiled schema (ADR-014 L2). It gives
// *ErrInvalidLayout with a pointer to every offending place. A category field
// counts as a property, and one its category requires must be on the portal
// form (ADR-015 D11). A nil l, the default rendering, is valid.
func (c *Compiled) CheckLayout(l *Layout) error {
	if l == nil {
		return nil
	}
	var bad layoutProblems
	props := c.allProperties()

	// placed is where each field is: pinned, or in the section of that key.
	const inPinned = "" // no section key is empty
	placed := map[string]string{}
	place := func(name, where string, at ...string) {
		_, known := props[name]
		_, twice := placed[name]
		switch {
		case !known:
			bad.add("unknown_property", at...)
		case twice:
			bad.add("duplicate", at...)
		default:
			placed[name] = where
		}
	}
	if len(l.Pinned) > maxPinned {
		bad.add("max_items", "pinned")
	}
	for i, name := range l.Pinned {
		place(name, inPinned, "pinned", strconv.Itoa(i))
	}
	if len(l.Sections) > maxSections {
		bad.add("max_items", "sections")
	}
	sections := map[string]bool{}
	for i, s := range l.Sections {
		at := strconv.Itoa(i)
		switch {
		case !sectionKeyPattern.MatchString(s.Key):
			bad.add("pattern", "sections", at, "key")
		case sections[s.Key]:
			bad.add("duplicate", "sections", at, "key")
		}
		sections[s.Key] = true
		if n := len([]rune(s.Title)); n < 1 || n > maxSectionTitle {
			bad.add("length", "sections", at, "title")
		} else if strings.ContainsRune(s.Title, 0) {
			bad.add("invalid_character", "sections", at, "title") // jsonb cannot store it
		}
		for j, name := range s.Fields {
			place(name, s.Key, "sections", at, "fields", strconv.Itoa(j))
		}
	}
	if l.Portal != nil {
		c.checkPortal(l.Portal, props, sections, placed, &bad)
	}
	return bad.err()
}

// checkPortal checks the requester's form. placed is the section key of each
// placed field, "" for a pinned one.
func (c *Compiled) checkPortal(p *LayoutPortal, props map[string]any, sections map[string]bool, placed map[string]string, bad *layoutProblems) {
	steps := map[string]bool{"": true} // pinned fields show in the first step
	for i, key := range p.Steps {
		switch {
		case !sections[key]:
			bad.add("unknown_section", "portal", "steps", strconv.Itoa(i))
		case steps[key]:
			bad.add("duplicate", "portal", "steps", strconv.Itoa(i))
		}
		steps[key] = true
	}
	listed := map[string]bool{}
	for i, name := range p.Fields {
		at := []string{"portal", "fields", strconv.Itoa(i)}
		where, isPlaced := placed[name]
		switch {
		case props[name] == nil:
			bad.add("unknown_property", at...)
		case listed[name]:
			bad.add("duplicate", at...)
		case len(p.Steps) > 0 && (!isPlaced || !steps[where]):
			bad.add("not_in_step", at...)
		}
		listed[name] = true
	}
	required := stringSet(c.doc["required"])
	for _, key := range c.CategoryKeys() {
		for _, name := range c.RequiredIn(key) {
			required[name] = true
		}
	}
	for name := range required {
		_, hasDefault := c.defaults[name]
		column := c.fixedColumns[name]
		if !listed[name] && !hasDefault && column != ColumnState && column != ColumnRequesterID {
			bad.add("required:"+name, "portal", "fields")
		}
	}
}
