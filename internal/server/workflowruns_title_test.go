package server

import (
	"slices"
	"testing"
)

// The title of a run's record is its first plain text property, in the order
// the schema is written in: a list of values, a date or an id is no title. A
// property that may also be null is text all the same.
func TestTextProperties(t *testing.T) {
	for name, c := range map[string]struct {
		schema string
		want   []string
	}{
		"in written order": {`{"properties":{"zeta":{"type":"string"},"alpha":{"type":"string"}}}`, []string{"zeta", "alpha"}},
		"text or null":     {`{"properties":{"a":{"type":["string","null"]},"b":{"type":["null","string"]}}}`, []string{"a", "b"}},
		"not only text":    {`{"properties":{"a":{"type":["string","integer"]},"b":{"type":["null"]},"c":{"type":"integer"},"d":{}}}`, nil},
		"not free text": {`{"properties":{"state":{"type":"string","enum":["new"]},"due":{"type":"string","format":"date"},
"kind":{"type":"string","oneOf":[{"const":"x"}]},"title":{"type":"string","maxLength":9}}}`, []string{"title"}},
		"no properties":    {`{"type":"object"}`, nil},
		"empty properties": {`{"properties":{}}`, nil},
	} {
		got, err := textProperties([]byte(c.schema))
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, %v, want %q", name, got, err, c.want)
		}
	}
	for name, schema := range map[string]string{
		"not JSON":                 `{`,
		"a type of the wrong kind": `{"properties":{"a":{"type":"string","format":1}}}`,
		"a property of no kind":    `{"properties":{"a":"string"}}`,
	} {
		if got, err := textProperties([]byte(schema)); err == nil {
			t.Errorf("%s: %q and no error", name, got)
		}
	}
}
