\set ON_ERROR_STOP 0
\set VERBOSITY terse
SELECT version();
CREATE ROLE nava_app NOLOGIN;
CREATE TABLE records(tenant_id uuid, id uuid, def uuid, state text, amount int, version bigint DEFAULT 1, PRIMARY KEY(tenant_id,id));
CREATE TABLE approval_guard(tenant_id uuid, def uuid, state text, PRIMARY KEY(tenant_id,def,state));
CREATE TABLE approval_request(tenant_id uuid, record_id uuid, from_state text, to_state text, state text, applied_version bigint, closed_at timestamptz);
-- new in this RFC
CREATE TABLE move_guard(tenant_id uuid, def uuid, from_state text, to_state text, closed boolean NOT NULL, approval text NOT NULL DEFAULT 'state' CHECK (approval IN ('state','none')), PRIMARY KEY(tenant_id,def,from_state,to_state));
ALTER TABLE records ADD COLUMN move_checked_version bigint;
CREATE FUNCTION move_guard_check() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
DECLARE g public.move_guard; BEGIN
 IF NULLIF(current_setting('app.tenant_id',true),'')::uuid IS DISTINCT FROM NEW.tenant_id THEN RAISE EXCEPTION 'tenant_mismatch'; END IF;
 SELECT * INTO g FROM public.move_guard m WHERE m.tenant_id=NEW.tenant_id AND m.def=NEW.def AND m.from_state=OLD.state AND m.to_state=NEW.state;
 IF FOUND THEN
  IF g.closed THEN RAISE EXCEPTION 'move_closed'; END IF;
  IF NEW.move_checked_version IS DISTINCT FROM NEW.version THEN RAISE EXCEPTION 'move_not_checked'; END IF;
 END IF;
 IF coalesce(g.approval,'state')='state'
  AND EXISTS(SELECT 1 FROM public.approval_guard a WHERE a.tenant_id=NEW.tenant_id AND a.def=NEW.def AND a.state=NEW.state)
  AND NOT EXISTS(SELECT 1 FROM public.approval_request r WHERE r.tenant_id=NEW.tenant_id AND r.record_id=NEW.id AND r.state='approved'
    AND r.from_state=OLD.state AND r.to_state=NEW.state AND r.applied_version=NEW.version AND r.closed_at=now()) THEN RAISE EXCEPTION 'approval_required'; END IF;
 RETURN NEW; END $$;
CREATE TRIGGER t BEFORE UPDATE OF state ON records FOR EACH ROW WHEN (OLD.state IS DISTINCT FROM NEW.state) EXECUTE FUNCTION move_guard_check();
DO $$ DECLARE t text; BEGIN FOREACH t IN ARRAY ARRAY['records','approval_guard','approval_request','move_guard'] LOOP
 EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',t); EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY',t);
 EXECUTE format('CREATE POLICY p ON %I USING (tenant_id=NULLIF(current_setting(''app.tenant_id'',true),'''')::uuid)',t); EXECUTE format('GRANT SELECT,INSERT,UPDATE ON %I TO nava_app',t); END LOOP; END $$;
SET app.tenant_id='00000000-0000-0000-0000-00000000000a'; SET ROLE nava_app;
\set T '''00000000-0000-0000-0000-00000000000a'''
\set D '''00000000-0000-0000-0000-0000000000d1'''
INSERT INTO approval_guard VALUES(:T,:D,'approved');
INSERT INTO move_guard VALUES(:T,:D,'not_approved','checked',false,'state'),(:T,:D,'checked','approved',false,'none'),(:T,:D,'new','closed',true,'state');
INSERT INTO records SELECT :T, ('00000000-0000-0000-0000-0000000001'||lpad(i::text,2,'0'))::uuid, :D, s, 400 FROM unnest(ARRAY['not_approved','checked','waiting','new','approved']) WITH ORDINALITY x(s,i);
\set R1 '''00000000-0000-0000-0000-000000000101'''
\set R2 '''00000000-0000-0000-0000-000000000102'''
\set R3 '''00000000-0000-0000-0000-000000000103'''
\set R4 '''00000000-0000-0000-0000-000000000104'''
\echo 1 loop arrow, old code (no proof): expect move_not_checked
UPDATE records SET state='checked',version=version+1 WHERE id=:R1;
\echo 2 loop arrow, new code: expect UPDATE 1
UPDATE records SET state='checked',version=version+1,move_checked_version=version+1 WHERE id=:R1;
\echo 3 an old proof does not carry over: back by an unguarded arrow, then old code again: expect UPDATE 1, then move_not_checked
UPDATE records SET state='not_approved',version=version+1 WHERE id=:R1;
UPDATE records SET state='checked',version=version+1 WHERE id=:R1;
\echo 4 exempt arrow into approved, old code: expect move_not_checked
UPDATE records SET state='approved',version=version+1 WHERE id=:R2;
\echo 5 exempt arrow into approved, new code: expect UPDATE 1
UPDATE records SET state='approved',version=version+1,move_checked_version=version+1 WHERE id=:R2;
\echo 6 other arrow into approved with no rule of its own, even with a proof: expect approval_required
UPDATE records SET state='approved',version=version+1,move_checked_version=version+1 WHERE id=:R3;
\echo 7 same arrow with the approved request: expect UPDATE 1
BEGIN; INSERT INTO approval_request VALUES(:T,:R3,'waiting','approved','approved',2,now());
UPDATE records SET state='approved',version=version+1 WHERE id=:R3; COMMIT;
\echo 8 closed arrow, even with a proof: expect move_closed
UPDATE records SET state='closed',version=version+1,move_checked_version=version+1 WHERE id=:R4;
\echo 9 save that keeps the state: expect UPDATE 1
UPDATE records SET amount=10000,version=version+1 WHERE id=:R2;
\echo 10 arrow without any rule: expect UPDATE 1
UPDATE records SET state='waiting',version=version+1 WHERE id=:R4;
\echo 11 wrong tenant setting: expect no row changed
SET app.tenant_id='00000000-0000-0000-0000-00000000000b';
UPDATE records SET state='checked',version=version+1 WHERE id=:R4;
