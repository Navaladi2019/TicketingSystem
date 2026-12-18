# RFC-047 U4 / B3 spike (Postgres & Data Modeling Specialist, round 1)

PostgreSQL 16.10, every migration on `main` 49825d945 applied by the real migrator. Functional check on 1,111 `org_units`, not a timing run. Results are in [../../critique/postgres-round1.md](../../critique/postgres-round1.md) (B2, B3). Stored as Markdown so the docs module never compiles it.

```go
//go:build integration

package dbtest

// RFC-047 critique round 1 spike (Postgres & Data Modeling Specialist).
// Throwaway: not for commit. Run:
//   NAVA_TEST_PG_URL=... go test -tags integration -count=1 -run TestRFC047Spike -v ./internal/db/dbtest/

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestRFC047Spike(t *testing.T) {
	ctx := context.Background()
	migratedCluster(t)
	cfg := superConfig(t)
	cfg.Database = "nava"
	su := connect(t, cfg)

	var ver string
	_ = su.QueryRow(ctx, "SHOW server_version").Scan(&ver)
	t.Logf("SERVER %s", ver)

	// A. FK graph over public tables.
	rows, err := su.Query(ctx, `
SELECT c.conrelid::regclass::text, c.confrelid::regclass::text, c.conname,
       c.confdeltype::text, c.condeferrable
FROM pg_constraint c
JOIN pg_class r ON r.oid = c.conrelid
WHERE c.contype = 'f' AND c.connamespace = 'public'::regnamespace
  AND c.conparentid = 0
ORDER BY 1, 2, 3`)
	if err != nil {
		t.Fatal(err)
	}
	type fk struct{ child, parent, name, del string; deferrable bool }
	var fks []fk
	for rows.Next() {
		var f fk
		if err := rows.Scan(&f.child, &f.parent, &f.name, &f.del, &f.deferrable); err != nil {
			t.Fatal(err)
		}
		fks = append(fks, f)
	}
	rows.Close()
	tables := map[string]bool{}
	edges := map[string]map[string]bool{} // child -> parents
	for _, f := range fks {
		tables[f.child], tables[f.parent] = true, true
		if f.child == f.parent {
			t.Logf("SELF-FK %s %s on_delete=%s deferrable=%v", f.child, f.name, f.del, f.deferrable)
			continue
		}
		if f.del == "c" || f.del == "n" || f.del == "d" {
			t.Logf("ACTION-FK %s -> %s %s on_delete=%s", f.child, f.parent, f.name, f.del)
		}
		if edges[f.child] == nil {
			edges[f.child] = map[string]bool{}
		}
		edges[f.child][f.parent] = true
	}
	// Delete order: a table goes when no remaining table references it.
	referencedBy := map[string]int{}
	for c, ps := range edges {
		_ = c
		for p := range ps {
			referencedBy[p]++
		}
	}
	var order []string
	done := map[string]bool{}
	for len(done) < len(tables) {
		var ready []string
		for tb := range tables {
			if !done[tb] && referencedBy[tb] == 0 {
				ready = append(ready, tb)
			}
		}
		if len(ready) == 0 {
			var left []string
			for tb := range tables {
				if !done[tb] {
					left = append(left, tb)
				}
			}
			sort.Strings(left)
			t.Logf("CYCLE among: %s", strings.Join(left, ", "))
			break
		}
		sort.Strings(ready)
		for _, tb := range ready {
			done[tb] = true
			order = append(order, tb)
			for p := range edges[tb] {
				referencedBy[p]--
			}
		}
	}
	t.Logf("DELETE-ORDER (%d tables): %s", len(order), strings.Join(order, " > "))
	for p := range edges["audit_log"] {
		t.Logf("AUDIT_LOG-PARENT %s", p)
	}

	// tenants columns today.
	var cols string
	_ = su.QueryRow(ctx, `SELECT string_agg(attname || ':' || format_type(atttypid, atttypmod) ||
	   CASE WHEN attnotnull THEN ' NOT NULL' ELSE '' END ||
	   CASE WHEN atthasdef THEN ' DEFAULT' ELSE '' END, ', ' ORDER BY attnum)
	   FROM pg_attribute WHERE attrelid = 'tenants'::regclass AND attnum > 0 AND NOT attisdropped`).Scan(&cols)
	t.Logf("TENANTS-COLUMNS %s", cols)

	// B. U4: self-referencing NO ACTION FK (org_units) under batched delete.
	tenant := uuid.New()
	exec(t, su, "SET session_replication_role = replica")
	exec(t, su, "INSERT INTO tenants (id, state) VALUES ($1, 'active')", tenant)
	exec(t, su, "RESET session_replication_role")
	var ouCols string
	_ = su.QueryRow(ctx, `SELECT string_agg(attname || CASE WHEN attnotnull AND NOT atthasdef THEN '!' ELSE '' END, ',' ORDER BY attnum)
	  FROM pg_attribute WHERE attrelid='org_units'::regclass AND attnum>0 AND NOT attisdropped`).Scan(&ouCols)
	t.Logf("ORG_UNITS-COLUMNS %s", ouCols)

	seed := func() int {
		exec(t, su, "DELETE FROM org_units WHERE tenant_id = $1", tenant)
		// 1 root, fan-out 10, depth 4: 1+10+100+1000 = 1111 units.
		exec(t, su, `
