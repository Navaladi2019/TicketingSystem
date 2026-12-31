package metadata

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

var (
	keyPattern    = regexp.MustCompile(`^[a-z][a-z0-9_]{1,40}$`)
	prefixPattern = regexp.MustCompile(`^[A-Z]{2,6}$`)
)

// schemaURL is the URL each definition's schema is registered under in its
// own compiler. It is absolute, so the library never consults the working
// directory to resolve it.
const schemaURL = "urn:nava:entity-schema"

// draft2020URL is the only $schema a definition may name.
const draft2020URL = "https://json-schema.org/draft/2020-12/schema"

// errLoadDenied is what denyAllLoader returns. It never reaches a caller:
// Compile maps every compiler error to a path.
var errLoadDenied = errors.New("metadata: schema loading is disabled")

// denyAllLoader refuses every URL. v6's NewCompiler installs FileLoader{} by
// default (roots.go:23); Compile replaces it with this so no schema can read
// a file or reach the network (TICK-363).
type denyAllLoader struct{}

func (denyAllLoader) Load(string) (any, error) { return nil, errLoadDenied }

// newSchemaCompiler returns a fresh compiler. Compile calls it once per call
// and never shares the result: a compiler keeps a registry of every $id it
// has seen, so a shared one would let tenant B's "$ref":"urn:x" resolve
// against tenant A's "$id":"urn:x".
func newSchemaCompiler() *jsonschema.Compiler {
	c := jsonschema.NewCompiler()
	c.UseLoader(denyAllLoader{})
	c.DefaultDraft(jsonschema.Draft2020)
	c.AssertFormat() // TICK-360 (c): "format" is an assertion, not an annotation
	return c
}

// Kinds of keyword value walkSchema descends through. Data keywords (enum,
// const, default, examples) and unknown keywords are never walked, so data is
// never mistaken for a schema.
const (
	notSubschema    = iota
	oneSubschema    // the value is a subschema
	subschemaArray  // the value is an array of subschemas
	subschemaByName // the value is an object whose values are subschemas
)

func subschemaKind(kw string) int {
	switch kw {
	case "additionalProperties", "contains", "else", "if", "items", "not", "propertyNames",
		"then", "unevaluatedItems", "unevaluatedProperties", "contentSchema":
		return oneSubschema
	case "allOf", "anyOf", "oneOf", "prefixItems":
		return subschemaArray
	case "$defs", "dependentSchemas", "patternProperties", "properties":
		return subschemaByName
	default:
		return notSubschema
	}
}

// problems collects the JSON pointers Compile refuses.
type problems []string

func (p *problems) add(tokens ...string) { *p = append(*p, pointer(tokens...)) }

func (p problems) err() error {
	if len(p) == 0 {
		return nil
	}
	paths := slices.Clone(p)
	slices.Sort(paths)
	return &ErrInvalidDefinition{Paths: slices.Compact(paths)}
}

// Compile checks a definition and compiles its schema. A refused definition
// gives *ErrInvalidDefinition with every offending path, or, when nothing else
// is wrong, *CategoryFieldConflictError. Each category compiles on first use
// (CompileNew compiles them all).
func Compile(d Definition) (*Compiled, error) {
	c, clashes, err := compileDefinition(d)
	if err != nil {
		return nil, err
	}
	if len(clashes) > 0 {
		return nil, &CategoryFieldConflictError{Paths: clashes}
	}
	return c, nil
}

