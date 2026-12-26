# rfc-050-rev1-postgres-checks.txt

````text
# TICK-1563 re-check, RFC-050 revision 1. Throwaway functional checks, not a benchmark: postgres:16.10, 2 CPUs, shared host. Seq scans disabled to show what each index can do.

######## d.sql
\pset pager off
SET client_min_messages=warning;
CREATE FUNCTION u7(ts timestamptz) RETURNS uuid LANGUAGE sql VOLATILE AS $$ SELECT (lpad(to_hex((extract(epoch FROM ts)*1000)::bigint),12,'0')||'7'||substr(md5(random()::text),1,3)||'8'||substr(md5(random()::text),1,15))::uuid $$;
CREATE TABLE records(tenant_id uuid,id uuid,v int DEFAULT 1,PRIMARY KEY(tenant_id,id));
CREATE TABLE workflow_ref(tenant_id uuid,outbox_id uuid,record_id uuid,definition_id uuid,step_id uuid,wait_until timestamptz,walk_scheduled_at timestamptz,closed_at timestamptz,outcome text,created_at timestamptz DEFAULT now(),pad text DEFAULT repeat('x',60),PRIMARY KEY(tenant_id,outbox_id)) WITH (fillfactor=80);
-- 20,000 runs of one definition: 13,600 completed, 6,000 open, 400 failed
INSERT INTO workflow_ref SELECT md5('t')::uuid,u7(now()-(20000-i)*interval '1 min'),gen_random_uuid(),md5('d')::uuid,CASE WHEN i%100=0 THEN md5('rare')::uuid ELSE md5('s'||i%5)::uuid END,NULL,now()-interval '3h',CASE WHEN i%10>=3 THEN now() END,CASE WHEN i%50=9 THEN 'failed' WHEN i%10>=3 THEN 'completed' END FROM generate_series(1,20000) i;
CREATE INDEX a_free ON workflow_ref(tenant_id,definition_id,outbox_id) WHERE closed_at IS NULL OR outcome='failed';
CREATE INDEX c_free ON workflow_ref(tenant_id,definition_id,outcome,outbox_id) WHERE closed_at IS NULL OR outcome='failed';
CREATE INDEX a_step ON workflow_ref(tenant_id,definition_id,step_id,outbox_id) WHERE closed_at IS NULL OR outcome='failed';
CREATE INDEX c_step ON workflow_ref(tenant_id,definition_id,outcome,step_id,outbox_id) WHERE closed_at IS NULL OR outcome='failed';
VACUUM ANALYZE workflow_ref; SET enable_seqscan=off; SET max_parallel_workers_per_gather=0; SET plan_cache_mode=force_custom_plan;
SELECT count(*) FILTER (WHERE closed_at IS NULL) open, count(*) FILTER (WHERE outcome='failed') failed FROM workflow_ref;
\set q 'EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF,SUMMARY OFF) SELECT count(record_id) FROM (SELECT record_id FROM workflow_ref WHERE tenant_id=md5(\'t\')::uuid AND definition_id=md5(\'d\')::uuid AND outcome=\'failed\' AND (closed_at IS NULL OR outcome=\'failed\') LIMIT 1000) x;'
\echo == failed count, RFC indexes (a_free, a_step)
BEGIN; DROP INDEX c_free,c_step; :q ROLLBACK;
\echo == failed count, outcome in the key
BEGIN; DROP INDEX a_free,a_step; :q ROLLBACK;
\echo == page of the rare step, outcome in the key: no sort
BEGIN; DROP INDEX a_free,a_step,c_free;
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF,SUMMARY OFF) SELECT outbox_id,record_id FROM workflow_ref WHERE tenant_id=md5('t')::uuid AND definition_id=md5('d')::uuid AND outcome IS NULL AND step_id=md5('rare')::uuid AND (closed_at IS NULL OR outcome='failed') ORDER BY outbox_id LIMIT 50; ROLLBACK;
\echo == sweep: a run that ended while on update_record (position saved, no wait), RFC condition then proposed
INSERT INTO records VALUES(md5('t')::uuid,md5('r')::uuid);
INSERT INTO workflow_ref(tenant_id,outbox_id,record_id,definition_id,step_id,walk_scheduled_at,created_at) VALUES(md5('t2')::uuid,md5('dead')::uuid,md5('r')::uuid,md5('d')::uuid,md5('upd')::uuid,now()-interval '3 days',now()-interval '3 days');
SELECT count(*) rfc FROM workflow_ref WHERE tenant_id=md5('t2')::uuid AND closed_at IS NULL AND (step_id IS NULL OR wait_until<now()-interval '1h');
SELECT count(*) proposed FROM workflow_ref WHERE tenant_id=md5('t2')::uuid AND closed_at IS NULL AND COALESCE(wait_until,walk_scheduled_at,created_at)<now()-interval '1h';
INSERT INTO workflow_ref(tenant_id,outbox_id) VALUES(md5('t')::uuid,md5('run')::uuid),(md5('t')::uuid,md5('run2')::uuid),(md5('t')::uuid,md5('run3')::uuid);

