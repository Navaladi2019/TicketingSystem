// Package jsonnum reads JSON numbers so that they compare by value (1 equals
// 1.0) in time linear in their length. big.Rat, the obvious way, takes time
// quadratic in the number of digits: 90 ms for 100,000 of them (TICK-1953).
package jsonnum

import (
	"cmp"
	"io"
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
	i := strings.IndexByte(s, 'e')
	if i < 0 {
		i = strings.IndexByte(s, 'E')
	}
	if i >= 0 {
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

// Encode is a text that Decode reads back in constant time, however long it
// is: n's digits, "e" and its exponent. Equal numbers have the same text.
func (n Number) Encode() string {
	var b strings.Builder
	n.EncodeTo(&b)
	return b.String()
}

// EncodeTo writes Encode's text to w, whose errors it ignores: use it with a
// writer that has none.
func (n Number) EncodeTo(w io.StringWriter) {
	if n.negative {
		_, _ = w.WriteString("-")
	}
	_, _ = w.WriteString(n.digits)
	_, _ = w.WriteString("e")
	_, _ = w.WriteString(strconv.FormatInt(n.exponent, 10))
}

// Decode reads what Encode wrote. It does not check s.
func Decode(s string) Number {
	digits, negative := strings.CutPrefix(s, "-")
	e := strings.LastIndexByte(digits, 'e')
	exponent, _ := strconv.ParseInt(digits[e+1:], 10, 64)
	return Number{negative: negative, digits: digits[:e], exponent: exponent}
}

// Plain is n's shortest text without an exponent, and false when that has
// limit bytes or more.
func (n Number) Plain(limit int) (string, bool) {
	if n.digits == "" {
		return "0", true
	}
	sign := ""
	if n.negative {
		sign = "-"
	}
	// Bounds what is written below, and keeps the sums far from an overflow.
	if len(n.digits) >= limit || n.exponent >= int64(limit) || n.exponent <= -int64(limit) {
		return "", false
	}
	var text string
	switch point := len(n.digits) + int(n.exponent); {
	case n.exponent >= 0:
		text = sign + n.digits + strings.Repeat("0", int(n.exponent))
	case point > 0:
		text = sign + n.digits[:point] + "." + n.digits[point:]
	default:
		text = sign + "0." + strings.Repeat("0", -point) + n.digits
	}
	if len(text) >= limit {
		return "", false
	}
	return text, true
}

// Low64 is the lowest 64 bits of an integer n without its sign.
func (n Number) Low64() uint64 {
	if n.exponent >= 64 {
		return 0 // a multiple of 2^64
	}
	var low uint64 // every step keeps the lowest 64 bits
	for i := range len(n.digits) {
		low = low*10 + uint64(n.digits[i]-'0')
	}
	for range n.exponent {
		low *= 10
	}
	return low
}

// IsNegative reports whether n is less than 0.
func (n Number) IsNegative() bool { return n.sign() < 0 }

// IsInteger reports whether n has no fraction.
func (n Number) IsInteger() bool { return n.exponent >= 0 }

// Compare is -1, 0 or 1 as n is less than, equal to or greater than m. It
// reads no more digits than the shorter one has.
func (n Number) Compare(m Number) int {
	if a, b := n.sign(), m.sign(); a != b || a == 0 {
		return cmp.Compare(a, b)
	}
	// Digits start with no zero, so the place of the first one decides.
	size := cmp.Or(
		cmp.Compare(int64(len(n.digits))+n.exponent, int64(len(m.digits))+m.exponent),
		strings.Compare(n.digits, m.digits),
	)
	return size * n.sign()
}

func (n Number) sign() int {
	switch {
	case n.digits == "":
		return 0
	case n.negative:
		return -1
	}
	return 1
}

func onlyDigits(s string) bool {
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
