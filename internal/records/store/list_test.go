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

// ADR-013-A2 A2-2: LeadColumn goes first in a walked arm's ORDER BY, in the
// sort's direction, and only there.
func TestPageStatementLeadColumn(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		q    ListQuery
		want string
	}{
		{"desc", ListQuery{SortColumn: "updated_at", Desc: true}, "ORDER BY r.assignment_group_id DESC NULLS FIRST, r.updated_at DESC NULLS FIRST, r.id DESC LIMIT"},
		{"asc", ListQuery{SortColumn: "updated_at"}, "ORDER BY r.assignment_group_id ASC NULLS LAST, r.updated_at ASC NULLS LAST, r.id ASC LIMIT"},
		{"state", ListQuery{SortColumn: "state", Desc: true}, "ORDER BY r.assignment_group_id DESC NULLS FIRST, r.state DESC NULLS FIRST, r.updated_at DESC, r.id DESC LIMIT"},
	} {
		q := c.q
		q.Where, q.Limit, q.LeadColumn = "true", 11, "assignment_group_id"
		sql, _, err := PageStatement(q)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !strings.Contains(sql, c.want) {
			t.Errorf("%s: want %q in %s", c.name, c.want, sql)
		}
		// Branched: every walked arm leads with it; the outer ORDER BY does not.
		q.Branches = []string{"a", "b"}
		sql, _, err = PageStatement(q)
		if err != nil {
			t.Fatalf("%s branched: %v", c.name, err)
		}
		if n := strings.Count(sql, "ORDER BY r.assignment_group_id "); n != 2 {
			t.Errorf("%s branched: %d arms lead with the column, want 2: %s", c.name, n, sql)
		}
		for _, line := range strings.Split(sql, "\n") {
			if strings.HasPrefix(line, "ORDER BY") && strings.Contains(line, "_id") {
				t.Errorf("%s branched: the outer ORDER BY changed: %s", c.name, line)
			}
		}
	}
	// The union arms are walked too.
	sql, _, err := PageStatement(ListQuery{Where: "a", UnionWhere: "b", SortColumn: "updated_at", Desc: true, Limit: 11, LeadColumn: "assignee_id"})
	if err != nil || strings.Count(sql, "ORDER BY r.assignee_id DESC NULLS FIRST, ") != 2 {
		t.Errorf("union arms: %v %s", err, sql)
	}
	// The materialized forms are left alone.
	for _, q := range []ListQuery{
		{Where: "true", SortColumn: "updated_at", Desc: true, Limit: 11, Materialize: []bool{true}},
		{Where: "true", SortColumn: "updated_at", Desc: true, Limit: 11, Branches: []string{"a", "b"}, Materialize: []bool{true, true}},
	} {
		q.LeadColumn = "assignment_group_id"
		sql, _, err := PageStatement(q)
		if err != nil || strings.Contains(sql, "ORDER BY r.assignment_group_id") {
			t.Errorf("materialized form changed: %v %s", err, sql)
		}
	}
	// No lead column: unchanged text.
	sql, _, _ = PageStatement(ListQuery{Where: "true", SortColumn: "updated_at", Desc: true, Limit: 11})
	if strings.Contains(sql, "assignment_group_id DESC NULLS FIRST, r.updated_at") {
		t.Errorf("a lead column appeared on its own: %s", sql)
	}
	for _, col := range []string{"state", "updated_at", "org_unit_id", "r.id; DROP TABLE records"} {
		if _, _, err := PageStatement(ListQuery{Where: "true", SortColumn: "updated_at", Limit: 11, LeadColumn: col}); err == nil {
			t.Errorf("lead column %q was accepted", col)
		}
	}
}
