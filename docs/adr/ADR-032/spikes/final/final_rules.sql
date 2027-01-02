-- The trigger and the people rule in the wording of ADR-032 (simplified tables from ../rev-1/schema.sql).
\set VERBOSITY terse
CREATE OR REPLACE FUNCTION public.approval_guard_check() RETURNS trigger LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $$BEGIN
 IF NEW.tenant_id IS DISTINCT FROM NULLIF(current_setting('app.tenant_id', true),'')::uuid THEN
  RAISE EXCEPTION 'approval_guard: tenant mismatch' USING ERRCODE='NV002'; END IF;
 IF EXISTS(SELECT 1 FROM public.approval_guard g WHERE g.tenant_id=NEW.tenant_id AND g.entity_definition_id=NEW.def AND g.state=NEW.state)
  AND NOT EXISTS(SELECT 1 FROM public.approval_request a WHERE a.tenant_id=NEW.tenant_id AND a.record_id=NEW.id AND a.state='approved'
    AND a.from_state=OLD.state AND a.to_state=NEW.state AND a.applied_version=NEW.version AND a.closed_at=now())
 THEN RAISE EXCEPTION 'approval_required' USING ERRCODE='NV001'; END IF; RETURN NEW; END$$;
CREATE TABLE workflow_cause(tenant_id uuid, outbox_id text, ref_outbox_id text, people text[], PRIMARY KEY(tenant_id,outbox_id));
-- Everyone in every row of a run; NULL if one row is NULL or the start row is gone.
CREATE FUNCTION public.run_people(t uuid, run text) RETURNS text[] LANGUAGE sql STABLE SET search_path = pg_catalog, public AS $$
 SELECT CASE WHEN coalesce(bool_or(c.outbox_id=run),false) AND NOT bool_or(c.people IS NULL)
  THEN ARRAY(SELECT DISTINCT p FROM public.workflow_cause x, unnest(x.people) p WHERE x.tenant_id=t AND x.ref_outbox_id=run ORDER BY p) END
 FROM public.workflow_cause c WHERE c.tenant_id=t AND c.ref_outbox_id=run $$;
\set t '''00000000-0000-0000-0000-00000000000a'''
\set r '''00000000-0000-0000-0000-000000000001'''
INSERT INTO approval_guard VALUES(:t,'00000000-0000-0000-0000-0000000000d1','approved');
INSERT INTO records(tenant_id,id,state,data) VALUES(:t,:r,'draft','{}');
\echo 1 table owner that skips row security, no tenant set (expect tenant mismatch)
UPDATE records SET state='approved',version=2 WHERE id=:r;
\echo 2 same, another tenant set (expect tenant mismatch)
SET app.tenant_id='00000000-0000-0000-0000-00000000000b'; UPDATE records SET state='approved',version=2 WHERE id=:r;
\echo 3 nava_app, right tenant, no approval (expect approval_required)
SET app.tenant_id='00000000-0000-0000-0000-00000000000a'; SET ROLE nava_app; UPDATE records SET state='approved',version=2 WHERE id=:r;
\echo 4 a temporary table named approval_guard does not hide the real one (expect approval_required)
RESET ROLE; CREATE TEMP TABLE approval_guard(tenant_id uuid, entity_definition_id uuid, state text); GRANT ALL ON pg_temp.approval_guard TO nava_app; SET ROLE nava_app; UPDATE records SET state='approved',version=2 WHERE id=:r;
INSERT INTO approval_request(tenant_id,id,record_id,from_state,to_state) VALUES(:t,:r,:r,'draft','approved');
\echo 5 closed_at from clock_timestamp() (expect approval_required)
BEGIN; UPDATE approval_request SET state='approved',applied_version=2,closed_at=clock_timestamp() WHERE id=:r; UPDATE records SET state='approved',version=2 WHERE id=:r; ROLLBACK;
\echo 6 closed_at = now() (expect UPDATE 1)
BEGIN; UPDATE approval_request SET state='approved',applied_version=2,closed_at=now() WHERE id=:r; UPDATE records SET state='approved',version=2 WHERE id=:r; COMMIT;
RESET ROLE;
\pset null NULL
\pset tuples_only on
INSERT INTO workflow_cause VALUES
 (:t,'A','A','{bob}'),(:t,'A1','A','{mallory}'),(:t,'A2','A','{carol,bob}'),(:t,'A3','A','{}'),
 (:t,'B','B','{bob}'),(:t,'B1','B',NULL),(:t,'C','C','{}'),(:t,'D1','D','{bob}');
\echo 7 every wake-up counts, a result adds nobody (expect bob,carol,mallory)
SELECT run_people(:t,'A');
\echo 8 one unknown row (expect NULL); date start (expect {}); start row gone (expect NULL); no rows (expect NULL)
SELECT run_people(:t,'B'); SELECT run_people(:t,'C'); SELECT run_people(:t,'D'); SELECT run_people(:t,'X');
\echo 9 a run started by the unknown run, and one started by that (expect NULL, NULL)
INSERT INTO workflow_cause VALUES(:t,'E','E',run_people(:t,'B')); INSERT INTO workflow_cause VALUES(:t,'F','F',run_people(:t,'E'));
SELECT run_people(:t,'E'); SELECT run_people(:t,'F');
\echo 10 the plain join that must not be used (expect a shorter list, not NULL)
SELECT '{bob}'::text[] || NULL::text[];
