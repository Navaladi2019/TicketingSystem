package metadata

import (
	"encoding/json"
	"regexp/syntax"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/Navaladi2019/TicketingSystem/internal/jsonnum"
)

// One record can hold 500,000 values and one type thousands of rules for each,
// so checking a record of under 1 MB could keep a core busy for over a minute
// (TICK-1954). The library can't be stopped, and nothing it passes to our own
// checks tells which validation they belong to. So the work is counted before
// the library is called, and a record that takes more than maxWork is refused.
//
// The count walks the schema and the record as the library does, and adds the
// cost of each rule that it applies to a value. It is meant to be too high
// rather than too low: it doesn't know which rules fail, so it assumes that
// each one that can fail does, and that every branch of an anyOf is tried. It
// counts and never measures time, so a record gets the same answer on every
// server. It stops as soon as the limit is passed, so counting is cheap as well.

// maxWork is the most work one validation may take, in steps. The target is 2 s.
// A step takes at most about 10 ns on the server that timed it on 2026-12-30
// (AMD EPYC, 4 cores): the slowest kind of record just under the limit took
// 1.96 s (BenchmarkAtTheLimit). A slower server needs longer.
const maxWork = 200_000_000

// emptyTextWork is the most work that checking an empty text against one field
// may take (AcceptsEmptyText). It is less than maxWork because a workflow may
// ask for many fields. Without $refs that multiply, no type gets near it.
const emptyTextWork = maxWork / 20

// maxNested is how deep the library may nest its calls: a chain of $refs that
// repeats at each level of a deeply nested value would use up the stack, which
// ends the whole process.
const maxNested = 100_000

// What the parts of a validation cost, in steps. BenchmarkAtTheLimit times them.
const (
	visitWork  = 15  // to apply a schema to a value
	errorWork  = 120 // to build an error and to collect it
	numberWork = 10  // to read a short number, or look a value up in an enum
	keyWork    = 30  // to write one value of a list for uniqueItems
	trackWork  = 30  // to keep track of one member or item for unevaluated*
	memberWork = 5   // to look at one member of an object
	nameWork   = 20  // to report one missing or unknown member, but for its name
	scopeWork  = 5   // to look at one open schema for a $dynamicRef
	cycleWork  = 60  // to write one open schema into the error of a cycle
)

// What a text costs for each byte, in tenths of a step.
const (
	lengthWork      = 2     // minLength and maxLength
	formatWork      = 10    // a format
	regexFormatWork = 15000 // format "regex": 7 bytes such as a{1000} compile to 1,000 instructions
	patternWork     = 20    // a pattern
	instructionWork = 10    // each instruction of a compiled pattern
)

// valueKind is a set of kinds of JSON value.
type valueKind uint8

const (
	nullValue valueKind = 1 << iota
	boolValue
	numberValue
	textValue
	listValue
	objectValue
)

func kindOf(v any) valueKind {
	switch v.(type) {
	case nil:
		return nullValue
	case bool:
		return boolValue
	case string:
		return textValue
	case []any:
		return listValue
	case map[string]any:
		return objectValue
	}
	return numberValue
}

// workPlan is what one compiled schema costs. Its schemas are plans too.
type workPlan struct {
	never, always bool      // the schema is false or true
	kinds         valueKind // of its type; 0 is every kind
	integers      bool      // its type allows integers and no other number

	// How many errors the schema's own rules can give, by the kind of value
	// they apply to.
	anyErrors, numberErrors, textErrors, listErrors, objectErrors int64

	allowed      []*allowedValues // of const and enum
	numberRules  int64
	divisors     []divisorWork
	textWork     int64 // for each byte, in tenths of a step
	unique       bool
	required     nameList
	needs        map[string]nameList // dependentRequired
	dynamic      bool                // it has a $dynamicRef
	location     int                 // how long the schema's own location is
	closed       bool                // additionalProperties is false
	tracksItems  bool                // it has unevaluatedItems
	tracksFields bool                // it has unevaluatedProperties

	same       []*workPlan          // apply to the value itself
	dependent  map[string]*workPlan // and those only when it has the member
	properties map[string]*workPlan
	patterns   []patternPlan
	everyField []*workPlan // additionalProperties and unevaluatedProperties
	names      *workPlan
	prefix     []*workPlan
	items      *workPlan
	everyItem  []*workPlan // contains and unevaluatedItems
}

