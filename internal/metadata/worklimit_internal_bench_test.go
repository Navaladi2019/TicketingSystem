package metadata

import (
	"math"
	"strconv"
	"strings"
	"testing"
)

// BenchmarkAtTheLimit times records whose work is just under maxWork, one for
// each kind of work. Each should take at most 2 s: one that takes longer has
// an estimate in worklimit.go that is too low.
func BenchmarkAtTheLimit(b *testing.B) {
	numbers := func(n int) string { return "[" + repeatedText("1", n) + "]" }
	different := func(n int) string {
		var list strings.Builder
		for i := range n {
			if i > 0 {
				list.WriteByte(',')
			}
			list.WriteString(`"` + string(rune('a'+i%26)) + strings.Repeat("x", i/26%40) + `"`)
		}
		return "[" + list.String() + "]"
	}
	// The record's objects equal the last one of the enum, so all of the names
	// are compared.
	longName := nineMembers(strings.Repeat("n", 15_000))
	objects := make([]string, 300, 301)
	for i := range objects {
		objects[i] = nineMembers("i" + strconv.Itoa(i))
	}
	objects = append(objects, longName)
	enum := `{"$defs":{"e":{"enum":[` + strings.Join(objects, ",") + `]}},"items":{"allOf":[`
	for name, tc := range map[string]struct {
		before, branch, after string
		value                 string
	}{
		"items of a wrong type":   {`{"anyOf":[`, `{"items":{"type":"string"}}`, `]}`, numbers(20_000)},
		"items of the type":       {`{"allOf":[`, `{"items":{"type":"number"}}`, `]}`, numbers(100_000)},
		"items below a minimum":   {`{"anyOf":[`, `{"items":{"minimum":5}}`, `]}`, numbers(20_000)},
		"items not in an enum":    {`{"anyOf":[`, `{"items":{"enum":[2,"a"]}}`, `]}`, numbers(20_000)},
		"items through a $ref":    {`{"allOf":[`, `{"items":{"$ref":"#/$defs/any"}}`, `]}`, numbers(20_000)},
		"unique items":            {`{"allOf":[`, `{"uniqueItems":true}`, `]}`, different(20_000)},
		"unevaluated items":       {`{"unevaluatedItems":true,"allOf":[`, `{"minItems":1}`, `]}`, numbers(100_000)},
		"multiples of 40 digits":  {`{"items":{"anyOf":[`, `{"multipleOf":100000000000000000000000000000000000N}`, `]}}`, "[" + repeatedText("1"+strings.Repeat("3", 16_000), 60) + "]"},
		"a long text's length":    {`{"allOf":[`, `{"minLength":1}`, `]}`, `"` + strings.Repeat("é", 500_000) + `"`},
		"a long text's pattern":   {`{"allOf":[`, `{"pattern":"^(a|b|ab)*$"}`, `]}`, `"` + strings.Repeat("ab", 50_000) + `"`},
		"a long text's format":    {`{"allOf":[`, `{"format":"uri-reference"}`, `]}`, `"` + strings.Repeat("a", 500_000) + `"`},
		"missing members":         {`{"items":{"anyOf":[`, `{"required":["b","c","d","e","f","g"]}`, `]}}`, "[" + repeatedText("{}", 5000) + "]"},
		"unknown members":         {`{"items":{"anyOf":[`, `{"additionalProperties":false}`, `]}}`, "[" + repeatedText(`{"a":1,"b":2,"c":3}`, 5000) + "]"},
		"a unique object":         {`{"allOf":[`, `{"uniqueItems":true}`, `]}`, "[" + differentMembers(80_000) + "]"},
		"a pattern of loops":      {`{"allOf":[`, `{"pattern":"(x*)*(y*)*(a*)*(b*)*$c"}`, `]}`, `"` + strings.Repeat("ab", 50_000) + `"`},
		"a format of long runes":  {`{"allOf":[`, `{"format":"uri-reference"}`, `]}`, `"` + strings.Repeat("é", 250_000) + `"`},
		"unevaluated branches":    {`{"unevaluatedItems":true,"allOf":[`, `true`, `]}`, numbers(20_000)},
		"names of slashes":        {`{"items":{"anyOf":[`, `{"required":["` + strings.Repeat("/", 1000) + `"]}`, `]}}`, "[" + repeatedText("{}", 1000) + "]"},
		"a long name":             {`{"allOf":[`, `{"minProperties":1}`, `]}`, `{"` + strings.Repeat("n", 1_000_000) + `":1}`},
		"a long unevaluated name": {`{"unevaluatedProperties":true,"allOf":[`, `true`, `]}`, `{"` + strings.Repeat("n", 1_000_000) + `":1}`},
		"cycles":                  {`{"items":{"$ref":"#/properties/l"},"anyOf":[true,`, `{"$ref":"#/properties/l"}`, `]}`, strings.Repeat("[", 300) + strings.Repeat("]", 300)},
		"items at a long name":    {`{"additionalProperties":{"anyOf":[`, `{"items":{"type":"string"}}`, `]}}`, `{"` + strings.Repeat("n", 50_000) + `":` + numbers(1000) + `}`},
		"an enum of objects":      {enum, `{"$ref":"#/properties/l/$defs/e"}`, `]}}`, "[" + repeatedText(longName, 50) + "]"},
		"items nested deeply":     {`{"anyOf":[`, `{"$ref":"#/$defs/deep"}`, `]}`, strings.Repeat("[1,", 2000) + "1" + strings.Repeat("]", 2000)},
	} {
		b.Run(name, func(b *testing.B) {
			record := map[string]any{"l": decoded(b, tc.value)}
			limited := func(branches int) *Compiled {
				list := make([]string, branches)
				for i := range list { // N is another number in each branch
					list[i] = strings.ReplaceAll(tc.branch, "N", strconv.Itoa(1001+2*i))
				}
				return limitedType(b, tc.before+strings.Join(list, ",")+tc.after)
			}
			// The work grows in a line with the branches.
			one, eleven := limited(1).schema.work(record, math.MaxInt32), limited(11).schema.work(record, math.MaxInt32)
			branches := int((maxWork - one) * 10 / (eleven - one))
			branches = max(min(branches, (MaxSchemaBytes-26_000-len(tc.before))/(len(tc.branch)+1)), 1)
			c := limited(branches)
			work := c.schema.work(record, maxWork)
			for b.Loop() {
				c.Validate(record)
			}
			b.ReportMetric(float64(branches), "branches")
			b.ReportMetric(float64(work)*100/maxWork, "%ofLimit")
		})
	}
}
