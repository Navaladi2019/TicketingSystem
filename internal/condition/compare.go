package condition

import (
	"bytes"
	"encoding/json"
	"math"
	"math/big"
	"strconv"
	"strings"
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
	return compare(got, found, f.Op, f.Value)
}

// compare is the contract above for a value that was, or was not, found.
func compare(got any, found bool, op string, value json.RawMessage) bool {
	var want any
	dec := json.NewDecoder(bytes.NewReader(value))
	dec.UseNumber()
	if err := dec.Decode(&want); err != nil {
		return false
	}
	switch op {
	case OpEq:
		return found && equal(got, want)
	case OpNe:
		return !found || !equal(got, want)
	case OpIn:
		list, ok := want.([]any)
		if !found || !ok {
			return false
		}
		for _, w := range list {
			if equal(got, w) {
				return true
			}
		}
		return false
	}
	return false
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

func equal(a, b any) bool {
	if ra, ok := number(a); ok {
		rb, ok := number(b)
		return ok && ra.Cmp(rb) == 0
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
			if !equal(av[i], bv[i]) {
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
			if !ok || !equal(x, y) {
				return false
			}
		}
		return true
	}
	return false
}

// number returns v as an exact rational when it is a JSON number. A float64
// (what plain json.Unmarshal gives) is taken at its shortest round-trip text,
// so 0.1 is 1/10 and equals the literal 0.1, as a json.Number record does.
func number(v any) (*big.Rat, bool) {
	switch n := v.(type) {
	case json.Number:
		s := string(n)
		if !strings.ContainsAny(s, "eE") {
			r, ok := new(big.Rat).SetString(s)
			return r, ok
		}
		// An exponent goes through float64 first: big.Rat would expand
		// "1e999999999" into a billion-digit integer. The float64 text has an
		// exponent of at most 308, so 1e-1 still becomes 1/10.
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return nil, false
		}
		return number(f)
	case float64:
		if math.IsInf(n, 0) || math.IsNaN(n) {
			return nil, false
		}
		return new(big.Rat).SetString(strconv.FormatFloat(n, 'g', -1, 64))
	}
	return nil, false
}
