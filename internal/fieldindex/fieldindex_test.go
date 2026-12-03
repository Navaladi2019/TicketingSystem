package fieldindex_test

import (
	"slices"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex"
)

// The strings are the values of record_index_fields' value_type and state
// CHECKs (ADR-006 D2); TestP701RegistryChecksMatchFieldindex in
// internal/db/dbtest pins them against the migrated catalog.
func TestValueTypes(t *testing.T) {
	want := []string{"text", "num", "ts", "bool"}
	var got []string
	for _, v := range fieldindex.ValueTypes() {
		got = append(got, string(v))
	}
	if !slices.Equal(got, want) {
		t.Errorf("ValueTypes() = %v, want %v", got, want)
	}
	for _, c := range []struct {
		v    fieldindex.ValueType
		want string
	}{
		{fieldindex.TypeText, "text"}, {fieldindex.TypeNum, "num"}, {fieldindex.TypeTS, "ts"}, {fieldindex.TypeBool, "bool"},
	} {
		if string(c.v) != c.want {
			t.Errorf("%q, want %q", c.v, c.want)
		}
	}
}

func TestStates(t *testing.T) {
	want := []string{"backfilling", "ready", "removing", "promoting", "demoting"}
	var got []string
	for _, s := range fieldindex.States() {
		got = append(got, string(s))
	}
	if !slices.Equal(got, want) {
		t.Errorf("States() = %v, want %v", got, want)
	}
}

func TestSideTable(t *testing.T) {
	for v, want := range map[fieldindex.ValueType]string{
		fieldindex.TypeText: "rfv_text", fieldindex.TypeNum: "rfv_num", fieldindex.TypeTS: "rfv_ts", fieldindex.TypeBool: "rfv_bool",
	} {
		if got, ok := v.SideTable(); !ok || got != want {
			t.Errorf("%s.SideTable() = %q, %v; want %q, true", v, got, ok, want)
		}
	}
	// An unknown type names no table, so a caller cannot build SQL from it.
	for _, v := range []fieldindex.ValueType{"", "numeric", "rfv_text", "text; DROP TABLE records"} {
		if got, ok := v.SideTable(); ok || got != "" {
			t.Errorf("%q.SideTable() = %q, %v; want \"\", false", v, got, ok)
		}
	}
}

// TICK-1217 (A3-2): storage's values, slot n -> px_* column, and the slots
// each value type may hold. TestTICK1217SlotChecksMatchFieldindex in
// internal/db/dbtest pins them against the migrated CHECKs.
func TestStorages(t *testing.T) {
	var got []string
	for _, s := range fieldindex.Storages() {
		got = append(got, string(s))
	}
	if want := []string{"side", "slot"}; !slices.Equal(got, want) {
		t.Errorf("Storages() = %v, want %v", got, want)
	}
}

func TestSlotColumn(t *testing.T) {
	for n, want := range map[int16]string{1: "px_num_1", 2: "px_num_2", 3: "px_text_1", 4: "px_text_2", 5: "px_ts_1"} {
		if got, ok := fieldindex.SlotColumn(n); !ok || got != want {
			t.Errorf("SlotColumn(%d) = %q, %v; want %q, true", n, got, ok, want)
		}
	}
	for _, n := range []int16{-1, 0, 6, 32767} {
		if got, ok := fieldindex.SlotColumn(n); ok || got != "" {
			t.Errorf("SlotColumn(%d) = %q, %v; want \"\", false", n, got, ok)
		}
	}
}

func TestSlots(t *testing.T) {
	for v, want := range map[fieldindex.ValueType][]int16{
		fieldindex.TypeNum: {1, 2}, fieldindex.TypeText: {3, 4}, fieldindex.TypeTS: {5}, fieldindex.TypeBool: nil, "numeric": nil,
	} {
		if got := v.Slots(); !slices.Equal(got, want) {
			t.Errorf("%q.Slots() = %v, want %v", v, got, want)
		}
	}
	// Every slot's column has the value type's prefix.
	for _, v := range fieldindex.ValueTypes() {
		for _, n := range v.Slots() {
			if col, _ := fieldindex.SlotColumn(n); col[:len("px_")+len(v)] != "px_"+string(v) {
				t.Errorf("slot %d of %s is %s", n, v, col)
			}
		}
	}
}
