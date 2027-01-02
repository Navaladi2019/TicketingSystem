# `round1.txt`

````text
######## 01_schema.sql
\set ON_ERROR_STOP 1
CREATE ROLE app LOGIN; CREATE ROLE purge LOGIN; CREATE ROLE offb LOGIN;
CREATE TABLE tenants(id uuid PRIMARY KEY, state text NOT NULL DEFAULT 'active', legal_hold boolean NOT NULL DEFAULT false);
CREATE TABLE principals(tenant_id uuid NOT NULL REFERENCES tenants, id uuid NOT NULL, PRIMARY KEY(tenant_id,id));
CREATE TABLE records(tenant_id uuid NOT NULL, id uuid NOT NULL, version bigint NOT NULL DEFAULT 0, data jsonb NOT NULL DEFAULT '{}', PRIMARY KEY(tenant_id,id));
-- comments: columns, checks, keys and index copied from 20261201120200
CREATE TABLE comments(tenant_id uuid NOT NULL,id uuid NOT NULL,record_id uuid NOT NULL,visibility text NOT NULL,body text NOT NULL,author_id uuid NOT NULL,created_at timestamptz NOT NULL DEFAULT now(),
 CONSTRAINT comments_pkey PRIMARY KEY(tenant_id,id),
 FOREIGN KEY(tenant_id,record_id) REFERENCES records(tenant_id,id), FOREIGN KEY(tenant_id,author_id) REFERENCES principals(tenant_id,id),
 CHECK(visibility IN('public','internal')));
CREATE INDEX comments_record ON comments(tenant_id,record_id,created_at,id);
CREATE TABLE file_objects(tenant_id uuid NOT NULL REFERENCES tenants,id uuid NOT NULL,purpose text NOT NULL DEFAULT 'attachment',size_bytes bigint NOT NULL,state text NOT NULL,expires_at timestamptz,PRIMARY KEY(tenant_id,id));
CREATE TABLE attachment_uploads(tenant_id uuid NOT NULL,id uuid NOT NULL,object_id uuid NOT NULL,record_id uuid NOT NULL,comment_id uuid,visibility text NOT NULL,size_bytes bigint NOT NULL,created_by uuid NOT NULL,expires_at timestamptz NOT NULL,PRIMARY KEY(tenant_id,id),
 FOREIGN KEY(tenant_id,record_id) REFERENCES records, FOREIGN KEY(tenant_id,created_by) REFERENCES principals);
CREATE TABLE attachments(tenant_id uuid NOT NULL,id uuid NOT NULL,object_id uuid NOT NULL,record_id uuid NOT NULL,comment_id uuid,visibility text NOT NULL,file_name text,size_bytes bigint NOT NULL,state text NOT NULL,uploaded_by uuid NOT NULL,created_at timestamptz NOT NULL DEFAULT now(),deleted_at timestamptz,PRIMARY KEY(tenant_id,id),
 FOREIGN KEY(tenant_id,record_id) REFERENCES records, FOREIGN KEY(tenant_id,uploaded_by) REFERENCES principals);
CREATE INDEX attachments_record ON attachments(tenant_id,record_id,created_at,id) WHERE deleted_at IS NULL;
DO $$ DECLARE t text; BEGIN FOREACH t IN ARRAY ARRAY['records','principals','comments','file_objects','attachment_uploads','attachments'] LOOP
 EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY; ALTER TABLE %I FORCE ROW LEVEL SECURITY',t,t);
 EXECUTE format($p$CREATE POLICY a ON %I TO app,offb USING (tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid)$p$,t);
 EXECUTE format('GRANT SELECT,INSERT,UPDATE,DELETE ON %I TO app,offb',t); END LOOP; END $$;
ALTER TABLE tenants ENABLE ROW LEVEL SECURITY; ALTER TABLE tenants FORCE ROW LEVEL SECURITY;
CREATE FUNCTION tid(int) RETURNS uuid IMMUTABLE LANGUAGE sql AS $$ SELECT lpad($1::text,32,'0')::uuid $$;
CREATE FUNCTION rid(int,int) RETURNS uuid IMMUTABLE LANGUAGE sql AS $$ SELECT md5($1||':'||$2)::uuid $$;
INSERT INTO tenants SELECT tid(g) FROM generate_series(1,20) g;
INSERT INTO principals SELECT tid(g),rid(0,g) FROM generate_series(1,20) g;
INSERT INTO records SELECT tid(t),rid(t,g) FROM generate_series(1,20) t, generate_series(1,CASE WHEN t=1 THEN 5000 ELSE 250 END) g;
VACUUM ANALYZE;

