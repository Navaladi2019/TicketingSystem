# Database rights for stop and retry, and the fence (ADR-024)

A functional check, not a benchmark. PostgreSQL 16.10, 2026-12-25. It was rerun after the CTO tightened the update policy; this is that run. All results are as expected.

To run it again: save the first two blocks as `check.sql` and `run.sh` in one folder, then `sh run.sh`. In the output, an `ERROR` line can appear a line or two late, because errors and results arrive on separate channels.

## check.sql

```sql
-- ADR-024 functional check (not a benchmark): database rights for stop and retry (D11, D9) and the fence (D6).
\pset pager off
\set ON_ERROR_STOP off
SET client_min_messages = warning;
CREATE ROLE nava_app LOGIN; CREATE ROLE nava_worker LOGIN;
CREATE TABLE records (tenant_id uuid, id uuid, version int DEFAULT 1, PRIMARY KEY (tenant_id, id));
CREATE TABLE workflow_ref (tenant_id uuid, outbox_id uuid, record_id uuid, closed_at timestamptz, outcome text, retry_of uuid,
  step_id uuid, walk_step_id uuid, walk_scheduled_at timestamptz, walk_attempt int, PRIMARY KEY (tenant_id, outbox_id));
CREATE UNIQUE INDEX workflow_ref_retry_of ON workflow_ref (tenant_id, retry_of) WHERE retry_of IS NOT NULL;
ALTER TABLE records ENABLE ROW LEVEL SECURITY; ALTER TABLE records FORCE ROW LEVEL SECURITY;
ALTER TABLE workflow_ref ENABLE ROW LEVEL SECURITY; ALTER TABLE workflow_ref FORCE ROW LEVEL SECURITY;
CREATE POLICY r ON records TO nava_app, nava_worker USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY s ON workflow_ref FOR SELECT TO nava_app, nava_worker USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY i ON workflow_ref FOR INSERT TO nava_app, nava_worker WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY uw ON workflow_ref FOR UPDATE TO nava_worker USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
-- the new policy
CREATE POLICY workflow_ref_app_stop ON workflow_ref FOR UPDATE TO nava_app
  USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND closed_at IS NULL)
  WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid 
    AND ((closed_at IS NULL AND outcome IS NULL) OR (closed_at IS NOT NULL AND outcome = 'stopped')));
GRANT SELECT, INSERT ON workflow_ref, records TO nava_app, nava_worker;
GRANT UPDATE (version) ON records TO nava_app, nava_worker;
GRANT UPDATE (closed_at, outcome) ON workflow_ref TO nava_app;
GRANT UPDATE ON workflow_ref TO nava_worker;
\set A '''aaaaaaaa-0000-0000-0000-000000000000'''
\set B '''bbbbbbbb-0000-0000-0000-000000000000'''
INSERT INTO records VALUES (:A, '00000000-0000-0000-0000-000000000001'), (:B, '00000000-0000-0000-0000-000000000001');
INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, closed_at, outcome) VALUES
 (:A, '00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-000000000001', NULL, NULL),
 (:A, '00000000-0000-0000-0000-0000000000a2', '00000000-0000-0000-0000-000000000001', now(), 'failed'),
 (:A, '00000000-0000-0000-0000-0000000000a3', '00000000-0000-0000-0000-000000000001', NULL, NULL),
 (:B, '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000001', NULL, NULL),
 (:B, '00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-000000000001', now(), 'failed');
\echo ==== 1 rights, as nava_app in tenant A
SET ROLE nava_app; SELECT set_config('app.tenant_id', :A, false) \g /dev/null
\echo 1a stop an open run: expect UPDATE 1
UPDATE workflow_ref SET closed_at = now(), outcome = 'stopped' WHERE outbox_id::text LIKE '%a1';
\echo 1b stop it again: expect UPDATE 0
UPDATE workflow_ref SET closed_at = now(), outcome = 'stopped' WHERE outbox_id::text LIKE '%a1';
\echo 1c reopen or change the failed run: expect UPDATE 0
UPDATE workflow_ref SET closed_at = NULL, outcome = NULL WHERE outbox_id::text LIKE '%a2';
\echo 1d close an open run as completed: expect a policy error
UPDATE workflow_ref SET closed_at = now(), outcome = 'completed' WHERE outbox_id::text LIKE '%a3';
\echo 1d2 set an outcome on a run that stays open: expect two policy errors
UPDATE workflow_ref SET outcome = 'failed' WHERE outbox_id::text LIKE '%a3';
UPDATE workflow_ref SET outcome = 'stopped' WHERE outbox_id::text LIKE '%a3';
\echo 1d3 close an open run without an outcome: expect a policy error
UPDATE workflow_ref SET closed_at = now() WHERE outbox_id::text LIKE '%a3';
\echo 1e write the position: expect permission denied
UPDATE workflow_ref SET step_id = NULL WHERE outbox_id::text LIKE '%a3';
\echo 1f stop, lock and read a run of tenant B: expect UPDATE 0, 0 rows, 0 rows
UPDATE workflow_ref SET closed_at = now(), outcome = 'stopped' WHERE outbox_id::text LIKE '%b1';
SELECT outcome FROM workflow_ref WHERE outbox_id::text LIKE '%b1' FOR UPDATE;
SELECT outcome FROM workflow_ref WHERE outbox_id::text LIKE '%b2';
\echo 1g row lock on a CLOSED run of tenant A: expect 0 rows, so retry must not use one
SELECT outcome FROM workflow_ref WHERE outbox_id::text LIKE '%a2' FOR UPDATE;
SELECT outcome FROM workflow_ref WHERE outbox_id::text LIKE '%a2' FOR SHARE;
\echo 1h plain read of the same run: expect failed
SELECT outcome FROM workflow_ref WHERE outbox_id::text LIKE '%a2';
RESET ROLE;
\echo ==== 2 the fence. saved = step the run is on; walk = step the last accepted walk began at
CREATE FUNCTION fence(saved text, walk text, ws int, wa int, n_from text, n_walk text, s int, a int) RETURNS boolean LANGUAGE sql AS $$
 SELECT saved IS NULL
   OR (saved = coalesce(n_from, n_walk) AND NOT (walk = n_walk AND ws = s AND wa > a))
   OR (walk = n_walk AND (ws, wa) <= (s, a)) $$;
SELECT n, what, coalesce(fence(sv, w, ws, wa, f, nw, s, a), false) AS accepted, want, coalesce(fence(sv, w, ws, wa, f, nw, s, a), false) = want AS ok
FROM (VALUES
 (1,'first walk, nothing saved',                              NULL,NULL,NULL,NULL, NULL,'S',10,1,true),
 (2,'next walk, later clock',                                 'P','S',10,1,        'P','Q',20,1,true),
 (3,'next walk, clock went backwards',                        'P','S',10,1,        'P','Q', 5,1,true),
 (4,'continue-as-new, clock went backwards',                  'P','S',10,1,        NULL,'P',5,1,true),
 (5,'repeat of the same walk, higher attempt',                'R','Q',20,1,        'P','Q',20,2,true),
 (6,'same walk scheduled again after a suspension',           'R','Q',20,3,        'P','Q',90,1,true),
 (7,'late attempt 1 after attempt 2 of the same walk',        'R','Q',20,2,        'P','Q',20,1,false),
 (8,'late attempt after the next walk',                       'T','R2',30,1,       'P','Q',20,1,false),
 (9,'late attempt after the next walk, clock went backwards', 'T','R2', 5,1,       'P','Q',20,1,false),
 (10,'late attempt from before the suspension',               'R','Q',90,1,        'P','Q',20,3,false),
 (11,'late attempt 1 of a walk that ends where it began',     'S','S',10,2,        NULL,'S',10,1,false)
) t(n,what,sv,w,ws,wa,f,nw,s,a,want) ORDER BY n;
```

