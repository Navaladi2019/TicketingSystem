package datesweep_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
)

// The page query is the sweep's one read of the date index (ADR-006 D7,
// ADR-019 erratum E1): it returns the date and the record id, nothing else,
// for either storage. A widened select list (another column, a whole row, a
// value) would carry index data into Go; it fails here.
func TestPageSQLSelectsOnlyDateAndRecordID(t *testing.T) {
	for storage, want := range map[string][]string{
		"side": {"v.value", "v.record_id"},
		"slot": {"r.px_ts_1", "r.id"},
	} {
		sql := datesweep.PageSQL(storage)
		rest, ok := strings.CutPrefix(sql, "SELECT ")
		if !ok {
			t.Fatalf("%s: page query does not start with SELECT: %q", storage, sql)
		}
		list, _, ok := strings.Cut(rest, " FROM ")
		if !ok {
			t.Fatalf("%s: page query has no FROM: %q", storage, sql)
		}
		var got []string
		for c := range strings.SplitSeq(list, ",") {
			got = append(got, strings.TrimSpace(c))
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: page query selects %q, want exactly (date, record id) %q", storage, got, want)
		}
	}
}
