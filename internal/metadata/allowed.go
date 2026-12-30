package metadata

import (
	"errors"
	"math"
	"math/big"
	"slices"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// The jsonschema library reads a number again, in time quadratic in its
// length, for each check of it (TICK-1953). documentCompiler therefore takes every
// keyword that reads one out of the compiled schema and checks it in our own
// code: const, enum and type here, the others in numbers.go.

// Why a value is refused. collectFieldErrors turns them into their codes.
var (
	errNotInteger = errors.New("metadata: value is not an integer")
	errNotConst   = errors.New("metadata: value is not the const")
	errNotInEnum  = errors.New("metadata: value is not in the enum")
)

// checker is a compiled schema that checks numbers in our own code.
type checker struct {
	schema *jsonschema.Schema
	// divisor is what readLongNumbers needs for the schema's multipleOf.
	divisor *big.Int
	plan    *workPlan
	limit   int64 // of the work of one validation; maxWork but in tests
}

// tooMuchWork reports whether checking v would take more work than a
// validation may.
func (c *checker) tooMuchWork(v any) bool { return c.work(v, c.limit) > c.limit }

// validate checks v as the library would, however much work that is.
func (c *checker) validate(v any) error {
	return c.schema.Validate(readLongNumbers(v, c.divisor))
}

// documentCompiler compiles the schemas of one document, with every check that
// reads a number replaced. The library gives the same *Schema for the same
// place each time, so what was replaced is kept here with it.
type documentCompiler struct {
	compiler *jsonschema.Compiler // has doc with its long numbers replaced (withStandIns)
	doc      map[string]any
	plans    map[*jsonschema.Schema]*workPlan // of those whose checks are replaced
	divisor  *big.Int                         // see checker
}

// newDocumentCompiler registers doc as schemaURL in a compiler of its own.
func newDocumentCompiler(doc map[string]any) (*documentCompiler, error) {
	c := newSchemaCompiler()
	if err := c.AddResource(schemaURL, withStandIns(doc)); err != nil {
		return nil, err
	}
	return &documentCompiler{compiler: c, doc: doc, plans: map[*jsonschema.Schema]*workPlan{}}, nil
}

// compile compiles the schema at a fragment of the document; "" is all of it.
func (d *documentCompiler) compile(fragment string) (*checker, error) {
	sch, err := d.compiler.Compile(schemaURL + fragment)
	if err != nil {
		return nil, err
	}
	if err := d.replaceChecks(sch); err != nil {
		return nil, err
	}
	return &checker{schema: sch, divisor: d.divisor, plan: d.plans[sch], limit: maxWork}, nil
}

// replaceChecks replaces the checks of s and of every schema below it. type
// "integer", const and enum move into the format check: the library makes it
// right after them and, as with them, stops at the first that fails. The
// others become an extension: the library makes them all, in any order. So a
// value gets the same problems as before. It also plans the work of each schema
// (worklimit.go).
func (d *documentCompiler) replaceChecks(s *jsonschema.Schema) error {
	if s == nil || d.plans[s] != nil {
		return nil
	}
	source := subschemaAt(d.doc, s.Location)
	rules, divisors, err := takeNumberRules(s, source)
	if err != nil {
		return err
	}
	integers := integersOnly(s)
	fixed, enum := allowedBy(s, source)
	plan := planWork(s, integers, slices.DeleteFunc([]*allowedValues{fixed, enum}, func(a *allowedValues) bool { return a == nil }), len(rules), divisors)
	d.plans[s] = plan
	if integers || fixed != nil || enum != nil {
		s.Format = comparingFormat(s.Format, fixed, enum, integers)
		s.Const, s.Enum = nil, nil
	}
	if rules != nil {
		s.Extensions = append(s.Extensions, rules)
	}
	for _, by := range divisors {
		d.cover(by.Core())
	}
	if s.UniqueItems {
		s.Extensions = append(s.Extensions, uniqueItems{})
		s.UniqueItems = false
	}
	for _, sub := range subschemas(s) {
		if err := d.replaceChecks(sub); err != nil {
			return err
		}
	}
	plan.link(s, d.plans)
	return nil
}

// cover makes divisor a multiple of core too.
func (d *documentCompiler) cover(core *big.Int) {
	if d.divisor == nil {
		d.divisor = big.NewInt(1)
	}
	common := new(big.Int).GCD(nil, nil, d.divisor, core)
	d.divisor = new(big.Int).Mul(d.divisor, common.Quo(core, common))
}

// allowedBy is what s's const and its enum allow, nil for one it lacks. source
// is s in the document: s itself may have stand-ins among its values.
func allowedBy(s *jsonschema.Schema, source map[string]any) (fixed, enum *allowedValues) {
	if s.Const != nil {
		fixed = newAllowedValues([]any{source["const"]})
	}
	if s.Enum != nil {
		values, _ := source["enum"].([]any)
		enum = newAllowedValues(values)
	}
	return fixed, enum
}

// comparingFormat is a format that checks that a number is an integer, if
// integers is set, then what const and enum allow, then next, the schema's own
// format. Any of the three may be nil.
func comparingFormat(next *jsonschema.Format, fixed, enum *allowedValues, integers bool) *jsonschema.Format {
	f := &jsonschema.Format{Validate: func(v any) error {
		switch {
		case integers && isNumber(v) && !isIntegral(v):
			return errNotInteger
		case fixed != nil && !fixed.contains(v):
			return errNotConst
		case enum != nil && !enum.contains(v):
			return errNotInEnum
		case next != nil:
			return next.Validate(v)
		}
		return nil
	}}
	if next != nil {
		f.Name = next.Name
	}
	return f
}

// subschemas are the schemas directly below s, for every keyword of draft
// 2020-12, the only draft a definition may use.
func subschemas(s *jsonschema.Schema) []*jsonschema.Schema {
	out := []*jsonschema.Schema{
		s.Ref, s.Not, s.If, s.Then, s.Else, s.PropertyNames, s.UnevaluatedProperties,
		s.Contains, s.Items2020, s.UnevaluatedItems, s.ContentSchema,
	}
	if s.DynamicRef != nil {
		out = append(out, s.DynamicRef.Ref)
	}
	if additional, ok := s.AdditionalProperties.(*jsonschema.Schema); ok {
		out = append(out, additional)
	}
	for _, list := range [][]*jsonschema.Schema{s.AllOf, s.AnyOf, s.OneOf, s.PrefixItems} {
		out = append(out, list...)
	}
	for _, byName := range []map[string]*jsonschema.Schema{s.Properties, s.DependentSchemas} {
		for _, sub := range byName {
			out = append(out, sub)
		}
	}
	for _, sub := range s.PatternProperties {
		out = append(out, sub)
	}
	return out
}

// allowedValues are the values of an enum or a const, as comparableValue gives
// them.
type allowedValues struct {
	scalars    map[any]bool
	hasNumber  bool  // whether a scalar is a number
	containers []any // arrays and objects
	// containerSize is the size of all containers, largestContainer that of the
	// largest (sizeOf).
	containerSize, largestContainer int64
}

func newAllowedValues(values []any) *allowedValues {
	a := &allowedValues{scalars: map[any]bool{}}
	for _, v := range values {
		if isContainer(v) {
			a.containers = append(a.containers, comparableValue(v))
			size := sizeOf(v)
			a.containerSize += size
			a.largestContainer = max(a.largestContainer, size)
		} else {
			a.scalars[comparableValue(v)] = true
			a.hasNumber = a.hasNumber || isNumber(v)
		}
	}
	return a
}

// contains reads the numbers of v only when an allowed value has v's shape,
// and then each once, however many values are allowed.
func (a *allowedValues) contains(v any) bool {
	if !isContainer(v) {
		return (a.hasNumber || !isNumber(v)) && a.scalars[comparableValue(v)]
	}
	if !slices.ContainsFunc(a.containers, func(want any) bool { return sameShape(v, want) }) {
		return false
	}
	got := comparableValue(v)
	return slices.ContainsFunc(a.containers, func(want any) bool { return sameValue(got, want) })
}

// sameShape reports whether v could equal want, a value comparableValue
// returned, if every number in v had the right value. It takes no longer than
// want is large, so a long v costs nothing. That is why it looks up the names of
// want in v: to look up a name, Go may read all of it.
func sameShape(v, want any) bool {
	switch v := v.(type) {
	case []any:
		want, ok := want.([]any)
		if !ok || len(v) != len(want) {
			return false
		}
		for i := range v {
			if !sameShape(v[i], want[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		want, ok := want.(map[string]any)
		if !ok || len(v) != len(want) {
			return false
		}
		for name, other := range want {
			item, ok := v[name]
			if !ok || !sameShape(item, other) {
				return false
			}
		}
		return true
	case nil, bool, string:
		return !isContainer(want) && v == want
	default: // a number
		return isNumber(want)
	}
}

// isNumber reports whether v, a JSON value or one comparableValue returned, is
// a number.
func isNumber(v any) bool {
	switch v.(type) {
	case nil, bool, string, []any, map[string]any:
		return false
	}
	return true
}

func isContainer(v any) bool {
	switch v.(type) {
	case []any, map[string]any:
		return true
	}
	return false
}

// comparableValue is v with each number replaced by its jsonnum.Number, so that
// equal scalars are ==. A number that can't be read becomes NaN, which equals
// nothing, itself included.
func comparableValue(v any) any {
	switch v := v.(type) {
	case nil, bool, string:
		return v
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = comparableValue(item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for name, item := range v {
			out[name] = comparableValue(item)
		}
		return out
	}
	if n, ok := readNumber(v); ok {
		return n
	}
	return math.NaN()
}

// sameValue compares two values comparableValue returned.
func sameValue(a, b any) bool {
	switch a := a.(type) {
	case []any:
		b, ok := b.([]any)
		if !ok || len(a) != len(b) {
			return false
		}
		for i := range a {
			if !sameValue(a[i], b[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		b, ok := b.(map[string]any)
		if !ok || len(a) != len(b) {
			return false
		}
		for name, item := range a {
			other, ok := b[name]
			if !ok || !sameValue(item, other) {
				return false
			}
		}
		return true
	}
	return !isContainer(b) && a == b
}
