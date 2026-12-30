package metadata

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Limits on Definition.Categories (ADR-015 D1). Its depth limit is
// MaxSchemaDepth.
const (
	// MaxCategoriesBytes is the largest Definition.Categories, in bytes.
	MaxCategoriesBytes = 64 << 10
	// MaxCategories is the most items a definition's categories hold.
	MaxCategories = 50
)

// CategoryFieldConflictError is returned by Compile when a category field
// reuses a shared field's name, or two categories define one name differently
// (ADR-015 D2). Paths holds one pointer per clash,
// /categories/items/<key>/properties/<name>, sorted. It is returned only when
// nothing else is wrong with the definition.
type CategoryFieldConflictError struct{ Paths []string }

func (e *CategoryFieldConflictError) Error() string {
	return "metadata: category field conflict at " + strings.Join(e.Paths, ", ")
}

// category is one item of a definition's categories.
type category struct {
	props    map[string]map[string]any
	fields   []string // the names of props, sorted
	required []string // sorted
	retired  bool
	// schema is the shared schema with props merged in, compiled on first use.
	// It is safe for concurrent use.
	schema func() (*jsonschema.Schema, error)
}

// categorySet is a definition's categories. It is read only once built.
type categorySet struct {
	selector string
	items    map[string]*category
	keys     []string // of items, sorted
	fields   []string // of every item, sorted, no repeats
	// schemaRaw and raw are the definition's bytes, which FormSchema splices so
	// the fields keep their written order.
	schemaRaw, raw json.RawMessage
}

// categoryRootKeywords are the keywords the schema root may hold on a type
// with categories (D1). Any other could let a category field the caller cannot
// see decide an answer.
func categoryRootKeywords() []string {
	return []string{"$schema", "$id", "$comment", "title", "description", "type", "properties", "required", "additionalProperties", "$defs"}
}

// categoryBannedKeywords are the keywords a category field may not carry (D3).
func categoryBannedKeywords() []string {
	return []string{"default", UniqueKeyword, ImmutableKeyword, RuleKeyword, "x-nava-secret", "writeOnly"}
}

// categoryPath is the pointer tokens of an item, or of what is below it.
func categoryPath(key string, below ...string) []string {
	return append([]string{"categories", "items", key}, below...)
}

// parseCategories checks D1 to D3 and returns the categories, with the
// pointers of D2's clashes. The result is complete only when bad stays empty.
// What needs a category's fields merged into the schema is checkMerged's.
func parseCategories(d Definition, doc map[string]any, shared map[string]map[string]any, bad *problems) (set *categorySet, clashes []string) {
	checkCategoryRoot(doc, shared, bad)
	top, ok := decodeDocument(d.Categories, "categories", MaxCategoriesBytes, bad)
	if !ok {
		return nil, nil
	}
	for name := range top {
		if !slices.Contains([]string{"format", "field", "items"}, name) {
			bad.add("categories", name)
		}
	}
	if top["format"] != json.Number("1") {
		bad.add("categories", "format")
	}
	selector, _ := top["field"].(string)
	values, isSelector := selectorValues(shared[selector])
	if _, mapped := d.FixedColumns[selector]; mapped || !isSelector {
		isSelector = false
		bad.add("categories", "field")
	}
	items, _ := top["items"].(map[string]any)
	if len(items) < 1 || len(items) > MaxCategories {
		bad.add("categories", "items")
		return nil, nil
	}
	set = &categorySet{
		selector: selector, items: map[string]*category{}, keys: slices.Sorted(maps.Keys(items)),
		schemaRaw: bytes.Clone(d.Schema), raw: bytes.Clone(d.Categories),
	}
	first := map[string]map[string]any{} // each field's definition in the first category that has it
	for _, key := range set.keys {
		// CategoryOf gives "" for a record with no category, so it names none.
		if isSelector && (key == "" || !values[key]) {
			bad.add(categoryPath(key)...)
		}
		cat := parseCategory(key, items[key], bad)
		set.items[key] = cat
		for _, name := range cat.fields {
			prev, seen := first[name]
			if _, isShared := shared[name]; isShared || seen && !reflect.DeepEqual(prev, cat.props[name]) {
				clashes = append(clashes, pointer(categoryPath(key, "properties", name)...))
			}
			if !seen {
				first[name] = cat.props[name]
			}
		}
	}
	slices.Sort(clashes)
	set.fields = slices.Sorted(maps.Keys(first))
	return set, clashes
}

// checkCategoryRoot refuses a root keyword outside categoryRootKeywords, and a
// required name that is not a shared field.
func checkCategoryRoot(doc map[string]any, shared map[string]map[string]any, bad *problems) {
	for kw := range doc {
		if !slices.Contains(categoryRootKeywords(), kw) {
			bad.add("schema", kw)
		}
	}
	required, _ := doc["required"].([]any)
	for i, v := range required {
		name, _ := v.(string)
		if _, ok := shared[name]; !ok {
			bad.add("schema", "required", strconv.Itoa(i))
		}
	}
}