######## d.sh
docker run -d --name crit1563b --cpus 2 -m 1g -e POSTGRES_PASSWORD=x postgres:16.10 >/dev/null; until docker exec crit1563b pg_isready -h 127.0.0.1 -U postgres >/dev/null 2>&1; do sleep 1; done
q(){ docker exec -i crit1563b psql -X -q -At -U postgres "$@" 2>&1; }
docker exec -i crit1563b psql -X -q -U postgres < d.sql 2>&1
R="tenant_id=md5('t')::uuid AND id=md5('r')::uuid"; W(){ echo "tenant_id=md5('t')::uuid AND outbox_id=md5('$1')::uuid"; }
ap(){ echo "BEGIN; SELECT 'apply: record locked' FROM records WHERE $R FOR UPDATE; $2 SELECT 'apply sees open rows: '||count(*) FROM (SELECT 1 FROM workflow_ref WHERE $(W $1) AND closed_at IS NULL FOR SHARE) x;"; }
st(){ echo "UPDATE workflow_ref SET closed_at=now(),outcome='stopped' WHERE $(W $1) AND closed_at IS NULL RETURNING 'stop done '||clock_timestamp()::time(0);"; }
echo "== stop 1: step first, stop waits"
(echo "$(ap run) SELECT pg_sleep(4); UPDATE records SET v=v+1 WHERE $R; COMMIT; SELECT 'apply committed '||clock_timestamp()::time(0);" | q) & sleep 1.5; q -c "$(st run)"; wait
echo "== stop 2: stop first, step waits and then finds it closed"
(echo "BEGIN; $(st run2) SELECT pg_sleep(4); COMMIT;" | q) & sleep 1.5; echo "$(ap run2) ROLLBACK;" | q; wait
echo "== retry locks run then record; a late step holds record then wants the run"
q -c "UPDATE workflow_ref SET closed_at=now(),outcome='failed' WHERE $(W run3)"
(echo "BEGIN; SELECT 'retry: run locked' FROM workflow_ref WHERE $(W run3) FOR UPDATE; SELECT pg_sleep(3); SELECT 'retry: record locked' FROM records WHERE $R FOR UPDATE; COMMIT;" | q | sed 's/^/R /') & sleep 1
echo "BEGIN; SELECT 'late step: record locked' FROM records WHERE $R FOR UPDATE; SELECT 'late step: run row '||outcome FROM workflow_ref WHERE $(W run3) FOR SHARE; ROLLBACK;" | q | sed 's/^/A /'; wait
docker rm -fv crit1563b

######## d.out
 open | failed
------+--------
 6000 |    400
(1 row)

== failed count, RFC indexes (a_free, a_step)
                                                                                                     QUERY PLAN
---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------
 Aggregate (actual rows=1 loops=1)
   Buffers: shared hit=667 read=54
   ->  Limit (actual rows=400 loops=1)
         Buffers: shared hit=667 read=54
         ->  Bitmap Heap Scan on workflow_ref (actual rows=400 loops=1)
               Recheck Cond: ((tenant_id = 'e358efa4-89f5-8062-f10d-d7316b65649e'::uuid) AND (definition_id = '8277e091-0d75-0195-b448-797616e091ad'::uuid) AND ((closed_at IS NULL) OR (outcome = 'failed'::text)))
               Filter: (outcome = 'failed'::text)
               Rows Removed by Filter: 6000
               Heap Blocks: exact=667
               Buffers: shared hit=667 read=54
               ->  Bitmap Index Scan on a_free (actual rows=6400 loops=1)
                     Index Cond: ((tenant_id = 'e358efa4-89f5-8062-f10d-d7316b65649e'::uuid) AND (definition_id = '8277e091-0d75-0195-b448-797616e091ad'::uuid))
                     Buffers: shared read=54
 Planning:
   Buffers: shared hit=29 read=2
