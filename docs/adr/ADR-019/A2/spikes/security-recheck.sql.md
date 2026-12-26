# security-recheck.sql

Archived check for ADR-019-A2 (TICK-1592), by Security. Kept as Markdown so the docs-only CI rule applies.

~~~~sql
\set ON_ERROR_STOP on
DO $$ BEGIN CREATE ROLE app; CREATE ROLE wrk; CREATE ROLE mig NOBYPASSRLS; EXCEPTION WHEN duplicate_object THEN NULL; END $$;
GRANT ALL ON SCHEMA public TO mig; GRANT app, wrk, mig TO postgres;
DROP TABLE IF EXISTS record_links, record_link_types, finished_states, cnt, records CASCADE;
DROP FUNCTION IF EXISTS fin, links_guard, sync_copies, on_state, on_link, cnt_f, fill_batch CASCADE;
SET ROLE mig;
CREATE TABLE records(tenant_id int, id int, def int NOT NULL, state text, assignee int, title text, version int DEFAULT 0, PRIMARY KEY(tenant_id,id));
CREATE INDEX records_list_state ON records(tenant_id,def,state,id);
CREATE TABLE finished_states(tenant_id int, def int, state text, code int NOT NULL, listed boolean NOT NULL, PRIMARY KEY(tenant_id,def,state), UNIQUE(tenant_id,code));
CREATE TABLE record_link_types(tenant_id int, key text, single_source boolean NOT NULL, single_target boolean NOT NULL, PRIMARY KEY(tenant_id,key), UNIQUE(tenant_id,key,single_source,single_target));
CREATE TABLE record_links(tenant_id int, id int GENERATED ALWAYS AS IDENTITY, source_record_id int, target_record_id int, link_type text,
  single_source boolean, single_target boolean, source_code int, target_code int, PRIMARY KEY(tenant_id,id),
  FOREIGN KEY(tenant_id,source_record_id) REFERENCES records, FOREIGN KEY(tenant_id,target_record_id) REFERENCES records);
CREATE UNIQUE INDEX l_source_type ON record_links(tenant_id,source_record_id,link_type,target_record_id);
CREATE INDEX l_from_source ON record_links(tenant_id,source_record_id,link_type,target_code,target_record_id);
CREATE INDEX l_from_target ON record_links(tenant_id,target_record_id,link_type,source_code,source_record_id);
CREATE INDEX l_own_source ON record_links(tenant_id,source_record_id) WHERE source_code IS NOT NULL;
CREATE INDEX l_own_target ON record_links(tenant_id,target_record_id) WHERE target_code IS NOT NULL;
CREATE UNIQUE INDEX l_single_source ON record_links(tenant_id,link_type,target_record_id) WHERE single_source;
CREATE UNIQUE INDEX l_single_target ON record_links(tenant_id,link_type,source_record_id) WHERE single_target;
CREATE TABLE cnt(tenant_id int, assignee int, state text, n int, PRIMARY KEY(tenant_id,assignee,state));

-- the record's code, or none: only while its state is listed as finished
CREATE FUNCTION fin(t int, d int, s text) RETURNS int LANGUAGE sql STABLE AS $$ SELECT code FROM finished_states WHERE tenant_id=t AND def=d AND state=s AND listed $$;

CREATE FUNCTION links_guard(t int) RETURNS void LANGUAGE plpgsql AS $f$ BEGIN
  IF row_security_active('record_links') AND (current_user NOT IN ('app','wrk') OR current_setting('a.t',true) IS DISTINCT FROM t::text) THEN
    RAISE EXCEPTION 'link copies: role % can not see the links of this record', current_user; END IF; END $f$;