######## 02_key.sql
\echo == E1 key on comments: WAL and size, 20,000 comments, 200-byte bodies, one commit each batch
CREATE TABLE r(step text, wal numeric);
CHECKPOINT;
SELECT pg_current_wal_insert_lsn() l \gset
INSERT INTO comments SELECT tid(1),gen_random_uuid(),rid(1,1+g%5000),CASE WHEN g%3=0 THEN 'internal' ELSE 'public' END,repeat('x',200),rid(0,1) FROM generate_series(1,20000) g;
INSERT INTO r SELECT 'without key', pg_wal_lsn_diff(pg_current_wal_insert_lsn(),:'l');
DELETE FROM comments; VACUUM FULL comments;
CREATE UNIQUE INDEX CONCURRENTLY comments_visibility_key ON comments(tenant_id,record_id,id,visibility);
CHECKPOINT;
SELECT pg_current_wal_insert_lsn() l \gset
INSERT INTO comments SELECT tid(1),gen_random_uuid(),rid(1,1+g%5000),CASE WHEN g%3=0 THEN 'internal' ELSE 'public' END,repeat('x',200),rid(0,1) FROM generate_series(1,20000) g;
INSERT INTO r SELECT 'with key', pg_wal_lsn_diff(pg_current_wal_insert_lsn(),:'l');
SELECT step, round(wal/20000) wal_bytes_per_comment FROM r;
SELECT indexrelid::regclass, pg_relation_size(indexrelid)/20000 bytes_per_comment FROM pg_index WHERE indrelid='comments'::regclass;
\echo == narrower form (tenant_id,id,visibility)
CREATE UNIQUE INDEX narrow ON comments(tenant_id,id,visibility); SELECT pg_relation_size('narrow')/20000 narrow_bytes, pg_relation_size('comments_visibility_key')/20000 wide_bytes; DROP INDEX narrow;
REINDEX INDEX comments_visibility_key; SELECT pg_relation_size('comments_visibility_key')/20000 wide_rebuilt_bytes;
ALTER TABLE attachments ADD CONSTRAINT attachments_comment_visibility_fkey FOREIGN KEY(tenant_id,record_id,comment_id,visibility) REFERENCES comments(tenant_id,record_id,id,visibility);
\echo == isolation and visibility, as app, tenant 1
INSERT INTO comments VALUES(tid(2),rid(99,2),rid(2,1),'public','b',rid(0,2)),(tid(1),rid(99,1),rid(1,1),'internal','b',rid(0,1)),(tid(1),rid(99,3),rid(1,2),'public','b',rid(0,1));
SET ROLE app; SELECT set_config('app.tenant_id',tid(1)::text,false) \g /dev/null
\echo internal comment, public file:
INSERT INTO attachments VALUES(tid(1),gen_random_uuid(),gen_random_uuid(),rid(1,1),rid(99,1),'public','f',1,'scanning',rid(0,1));
\echo comment of another ticket:
INSERT INTO attachments VALUES(tid(1),gen_random_uuid(),gen_random_uuid(),rid(1,1),rid(99,3),'public','f',1,'scanning',rid(0,1));
\echo other tenant comment / record / tenant_id:
INSERT INTO attachments VALUES(tid(1),gen_random_uuid(),gen_random_uuid(),rid(1,1),rid(99,2),'public','f',1,'scanning',rid(0,1));
INSERT INTO attachments VALUES(tid(1),gen_random_uuid(),gen_random_uuid(),rid(2,1),NULL,'public','f',1,'scanning',rid(0,1));
INSERT INTO attachments VALUES(tid(2),gen_random_uuid(),gen_random_uuid(),rid(2,1),NULL,'public','f',1,'scanning',rid(0,2));
\echo matching, must pass:
INSERT INTO attachments VALUES(tid(1),gen_random_uuid(),gen_random_uuid(),rid(1,1),rid(99,1),'internal','f',1,'scanning',rid(0,1));
RESET ROLE;

######## 03_quota.sql
INSERT INTO file_objects SELECT tid(t),gen_random_uuid(),'attachment',100000,'stored',NULL FROM generate_series(2,20) t, generate_series(1,500) g;
\set q 'EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) SELECT coalesce(sum(size_bytes),0) FROM file_objects WHERE tenant_id=tid(1);'
INSERT INTO file_objects SELECT tid(1),gen_random_uuid(),'attachment',100000,'stored',NULL FROM generate_series(1,2000) g; VACUUM ANALYZE file_objects;
SET ROLE app; SELECT set_config('app.tenant_id',tid(1)::text,false) \g /dev/null
\echo == 2,000 files
:q
RESET ROLE; INSERT INTO file_objects SELECT tid(1),gen_random_uuid(),'attachment',100000,'stored',NULL FROM generate_series(1,18000) g; VACUUM ANALYZE file_objects;
SET ROLE app;
\echo == 20,000 files
:q
RESET ROLE; CREATE INDEX file_objects_quota ON file_objects(tenant_id) INCLUDE(size_bytes); VACUUM ANALYZE file_objects;
SELECT pg_relation_size('file_objects_quota')/count(*) bytes_per_row FROM file_objects;
SET ROLE app;
\echo == 20,000 files, covering index
:q
RESET ROLE;

######## 04_run.sh
C=tick1998-rfc067-pg
S() { docker exec -i $C psql -U "$1" -d postgres -qXAt 2>&1; }
ctx="SELECT set_config('app.tenant_id',tid(1)::text,true) \g /dev/null"
echo "== E3 quota 10 units left = 1: two reservations, 60 bytes each, limit 100"
for mode in one two; do
 echo "DELETE FROM file_objects WHERE tenant_id=tid(3);" | S postgres
 for i in 1 2; do
  if [ $mode = one ]; then
   q="WITH l AS MATERIALIZED (SELECT pg_advisory_xact_lock(77)), s AS (SELECT coalesce(sum(size_bytes),0) n FROM file_objects,l WHERE tenant_id=tid(3)) INSERT INTO file_objects SELECT tid(3),gen_random_uuid(),'attachment',60,'reserved',now() FROM s WHERE n+60<=100;"
  else
   q="SELECT pg_advisory_xact_lock(77) \g /dev/null
