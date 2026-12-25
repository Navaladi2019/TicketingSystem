# rfc-050-postgres-checks.txt

````text
# TICK-1563 critique checks. Throwaway, not a benchmark: 20,000 runs, 1 session, 2 CPUs, postgres:16.10, shared host. Timings are not evidence.
# Part A's HOT counters in a.sql are void (statistics cached in the procedure); use c.sh.

######## a.sql
\set ON_ERROR_STOP on
\pset pager off
SET client_min_messages=warning;
CREATE ROLE own; CREATE ROLE w; CREATE ROLE p; GRANT CREATE,USAGE ON SCHEMA public TO own; GRANT USAGE ON SCHEMA public TO w,p;
SET ROLE own;
CREATE FUNCTION u7(ts timestamptz) RETURNS uuid LANGUAGE sql VOLATILE AS $$ SELECT (lpad(to_hex((extract(epoch FROM ts)*1000)::bigint),12,'0')||'7'||substr(md5(random()::text),1,3)||'8'||substr(md5(random()::text),1,15))::uuid $$;
CREATE TABLE records(tenant_id uuid,id uuid,grp int,pad text,PRIMARY KEY(tenant_id,id));
CREATE TABLE workflow_ref(tenant_id uuid NOT NULL,outbox_id uuid NOT NULL,record_id uuid NOT NULL,kind text NOT NULL,created_at timestamptz NOT NULL DEFAULT now(),closed_at timestamptz,record_changed_signal_id uuid,
 step_id uuid,cause uuid,wait_until timestamptz,definition_version_id uuid,signal_taken_seq bigint NOT NULL DEFAULT 0,position_tracked bool NOT NULL DEFAULT true,
 definition_id uuid,outcome text,walk_scheduled_at timestamptz,walk_attempt int, PRIMARY KEY(tenant_id,outbox_id));
CREATE INDEX workflow_ref_record ON workflow_ref(tenant_id,record_id,kind,created_at DESC);
CREATE INDEX workflow_ref_purge_closed ON workflow_ref(closed_at) WHERE closed_at IS NOT NULL;
CREATE INDEX workflow_ref_waiting ON workflow_ref(tenant_id,record_id) WHERE closed_at IS NULL AND record_changed_signal_id IS NOT NULL;
CREATE TABLE step_log(tenant_id uuid NOT NULL,run_id uuid NOT NULL,step_id uuid NOT NULL,event text NOT NULL,walk_step_id uuid NOT NULL,at timestamptz NOT NULL DEFAULT now(),next_step_id uuid,error_code text,
 PRIMARY KEY(tenant_id,run_id,step_id,event), FOREIGN KEY(tenant_id,run_id) REFERENCES workflow_ref ON DELETE CASCADE);
CREATE TABLE walk_log(tenant_id uuid NOT NULL,run_id uuid NOT NULL,walk_step_id uuid NOT NULL,at timestamptz NOT NULL DEFAULT now(),from_step_id uuid,from_exit text,steps uuid[] NOT NULL,
 PRIMARY KEY(tenant_id,run_id,walk_step_id), FOREIGN KEY(tenant_id,run_id) REFERENCES workflow_ref ON DELETE CASCADE);
RESET ROLE;
-- 1 tenant, 20,000 runs (6,000 open), 8 steps a run in 4 walks of 2 steps
SELECT gen_random_uuid() t, gen_random_uuid() d \gset
CREATE TEMP TABLE st AS SELECT n, gen_random_uuid() id FROM generate_series(1,8) n;
CREATE TEMP TABLE run AS SELECT i, u7(now()-(20000-i)*interval '2 min') id, gen_random_uuid() rec FROM generate_series(1,20000) i;
INSERT INTO records SELECT :'t',rec,i%3,repeat('x',400) FROM run;
INSERT INTO workflow_ref(tenant_id,outbox_id,record_id,kind,created_at,closed_at,step_id,definition_version_id,definition_id,outcome)
 SELECT :'t',id,rec,'nava.interpreter',now()-(20000-i)*interval '2 min',CASE WHEN i%10<7 THEN now()-(20000-i)*interval '2 min'+interval '1h' END,
 (SELECT s.id FROM st s WHERE n=CASE WHEN i%100<97 THEN 2 ELSE 4 END),:'d',:'d',CASE WHEN i%10<7 THEN CASE WHEN i%50=0 THEN 'failed' ELSE 'completed' END END FROM run;
