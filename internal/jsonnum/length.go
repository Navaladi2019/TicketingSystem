package jsonnum

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
)

// MaxWrittenLength is the most characters that the numbers of one document may
// take together when PostgreSQL writes them out. A number of 8 characters,
// 1e131071, takes 131,072 (TICK-1967).
const MaxWrittenLength = 1 << 20

// WrittenLength is how many characters PostgreSQL prints for the JSON number s
// once it is stored as jsonb: the sign, the point and trailing zeros count. It
// is 0 for a number that numeric can't hold (FitsNumeric). It doesn't write the
// number out.
func WrittenLength(s string) int {
	n, ok := parseNumeric(s)
	if !ok {
		return 0
	}
	length := max(n.place+1, 1)
	if n.scale > 0 {
		length += 1 + n.scale
	}
	if n.negative {
		length++
	}
	return length
}

// WrittenLengthOf adds up WrittenLength for every number in v, a decoded JSON
// value whose numbers are json.Number.
func WrittenLengthOf(v any) int {
	sum := 0
	switch v := v.(type) {
	case json.Number:
		return WrittenLength(v.String())
	case []any:
		for _, item := range v {
			sum += WrittenLengthOf(item)
		}
	case map[string]any:
		for _, item := range v {
			sum += WrittenLengthOf(item)
		}
	}
	return sum
}

// WrittenLengthIn is WrittenLengthOf for a JSON text. It counts as far as raw
// is well-formed.
func WrittenLengthIn(raw []byte) int {
	dec := jsontext.NewDecoder(bytes.NewReader(raw), jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
	sum := 0
	for {
		tok, err := dec.ReadToken()
		if err != nil {
			return sum
		}
		if tok.Kind() == '0' {
			sum += WrittenLength(tok.String())
		}
	}
}
