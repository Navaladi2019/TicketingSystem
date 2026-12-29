package condition

import (
	"encoding/json"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// allocated is the number of bytes f allocates.
func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// manyIn is a tree of MaxLeaves leaves, each comparing /n with MaxInValues
// numbers, none of them the record's.
func manyIn() string {
	values := make([]string, MaxInValues)
	for i := range values {
		values[i] = strconv.Itoa(i + 1)
	}
	in := `{"field":{"path":"/n","op":"in","value":[` + strings.Join(values, ",") + `]}}`
	return list("any", MaxLeaves/MaxChildren, list("any", MaxChildren, in))
}

// A number of the record is read once per evaluation, not once per value it
// is compared with nor once per leaf (TICK-1953): with 100,000 digits, one
// leaf took 9 seconds.
func TestLongRecordNumberIsReadOnce(t *testing.T) {
	const digits = 10_000 // more would take minutes without the fix
	const most = 4 << 20  // decoding the 6,400 values of the leaves is about 2 MB of it
	n := mustParse(t, manyIn())
	for name, number := range map[string]string{
		"integer":  "7" + strings.Repeat("3", digits),
		"fraction": "7." + strings.Repeat("3", digits),
	} {
		t.Run(name, func(t *testing.T) {
			record := map[string]any{"n": json.Number(number)}
			var holds bool
			if got := allocated(func() { holds = n.Holds(record) }); got > most {
				t.Errorf("%d leaves allocate %d MB, want at most %d", MaxLeaves, got>>20, most>>20)
			}
			if holds {
				t.Error("holds, want no value to equal the number")
			}
		})
	}
}

// Long numbers compare by value, whatever their form.
func TestLongNumbersCompareByValue(t *testing.T) {
	long := strings.Repeat("3", 1000)
	for _, tc := range []struct {
		record, value string
		want          bool
	}{
		{"1", "1.0", true},
		{"1." + strings.Repeat("0", 1000), "1", true},
		{"0", "-0." + strings.Repeat("0", 1000), true},
		{long, long + ".0", true},
		{long, long + ".1", false},
		{long, "-" + long, false},
		{"100", "1e2", true},
		{"0." + long, "0." + long + "0", true},
		{"0." + long, long, false},
	} {
		f := Field{Path: "/n", Op: OpEq, Value: json.RawMessage(tc.value)}
		if got := f.Holds(map[string]any{"n": json.Number(tc.record)}); got != tc.want {
			t.Errorf("%.20s… eq %.20s… = %v, want %v", tc.record, tc.value, got, tc.want)
		}
	}
}