INSERT INTO step_log SELECT :'t',r.id,s.id,e,(SELECT id FROM st x WHERE x.n=s.n-(s.n-1)%2),now(),s.id,NULL FROM run r,st s,unnest(ARRAY['entered','done']) e ORDER BY s.n, r.i;
INSERT INTO walk_log SELECT :'t',r.id,s.id,now(),s.id,'next',ARRAY[s.id,(SELECT id FROM st x WHERE x.n=s.n+1)] FROM run r,st s WHERE s.n%2=1 ORDER BY s.n,r.i;
VACUUM ANALYZE;
\echo == size per run, bytes
SELECT c, pg_table_size(c)/20000 heap, pg_indexes_size(c)/20000 idx, pg_total_relation_size(c)/20000 total FROM unnest(ARRAY['step_log','walk_log']::regclass[]) c;
\echo == A: position update, HOT share of 5000 updates, without a step index / with step in the index / with a step-free index
CREATE PROCEDURE upd(lbl text) LANGUAGE plpgsql AS $$ DECLARE a bigint;b bigint;c bigint;d2 bigint;l pg_lsn; BEGIN
 PERFORM pg_stat_force_next_flush(); COMMIT; SELECT n_tup_upd,n_tup_hot_upd INTO a,b FROM pg_stat_user_tables WHERE relname='workflow_ref'; COMMIT;
 l:=pg_current_wal_insert_lsn();
 UPDATE workflow_ref SET step_id=gen_random_uuid(),wait_until=now() WHERE outbox_id IN (SELECT outbox_id FROM workflow_ref WHERE closed_at IS NULL ORDER BY record_id LIMIT 5000);
 RAISE WARNING '% WAL bytes per update %',lbl,(pg_current_wal_insert_lsn()-l)/5000;
 PERFORM pg_stat_force_next_flush(); COMMIT; SELECT n_tup_upd,n_tup_hot_upd INTO c,d2 FROM pg_stat_user_tables WHERE relname='workflow_ref';
 RAISE WARNING '% updates % hot %',lbl,c-a,d2-b; END $$;