-- Brings the copies of these records (already locked by the caller) up to date.
-- Every link row it changes is locked first, in id order, across all records.
CREATE FUNCTION sync_copies(t int, rids int[]) RETURNS int LANGUAGE plpgsql AS $f$
DECLARE src int[]; tgt int[]; n int; m int;
BEGIN
  PERFORM links_guard(t);
  WITH r AS MATERIALIZED (SELECT id, fin(t,def,state) AS c FROM records WHERE tenant_id=t AND id=ANY(rids))
  SELECT (SELECT array_agg(x.id) FROM r CROSS JOIN LATERAL (
            SELECT l.id FROM record_links l WHERE l.tenant_id=t AND l.source_record_id=r.id AND l.source_code IS NOT NULL AND l.source_code IS DISTINCT FROM r.c
            UNION SELECT l.id FROM record_link_types k JOIN record_links l ON l.tenant_id=t AND l.link_type=k.key AND l.source_record_id=r.id AND l.single_target
              WHERE r.c IS NOT NULL AND k.tenant_id=t AND k.single_target AND l.source_code IS NULL
            UNION (SELECT l.id FROM record_links l WHERE r.c IS NOT NULL AND l.tenant_id=t AND l.source_record_id=r.id AND l.source_code IS NULL AND l.single_target IS NOT TRUE
              LIMIT greatest(0,100-(SELECT count(*) FROM record_links f WHERE f.tenant_id=t AND f.source_record_id=r.id AND f.source_code IS NOT NULL AND f.single_target IS NOT TRUE)))) x),
         (SELECT array_agg(x.id) FROM r CROSS JOIN LATERAL (
            SELECT l.id FROM record_links l WHERE l.tenant_id=t AND l.target_record_id=r.id AND l.target_code IS NOT NULL AND l.target_code IS DISTINCT FROM r.c
            UNION SELECT l.id FROM record_link_types k JOIN record_links l ON l.tenant_id=t AND l.link_type=k.key AND l.target_record_id=r.id AND l.single_source
              WHERE r.c IS NOT NULL AND k.tenant_id=t AND k.single_source AND l.target_code IS NULL
            UNION (SELECT l.id FROM record_links l WHERE r.c IS NOT NULL AND l.tenant_id=t AND l.target_record_id=r.id AND l.target_code IS NULL AND l.single_source IS NOT TRUE
              LIMIT greatest(0,100-(SELECT count(*) FROM record_links f WHERE f.tenant_id=t AND f.target_record_id=r.id AND f.target_code IS NOT NULL AND f.single_source IS NOT TRUE)))) x)
    INTO src, tgt;
  IF src IS NULL AND tgt IS NULL THEN RETURN 0; END IF;
  PERFORM 1 FROM (SELECT id FROM record_links WHERE tenant_id=t AND id=ANY(coalesce(src,'{}')||coalesce(tgt,'{}')) ORDER BY id FOR NO KEY UPDATE) x;
  UPDATE record_links l SET source_code=fin(t,r.def,r.state) FROM records r WHERE l.tenant_id=t AND l.id=ANY(src) AND r.tenant_id=t AND r.id=l.source_record_id;
  GET DIAGNOSTICS n=ROW_COUNT;
  UPDATE record_links l SET target_code=fin(t,r.def,r.state) FROM records r WHERE l.tenant_id=t AND l.id=ANY(tgt) AND r.tenant_id=t AND r.id=l.target_record_id;
  GET DIAGNOSTICS m=ROW_COUNT;
  RETURN n+m;
END $f$;

CREATE FUNCTION on_state() RETURNS trigger LANGUAGE plpgsql AS $f$ BEGIN PERFORM sync_copies(NEW.tenant_id, ARRAY[NEW.id]); RETURN NULL; END $f$;
CREATE TRIGGER b AFTER UPDATE OF state ON records FOR EACH ROW WHEN (OLD.state IS DISTINCT FROM NEW.state) EXECUTE FUNCTION on_state();

CREATE FUNCTION on_link() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE e int; c int; n int;
BEGIN
  NEW.source_code := NULL; NEW.target_code := NULL;
  FOREACH e IN ARRAY ARRAY[least(NEW.source_record_id,NEW.target_record_id),greatest(NEW.source_record_id,NEW.target_record_id)] LOOP
    SELECT fin(tenant_id,def,state) INTO c FROM records WHERE tenant_id=NEW.tenant_id AND id=e;
    CONTINUE WHEN c IS NULL;                         -- unfinished: no lock, no copy
    IF e=NEW.source_record_id AND NEW.single_target IS NOT TRUE THEN
      SELECT count(*) INTO n FROM record_links WHERE tenant_id=NEW.tenant_id AND source_record_id=e AND source_code IS NOT NULL AND single_target IS NOT TRUE;
      CONTINUE WHEN n>=100;
    ELSIF e=NEW.target_record_id AND NEW.single_source IS NOT TRUE THEN
      SELECT count(*) INTO n FROM record_links WHERE tenant_id=NEW.tenant_id AND target_record_id=e AND target_code IS NOT NULL AND single_source IS NOT TRUE;
      CONTINUE WHEN n>=100;
    END IF;
    c := NULL;
    SELECT fin(x.tenant_id,x.def,x.state) INTO c FROM (SELECT tenant_id,def,state FROM records WHERE tenant_id=NEW.tenant_id AND id=e FOR SHARE SKIP LOCKED) x;
    IF e=NEW.source_record_id THEN NEW.source_code:=c; ELSE NEW.target_code:=c; END IF;
  END LOOP;
  RETURN NEW;
