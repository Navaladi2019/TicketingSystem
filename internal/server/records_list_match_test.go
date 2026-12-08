package server

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
)

// ADR-010-A5 A5-1: which filters may drive a region count. Mutant
// f_ignores_window.
func TestMatchFilters(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	one := func(op string, vt fieldindex.ValueType, st fieldindex.Storage, values ...any) listFilter {
		return listFilter{prop: "branch", op: op, values: values, idx: &pipeline.IndexField{ID: id, ValueType: vt, Storage: st}}
	}
	want := []authz.MatchFilter{{FieldID: id, Value: "ou-9103"}}
	text, side := fieldindex.TypeText, fieldindex.StorageSide
	for _, tc := range []struct {
		name string
		f    listFilter
		win  bool
		want []authz.MatchFilter
	}{
		{"eq", one("eq", text, side, "ou-9103"), false, want},
		{"in with one value", one("in", text, side, "ou-9103"), false, want},
		{"in with two values", one("in", text, side, "a", "b"), false, nil},
		{"a range", one("gt", text, side, "a"), false, nil},
		{"a number field", one("eq", fieldindex.TypeNum, side, 1.0), false, nil},
		{"a promoted slot", one("eq", text, fieldindex.StorageSlot, "a"), false, nil},
		{"an open window", one("eq", text, side, "ou-9103"), true, nil},
		{"a fixed column", listFilter{prop: "state", col: "state", op: "eq", values: []any{"new"}}, false, nil},
	} {
		pl := &listPlan{filters: []listFilter{tc.f}}
		if tc.win {
			pl.win = &filterWindow{fields: map[string]any{"branch": "x"}}
		}
		if got := pl.matchFilters(); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	twice := &listPlan{filters: []listFilter{one("eq", text, side, "ou-9103"), one("in", text, side, "ou-9103")}}
	if got := twice.matchFilters(); !reflect.DeepEqual(got, want) {
		t.Errorf("one field twice: %v", got)
	}
}

// A5-1's order: the masked-field gate, then the registry, then the backfill
// window, then the probe. Mutants f_before_mask_gate and probe_before_window.
func TestListProbesAfterTheGateAndTheWindow(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("records_list.go")
	if err != nil {
		t.Fatal(err)
	}
	src, last := string(b), -1
	for _, call := range []string{"checkPlan(pol, p, pl)", "h.resolveFilters(ctx", "h.resolveWindow(ctx", "authz.ChooseListShapes(ctx", "pl.matchFilters()"} {
		at := strings.LastIndex(src, call)
		if at <= last || strings.Count(src, "pl.matchFilters()") != 1 {
			t.Fatalf("%s is out of A5-1's order", call)
		}
		last = at
	}
}