INSERT INTO file_objects SELECT tid(3),gen_random_uuid(),'attachment',60,'reserved',now() WHERE (SELECT coalesce(sum(size_bytes),0) FROM file_objects WHERE tenant_id=tid(3))+60<=100;"
  fi
  printf "BEGIN;\nSELECT set_config('app.tenant_id',tid(3)::text,true) \\\\g /dev/null\n%s\nSELECT pg_sleep(1) \\\\g /dev/null\nCOMMIT;\n" "$q" | S app &
  sleep 0.3
 done; wait
 echo "$mode statement(s): stored bytes (limit 100): $(echo "SELECT sum(size_bytes) FROM file_objects WHERE tenant_id=tid(3);" | S postgres)"
done
echo "== E5 ticket update while a reservation holding its foreign-key locks is open (holder sleeps 3 s)"
printf "BEGIN;\n$ctx\nSELECT pg_advisory_xact_lock(77) \\\\g /dev/null\nINSERT INTO attachment_uploads VALUES(tid(1),gen_random_uuid(),gen_random_uuid(),rid(1,7),NULL,'public',1,rid(0,1),now());\nSELECT pg_sleep(3) \\\\g /dev/null\nCOMMIT;\n" | S app &
sleep 1
printf "\\\\timing on\nBEGIN;\n$ctx\nSET LOCAL lock_timeout='1s';\nUPDATE records SET version=version+1 WHERE tenant_id=tid(1) AND id=rid(1,7);\nCOMMIT;\n" | S app
echo "-- date sweep form, SELECT FOR UPDATE, lock_timeout 1s:"
printf "BEGIN;\n$ctx\nSET LOCAL lock_timeout='1s';\nSELECT 1 FROM records WHERE tenant_id=tid(1) AND id=rid(1,7) FOR UPDATE;\nCOMMIT;\n" | S app
wait
echo "== E4 pool of 20: one holder (6 s), 19 waiters of tenant 1, then a ticket save of tenant 2"
echo "ALTER ROLE app CONNECTION LIMIT 20;" | S postgres
for i in $(seq 20); do printf "BEGIN;\n$ctx\nSELECT pg_advisory_xact_lock(77) \\\\g /dev/null\nSELECT pg_sleep(CASE WHEN $i=1 THEN 6 ELSE 0 END) \\\\g /dev/null\nCOMMIT;\n" | S app & [ $i = 1 ] && sleep 0.7; done
sleep 2.5
echo "SELECT 'app connections '||count(*)||', waiting on the advisory lock '||count(*) FILTER (WHERE wait_event='advisory') FROM pg_stat_activity WHERE usename='app';" | S postgres
echo "ticket save, tenant 2: $(echo "SELECT 1;" | S app)"
wait
echo "-- same, waiters use pg_try_advisory_xact_lock and give up"
for i in $(seq 20); do printf "BEGIN;\n$ctx\nSELECT pg_try_advisory_xact_lock(77) AS got \\\\gset\n\\\\if :got\nSELECT pg_sleep(4) \\\\g /dev/null\n\\\\endif\nCOMMIT;\n" | S app & [ $i = 1 ] && sleep 0.7; done
sleep 2
echo "ticket save, tenant 2: $(echo "SELECT 'ok';" | S app)"
wait
echo "ALTER ROLE app CONNECTION LIMIT -1;" | S postgres
echo "== E6 purge against a finishing upload"
cat <<'Q' | S postgres
GRANT SELECT,DELETE ON file_objects TO purge;
CREATE POLICY p_s ON file_objects FOR SELECT TO purge USING (state='doomed' OR (state='reserved' AND expires_at<=now()));
CREATE POLICY p_d ON file_objects FOR DELETE TO purge USING (state='doomed' OR (state='reserved' AND expires_at<=now()));
INSERT INTO file_objects VALUES(tid(4),rid(4,1000),'attachment',1,'reserved',now()-interval '1 minute');
Q
echo "1 purge lists expired rows: $(echo "SELECT count(*) FROM file_objects WHERE id=rid(4,1000);" | S purge)   -> it now deletes the object in the store"
printf "BEGIN;\nSELECT set_config('app.tenant_id',tid(4)::text,true) \\\\g /dev/null\nUPDATE file_objects SET state='stored' WHERE tenant_id=tid(4) AND id=rid(4,1000) AND state='reserved';\nINSERT INTO attachments VALUES(tid(4),rid(4,1),rid(4,1000),rid(4,1),NULL,'public','contract.pdf',1,'scanning',rid(0,4));\nCOMMIT;\n" | S app; echo "2 upload finishes: committed"
echo "3 purge deletes the row: $(echo "WITH d AS (DELETE FROM file_objects WHERE id=rid(4,1000) RETURNING 1) SELECT count(*)||' rows' FROM d;" | S purge)"
echo "4 attachments pointing at the deleted object: $(echo "SELECT count(*) FROM attachments a JOIN file_objects f ON f.tenant_id=a.tenant_id AND f.id=a.object_id WHERE f.id=rid(4,1000) AND f.state='stored';" | S postgres)"
echo "-- purge with SELECT and DELETE only, trying to claim:"; echo "SELECT id FROM file_objects LIMIT 1 FOR UPDATE;" | S purge; echo "UPDATE file_objects SET state='doomed' WHERE id=rid(4,1000);" | S purge
echo "== E7 legal hold in the purge policy"
cat <<'Q' | S postgres
UPDATE tenants SET legal_hold=true WHERE id=tid(5);
INSERT INTO file_objects VALUES(tid(5),rid(5,1000),'attachment',1,'doomed',NULL);
DROP POLICY p_s ON file_objects; DROP POLICY p_d ON file_objects;
CREATE POLICY p_s ON file_objects FOR SELECT TO purge USING (state='doomed' AND NOT EXISTS(SELECT 1 FROM tenants t WHERE t.id=tenant_id AND t.legal_hold));
Q
echo "no right on tenants: $(echo "SELECT count(*) FROM file_objects WHERE id=rid(5,1000);" | S purge)"
echo "GRANT SELECT ON tenants TO purge;" | S postgres
echo "grant but no policy on tenants, NOT EXISTS form: purge sees held rows = $(echo "SELECT count(*) FROM file_objects WHERE id=rid(5,1000);" | S purge)"
echo "DROP POLICY p_s ON file_objects; CREATE POLICY p_s ON file_objects FOR SELECT TO purge USING (state='doomed' AND EXISTS(SELECT 1 FROM tenants t WHERE t.id=tenant_id AND NOT t.legal_hold AND t.state IN ('provisioning','active','suspended','abandoned')));" | S postgres
echo "same, EXISTS form: held rows = $(echo "SELECT count(*) FROM file_objects WHERE id=rid(5,1000);" | S purge)"
echo "CREATE POLICY t_p ON tenants FOR SELECT TO purge USING (true); INSERT INTO file_objects VALUES(tid(6),rid(6,1000),'attachment',1,'doomed',NULL);" | S postgres
echo "EXISTS form with a policy on tenants: held = $(echo "SELECT count(*) FROM file_objects WHERE id=rid(5,1000);" | S purge), not held = $(echo "SELECT count(*) FROM file_objects WHERE id=rid(6,1000);" | S purge)"

