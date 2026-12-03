package numbering

import (
	"bytes"
	_ "embed" // format.schema.json is the shape contract
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // time zones validate the same on every host, with or without a zoneinfo database

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
)

// schemaURL is the $id of format.schema.json. It is never fetched.
const schemaURL = "https://nava.local/schemas/number-format/v1/schema.json"

//go:embed format.schema.json
var schemaJSON []byte

// Format is a number format document as published (ADR-005 §3.1):
// format.schema.json is its shape.
type Format struct {
	// Template is the §3.1 template, for example {prefix}-{yyyy}{MM}{seq:4}.
	Template string `json:"template"`
	// Overflow is grow or refuse (§3.5).
	Overflow Overflow `json:"overflow"`
	// TimeZone is an IANA name; "" means the tenant's setting (§3.6).
	TimeZone string `json:"time_zone,omitempty"`
	// Fields maps each {field:<key>} token's key to its mapping, from each
	// enum value of the property to its code, ^[A-Z0-9]{1,10}$ (§3.4). That
	// the mapping covers every enum value is checked per linked type, at
	// that type's publish.
	Fields map[string]map[string]string `json:"fields,omitempty"`
}

// ParseFormat validates b against format.schema.json, then compiles it with
// CompileFormat. A document the schema refuses is a *FormatError with
// CodeInvalid naming the failing JSON pointer.
func ParseFormat(b []byte) (Compiled, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
	if err != nil {
		return Compiled{}, invalid("/", -1, "the document is not JSON")
	}
	sch, err := compileSchema()
	if err != nil {
		return Compiled{}, err
	}
	if err := sch.Validate(doc); err != nil {
		if ve, ok := errors.AsType[*jsonschema.ValidationError](err); ok {
			return Compiled{}, invalid(firstLeaf(ve), -1, "the document does not match the number format schema")
		}
		return Compiled{}, fmt.Errorf("numbering: validate: %w", err)
	}
	var f Format
	if err := json.Unmarshal(b, &f); err != nil {
		// The schema accepted the document, so this is a bug in Format.
		return Compiled{}, fmt.Errorf("numbering: decode: %w", err)
	}
	return CompileFormat(f)
}

// maxEnumValue is the longest enum value a field mapping may map.
const maxEnumValue = 256

// CompileFormat compiles f (ADR-005 §3.1, §3.5, §3.6). It refuses, with a
// *FormatError:
//
//   - CodePrefixRequired: a template that does not start with {prefix}, or
//     whose next token produces letters ({prefix}, {field:…}, or a literal
//     starting with A-Z), at that token's position;
//   - CodeInvalid: an unknown token, a character outside the literal set, a
//     literal run over 16 characters, no or a second {seq:N}, N outside
//     1..12, a second {prefix}, a {field:<key>} whose key is not a property
//     key or repeats, two field tokens with no separator between them, grow
//     when a digit or a field code touches {seq:N} or a field code runs on,
//     a rendering that can exceed 64 characters, an overflow other than
//     grow or refuse, a time zone time.LoadLocation does not know, a field
//     token with no mapping, a mapping with no token, an empty mapping or a
//     code outside ^[A-Z0-9]{1,10}$ (Field /fields/<key>), or field codes
//     whose counts multiply past 1,000 (Rule RuleCardinality).
//
// The default ({prefix}{seq:7}, grow) is epoch 0; every other format is
// EpochUnassigned until the publish takes its epoch (S18).
func CompileFormat(f Format) (Compiled, error) {
	ct, ferr := compileTemplate(f.Template, f.Overflow)
	if ferr != nil {
		return Compiled{}, ferr
	}
	if ferr := compileFields(ct, f.Fields); ferr != nil {
		return Compiled{}, ferr
	}
	if err := checkTimeZone(f.TimeZone); err != nil {
		return Compiled{}, err
	}
	c := fromTemplate(f.Template, f.Overflow, ct, f.Fields)
	c.TimeZone = f.TimeZone
	if c.Epoch == 0 && c.TimeZone == "" {
		// The default has no date part; its zone is pinned to UTC (P6-02).
		c.TimeZone = Default().TimeZone
	}
	return c, nil
}