END $f$;
CREATE TRIGGER a BEFORE INSERT ON record_links FOR EACH ROW EXECUTE FUNCTION on_link();

CREATE FUNCTION cnt_f() RETURNS trigger LANGUAGE plpgsql AS $f$ BEGIN
 INSERT INTO cnt SELECT tenant_id,assignee,state,sum(d) FROM (SELECT tenant_id,assignee,state,1 d FROM newt UNION ALL SELECT tenant_id,assignee,state,-1 FROM oldt) x
  WHERE assignee IS NOT NULL GROUP BY 1,2,3 HAVING sum(d)<>0 ORDER BY 1,2,3
 ON CONFLICT (tenant_id,assignee,state) DO UPDATE SET n=cnt.n+excluded.n; RETURN NULL; END $f$;
CREATE TRIGGER z AFTER UPDATE ON records REFERENCING NEW TABLE newt OLD TABLE oldt FOR EACH STATEMENT EXECUTE FUNCTION cnt_f();

-- One batch of the background fill, after record id `after`: returns the last id seen.
CREATE FUNCTION fill_batch(t int, d int, s text, after int, sz int) RETURNS int LANGUAGE plpgsql AS $f$
DECLARE ids int[]; last int;
BEGIN
  SELECT max(id) INTO last FROM (SELECT id FROM records WHERE tenant_id=t AND def=d AND state=s AND id>after ORDER BY id LIMIT sz) x;
  IF last IS NULL THEN RETURN NULL; END IF;
  SELECT array_agg(id) INTO ids FROM (SELECT id FROM records WHERE tenant_id=t AND def=d AND state=s AND id>after AND id<=last ORDER BY id FOR SHARE SKIP LOCKED) x;
  PERFORM sync_copies(t, coalesce(ids,'{}')); RETURN last;
END $f$;