######## 05_removal.sql
-- tenant 1: 5,000 attachments (1 in 2 on a comment), tenant 2..20 unaffected. Batches of 5,000, as ADR-022 D9.
DELETE FROM attachments; 
INSERT INTO attachments SELECT tid(1),gen_random_uuid(),gen_random_uuid(),c.record_id,CASE WHEN g%2=0 THEN c.id END,c.visibility,'f',1,'ready',rid(0,1),now(),CASE WHEN g%5=0 THEN now() END FROM (SELECT *,row_number() OVER () g FROM comments WHERE tenant_id=tid(1)) c WHERE g<=5000;
INSERT INTO attachments SELECT tid(t),gen_random_uuid(),gen_random_uuid(),rid(t,g),NULL,'public','f',1,'ready',rid(0,t) FROM generate_series(2,20) t,generate_series(1,250) g;
VACUUM ANALYZE attachments; VACUUM ANALYZE comments;
\echo == wrong order: comments first
DELETE FROM comments WHERE tenant_id=tid(1);
\echo == live delete of 1 comment / its foreign-key probe plan: no index on the child key
SET ROLE app; SELECT set_config('app.tenant_id',tid(1)::text,false) \g /dev/null
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) SELECT 1 FROM attachments WHERE tenant_id=tid(1) AND comment_id=(SELECT comment_id FROM attachments WHERE comment_id IS NOT NULL AND deleted_at IS NOT NULL LIMIT 1);
RESET ROLE;
\echo == right order: attachments, then 5,000 comments, then records
EXPLAIN (ANALYZE,COSTS OFF,TIMING OFF) DELETE FROM attachments WHERE tenant_id=tid(1);
EXPLAIN (ANALYZE,COSTS OFF,TIMING OFF) DELETE FROM comments WHERE (tenant_id,id) IN (SELECT tenant_id,id FROM comments WHERE tenant_id=tid(1) LIMIT 5000);
\echo == order computed from pg_constraint: children of comments and records
SELECT conrelid::regclass child, confrelid::regclass parent FROM pg_constraint WHERE contype='f' AND conrelid::regclass::text IN ('attachments','attachment_uploads','file_objects') ORDER BY 1,2;
\echo == list, count and per-ticket limit, app role
INSERT INTO attachments SELECT tid(1),gen_random_uuid(),gen_random_uuid(),rid(1,1+g%4000),NULL,CASE WHEN g%3=0 THEN 'internal' ELSE 'public' END,'f',1,'ready',rid(0,1) FROM generate_series(1,20000) g;
INSERT INTO attachment_uploads SELECT tid(1),gen_random_uuid(),gen_random_uuid(),rid(1,1+g%2000),NULL,'public',1,rid(0,1),now()+interval '1 hour' FROM generate_series(1,2000) g;
VACUUM ANALYZE attachments; VACUUM ANALYZE attachment_uploads;
SET ROLE app;
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) SELECT id FROM attachments WHERE tenant_id=tid(1) AND record_id=rid(1,7) AND deleted_at IS NULL AND visibility='public' ORDER BY created_at,id;
\echo -- live reservations of one ticket, no index on record_id
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) SELECT count(*) FROM attachment_uploads WHERE tenant_id=tid(1) AND record_id=rid(1,7);
RESET ROLE;
CREATE INDEX attachment_uploads_record ON attachment_uploads(tenant_id,record_id); ANALYZE attachment_uploads;
SET ROLE app;
\echo -- with index (tenant_id, record_id)
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) SELECT count(*) FROM attachment_uploads WHERE tenant_id=tid(1) AND record_id=rid(1,7);
RESET ROLE;
\echo == purge: due rows, no index, then partial index
DROP POLICY p_s ON file_objects; CREATE POLICY p_s ON file_objects FOR SELECT TO purge USING (true);
SET ROLE purge;
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) SELECT tenant_id,id FROM file_objects WHERE state<>'stored' AND expires_at<=now() LIMIT 1000;
RESET ROLE; CREATE INDEX file_objects_due ON file_objects(expires_at) WHERE state<>'stored'; ANALYZE file_objects;
SET ROLE purge;
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) SELECT tenant_id,id FROM file_objects WHERE state<>'stored' AND expires_at<=now() LIMIT 1000;

