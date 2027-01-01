package jsonnum

import (
	"encoding/binary"
	"math/big"
	"math/bits"
)

// Divisor is a number other than 0 that others are tested to be a multiple of.
type Divisor struct {
	// The divisor is core × 2^twos × 5^fives × 10^exponent, and core has no
	// factor 2 or 5. Its sign does not matter.
	core        *big.Int
	twos, fives int64
	exponent    int64
}

// NewDivisor prepares n, which must not be 0.
func NewDivisor(n Number) Divisor {
	core := integer(n.digits)
	zeros := core.TrailingZeroBits()
	core.Rsh(core, zeros)
	d := Divisor{exponent: n.exponent, twos: int64(zeros)} //nolint:gosec // G115: at most the bits of a number in memory
	// 5^27 is the largest power of 5 in 64 bits: dividing by it first keeps the
	// divisions of a long number few.
	for _, power := range []int64{27, 1} {
		by := pow(5, power)
		for {
			quotient, rest := new(big.Int).QuoRem(core, by, new(big.Int))
			if rest.Sign() != 0 {
				break
			}
			core = quotient
			d.fives += power
		}
	}
	d.core = core
	return d
}

// Core is the part of d that has no factor 2 or 5, always 1 or more. The
// caller must not change it.
func (d Divisor) Core() *big.Int { return d.core }

// LastDigits is the most of a number's last digits that Divides may read.
func (d Divisor) LastDigits() int64 { return max(d.twos, d.fives) }

// Rest is the rest of n's digits, taken as a whole number, divided by by: its
// bytes, the most significant first, and never none. It takes time
// proportional to the length of n times that of by.
func (n Number) Rest(by *big.Int) string {
	if by.IsUint64() {
		return string(binary.BigEndian.AppendUint64(nil, restSmall(n.digits, by.Uint64())))
	}
	if rest := restLarge(n.digits, by); rest.Sign() != 0 {
		return string(rest.Bytes())
	}
	return "\x00"
}

// Divides reports whether n is a whole multiple of d. rest is n.Rest of any
// multiple of d.Core(): one rest serves every divisor whose core it covers,
// and with it the length of n does not matter.
func (d Divisor) Divides(n Number, rest string) bool {
	if n.digits == "" {
		return true
	}
	if !d.coreDivides(rest) {
		return false
	}
	// n's own power of 10 cancels factors 2 and 5 of d, or adds them when it is
	// the smaller one. What is left must divide n's digits.
	shift := n.exponent - d.exponent
	twos, fives := max(d.twos-shift, 0), max(d.fives-shift, 0)
	switch {
	case twos > 0 && fives > 0:
		return false // the digits do not end in 0
	case twos > 0:
		end, ok := n.lastDigits(twos)
		return ok && int64(end.TrailingZeroBits()) >= twos //nolint:gosec // G115: at most the bits of a number in memory
	case fives > 0:
		end, ok := n.lastDigits(fives)
		return ok && end.Rem(end, pow(5, fives)).Sign() == 0
	}
	return true
}

func (d Divisor) coreDivides(number string) bool {
	if d.core.IsUint64() {
		return dividesBytes(number, d.core.Uint64())
	}
	n := new(big.Int).SetBytes([]byte(number))
	return n.Rem(n, d.core).Sign() == 0
}

// lastDigits is n's last count digits: 2^count and 5^count divide n's digits
// when they divide these, as they divide 10^count. It is false when n has so
// few digits that neither power can divide them.
func (n Number) lastDigits(count int64) (*big.Int, bool) {
	length := int64(len(n.digits))
	if count > 4*length { // 2^count is more than 10^length
		return nil, false
	}
	return integer(n.digits[max(length-count, 0):]), true
}

// restSmall is digits modulo by.
func restSmall(digits string, by uint64) uint64 {
	const size, scale = 19, 1e19 // 19 digits always fit in 64 bits
	first := len(digits) % size  // so that every later chunk has 19
	rest := chunk(digits[:first]) % by
	for digits = digits[first:]; len(digits) > 0; digits = digits[size:] {
		high, low := bits.Mul64(rest, scale)
		low, carry := bits.Add64(low, chunk(digits[:size]), 0)
		rest = bits.Rem64(high+carry, low, by)
	}
	return rest
}

// dividesBytes reports whether by, which must be odd, divides the number with
// these bytes. It copies nothing and divides nothing, because a type may have
// thousands of divisors and a record many long numbers. From the last 8 bytes
// on, it takes away the multiple of by that ends in the same 64 bits. What
// that borrows from the bytes in front is less than by, or by itself, and at
// the end it is 0 exactly when by divides the number.
func dividesBytes(number string, by uint64) bool {
	inverse := by // by * inverse ends in 1, in 3 bits now and twice as many each round
	for range 5 {
		inverse *= 2 - by*inverse
	}
	var borrowed uint64
	for len(number) > 0 {
		var word uint64
		if n := len(number) - 8; n >= 0 {
			b := number[n:]
			word = uint64(b[7]) | uint64(b[6])<<8 | uint64(b[5])<<16 | uint64(b[4])<<24 |
				uint64(b[3])<<32 | uint64(b[2])<<40 | uint64(b[1])<<48 | uint64(b[0])<<56
			number = number[:n]
		} else {
			for i := range len(number) {
				word = word<<8 | uint64(number[i])
			}
			number = ""
		}
		left, borrow := bits.Sub64(word, borrowed, 0)
		high, _ := bits.Mul64(left*inverse, by)
		borrowed = high + borrow
	}
	return borrowed == 0
}

func chunk(digits string) uint64 {
	var n uint64
	for i := range len(digits) {
		n = n*10 + uint64(digits[i]-'0')
	}
	return n
}

// restLarge is digits modulo by. It reads them in chunks: reading them all at
// once would take time quadratic in their number.
func restLarge(digits string, by *big.Int) *big.Int {
	const size = 600
	scale := pow(10, size)
	first := len(digits) % size // so that every later chunk has the same size
	rest := new(big.Int).Rem(integer("0"+digits[:first]), by)
	quotient := new(big.Int)
	for digits = digits[first:]; len(digits) > 0; digits = digits[size:] {
		rest.Mul(rest, scale)
		rest.Add(rest, integer(digits[:size]))
		quotient.QuoRem(rest, by, rest)
	}
	return rest
}

func integer(digits string) *big.Int {
	n, _ := new(big.Int).SetString(digits, 10)
	return n
}

func pow(base, exponent int64) *big.Int {
	return new(big.Int).Exp(big.NewInt(base), big.NewInt(exponent), nil)
}