// selectorValues returns the enum of p, a shared property, as a set; false
// when p cannot be a selector.
func selectorValues(p map[string]any) (map[string]bool, bool) {
	if p["type"] != "string" || !allStrings(p["enum"]) || hasAny(p, []string{"default", "x-nava-secret", "writeOnly", RuleKeyword}) {
		return nil, false
	}
	return stringSet(p["enum"]), true
}

// parseCategory reads one item, adding a pointer for each rule it breaks.
func parseCategory(key string, v any, bad *problems) *category {
	cat := &category{props: map[string]map[string]any{}}
	item, ok := v.(map[string]any)
	if !ok {
		bad.add(categoryPath(key)...)
		return cat
	}
	for name := range item {
		if !slices.Contains([]string{"properties", "required", "retired"}, name) {
			bad.add(categoryPath(key, name)...)
		}
	}
	props, ok := item["properties"].(map[string]any)
	if !ok {
		bad.add(categoryPath(key, "properties")...)
	}
	for name, v := range props {
		p, ok := v.(map[string]any)
		if !ok {
			bad.add(categoryPath(key, "properties", name)...)
			continue
		}
		for _, kw := range categoryBannedKeywords() {
			if _, has := p[kw]; has {
				bad.add(categoryPath(key, "properties", name, kw)...)
			}
		}
		cat.props[name] = p
	}
	cat.fields = slices.Sorted(maps.Keys(cat.props))
	if v, present := item["retired"]; present {
		if cat.retired, ok = v.(bool); !ok {
			bad.add(categoryPath(key, "retired")...)
		}
	}
	if v, present := item["required"]; present {
		names, ok := v.([]any)
		if !ok {
			bad.add(categoryPath(key, "required")...)
		}
		for i, v := range names {
			name, _ := v.(string)
			if _, own := props[name]; !own || slices.Contains(cat.required, name) {
				bad.add(categoryPath(key, "required", strconv.Itoa(i))...)
				continue
			}
			cat.required = append(cat.required, name)
		}
		slices.Sort(cat.required)
	}
	return cat
}

// filterable returns the flagged category fields, one per name.
func (s *categorySet) filterable(bad *problems) []FilterableField {
	var out []FilterableField
	seen := map[string]bool{}
	for _, key := range s.keys {
		for _, f := range collectFilterable(s.items[key].props, bad, categoryPath(key, "properties")...) {
			if !seen[f.Key] {
				seen[f.Key] = true
				out = append(out, f)
			}
		}
	}
	return out
}

// mergedSchema is doc with the category's fields among its properties. It
// shares doc's values, which nothing changes.
func (cat *category) mergedSchema(doc map[string]any) map[string]any {
	shared, _ := doc["properties"].(map[string]any)
	props := make(map[string]any, len(shared)+len(cat.props))
	for name, p := range cat.props {
		props[name] = p
	}
	maps.Copy(props, shared) // on a clash, which Compile refuses, the shared field stays
	merged := maps.Clone(doc)
	merged["properties"] = props
	return merged
}

// prepare sets each category's schema, compiled on first use.
func (s *categorySet) prepare(doc map[string]any) {
	for _, cat := range s.items {
		cat.schema = sync.OnceValues(func() (*jsonschema.Schema, error) {
			c := newSchemaCompiler()
			if err := c.AddResource(schemaURL, cat.mergedSchema(doc)); err != nil {
				return nil, err
			}
			return compileSchema(c, schemaURL)
		})
	}
}

// checkMerged runs Compile's schema checks on every category's merged schema
// and compiles it. Create, publish and seed pay for this; a read does not
// (CompileNew).
func (s *categorySet) checkMerged(doc map[string]any, bad *problems) error {
	for _, key := range s.keys {
		cat := s.items[key]
		var found problems
		if _, err := checkShape(cat.mergedSchema(doc), &found); err != nil {
			if refused, ok := errors.AsType[*RefusalError](err); ok {
				return &RefusalError{Code: refused.Code, Paths: cat.definitionPaths(key, refused.Paths)}
			}
			return err
		}
		if len(found) == 0 {
			if _, err := cat.schema(); err != nil {
				schemaErrorPaths(err, &found)
			}
		}
		*bad = append(*bad, cat.definitionPaths(key, found)...)
	}
	return nil
}