DO $$ DECLARE r text; BEGIN
 FOREACH r IN ARRAY ARRAY['records','finished_states','record_link_types','record_links','cnt'] LOOP
  EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',r); EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY',r);
  EXECUTE format('CREATE POLICY p_all ON %I TO app,wrk USING (tenant_id=nullif(current_setting(''a.t'',true),'''')::int)',r);
 END LOOP; END $$;
GRANT SELECT,INSERT,UPDATE ON records,cnt TO app,wrk; GRANT SELECT,INSERT,DELETE,UPDATE(source_code,target_code) ON record_links TO app,wrk;
GRANT SELECT ON finished_states,record_link_types TO wrk; GRANT SELECT,INSERT,UPDATE ON finished_states,record_link_types TO app;
RESET ROLE;
-- def 1 = ticket, 2 = site (has its own closed), 3 = organization
INSERT INTO finished_states VALUES (1,1,'closed',1,true),(1,1,'resolved',2,true),(1,2,'closed',3,true);
INSERT INTO record_link_types VALUES (1,'for',false,true),(1,'rel',false,false),(1,'A',false,false),(1,'B',false,false);
\set ON_ERROR_STOP off
\set VERBOSITY terse
-- split p_all into one policy per command, as the RFC requires
DO $$ DECLARE r text; c text; BEGIN FOREACH r IN ARRAY ARRAY['record_links','finished_states','records'] LOOP
 EXECUTE format('DROP POLICY p_all ON %I',r);
 FOREACH c IN ARRAY ARRAY['SELECT','UPDATE'] LOOP EXECUTE format('CREATE POLICY p_%s ON %I FOR %s TO app,wrk USING (tenant_id=nullif(current_setting(''a.t'',true),'''')::int)',lower(c),r,c); END LOOP;
 EXECUTE format('CREATE POLICY p_insert ON %I FOR INSERT TO app,wrk WITH CHECK (tenant_id=nullif(current_setting(''a.t'',true),'''')::int)',r); END LOOP; END $$;
REVOKE UPDATE ON finished_states FROM app; GRANT UPDATE(listed) ON finished_states TO app;
-- tenant 2 uses the same ids and the same code numbers
INSERT INTO finished_states VALUES (2,1,'closed',1,true); INSERT INTO record_link_types VALUES (2,'for',false,true);
INSERT INTO records SELECT t,1,3,'active' FROM generate_series(1,2) t UNION ALL SELECT t,2,1,'closed' FROM generate_series(1,2) t;
\set show 'SELECT l.tenant_id t, s.state, l.source_code copy FROM record_links l JOIN records s ON s.tenant_id=l.tenant_id AND s.id=l.source_record_id ORDER BY 1;'
CREATE VIEW v AS SELECT l.tenant_id t, s.state, l.source_code copy FROM record_links l JOIN records s ON s.tenant_id=l.tenant_id AND s.id=l.source_record_id;
SET a.t='1'; SET ROLE app; INSERT INTO record_links(tenant_id,source_record_id,target_record_id,link_type,single_source,single_target) VALUES (1,2,1,'for',false,true);
SET a.t='2'; INSERT INTO record_links(tenant_id,source_record_id,target_record_id,link_type,single_source,single_target) VALUES (2,2,1,'for',false,true); RESET ROLE;
\echo 0 start: both tenants closed/1
SELECT * FROM v ORDER BY 1;
\echo 1 tenant 1 worker reopens: t1 empty, t2 unchanged
SET a.t='1'; SET ROLE wrk; UPDATE records SET state='new' WHERE id=2; RESET ROLE; SELECT * FROM v ORDER BY 1;
\echo 2 app closes: t1 filled
SET ROLE app; UPDATE records SET state='closed' WHERE id=2; RESET ROLE; SELECT * FROM v ORDER BY 1;
\echo 3 migrator, FORCE lifted on records only: error
GRANT SELECT,UPDATE ON records TO mig; SET ROLE mig; BEGIN; ALTER TABLE records NO FORCE ROW LEVEL SECURITY; UPDATE records SET state='new' WHERE id=2 AND tenant_id=1; ROLLBACK; RESET ROLE; SELECT * FROM v ORDER BY 1;
\echo 4 migrator, FORCE lifted on both and finished_states: works, copy exact or empty
SET ROLE mig; BEGIN; ALTER TABLE records NO FORCE ROW LEVEL SECURITY; ALTER TABLE record_links NO FORCE ROW LEVEL SECURITY; ALTER TABLE cnt NO FORCE ROW LEVEL SECURITY; UPDATE records SET state='new' WHERE id=2 AND tenant_id=1; RESET ROLE; SELECT * FROM v ORDER BY 1; ROLLBACK;
\echo 5 fill for tenant 1 while the setting says tenant 2: no row, or error
SET a.t='2'; SET ROLE wrk; SELECT fill_batch(1,1,'closed',0,200); SELECT sync_copies(1,'{2}'); RESET ROLE; SET a.t='1';
\echo 6 fill in tenant 1 leaves tenant 2 alone
ALTER TABLE record_links DISABLE TRIGGER a; UPDATE record_links SET source_code=NULL; ALTER TABLE record_links ENABLE TRIGGER a;
SET ROLE wrk; SELECT fill_batch(1,1,'closed',0,200); RESET ROLE; SELECT * FROM v ORDER BY 1;
\echo 7 app: foreign finished_states insert, code change, worker write: all errors
SET ROLE app; INSERT INTO finished_states VALUES (2,1,'x',9,true); UPDATE finished_states SET code=5; UPDATE finished_states SET listed=true WHERE tenant_id=2; RESET ROLE; SET ROLE wrk; UPDATE finished_states SET listed=false; RESET ROLE;
\echo 8 finished_states hidden from the worker, reopen then close: copy must be empty
DROP POLICY p_select ON finished_states; SET ROLE wrk; UPDATE records SET state='new' WHERE id=2; RESET ROLE; SELECT * FROM v ORDER BY 1; SET ROLE wrk; UPDATE records SET state='closed' WHERE id=2; RESET ROLE; SELECT * FROM v ORDER BY 1;
CREATE POLICY p_select ON finished_states FOR SELECT TO app,wrk USING (tenant_id=nullif(current_setting('a.t',true),'')::int);
SET ROLE wrk; SELECT fill_batch(1,1,'closed',0,200); RESET ROLE;
\echo 9 control: select policy on record_links missing: stale, so T-4/T-12 must catch it
DROP POLICY p_select ON record_links; SET ROLE wrk; UPDATE records SET state='new' WHERE id=2; RESET ROLE; SELECT * FROM v ORDER BY 1;
~~~~
