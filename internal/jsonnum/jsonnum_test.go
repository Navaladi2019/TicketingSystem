package jsonnum

import (
	"encoding/json"
	"math"
	"math/big"
	"math/rand/v2"
	"strings"
	"testing"
)

func numbers() []string {
	return []string{
		"0", "-0", "0.0", "0e5", "0e99999999", "0e99999999999999999999", "1", "-1", "1.0", "10", "1e1", "1E+1", "100e-1",
		"0.1", "1e-1", "0.10", "0.01", "10.01", "1001e-2", "1.5", "15e-1", "-1.5",
		"1e1000000", "1e1000001", "1e-1000000", "1e-1000001", "0.1e1000001", "0.1e-1000000", "0.10e1000002",
		"1e9223372036854775807", "1e-9223372036854775808", "0.1e-9223372036854775808",
		"", "-", "00", "01", "NaN", "+Inf", "1.", ".5", "1e", "e1", "--1", "1.-5", "1 ",
	}
}

// Parse and == agree with big.Rat, which the jsonschema library compares
// numbers with, on every JSON number.
func agree(t *testing.T, a, b string) {
	t.Helper()
	na, okA := Parse(a)
	nb, okB := Parse(b)
	for _, x := range []struct {
		s  string
		ok bool
	}{{a, okA}, {b, okB}} {
		if !isNumber(x.s) {
			if x.ok {
				t.Errorf("Parse(%q) is ok, but it is no JSON number", x.s)
			}
			continue
		}
		if _, want := new(big.Rat).SetString(x.s); x.ok != want {
			t.Errorf("Parse(%q) ok = %v, big.Rat %v", x.s, x.ok, want)
		}
	}
	if !okA || !okB {
		return
	}
	ra, _ := new(big.Rat).SetString(a)
	rb, _ := new(big.Rat).SetString(b)
	if got, want := na == nb, ra.Cmp(rb) == 0; got != want {
		t.Errorf("%q == %q is %v, big.Rat says %v", a, b, got, want)
	}
	if got, want := na.Compare(nb), ra.Cmp(rb); got != want {
		t.Errorf("%q compared with %q is %d, big.Rat says %d", a, b, got, want)
	}
	if got, want := na.IsInteger(), ra.IsInt(); got != want {
		t.Errorf("%q is an integer: %v, big.Rat says %v", a, got, want)
	}
	if rb.Sign() != 0 {
		d := NewDivisor(nb)
		want := new(big.Rat).Quo(ra, rb).IsInt()
		for _, times := range []int64{1, 21} { // any multiple of the core will do
			by := new(big.Int).Mul(d.Core(), big.NewInt(times))
			if got := d.Divides(na, na.Rest(by)); got != want {
				t.Errorf("%q is a multiple of %q: %v, big.Rat says %v", a, b, got, want)
			}
		}
	}
	if got := Decode(na.Encode()); got != na {
		t.Errorf("Decode(Encode(%q)) = %v, want %v", a, got, na)
	}
}

// Multiples and near multiples of divisors of every form agree with big.Rat:
// longer than 64 bits, with many factors 2 or 5, with a fraction.
func TestDivides(t *testing.T) {
	divisors := []string{
		"1", "2", "5", "7", "-7", "0.01", "2.5", "1e3", "12e5", "18446744073709551615", "18446744073709551616",
		"99999999999999999999999999999999999999999999999977", new(big.Int).Lsh(big.NewInt(3), 200).String(),
		new(big.Int).Exp(big.NewInt(5), big.NewInt(90), nil).String(), "0." + strings.Repeat("0", 30) + "35", "1" + strings.Repeat("3", 700),
	}
	factors := []string{"1", "-3", "10", "1000000", "0.5", "0.1", "1.0000000001", "123456789012345678901234567890", strings.Repeat("9871", 400)}
	for _, d := range divisors {
		by, _ := new(big.Rat).SetString(d)
		for _, f := range factors {
			product, _ := new(big.Rat).SetString(f)
			product.Mul(product, by)
			places, _ := product.FloatPrec()
			agree(t, product.FloatString(places), d)
			agree(t, product.Add(product, big.NewRat(1, 1)).FloatString(places), d)
		}
	}
}

func isNumber(s string) bool {
	return s != "" && json.Valid([]byte(s)) && strings.TrimSpace(s) == s && strings.ContainsAny(s[:1], "-0123456789")
}

