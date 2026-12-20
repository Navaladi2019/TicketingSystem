package datesweep

import (
	"strings"
	"testing"
)

// The trial run's count and the first sweep's page are one query (P19-07,
// ruling C1): the count wraps pageSQL as it is, for both storages.
func TestCountSQLIsThePageQuery(t *testing.T) {
	for _, storage := range []string{"side", "slot"} {
		got := countSQL(storage)
		if !strings.Contains(got, pageSQL(storage)) || !strings.HasPrefix(got, "SELECT count(*) FROM (") {
			t.Errorf("%s: countSQL does not wrap pageSQL: %s", storage, got)
		}
	}
}