// compileDefinition is Compile, with ADR-015 D2's clashes returned apart.
func compileDefinition(d Definition) (_ *Compiled, clashes []string, _ error) {
	var bad problems
	if !keyPattern.MatchString(d.Key) {
		bad.add("key")
	}
	if !prefixPattern.MatchString(d.NumberPrefix) {
		bad.add("number_prefix")
	}
	mode := d.NumberingMode
	if mode == "" {
		mode = NumberingGaps
	}
	if !mode.Valid() {
		bad.add("numbering_mode")
	}
	checkStates(d.States, &bad)

	doc, ok := decodeDocument(d.Schema, "schema", MaxSchemaBytes, &bad)
	if !ok {
		return nil, nil, bad.err()
	}
	props, refused := checkShape(doc, &bad)
	if refused != nil {
		return nil, nil, refused
	}
	filterable := collectFilterable(props, &bad, "schema", "properties")
	var categories *categorySet
	if d.Categories != nil {
		if categories, clashes = parseCategories(d, doc, props, &bad); categories != nil {
			filterable = append(filterable, categories.filterable(&bad)...)
			slices.SortFunc(filterable, func(a, b FilterableField) int { return strings.Compare(a.Key, b.Key) })
		}
	}
	if len(bad) > 0 {
		return nil, nil, bad.err()
	}

	c, err := newDocumentCompiler(doc)
	if err != nil {
		bad.add("schema")
		return nil, nil, bad.err()
	}
	sch, err := c.compile("")
	if err != nil {
		schemaErrorPaths(err, &bad)
		return nil, nil, bad.err()
	}

	defaults, heavyDefault := checkDefaults(c, props, &bad)
	checkFixedColumns(d, props, &bad)
	if len(bad) > 0 {
		return nil, nil, bad.err()
	}

	var unique, immutable []string
	for name, p := range props {
		if v, _ := p[UniqueKeyword].(bool); v {
			unique = append(unique, name)
		}
		if v, _ := p[ImmutableKeyword].(bool); v {
			immutable = append(immutable, name)
		}
	}
	slices.Sort(unique)
	slices.Sort(immutable)

	fixed := make(map[string]string, len(d.FixedColumns))
	maps.Copy(fixed, d.FixedColumns)
	if categories != nil {
		categories.prepare(doc)
	}
	return &Compiled{
		key:           d.Key,
		numberPrefix:  d.NumberPrefix,
		numberingMode: mode,
		fixedColumns:  fixed,
		states: StateModel{
			Initial:     d.States.Initial,
			States:      slices.Clone(d.States.States),
			Transitions: cloneTransitions(d.States.Transitions),
		},
		schema:       sch,
		doc:          doc,
		defaults:     defaults,
		heavyDefault: heavyDefault,
		unique:       unique,
		immutable:    immutable,
		filterable:   filterable,
		categories:   categories,
	}, clashes, nil
}

// CompileNew is Compile for a definition being created, published or seeded:
// it also refuses a property with both a default and x-nava-unique (ADR-009
// D13), because a backfill would write the same default into every record that
// lacks the key, and two records would share a unique value. Compile alone
// does not refuse it, so a stored version that already has the pair still
// compiles when it is read (D15 lists such types; the rollout skips them).
// It also compiles every category's merged schema (ADR-015 D1) and checks
// d.Layout (ADR-014 L2), refusing it with *ErrInvalidLayout. And it refuses
// defaults that take more than maxWork to check (TICK-1954): Compile reads such
// a type without checking them.
func CompileNew(d Definition) (*Compiled, error) {
	c, clashes, err := compileDefinition(d)
	if err != nil {
		return nil, err
	}
	var bad problems
	if c.categories != nil {
		if err := c.categories.checkMerged(c.doc, &bad); err != nil {
			return nil, err
		}
	}
	if c.heavyDefault != "" {
		bad = append(bad, c.heavyDefault)
	}
	for _, name := range c.unique {
		if _, ok := c.defaults[name]; ok {
			bad.add("schema", "properties", name, "default")
		}
	}
	if err := bad.err(); err != nil {
		return nil, err
	}
	if len(clashes) > 0 {
		return nil, &CategoryFieldConflictError{Paths: clashes}
	}
	if err := c.CheckLayout(d.Layout); err != nil {
		return nil, err
	}
	return c, nil
}

