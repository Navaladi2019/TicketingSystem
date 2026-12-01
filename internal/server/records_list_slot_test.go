package server

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
)

func slotFilter(prop, op string, vt fieldindex.ValueType, slot int16, id uuid.UUID, vals ...any) listFilter {
	return listFilter{prop: prop, op: op, values: vals, idx: &pipeline.IndexField{ID: id, Key: prop, ValueType: vt, Storage: fieldindex.StorageSlot, Slot: &slot}}
}

func TestSlotFilterCompilesToAColumnPredicate(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	for _, c := range []struct {
		f    listFilter
		want string
	}{
		{slotFilter("n", "eq", fieldindex.TypeNum, 1, id, 5.0), `(r.px_num_1 = $1::double precision)`},
		{slotFilter("n", "in", fieldindex.TypeNum, 2, id, 5.0, 6.0), `(r.px_num_2 = ANY($1::double precision[]))`},
		{slotFilter("s", "eq", fieldindex.TypeText, 3, id, "a"), `(r.px_text_1 = $1::text COLLATE "C")`},
		{slotFilter("s", "in", fieldindex.TypeText, 4, id, "a", "b"), `(r.px_text_2 = ANY($1::text[]))`},
		{slotFilter("t", "gte", fieldindex.TypeTS, 5, id, time.Now()), `(r.px_ts_1 >= $1::timestamptz)`},
		{slotFilter("n", "lt", fieldindex.TypeNum, 1, id, 5.0), `(r.px_num_1 < $1::double precision)`},
		{slotFilter("n", "gt", fieldindex.TypeNum, 1, id, 5.0), `(r.px_num_1 > $1::double precision)`},
		{slotFilter("n", "lte", fieldindex.TypeNum, 1, id, 5.0), `(r.px_num_1 <= $1::double precision)`},
	} {
		pl := &listPlan{filters: []listFilter{c.f}}
		sql, args := pl.where(0)
		if sql != c.want || len(args) != 1 {
			t.Errorf("%s %s: sql %q args %v, want %q", c.f.prop, c.f.op, sql, args, c.want)
		}
		if strings.Contains(sql, "EXISTS") || strings.Contains(sql, "rfv_") {
			t.Errorf("slot filter reads a side table: %s", sql)
		}
	}
}

func TestSlotRangeStaysOnOneColumn(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	pl := &listPlan{filters: []listFilter{
		slotFilter("n", "gte", fieldindex.TypeNum, 1, id, 1.0),
		slotFilter("n", "lt", fieldindex.TypeNum, 1, id, 5.0),
	}}
	sql, args := pl.where(2)
	want := `(r.px_num_1 >= $3::double precision AND r.px_num_1 < $4::double precision)`
	if sql != want || len(args) != 2 {
		t.Errorf("sql %q args %v, want %q", sql, args, want)
	}
}

func TestSlotWithoutANumberFailsClosed(t *testing.T) {
	t.Parallel()
	f := slotFilter("n", "eq", fieldindex.TypeNum, 9, uuid.New(), 1.0)
	if sql, _ := (&listPlan{filters: []listFilter{f}}).where(0); sql != "false" {
		t.Errorf("slot 9 compiled to %q, want false", sql)
	}
	f.idx.Slot = nil
	if sql, _ := (&listPlan{filters: []listFilter{f}}).where(0); sql != "false" {
		t.Errorf("no slot compiled to %q, want false", sql)
	}
}

func TestSideFieldKeepsItsExists(t *testing.T) {
	t.Parallel()
	f := listFilter{prop: "n", op: "eq", values: []any{1.0}, idx: &pipeline.IndexField{ID: uuid.New(), ValueType: fieldindex.TypeNum, Storage: fieldindex.StorageSide}}
	if sql, _ := (&listPlan{filters: []listFilter{f}}).where(0); !strings.Contains(sql, "EXISTS (SELECT 1 FROM rfv_num") {
		t.Errorf("side field = %s", sql)
	}
}

func TestUpdatedAtSortOrdersByPxListAtOnlyWithASlotFilter(t *testing.T) {
	t.Parallel()
	slot := slotFilter("n", "eq", fieldindex.TypeNum, 1, uuid.New(), 1.0)
	side := listFilter{prop: "n", op: "eq", idx: &pipeline.IndexField{ID: uuid.New(), ValueType: fieldindex.TypeNum}}
	for _, c := range []struct {
		name    string
		sortCol string
		fs      []listFilter
		want    string
	}{
		{"slot, updated_at", "updated_at", []listFilter{slot}, pipeline.OrderPxListAt},
		{"slot, created_at", "created_at", []listFilter{slot}, ""},
		{"side, updated_at", "updated_at", []listFilter{side}, ""},
		{"none", "updated_at", nil, ""},
	} {
		if got := (&listPlan{sortCol: c.sortCol, filters: c.fs}).orderColumn(); got != c.want {
			t.Errorf("%s: orderColumn = %q, want %q", c.name, got, c.want)
		}
	}
	pl := &listPlan{sortCol: "updated_at", sortProp: "updated_at", desc: true, filters: []listFilter{slot}}
	val := "2026-01-01 00:00:00+00"
	sql, args := pl.keyset(listPos{Sort: "updated_at", Desc: true, Val: &val, ID: uuid.NewString()}, 5)
	if !strings.Contains(sql, "(r.px_list_at, r.id) < ($6::timestamptz, $7::uuid)") || len(args) != 2 {
		t.Errorf("keyset = %s %v", sql, args)
	}
}

func TestUpdatedAtSortFallsBackInsideABackfillWindow(t *testing.T) {
	t.Parallel()
	slot := slotFilter("n", "eq", fieldindex.TypeNum, 1, uuid.New(), 5.0)
	pl := &listPlan{sortCol: "updated_at", filters: []listFilter{slot}, win: &filterWindow{fields: map[string]any{"n": 5.0}}}
	if got := pl.orderColumn(); got != "" {
		t.Errorf("window open on the slot field: orderColumn = %q, want updated_at order", got)
	}
	// A window on another field leaves the slot order alone.
	pl.win = &filterWindow{fields: map[string]any{"other": 1.0}}
	if got := pl.orderColumn(); got != pipeline.OrderPxListAt {
		t.Errorf("window on another field: orderColumn = %q", got)
	}
}

func TestSingleValueInCompilesToEquality(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	one := &listPlan{filters: []listFilter{slotFilter("n", "in", fieldindex.TypeNum, 1, id, 7.0)}}
	if sql, _ := one.where(0); sql != `(r.px_num_1 = $1::double precision)` {
		t.Errorf("one-value in = %s", sql)
	}
	two := &listPlan{filters: []listFilter{slotFilter("n", "in", fieldindex.TypeNum, 1, id, 7.0, 6.0)}}
	if sql, _ := two.where(0); sql != `(r.px_num_1 = ANY($1::double precision[]))` {
		t.Errorf("two-value in = %s", sql)
	}
}