ALTER TABLE workflow_ref SET (fillfactor=50, autovacuum_enabled=off); VACUUM FULL workflow_ref; CHECKPOINT;
CREATE TABLE keep AS SELECT outbox_id o, step_id s FROM workflow_ref;
CALL upd('no board index');
UPDATE workflow_ref SET step_id=s FROM keep WHERE o=outbox_id; VACUUM FULL workflow_ref; CREATE INDEX b_step ON workflow_ref(tenant_id,definition_id,step_id,outbox_id) WHERE closed_at IS NULL; CHECKPOINT;
CALL upd('step in index');
DROP INDEX b_step; UPDATE workflow_ref SET step_id=s FROM keep WHERE o=outbox_id; VACUUM FULL workflow_ref; CREATE INDEX b_free ON workflow_ref(tenant_id,definition_id,outbox_id) WHERE closed_at IS NULL OR outcome='failed'; CHECKPOINT;
CALL upd('step-free index');
UPDATE workflow_ref SET step_id=s FROM keep WHERE o=outbox_id; VACUUM FULL workflow_ref; VACUUM ANALYZE workflow_ref;
CREATE INDEX b_step ON workflow_ref(tenant_id,definition_id,step_id,outbox_id) WHERE closed_at IS NULL OR outcome='failed';
CREATE INDEX b_openonly ON workflow_ref(tenant_id,definition_id,step_id) WHERE closed_at IS NULL;
VACUUM ANALYZE; SET max_parallel_workers_per_gather=0; SET jit=off;
\echo == index sizes
SELECT relname,pg_relation_size(oid) FROM pg_class WHERE relname LIKE 'b\_%';
\echo == B1: failed runs with the open-only index (others hidden)
BEGIN; DROP INDEX b_step; DROP INDEX b_free;
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) SELECT step_id,count(*) FROM workflow_ref WHERE tenant_id=:'t' AND definition_id=:'d' AND (closed_at IS NULL OR outcome='failed') GROUP BY 1; ROLLBACK;
\echo == B2: counts, reader sees 1 group of 3
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) SELECT f.step_id,count(*) FROM workflow_ref f JOIN records r ON r.tenant_id=f.tenant_id AND r.id=f.record_id WHERE f.tenant_id=:'t' AND f.definition_id=:'d' AND (f.closed_at IS NULL OR f.outcome='failed') AND r.grp=1 GROUP BY 1;
\echo == B3: page of 50 of the rare step, step index, then step-free
SELECT id s4 FROM st WHERE n=4 \gset
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) SELECT f.outbox_id FROM workflow_ref f JOIN records r ON r.tenant_id=f.tenant_id AND r.id=f.record_id WHERE f.tenant_id=:'t' AND f.definition_id=:'d' AND f.step_id=:'s4' AND (f.closed_at IS NULL OR f.outcome='failed') AND r.grp=1 ORDER BY f.outbox_id LIMIT 50;
BEGIN; DROP INDEX b_step; DROP INDEX b_openonly;
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) SELECT f.outbox_id FROM workflow_ref f JOIN records r ON r.tenant_id=f.tenant_id AND r.id=f.record_id WHERE f.tenant_id=:'t' AND f.definition_id=:'d' AND f.step_id=:'s4' AND (f.closed_at IS NULL OR f.outcome='failed') AND r.grp=1 ORDER BY f.outbox_id LIMIT 50; ROLLBACK;
\echo == C: run page
SELECT id r1 FROM run WHERE i=777 \gset
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) SELECT * FROM step_log WHERE tenant_id=:'t' AND run_id=:'r1';
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) SELECT * FROM walk_log WHERE tenant_id=:'t' AND run_id=:'r1';
\echo == D: cascade under FORCE RLS, purge role has no grant or policy on walk_log
SET ROLE own;
ALTER TABLE walk_log ENABLE ROW LEVEL SECURITY; ALTER TABLE walk_log FORCE ROW LEVEL SECURITY; ALTER TABLE workflow_ref ENABLE ROW LEVEL SECURITY; ALTER TABLE workflow_ref FORCE ROW LEVEL SECURITY;
CREATE POLICY ps ON workflow_ref FOR SELECT TO p USING (closed_at < now()); CREATE POLICY pd ON workflow_ref FOR DELETE TO p USING (closed_at < now()-interval '1h');
CREATE POLICY wl ON walk_log TO w USING (tenant_id=current_setting('app.t')::uuid) WITH CHECK (tenant_id=current_setting('app.t')::uuid);
GRANT SELECT(tenant_id,outbox_id,closed_at),DELETE ON workflow_ref TO p; RESET ROLE;
SELECT count(*) walk_rows, count(DISTINCT run_id) runs FROM walk_log;
SET ROLE p; WITH x AS (DELETE FROM workflow_ref WHERE (tenant_id,outbox_id) IN (SELECT tenant_id,outbox_id FROM workflow_ref WHERE closed_at<now()-interval '1h' LIMIT 1000) RETURNING 1) SELECT count(*) deleted FROM x;
RESET ROLE;
SELECT count(*) walk_rows, count(DISTINCT run_id) runs FROM walk_log; SELECT count(*) orphans FROM walk_log l WHERE NOT EXISTS (SELECT 1 FROM workflow_ref f WHERE f.outbox_id=l.run_id);

######## a.out
== size per run, bytes
    c     | heap | idx  | total
----------+------+------+-------
 step_log | 2019 | 1557 |  3577
 walk_log |  670 |  410 |  1081
(2 rows)

== A: position update, HOT share of 5000 updates, without a step index / with step in the index / with a step-free index
WARNING:  no board index WAL bytes per update 905.1200000000000000
WARNING:  no board index updates 0 hot 0
WARNING:  step in index WAL bytes per update 1761.0272000000000000
WARNING:  step in index updates 0 hot 0
WARNING:  step-free index WAL bytes per update 913.1440000000000000
WARNING:  step-free index updates 0 hot 0
== index sizes
  relname   | pg_relation_size
------------+------------------
 b_free     |           450560
 b_openonly |            65536
 b_step     |           565248
(3 rows)

== B1: failed runs with the open-only index (others hidden)
                                                                                               QUERY PLAN
---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------
 HashAggregate (actual rows=2 loops=1)
   Group Key: step_id
   Batches: 1  Memory Usage: 24kB
   Buffers: shared hit=953
   ->  Seq Scan on workflow_ref (actual rows=6400 loops=1)
         Filter: (((closed_at IS NULL) OR (outcome = 'failed'::text)) AND (tenant_id = '07f14d2c-7698-46d0-82e3-594a2b5479c9'::uuid) AND (definition_id = '305755d2-9d62-4c31-9425-eaae98b9119c'::uuid))
         Rows Removed by Filter: 13600
         Buffers: shared hit=953
 Planning:
   Buffers: shared hit=30
 Planning Time: 1.398 ms
 Execution Time: 8.849 ms