// compileFields checks fields against ct's field tokens (ADR-005 §3.4,
// §4.3): every key a property key (Field /fields) and every mapped value 1
// to 256 bytes, one non-empty mapping per token and no other, every code
// ^[A-Z0-9]{1,10}$, and the product of each token's distinct codes at most
// MaxFieldCardinality. Values that share a code share a counter, so codes,
// not values, are what the cap counts.
func compileFields(ct compiled, fields map[string]map[string]string) *FormatError {
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if !isFieldKey(k) {
			return invalid("/fields", -1, "a fields key is a property key: a-z, then 1 to 40 of a-z, 0-9 and _")
		}
		for v := range fields[k] {
			if v == "" || len(v) > maxEnumValue {
				return invalid("/fields/"+k, -1, "a mapped enum value is 1 to 256 bytes")
			}
		}
	}
	product := 1
	for _, t := range ct.tokens {
		if t.kind != tokField {
			continue
		}
		m, ok := fields[t.key]
		if !ok {
			return invalid("template", t.pos, "the {field:<key>} token has no mapping in fields")
		}
		if len(m) == 0 {
			return invalid("/fields/"+t.key, -1, "a field mapping needs at least one value")
		}
		codes := map[string]bool{}
		for _, code := range m {
			if !isCode(code) {
				return invalid("/fields/"+t.key, -1, "a field code is 1 to 10 of A-Z and 0-9")
			}
			codes[code] = true
		}
		product *= len(codes)
		if product > MaxFieldCardinality {
			return &FormatError{Code: CodeInvalid, Field: "fields", Position: -1, Rule: RuleCardinality,
				Reason: "the field tokens can name more than 1,000 scopes"}
		}
	}
	for _, k := range keys {
		if !slices.ContainsFunc(ct.tokens, func(t token) bool { return t.kind == tokField && t.key == k }) {
			return invalid("/fields/"+k, -1, "the mapping has no {field:<key>} token in the template")
		}
	}
	return nil
}

// checkTimeZone accepts "" (the tenant's setting) or an IANA name.
// "Local" is refused: it is the server's zone, not a tenant's.
func checkTimeZone(name string) error {
	if name == "" {
		return nil
	}
	if name == "Local" || strings.TrimSpace(name) != name {
		return invalid("time_zone", -1, "the time zone is not an IANA name")
	}
	if _, err := time.LoadLocation(name); err != nil {
		return invalid("time_zone", -1, "the time zone is not an IANA name")
	}
	return nil
}

// compileSchema compiles the embedded schema with a loader that refuses every
// URL (D-3-18), as internal/workflow/def does. A new Compiler per call keeps
// the package free of shared state; publishing a format is rare.
func compileSchema() (*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schemaJSON))
	if err != nil {
		return nil, fmt.Errorf("numbering: embedded schema: %w", err)
	}
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	c.UseLoader(denyAll{})
	if err := c.AddResource(schemaURL, doc); err != nil {
		return nil, fmt.Errorf("numbering: embedded schema: %w", err)
	}
	sch, err := c.Compile(schemaURL)
	if err != nil {
		return nil, fmt.Errorf("numbering: embedded schema: %w", err)
	}
	return sch, nil
}

type denyAll struct{}

func (denyAll) Load(url string) (any, error) {
	return nil, fmt.Errorf("numbering: schema loading is disabled (%s)", url)
}

// firstLeaf is the JSON pointer of the most specific leaf validation error:
// the deepest pointer, the smallest in byte order among equally deep ones.
// The validator collects sibling errors in map order, so taking the first
// cause would report a different pointer from run to run when a document
// has more than one error (TICK-680, CI run 47099100902). The schema uses
// no propertyNames: that keyword's errors carry the location of whichever
// property the validator visited last, so property-name rules are checked
// in Go (compileFields), with exact pointers.
func firstLeaf(ve *jsonschema.ValidationError) string {
	best, bestDepth := "", -1
	var walk func(*jsonschema.ValidationError)
	walk = func(ve *jsonschema.ValidationError) {
		if len(ve.Causes) > 0 {
			for _, c := range ve.Causes {
				walk(c)
			}
			return
		}
		p := leafPointer(ve)
		depth := strings.Count(p, "/")
		if p == "/" {
			depth = 0
		}
		if depth > bestDepth || (depth == bestDepth && p < best) {
			best, bestDepth = p, depth
		}
	}
	walk(ve)
	return best
}

// leafPointer is the JSON pointer of one leaf error: its instance location,
// plus the smallest missing or extra property name for required and
// additionalProperties.
func leafPointer(ve *jsonschema.ValidationError) string {
	base := strings.TrimSuffix("/"+strings.Join(ve.InstanceLocation, "/"), "/")
	switch k := ve.ErrorKind.(type) {
	case *kind.Required:
		return base + "/" + slices.Min(k.Missing)
	case *kind.AdditionalProperties:
		return base + "/" + slices.Min(k.Properties)
	}
	if base == "" {
		return "/"
	}
	return base
}
