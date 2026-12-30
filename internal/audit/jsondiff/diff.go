package jsondiff

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// ErrInvalidDocument is returned when before or after is not exactly one
// valid UTF-8 JSON value.
var ErrInvalidDocument = errors.New("jsondiff: invalid JSON document")

// ErrNoAfter is returned when after is nil or empty. An audit diff always
// describes a resulting document; a create passes a nil before instead.
var ErrNoAfter = errors.New("jsondiff: after document is required")

// MaxBytes is the longest diff Diff returns. Each op has the names above its
// value in its path, so a change of many values below long names has a diff
// thousands of times as long as the documents.
const MaxBytes = 32 << 20

// MaxOps is the most ops Diff returns. The memory that a diff and its check
// take grows with the number of ops, not only with its length: 520,000 changed
// digits of a flat 1 MiB list make 24 MiB, and held over 400 MiB. Every value
// of such a list can change when they are six digits or longer.
const MaxOps = 200_000

// ErrTooLarge is returned when the diff would pass MaxBytes or MaxOps. The
// change is the caller's to refuse: there is no shorter form of the same diff.
// secrets.Check returns it too, for a diff that costs too much to check or is
// nested too deep.
var ErrTooLarge = errors.New("jsondiff: the diff is too large")

// Diff returns the RFC 6902 JSON Patch that turns before into after, as
// compact JSON bytes that are identical for identical inputs (see the package
// comment for the exact form). A nil before gives one add at path "".
// Equal documents give []. A diff over MaxBytes or MaxOps gives ErrTooLarge.
func Diff(before, after json.RawMessage) (json.RawMessage, error) {
	if len(after) == 0 {
		return nil, ErrNoAfter
	}
	b, err := decode(after)
	if err != nil {
		return nil, fmt.Errorf("after: %w", err)
	}
	w := &writer{}
	w.buf.WriteByte('[')
	if len(before) == 0 {
		w.op("add", b, true)
	} else {
		a, err := decode(before)
		if err != nil {
			return nil, fmt.Errorf("before: %w", err)
		}
		w.diff(a, b)
	}
	if w.full {
		return nil, ErrTooLarge
	}
	w.buf.WriteByte(']')
	return json.RawMessage(w.buf.Bytes()), nil
}

// decode parses doc as one JSON value, keeping numbers as their literals.
func decode(doc json.RawMessage) (any, error) {
	if !utf8.Valid(doc) {
		return nil, fmt.Errorf("%w: not valid UTF-8", ErrInvalidDocument)
	}
	dec := json.NewDecoder(bytes.NewReader(doc))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidDocument, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: data after the first value", ErrInvalidDocument)
	}
	return v, nil
}

// writer accumulates ops into one compact JSON array. path is the pointer of
// the value it is at. It is one buffer for the whole walk, so a value that
// didn't change costs no copy of the names above it.
type writer struct {
	buf  bytes.Buffer
	path []byte
	n    int
	full bool // the output passed MaxBytes or MaxOps: write no more
}

func (w *writer) diff(a, b any) {
	switch av := a.(type) {
	case map[string]any:
		if bv, ok := b.(map[string]any); ok {
			w.diffObject(av, bv)
			return
		}
	case []any:
		if bv, ok := b.([]any); ok {
			w.diffArray(av, bv)
			return
		}
	default:
		if scalarEqual(a, b) {
			return
		}
	}
	w.op("replace", b, true)
}

func (w *writer) diffObject(a, b map[string]any) {
	keys := make([]string, 0, len(a)+len(b))
	for k := range a {
		keys = append(keys, k)
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			keys = append(keys, k)
		}
	}
	sortKeys(keys)
	parent := len(w.path)
	for _, k := range keys {
		if w.full {
			return
		}
		w.path = append(append(w.path, '/'), escapePointer(k)...)
		av, inA := a[k]
		bv, inB := b[k]
		switch {
		case inA && inB:
			w.diff(av, bv)
		case inA:
			w.op("remove", nil, false)
		default:
			w.op("add", bv, true)
		}
		w.path = w.path[:parent]
	}
}

