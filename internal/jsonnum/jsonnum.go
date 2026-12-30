// Package jsonnum reads JSON numbers so that they compare by value (1 equals
// 1.0) in time linear in their length. big.Rat, the obvious way, takes time
// quadratic in the number of digits: 90 ms for 100,000 of them (TICK-1953).
package jsonnum

import (
	"strconv"
	"strings"
)

// maxExponent is big.Rat's limit on the power of ten a number is written
// with. Parse keeps it, so it reads exactly the numbers big.Rat reads.
const maxExponent = 1e6

// Number is the value of a JSON number. Two Numbers are == exactly when their
// values are equal.
type Number struct {
	negative bool
	digits   string // significant digits, with no zero at either end; "" is 0
	exponent int64  // the value is digits × 10^exponent
}

// Parse reads s, and reports false when s is not a JSON number or is not 0
// and has more than a million decimal places or an exponent of that size.
func Parse(s string) (Number, bool) {
	s, negative := strings.CutPrefix(s, "-")
	var exponent int64
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		var err error
		if exponent, err = strconv.ParseInt(s[i+1:], 10, 64); err != nil {
			return Number{}, false
		}
		s = s[:i]
	}
	whole, fraction, hasPoint := strings.Cut(s, ".")
	if whole == "" || len(whole) > 1 && whole[0] == '0' || !onlyDigits(whole) ||
		hasPoint && fraction == "" || !onlyDigits(fraction) {
		return Number{}, false
	}
	places := int64(len(fraction))
	whole, fraction = strings.TrimLeft(whole, "0"), strings.TrimRight(fraction, "0")
	if whole == "" && fraction == "" {
		return Number{}, true
	}
	// Compared this way round, so that no exponent overflows.
	if exponent > maxExponent+places || exponent < places-maxExponent {
		return Number{}, false
	}
	n := Number{negative: negative, exponent: exponent - int64(len(fraction))}
	switch {
	case fraction == "":
		n.digits = strings.TrimRight(whole, "0")
		n.exponent += int64(len(whole) - len(n.digits))
	case whole == "":
		n.digits = strings.TrimLeft(fraction, "0")
	default:
		n.digits = whole + fraction
	}
	return n, true
}

func onlyDigits(s string) bool {
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
