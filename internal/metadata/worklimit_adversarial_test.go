package metadata

import (
	"math"
	"strconv"
	"strings"
	"testing"
	"time"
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

// doubling is a schema whose $refs apply last 2^levels times.
func doubling(levels int, last string) string {
	defs := `"s` + strconv.Itoa(levels) + `":` + last
	for i := range levels {
		next := `{"$ref":"#/properties/l/$defs/s` + strconv.Itoa(i+1) + `"}`
		defs += `,"s` + strconv.Itoa(i) + `":{"allOf":[` + next + `,` + next + `]}`
	}
	return `{"$ref":"#/properties/l/$defs/s0","$defs":{` + defs + `}}`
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

// The length of a member's name costs time for each schema applied to the
// object around it, so it has to count each time. The full attack takes
// minutes, so this has 16 schemas and compares a long name with a short one.
func TestWorkGrowsWithTheNamesOfMembers(t *testing.T) {
	const levels, length = 4, 1_000_000
	properties := make([]string, 20)
	for i := range properties {
		properties[i] = `"p` + strconv.Itoa(i) + `":true`
	}
	for name, schema := range map[string]string{
		// unevalFrom puts every name into a map, which hashes it.
		"unevaluatedProperties": strings.Replace(doubling(levels, `true`), `{"$ref"`, `{"unevaluatedProperties":true,"$ref"`, 1),
		// So does a lookup among more than 8 properties, here and in the library.
		"properties": doubling(levels, `{"properties":{`+strings.Join(properties, ",")+`}}`),
		// Here only the count is slow: tokenBytes reads the name.
		"minProperties": doubling(levels, `{"minProperties":1}`),
	} {
		t.Run(name, func(t *testing.T) {
			c := limitedType(t, schema)
			work := func(length int) int64 {
				return c.schema.work(map[string]any{"l": map[string]any{strings.Repeat("n", length): true}}, maxWork)
			}
			short, long := work(1), work(length)
			if want := short + 1<<levels*length/200; long < want {
				t.Errorf("%d steps with a name of %d bytes and %d with one of 1, want at least %d", long, length, short, want)
			}
		})
	}
}

// nineMembers is an object whose last member has the name last. Go reads the
// whole of a name to look it up in an object with more than 8 members.
func nineMembers(last string) string {
	return `{"a":1,"b":1,"c":1,"d":1,"e":1,"f":1,"g":1,"h":1,"` + last + `":1}`
}

// An enum compares each of its objects with the record's object. That must not
// read a long name of the record again for each of them: the check takes as long
// with a name of 20 MB as with one of a byte. When it read the name it took over
// 100 times as long, so the factor of 20 leaves room for a busy machine.
func TestEnumOfObjectsDoesNotReadLongNames(t *testing.T) {
	const objects, length, factor = 100, 20_000_000, 20
	enum := make([]any, objects)
	for i := range enum {
		enum[i] = decoded(t, nineMembers("i"+strconv.Itoa(i)))
	}
	allowed := newAllowedValues(enum)

	fastest := func(name string) time.Duration {
		v := decoded(t, nineMembers(name))
		best := time.Duration(math.MaxInt64)
		for range 5 {
			start := time.Now()
			for range 10 {
				if allowed.contains(v) {
					t.Fatal("the enum allows the object")
				}
			}
			best = min(best, time.Since(start))
		}
		return best
	}
	short, long := fastest("n"), fastest(strings.Repeat("n", length))
	t.Logf("%v with a name of one byte, %v with one of %d", short, long, length)
	// A coarse clock may give 0 for the short one.
	if long > factor*max(short, time.Millisecond) {
		t.Errorf("a long name takes over %d times as long", factor)
	}
}

// What an enum or const of lists and objects compares has to count: the names
// and texts it holds, and the numbers of a value that has the shape of one.
func TestWorkOfAnEnumOfContainersGrowsWithTheirText(t *testing.T) {
	const length = 50_000
	long := strings.Repeat("n", length)
	for name, tt := range map[string]struct{ short, long, shortValue, longValue string }{
		"names":   {nineMembers("i"), nineMembers(long), nineMembers("i"), nineMembers(long)},
		"texts":   {`["i"]`, `["` + long + `"]`, `["i"]`, `["` + long + `"]`},
		"numbers": {`[1]`, `[1]`, `[1]`, `[` + strings.Repeat("1", length) + `]`},
	} {
		t.Run(name, func(t *testing.T) {
			work := func(allowed, value string) int64 {
				return newAllowedValues([]any{decoded(t, allowed)}).work(decoded(t, value))
			}
			short, long := work(tt.short, tt.shortValue), work(tt.long, tt.longValue)
			if want := short + length/64; long < want {
				t.Errorf("%d steps with %d bytes and %d with one, want at least %d", long, length, short, want)
			}
		})
	}
}
