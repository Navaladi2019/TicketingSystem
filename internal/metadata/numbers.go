package metadata

import (
	"encoding/json"
	"fmt"
	"hash/maphash"
	"io"
	"maps"
	"math/big"
	"math/bits"
	"slices"
	"strconv"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"

	"github.com/Navaladi2019/TicketingSystem/internal/jsonnum"
)

// A schema may check one number in thousands of subschemas, and nothing the
// library passes to a check lives as long as one validation. So the record
// itself carries what was read: before a validation, readLongNumbers replaces
// each long number by "=", its rest for multipleOf (numberRest), with its length
// and ":" in front, and its jsonnum encoding. A check decodes that without
// reading all digits. The library can't read it: replaceChecks leaves it no check that
// reads a number.

// readMark starts a json.Number that readLongNumbers wrote. No JSON number
// starts with it. The mark alone is a number that can't be read.
const readMark = "="

// longNumber is the length in bytes from which a number is read beforehand.
const longNumber = 64

// readLongNumbers is v with each long number read. divisor is a multiple of
// the core of every multipleOf that may check it, or nil when there is none.
// It copies only the lists and objects that hold a long number, and does not
// change v.
func readLongNumbers(v any, divisor *big.Int) any {
	out, _ := withLongNumbersRead(v, divisor)
	return out
}

func withLongNumbersRead(v any, divisor *big.Int) (_ any, changed bool) {
	switch v := v.(type) {
	case json.Number:
		if len(v) < longNumber {
			return v, false
		}
		n, ok := jsonnum.Parse(string(v))
		if !ok {
			return json.Number(readMark), true
		}
		var rest string
		if divisor != nil {
			rest = n.Rest(divisor)
		}
		return json.Number(readMark + strconv.Itoa(len(rest)) + ":" + rest + n.Encode()), true
	case []any:
		out := v
		for i, item := range v {
			if read, ok := withLongNumbersRead(item, divisor); ok {
				if !changed {
					out, changed = slices.Clone(v), true
				}
				out[i] = read
			}
		}
		return out, changed
	case map[string]any:
		out := v
		for name, item := range v {
			if read, ok := withLongNumbersRead(item, divisor); ok {
				if !changed {
					out, changed = maps.Clone(v), true
				}
				out[name] = read
			}
		}
		return out, changed
	}
	return v, false
}

// readNumber is the value of v, which isNumber, and false when it can't be
// read (jsonnum.Parse).
func readNumber(v any) (jsonnum.Number, bool) {
	n, ok := v.(json.Number)
	if !ok { // a Go number: the library has refused every other type
		return jsonnum.Parse(fmt.Sprint(v))
	}
	if read, ok := strings.CutPrefix(string(n), readMark); ok {
		_, encoded := splitRead(read)
		if encoded == "" {
			return jsonnum.Number{}, false
		}
		return jsonnum.Decode(encoded), true
	}
	return jsonnum.Parse(string(n))
}

// splitRead splits what withLongNumbersRead wrote after readMark into the rest
// and the encoding. Both are empty for a number that can't be read.
func splitRead(read string) (rest, encoded string) {
	size, tail, _ := strings.Cut(read, ":")
	n, _ := strconv.Atoi(size)
	return tail[:n], tail[n:]
}

// numberRest is a rest of n, the value of v, that serves by (Divisor.Divides).
func numberRest(v any, n jsonnum.Number, by jsonnum.Divisor) string {
	if text, ok := v.(json.Number); ok {
		if read, ok := strings.CutPrefix(string(text), readMark); ok {
			if rest, _ := splitRead(read); rest != "" {
				return rest
			}
		}
	}
	return n.Rest(by.Core())
}

// integersOnly reports whether the schema's type allows integers but no other
// number. It then allows every number, for the caller to check.
func integersOnly(s *jsonschema.Schema) bool {
	if s.Types == nil {
		return false
	}
	names := s.Types.ToStrings()
	if !slices.Contains(names, "integer") || slices.Contains(names, "number") {
		return false
	}
	types := *s.Types
	types.Add("number")
	s.Types = &types
	return true
}

func isIntegral(v any) bool {
	n, ok := readNumber(v)
	return ok && n.IsInteger()
}

// numberRule is minimum, maximum, one of their exclusive forms or multipleOf.
type numberRule struct {
	// problem has no numbers in it: only its keyword is used, never its text.
	problem jsonschema.ErrorKind
	// holds gets the number's value and the number as it stands in the record.
	holds func(n jsonnum.Number, v any) bool
}

type numberRules []numberRule