// decodeDocument decodes raw, the definition's member root, as a JSON object. It enforces the size cap, the depth cap and the no-duplicate-keys
// rule (TICK-360 (d), (e)) in one token pass, then decodes the document with
// numbers kept exact. Duplicate keys are refused because Go keeps the last
// value and PostgreSQL's json type keeps every one, so two readers could see
// two different schemas.
func decodeDocument(raw json.RawMessage, root string, maxBytes int, bad *problems) (map[string]any, bool) {
	if len(raw) == 0 {
		bad.add(root)
		return nil, false
	}
	if len(raw) > maxBytes {
		bad.add(root)
		return nil, false
	}
	// encoding/json v1 below turns invalid UTF-8 and a lone surrogate escape
	// into U+FFFD without an error, so the stored bytes and the compiled
	// schema would differ; the encoding/json/v2 policy refuses them first
	// (TICK-964). Duplicate keys are left to scanDocument, which reports
	// every one, not only the first.
	if ptr, invalid := invalidUTF8At(raw); invalid {
		*bad = append(*bad, pointer(root)+ptr)
		return nil, false
	}
	if !scanDocument(raw, root, bad) {
		return nil, false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil || doc == nil {
		bad.add(root)
		return nil, false
	}
	return doc, true
}

// scanFrame is one open object or array during scanDocument.
type scanFrame struct {
	path   []string
	object bool
	keys   map[string]bool
	next   int    // next array index
	key    string // pending object key
	hasKey bool
}

// scanDocument walks the token stream once, refusing malformed JSON, trailing
// data, nesting deeper than MaxSchemaDepth and duplicate object keys.
func scanDocument(raw []byte, root string, bad *problems) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var stack []*scanFrame
	ok := true
	// childPath is the path of the value that the next token starts.
	childPath := func() []string {
		if len(stack) == 0 {
			return []string{root}
		}
		top := stack[len(stack)-1]
		var tok string
		if top.object {
			tok = top.key
			top.hasKey = false
		} else {
			tok = strconv.Itoa(top.next)
			top.next++
		}
		return append(slices.Clone(top.path), tok)
	}
	for {
		t, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			bad.add(root)
			return false
		}
		if len(stack) > 0 {
			top := stack[len(stack)-1]
			if top.object && !top.hasKey {
				if d, isDelim := t.(json.Delim); isDelim && d == '}' {
					stack = stack[:len(stack)-1]
					if len(stack) == 0 && dec.More() {
						bad.add(root) // trailing data after the document
						return false
					}
					continue
				}
				k, _ := t.(string)
				if top.keys[k] {
					bad.add(append(slices.Clone(top.path), k)...)
					ok = false
				}
				top.keys[k] = true
				top.key, top.hasKey = k, true
				continue
			}
		}
		d, isDelim := t.(json.Delim)
		switch {
		case isDelim && (d == '}' || d == ']'):
			stack = stack[:len(stack)-1]
		case isDelim:
			p := childPath()
			if len(stack)+1 > MaxSchemaDepth {
				bad.add(p...)
				return false
			}
			stack = append(stack, &scanFrame{path: p, object: d == '{', keys: map[string]bool{}})
		default:
			childPath()
		}
		if len(stack) == 0 && dec.More() {
			bad.add(root) // trailing data after the document
			return false
		}
	}
	return ok
}

// checkShape refuses what Compile does not accept in the schema's structure
// and returns the top-level property schemas. The root is a closed object
// schema: "type":"object", a "properties" object whose values are object
// schemas, "additionalProperties": false and no "patternProperties". A
// closed root is what makes adding an optional property provably
// Compatible: no existing row can already hold a key the new version types.
// A misplaced x-nava-filterable or any x-nava-searchable is returned as a
// *RefusalError, ahead of every other problem, so the caller answers with its
// own code.
func checkShape(doc map[string]any, bad *problems) (map[string]map[string]any, error) {
	if s, ok := doc["$schema"]; ok && s != draft2020URL {
		bad.add("schema", "$schema")
	}
	if doc["type"] != "object" {
		bad.add("schema", "type")
	}
	if doc["additionalProperties"] != false {
		bad.add("schema", "additionalProperties")
	}
	if _, ok := doc["patternProperties"]; ok {
		bad.add("schema", "patternProperties") // a pattern could match a name added later
	}
	w := walker{bad: bad, schemas: map[string]bool{}, anchors: map[string]bool{}, anchorAt: map[string]string{}, marked: map[string]bool{}}
	w.walk(doc, []string{"schema"})
	if err := w.refusal(); err != nil {
		return nil, err
	}
	w.checkRefs()
	w.checkMarked(doc)
	w.checkRules(doc)

	rawProps, ok := doc["properties"].(map[string]any)
	if !ok {
		bad.add("schema", "properties")
		return nil, nil
	}
	props := make(map[string]map[string]any, len(rawProps))
	for name, v := range rawProps {
		// The pipeline owns records.org_unit_id and puts it in the audit
		// payload under this name: no property may take it (ADR-010 D8).
		if name == ColumnOrgUnitID {
			bad.add("schema", "properties", name)
		}
		p, ok := v.(map[string]any)
		if !ok {
			bad.add("schema", "properties", name)
			continue
		}
		props[name] = p
	}
	return props, nil
}

