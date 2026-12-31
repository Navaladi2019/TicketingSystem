package jsonnum_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/jsonnum"
)

// internal/server's TestNumberLengthIsPostgreSQLs compares many more with
// PostgreSQL.
func TestWrittenLength(t *testing.T) {
	for n, printed := range map[string]string{
		"0": "0", "-0": "0", "-0.0": "0.0", "0e5": "0", "0e-3": "0.000",
		"-12.50": "-12.50", "100e-1": "10.0", "1.50e1": "15.0", "1.5E+3": "1500", "0.0012e2": "0.12", "-1e-3": "-0.001",
		"1e131072": "", "1e-16384": "", "1e99999999999999999999": "",
	} {
		if got := jsonnum.WrittenLength(n); got != len(printed) {
			t.Errorf("WrittenLength(%s) = %d, want %d, the length of %q", n, got, len(printed), printed)
		}
	}
	if got := jsonnum.WrittenLength("-1e131071"); got != 131_073 {
		t.Errorf("WrittenLength(-1e131071) = %d, want 131073", got)
	}
}

func TestWrittenLengthOfADocument(t *testing.T) {
	for raw, want := range map[string]int{
		`{"a": [1, "2222", {"b": 1e3, "4": true}], "c": null}`: 5,
		`-1.50`:              5,
		`{"a": 11, "a": 11}`: 4, // each is written out by a json column
		`{"a": 11, `:         2,
		``:                   0,
	} {
		if got := jsonnum.WrittenLengthIn([]byte(raw)); got != want {
			t.Errorf("WrittenLengthIn(%s) = %d, want %d", raw, got, want)
		}
	}
	dec := json.NewDecoder(strings.NewReader(`{"a": [1, "2222", {"b": 1e3, "4": true}], "c": null}`))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatal(err)
	}
	if got := jsonnum.WrittenLengthOf(v); got != 5 {
		t.Errorf("WrittenLengthOf = %d, want 5", got)
	}
}

// Working out the length costs no more than the text is long.
func TestWrittenLengthWritesNoNumberOut(t *testing.T) {
	for _, s := range []string{"1e131071", "1e999999", "7" + strings.Repeat("3", 99_999)} {
		if n := testing.AllocsPerRun(100, func() { jsonnum.WrittenLength(s) }); n > 2 {
			t.Errorf("%.20s: %v allocations, want at most 2", s, n)
		}
	}
}
