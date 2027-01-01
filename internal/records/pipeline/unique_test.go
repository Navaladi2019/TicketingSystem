package pipeline_test

import (
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
)

// The advisory lock key of a unique value (D-3-22) must be the same for
// every pair of values jsonb equality calls equal, or two writers of equal
// values would not queue on one lock; and different for values it tells
// apart, or unrelated writers would wait (harmless, but not by design).
func TestCanonicalValue(t *testing.T) {
	n := func(s string) json.Number { return json.Number(s) }
	same := []struct {
		name string
		a, b any
	}{
		{"integer and decimal", n("1"), n("1.0")},
		{"exponent", n("100"), n("1e2")},
		{"negative zero", n("0"), n("-0.0")},
		{"object key order", map[string]any{"a": n("1"), "b": "x"}, map[string]any{"b": "x", "a": n("1.00")}},
		{"nested arrays", []any{n("2"), []any{"x"}}, []any{n("2.0"), []any{"x"}}},
	}
	for _, c := range same {
		ka, _ := pipeline.CanonicalValue(c.a, false)
		kb, _ := pipeline.CanonicalValue(c.b, false)
		if ka != kb {
			t.Errorf("%s: %q != %q", c.name, ka, kb)
		}
	}
	differ := []struct {
		name string
		a, b any
	}{
		{"string and number", "7", n("7")},
		{"case", "SN-1", "sn-1"},
		{"bool and string", true, "true"},
		{"null and string", nil, "null"},
		{"array order", []any{"a", "b"}, []any{"b", "a"}},
		{"close numbers", n("0.1"), n("0.10000000000000001")},
	}
	for _, c := range differ {
		ka, _ := pipeline.CanonicalValue(c.a, false)
		kb, _ := pipeline.CanonicalValue(c.b, false)
		if ka == kb {
			t.Errorf("%s: both %q", c.name, ka)
		}
	}

	// A fixed uuid column compares the lowercase form the column returns.
	upper, lower := "0198F3C2-7A1B-7C3D-8E4F-0123456789AB", "0198f3c2-7a1b-7c3d-8e4f-0123456789ab"
	ku, vu := pipeline.CanonicalValue(upper, true)
	kl, vl := pipeline.CanonicalValue(lower, true)
	if ku != kl || vu != lower || vl != lower {
		t.Fatalf("uuid column: keys %q %q, values %v %v", ku, kl, vu, vl)
	}
	// Data values are passed through as they are; jsonb compares them.
	if _, v := pipeline.CanonicalValue(upper, false); v != upper {
		t.Fatalf("data value changed to %v", v)
	}
}

func TestP311ErrorMessages(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{&pipeline.ErrIllegalTransition{From: "new", To: "closed"}, `pipeline: illegal state transition "new" -> "closed"`},
		{&pipeline.ErrIllegalTransition{To: "closed"}, `pipeline: a record is created in its initial state, not "closed"`},
		{&pipeline.ErrUniqueViolation{Field: "serial"}, `pipeline: value of unique property "serial" is taken`},
		{&pipeline.ErrIdempotencyConflict{Concurrent: true}, "pipeline: concurrent write with the same idempotency key, retry"},
		{&pipeline.ErrIdempotencyConflict{}, "pipeline: idempotency key already used for another entity type, op or record"},
	} {
		if got := c.err.Error(); got != c.want {
			t.Errorf("%T: %q, want %q", c.err, got, c.want)
		}
	}
}

// A json.Number that is not a rational keeps its text as its key; normalise
// never produces one, but the key must still be stable.
func TestCanonicalValueNonRationalNumber(t *testing.T) {
	k1, v := pipeline.CanonicalValue(json.Number("not-a-number"), false)
	k2, _ := pipeline.CanonicalValue(json.Number("not-a-number"), false)
	if k1 != "not-a-number" || k1 != k2 || v != json.Number("not-a-number") {
		t.Fatalf("key %q (then %q), value %v", k1, k2, v)
	}
}

// Making the key of a long number, or of a list of numbers with a huge
// exponent, takes no more memory than the value is large (TICK-1953): big.Rat
// took time quadratic in the digits, and wrote 1e999999 out.
func TestCanonicalValueOfLongNumbersIsCheap(t *testing.T) {
	const most = 16 << 20
	exponents := make([]any, 200)
	for i := range exponents {
		exponents[i] = json.Number("1e999999")
	}
	for name, v := range map[string]any{
		"one long number":         json.Number("7." + strings.Repeat("3", 300_000)),
		"a list of huge exponent": exponents,
	} {
		t.Run(name, func(t *testing.T) {
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			pipeline.CanonicalValue(v, false)
			runtime.ReadMemStats(&after)
			if n := after.TotalAlloc - before.TotalAlloc; n > most {
				t.Errorf("allocates %d MB, want at most %d", n>>20, most>>20)
			}
		})
	}
}

// The key of a number that is written in fewer than 64 bytes and without an
// exponent never changes, or an old and a new server running side by side
// would lock two different keys for one value. Every other way to write the
// same value gives that key too.
func TestCanonicalValueOfANumberIsStable(t *testing.T) {
	zeros := strings.Repeat("0", 1000)
	nines := strings.Repeat("9", 63)
	for want, spellings := range map[string][]string{
		"0":                {"0", "-0", "0.0", "0e5", "0e99999999", "0." + zeros},
		"1":                {"1", "1.0", "1e0", "10E-1", "0.1e+1", "1." + zeros, "1" + zeros + "e-1000"},
		"-3/2":             {"-1.5", "-15e-1", "-1.5" + zeros},
		"1/3125":           {"0.00032", "32e-5"},
		nines:              {nines, nines + "e0", nines + ".0", "0." + nines + "e63"},
		"1" + zeros[:62]:   {"1" + zeros[:62], "1e62", "0.1e63"},
		"-1" + zeros[:61]:  {"-1" + zeros[:61], "-1e61"},
		"1e63":             {"1" + zeros[:63], "1e63", "0.1e64", "1" + zeros[:63] + ".0"},
		"9" + nines + "e0": {"9" + nines, "9" + nines + ".00", "0.9" + nines + "e64"},
		"1e999999":         {"1e999999", "10e999998"},
		"1e-62":            {"1e-62", "0." + zeros[:61] + "1"},
		"1e2000000":        {"1e2000000"}, // too large to read: its own text, as before
	} {
		for _, s := range spellings {
			if got, _ := pipeline.CanonicalValue(json.Number(s), false); got != want {
				t.Errorf("key of %.70s (%d bytes) = %.70s, want %.70s", s, len(s), got, want)
			}
		}
	}
}
