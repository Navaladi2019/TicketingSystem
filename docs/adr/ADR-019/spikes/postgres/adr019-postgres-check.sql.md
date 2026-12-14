# adr019-postgres-check.sql

Archived spike file for ADR-019 (TICK-1558). Kept as Markdown so the docs-only CI rule applies.

~~~~sql
\set ON_ERROR_STOP off
\pset pager off
SET max_parallel_workers_per_gather=0;
CREATE ROLE app NOLOGIN;
CREATE TABLE records(tenant_id uuid,id uuid,entity_definition_id uuid,state text default 'open',assignment_group_id uuid,px_ts_1 timestamptz,px_list_at timestamptz,data jsonb,PRIMARY KEY(tenant_id,id));
CREATE TABLE rfv_ts(tenant_id uuid NOT NULL,field_id uuid NOT NULL,record_id uuid NOT NULL,ord smallint NOT NULL,value timestamptz NOT NULL,PRIMARY KEY(tenant_id,record_id,field_id,ord));
CREATE INDEX rfv_ts_value ON rfv_ts(tenant_id,field_id,value,record_id);
CREATE INDEX records_px_ts_1_grp ON records(tenant_id,entity_definition_id,px_ts_1,assignment_group_id,px_list_at DESC,id DESC) WHERE px_ts_1 IS NOT NULL;
CREATE INDEX records_px_ts_1_plain ON records(tenant_id,entity_definition_id,px_ts_1,px_list_at DESC,id DESC) WHERE px_ts_1 IS NOT NULL;
CREATE TABLE fired(tenant_id uuid,record_id uuid,definition_id uuid,due_value date,outbox_id uuid NOT NULL,created_at timestamptz NOT NULL DEFAULT now(),PRIMARY KEY(tenant_id,record_id,definition_id,due_value));
\set T '''00000000-0000-0000-0000-00000000000a'''
\set E '''00000000-0000-0000-0000-0000000000e1'''
\set F '''00000000-0000-0000-0000-0000000000f1'''
\set D '''00000000-0000-0000-0000-0000000000d1'''
INSERT INTO records SELECT CASE WHEN i%5=0 THEN '00000000-0000-0000-0000-00000000000b' ELSE :T END::uuid, md5(i::text)::uuid, :E::uuid,'open',md5('g'||i%20)::uuid,'2027-01-01Z'::timestamptz+(i%730)*interval '1 day',now(),jsonb_build_object('pad',repeat('x',300)) FROM generate_series(1,20000) i;
INSERT INTO rfv_ts SELECT tenant_id,:F::uuid,id,0,px_ts_1 FROM records;
INSERT INTO fired SELECT tenant_id,id,:D::uuid,(px_ts_1 AT TIME ZONE 'UTC')::date,gen_random_uuid() FROM records WHERE px_ts_1>='2027-06-01Z' AND px_ts_1<'2027-06-03Z';
DO $$ DECLARE t text; BEGIN FOREACH t IN ARRAY ARRAY['records','rfv_ts','fired'] LOOP EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY; ALTER TABLE %I FORCE ROW LEVEL SECURITY; CREATE POLICY p ON %I TO app USING (tenant_id = NULLIF(current_setting(''app.tenant_id'',true),'''')::uuid); GRANT SELECT,INSERT ON %I TO app',t,t,t,t); END LOOP; END $$;
VACUUM ANALYZE;
SELECT version();
BEGIN; SET LOCAL ROLE app; SELECT set_config('app.tenant_id',:T,true);
\echo === P1 side table
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF)
SELECT v.record_id,v.value FROM rfv_ts v WHERE v.tenant_id=:T AND v.field_id=:F AND v.value>='2027-06-01Z' AND v.value<'2027-06-04Z'
 AND NOT EXISTS(SELECT 1 FROM fired f WHERE f.tenant_id=v.tenant_id AND f.record_id=v.record_id AND f.definition_id=:D AND f.due_value=(v.value AT TIME ZONE 'UTC')::date)
ORDER BY v.value,v.record_id LIMIT 500;
\echo === P2 promoted slot
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF)
SELECT r.id,r.px_ts_1 FROM records r WHERE r.tenant_id=:T AND r.entity_definition_id=:E AND r.px_ts_1>='2027-06-01Z' AND r.px_ts_1<'2027-06-04Z'
 AND NOT EXISTS(SELECT 1 FROM fired f WHERE f.tenant_id=r.tenant_id AND f.record_id=r.id AND f.definition_id=:D AND f.due_value=(r.px_ts_1 AT TIME ZONE 'UTC')::date)
ORDER BY r.px_ts_1,r.id LIMIT 500;
\echo === P3 wrong form: expression on the column
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF)
SELECT v.record_id FROM rfv_ts v WHERE v.tenant_id=:T AND v.field_id=:F AND ((v.value AT TIME ZONE 'UTC')::date - 30) BETWEEN '2027-05-02' AND '2027-05-04';
COMMIT;
\echo === links
CREATE TABLE record_link_types(tenant_id uuid,key text,single_from boolean NOT NULL,single_to boolean NOT NULL,PRIMARY KEY(tenant_id,key),UNIQUE(tenant_id,key,single_from,single_to));
CREATE TABLE record_links(tenant_id uuid NOT NULL,link_type text NOT NULL,from_id uuid NOT NULL,to_id uuid NOT NULL,single_from boolean NOT NULL,single_to boolean NOT NULL,PRIMARY KEY(tenant_id,link_type,from_id,to_id),
 FOREIGN KEY(tenant_id,from_id) REFERENCES records,FOREIGN KEY(tenant_id,to_id) REFERENCES records);
CREATE UNIQUE INDEX record_links_single_from ON record_links(tenant_id,link_type,to_id) WHERE single_from;
CREATE UNIQUE INDEX record_links_single_to ON record_links(tenant_id,link_type,from_id) WHERE single_to;
INSERT INTO record_link_types VALUES(:T,'affects',false,false),(:T,'covers',true,false);
\echo -- L1 ADR shape: a wrong flag gives one child two parents (both inserts succeed)
BEGIN;
INSERT INTO record_links VALUES(:T,'covers',md5('1')::uuid,md5('2')::uuid,true,false);
INSERT INTO record_links VALUES(:T,'covers',md5('3')::uuid,md5('2')::uuid,false,false);
SELECT count(*) AS parents FROM record_links WHERE link_type='covers' AND to_id=md5('2')::uuid;
ROLLBACK;
INSERT INTO record_links SELECT :T::uuid,'affects',md5(i::text)::uuid,md5((i+j)::text)::uuid,false,false FROM generate_series(1,19900) i,generate_series(1,4) j WHERE i%5<>0 AND (i+j)%5<>0;
ALTER TABLE record_links ENABLE ROW LEVEL SECURITY; ALTER TABLE record_links FORCE ROW LEVEL SECURITY;
CREATE POLICY p ON record_links TO app USING (tenant_id = NULLIF(current_setting('app.tenant_id',true),'')::uuid) WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id',true),'')::uuid); GRANT SELECT,INSERT,DELETE ON record_links TO app;
VACUUM ANALYZE record_links; SELECT count(*) FROM record_links;
\echo -- L2 from the to end, many_to_many, ADR indexes
BEGIN; SET LOCAL ROLE app; SELECT set_config('app.tenant_id',:T,true);
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) SELECT from_id FROM record_links WHERE tenant_id=:T AND link_type='affects' AND to_id=md5('777')::uuid;
\echo -- L2b from the from end, no link type
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) SELECT link_type,to_id FROM record_links WHERE tenant_id=:T AND from_id=md5('777')::uuid;
COMMIT;
SELECT pg_size_pretty(pg_relation_size('record_links')) heap, pg_relation_size('record_links_pkey') pk;
\echo -- L3 proposed keys + registry FK
ALTER TABLE record_links DROP CONSTRAINT record_links_pkey, ADD PRIMARY KEY(tenant_id,from_id,link_type,to_id);
CREATE INDEX record_links_to ON record_links(tenant_id,to_id,link_type,from_id);
ALTER TABLE record_links ADD CONSTRAINT record_links_type_fkey FOREIGN KEY(tenant_id,link_type,single_from,single_to) REFERENCES record_link_types(tenant_id,key,single_from,single_to);
VACUUM ANALYZE record_links;
BEGIN; SET LOCAL ROLE app; SELECT set_config('app.tenant_id',:T,true);
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) SELECT from_id FROM record_links WHERE tenant_id=:T AND link_type='affects' AND to_id=md5('777')::uuid;
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) SELECT link_type,to_id FROM record_links WHERE tenant_id=:T AND from_id=md5('777')::uuid;
COMMIT;
\echo -- L4 wrong flag: must fail
INSERT INTO record_links VALUES(:T,'covers',md5('3')::uuid,md5('2')::uuid,false,false);
\echo -- L5 right flag, then second parent: first ok, second fails
INSERT INTO record_links VALUES(:T,'covers',md5('1')::uuid,md5('2')::uuid,true,false);
INSERT INTO record_links VALUES(:T,'covers',md5('3')::uuid,md5('2')::uuid,true,false);
\echo -- L6 change cardinality or remove type while links exist: both must fail
UPDATE record_link_types SET single_from=false WHERE key='covers';
DELETE FROM record_link_types WHERE key='affects';
\echo -- L7 no links left: change succeeds
DELETE FROM record_links WHERE link_type='covers'; UPDATE record_link_types SET single_from=false WHERE key='covers';
SELECT relname,pg_relation_size(oid) bytes,round(pg_relation_size(oid)::numeric/(SELECT count(*) FROM record_links),1) per_link FROM pg_class WHERE relname IN('record_links','record_links_pkey','record_links_to','record_links_single_from','record_links_single_to');
\echo === fired size, 100k rows
TRUNCATE fired;
INSERT INTO fired SELECT :T::uuid,gen_random_uuid(),:D::uuid,'2027-01-01',gen_random_uuid() FROM generate_series(1,100000);
VACUUM ANALYZE fired;
SELECT pg_relation_size('fired')/100000.0 heap_b,pg_relation_size('fired_pkey')/100000.0 pk_b;

~~~~
