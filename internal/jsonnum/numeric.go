package jsonnum

import (
	"strconv"
	"strings"
)

// Limits of PostgreSQL's numeric: the place of the first digit that is not 0,
// the number of digits after the point, and the exponent a number is written
// with.
const (
	maxNumericPlace    = 131071
	maxNumericScale    = 16383
	maxNumericExponent = 1<<30 - 1
)

// FitsNumeric reports whether PostgreSQL's numeric, and so jsonb, can hold the
// JSON number s. It never writes the number out: its time depends on the length
// of s, not on the exponent. Zeros after the point count, as they do in
// PostgreSQL: 0e-16384 does not fit.
func FitsNumeric(s string) bool {
	_, ok := parseNumeric(s)
	return ok
}

// numeric is the shape PostgreSQL's numeric gives a number.
type numeric struct {
	negative bool // never for 0: PostgreSQL has no -0
	place    int  // of the first digit that is not 0: 0 for units, 1 for tens; 0 for 0
	scale    int  // digits after the point, zeros included
}

// parseNumeric reads the JSON number s; false when numeric can't hold it.
func parseNumeric(s string) (numeric, bool) {
	s, negative := strings.CutPrefix(s, "-")
	mantissa, exponent, _ := strings.Cut(strings.ToLower(s), "e")
	exp := 0
	if exponent != "" {
		var err error
		if exp, err = strconv.Atoi(exponent); err != nil || exp >= maxNumericExponent || exp <= -maxNumericExponent {
			return numeric{}, false
		}
	}
	whole, fraction, _ := strings.Cut(mantissa, ".")
	n := numeric{scale: max(len(fraction)-exp, 0)}
	if n.scale > maxNumericScale {
		return numeric{}, false
	}
	digits := whole + fraction
	if zeros := len(digits) - len(strings.TrimLeft(digits, "0")); zeros < len(digits) {
		n.negative, n.place = negative, len(whole)-1-zeros+exp
	}
	return n, n.place <= maxNumericPlace
}
