package metadata

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/Navaladi2019/TicketingSystem/internal/jsonnum"
)

// CheckStorable refuses a schema, or categories (nil is none), that PostgreSQL
// could store as json but not read back as jsonb: a string or name holding
// U+0000 (jsonb refuses the \u0000 escape, 22P05), or a number outside numeric
// (22003). The audit entry of a create or publish reads the stored schema as
// jsonb, so such a schema gave a 500 (TICK-1121, TICK-1956). It gives
// *ErrInvalidDefinition with the pointer, under /schema or /categories, of
// every such value and name, at most MaxFieldErrors in each document.
//
// It runs on the write path only (create and publish), never in Compile:
// Compile also loads stored versions, and one stored before 2026-11-03 may
// hold a NUL and must keep loading. A schema that is not well-formed JSON,
// or holds invalid UTF-8, passes: Compile reports those.
func CheckStorable(schema, categories json.RawMessage) error {
	paths := append(unstorablePaths("/schema", schema), unstorablePaths("/categories", categories)...)
	if len(paths) == 0 {
		return nil
	}
	slices.Sort(paths)
	return &ErrInvalidDefinition{Paths: slices.Compact(paths)}
}

// unstorablePaths returns the pointers, below root, of the first MaxFieldErrors
// values and names in raw that jsonb can't hold; none when raw is not
// well-formed JSON.
func unstorablePaths(root string, raw []byte) []string {
	dec := jsontext.NewDecoder(bytes.NewReader(raw))
	var paths []string
	for {
		tok, err := dec.ReadToken()
		if errors.Is(err, io.EOF) {
			return paths
		}
		if err != nil {
			return nil // Compile reports it
		}
		var refused bool
		switch tok.Kind() {
		case '"':
			refused = strings.IndexByte(tok.String(), 0) >= 0
		case '0':
			refused = !jsonnum.FitsNumeric(tok.String())
		}
		if refused && len(paths) < MaxFieldErrors {
			// For a name, the pointer names the member it starts.
			paths = append(paths, root+string(dec.StackPointer()))
		}
		if dec.StackDepth() == 0 {
			return paths
		}
	}
}

// AddNumbersOutOfRange adds to list, which Validate returned for data, an error
// with code "range" for each number in data that jsonb can't hold, at most
// MaxFieldErrors. A schema lets such a number through unless it has a limit of
// its own, and storing it gave a 500 (TICK-1956). It may change list.
func AddNumbersOutOfRange(list []FieldError, data map[string]any) []FieldError {
	left := MaxFieldErrors // a pointer can be as long as the record, so few are built
	var path []string
	var walk func(v any)
	walk = func(v any) {
		if left == 0 {
			return
		}
		switch v := v.(type) {
		case json.Number:
			if !jsonnum.FitsNumeric(v.String()) {
				list = AddFieldError(list, FieldError{Path: pointer(path...), Code: "range"})
				left--
			}
		case []any:
			for i, item := range v {
				switch item.(type) {
				case json.Number, []any, map[string]any:
					path = append(path, strconv.Itoa(i))
					walk(item)
					path = path[:len(path)-1]
				}
			}
		case map[string]any:
			for _, name := range slices.Sorted(maps.Keys(v)) {
				path = append(path, name)
				walk(v[name])
				path = path[:len(path)-1]
			}
		}
	}
	walk(data)
	return list
}