######## 06_followup.sh
C=tick1998-rfc067-pg
S() { docker exec -i $C psql -U "$1" -d postgres -qXAt 2>&1; }
ctx="SELECT set_config('app.tenant_id',tid(1)::text,true) \g /dev/null"
echo "== E5b holder keeps key-share lock 8 s"
printf "BEGIN;\n$ctx\nINSERT INTO attachment_uploads VALUES(tid(1),gen_random_uuid(),gen_random_uuid(),rid(1,7),NULL,'public',1,rid(0,1),now());\nSELECT pg_sleep(8) \\\\g /dev/null\nCOMMIT;\n" | S app &
sleep 1.5
for q in "UPDATE records SET version=version+1 WHERE tenant_id=tid(1) AND id=rid(1,7)" "SELECT 'locked' FROM records WHERE tenant_id=tid(1) AND id=rid(1,7) FOR UPDATE"; do
 echo "$q:"; printf "BEGIN;\n$ctx\nSET LOCAL lock_timeout='1s';\n\\\\timing on\n$q;\nCOMMIT;\n" | S app; done; wait
echo "== E8b delete 5,000 comments after the tenant's attachments were deleted"
cat <<'Q' | S postgres
DELETE FROM attachment_uploads; DELETE FROM attachments WHERE tenant_id=tid(1);
CREATE TABLE att_src AS SELECT row_number() OVER () g, id, record_id, visibility FROM comments WHERE tenant_id=tid(1);
Q
run() { cat <<Q | S postgres
INSERT INTO attachments SELECT tid(1),gen_random_uuid(),gen_random_uuid(),record_id,id,visibility,'f',1,'ready',rid(0,1) FROM (SELECT s.* FROM att_src s JOIN comments c ON c.tenant_id=tid(1) AND c.id=s.id LIMIT 5000) x;
VACUUM ANALYZE attachments; VACUUM ANALYZE comments;
$1
DELETE FROM attachments WHERE tenant_id=tid(1);
$2
\echo --- $3
BEGIN;
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF) DELETE FROM comments WHERE tenant_id=tid(1) AND id IN (SELECT id FROM comments WHERE tenant_id=tid(1) LIMIT 5000);
ROLLBACK;
Q
}
run "" "" "no child index, not vacuumed" | grep -E '^---|Trigger|Execution|ERROR'
run "" "VACUUM ANALYZE attachments;" "no child index, vacuumed" | grep -E '^---|Trigger|Execution|ERROR'
run "CREATE INDEX attachments_comment ON attachments(tenant_id,comment_id) WHERE comment_id IS NOT NULL;" "" "partial child index, not vacuumed" | grep -E '^---|Trigger|Execution|ERROR'
run "" "VACUUM ANALYZE attachments;" "partial child index, vacuumed" | grep -E '^---|Trigger|Execution|ERROR'
echo "== other tenants' rows left in attachments: $(echo "SELECT count(*), pg_relation_size('attachments')/8192 FROM attachments;" | S postgres)"

######## 07_fix.sh
C=tick1998-rfc067-pg
S() { docker exec -i $C psql -U "$1" -d postgres -qXAt 2>&1; }
cat <<'Q' | S postgres
DROP POLICY p_s ON file_objects;
GRANT UPDATE(state) ON file_objects TO purge;
CREATE POLICY p_s ON file_objects FOR SELECT TO purge USING (state='doomed' OR (state='reserved' AND expires_at<=now()));
CREATE POLICY p_u ON file_objects FOR UPDATE TO purge USING (state='reserved' AND expires_at<=now()) WITH CHECK (state='doomed');
CREATE POLICY p_d ON file_objects FOR DELETE TO purge USING (state='doomed');
INSERT INTO file_objects VALUES(tid(7),rid(7,1),'attachment',1,'reserved',now()-interval '1 minute'),(tid(7),rid(7,2),'attachment',1,'reserved',now()-interval '1 minute'),(tid(7),rid(7,3),'attachment',1,'stored',NULL);
Q
fin() { printf "BEGIN;\nSELECT set_config('app.tenant_id',tid(7)::text,true) \\\\g /dev/null\nWITH u AS (UPDATE file_objects SET state='stored' WHERE tenant_id=tid(7) AND id=rid(7,$1) AND state='reserved' RETURNING 1) SELECT 'upload finish matched '||count(*) FROM u;\nSELECT pg_sleep($2) \\\\g /dev/null\nCOMMIT;\n" | S app; }
claim() { echo "WITH u AS (UPDATE file_objects SET state='doomed' WHERE id=rid(7,$1) AND state='reserved' RETURNING 1) SELECT 'purge claim matched '||count(*) FROM u;" | S purge; }
echo "== purge claims first"; claim 1; fin 1 0
echo "== upload finishes first, still uncommitted when purge claims"; fin 2 3 & sleep 1; claim 2; wait
echo "== purge on a stored row"; claim 3; echo "DELETE FROM file_objects WHERE id=rid(7,3) RETURNING 'deleted';" | S purge; echo "(end)"
echo "== removal: records, after comments, uploads and attachments of tenant 1 are gone (not vacuumed)"
cat <<'Q' | S postgres | grep -E 'Trigger|Execution|ERROR'
DROP INDEX attachments_comment;
INSERT INTO attachments SELECT tid(1),gen_random_uuid(),gen_random_uuid(),rid(1,1+g%5000),NULL,'public','f',1,'ready',rid(0,1) FROM generate_series(1,5000) g;
VACUUM ANALYZE;
DELETE FROM attachments WHERE tenant_id=tid(1); DELETE FROM attachment_uploads WHERE tenant_id=tid(1); DELETE FROM comments WHERE tenant_id=tid(1);
EXPLAIN (ANALYZE,COSTS OFF) DELETE FROM records WHERE tenant_id=tid(1);
Q
echo "== tenants 2-20 untouched: $(echo "SELECT (SELECT count(*) FROM records WHERE tenant_id<>tid(1))||' records, '||(SELECT count(*) FROM attachments WHERE tenant_id<>tid(1))||' attachments';" | S postgres)"

