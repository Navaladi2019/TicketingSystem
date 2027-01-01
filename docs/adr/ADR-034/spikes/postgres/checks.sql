\set ON_ERROR_STOP 1
SET session_replication_role=replica;
INSERT INTO tenants(id,state) VALUES('a0000000-0000-4000-8000-000000000001','active');
SELECT string_agg(attname||':'||format_type(atttypid,atttypmod),', ') FROM pg_attribute WHERE attrelid='entity_definitions'::regclass AND attnum>0 AND attnotnull AND NOT atthasdef;
INSERT INTO records(tenant_id,id,version,entity_definition_id,schema_version,number,state,data)
SELECT 'a0000000-0000-4000-8000-000000000001', ('b0000000-0000-4000-8000-'||lpad(i::text,12,'0'))::uuid,1,'d0000000-0000-4000-8000-000000000001',1,'T-'||i,'not_approved','{"amount":400}' FROM generate_series(1,20000) i;
RESET session_replication_role; ANALYZE records;
\set ON_ERROR_STOP 1
SELECT pg_relation_filenode('records') AS before_node, pg_relation_size('records') AS before_size;
\timing on
BEGIN; SET LOCAL lock_timeout='5s';
ALTER TABLE records ADD COLUMN move_checked_version bigint;
DROP TRIGGER records_audit_commit_check ON records;
CREATE CONSTRAINT TRIGGER records_audit_commit_check
    AFTER INSERT OR DELETE OR UPDATE OF version, schema_version, state, requester_id, assignee_id,
        assignment_group_id, org_unit_id, updated_at, data, dormant_data, causation_origin_id, causation_depth, move_checked_version ON records
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION audit_commit_check('record','id');
CREATE TABLE move_guard(tenant_id uuid NOT NULL, entity_definition_id uuid NOT NULL, from_state text NOT NULL, to_state text NOT NULL, closed boolean NOT NULL,
 group_ids uuid[] NOT NULL DEFAULT '{}', workflow_ids uuid[] NOT NULL DEFAULT '{}',
 PRIMARY KEY(tenant_id,entity_definition_id,from_state,to_state), CHECK(from_state<>to_state),
 CHECK (closed = (cardinality(group_ids)+cardinality(workflow_ids)=0)),
 CHECK (array_position(group_ids,NULL) IS NULL AND array_position(workflow_ids,NULL) IS NULL));