// nameList are names of which each may be reported as missing.
type nameList struct{ count, bytes int64 }

func newNameList(names []string) nameList {
	list := nameList{count: int64(len(names))}
	for _, name := range names {
		list.bytes += tokenBytes(name)
	}
	return list
}

type patternPlan struct {
	textWork int64 // for each byte of a name, in tenths of a step
	plan     *workPlan
}

type divisorWork struct {
	words  int64 // of its core
	digits int64 // how many of a number's last digits it may read again
}

// planWork is the plan of s without the schemas below it. rules has what
// replaceChecks took out of s.
func planWork(s *jsonschema.Schema, integers bool, allowed []*allowedValues, rules int, divisors []jsonnum.Divisor) *workPlan {
	p := &workPlan{
		integers: integers, allowed: allowed, unique: s.UniqueItems, required: newNameList(s.Required),
		dynamic: s.DynamicRef != nil, location: len(s.Location),
		tracksItems: s.UnevaluatedItems != nil, tracksFields: s.UnevaluatedProperties != nil,
		numberRules: int64(rules), numberErrors: int64(rules),
	}
	if s.Bool != nil {
		p.never, p.always = !*s.Bool, *s.Bool
	}
	if s.Types != nil {
		for _, name := range s.Types.ToStrings() {
			p.kinds |= map[string]valueKind{
				"null": nullValue, "boolean": boolValue, "number": numberValue, "integer": numberValue,
				"string": textValue, "array": listValue, "object": objectValue,
			}[name]
		}
	}
	for _, by := range divisors {
		p.divisors = append(p.divisors, divisorWork{words: int64(len(by.Core().Bits())), digits: by.LastDigits()})
	}
	count := func(to *int64, has ...bool) {
		for _, has := range has {
			if has {
				*to++
			}
		}
	}
	count(&p.anyErrors, len(allowed) > 0, s.Ref != nil, s.DynamicRef != nil, s.Not != nil, s.AllOf != nil, s.AnyOf != nil, s.OneOf != nil)
	count(&p.textErrors, s.Format != nil, s.Pattern != nil, s.MinLength != nil || s.MaxLength != nil)
	count(&p.listErrors, s.UniqueItems, s.MinItems != nil || s.MaxItems != nil, s.Contains != nil, s.MaxContains != nil)
	count(&p.objectErrors, s.MinProperties != nil || s.MaxProperties != nil, s.Required != nil)
	if s.MinLength != nil || s.MaxLength != nil {
		p.textWork += lengthWork
	}
	if s.Pattern != nil {
		p.textWork += patternCost(s.Pattern.String())
	}
	switch {
	case s.Format == nil:
	case s.Format.Name == "regex":
		p.textWork += regexFormatWork
	default:
		p.textWork += formatWork
	}
	if additional, ok := s.AdditionalProperties.(bool); ok {
		p.closed = !additional
	}
	if len(s.DependentRequired) > 0 {
		p.needs = make(map[string]nameList, len(s.DependentRequired))
		for name, needs := range s.DependentRequired {
			p.needs[name] = newNameList(needs)
		}
	}
	return p
}

// patternCost is what a pattern costs for each byte it reads: Go's regexp can
// be in every place of the pattern at once.
func patternCost(pattern string) int64 {
	parsed, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return patternWork // the library has compiled it, so this can't happen
	}
	compiled, err := syntax.Compile(parsed.Simplify())
	if err != nil {
		return patternWork
	}
	return patternWork + instructionWork*int64(len(compiled.Inst))
}