// definitionPaths turns pointers into the merged schema into pointers into the
// definition: below the category's own field, or else the category itself.
func (cat *category) definitionPaths(key string, paths []string) []string {
	out := make([]string, len(paths))
	for i, path := range paths {
		out[i] = pointer(categoryPath(key)...)
		for _, name := range cat.fields {
			rest, ok := strings.CutPrefix(path, pointer("schema", "properties", name))
			if ok && (rest == "" || rest[0] == '/') {
				out[i] = pointer(categoryPath(key, "properties", name)...) + rest
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// forRecord returns the schema that checks a record of the category, the
// record without the fields of other categories, and one not_in_category error
// for each of those.
func (s *categorySet) forRecord(shared *jsonschema.Schema, key string, data map[string]any) (*jsonschema.Schema, map[string]any, []FieldError, error) {
	sch := shared
	var own map[string]map[string]any
	if cat, ok := s.items[key]; ok {
		var err error
		if sch, err = cat.schema(); err != nil {
			return nil, nil, nil, err
		}
		own = cat.props
	}
	var foreign []FieldError
	rest := data
	for _, name := range s.fields {
		_, sent := data[name]
		if _, mine := own[name]; !sent || mine {
			continue
		}
		if len(foreign) == 0 {
			rest = maps.Clone(data)
		}
		delete(rest, name)
		foreign = append(foreign, FieldError{Path: pointer(name), Code: "not_in_category"})
	}
	return sch, rest, foreign, nil
}

// Selector returns the shared field that holds a record's category, "" when
// the type has no categories (ADR-015 D1).
func (c *Compiled) Selector() string {
	if c.categories == nil {
		return ""
	}
	return c.categories.selector
}

// CategoryFields returns every category's fields, retired items' too, sorted.
func (c *Compiled) CategoryFields() []string {
	if c.categories == nil {
		return nil
	}
	return slices.Clone(c.categories.fields)
}

// CategoryKeys returns the keys of the categories, sorted.
func (c *Compiled) CategoryKeys() []string {
	if c.categories == nil {
		return nil
	}
	return slices.Clone(c.categories.keys)
}

func (c *Compiled) category(key string) *category {
	if c.categories == nil {
		return nil
	}
	return c.categories.items[key]
}

// FieldsOf returns the category's fields, sorted; nil when there is no such
// category.
func (c *Compiled) FieldsOf(category string) []string {
	cat := c.category(category)
	if cat == nil {
		return nil
	}
	return append([]string{}, cat.fields...)
}

// RequiredIn returns the category's required fields, sorted.
func (c *Compiled) RequiredIn(category string) []string {
	cat := c.category(category)
	if cat == nil {
		return nil
	}
	return slices.Clone(cat.required)
}

// Retired reports whether the category is retired: no record may enter it
// (ADR-015 D6).
func (c *Compiled) Retired(category string) bool {
	cat := c.category(category)
	return cat != nil && cat.retired
}

// CategoryOf returns the record's category: its selector's value, "" when that
// is absent or not a string. The value may have no item.
func (c *Compiled) CategoryOf(data map[string]any) string {
	if c.categories == nil {
		return ""
	}
	s, _ := data[c.categories.selector].(string)
	return s
}

// allProperties returns the shared properties and every category's.
func (c *Compiled) allProperties() map[string]any {
	shared, _ := c.doc["properties"].(map[string]any)
	if c.categories == nil {
		return shared
	}
	out := maps.Clone(shared)
	for _, cat := range c.categories.items {
		for name, p := range cat.props {
			out[name] = p
		}
	}
	return out
}

// classifyCategories applies ADR-015 D6. Adding categories, an item or a field,
// changing what a category requires, and retiring an item are Compatible.
func classifyCategories(prev, next *categorySet, c *classifier) {
	switch {
	case prev == nil:
		return
	case next == nil:
		c.breaks("categories")
		return
	case prev.selector != next.selector:
		c.breaks("categories", "field")
	}
	for _, key := range prev.keys {
		n, ok := next.items[key]
		if !ok {
			c.breaks(categoryPath(key)...)
			continue
		}
		for name, p := range prev.items[key].props {
			at := categoryPath(key, "properties", name)
			if np, ok := n.props[name]; ok {
				classifyProperty(at, p, np, c)
			} else {
				c.breaks(at...)
			}
		}
	}
}

// categoryTypeChanges returns the pointers of the category fields prev flags
// that next indexes as another type (ADR-006 D8).
func categoryTypeChanges(prev, next *categorySet) []string {
	if prev == nil || next == nil {
		return nil
	}
	var paths []string
	for _, key := range prev.keys {
		n, ok := next.items[key]
		if !ok {
			continue
		}
		for name, p := range prev.items[key].props {
			np, ok := n.props[name]
			if !ok || !isFilterable(p) {
				continue
			}
			was, _ := filterableValueType(p)
			if now, certain := filterableValueType(np); !certain || now != was {
				paths = append(paths, pointer(categoryPath(key, "properties", name)...))
			}
		}
	}
	return paths
}