(12 rows)

== B2: counts, reader sees 1 group of 3
                                                                                                     QUERY PLAN
---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------
 HashAggregate (actual rows=2 loops=1)
   Group Key: f.step_id
   Batches: 1  Memory Usage: 24kB
   Buffers: shared hit=2130
   ->  Hash Join (actual rows=2133 loops=1)
         Hash Cond: (r.id = f.record_id)
         Buffers: shared hit=2130
         ->  Seq Scan on records r (actual rows=6667 loops=1)
               Filter: ((tenant_id = '07f14d2c-7698-46d0-82e3-594a2b5479c9'::uuid) AND (grp = 1))
               Rows Removed by Filter: 13333
               Buffers: shared hit=1177
         ->  Hash (actual rows=6400 loops=1)
               Buckets: 8192  Batches: 1  Memory Usage: 564kB
               Buffers: shared hit=953
               ->  Seq Scan on workflow_ref f (actual rows=6400 loops=1)
                     Filter: (((closed_at IS NULL) OR (outcome = 'failed'::text)) AND (tenant_id = '07f14d2c-7698-46d0-82e3-594a2b5479c9'::uuid) AND (definition_id = '305755d2-9d62-4c31-9425-eaae98b9119c'::uuid))
                     Rows Removed by Filter: 13600
                     Buffers: shared hit=953
 Planning:
   Buffers: shared hit=73
 Planning Time: 0.979 ms
 Execution Time: 16.361 ms
(22 rows)

== B3: page of 50 of the rare step, step index, then step-free
                                                                                                       QUERY PLAN
------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------
 Limit (actual rows=50 loops=1)
   Buffers: shared hit=505 read=3
   ->  Nested Loop (actual rows=50 loops=1)
         Buffers: shared hit=505 read=3
         ->  Index Scan using b_step on workflow_ref f (actual rows=150 loops=1)
               Index Cond: ((tenant_id = '07f14d2c-7698-46d0-82e3-594a2b5479c9'::uuid) AND (definition_id = '305755d2-9d62-4c31-9425-eaae98b9119c'::uuid) AND (step_id = '8a770718-2d80-455c-8b81-e2a8856b7f90'::uuid))
               Buffers: shared hit=55 read=3
         ->  Index Scan using records_pkey on records r (actual rows=0 loops=150)
               Index Cond: ((tenant_id = '07f14d2c-7698-46d0-82e3-594a2b5479c9'::uuid) AND (id = f.record_id))
               Filter: (grp = 1)
               Rows Removed by Filter: 1
               Buffers: shared hit=450
 Planning:
   Buffers: shared hit=4
 Planning Time: 0.327 ms
 Execution Time: 0.761 ms
(16 rows)

                                                                                                                                    QUERY PLAN
----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------
 Limit (actual rows=50 loops=1)
   Buffers: shared hit=2753
   ->  Sort (actual rows=50 loops=1)
         Sort Key: f.outbox_id
         Sort Method: top-N heapsort  Memory: 26kB
         Buffers: shared hit=2753
         ->  Nested Loop (actual rows=200 loops=1)
               Buffers: shared hit=2753
               ->  Seq Scan on workflow_ref f (actual rows=600 loops=1)
                     Filter: (((closed_at IS NULL) OR (outcome = 'failed'::text)) AND (tenant_id = '07f14d2c-7698-46d0-82e3-594a2b5479c9'::uuid) AND (definition_id = '305755d2-9d62-4c31-9425-eaae98b9119c'::uuid) AND (step_id = '8a770718-2d80-455c-8b81-e2a8856b7f90'::uuid))
                     Rows Removed by Filter: 19400
                     Buffers: shared hit=953
               ->  Index Scan using records_pkey on records r (actual rows=0 loops=600)
                     Index Cond: ((tenant_id = '07f14d2c-7698-46d0-82e3-594a2b5479c9'::uuid) AND (id = f.record_id))
                     Filter: (grp = 1)
                     Rows Removed by Filter: 1
                     Buffers: shared hit=1800
 Planning:
   Buffers: shared hit=10
 Planning Time: 0.321 ms
 Execution Time: 7.917 ms
(21 rows)

== C: run page
                                                               QUERY PLAN
