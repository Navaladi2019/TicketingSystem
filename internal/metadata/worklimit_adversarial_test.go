package metadata

import (
	"strconv"
	"strings"
	"testing"
)

// Each record here is one that a tenant can send and that keeps a core busy
// for far longer than 2 s, so the count must put it over the limit. The test
// only counts: it never makes the library check the record.
func undercounted() map[string]func() (schema, value string) {
	return map[string]func() (schema, value string){
		// unevalFrom lists every item for each subschema before that is applied,
		// also for one that is true or of another type. visit returns before it
		// adds trackWork.
		"unevaluatedItems with branches that are true": func() (string, string) {
			branches, items := 1000, 100_000
			return `{"unevaluatedItems":true,"allOf":[` + repeatedText("true", branches) + `]}`, "[" + repeatedText("1", items) + "]"
		},
		"unevaluatedItems with branches of another type": func() (string, string) {
			branches, items := 1000, 100_000
			return `{"unevaluatedItems":true,"anyOf":[` + repeatedText(`{"type":"null"}`, branches) + `,true]}`, "[" + repeatedText("1", items) + "]"
		},
		"unevaluatedProperties with branches that are true": func() (string, string) {
			branches, members := 1000, 80_000
			return `{"unevaluatedProperties":true,"allOf":[` + repeatedText("true", branches) + `]}`, differentMembers(members)
		},
		// For a cycle the library writes the keyword path from the root, twice, and
		// copies all of it again for each schema around: scope.kwLoc.
		"a $ref to itself at each level of a nested list": func() (string, string) {
			depth := 2000
			return `{"items":{"$ref":"#/properties/l"},"anyOf":[{"$ref":"#/properties/l"},true]}`, strings.Repeat("[", depth) + strings.Repeat("]", depth)
		},
		// The path of each problem has the missing name in it.
		"a long required name": func() (string, string) {
			return `{"items":{"required":["` + strings.Repeat("/", 30_000) + `"]}}`, "[" + repeatedText("{}", 300_000) + "]"
		},
		"a long dependentRequired name": func() (string, string) {
			return `{"items":{"dependentRequired":{"a":["` + strings.Repeat("/", 30_000) + `"]}}}`, "[" + repeatedText(`{"a":1}`, 120_000) + "]"
		},
		// pointer escapes each "/" of the name again for each problem.
		"problems below a long name of slashes": func() (string, string) {
			return `{"additionalProperties":{"items":{"type":"string"}}}`, `{"` + strings.Repeat("/", 50_000) + `":[` + repeatedText("1", 40_000) + `]}`
		},
	}
}

func differentMembers(n int) string {
	var b strings.Builder
	b.WriteByte('{')
	for i := range n {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`"` + strconv.FormatInt(int64(i)*7919%1_000_003, 36) + `":1`)
	}
	b.WriteByte('}')
	return b.String()
}

func TestSlowRecordsAreCountedAsSlow(t *testing.T) {
	for name, attack := range undercounted() {
		t.Run(name, func(t *testing.T) {
			schema, value := attack()
			if len(value) > 1<<20 {
				t.Fatalf("the value has %d bytes, more than a request may have", len(value))
			}
			c := limitedType(t, schema)
			if got := c.schema.work(map[string]any{"l": decoded(t, value)}, maxWork); got <= maxWork {
				t.Errorf("counts %d steps, %.1f%% of the limit: the record is checked in full", got, float64(got)*100/maxWork)
			}
		})
	}
}