(15 rows)

== failed count, outcome in the key
                                                                                        QUERY PLAN
------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------
 Aggregate (actual rows=1 loops=1)
   Buffers: shared hit=400 read=5
   ->  Limit (actual rows=400 loops=1)
         Buffers: shared hit=400 read=5
         ->  Index Scan using c_free on workflow_ref (actual rows=400 loops=1)
               Index Cond: ((tenant_id = 'e358efa4-89f5-8062-f10d-d7316b65649e'::uuid) AND (definition_id = '8277e091-0d75-0195-b448-797616e091ad'::uuid) AND (outcome = 'failed'::text))
               Buffers: shared hit=400 read=5
 Planning:
   Buffers: shared hit=51
(9 rows)

== page of the rare step, outcome in the key: no sort
                                                                                                                  QUERY PLAN
----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------
 Limit (actual rows=50 loops=1)
   Buffers: shared hit=200 read=5
   ->  Sort (actual rows=50 loops=1)
         Sort Key: outbox_id
         Sort Method: top-N heapsort  Memory: 28kB
         Buffers: shared hit=200 read=5
         ->  Index Scan using c_step on workflow_ref (actual rows=200 loops=1)
               Index Cond: ((tenant_id = 'e358efa4-89f5-8062-f10d-d7316b65649e'::uuid) AND (definition_id = '8277e091-0d75-0195-b448-797616e091ad'::uuid) AND (outcome IS NULL) AND (step_id = 'a7a18995-1821-c2eb-f7bf-3167ec3f9fbe'::uuid))
               Buffers: shared hit=200 read=5
 Planning:
   Buffers: shared hit=12
(11 rows)

== sweep: a run that ended while on update_record (position saved, no wait), RFC condition then proposed
 rfc
-----
   0
(1 row)

 proposed
----------
        1
(1 row)

== stop 1: step first, stop waits
apply: record locked
apply sees open rows: 1

apply committed 12:20:40
stop done 12:20:40
== stop 2: stop first, step waits and then finds it closed
stop done 12:20:54
apply: record locked

apply sees open rows: 0
== retry locks run then record; a late step holds record then wants the run
A late step: record locked
A late step: run row failed
R retry: run locked
R
R ERROR:  deadlock detected
R DETAIL:  Process 124 waits for ShareLock on transaction 763; blocked by process 131.
R Process 131 waits for ShareLock on transaction 762; blocked by process 124.
R HINT:  See server log for query details.
R CONTEXT:  while locking tuple (0,2) in relation "records"
crit1563b

######## e.sh
docker run -d --name crit1563c --cpus 2 -m 1g -e POSTGRES_PASSWORD=x postgres:16.10 >/dev/null; until docker exec crit1563c pg_isready -h 127.0.0.1 -U postgres >/dev/null 2>&1; do sleep 1; done
{ sed '/^CREATE INDEX/d;/^VACUUM/,$d' d.sql; cat <<'S'
CREATE INDEX b_open ON workflow_ref(tenant_id,definition_id,outbox_id) WHERE closed_at IS NULL;
CREATE INDEX b_failed ON workflow_ref(tenant_id,definition_id,outbox_id) WHERE outcome='failed';
VACUUM ANALYZE workflow_ref; SET enable_seqscan=off; SET max_parallel_workers_per_gather=0;
SELECT relname,pg_relation_size(oid) FROM pg_class WHERE relname IN('b_open','b_failed');
\set p 'EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF,SUMMARY OFF)'
\echo == failed count, own index
:p SELECT count(record_id) FROM (SELECT record_id FROM workflow_ref WHERE tenant_id=md5('t')::uuid AND definition_id=md5('d')::uuid AND outcome='failed' LIMIT 1000) x;
\echo == page of the rare step, index without step
:p SELECT outbox_id,record_id FROM workflow_ref WHERE tenant_id=md5('t')::uuid AND definition_id=md5('d')::uuid AND closed_at IS NULL AND step_id=md5('rare')::uuid ORDER BY outbox_id LIMIT 50;
DROP INDEX b_open; CREATE INDEX b_openstep ON workflow_ref(tenant_id,definition_id,step_id,outbox_id) WHERE closed_at IS NULL; ANALYZE workflow_ref;
\echo == page of the rare step, index with step
:p SELECT outbox_id,record_id FROM workflow_ref WHERE tenant_id=md5('t')::uuid AND definition_id=md5('d')::uuid AND closed_at IS NULL AND step_id=md5('rare')::uuid ORDER BY outbox_id LIMIT 50;
\echo == sweep, one tenant
:p SELECT outbox_id FROM workflow_ref WHERE tenant_id=md5('t')::uuid AND closed_at IS NULL AND COALESCE(wait_until,walk_scheduled_at,created_at)<now()-interval '1h' LIMIT 500;
S
} | docker exec -i crit1563c psql -X -q -U postgres
docker rm -fv crit1563c