## run.sh

```sh
#!/bin/sh
# usage: sh run.sh   (needs Docker; one throwaway postgres:16.10, 1 CPU, no published port)
C=adr024-check; H=$(dirname "$0")
docker run -d --rm --name $C --cpus 1 --memory 512m --network none -e POSTGRES_HOST_AUTH_METHOD=trust postgres:16.10 >/dev/null || exit 1
trap 'docker rm -f $C >/dev/null' EXIT
until docker exec $C psql -h 127.0.0.1 -U postgres -qc 'select 1' >/dev/null 2>&1; do sleep 1; done
P="docker exec -i $C psql -h 127.0.0.1 -U postgres -v VERBOSITY=terse"
$P -q -v QUIET=off < "$H/check.sql" 2>&1
T="SELECT set_config('app.tenant_id','aaaaaaaa-0000-0000-0000-000000000000',true) \\g /dev/null"
LOCK="SELECT 'record locked' FROM records WHERE id='00000000-0000-0000-0000-000000000001' FOR UPDATE;"
RETRY="INSERT INTO workflow_ref (tenant_id,outbox_id,record_id,retry_of) SELECT tenant_id,gen_random_uuid(),record_id,outbox_id FROM workflow_ref r WHERE outbox_id::text LIKE '%a2' AND outcome='failed' AND NOT EXISTS (SELECT 1 FROM workflow_ref x WHERE x.retry_of=r.outbox_id);"
echo "==== 3 two retries at once: expect INSERT 0 1 once and INSERT 0 0 once"
for i in 1 2; do printf '%s\n' "SET ROLE nava_app;" "BEGIN;" "$T" "$LOCK" "$RETRY" "SELECT pg_sleep(1) \\g /dev/null" "COMMIT;" | $P -t 2>&1 | grep -E 'INSERT|ERROR|COMMIT' | sed "s/^/retry $i: /" & done; wait
echo "==== 4 a late ApplyStep holds the record while a retry runs: expect no deadlock, and 0 rows for ApplyStep"
printf '%s\n' "SET ROLE nava_worker;" "BEGIN;" "$T" "$LOCK" "SELECT pg_sleep(2) \\g /dev/null" "SELECT 'open run found' FROM workflow_ref WHERE outbox_id::text LIKE '%a2' AND closed_at IS NULL FOR SHARE;" "COMMIT;" | $P 2>&1 | grep -E 'row|ERROR|COMMIT' | sed 's/^/apply: /' &
sleep 1
printf '%s\n' "SET ROLE nava_app;" "BEGIN;" "$T" "$LOCK" "SELECT outcome FROM workflow_ref WHERE outbox_id::text LIKE '%a2';" "COMMIT;" | $P -t 2>&1 | grep -E 'failed|ERROR|COMMIT' | sed 's/^/retry: /'
wait
```

