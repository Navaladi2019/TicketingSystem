//go:build integration

package dbtest

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
)

// TICK-1292: the row ACL renders a group grant as a two-valued leaf,
// "(r.assignment_group_id IS NOT NULL AND r.assignment_group_id = $n)"
// (internal/authz, ADR-010 D5). Planned per column, the two conjuncts are
// multiplied as if independent, so a group of 5% on a table where 95% of the
// rows have no group is estimated at 0.05 * 0.05 = 0.25% of the type: 1,000
// rows for the 20,137 of Alice's group in the S21 seed. With that estimate the
// AND-filter page walks the whole group (records_list_group, 12k buffers)
// and only then semi-joins the 556 due_at side rows.
//
// records_acl_group_mcv, an MCV list on (tenant_id, entity_definition_id,
// assignment_group_id), evaluates every clause on those columns against each
// list item together, so the redundant IS NOT NULL is no longer counted twice.
// The page then reads the side rows first and probes records_pkey.
//
// The rows are written and analysed in one superuser transaction that rolls
// back, as in TestP336dGroupStateFilterIsIndexCond, at 1/10 of the S21 shape:
// 40,000 records, 5% in one group and the rest with no group, one due_at side
// row each, 0.14% of them before the cutoff.
func TestTICK1292GroupACLEstimateAndPage(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	ctx := context.Background()

	if got := queryString(t, super, `SELECT coalesce((SELECT x.stxname || ':' || array_to_string(x.stxkind, '') || ':' ||
			(SELECT string_agg(a.attname, ',' ORDER BY k.ord) FROM unnest(x.stxkeys) WITH ORDINALITY k(attnum, ord)
			 JOIN pg_attribute a ON a.attrelid = x.stxrelid AND a.attnum = k.attnum)
		FROM pg_statistic_ext x WHERE x.stxrelid = 'records'::regclass AND x.stxname = 'records_acl_group_mcv'), '')`); got !=
		"records_acl_group_mcv:m:tenant_id,entity_definition_id,assignment_group_id" {
		t.Errorf("records_acl_group_mcv = %q, want an mcv statistic on tenant_id,entity_definition_id,assignment_group_id", got)
	}

	tx, err := super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	const (
		group = "0190a000-0000-7000-8000-00000000129a"
		field = "0190a000-0000-7000-8000-00000000129f"
	)
	for _, s := range []string{
		"SET LOCAL session_replication_role = replica",
		fmt.Sprintf(`INSERT INTO records (tenant_id, id, entity_definition_id, schema_version, number, state, assignment_group_id, created_by, updated_at)
			SELECT '%[1]s', md5('r/' || g)::uuid, '%[1]s', 1, 'TCK' || lpad(g::text, 7, '0'), 'new',
			       CASE WHEN g %% 20 = 0 THEN '%[2]s'::uuid END, '%[1]s', now() - g * interval '1 minute'
			FROM generate_series(1, 40000) g`, tenantA, group),
		fmt.Sprintf(`INSERT INTO rfv_ts (tenant_id, field_id, record_id, ord, value)
			SELECT '%[1]s', '%[2]s', md5('r/' || g)::uuid, 0,
			       CASE WHEN g %% 701 = 0 THEN timestamptz '2025-06-01' ELSE timestamptz '2027-06-01' END
			FROM generate_series(1, 40000) g`, tenantA, field),
		"ANALYZE records", "ANALYZE rfv_ts",
		"SET LOCAL ROLE nava_app",
		fmt.Sprintf("SELECT set_config('app.tenant_id', '%s', true)", tenantA),
	} {
		if _, err := tx.Exec(ctx, s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	acl := fmt.Sprintf(`r.tenant_id = '%s' AND r.entity_definition_id = '%s'
		AND (r.assignment_group_id IS NOT NULL AND r.assignment_group_id = '%s'::uuid)`, tenantA, tenantA, group)

	// 2,000 rows are in the group. Unpatched, the planner says 100.
	var raw string
	if err := tx.QueryRow(ctx, "EXPLAIN (FORMAT JSON) SELECT 1 FROM records r WHERE "+acl).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if rows := planRows(t, raw); rows < 1000 || rows > 4000 {
		t.Errorf("group ACL scan estimated at %.0f rows, want within 2x of the 2,000 it reads", rows)
	}

	// The AND page as the D7 data filter renders it (one EXISTS per side
	// table), full rows, first page.
	page := `SELECT r.* FROM records r WHERE ` + acl + fmt.Sprintf(`
		AND EXISTS (SELECT 1 FROM rfv_ts v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id
		            AND v.field_id = '%s' AND v.value < '2026-01-01')
		ORDER BY r.updated_at DESC, r.id DESC LIMIT 51`, field)
	if err := tx.QueryRow(ctx, "EXPLAIN (FORMAT JSON) "+page).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	_, indexes, err := planNodes(raw)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(indexes, "records_list_group") || !slices.Contains(indexes, "rfv_ts_value") || !slices.Contains(indexes, "records_pkey") {
		t.Errorf("AND page reads %v, want rfv_ts_value then records_pkey, not the whole group on records_list_group", indexes)
	}
}

// planRows is the planner's row estimate for the plan's top node.
func planRows(t *testing.T, raw string) float64 {
	t.Helper()
	var doc []struct {
		Plan struct {
			Rows float64 `json:"Plan Rows"`
		} `json:"Plan"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil || len(doc) == 0 {
		t.Fatalf("plan %s: %v", raw, err)
	}
	return doc[0].Plan.Rows
}
