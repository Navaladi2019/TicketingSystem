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
	mantissa, exponent, _ := strings.Cut(strings.ToLower(strings.TrimPrefix(s, "-")), "e")
	exp := 0
	if exponent != "" {
		var err error
		if exp, err = strconv.Atoi(exponent); err != nil || exp >= maxNumericExponent || exp <= -maxNumericExponent {
			return false
		}
	}
	whole, fraction, _ := strings.Cut(mantissa, ".")
	if len(fraction)-exp > maxNumericScale {
		return false
	}
	digits := whole + fraction
	zeros := len(digits) - len(strings.TrimLeft(digits, "0"))
	return zeros == len(digits) || len(whole)-1-zeros+exp <= maxNumericPlace
}