######## e.out
 relname  | pg_relation_size
----------+------------------
 b_open   |           425984
 b_failed |            49152
(2 rows)

== failed count, own index
                                                                        QUERY PLAN
-----------------------------------------------------------------------------------------------------------------------------------------------------------
 Aggregate (actual rows=1 loops=1)
   Buffers: shared hit=400 read=5
   ->  Limit (actual rows=400 loops=1)
         Buffers: shared hit=400 read=5
         ->  Index Scan using b_failed on workflow_ref (actual rows=400 loops=1)
               Index Cond: ((tenant_id = 'e358efa4-89f5-8062-f10d-d7316b65649e'::uuid) AND (definition_id = '8277e091-0d75-0195-b448-797616e091ad'::uuid))
               Buffers: shared hit=400 read=5
 Planning:
   Buffers: shared hit=39
(9 rows)

== page of the rare step, index without step
                                                                                     QUERY PLAN
-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------
 Limit (actual rows=50 loops=1)
   Buffers: shared hit=667 read=51
   ->  Sort (actual rows=50 loops=1)
         Sort Key: outbox_id
         Sort Method: top-N heapsort  Memory: 28kB
         Buffers: shared hit=667 read=51
         ->  Bitmap Heap Scan on workflow_ref (actual rows=200 loops=1)
               Recheck Cond: ((tenant_id = 'e358efa4-89f5-8062-f10d-d7316b65649e'::uuid) AND (definition_id = '8277e091-0d75-0195-b448-797616e091ad'::uuid) AND (closed_at IS NULL))
               Filter: (step_id = 'a7a18995-1821-c2eb-f7bf-3167ec3f9fbe'::uuid)
               Rows Removed by Filter: 5800
               Heap Blocks: exact=667
               Buffers: shared hit=667 read=51
               ->  Bitmap Index Scan on b_open (actual rows=6000 loops=1)
                     Index Cond: ((tenant_id = 'e358efa4-89f5-8062-f10d-d7316b65649e'::uuid) AND (definition_id = '8277e091-0d75-0195-b448-797616e091ad'::uuid))
                     Buffers: shared read=51
 Planning:
   Buffers: shared hit=9
(17 rows)

== page of the rare step, index with step
                                                                                                    QUERY PLAN
------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------
 Limit (actual rows=50 loops=1)
   Buffers: shared hit=50 read=3
   ->  Index Scan using b_openstep on workflow_ref (actual rows=50 loops=1)
         Index Cond: ((tenant_id = 'e358efa4-89f5-8062-f10d-d7316b65649e'::uuid) AND (definition_id = '8277e091-0d75-0195-b448-797616e091ad'::uuid) AND (step_id = 'a7a18995-1821-c2eb-f7bf-3167ec3f9fbe'::uuid))
         Buffers: shared hit=50 read=3
 Planning:
   Buffers: shared hit=32 read=1
(7 rows)

== sweep, one tenant
                                               QUERY PLAN
--------------------------------------------------------------------------------------------------------
 Limit (actual rows=500 loops=1)
   Buffers: shared hit=186 read=6
   ->  Index Scan using b_openstep on workflow_ref (actual rows=500 loops=1)
         Index Cond: (tenant_id = 'e358efa4-89f5-8062-f10d-d7316b65649e'::uuid)
         Filter: (COALESCE(wait_until, walk_scheduled_at, created_at) < (now() - '01:00:00'::interval))
         Buffers: shared hit=186 read=6
(6 rows)

crit1563c
````