func (w *writer) diffArray(a, b []any) {
	parent := len(w.path)
	at := func(i int) {
		w.path = strconv.AppendInt(append(w.path[:parent], '/'), int64(i), 10)
	}
	n := min(len(a), len(b))
	for i := 0; i < n && !w.full; i++ {
		at(i)
		w.diff(a[i], b[i])
	}
	for i := n; i < len(b) && !w.full; i++ {
		at(i)
		w.op("add", b[i], true)
	}
	// Highest index first, so each remove's index is still valid when applied.
	for i := len(a) - 1; i >= n && !w.full; i-- {
		at(i)
		w.op("remove", nil, false)
	}
	w.path = w.path[:parent]
}

// op writes one op at w.path. It checks the limits before the op, so the output
// passes MaxBytes by one op at most, and that is no longer than the document.
func (w *writer) op(name string, value any, withValue bool) {
	if w.n == MaxOps || w.buf.Len()+len(w.path) > MaxBytes {
		w.full = true
		return
	}
	if w.n > 0 {
		w.buf.WriteByte(',')
	}
	w.n++
	w.buf.WriteString(`{"op":"`)
	w.buf.WriteString(name)
	w.buf.WriteString(`","path":`)
	writeString(&w.buf, w.path)
	if withValue {
		w.buf.WriteString(`,"value":`)
		writeValue(&w.buf, value)
	}
	w.buf.WriteByte('}')
	w.full = w.buf.Len() >= MaxBytes // no room for the closing bracket
}

// scalarEqual reports whether two non-container values are the same JSON
// value. Numbers compare by literal.
func scalarEqual(a, b any) bool {
	switch av := a.(type) {
	case nil:
		return b == nil
	case bool:
		bv, ok := b.(bool)
		return ok && av == bv
	case string:
		bv, ok := b.(string)
		return ok && av == bv
	case json.Number:
		bv, ok := b.(json.Number)
		return ok && av == bv
	}
	return false
}

// writeValue writes v compactly, object members in sortKeys order.
func writeValue(b *bytes.Buffer, v any) {
	switch t := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(t))
	case string:
		writeString(b, t)
	case json.Number:
		b.WriteString(t.String())
	case []any:
		b.WriteByte('[')
		for i, e := range t {
			if i > 0 {
				b.WriteByte(',')
			}
			writeValue(b, e)
		}
		b.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sortKeys(keys)
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			writeString(b, k)
			b.WriteByte(':')
			writeValue(b, t[k])
		}
		b.WriteByte('}')
	}
}

const hexDigits = "0123456789abcdef"

// writeString writes s as an RFC 8785 §3.2.2.2 string: only '"', '\\' and
// U+0000..U+001F are escaped, with the short forms \b \t \n \f \r where they
// exist and \u00xx (lowercase hex) otherwise. s is valid UTF-8 (decode
// checked the input).
func writeString[S string | []byte](b *bytes.Buffer, s S) {
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '"':
			b.WriteString(`\"`)
		case c == '\\':
			b.WriteString(`\\`)
		case c == '\b':
			b.WriteString(`\b`)
		case c == '\t':
			b.WriteString(`\t`)
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\f':
			b.WriteString(`\f`)
		case c == '\r':
			b.WriteString(`\r`)
		case c < 0x20:
			b.WriteString(`\u00`)
			b.WriteByte(hexDigits[c>>4])
			b.WriteByte(hexDigits[c&0xf])
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
}

// sortKeys sorts object keys by UTF-16 code units (RFC 8785 §3.2.3). Go's
// string order is by UTF-8 bytes, which differs above U+FFFF.
func sortKeys(keys []string) {
	slices.SortFunc(keys, func(a, b string) int {
		return slices.Compare(utf16.Encode([]rune(a)), utf16.Encode([]rune(b)))
	})
}

// escapePointer escapes one RFC 6901 reference token: "~" → "~0", "/" → "~1".
func escapePointer(token string) string {
	if !strings.ContainsAny(token, "~/") {
		return token
	}
	return strings.ReplaceAll(strings.ReplaceAll(token, "~", "~0"), "/", "~1")
}
