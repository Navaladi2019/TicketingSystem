package metadata_test

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// BenchmarkSlowRecords times the three cases of TICK-1954, each also with as
// many branches as a type of 64 KB holds. The target is 2 s for each. It uses
// nothing that came with the work limit, so it runs on older commits too.
func BenchmarkSlowRecords(b *testing.B) {
	ones := make([]any, 400_000)
	for i := range ones {
		ones[i] = json.Number("1")
	}
	short := make([]any, 150_000)
	for i := range short {
		short[i] = json.Number(strconv.Itoa(i))
	}
	long := make([]any, 60)
	for i := range long {
		long[i] = json.Number(strconv.Itoa(i+1) + strings.Repeat("3", 16_000))
	}
	same := func(branch string) func(int) string { return func(int) string { return branch } }
	divisor := func(digits int) func(int) string {
		return func(i int) string {
			return `{"multipleOf":1` + strings.Repeat("0", digits-5) + strconv.Itoa(1001+2*i) + `}`
		}
	}
	const most = 0 // as many as fit
	for _, tc := range []struct {
		name        string
		branches    int
		branch      func(i int) string
		open, close string
		list        []any
	}{
		{"items/25", 25, same(`{"items":{"type":"string"}}`), `{"anyOf":[`, `]}`, ones},
		{"items/most", most, same(`{"items":{"type":"string"}}`), `{"anyOf":[`, `]}`, ones},
		{"uniqueItems/25", 25, same(`{"uniqueItems":true,"maxItems":1}`), `{"anyOf":[`, `]}`, short},
		{"uniqueItems/200", 200, same(`{"uniqueItems":true,"maxItems":1}`), `{"anyOf":[`, `]}`, short},
		{"uniqueItems/most", most, same(`{"uniqueItems":true,"maxItems":1}`), `{"anyOf":[`, `]}`, short},
		{"multipleOf 21 digits/1620", 1620, divisor(21), `{"items":{"anyOf":[`, `]}}`, long},
		{"multipleOf 40 digits/1000", 1000, divisor(40), `{"items":{"anyOf":[`, `]}}`, long},
		{"multipleOf 21 digits/most", most, divisor(21), `{"items":{"anyOf":[`, `]}}`, long},
		{"multipleOf 40 digits/most", most, divisor(40), `{"items":{"anyOf":[`, `]}}`, long},
	} {
		b.Run(tc.name, func(b *testing.B) {
			var branches []string
			for i, size := 0, 0; tc.branches == most || i < tc.branches; i++ {
				next := tc.branch(i)
				if size += len(next) + 1; size > metadata.MaxSchemaBytes-500 {
					break
				}
				branches = append(branches, next)
			}
			c, err := metadata.CompileNew(metadata.Definition{
				Key: "ticket", NumberPrefix: "TKT", FixedColumns: map[string]string{"state": metadata.ColumnState},
				Schema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"state":{"type":"string","enum":["open"]},"l":` +
					tc.open + strings.Join(branches, ",") + tc.close + `}}`),
				States: metadata.StateModel{Initial: "open", States: []string{"open"}},
			})
			if err != nil {
				b.Fatal(err)
			}
			var got []metadata.FieldError
			for b.Loop() {
				got = c.Validate(map[string]any{"l": tc.list})
			}
			b.ReportMetric(float64(len(branches)), "branches")
			b.ReportMetric(float64(len(got)), "problems")
		})
	}
}
