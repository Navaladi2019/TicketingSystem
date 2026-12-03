package store

import (
	"strings"
	"testing"
)

func TestPageStatementOrdersByPxListAtAndSelectsUpdatedAt(t *testing.T) {
	t.Parallel()
	for _, branches := range [][]string{nil, {"a", "b"}} {
		q := ListQuery{Where: "true", SortColumn: "updated_at", OrderColumn: OrderPxListAt, Limit: 11, Desc: true, Branches: branches}
		sql, _, err := PageStatement(q)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(sql, "ORDER BY r.px_list_at DESC NULLS FIRST, r.id DESC") {
			t.Errorf("branches %v: not ordered by (px_list_at, id): %s", branches, sql)
		}
		if !strings.Contains(sql, "updated_at::text") && !strings.Contains(sql, "AS sort_key") {
			t.Errorf("updated_at is not the sort key: %s", sql)
		}
		if strings.Contains(sql[:strings.Index(sql, "FROM")], "px_") {
			t.Errorf("a px_ column is selected: %s", sql)
		}
	}
	for _, q := range []ListQuery{
		{SortColumn: "updated_at", OrderColumn: "px_num_1"},
		{SortColumn: "created_at", OrderColumn: OrderPxListAt},
	} {
		if _, _, err := PageStatement(q); err == nil {
			t.Errorf("%+v was accepted", q)
		}
	}
}