// isTopLevelProperty reports whether path is /schema/properties/<name>.
func isTopLevelProperty(path []string) bool {
	return len(path) == 3 && path[1] == "properties"
}

// refSite is one $ref or $dynamicRef found by the walker.
type refSite struct {
	path  []string // where the keyword is, from /schema
	value string
}

// walker visits every subschema reachable through the known subschema
// keywords. It records where each one is and which anchors they declare, so
// checkRefs can refuse a local $ref whose target was never walked (one that
// points into an unknown keyword, where a nested default or x-nava-unique
// would go unchecked).
type walker struct {
	bad     *problems
	schemas map[string]bool // JSON pointers, relative to the schema root
	anchors map[string]bool // $anchor and $dynamicAnchor names
	// anchorAt maps an anchor name to the pointer of the subschema declaring it.
	anchorAt map[string]string
	// marked holds the names of top-level properties marked x-nava-secret or
	// writeOnly (ADR-004 R6). The marker is allowed nowhere else.
	marked map[string]bool
	// valueSites are the paths of every const, enum, examples and pattern keyword
	// (an anchored pattern spells out a literal), and of the const and enum
	// in every x-nava-rule's "when" (C8).
	valueSites [][]string
	refs       []refSite
	// rules are the x-nava-rule form hints, checked by checkRules (C8).
	rules []ruleSite
	// nestedFilterable and searchable are the paths of an x-nava-filterable
	// not directly on a top-level property and of every x-nava-searchable.
	nestedFilterable [][]string
	searchable       [][]string
}

// secretKeywords mark a value that must never be stored in a definition or
// its audit entry. They are valid only directly on a top-level property.
func isSecretKeyword(kw string) bool { return kw == "x-nava-secret" || kw == "writeOnly" }

// markedKeywords is the closed set a marked property may carry: it describes
// the value's shape and holds no value, applicator or reference (ADR-004 R6).
func markedKeywords() []string {
	return []string{"type", "format", "minLength", "maxLength", "title", "description", "x-nava-secret", "writeOnly"}
}

// checkMarked enforces the marker rules once the walk has found every marked
// property: a marked property carries only markedKeywords, and with any member
// marked, const, enum, examples, $ref and $dynamicRef appear only inside a non-marked top-level
// property, so no applicator at the root or in $defs can set the secret.
func (w *walker) checkMarked(doc map[string]any) {
	if len(w.marked) == 0 {
		return
	}
	props, _ := doc["properties"].(map[string]any)
	for name := range w.marked {
		p, _ := props[name].(map[string]any)
		for kw := range p {
			if !slices.Contains(markedKeywords(), kw) {
				w.bad.add("schema", "properties", name, kw)
			}
		}
	}
	// A reference outside an unmarked property could apply another
	// subschema's value keywords to the root instance.
	sites := slices.Clone(w.valueSites)
	for _, r := range w.refs {
		sites = append(sites, r.path)
	}
	for _, site := range sites {
		if len(site) > 3 && site[1] == "properties" && !w.marked[site[2]] {
			continue
		}
		w.bad.add(site...)
	}
}

