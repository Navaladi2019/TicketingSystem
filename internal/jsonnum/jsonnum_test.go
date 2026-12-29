package jsonnum

import (
	"encoding/json"
	"math/big"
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