----------------------------------------------------------------------------------------------------------------------------------------
 Index Scan using step_log_pkey on step_log (actual rows=16 loops=1)
   Index Cond: ((tenant_id = '07f14d2c-7698-46d0-82e3-594a2b5479c9'::uuid) AND (run_id = '01a2232c-78ec-745b-8b54-21c6c564e098'::uuid))
   Buffers: shared hit=11
 Planning:
   Buffers: shared hit=27
 Planning Time: 0.206 ms
 Execution Time: 0.052 ms
(7 rows)

                                                               QUERY PLAN
----------------------------------------------------------------------------------------------------------------------------------------
 Index Scan using walk_log_pkey on walk_log (actual rows=4 loops=1)
   Index Cond: ((tenant_id = '07f14d2c-7698-46d0-82e3-594a2b5479c9'::uuid) AND (run_id = '01a2232c-78ec-745b-8b54-21c6c564e098'::uuid))
   Buffers: shared hit=7
 Planning:
   Buffers: shared hit=24
 Planning Time: 0.407 ms
 Execution Time: 0.061 ms
(7 rows)

== D: cascade under FORCE RLS, purge role has no grant or policy on walk_log
 walk_rows | runs
-----------+-------
     80000 | 20000
(1 row)

 deleted
---------
    1000
(1 row)

 walk_rows | runs
-----------+-------
     76000 | 19000
(1 row)

 orphans
---------
       0
(1 row)


######## b.sql
\pset pager off
\set VERBOSITY terse
TRUNCATE step_log, walk_log, workflow_ref; ALTER TABLE workflow_ref NO FORCE ROW LEVEL SECURITY;
\set t 00000000-0000-0000-0000-00000000000a
\set r 00000000-0000-0000-0000-0000000000f1
\set c 00000000-0000-0000-0000-0000000000c1
\set w 00000000-0000-0000-0000-0000000000d1
\set x 00000000-0000-0000-0000-0000000000d2
\set n 00000000-0000-0000-0000-0000000000e1
INSERT INTO workflow_ref(tenant_id,outbox_id,record_id,kind) VALUES(:'t',:'r',gen_random_uuid(),'nava.interpreter');
\echo == E1: D6 key; walk c->w commits, continue-as-new walks again from w
INSERT INTO step_log(tenant_id,run_id,step_id,event,walk_step_id) VALUES(:'t',:'r',:'c','entered',:'c'),(:'t',:'r',:'w','entered',:'c');
BEGIN; DELETE FROM step_log WHERE tenant_id=:'t' AND run_id=:'r' AND walk_step_id=:'w';
INSERT INTO step_log(tenant_id,run_id,step_id,event,walk_step_id) VALUES(:'t',:'r',:'w','entered',:'w'); ROLLBACK;
\echo == E2: fence. Statement refuses an older attempt (same walk) and an older walk
PREPARE pos(uuid,timestamptz,int) AS UPDATE workflow_ref SET step_id=$1,walk_scheduled_at=$2,walk_attempt=$3 WHERE tenant_id='00000000-0000-0000-0000-00000000000a' AND outbox_id='00000000-0000-0000-0000-0000000000f1' AND closed_at IS NULL AND (walk_scheduled_at IS NULL OR (walk_scheduled_at,walk_attempt)<=($2,$3));
\echo attempt 2 commits x, then late attempt 1 tries w
EXECUTE pos(:'x','2026-12-25 10:00:00Z',2);
EXECUTE pos(:'w','2026-12-25 10:00:00Z',1);
\echo next walk, then late attempt 3 of the first; then a re-run after suspension: later schedule, attempt 1
EXECUTE pos(:'n','2026-12-25 10:01:00Z',1);
EXECUTE pos(:'w','2026-12-25 10:00:00Z',3);
EXECUTE pos(:'n','2026-12-25 10:02:00Z',1);
SELECT right(step_id::text,2) step FROM workflow_ref;
\echo == E3: walk row upsert; repeat takes the other branch
PREPARE wl(uuid[]) AS INSERT INTO walk_log(tenant_id,run_id,walk_step_id,steps) VALUES('00000000-0000-0000-0000-00000000000a','00000000-0000-0000-0000-0000000000f1','00000000-0000-0000-0000-0000000000c1',$1) ON CONFLICT (tenant_id,run_id,walk_step_id) DO UPDATE SET steps=EXCLUDED.steps;
EXECUTE wl(ARRAY[:'c',:'w']::uuid[]); EXECUTE wl(ARRAY[:'c',:'x']::uuid[]);
SELECT count(*), max(right(steps[2]::text,2)) second_step FROM walk_log;
\echo == E4: rows of one walk share their time
SELECT count(*) nrows,count(DISTINCT at) times FROM step_log;
SELECT version();