######## out1.txt
== E1 key on comments: WAL and size, 20,000 comments, 200-byte bodies, one commit each batch
    step     | wal_bytes_per_comment 
-------------+-----------------------
 without key |                   663
 with key    |                   830
(2 rows)

       indexrelid        | bytes_per_comment 
-------------------------+-------------------
 comments_pkey           |                63
 comments_record         |               111
 comments_visibility_key |               110
(3 rows)

== narrower form (tenant_id,id,visibility)
 narrow_bytes | wide_bytes 
--------------+------------
           63 |        110
(1 row)

 wide_rebuilt_bytes 
--------------------
                 81
(1 row)

== isolation and visibility, as app, tenant 1
internal comment, public file:
ERROR:  insert or update on table "attachments" violates foreign key constraint "attachments_comment_visibility_fkey"
DETAIL:  Key is not present in table "comments".
comment of another ticket:
ERROR:  insert or update on table "attachments" violates foreign key constraint "attachments_comment_visibility_fkey"
DETAIL:  Key is not present in table "comments".
other tenant comment / record / tenant_id:
ERROR:  insert or update on table "attachments" violates foreign key constraint "attachments_comment_visibility_fkey"
DETAIL:  Key is not present in table "comments".
ERROR:  insert or update on table "attachments" violates foreign key constraint "attachments_tenant_id_record_id_fkey"
DETAIL:  Key is not present in table "records".
ERROR:  new row violates row-level security policy for table "attachments"
matching, must pass:
== 2,000 files
                                                                    QUERY PLAN                                                                    
--------------------------------------------------------------------------------------------------------------------------------------------------
 Aggregate (actual rows=1 loops=1)
   Buffers: shared hit=41
   ->  Result (actual rows=2000 loops=1)
         One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-0000-0000-000000000001'::uuid)
         Buffers: shared hit=41
         ->  Bitmap Heap Scan on file_objects (actual rows=2000 loops=1)
               Recheck Cond: (tenant_id = '00000000-0000-0000-0000-000000000001'::uuid)
               Heap Blocks: exact=24
               Buffers: shared hit=41
               ->  Bitmap Index Scan on file_objects_pkey (actual rows=2000 loops=1)
                     Index Cond: (tenant_id = '00000000-0000-0000-0000-000000000001'::uuid)
                     Buffers: shared hit=17
 Planning:
   Buffers: shared hit=28 read=2
 Planning Time: 0.229 ms
 Execution Time: 0.550 ms
(16 rows)

== 20,000 files
                                                                    QUERY PLAN                                                                    
--------------------------------------------------------------------------------------------------------------------------------------------------
 Aggregate (actual rows=1 loops=1)
   Buffers: shared hit=336
   ->  Result (actual rows=20000 loops=1)
         One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-0000-0000-000000000001'::uuid)
         Buffers: shared hit=336
         ->  Seq Scan on file_objects (actual rows=20000 loops=1)
               Filter: (tenant_id = '00000000-0000-0000-0000-000000000001'::uuid)
               Rows Removed by Filter: 9500
               Buffers: shared hit=336
 Planning:
   Buffers: shared hit=17
 Planning Time: 0.277 ms
 Execution Time: 5.110 ms
(13 rows)

 bytes_per_row 
---------------
            41
(1 row)

== 20,000 files, covering index
                                                                    QUERY PLAN                                                                    
--------------------------------------------------------------------------------------------------------------------------------------------------
 Aggregate (actual rows=1 loops=1)
   Buffers: shared hit=336
   ->  Result (actual rows=20000 loops=1)
         One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-0000-0000-000000000001'::uuid)
         Buffers: shared hit=336
         ->  Seq Scan on file_objects (actual rows=20000 loops=1)
               Filter: (tenant_id = '00000000-0000-0000-0000-000000000001'::uuid)
               Rows Removed by Filter: 9500
               Buffers: shared hit=336
 Planning:
   Buffers: shared hit=3
 Planning Time: 0.201 ms
 Execution Time: 5.235 ms
(13 rows)