// link sets the plans of the schemas directly below s: every one that
// subschemas gives, but for contentSchema, which the library never applies as
// its compiler doesn't assert content.
func (p *workPlan) link(s *jsonschema.Schema, plans map[*jsonschema.Schema]*workPlan) {
	add := func(to *[]*workPlan, schemas ...*jsonschema.Schema) {
		for _, sub := range schemas {
			if sub != nil {
				*to = append(*to, plans[sub])
			}
		}
	}
	byName := func(schemas map[string]*jsonschema.Schema) map[string]*workPlan {
		out := make(map[string]*workPlan, len(schemas))
		for name, sub := range schemas {
			out[name] = plans[sub]
		}
		return out
	}
	add(&p.same, s.Ref, s.Not, s.If, s.Then, s.Else)
	if s.DynamicRef != nil {
		// Its target: Compile allows $id only at the root, so no other schema
		// can have the same $dynamicAnchor.
		add(&p.same, s.DynamicRef.Ref)
	}
	add(&p.same, s.AllOf...)
	add(&p.same, s.AnyOf...)
	add(&p.same, s.OneOf...)
	p.dependent = byName(s.DependentSchemas)
	p.properties = byName(s.Properties)
	for pattern, sub := range s.PatternProperties {
		p.patterns = append(p.patterns, patternPlan{textWork: patternCost(pattern.String()), plan: plans[sub]})
	}
	if additional, ok := s.AdditionalProperties.(*jsonschema.Schema); ok {
		add(&p.everyField, additional)
	}
	add(&p.everyField, s.UnevaluatedProperties)
	p.names = plans[s.PropertyNames]
	add(&p.prefix, s.PrefixItems...)
	p.items = plans[s.Items2020]
	add(&p.everyItem, s.Contains, s.UnevaluatedItems)
}

// workCounter counts the work of one validation.
type workCounter struct {
	done, limit int64
	// divisorWords is the length of checker.divisor, 0 without one.
	divisorWords int64
	// open are the plans being counted, the innermost last.
	open []*workPlan
}

// place is where a value is in the record: errors carry it. bytes is as
// tokenBytes counts them.
type place struct{ depth, bytes int64 }

func (at place) below(tokenBytes int64) place { return place{at.depth + 1, at.bytes + tokenBytes} }

// tokenBytes is the length of a member's name in a pointer. A "/" or "~"
// counts as 48 more: escaping one takes as long as copying those.
func tokenBytes(name string) int64 {
	return int64(1 + len(name) + 48*(strings.Count(name, "/")+strings.Count(name, "~")))
}

// text is what building the pointer of the place costs.
func (at place) text() int64 { return 4*at.depth + at.bytes/16 }

// name counts what looking a member's name up costs, in a map of the library or
// here: it takes longer for a longer name. It comes before the name is read.
func (w *workCounter) name(name string) { w.add(int64(len(name)) / 8) }

// missing counts the errors for names that a member of the place may lack.
func (w *workCounter) missing(names nameList, at place) {
	w.add(names.count*(nameWork+at.text()) + names.bytes/16)
}

// work is the work of checking v, or some number above limit when it is more
// than that.
func (c *checker) work(v any, limit int64) int64 {
	var divisorWords int64
	if c.divisor != nil {
		divisorWords = int64(len(c.divisor.Bits()))
	}
	return c.plan.work(v, divisorWords, limit)
}

// work is checker.work for one schema. divisorWords is as in workCounter.
func (p *workPlan) work(v any, divisorWords, limit int64) int64 {
	w := workCounter{limit: limit, divisorWords: divisorWords}
	w.read(v)
	w.visit(p, v, 0, place{}, false)
	return w.done
}

func (w *workCounter) over() bool { return w.done > w.limit }

func (w *workCounter) add(steps int64) { w.done += steps }