######## b.out
Pager usage is off.
TRUNCATE TABLE
ALTER TABLE
INSERT 0 1
== E1: D6 key; walk c->w commits, continue-as-new walks again from w
INSERT 0 2
BEGIN
DELETE 0
ERROR:  duplicate key value violates unique constraint "step_log_pkey"
ROLLBACK
== E2: fence. Statement refuses an older attempt (same walk) and an older walk
PREPARE
attempt 2 commits x, then late attempt 1 tries w
UPDATE 1
UPDATE 0
next walk, then late attempt 3 of the first; then a re-run after suspension: later schedule, attempt 1
UPDATE 1
UPDATE 0
UPDATE 1
 step
------
 e1
(1 row)

== E3: walk row upsert; repeat takes the other branch
PREPARE
INSERT 0 1
INSERT 0 1
 count | second_step
-------+-------------
     1 | d2
(1 row)

== E4: rows of one walk share their time
 nrows | times
-------+-------
     2 |     1
(1 row)

                                                       version
----------------------------------------------------------------------------------------------------------------------
 PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
(1 row)


######## c.sh
q(){ docker exec -i crit1563-pg psql -X -At -q -U postgres "$@"; }
q -c "ALTER SYSTEM SET full_page_writes=off" -c "ALTER SYSTEM SET autovacuum=off" -c "SELECT pg_reload_conf()" >/dev/null
q < a.sql >/dev/null 2>&1   # objects exist; ignore
q <<'S'
TRUNCATE step_log, walk_log, workflow_ref; ALTER TABLE workflow_ref NO FORCE ROW LEVEL SECURITY;
DROP TABLE IF EXISTS src; CREATE TABLE src AS SELECT gen_random_uuid() rec, i FROM generate_series(1,20000) i;
S
t=00000000-0000-0000-0000-00000000000a
for ff in 100 80; do for ix in none step free; do
q <<S
SET client_min_messages=error;
DROP INDEX IF EXISTS b_step; DROP INDEX IF EXISTS b_free; DROP INDEX IF EXISTS b_openonly;
TRUNCATE workflow_ref CASCADE; ALTER TABLE workflow_ref SET (fillfactor=$ff);
INSERT INTO workflow_ref(tenant_id,outbox_id,record_id,kind,definition_id,definition_version_id,step_id,wait_until,walk_scheduled_at,walk_attempt) SELECT '$t',u7(now()+i*interval '1s'),rec,'nava.interpreter','$t','$t',gen_random_uuid(),now(),now(),1 FROM src;
S
[ $ix = step ] && q -c "CREATE INDEX b_step ON workflow_ref(tenant_id,definition_id,step_id,outbox_id) WHERE closed_at IS NULL OR outcome='failed'"
[ $ix = free ] && q -c "CREATE INDEX b_free ON workflow_ref(tenant_id,definition_id,outbox_id) WHERE closed_at IS NULL OR outcome='failed'"
q -c "VACUUM ANALYZE workflow_ref" -c "SELECT pg_stat_reset_single_table_counters('workflow_ref'::regclass)" >/dev/null
l=$(q -c "SELECT pg_current_wal_insert_lsn()")
for r in 1 2 3 4; do q -c "UPDATE workflow_ref f SET step_id=gen_random_uuid(), wait_until=now(), walk_scheduled_at=now() FROM src WHERE f.record_id=src.rec AND src.i%20=$r"; done
w=$(q -c "SELECT (pg_current_wal_insert_lsn()-'$l')/4000")
sleep 1
echo "fillfactor=$ff index=$ix: $(q -F' ' -c "SELECT 'updates',n_tup_upd,'hot',n_tup_hot_upd FROM pg_stat_user_tables WHERE relname='workflow_ref'") wal_bytes_per_update=${w%.*}"
done; done

######## c.sh output
fillfactor=100 index=none: updates 4000 hot 2500 wal_bytes_per_update=328
fillfactor=100 index=step: updates 4000 hot 0 wal_bytes_per_update=804
fillfactor=100 index=free: updates 4000 hot 2500 wal_bytes_per_update=367
fillfactor=80 index=none: updates 4000 hot 4000 wal_bytes_per_update=190
fillfactor=80 index=step: updates 4000 hot 0 wal_bytes_per_update=752
fillfactor=80 index=free: updates 4000 hot 4000 wal_bytes_per_update=190
````
