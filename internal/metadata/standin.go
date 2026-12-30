package metadata

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/Navaladi2019/TicketingSystem/internal/jsonnum"
)

// The jsonschema library reads the numbers of a schema up to three times when
// it compiles it, each in time quadratic in the length, or proportional to the
// exponent and worse: 0.1 s for 1e999999 (TICK-1953). So it gets a copy of the
// document in which a short number, the stand-in, takes the place of each that
// is slow to read. The library must refuse the copy exactly where it would
// refuse the document. It compiles stand-ins into the schema, but
// documentCompiler takes every rule, const and enum from the document; only
// lengths and counts come from the copy.

// unreadable is a number that neither the library nor jsonnum reads, and that
// the library gives up on at once.
const unreadable = "1e2000000"

// withStandIns is a copy of doc with a stand-in for each number that is slow
// to read. It does not change doc.
func withStandIns(doc map[string]any) map[string]any {
	c := standIns{seen: map[jsonnum.Number]json.Number{}}
	out := make(map[string]any, len(doc))
	for name, v := range doc {
		out[name] = c.value(name, v)
	}
	return out
}

type standIns struct {
	seen  map[jsonnum.Number]json.Number
	count int
}

// value copies v, the member name of an object. The keyword decides on the
// stand-in even where name is no keyword, such as in a const: there the library
// reads no number.
func (c *standIns) value(name string, v any) any {
	switch v := v.(type) {
	case json.Number:
		if len(v) < longNumber && !strings.ContainsAny(string(v), "eE") {
			return v
		}
		return c.number(name, v)
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = c.value("", item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for name, item := range v {
			out[name] = c.value(name, item)
		}
		return out
	}
	return v
}

func (c *standIns) number(name string, v json.Number) json.Number {
	n, ok := jsonnum.Parse(string(v))
	if !ok {
		switch name {
		case "minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum":
			return unreadable // the library ignores such a bound
		case "multipleOf":
			return "-1" // the library panics at such a number; this one it refuses
		}
		return c.next("") // equal to no other, and no integer
	}
	switch name {
	case "minLength", "maxLength", "minItems", "maxItems", "minProperties", "maxProperties",
		"minContains", "maxContains":
		if n.IsInteger() && !n.IsNegative() { // otherwise the type is refused
			// The library keeps the lowest 64 bits, so this gives the same limit.
			return json.Number(strconv.FormatUint(n.Low64(), 10))
		}
	}
	// What is left to decide is n's sign, and whether it equals other numbers:
	// the items of a list such as required must be unique.
	if plain, short := n.Plain(longNumber); short {
		return json.Number(plain)
	}
	s, seen := c.seen[n]
	if !seen {
		sign := ""
		if n.IsNegative() {
			sign = "-"
		}
		s = c.next(sign)
		c.seen[n] = s
	}
	return s
}

// next is a number that no stand-in had before. The fraction keeps it apart
// from the numbers people write.
func (c *standIns) next(sign string) json.Number {
	c.count++
	return json.Number(sign + strconv.Itoa(c.count) + ".000000000000000000000000000000000001")
}