// walk checks one subschema: $ref and $dynamicRef are local, "default",
// x-nava-unique and x-nava-immutable appear only on top-level properties,
// x-nava-unique and x-nava-immutable are booleans, and $schema and $id appear only at the root (an embedded $id
// would move the base the local refs resolve against).
func (w *walker) walk(node any, path []string) {
	w.schemas[pointer(path[1:]...)] = true
	obj, ok := node.(map[string]any)
	if !ok {
		return // boolean schema
	}
	root := len(path) == 1
	at := func(kw string) []string { return append(slices.Clone(path), kw) }
	for kw, v := range obj {
		switch {
		case kw == "$ref" || kw == "$dynamicRef":
			s, ok := v.(string)
			if !ok || len(s) == 0 || s[0] != '#' {
				w.bad.add(at(kw)...)
				continue
			}
			w.refs = append(w.refs, refSite{path: at(kw), value: s[1:]})
		case kw == "$anchor" || kw == "$dynamicAnchor":
			if s, ok := v.(string); ok {
				w.anchors[s] = true
				w.anchorAt[s] = pointer(path[1:]...)
			}
		case kw == "$schema" || kw == "$id":
			if !root {
				w.bad.add(at(kw)...)
			}
		case isSecretKeyword(kw):
			if b, isBool := v.(bool); !isBool || !isTopLevelProperty(path) {
				w.bad.add(at(kw)...)
			} else if b {
				w.marked[path[2]] = true
			}
		case kw == "const" || kw == "enum" || kw == "examples" || kw == "pattern":
			w.valueSites = append(w.valueSites, at(kw))
		case kw == "default":
			if !isTopLevelProperty(path) {
				w.bad.add(at(kw)...)
			}
		case kw == UniqueKeyword || kw == ImmutableKeyword:
			if _, isBool := v.(bool); !isBool || !isTopLevelProperty(path) {
				w.bad.add(at(kw)...)
			}
		case kw == FilterableKeyword:
			if !isTopLevelProperty(path) {
				w.nestedFilterable = append(w.nestedFilterable, at(kw))
			} else if _, isBool := v.(bool); !isBool {
				w.bad.add(at(kw)...)
			}
		case kw == SearchableKeyword:
			w.searchable = append(w.searchable, at(kw))
		case kw == RuleKeyword:
			w.recordRule(v, path)
		case subschemaKind(kw) == oneSubschema:
			w.walk(v, at(kw))
		case subschemaKind(kw) == subschemaArray:
			arr, _ := v.([]any)
			for i, s := range arr {
				w.walk(s, append(at(kw), strconv.Itoa(i)))
			}
		case subschemaKind(kw) == subschemaByName:
			m, _ := v.(map[string]any)
			for name, s := range m {
				w.walk(s, append(at(kw), name))
			}
		}
	}
}

// checkRefs refuses a local reference whose target is not a walked
// subschema: a JSON-pointer fragment must name one exactly, and a plain-name
// fragment must name an anchor a walked subschema declares.
func (w *walker) checkRefs() {
	for _, r := range w.refs {
		target, ok := percentDecode(r.value)
		at := target // the pointer the reference lands on
		switch {
		case !ok:
			w.bad.add(r.path...)
			continue
		case target == "" || target[0] == '/':
			if !w.schemas[target] {
				w.bad.add(r.path...)
			}
		case !w.anchors[target]:
			w.bad.add(r.path...)
		default:
			at = w.anchorAt[target]
		}
		// A reference to a marked property, or below one, would reach the
		// marker through $ref (ADR-004 R6).
		for name := range w.marked {
			m := pointer("schema", "properties", name)[len("/schema"):]
			if at == m || strings.HasPrefix(at, m+"/") {
				w.bad.add(r.path...)
			}
		}
	}
}