######## out2.txt
== E3 quota 10 units left = 1: two reservations, 60 bytes each, limit 100
one statement(s): stored bytes (limit 100): 120
two statement(s): stored bytes (limit 100): 60
== E5 ticket update while a reservation holding its foreign-key locks is open (holder sleeps 3 s)
Time: 0.245 ms
Time: 0.887 ms
Time: 0.218 ms
Time: 2.798 ms
Time: 4.761 ms
-- date sweep form, SELECT FOR UPDATE, lock_timeout 1s:
1
== E4 pool of 20: one holder (6 s), 19 waiters of tenant 1, then a ticket save of tenant 2
app connections 20, waiting on the advisory lock 19
ticket save, tenant 2: psql: error: connection to server on socket "/var/run/postgresql/.s.PGSQL.5432" failed: FATAL:  too many connections for role "app"
-- same, waiters use pg_try_advisory_xact_lock and give up
ticket save, tenant 2: ok
== E6 purge against a finishing upload
1 purge lists expired rows: 1   -> it now deletes the object in the store
2 upload finishes: committed
3 purge deletes the row: 0 rows
4 attachments pointing at the deleted object: 1
-- purge with SELECT and DELETE only, trying to claim:
ERROR:  permission denied for table file_objects
ERROR:  permission denied for table file_objects
== E7 legal hold in the purge policy
no right on tenants: ERROR:  permission denied for table tenants
grant but no policy on tenants, NOT EXISTS form: purge sees held rows = 1
same, EXISTS form: held rows = 0
EXISTS form with a policy on tenants: held = 0, not held = 1

######## out3.txt
== wrong order: comments first
== live delete of 1 comment / its foreign-key probe plan: no index on the child key
ERROR:  update or delete on table "comments" violates foreign key constraint "attachments_comment_visibility_fkey" on table "attachments"
DETAIL:  Key (tenant_id, record_id, id, visibility)=(00000000-0000-0000-0000-000000000001, 5f649e24-afcd-658c-cf64-513a5ce71950, 528bd507-b633-48d6-8654-95e14b07907b, public) is still referenced from table "attachments".
                                                                                QUERY PLAN                                                                                
--------------------------------------------------------------------------------------------------------------------------------------------------------------------------
 Result (actual rows=1 loops=1)
   One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-0000-0000-000000000001'::uuid)
   Buffers: shared hit=195
   InitPlan 1 (returns $0)
     ->  Limit (actual rows=1 loops=1)
           Buffers: shared hit=1
           ->  Seq Scan on attachments attachments_1 (actual rows=1 loops=1)
                 Filter: ((comment_id IS NOT NULL) AND (deleted_at IS NOT NULL) AND (tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid))
                 Rows Removed by Filter: 9
                 Buffers: shared hit=1
   ->  Seq Scan on attachments (actual rows=1 loops=1)
         Filter: ((tenant_id = '00000000-0000-0000-0000-000000000001'::uuid) AND (comment_id = $0))
         Rows Removed by Filter: 9749
         Buffers: shared hit=195
 Planning:
   Buffers: shared hit=6
 Planning Time: 0.290 ms
 Execution Time: 1.872 ms
(18 rows)

== right order: attachments, then 5,000 comments, then records
                                 QUERY PLAN                                 
----------------------------------------------------------------------------
 Delete on attachments (actual rows=0 loops=1)
   ->  Seq Scan on attachments (actual rows=5000 loops=1)
         Filter: (tenant_id = '00000000-0000-0000-0000-000000000001'::uuid)
         Rows Removed by Filter: 4750
 Planning Time: 0.264 ms
 Execution Time: 4.750 ms
(6 rows)

                                                     QUERY PLAN                                                      
---------------------------------------------------------------------------------------------------------------------
 Delete on comments (actual rows=0 loops=1)
   ->  Hash Semi Join (actual rows=5000 loops=1)
         Hash Cond: ((comments.tenant_id = "ANY_subquery".tenant_id) AND (comments.id = "ANY_subquery".id))
         ->  Seq Scan on comments (actual rows=20003 loops=1)
         ->  Hash (actual rows=5000 loops=1)
               Buckets: 8192  Batches: 1  Memory Usage: 636kB
               ->  Subquery Scan on "ANY_subquery" (actual rows=5000 loops=1)
                     ->  Limit (actual rows=5000 loops=1)
                           ->  Index Only Scan using comments_pkey on comments comments_1 (actual rows=5000 loops=1)
                                 Index Cond: (tenant_id = '00000000-0000-0000-0000-000000000001'::uuid)
                                 Heap Fetches: 5000
 Planning Time: 0.539 ms
 Trigger for constraint attachments_comment_visibility_fkey: calls=5000
 Execution Time: 2131.428 ms
(14 rows)

== order computed from pg_constraint: children of comments and records
       child        |   parent   
--------------------+------------
 file_objects       | tenants
 attachment_uploads | principals
 attachment_uploads | records
 attachments        | principals
 attachments        | records
 attachments        | comments
(6 rows)

== list, count and per-ticket limit, app role
                                                                                    QUERY PLAN                                                                                    
----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------
 Sort (actual rows=3 loops=1)
   Sort Key: created_at, id
   Sort Method: quicksort  Memory: 25kB
   Buffers: shared hit=8
   ->  Result (actual rows=3 loops=1)
         One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-0000-0000-000000000001'::uuid)
         Buffers: shared hit=8
         ->  Bitmap Heap Scan on attachments (actual rows=3 loops=1)
               Recheck Cond: ((tenant_id = '00000000-0000-0000-0000-000000000001'::uuid) AND (record_id = 'a9857b21-6786-4a55-4b9d-833f250504f1'::uuid) AND (deleted_at IS NULL))
               Filter: (visibility = 'public'::text)
               Rows Removed by Filter: 2
               Heap Blocks: exact=5
               Buffers: shared hit=8
               ->  Bitmap Index Scan on attachments_record (actual rows=5 loops=1)
                     Index Cond: ((tenant_id = '00000000-0000-0000-0000-000000000001'::uuid) AND (record_id = 'a9857b21-6786-4a55-4b9d-833f250504f1'::uuid))
                     Buffers: shared hit=3
 Planning:
   Buffers: shared hit=42
 Planning Time: 0.451 ms
 Execution Time: 0.073 ms