ALTER TABLE move_guard ENABLE ROW LEVEL SECURITY; ALTER TABLE move_guard FORCE ROW LEVEL SECURITY;
CREATE POLICY s ON move_guard FOR SELECT TO nava_app,nava_worker USING (tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
CREATE POLICY i ON move_guard FOR INSERT TO nava_app WITH CHECK (tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
CREATE POLICY d ON move_guard FOR DELETE TO nava_app USING (tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
GRANT SELECT,INSERT,DELETE ON move_guard TO nava_app; GRANT SELECT ON move_guard TO nava_worker;
GRANT UPDATE(move_checked_version) ON records TO nava_app,nava_worker;
CREATE TABLE approval_guard(tenant_id uuid, entity_definition_id uuid, state text, PRIMARY KEY(tenant_id,entity_definition_id,state));
ALTER TABLE approval_guard ENABLE ROW LEVEL SECURITY; ALTER TABLE approval_guard FORCE ROW LEVEL SECURITY;
CREATE POLICY s ON approval_guard FOR SELECT TO nava_app,nava_worker USING (tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
GRANT SELECT ON approval_guard TO nava_app,nava_worker;
CREATE FUNCTION move_guard_check() RETURNS trigger LANGUAGE plpgsql SECURITY INVOKER SET search_path=pg_catalog,public AS $$
DECLARE c boolean; BEGIN
 IF NULLIF(current_setting('app.tenant_id',true),'')::uuid IS DISTINCT FROM NEW.tenant_id THEN RAISE EXCEPTION 'tenant_mismatch'; END IF;
 SELECT m.closed INTO c FROM public.move_guard m WHERE m.tenant_id=NEW.tenant_id AND m.entity_definition_id=NEW.entity_definition_id AND m.from_state=OLD.state AND m.to_state=NEW.state;
 IF FOUND THEN
  IF c THEN RAISE EXCEPTION 'move_closed'; END IF;
  IF NEW.move_checked_version IS DISTINCT FROM NEW.version THEN RAISE EXCEPTION 'move_not_checked'; END IF;
 END IF;
 RETURN NEW; END $$;
CREATE TRIGGER records_state_guard BEFORE UPDATE OF state ON records FOR EACH ROW WHEN (OLD.state IS DISTINCT FROM NEW.state) EXECUTE FUNCTION move_guard_check();
SELECT mode FROM pg_locks WHERE relation='records'::regclass AND pid=pg_backend_pid() ORDER BY 1;
COMMIT;
\timing off
SELECT pg_relation_filenode('records') AS after_node, pg_relation_size('records') AS after_size;
-- only from here: no audit rows are written in these tests
ALTER TABLE records DISABLE TRIGGER records_audit_commit_check;
ALTER SYSTEM SET track_functions='pl'; SELECT pg_reload_conf();
\set VERBOSITY terse
SET ROLE nava_app; SET app.tenant_id='a0000000-0000-4000-8000-000000000001';
\set T '''a0000000-0000-4000-8000-000000000001'''
\set D '''d0000000-0000-4000-8000-000000000001'''
\set G '''{c0000000-0000-4000-8000-000000000001}'''
\set R1 '''b0000000-0000-4000-8000-000000000002'''
INSERT INTO move_guard VALUES(:T,:D,'not_approved','checked',false,:G),(:T,:D,'checked','approved',false,:G),(:T,:D,'not_approved','closed',true,'{}');
\echo A self arrow: expect check violation
INSERT INTO move_guard VALUES(:T,:D,'checked','checked',false,:G);
\echo B open with empty only: expect check violation
INSERT INTO move_guard VALUES(:T,:D,'x','y',false);
\echo C nava_app UPDATE and upsert on move_guard: expect permission denied
UPDATE move_guard SET closed=false;
\echo D size before, checked move, later plain save keeps value
RESET ROLE; SELECT h.lp_len, h.t_hoff FROM records r, LATERAL heap_page_items(get_raw_page('records',(r.ctid::text::point)[0]::int)) h WHERE r.id=:R1 AND h.lp=(r.ctid::text::point)[1]; SET ROLE nava_app;
UPDATE records SET state='checked',version=version+1,move_checked_version=version+1 WHERE id=:R1;
RESET ROLE; SELECT h.lp_len, h.t_hoff FROM records r, LATERAL heap_page_items(get_raw_page('records',(r.ctid::text::point)[0]::int)) h WHERE r.id=:R1 AND h.lp=(r.ctid::text::point)[1]; SET ROLE nava_app;
UPDATE records SET state=state,version=version+1,updated_at=now() WHERE id=:R1 RETURNING version,move_checked_version;
\echo E checked move then state change without version bump: does it pass?
UPDATE records SET state='not_approved',version=version+1 WHERE id=:R1;
UPDATE records SET state='checked',version=version+1,move_checked_version=version+1 WHERE id=:R1;
UPDATE records SET state='approved' WHERE id=:R1;
RESET ROLE; SELECT pg_sleep(1.5); SELECT funcname,calls FROM pg_stat_user_functions WHERE funcname='move_guard_check';
\echo F plan of the combined read as nava_app
INSERT INTO move_guard SELECT :T, gen_random_uuid(),'s'||i%7,'t'||i,false,:G FROM generate_series(1,20000) i;
INSERT INTO move_guard SELECT gen_random_uuid(), gen_random_uuid(),'s'||i%7,'t'||i,false,:G FROM generate_series(1,20000) i;
ANALYZE move_guard; SET ROLE nava_app;
EXPLAIN (ANALYZE,BUFFERS,TIMING OFF,COSTS OFF) SELECT m.closed,m.group_ids,m.workflow_ids,EXISTS(SELECT 1 FROM approval_guard a WHERE a.tenant_id=:T AND a.entity_definition_id=:D AND a.state='checked') FROM (SELECT 1) o LEFT JOIN move_guard m ON m.tenant_id=:T AND m.entity_definition_id=:D AND m.from_state='not_approved' AND m.to_state='checked';
RESET ROLE; SELECT pg_size_pretty(pg_total_relation_size('move_guard')) size_40003_rows;