// percentDecode undoes URL percent-encoding in a fragment, the step the
// library applies before reading it as a JSON pointer.
func percentDecode(s string) (string, bool) {
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			sb.WriteByte(s[i])
			continue
		}
		if i+2 >= len(s) {
			return "", false
		}
		b, err := strconv.ParseUint(s[i+1:i+3], 16, 8)
		if err != nil {
			return "", false
		}
		sb.WriteByte(byte(b))
		i += 2
	}
	return sb.String(), true
}

// schemaErrorPaths turns a compiler error into paths, never into text. A
// metaschema failure points at each offending location in the schema; any
// other failure (a regex that does not compile, a load the loader refused)
// points at the schema as a whole.
func schemaErrorPaths(err error, bad *problems) {
	var sve *jsonschema.SchemaValidationError
	var ve *jsonschema.ValidationError
	if errors.As(err, &sve) && errors.As(sve.Err, &ve) {
		before := len(*bad)
		var leaves func(e *jsonschema.ValidationError)
		leaves = func(e *jsonschema.ValidationError) {
			if len(e.Causes) == 0 {
				bad.add(append([]string{"schema"}, e.InstanceLocation...)...)
				return
			}
			for _, c := range e.Causes {
				leaves(c)
			}
		}
		leaves(ve)
		if len(*bad) > before {
			return
		}
	}
	bad.add("schema")
}

// checkDefaults refuses a default that does not satisfy its own property
// schema (TICK-360 (a)) and returns each default as JSON. The property
// subschema is compiled by the same per-call compiler, so local $refs
// resolve against this document only.
//
// All defaults together may take maxWork to check. heavy is the pointer of the
// one that goes over, "" when none does. It and those after it, in the order of
// their names, are not checked.
func checkDefaults(c *documentCompiler, props map[string]map[string]any, bad *problems) (defaults map[string]json.RawMessage, heavy string) {
	defaults = map[string]json.RawMessage{}
	left := int64(maxWork)
	for _, name := range slices.Sorted(maps.Keys(props)) {
		v, ok := props[name]["default"]
		if !ok {
			continue
		}
		sub, err := c.compile("#" + fragment("properties", name))
		if err != nil {
			bad.add("schema", "properties", name, "default")
			continue
		}
		if heavy == "" {
			if left -= sub.work(v, left); left < 0 {
				heavy = pointer("schema", "properties", name, "default")
			}
		}
		if heavy == "" && sub.validate(v) != nil {
			bad.add("schema", "properties", name, "default")
			continue
		}
		raw, err := json.Marshal(v)
		if err != nil {
			bad.add("schema", "properties", name, "default")
			continue
		}
		defaults[name] = raw
	}
	return defaults, heavy
}

// fragment builds a URL fragment holding a JSON pointer, escaped the way the
// library decodes it (percent-decoding, then RFC 6901).
func fragment(tokens ...string) string {
	var sb strings.Builder
	for _, t := range tokens {
		sb.WriteByte('/')
		for _, b := range []byte(pointer(t)[1:]) {
			if isUnreserved(b) {
				sb.WriteByte(b)
			} else {
				fmt.Fprintf(&sb, "%%%02X", b)
			}
		}
	}
	return sb.String()
}

// isUnreserved reports whether b needs no percent-encoding (RFC 3986).
func isUnreserved(b byte) bool {
	return 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z' || '0' <= b && b <= '9' ||
		b == '-' || b == '.' || b == '_' || b == '~'
}

// checkFixedColumns refuses a mapping to an unknown column, a column mapped
// twice, a property the schema lacks, a property whose type does not match
// its column, and a state property whose enum is not the state set
// (TICK-360 (b)). Exactly one property maps to ColumnState.
func checkFixedColumns(d Definition, props map[string]map[string]any, bad *problems) {
	used := map[string]bool{}
	names := slices.Sorted(maps.Keys(d.FixedColumns)) // sorted, so a clash flags the same name every time
	for _, name := range names {
		col := d.FixedColumns[name]
		at := []string{"fixed_columns", name}
		p, ok := props[name]
		if !ok || used[col] {
			bad.add(at...)
			continue
		}
		used[col] = true
		switch col {
		case ColumnState:
			if p["type"] != "string" {
				bad.add("schema", "properties", name, "type")
			}
			if !sameStringSet(p["enum"], d.States.States) {
				bad.add("schema", "properties", name, "enum")
			}
		case ColumnRequesterID, ColumnAssigneeID, ColumnAssignmentGroupID:
			if p["type"] != "string" {
				bad.add("schema", "properties", name, "type")
			}
			if p["format"] != "uuid" {
				bad.add("schema", "properties", name, "format")
			}
		default:
			bad.add(at...)
		}
	}
	if !used[ColumnState] {
		bad.add("fixed_columns")
	}
}

