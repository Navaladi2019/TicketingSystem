package def

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/Navaladi2019/TicketingSystem/internal/condition"
)

// unstorable adds to bad every value of b that PostgreSQL's jsonb cannot hold,
// and every member with such a name: a string with a NUL character or half of
// a surrogate pair, and a number outside numeric. A version is stored as the
// sent bytes, but its publish reads it as jsonb. b is walked once and without
// recursion; the walk ends where b is no JSON.
func unstorable(b []byte, bad *condition.Problems) {
	type level struct {
		array bool
		index int    // of the next element
		name  string // of the current member
		value bool   // the next token is the member's value
	}
	var levels []level
	// fail stops building a pointer that is too long: Add only cuts it.
	fail := func() {
		var sb strings.Builder
		for _, l := range levels {
			if sb.Len() > condition.MaxPointer {
				break
			}
			sb.WriteByte('/')
			if l.array {
				sb.WriteString(strconv.Itoa(l.index))
			} else {
				sb.WriteString(escape(l.name[:min(len(l.name), condition.MaxPointer)]))
			}
		}
		bad.Add(sb.String(), condition.RuleInvalid)
	}
	// done moves on from a value.
	done := func() {
		if len(levels) == 0 {
			return
		}
		l := &levels[len(levels)-1]
		l.index++
		l.value = false
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	for {
		start := dec.InputOffset()
		tok, err := dec.Token()
		if err != nil {
			return
		}
		ok := true
		switch v := tok.(type) {
		case json.Delim:
			switch v {
			case '{', '[':
				levels = append(levels, level{array: v == '['})
			default:
				levels = levels[:len(levels)-1]
				done()
			}
			continue
		case string:
			// The decoder has replaced half a pair; the source still has it.
			ok = textFits(b[start:dec.InputOffset()])
			if n := len(levels); n > 0 && !levels[n-1].array && !levels[n-1].value {
				levels[n-1].name, levels[n-1].value = v, true
				if !ok {
					fail()
				}
				continue
			}
		case json.Number:
			ok = numberFits(v.String())
		}
		if !ok {
			fail()
		}
		done()
	}
}

// textFits reports whether jsonb can hold the JSON string in raw.
func textFits(raw []byte) bool {
	var high bool // the last character was the first half of a pair
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' {
			if high {
				return false
			}
			continue
		}
		i++ // the escaped character
		if i >= len(raw) || raw[i] != 'u' || i+4 >= len(raw) {
			if high {
				return false
			}
			continue
		}
		n, err := strconv.ParseUint(string(raw[i+1:i+5]), 16, 16)
		i += 4
		r := rune(n)
		low := utf16.IsSurrogate(r) && r >= 0xDC00
		if err != nil || r == 0 || high != low {
			return false
		}
		high = utf16.IsSurrogate(r) && !low
	}
	return !high
}

// Limits of numeric: the place of the first digit that is not 0, and the
// number of digits after the point.
const (
	maxNumberPlace    = 131071
	maxNumberScale    = 16383
	maxNumberExponent = 1<<30 - 1
)

// numberFits reports whether numeric, and so jsonb, can hold the JSON number.
func numberFits(s string) bool {
	mantissa, exponent, _ := strings.Cut(strings.ToLower(strings.TrimPrefix(s, "-")), "e")
	exp := 0
	if exponent != "" {
		var err error
		if exp, err = strconv.Atoi(exponent); err != nil || exp >= maxNumberExponent || exp <= -maxNumberExponent {
			return false
		}
	}
	whole, fraction, _ := strings.Cut(mantissa, ".")
	if len(fraction)-exp > maxNumberScale {
		return false
	}
	digits := whole + fraction
	zeros := len(digits) - len(strings.TrimLeft(digits, "0"))
	return zeros == len(digits) || len(whole)-1-zeros+exp <= maxNumberPlace
}