func (w *workCounter) fail(errors int64, at place) { w.done += errors * (errorWork + at.text()) }

// read counts readLongNumbers.
func (w *workCounter) read(v any) {
	switch v := v.(type) {
	case json.Number:
		if len(v) >= longNumber {
			w.add(int64(len(v)) * (32 + w.divisorWords) / 128)
		}
	case []any:
		for _, item := range v {
			w.read(item)
		}
	case map[string]any:
		for _, item := range v {
			w.read(item)
		}
	}
}

// visit counts what applying p to v costs. The plans in open from base on
// apply to v too. tracked is whether a schema around p keeps track of which
// members or items p evaluates.
func (w *workCounter) visit(p *workPlan, v any, base int, at place, tracked bool) {
	if w.over() {
		return
	}
	if len(w.open) >= maxNested {
		w.done = w.limit + 1
		return
	}
	// The library lists the members or items first, whatever p is.
	switch v := v.(type) {
	case []any:
		if tracked || p.tracksItems {
			w.add(trackWork * int64(len(v)))
		}
	case map[string]any:
		if tracked || p.tracksFields {
			w.add(trackWork * int64(len(v)))
			for name := range v {
				w.name(name)
			}
		}
	}
	// It looks for a cycle the same way, and stops at one.
	above := w.open[base:]
	w.add(visitWork + at.depth/4 + int64(len(above))/4)
	if slices.Contains(above, p) {
		w.fail(1, at)
		w.cycle(p)
		return
	}
	if p.dynamic {
		w.add(scopeWork * int64(len(w.open)))
	}
	kind := kindOf(v)
	switch {
	case p.always:
		return
	case p.never, p.kinds != 0 && p.kinds&kind == 0:
		w.fail(1, at)
		return
	}
	w.open = append(w.open, p)
	w.fail(p.anyErrors, at)
	for _, a := range p.allowed {
		w.add(a.work(v))
	}
	switch v := v.(type) {
	case string:
		w.fail(p.textErrors, at)
		w.add(int64(len(v)) * p.textWork / 10)
	case []any:
		w.list(p, v, at)
	case map[string]any:
		w.object(p, v, base, at, tracked)
	case nil, bool:
	default:
		w.number(p, v, at)
	}
	for _, sub := range p.same {
		w.visit(sub, v, base, at, tracked || p.tracksItems || p.tracksFields)
	}
	w.open = w.open[:len(w.open)-1]
}

// cycle counts the error for a cycle at p. It has the path of all open schemas,
// twice, and for each schema the library copies the path so far.
func (w *workCounter) cycle(p *workPlan) {
	var path, copied int64
	below := p.location
	for i := len(w.open) - 1; i >= 0; i-- {
		path += int64(max(below-w.open[i].location, len("/$dynamicRef")))
		copied += path
		below = w.open[i].location
	}
	w.add(2 * (cycleWork*int64(len(w.open)) + copied/16))
}

func (w *workCounter) number(p *workPlan, v any, at place) {
	text, _ := v.(json.Number) // else a Go number, which is short
	if p.integers && (len(text) >= longNumber || strings.ContainsAny(string(text), ".eE") || text == "") {
		w.add(numberWork)
		w.fail(1, at) // it may be no integer
	}
	if p.numberRules == 0 {
		return
	}
	w.add(numberWork)
	w.fail(p.numberErrors, at)
	digits := int64(len(text))
	words := digits/19 + 1
	if digits >= longNumber {
		words = min(words, w.divisorWords)
	}
	for _, by := range p.divisors {
		if by.words <= 1 {
			w.add(5 + words/4)
		} else {
			w.add(50 + words*(10+by.words/8))
		}
		last := min(by.digits, digits)
		w.add(last * (2 + last/20_000))
	}
}