func TestParseAgreesWithBigRat(t *testing.T) {
	seeds := numbers()
	huge := func(s string) bool { return strings.Contains(s, "00000") } // slow to read with big.Rat
	for _, a := range seeds {
		agree(t, a, a)
		for _, b := range seeds {
			if !huge(a) && !huge(b) {
				agree(t, a, b)
			}
		}
	}
}

// The decimal places count against the limit even when they are zeros, as
// they do in big.Rat (too slow to ask here).
func TestParseLimitsDecimalPlaces(t *testing.T) {
	places := strings.Repeat("0", 1_000_000)
	for _, tc := range []struct {
		name, s string
		want    bool
	}{
		{"a million", "1." + places, true},
		{"one more", "1." + places + "0", false},
		{"one more, moved by an exponent", "1." + places + "0e1", true},
		{"zero", "0." + places + "0", true},
	} {
		if _, ok := Parse(tc.s); ok != tc.want {
			t.Errorf("%s: ok = %v, want %v", tc.name, ok, tc.want)
		}
	}
}

func FuzzParse(f *testing.F) {
	seeds := numbers()
	for i, s := range seeds {
		f.Add(s, seeds[len(seeds)-1-i])
	}
	f.Fuzz(func(t *testing.T, a, b string) {
		if len(a)+len(b) < 200 {
			agree(t, a, b)
		}
	})
}

// Whether an odd divisor of up to 64 bits divides a number agrees with big.Int
// for every length of the number: multiples and their neighbours.
func TestDividesAgreesOnEveryLength(t *testing.T) {
	random := rand.New(rand.NewPCG(1953, 2))
	for _, core := range []uint64{1, 3, 7, 1<<32 + 1, 1<<63 + 1, math.MaxUint64, 9999999999999999961} {
		by := Divisor{core: new(big.Int).SetUint64(core)}
		for size := range 40 {
			factor := make([]byte, size)
			for i := range factor {
				factor[i] = byte(random.Uint32())
			}
			product := new(big.Int).Mul(new(big.Int).SetBytes(factor), by.core)
			for _, add := range []int64{-1, 0, 1} {
				n := new(big.Int).Add(product, big.NewInt(add))
				if n.Sign() < 0 {
					continue
				}
				want := new(big.Int).Rem(n, by.core).Sign() == 0
				if got := by.coreDivides(string(n.Bytes())); got != want {
					t.Errorf("%d divides %d = %t, want %t", core, n, got, want)
				}
			}
		}
	}
}

// Plain gives a number's shortest text without an exponent, when it is shorter
// than the limit, and Low64 what is left of an integer in 64 bits. Both agree
// with big.Rat.
func TestPlainAndLow64AgreeWithBigRat(t *testing.T) {
	for _, s := range append(numbers(), "1e63", "1e64", "-12e61", "1e-61", "1e-62", "12.5e3", "18446744073709551617", "9e30") {
		n, ok := Parse(s)
		r, _ := new(big.Rat).SetString(s)
		if !ok {
			continue
		}
		if plain, short := n.Plain(64); short {
			back, ok := new(big.Rat).SetString(plain)
			if !ok || back.Cmp(r) != 0 || len(plain) >= 64 {
				t.Errorf("%.80s: Plain = %q", s, plain)
			}
		} else if len(s) < 64 && !strings.ContainsAny(s, "eE") {
			t.Errorf("%s: has a short text, Plain found none", s)
		}
		if r.IsInt() {
			if got, want := n.Low64(), new(big.Int).And(new(big.Int).Abs(r.Num()), new(big.Int).SetUint64(math.MaxUint64)).Uint64(); got != want {
				t.Errorf("%.80s: Low64 = %d, want %d", s, got, want)
			}
		}
	}
	for s, want := range map[string]string{
		"1e62": "1" + strings.Repeat("0", 62), "1e63": "", "-1e61": "-1" + strings.Repeat("0", 61), "-1e62": "",
		"1e-61": "0." + strings.Repeat("0", 60) + "1", "1e-62": "", "-0.0": "0", "1." + strings.Repeat("0", 1000): "1",
		"-12.50e1": "-125", "12.5e-3": "0.0125", "0.1e2": "10", "1234e-2": "12.34",
	} {
		n, _ := Parse(s)
		if got, ok := n.Plain(64); got != want || ok != (want != "") {
			t.Errorf("%.20s: Plain = %q, %t, want %q", s, got, ok, want)
		}
	}
}