WITH RECURSIVE tree(id, parent_id, depth) AS (
  SELECT gen_random_uuid(), NULL::uuid, 0
  UNION ALL
  SELECT gen_random_uuid(), t.id, t.depth + 1 FROM tree t, generate_series(1, 10) WHERE t.depth < 3
)
INSERT INTO org_units (tenant_id, id, parent_id, keycloak_group_id, name)
SELECT $1, id, parent_id, 'kc-' || id, 'u' FROM tree`, tenant)
		var n int
		_ = su.QueryRow(ctx, "SELECT count(*) FROM org_units WHERE tenant_id=$1", tenant).Scan(&n)
		return n
	}
	n := seed()
	t.Logf("U4 seeded org_units=%d", n)

	// B1: arbitrary batch (by primary key order), as the RFC's "batches of 5,000" would pick.
	_, err = su.Exec(ctx, `DELETE FROM org_units WHERE (tenant_id, id) IN
	  (SELECT tenant_id, id FROM org_units WHERE tenant_id=$1 ORDER BY id LIMIT 200)`, tenant)
	t.Logf("U4-B1 arbitrary batch of 200: sqlstate=%s err=%v", sqlState(err), err)

	// B2: leaves-first batches.
	stmts := 0
	for {
		tag, err := su.Exec(ctx, `DELETE FROM org_units o WHERE (o.tenant_id, o.id) IN
		  (SELECT c.tenant_id, c.id FROM org_units c WHERE c.tenant_id=$1
		     AND NOT EXISTS (SELECT 1 FROM org_units k WHERE k.tenant_id=c.tenant_id AND k.parent_id=c.id)
		   LIMIT 200)`, tenant)
		if err != nil {
			t.Fatalf("U4-B2: %v", err)
		}
		stmts++
		if tag.RowsAffected() == 0 {
			break
		}
	}
	t.Logf("U4-B2 leaves-first batches of <=200: ok, %d statements", stmts)

	// B3: one statement for the whole tenant.
	seed()
	_, err = su.Exec(ctx, "DELETE FROM org_units WHERE tenant_id=$1", tenant)
	t.Logf("U4-B3 one statement: sqlstate=%s err=%v", sqlState(err), err)

	// B4: detach (parent_id = NULL) then arbitrary batches.
	seed()
	_, err = su.Exec(ctx, "UPDATE org_units SET parent_id = NULL WHERE tenant_id=$1 AND parent_id IS NOT NULL", tenant)
	t.Logf("U4-B4 detach: sqlstate=%s err=%v", sqlState(err), err)
	if err == nil {
		_, err = su.Exec(ctx, `DELETE FROM org_units WHERE (tenant_id, id) IN
		  (SELECT tenant_id, id FROM org_units WHERE tenant_id=$1 ORDER BY id LIMIT 200)`, tenant)
		t.Logf("U4-B4 arbitrary batch after detach: sqlstate=%s err=%v", sqlState(err), err)
	}
	exec(t, su, "DELETE FROM org_units WHERE tenant_id=$1", tenant)

	// C. Platform commit check needs SELECT on platform_audit_log (SECURITY INVOKER).
	exec(t, su, "SET session_replication_role = replica")
	exec(t, su, "INSERT INTO tenant_email_domain (tenant_id, domain) VALUES ($1, 'spike-a.example'), ($1, 'spike-b.example')", tenant)
	exec(t, su, "RESET session_replication_role")
	exec(t, su, "DROP ROLE IF EXISTS spike_offboard")
	exec(t, su, "CREATE ROLE spike_offboard LOGIN PASSWORD 'spike-pw'")
	exec(t, su, "GRANT CONNECT ON DATABASE nava TO spike_offboard")
	exec(t, su, "GRANT USAGE ON SCHEMA public TO spike_offboard")
	exec(t, su, "GRANT SELECT, DELETE ON tenant_email_domain TO spike_offboard")
	exec(t, su, `CREATE POLICY spike_ted ON tenant_email_domain FOR ALL TO spike_offboard
	  USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)`)
	exec(t, su, "GRANT INSERT ON platform_audit_log TO spike_offboard")
	exec(t, su, "CREATE POLICY spike_pal_ins ON platform_audit_log FOR INSERT TO spike_offboard WITH CHECK (true)")

	rc := *cfg
	rcfg := rc.Copy()
	rcfg.User, rcfg.Password = "spike_offboard", "spike-pw"
	ro := connect(t, rcfg)
	try := func(label, domain string) {
		tx, err := ro.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", tenant.String())
		if err == nil {
			_, err = tx.Exec(ctx, `INSERT INTO platform_audit_log (id, action, subject_type, subject_key, actor_system, source, request_id, detail)
			  VALUES (gen_random_uuid(), 'delete', 'tenant', $1, 'nava-offboard', 'system', NULL, '{"table":"tenant_email_domain"}')`, tenant.String())
		}
		if err == nil {
			_, err = tx.Exec(ctx, "DELETE FROM tenant_email_domain WHERE domain = $1", domain)
		}
		if err == nil {
			err = tx.Commit(ctx)
		} else {
			_ = tx.Rollback(ctx)
		}
		t.Logf("%s: sqlstate=%s err=%v", label, sqlState(err), err)
	}
	try("C1 INSERT-only on platform_audit_log, delete domain", "spike-a.example")
	exec(t, su, "GRANT SELECT ON platform_audit_log TO spike_offboard")
	exec(t, su, "CREATE POLICY spike_pal_sel ON platform_audit_log FOR SELECT TO spike_offboard USING (txid = pg_current_xact_id())")
	try("C2 + SELECT USING (txid = pg_current_xact_id())", "spike-b.example")
	var own, all int
	_ = ro.QueryRow(ctx, "SELECT count(*) FROM platform_audit_log").Scan(&own)
	_ = su.QueryRow(ctx, "SELECT count(*) FROM platform_audit_log").Scan(&all)
	t.Logf("C3 rows visible to spike_offboard outside its txn=%d (superuser sees %d)", own, all)
	ro.Close(ctx)
	_ = fmt.Sprint
	_ = pgx.Identifier{}
}

```