func (w *workCounter) list(p *workPlan, list []any, at place) {
	w.fail(p.listErrors, at)
	if p.unique {
		w.key(list)
	}
	if len(p.prefix) == 0 && p.items == nil && len(p.everyItem) == 0 {
		return
	}
	for i, item := range list {
		if w.over() {
			return
		}
		below := at.below(7) // most positions have up to 6 digits
		switch {
		case i < len(p.prefix):
			w.visit(p.prefix[i], item, len(w.open), below, false)
		case p.items != nil:
			w.visit(p.items, item, len(w.open), below, false)
		}
		for _, sub := range p.everyItem {
			w.visit(sub, item, len(w.open), below, false)
		}
	}
}

// object counts the rules for objects. base is as in visit.
func (w *workCounter) object(p *workPlan, object map[string]any, base int, at place, tracked bool) {
	w.fail(p.objectErrors, at)
	w.missing(p.required, at)
	w.add(memberWork * int64(len(object)+len(p.needs)+len(p.dependent)))
	for name, needs := range p.needs {
		w.name(name)
		if _, ok := object[name]; ok {
			w.fail(1, at)
			w.missing(needs, at)
		}
	}
	for name, sub := range p.dependent {
		w.name(name)
		if _, ok := object[name]; ok {
			w.visit(sub, object, base, at, tracked || p.tracksFields)
		}
	}
	for name, v := range object {
		if w.over() {
			return
		}
		w.name(name)
		below := at.below(tokenBytes(name))
		if p.names != nil {
			w.visit(p.names, name, len(w.open), at, false)
			w.fail(1, at)
		}
		for _, pattern := range p.patterns {
			w.add(numberWork + int64(len(name))*pattern.textWork/10)
			w.visit(pattern.plan, v, len(w.open), below, false)
		}
		sub, known := p.properties[name]
		if known {
			w.visit(sub, v, len(w.open), below, false)
			continue
		}
		if p.closed {
			w.add(nameWork + below.text())
		}
		for _, sub := range p.everyField {
			w.visit(sub, v, len(w.open), below, false)
		}
	}
}

// key counts writeKey.
func (w *workCounter) key(v any) {
	if w.over() {
		return
	}
	w.add(keyWork)
	switch v := v.(type) {
	case string:
		w.add(int64(len(v)) / 16)
	case json.Number:
		w.add(int64(len(v)) / 16)
	case []any:
		for _, item := range v {
			w.key(item)
		}
	case map[string]any:
		for name, item := range v {
			w.add(keyWork + int64(len(name))/16)
			w.key(item)
		}
	}
}

// work is the work of contains.
func (a *allowedValues) work(v any) int64 {
	switch v := v.(type) {
	case []any, map[string]any:
		left := a.largestContainer
		digits := numberText(v, &left)
		if left < 0 { // v is larger than each container, so its numbers aren't read
			digits = 0
		}
		return numberWork*(1+2*a.containerSize) + digits/8
	case string:
		return numberWork + int64(len(v))/64
	case json.Number:
		return numberWork + int64(len(v))/64
	}
	return numberWork
}

// sizeOf is how many values v holds, itself included, and one more for each 64
// bytes of a name or text.
func sizeOf(v any) int64 {
	n := int64(1)
	switch v := v.(type) {
	case string:
		n += int64(len(v)) / 64
	case []any:
		for _, item := range v {
			n += sizeOf(item)
		}
	case map[string]any:
		for name, item := range v {
			n += int64(len(name))/64 + sizeOf(item)
		}
	}
	return n
}

// numberText is the length of the numbers in v. It takes one from left for each
// value it reads, and stops below 0.
func numberText(v any, left *int64) int64 {
	if *left--; *left < 0 {
		return 0
	}
	var n int64
	switch v := v.(type) {
	case json.Number:
		return int64(len(v))
	case []any:
		for _, item := range v {
			if *left < 0 {
				break
			}
			n += numberText(item, left)
		}
	case map[string]any:
		for _, item := range v {
			if *left < 0 {
				break
			}
			n += numberText(item, left)
		}
	}
	return n
}
