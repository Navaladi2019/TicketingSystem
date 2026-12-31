package condition

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
	"strings"

	"github.com/Navaladi2019/TicketingSystem/internal/jsonnum"
)

// Holds evaluates the leaf against a decoded record. This is the comparison
// contract of workflow conditions since P3-22a, and def.Condition.Holds calls
// it:
//
//   - Path is a JSON Pointer (RFC 6901) into the record.
//   - eq compares decoded JSON values: numbers by value (1 equals 1.0),
//     objects and arrays element by element, no type coercion ("1" is not 1).
//   - ne is the negation of eq.
//   - in holds when the field equals (as eq) any element of Value.
//   - A missing field equals nothing: eq and in are false, ne is true.
//     A field present with JSON null equals null.
//
// record is what encoding/json decodes into map[string]any; json.Number and
// float64 numbers are both accepted. A Value that does not decode, or an
// unknown Op (never the case after Parse), makes the leaf false.
func (f Field) Holds(record map[string]any) bool {
	got, found := Lookup(record, f.Path)
	return new(reader).compare(got, found, f.Op, f.Value)
}

// reader reads the numbers of one evaluation. It keeps the long ones, so that
// each is read once however many leaves and values it is compared with
// (TICK-1953). The zero reader is ready to use.
type reader struct {
	long map[json.Number]readNumber
}

type readNumber struct {
	n  jsonnum.Number
	ok bool
}

// longNumber is the length in bytes from which keeping a number is worth it.
const longNumber = 64

// compare is the contract of Field.Holds for a value that was, or was not,
// found.
func (r *reader) compare(got any, found bool, op string, value json.RawMessage) bool {
	var want any
	dec := json.NewDecoder(bytes.NewReader(value))
	dec.UseNumber()
	if err := dec.Decode(&want); err != nil {
		return false
	}
	switch op {
	case OpEq:
		return found && r.equal(got, want)
	case OpNe:
		return !found || !r.equal(got, want)
	case OpIn:
		list, ok := want.([]any)
		if !found || !ok {
			return false
		}
		for _, w := range list {
			if r.equal(got, w) {
				return true
			}
		}
		return false
	}
	return false
}

// NullValues returns where a leaf compares with null (RuleNullComparison), as
// pointers relative to its value: "" for eq and ne, "/i" for an element of an
// in list. null deeper in a value is not one of them.
func NullValues(op string, value json.RawMessage) []string {
	if op != OpIn {
		if string(value) == "null" {
			return []string{""}
		}
		return nil
	}
	var list []json.RawMessage
	_ = json.Unmarshal(value, &list) // the parser accepted it as a list
	var out []string
	for i, v := range list {
		if string(v) == "null" {
			out = append(out, "/"+strconv.Itoa(i))
		}
	}
	return out
}

// Lookup resolves an RFC 6901 pointer. "" is the whole document.
func Lookup(doc map[string]any, ptr string) (any, bool) {
	if ptr == "" {
		return doc, true
	}
	if !strings.HasPrefix(ptr, "/") {
		return nil, false
	}
	var cur any = doc
	for tok := range strings.SplitSeq(ptr[1:], "/") {
		tok = Unescape(tok)
		switch v := cur.(type) {
		case map[string]any:
			next, ok := v[tok]
			if !ok {
				return nil, false
			}
			cur = next
		case []any:
			i, err := strconv.Atoi(tok)
			if err != nil || i < 0 || i >= len(v) || (len(tok) > 1 && tok[0] == '0') {
				return nil, false
			}
			cur = v[i]
		default:
			return nil, false
		}
	}
	return cur, true
}

// Unescape is RFC 6901 unescaping of one token of a pointer.
func Unescape(tok string) string {
	return strings.ReplaceAll(strings.ReplaceAll(tok, "~1", "/"), "~0", "~")
}

func (r *reader) equal(a, b any) bool {
	if na, ok := r.number(a); ok {
		nb, ok := r.number(b)
		return ok && na == nb
	}
	switch av := a.(type) {
	case nil:
		return b == nil
	case bool:
		bv, ok := b.(bool)
		return ok && av == bv
	case string:
		bv, ok := b.(string)
		return ok && av == bv
	case []any:
		bv, ok := b.([]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for i := range av {
			if !r.equal(av[i], bv[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		bv, ok := b.(map[string]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for k, x := range av {
			y, ok := bv[k]
			if !ok || !r.equal(x, y) {
				return false
			}
		}
		return true
	}
	return false
}

// number returns v's exact value when it is a JSON number. A float64 (what
// plain json.Unmarshal gives) is taken at its shortest round-trip text, so 0.1
// is 1/10 and equals the literal 0.1, as a json.Number record does.
func (r *reader) number(v any) (jsonnum.Number, bool) {
	switch n := v.(type) {
	case json.Number:
		if len(n) < longNumber {
			return parseNumber(string(n))
		}
		got, seen := r.long[n]
		if !seen {
			got.n, got.ok = parseNumber(string(n))
			if r.long == nil {
				r.long = map[json.Number]readNumber{}
			}
			r.long[n] = got
		}
		return got.n, got.ok
	case float64:
		return parseFloat(n)
	}
	return jsonnum.Number{}, false
}

func parseNumber(s string) (jsonnum.Number, bool) {
	if !strings.ContainsAny(s, "eE") {
		return jsonnum.Parse(s)
	}
	// A number with an exponent is taken as the float64 nearest to it.
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return jsonnum.Number{}, false
	}
	return parseFloat(f)
}

func parseFloat(f float64) (jsonnum.Number, bool) {
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return jsonnum.Number{}, false
	}
	return jsonnum.Parse(strconv.FormatFloat(f, 'g', -1, 64))
}
