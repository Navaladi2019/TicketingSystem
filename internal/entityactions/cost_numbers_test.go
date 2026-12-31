package entityactions

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// The jsonschema library reads both numbers again, as exact fractions, each
// time it compares an input with an enum value. With 60,000 zeros the first
// shape took 57 seconds, and the inputs were valid (security review of
// TICK-1646). Either the document or the inputs may be refused, or the check
// must be cheap.
func TestComparingNumbersIsCheap(t *testing.T) {
	for what, tc := range map[string]struct {
		enum, value string
		values      int
	}{
		"long numbers in an enum": {repeat(24, func(i int) string { return fmt.Sprintf("0.%0990d%d", 7, i+10) }) + ",0", "0", 4000},
		"a long list of inputs":   {repeat(MaxEnum, number), "1e-308", 60_000},
	} {
		d, problems := Parse([]byte(input(`{"type":"array","items":{"type":"number","enum":[` + tc.enum + `]}}`)))
		if len(problems) > 0 {
			continue // can't be published
		}
		list := make([]any, tc.values)
		for i := range list {
			list[i] = json.Number(tc.value)
		}
		if n := allocated(func() { d.Actions["a"].ValidateInputs(map[string]any{"p": list}) }); n > maxAllocated {
			t.Errorf("%s: %d values (%d bytes) allocate %d MB, want at most %d", what, tc.values,
				len(strings.Repeat(tc.value+",", tc.values)), n>>20, maxAllocated>>20)
		}
	}
}