// sameStringSet reports whether enum is an array of strings equal, as a set,
// to states.
func sameStringSet(enum any, states []string) bool {
	arr, ok := enum.([]any)
	if !ok || len(arr) != len(states) {
		return false
	}
	got := make([]string, 0, len(arr))
	for _, v := range arr {
		s, ok := v.(string)
		if !ok {
			return false
		}
		got = append(got, s)
	}
	want := slices.Clone(states)
	slices.Sort(got)
	slices.Sort(want)
	return reflect.DeepEqual(got, want)
}

// checkStates checks the state model: states are non-empty and distinct,
// Initial is one of them, every transition names known states and is listed
// once, and every state is reachable from Initial.
func checkStates(m StateModel, bad *problems) {
	known := map[string]bool{}
	if len(m.States) == 0 {
		bad.add("states", "states")
	}
	for i, s := range m.States {
		if s == "" || known[s] {
			bad.add("states", "states", strconv.Itoa(i))
		}
		known[s] = true
	}
	if !known[m.Initial] {
		bad.add("states", "initial")
	}
	next := map[string][]string{}
	seen := map[edge]bool{}
	for i, t := range m.Transitions {
		at := []string{"states", "transitions", strconv.Itoa(i)}
		if !known[t.From] {
			bad.add(append(at, "from")...)
		}
		if !known[t.To] {
			bad.add(append(at, "to")...)
		}
		if seen[t.edge()] {
			bad.add(at...)
		}
		seen[t.edge()] = true
		checkLabel(t.Label, at, bad)
		next[t.From] = append(next[t.From], t.To)
	}
	if !known[m.Initial] {
		return
	}
	reached := map[string]bool{m.Initial: true}
	queue := []string{m.Initial}
	for len(queue) > 0 {
		s := queue[0]
		queue = queue[1:]
		for _, to := range next[s] {
			if !reached[to] {
				reached[to] = true
				queue = append(queue, to)
			}
		}
	}
	for i, s := range m.States {
		if !reached[s] {
			bad.add("states", "states", strconv.Itoa(i))
		}
	}
}

// Label bounds (ADR-007-A2): a label is a short verb phrase per locale.
const (
	maxLabelLocales = 16
	maxLabelRunes   = 60
)

// localeRE is a BCP-47 tag as the API accepts it: a 2 or 3 letter language
// and up to three subtags of 2 to 8 letters or digits, ASCII only.
var localeRE = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8}){0,3}$`)

// checkLabel reports a label with too many locales, a key that is not a
// BCP-47 tag, or a text that is empty, too long or not valid text. The text
// is otherwise free: it is rendered as text, never as markup (SEC-S3).
func checkLabel(label map[string]string, at []string, bad *problems) {
	if len(label) > maxLabelLocales {
		bad.add(append(slices.Clone(at), "label")...)
	}
	for _, loc := range slices.Sorted(maps.Keys(label)) {
		path := append(slices.Clone(at), "label", loc)
		text := label[loc]
		n := len([]rune(text))
		if !localeRE.MatchString(loc) || n < 1 || n > maxLabelRunes || strings.ToValidUTF8(text, "") != text || strings.IndexByte(text, 0) >= 0 {
			bad.add(path...)
		}
	}
}

// cloneTransitions copies the edges and their labels.
func cloneTransitions(in []Transition) []Transition {
	out := slices.Clone(in)
	for i := range out {
		out[i].Label = maps.Clone(out[i].Label)
	}
	return out
}
