# adr019-record-links-live.sql

Archived spike file for ADR-019 (TICK-1558). Kept as Markdown so the docs-only CI rule applies.

~~~~sql
\set ON_ERROR_STOP off
\set VERBOSITY terse
\pset pager off
-- Throwaway check, not a migration. Live table and audit check are copied from db/migrations; records, principals, audit_log are cut down.
CREATE ROLE nava_migrator NOLOGIN; CREATE ROLE nava_app NOLOGIN; CREATE ROLE nava_worker NOLOGIN;
CREATE SCHEMA IF NOT EXISTS public; GRANT ALL ON SCHEMA public TO nava_migrator;
SET ROLE nava_migrator;
CREATE TABLE records(tenant_id uuid,id uuid,PRIMARY KEY(tenant_id,id));
CREATE TABLE principals(tenant_id uuid,id uuid,PRIMARY KEY(tenant_id,id));
CREATE TABLE audit_log(tenant_id uuid NOT NULL,occurred_at timestamptz NOT NULL DEFAULT now(),txid xid8 NOT NULL DEFAULT pg_current_xact_id(),subject_type text,subject_id uuid,action text);
CREATE INDEX ON audit_log(tenant_id,subject_type,subject_id);
\i /w/commit_check.sql
\i /w/live_links.sql
GRANT SELECT ON records,principals TO nava_app,nava_worker;
GRANT SELECT,INSERT ON record_links,audit_log TO nava_app;
DO $$ DECLARE t text; BEGIN FOREACH t IN ARRAY ARRAY['records','principals','audit_log'] LOOP EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY; ALTER TABLE %I FORCE ROW LEVEL SECURITY; CREATE POLICY p ON %I TO nava_app,nava_worker USING (tenant_id = NULLIF(current_setting(''app.tenant_id'',true),'''')::uuid)',t,t,t); END LOOP; END $$;
RESET ROLE;
\set T '''00000000-0000-0000-0000-00000000000a'''
\set P '''00000000-0000-0000-0000-0000000000a1'''
INSERT INTO records SELECT CASE WHEN i%5=0 THEN '00000000-0000-0000-0000-00000000000b' ELSE :T END::uuid,md5(i::text)::uuid FROM generate_series(1,20000) i;
INSERT INTO principals VALUES(:T,:P),('00000000-0000-0000-0000-00000000000b',:P);
BEGIN;
INSERT INTO record_links(tenant_id,id,source_record_id,target_record_id,link_type,created_by)
 SELECT CASE WHEN i%5=0 THEN '00000000-0000-0000-0000-00000000000b' ELSE :T END::uuid,gen_random_uuid(),md5(i::text)::uuid,md5((i+j)::text)::uuid,'relates_to',:P::uuid FROM generate_series(1,19900) i, unnest(ARRAY[5,10,15]) j;
INSERT INTO audit_log(tenant_id,subject_type,subject_id,action) SELECT tenant_id,'record_link',id,'create' FROM record_links;
COMMIT;
VACUUM ANALYZE; SELECT count(*) AS existing_links, version() FROM record_links;
CREATE TABLE before AS SELECT md5(string_agg(l::text,'' ORDER BY id)) h FROM (SELECT tenant_id,id,source_record_id,target_record_id,link_type,created_by,created_at FROM record_links) l;
SELECT relfilenode AS before_file FROM pg_class WHERE relname='record_links' \gset
\echo === M1 expand, as nava_migrator, one transaction
\timing on
BEGIN; SET LOCAL ROLE nava_migrator; SET LOCAL lock_timeout='5s';
CREATE TABLE record_link_types(tenant_id uuid NOT NULL,key text NOT NULL,single_source boolean NOT NULL,single_target boolean NOT NULL,
 CONSTRAINT record_link_types_pkey PRIMARY KEY(tenant_id,key),
 CONSTRAINT record_link_types_flags_key UNIQUE(tenant_id,key,single_source,single_target),
 CONSTRAINT record_link_types_key_check CHECK(key <> 'relates_to'));
ALTER TABLE record_link_types ENABLE ROW LEVEL SECURITY; ALTER TABLE record_link_types FORCE ROW LEVEL SECURITY;
CREATE POLICY s ON record_link_types FOR SELECT TO nava_app,nava_worker USING(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
CREATE POLICY i ON record_link_types FOR INSERT TO nava_app WITH CHECK(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
CREATE POLICY u ON record_link_types FOR UPDATE TO nava_app USING(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
CREATE POLICY d ON record_link_types FOR DELETE TO nava_app USING(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
GRANT SELECT,INSERT,UPDATE,DELETE ON record_link_types TO nava_app; GRANT SELECT ON record_link_types TO nava_worker;
ALTER TABLE record_links ADD COLUMN single_source boolean, ADD COLUMN single_target boolean, ADD COLUMN created_by_system text,
 ALTER COLUMN created_by DROP NOT NULL,
 DROP CONSTRAINT record_links_link_type_check,
 ADD CONSTRAINT record_links_type_flags_check CHECK(num_nulls(single_source,single_target)=CASE WHEN link_type='relates_to' THEN 2 ELSE 0 END) NOT VALID,
 ADD CONSTRAINT record_links_created_by_system_check CHECK(created_by_system IN ('workflow')) NOT VALID,
 ADD CONSTRAINT record_links_creator_check CHECK(num_nonnulls(created_by,created_by_system)=1) NOT VALID,
 ADD CONSTRAINT record_links_type_fkey FOREIGN KEY(tenant_id,link_type,single_source,single_target) REFERENCES record_link_types(tenant_id,key,single_source,single_target);
CREATE POLICY record_links_select_worker ON record_links FOR SELECT TO nava_worker USING(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
CREATE POLICY record_links_insert_worker ON record_links FOR INSERT TO nava_worker WITH CHECK(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
CREATE POLICY record_links_delete ON record_links FOR DELETE TO nava_app,nava_worker USING(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
GRANT SELECT,INSERT,DELETE ON record_links TO nava_app,nava_worker; GRANT SELECT,INSERT ON audit_log TO nava_worker;
COMMIT;
\echo === M2 new indexes, online
SET ROLE nava_migrator;
CREATE UNIQUE INDEX CONCURRENTLY record_links_source_type ON record_links(tenant_id,source_record_id,link_type,target_record_id);
CREATE INDEX CONCURRENTLY record_links_target_type ON record_links(tenant_id,target_record_id,link_type,source_record_id);
CREATE UNIQUE INDEX CONCURRENTLY record_links_relates_to_pair ON record_links(tenant_id,LEAST(source_record_id,target_record_id),GREATEST(source_record_id,target_record_id)) WHERE link_type='relates_to';
CREATE UNIQUE INDEX CONCURRENTLY record_links_single_source ON record_links(tenant_id,link_type,target_record_id) WHERE single_source;
CREATE UNIQUE INDEX CONCURRENTLY record_links_single_target ON record_links(tenant_id,link_type,source_record_id) WHERE single_target;
\echo === M3 drop replaced indexes, validate checks
DROP INDEX CONCURRENTLY record_links_source; DROP INDEX CONCURRENTLY record_links_target; DROP INDEX CONCURRENTLY record_links_pair;
ALTER TABLE record_links VALIDATE CONSTRAINT record_links_type_flags_check;
ALTER TABLE record_links VALIDATE CONSTRAINT record_links_created_by_system_check;
ALTER TABLE record_links VALIDATE CONSTRAINT record_links_creator_check;
RESET ROLE;
\timing off
SELECT relfilenode=:before_file AS not_rewritten FROM pg_class WHERE relname='record_links';
SELECT h=(SELECT md5(string_agg(l::text,'' ORDER BY id)) FROM (SELECT tenant_id,id,source_record_id,target_record_id,link_type,created_by,created_at FROM record_links) l) AS rows_unchanged FROM before;
SELECT conname,convalidated FROM pg_constraint WHERE conrelid='record_links'::regclass ORDER BY 1;
VACUUM ANALYZE record_links;
-- helper: link + audit entry, as the pipeline does
CREATE FUNCTION addlink(t text,a int,b int,sf boolean,st boolean,who text default 'p') RETURNS uuid LANGUAGE sql AS $$
 WITH l AS (INSERT INTO record_links(tenant_id,id,source_record_id,target_record_id,link_type,single_source,single_target,created_by,created_by_system)
  VALUES('00000000-0000-0000-0000-00000000000a',gen_random_uuid(),md5(a::text)::uuid,md5(b::text)::uuid,t,sf,st,CASE WHEN who='p' THEN '00000000-0000-0000-0000-0000000000a1'::uuid END,CASE WHEN who<>'p' THEN who END)
  ON CONFLICT(tenant_id,source_record_id,link_type,target_record_id) DO NOTHING RETURNING tenant_id,id),
 e AS (INSERT INTO audit_log(tenant_id,subject_type,subject_id,action) SELECT tenant_id,'record_link',id,'create' FROM l RETURNING subject_id) SELECT subject_id FROM e $$;
SELECT set_config('app.tenant_id',:T,false) \gset
SET ROLE nava_app;
INSERT INTO record_link_types VALUES(:T,'affects',false,false),(:T,'covers',true,false);
\echo === C1 relates_to, INSERT as the code on main writes it (no new columns): ok
BEGIN; WITH l AS (INSERT INTO record_links(tenant_id,id,source_record_id,target_record_id,link_type,created_by) VALUES(:T,gen_random_uuid(),md5('1')::uuid,md5('3')::uuid,'relates_to',:P) RETURNING *) INSERT INTO audit_log(tenant_id,subject_type,subject_id,action) SELECT tenant_id,'record_link',id,'create' FROM l; COMMIT;
\echo === C2 relates_to reversed: must fail (record_links_relates_to_pair)
SELECT addlink('relates_to',3,1,null,null);
\echo === C3 directed A->B then B->A: both ok; repeat A->B: no row
SELECT addlink('affects',1,3,false,false) IS NOT NULL ab, addlink('affects',3,1,false,false) IS NOT NULL ba;
SELECT addlink('affects',1,3,false,false) IS NOT NULL repeat_wrote;
\echo === C4 covers: first parent ok, exact repeat no row, second parent fails
SELECT addlink('covers',1,2,true,false) IS NOT NULL first;
SELECT addlink('covers',1,2,true,false) IS NOT NULL repeat_wrote;
SELECT addlink('covers',3,2,true,false);
\echo === C5 wrong flag, missing flags, half flags, flags on relates_to, unknown type: all must fail
SELECT addlink('covers',3,2,false,false);
SELECT addlink('covers',3,2,null,null);
SELECT addlink('covers',3,2,null,false);
SELECT addlink('relates_to',6,7,false,false);
SELECT addlink('nope',6,7,false,false);
\echo === C6 cardinality change or removal while links exist: must fail; a type with no links: ok
UPDATE record_link_types SET single_source=false WHERE key='covers';
DELETE FROM record_link_types WHERE key='affects';
INSERT INTO record_link_types VALUES(:T,'empty',false,false); UPDATE record_link_types SET single_target=true WHERE key='empty'; DELETE FROM record_link_types WHERE key='empty';
\echo === C7 tenant defines relates_to: must fail
INSERT INTO record_link_types VALUES(:T,'relates_to',false,false);
SET ROLE nava_worker;
\echo === C8 workflow write ok; unknown system word, both creators, no creator: must fail
SELECT addlink('affects',6,7,false,false,'workflow') IS NOT NULL wf;
SELECT addlink('affects',6,8,false,false,'nobody');
INSERT INTO record_links(tenant_id,id,source_record_id,target_record_id,link_type,single_source,single_target,created_by,created_by_system) VALUES(:T,gen_random_uuid(),md5('6')::uuid,md5('8')::uuid,'affects',false,false,:P,'workflow');
INSERT INTO record_links(tenant_id,id,source_record_id,target_record_id,link_type,single_source,single_target) VALUES(:T,gen_random_uuid(),md5('6')::uuid,md5('8')::uuid,'affects',false,false);
\echo === C9 unlink with no audit entry: must fail at commit; with one: ok
DELETE FROM record_links WHERE link_type='affects' AND source_record_id=md5('6')::uuid;
WITH l AS (DELETE FROM record_links WHERE link_type='affects' AND source_record_id=md5('6')::uuid RETURNING *) INSERT INTO audit_log(tenant_id,subject_type,subject_id,action) SELECT tenant_id,'record_link',id,'delete' FROM l;
\echo === C10 worker sees no other tenant
SELECT count(*) other_tenant FROM record_links WHERE tenant_id='00000000-0000-0000-0000-00000000000b';
\echo === Q1 ListLinks as on main
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF,SUMMARY OFF) SELECT * FROM record_links WHERE tenant_id=:T AND (source_record_id=md5('777')::uuid OR target_record_id=md5('777')::uuid) ORDER BY created_at,id LIMIT 100;
\echo === Q2 typed lookup from each end
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF,SUMMARY OFF) SELECT target_record_id FROM record_links WHERE tenant_id=:T AND source_record_id=md5('777')::uuid AND link_type='relates_to';
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF,SUMMARY OFF) SELECT source_record_id FROM record_links WHERE tenant_id=:T AND target_record_id=md5('777')::uuid AND link_type='relates_to';
\echo === Q3 pair lookup as on main (LinkBetween)
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF,SUMMARY OFF) SELECT id FROM record_links WHERE tenant_id=:T AND link_type='relates_to' AND ((source_record_id=md5('777')::uuid AND target_record_id=md5('782')::uuid) OR (source_record_id=md5('782')::uuid AND target_record_id=md5('777')::uuid));
RESET ROLE;
SELECT relname,pg_relation_size(oid)/(SELECT count(*) FROM record_links) bytes_per_link FROM pg_class WHERE relname LIKE 'record_links%' ORDER BY 1;

~~~~
