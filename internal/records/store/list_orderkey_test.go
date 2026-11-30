package store_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/records/store"
)

// ADR-006-A3 P-1 (TICK-1213, SP-4): OrderKey is the column every ORDER BY of
// the page walks in place of SortColumn, while the select list keeps
// SortColumn as sort_key. It is an integration-tag seam: only px_list_at is
// accepted, and only for the updated_at sort, whose values it equals.
func TestPageOrderKey(t *testing.T) {
	base := store.ListQuery{TenantID: uuid.New(), DefinitionID: uuid.New(), Args: []any{3.0},
		Where: "(r.px_num_2 = $3)", SortColumn: "updated_at", Desc: true, Limit: 51, OrderKey: "px_list_at"}

	sql, _, err := store.PageStatement(base)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sql, "ORDER BY r.px_list_at DESC NULLS FIRST, r.id DESC LIMIT $4") || !strings.Contains(sql, "r.updated_at::text FROM records r") {
		t.Errorf("single page:\n%s", sql)
	}

	split := base
	split.Where = "(r.px_num_2 = $3)"
	split.Branches = []string{"(r.assignment_group_id = $4::uuid)", "(r.assignment_group_id = $5::uuid)"}
	split.Args = []any{3.0, uuid.New(), uuid.New()}
	sql, _, err = store.PageStatement(split)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(sql, "ORDER BY r.px_list_at DESC NULLS FIRST, r.id DESC LIMIT $6)") != 2 ||
		!strings.Contains(sql, "r.updated_at AS sort_key") || !strings.Contains(sql, "ORDER BY sort_key DESC NULLS FIRST, id DESC LIMIT $6") {
		t.Errorf("branched page:\n%s", sql)
	}

	mat := base
	mat.Materialize = []bool{true}
	if sql, _, _ = store.PageStatement(mat); !strings.Contains(sql, "ORDER BY r.px_list_at DESC NULLS FIRST, r.id DESC LIMIT $4") {
		t.Errorf("C3 page:\n%s", sql)
	}

	// The count never orders; it is unchanged.
	if c, plain := store.CountStatement(base), store.CountStatement(func() store.ListQuery { q := base; q.OrderKey = ""; return q }()); c != plain {
		t.Errorf("count changed with OrderKey:\n%s\n%s", c, plain)
	}

	for _, bad := range []struct{ key, sort string }{{"data", "updated_at"}, {"px_list_at; DROP TABLE records", "updated_at"}, {"px_list_at", "created_at"}, {"px_list_at", "state"}} {
		q := base
		q.OrderKey, q.SortColumn = bad.key, bad.sort
		if _, _, err := store.PageStatement(q); err == nil {
			t.Errorf("OrderKey %q with sort %q accepted", bad.key, bad.sort)
		}
	}
}
