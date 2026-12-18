# RFC-047 U4 spike (Technical Architect, round 1)

Self-referencing foreign keys under batched deletes, PostgreSQL 16.10. Semantics only, nothing timed.



**Hypothesis:** self-FK rows can be deleted in arbitrary batches of N. **Pass:** arbitrary batches succeed. **Result: FAIL.** Arbitrary batches fail; whole-tenant and leaves-first batches pass, for both NO ACTION and RESTRICT.

Setup: `docker run --rm postgres:16.10` (PostgreSQL 16.10, Debian 16.10-1.pgdg13+1, x86_64), 2 tenants × 10-row parent chains. This checks semantics only; nothing was timed.

```sql
CREATE TABLE t_na (tenant_id int, id int, parent_id int, PRIMARY KEY (tenant_id,id),
  FOREIGN KEY (tenant_id,parent_id) REFERENCES t_na(tenant_id,id));
CREATE TABLE t_re (tenant_id int, id int, parent_id int, PRIMARY KEY (tenant_id,id),
  FOREIGN KEY (tenant_id,parent_id) REFERENCES t_re(tenant_id,id) ON DELETE RESTRICT);
INSERT INTO t_na SELECT t, g, NULLIF(g-1,0) FROM generate_series(1,2) t, generate_series(1,10) g;
INSERT INTO t_re SELECT * FROM t_na;
-- A1/A2: BEGIN; DELETE FROM t_na|t_re WHERE tenant_id=1; ROLLBACK;
-- B1/B2: DELETE ... WHERE (tenant_id,id) IN (SELECT ... WHERE tenant_id=1 ORDER BY id LIMIT 5)
-- C1/C2: twice: WITH RECURSIVE d AS (roots dep 0 UNION ALL children dep+1)
--        DELETE ... WHERE tenant_id=1 AND id IN (SELECT id FROM d ORDER BY dep DESC LIMIT 5)
-- D:     SET CONSTRAINTS ALL DEFERRED; then B1
```

```
== A1 NO ACTION, one statement for the whole tenant      -> ok
== A2 RESTRICT, one statement for the whole tenant       -> ok
== B1 NO ACTION, batch parents first, limit 5
ERROR:  update or delete on table "t_na" violates foreign key constraint "t_na_tenant_id_parent_id_fkey" on table "t_na"
DETAIL:  Key (tenant_id, id)=(1, 5) is still referenced from table "t_na".
== B2 RESTRICT, batch parents first, limit 5
ERROR:  update or delete on table "t_re" violates foreign key constraint "t_re_tenant_id_parent_id_fkey" on table "t_re"
DETAIL:  Key (tenant_id, id)=(1, 5) is still referenced from table "t_re".
== C1 NO ACTION, leaves-first batches   left_t1 = 0
== C2 RESTRICT, leaves-first batches    left_t1 = 0
== D  SET CONSTRAINTS ALL DEFERRED + B1 -> same 23503 (FK is NOT DEFERRABLE)
== E  tenant 2 untouched: 1|10, 2|10
```
Rerun: start `postgres:16.10` and pipe the script into `psql -U postgres -X -q`.