(20 rows)

-- live reservations of one ticket, no index on record_id
                                                                    QUERY PLAN                                                                     
---------------------------------------------------------------------------------------------------------------------------------------------------
 Aggregate (actual rows=1 loops=1)
   Buffers: shared hit=35
   ->  Result (actual rows=2 loops=1)
         One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-0000-0000-000000000001'::uuid)
         Buffers: shared hit=35
         ->  Seq Scan on attachment_uploads (actual rows=2 loops=1)
               Filter: ((tenant_id = '00000000-0000-0000-0000-000000000001'::uuid) AND (record_id = 'a9857b21-6786-4a55-4b9d-833f250504f1'::uuid))
               Rows Removed by Filter: 1999
               Buffers: shared hit=35
 Planning:
   Buffers: shared hit=18
 Planning Time: 0.338 ms
 Execution Time: 0.319 ms
(13 rows)

-- with index (tenant_id, record_id)
                                                                      QUERY PLAN                                                                       
-------------------------------------------------------------------------------------------------------------------------------------------------------
 Aggregate (actual rows=1 loops=1)
   Buffers: shared hit=1 read=2
   ->  Result (actual rows=2 loops=1)
         One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '00000000-0000-0000-0000-000000000001'::uuid)
         Buffers: shared hit=1 read=2
         ->  Index Only Scan using attachment_uploads_record on attachment_uploads (actual rows=2 loops=1)
               Index Cond: ((tenant_id = '00000000-0000-0000-0000-000000000001'::uuid) AND (record_id = 'a9857b21-6786-4a55-4b9d-833f250504f1'::uuid))
               Heap Fetches: 0
               Buffers: shared hit=1 read=2
 Planning:
   Buffers: shared hit=10 read=1
 Planning Time: 0.526 ms
 Execution Time: 0.186 ms
(13 rows)

== purge: due rows, no index, then partial index
                              QUERY PLAN                               
-----------------------------------------------------------------------
 Limit (actual rows=1 loops=1)
   Buffers: shared hit=336
   ->  Seq Scan on file_objects (actual rows=1 loops=1)
         Filter: ((state <> 'stored'::text) AND (expires_at <= now()))
         Rows Removed by Filter: 29003
         Buffers: shared hit=336
 Planning:
   Buffers: shared hit=47
 Planning Time: 0.233 ms
 Execution Time: 4.162 ms
(10 rows)

                                   QUERY PLAN                                    
---------------------------------------------------------------------------------
 Limit (actual rows=1 loops=1)
   Buffers: shared hit=1 read=1
   ->  Index Scan using file_objects_due on file_objects (actual rows=1 loops=1)
         Index Cond: (expires_at <= now())
         Buffers: shared hit=1 read=1
 Planning:
   Buffers: shared hit=31 read=1
 Planning Time: 0.363 ms
 Execution Time: 0.038 ms
(9 rows)


######## out4.txt
== E5b holder keeps key-share lock 8 s
UPDATE records SET version=version+1 WHERE tenant_id=tid(1) AND id=rid(1,7):
Time: 1.358 ms
Time: 4.258 ms
SELECT 'locked' FROM records WHERE tenant_id=tid(1) AND id=rid(1,7) FOR UPDATE:
Time: 1002.044 ms (00:01.002)
ERROR:  canceling statement due to lock timeout
CONTEXT:  while locking tuple (91,15) in relation "records"
Time: 0.465 ms
== E8b delete 5,000 comments after the tenant's attachments were deleted
--- no child index, not vacuumed
Trigger for constraint attachments_comment_visibility_fkey: time=2770.261 calls=5000
Execution Time: 2799.115 ms
--- no child index, vacuumed
Trigger for constraint attachments_comment_visibility_fkey: time=201.933 calls=5000
Execution Time: 217.974 ms
--- partial child index, not vacuumed
Trigger for constraint attachments_comment_visibility_fkey: time=113.228 calls=5000
Execution Time: 132.452 ms
--- partial child index, vacuumed
Trigger for constraint attachments_comment_visibility_fkey: time=118.418 calls=5000
Execution Time: 153.957 ms
== other tenants' rows left in attachments: 4750|194

######## out5.txt
== purge claims first
purge claim matched 1
upload finish matched 0
== upload finishes first, still uncommitted when purge claims
upload finish matched 1
purge claim matched 0
== purge on a stored row
purge claim matched 0
(end)
== removal: records, after comments, uploads and attachments of tenant 1 are gone (not vacuumed)
Trigger for constraint comments_tenant_id_record_id_fkey: time=254.801 calls=5000
Trigger for constraint attachment_uploads_tenant_id_record_id_fkey: time=121.867 calls=5000
Trigger for constraint attachments_tenant_id_record_id_fkey: time=2730.889 calls=5000
Execution Time: 3119.398 ms
== tenants 2-20 untouched: 4750 records, 4750 attachments

````