## Output

```text
Pager usage is off.
SET
CREATE ROLE
CREATE ROLE
CREATE TABLE
CREATE TABLE
CREATE INDEX
ALTER TABLE
ALTER TABLE
ALTER TABLE
ALTER TABLE
CREATE POLICY
CREATE POLICY
CREATE POLICY
CREATE POLICY
CREATE POLICY
GRANT
GRANT
GRANT
GRANT
INSERT 0 2
INSERT 0 5
==== 1 rights, as nava_app in tenant A
SET
1a stop an open run: expect UPDATE 1
UPDATE 1
1b stop it again: expect UPDATE 0
UPDATE 0
1c reopen or change the failed run: expect UPDATE 0
UPDATE 0
1d close an open run as completed: expect a policy error
1d2 set an outcome on a run that stays open: expect two policy errors
ERROR:  new row violates row-level security policy for table "workflow_ref"
ERROR:  new row violates row-level security policy for table "workflow_ref"
1d3 close an open run without an outcome: expect a policy error
ERROR:  new row violates row-level security policy for table "workflow_ref"
ERROR:  new row violates row-level security policy for table "workflow_ref"
1e write the position: expect permission denied
1f stop, lock and read a run of tenant B: expect UPDATE 0, 0 rows, 0 rows
ERROR:  permission denied for table workflow_ref
UPDATE 0
 outcome
---------
(0 rows)

 outcome
---------
(0 rows)

1g row lock on a CLOSED run of tenant A: expect 0 rows, so retry must not use one
 outcome
---------
(0 rows)

 outcome
---------
(0 rows)

1h plain read of the same run: expect failed
 outcome
---------
 failed
(1 row)

RESET
==== 2 the fence. saved = step the run is on; walk = step the last accepted walk began at
CREATE FUNCTION
 n  |                          what                          | accepted | want | ok
----+--------------------------------------------------------+----------+------+----
  1 | first walk, nothing saved                              | t        | t    | t
  2 | next walk, later clock                                 | t        | t    | t
  3 | next walk, clock went backwards                        | t        | t    | t
  4 | continue-as-new, clock went backwards                  | t        | t    | t
  5 | repeat of the same walk, higher attempt                | t        | t    | t
  6 | same walk scheduled again after a suspension           | t        | t    | t
  7 | late attempt 1 after attempt 2 of the same walk        | f        | f    | t
  8 | late attempt after the next walk                       | f        | f    | t
  9 | late attempt after the next walk, clock went backwards | f        | f    | t
 10 | late attempt from before the suspension                | f        | f    | t
 11 | late attempt 1 of a walk that ends where it began      | f        | f    | t
(11 rows)

==== 3 two retries at once: expect INSERT 0 1 once and INSERT 0 0 once
retry 1: INSERT 0 1
retry 1: COMMIT
retry 2: INSERT 0 0
retry 2: COMMIT
==== 4 a late ApplyStep holds the record while a retry runs: expect no deadlock, and 0 rows for ApplyStep
apply: (1 row)
apply: (0 rows)
apply: COMMIT
retry:  failed
retry: COMMIT
```
