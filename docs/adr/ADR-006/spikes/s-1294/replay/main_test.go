//go:build ignore

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A log as PostgreSQL 16 writes it with log_min_duration_statement = 0 and
// log_line_prefix = '%m [%p] %q%u@%d ': a multi-line execute, then its DETAIL.
const sampleLog = `2026-12-06 12:00:00.001 UTC [41] nava_app@nava LOG:  duration: 0.050 ms  statement: BEGIN; SELECT set_config('app.tenant_id', '00000000-0000-4000-8000-0000000000a1', true)
2026-12-06 12:00:00.002 UTC [41] nava_app@nava LOG:  duration: 3.100 ms  execute <unnamed>: SELECT r.tenant_id, r.id
FROM records r
JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $3::uuid AND v.value = $4::double precision) ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT $5
2026-12-06 12:00:00.002 UTC [41] nava_app@nava DETAIL:  parameters: $1 = '00000000-0000-4000-8000-0000000000a1', $2 = 'it''s', $3 = 'f0000000-0000-4000-8000-000000000001', $4 = '1', $5 = '51'
2026-12-06 12:00:00.003 UTC [77] keycloak@keycloak LOG:  duration: 0.010 ms  execute <unnamed>: SELECT 1
2026-12-06 12:00:00.004 UTC [41] nava_app@nava LOG:  duration: 0.020 ms  statement: SAVEPOINT list_count; SET LOCAL statement_timeout = '170'; SET LOCAL max_parallel_workers_per_gather = 0
2026-12-06 12:00:00.005 UTC [41] nava_app@nava LOG:  duration: 9.000 ms  execute <unnamed>: SELECT count(*) FROM (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $3::uuid AND v.value = $4::double precision) LIMIT 1001) c
2026-12-06 12:00:00.005 UTC [41] nava_app@nava DETAIL:  parameters: $1 = '00000000-0000-4000-8000-0000000000a1', $2 = 'it''s', $3 = 'f0000000-0000-4000-8000-000000000001', $4 = '1'
`

func TestCapture(t *testing.T) {
	dir := t.TempDir()
	lp, out := filepath.Join(dir, "pg.log"), filepath.Join(dir, "cells.json")
	if err := os.WriteFile(lp, []byte(sampleLog), 0o600); err != nil {
		t.Fatal(err)
	}
	*logF, *namesF, *outF, *cellsF = lp, "admin_p1", out, out
	if err := capture(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out)
	for _, want := range []string{`"field_arg": 3`, `"value_arg": 4`, `"limit": 51`, `"tenant": "00000000-0000-4000-8000-0000000000a1"`, `it's`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("cells.json lacks %s:\n%s", want, b)
		}
	}
	*namesF = "admin_p1,alice_p1"
	if err := capture(); err == nil {
		t.Error("capture accepted one pair for two names")
	}
}

func TestParseParamsNull(t *testing.T) {
	a, err := parseParams(`$1 = NULL, $2 = 'a, b', $3 = '{x,y}'`)
	if err != nil || len(a) != 3 || a[0] != nil || *a[1] != "a, b" || *a[2] != "{x,y}" {
		t.Fatalf("got %v %v", a, err)
	}
}

func TestToDrivenKeepsWhere(t *testing.T) {
	v1, f := "1", "f"
	c := Cell{FieldArg: 3, ValueArg: 4, Page: Stmt{Args: []*string{nil, nil, &f, &v1}}, Count: Stmt{Args: []*string{nil, nil, &f, &v1}}}
	s := toDriven(c, Stmt{SQL: "SELECT count(*) FROM (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND acl LIMIT 1001) c"}, 8000)
	for _, want := range []string{"v0.field_id = $3::uuid AND v0.value = $4::double precision LIMIT 8000", "FROM s1294_drv r WHERE r.tenant_id = $1 AND acl LIMIT 1001", "WITH s1294_drv AS MATERIALIZED ("} {
		if !strings.Contains(s.SQL, want) {
			t.Errorf("driven count lacks %q:\n%s", want, s.SQL)
		}
	}
	// A statement that already has a WITH (C3) gets the CTE first in its list.
	if got := toDriven(c, Stmt{SQL: "WITH acl_m AS MATERIALIZED (SELECT r.* FROM records r\nWHERE x) SELECT 1"}, 1).SQL; !strings.HasPrefix(got, "WITH s1294_drv AS MATERIALIZED (") || !strings.Contains(got, "), acl_m AS MATERIALIZED (SELECT r.* FROM s1294_drv r\nWHERE x)") {
		t.Errorf("C3 statement: %s", got)
	}
	// A records alias other than r (r1, an ACL subquery's) is left alone.
	if got := toDriven(c, Stmt{SQL: "FROM records r1 WHERE"}, 1).SQL; !strings.HasSuffix(got, "\nFROM records r1 WHERE") {
		t.Errorf("rewrote another alias: %s", got)
	}
	w := withValue(c, "101")
	if *w.Page.Args[3] != "101" || *c.Page.Args[3] != "1" {
		t.Error("withValue must copy, not alias, the arguments")
	}
}

func TestShape(t *testing.T) {
	walked := planNode{NodeType: "Limit", Plans: []planNode{{NodeType: "Nested Loop", Parent: "Outer", Plans: []planNode{
		{NodeType: "Index Scan", Relation: "records", Index: "records_list", Parent: "Outer"},
		{NodeType: "Index Only Scan", Relation: "rfv_num", Index: "rfv_num_pkey", Parent: "Inner"}}}}}
	if s, _ := shape(walked); s != "walked" {
		t.Errorf("walked plan: %s", s)
	}
	drivenP := planNode{NodeType: "Limit", Plans: []planNode{{NodeType: "Nested Loop", Parent: "Outer", Plans: []planNode{
		{NodeType: "HashAggregate", Parent: "Outer", Plans: []planNode{{NodeType: "Index Only Scan", Relation: "rfv_num", Index: "rfv_num_value", Parent: "Outer"}}},
		{NodeType: "Index Scan", Relation: "records", Parent: "Inner"}}}}}
	if s, _ := shape(drivenP); s != "driven" {
		t.Errorf("driven plan: %s", s)
	}
}