// takeNumberRules moves the rules out of s. doc is the document s is part of:
// the rules read their numbers there, because turning a big.Rat back into a
// decimal is slow.
func takeNumberRules(s *jsonschema.Schema, doc map[string]any) (rules numberRules, divisors []jsonnum.Divisor, _ error) {
	source := subschemaAt(doc, s.Location)
	var missing error
	take := func(limit **big.Rat, keyword string) (jsonnum.Number, bool) {
		if *limit == nil {
			return jsonnum.Number{}, false
		}
		*limit = nil
		text, _ := source[keyword].(json.Number)
		n, ok := jsonnum.Parse(string(text))
		if !ok {
			missing = fmt.Errorf("metadata: no %s at %q", keyword, s.Location)
		}
		return n, ok
	}
	bound := func(limit **big.Rat, keyword string, problem jsonschema.ErrorKind, holds func(order int) bool) {
		if want, ok := take(limit, keyword); ok {
			rules = append(rules, numberRule{problem, func(n jsonnum.Number, _ any) bool { return holds(n.Compare(want)) }})
		}
	}
	bound(&s.Minimum, "minimum", &kind.Minimum{}, func(order int) bool { return order >= 0 })
	bound(&s.Maximum, "maximum", &kind.Maximum{}, func(order int) bool { return order <= 0 })
	bound(&s.ExclusiveMinimum, "exclusiveMinimum", &kind.ExclusiveMinimum{}, func(order int) bool { return order > 0 })
	bound(&s.ExclusiveMaximum, "exclusiveMaximum", &kind.ExclusiveMaximum{}, func(order int) bool { return order < 0 })
	if of, ok := take(&s.MultipleOf, "multipleOf"); ok {
		by := jsonnum.NewDivisor(of)
		divisors = append(divisors, by)
		rules = append(rules, numberRule{&kind.MultipleOf{}, func(n jsonnum.Number, v any) bool {
			return by.Divides(n, numberRest(v, n, by))
		}})
	}
	return rules, divisors, missing
}

// subschemaAt is the subschema of doc at a compiled schema's location, whose
// fragment is a JSON pointer; nil when there is none.
func subschemaAt(doc map[string]any, location string) map[string]any {
	_, fragment, _ := strings.Cut(location, "#")
	at, ok := percentDecode(fragment)
	if !ok {
		return nil
	}
	var node any = doc
	for token := range strings.SplitSeq(strings.TrimPrefix(at, "/"), "/") {
		if at == "" {
			break
		}
		token = strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")
		switch parent := node.(type) {
		case map[string]any:
			node = parent[token]
		case []any:
			i, err := strconv.Atoi(token)
			if err != nil || i < 0 || i >= len(parent) {
				return nil
			}
			node = parent[i]
		}
	}
	schema, _ := node.(map[string]any)
	return schema
}

// Validate implements jsonschema.SchemaExt. A number that can't be read keeps
// no rule.
func (r numberRules) Validate(ctx *jsonschema.ValidatorContext, v any) {
	if !isNumber(v) {
		return
	}
	n, ok := readNumber(v)
	for _, rule := range r {
		if !ok || !rule.holds(n, v) {
			ctx.AddError(rule.problem)
		}
	}
}

// uniqueItems is the uniqueItems keyword.
type uniqueItems struct{}

// Validate implements jsonschema.SchemaExt.
func (uniqueItems) Validate(ctx *jsonschema.ValidatorContext, v any) {
	list, ok := v.([]any)
	if !ok {
		return
	}
	if hasDuplicates(list) {
		ctx.AddError(&kind.UniqueItems{})
	}
}

// hasDuplicates looks each item up in a hash table of the items before it, and
// compares only items with the same hash. The table holds positions, which
// makes it small: with a Go map the check took more than twice as long.
func hasDuplicates(list []any) bool {
	var hash maphash.Hash // its seed is random, so nobody can make items collide
	sums := make([]uint64, len(list))
	mask := uint64(1)<<bits.Len(uint(2*len(list))) - 1
	table := make([]int32, mask+1) // position + 1; 0 is free
	for i, item := range list {
		hash.Reset()
		if !writeKey(&hash, item) {
			continue // it equals nothing
		}
		sums[i] = hash.Sum64()
		slot := sums[i] & mask
		for ; table[slot] != 0; slot = (slot + 1) & mask {
			if j := table[slot] - 1; sums[j] == sums[i] && key(list[j]) == key(item) {
				return true
			}
		}
		table[slot] = int32(i + 1) // a 1 MB body has far fewer than 2^31 items
	}
	return false
}

func key(v any) string {
	var b strings.Builder
	writeKey(&b, v)
	return b.String()
}

// keyWriter is a strings.Builder or a maphash.Hash. Neither fails.
type keyWriter interface {
	io.ByteWriter
	io.StringWriter
}

// writeKey writes v as a text that two values share exactly when they are
// equal, and reports false when v holds a number that can't be read: that one
// equals nothing.
func writeKey(w keyWriter, v any) bool {
	switch v := v.(type) {
	case nil:
		_ = w.WriteByte('n')
	case bool:
		_, _ = w.WriteString(strconv.FormatBool(v))
	case string:
		writeKeyString(w, v)
	case []any:
		_ = w.WriteByte('[')
		for _, item := range v {
			if !writeKey(w, item) {
				return false
			}
		}
		_ = w.WriteByte(']')
	case map[string]any:
		_ = w.WriteByte('{')
		for _, name := range slices.Sorted(maps.Keys(v)) {
			writeKeyString(w, name)
			if !writeKey(w, v[name]) {
				return false
			}
		}
		_ = w.WriteByte('}')
	default:
		n, ok := readNumber(v)
		if !ok {
			return false
		}
		_ = w.WriteByte('#')
		n.EncodeTo(w)
		_ = w.WriteByte(';')
	}
	return true
}

// writeKeyString puts the length first, so that no text in s can look like
// the end of it.
func writeKeyString(w keyWriter, s string) {
	_, _ = w.WriteString(strconv.Itoa(len(s)))
	_ = w.WriteByte(':')
	_, _ = w.WriteString(s)
}
