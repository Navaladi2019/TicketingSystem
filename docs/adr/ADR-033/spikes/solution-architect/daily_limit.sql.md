# `daily_limit.sql`

````sql
-- Functional check of ADR-033 D11a (daily upload limit) and the two expiry rules. PostgreSQL 16.10, simplified tables.
-- Tenant 5 is on legal hold, tenant 6 is not. Every case runs for both and must answer the same.
\set ON_ERROR_STOP 1
\set QUIET 1
\pset tuples_only on
\pset format unaligned
CREATE ROLE app; CREATE ROLE purge;
CREATE TABLE clock(t timestamptz NOT NULL); INSERT INTO clock VALUES('2027-01-01 10:00+00'); GRANT SELECT ON clock TO app,purge;
CREATE FUNCTION clk() RETURNS timestamptz STABLE LANGUAGE sql AS 'SELECT t FROM clock';
CREATE FUNCTION today() RETURNS timestamptz STABLE LANGUAGE sql AS $$SELECT date_trunc('day',t,'UTC') FROM clock$$;
CREATE TABLE tenants(id int PRIMARY KEY, state text NOT NULL DEFAULT 'active', legal_hold boolean NOT NULL);
INSERT INTO tenants VALUES(5,'active',true),(6,'active',false);
CREATE TABLE file_objects(tenant_id int REFERENCES tenants, id uuid, size_bytes bigint NOT NULL, state text NOT NULL, expires_at timestamptz, PRIMARY KEY(tenant_id,id));
CREATE TABLE attachment_uploads(tenant_id int, id uuid, object_id uuid NOT NULL, size_bytes bigint NOT NULL, charged_bytes bigint NOT NULL, created_at timestamptz NOT NULL, expires_at timestamptz NOT NULL, PRIMARY KEY(tenant_id,id));
CREATE TABLE attachments(tenant_id int, id uuid, object_id uuid NOT NULL, size_bytes bigint NOT NULL, charged_bytes bigint NOT NULL, created_at timestamptz NOT NULL, deleted_at timestamptz, PRIMARY KEY(tenant_id,id));
CREATE INDEX ON attachments(tenant_id,created_at); CREATE INDEX ON attachment_uploads(tenant_id,created_at);
-- what the store really holds
CREATE TABLE disk(tenant_id int, id uuid, size_bytes bigint, PRIMARY KEY(tenant_id,id));
GRANT SELECT,INSERT,UPDATE,DELETE ON file_objects,attachment_uploads,attachments,disk TO app;
GRANT SELECT ON tenants,file_objects,attachment_uploads TO purge; GRANT UPDATE(state) ON file_objects TO purge; GRANT DELETE ON file_objects,attachment_uploads,disk TO purge; GRANT SELECT ON disk TO purge;
ALTER TABLE file_objects ENABLE ROW LEVEL SECURITY; ALTER TABLE attachment_uploads ENABLE ROW LEVEL SECURITY;
CREATE POLICY a ON file_objects TO app USING(tenant_id=current_setting('app.t')::int);
CREATE POLICY a ON attachment_uploads TO app USING(tenant_id=current_setting('app.t')::int);
CREATE POLICY p ON file_objects TO purge USING(EXISTS(SELECT 1 FROM tenants t WHERE t.id=tenant_id AND NOT t.legal_hold AND t.state='active'));
CREATE POLICY p ON attachment_uploads TO purge USING(EXISTS(SELECT 1 FROM tenants t WHERE t.id=tenant_id AND NOT t.legal_hold AND t.state='active'));

CREATE FUNCTION used_today(t int) RETURNS bigint LANGUAGE sql AS $$
 SELECT (SELECT coalesce(sum(charged_bytes),0) FROM attachments WHERE tenant_id=t AND created_at>=today())
      + (SELECT coalesce(sum(charged_bytes),0) FROM attachment_uploads WHERE tenant_id=t AND created_at>=today()) $$;
CREATE FUNCTION stored_now(t int) RETURNS bigint LANGUAGE sql AS $$
 SELECT coalesce(sum(size_bytes),0) FROM file_objects WHERE tenant_id=t AND (state='stored' OR (state='reserved' AND expires_at>clk())) $$;
CREATE FUNCTION reserve(t int, sz bigint, lim bigint, INOUT u uuid, OUT ans text) LANGUAGE plpgsql AS $$ DECLARE o uuid:=gen_random_uuid(); BEGIN
 PERFORM pg_advisory_xact_lock(33,t);
 IF used_today(t)+sz>lim THEN ans:='daily limit'; RETURN; END IF;
 IF stored_now(t)+sz>lim THEN ans:='storage limit'; RETURN; END IF;
 INSERT INTO file_objects VALUES(t,o,sz,'reserved',clk()+interval '1 hour');
 INSERT INTO attachment_uploads VALUES(t,u,o,sz,sz,clk(),clk()+interval '1 hour'); ans:='ok'; END $$;
-- the browser drops, or the process finds the object already written but not attached
CREATE FUNCTION again(t int, u uuid, lim bigint) RETURNS text LANGUAGE plpgsql AS $$ DECLARE r attachment_uploads; o uuid:=gen_random_uuid(); d bigint; BEGIN
 PERFORM pg_advisory_xact_lock(33,t); SELECT * INTO r FROM attachment_uploads WHERE tenant_id=t AND id=u;
 UPDATE file_objects SET state='doomed' WHERE tenant_id=t AND id=r.object_id AND state='reserved' AND expires_at>clk();
 IF NOT FOUND THEN RETURN 'expired'; END IF;
 SELECT coalesce(sum(charged_bytes),0) INTO d FROM (SELECT charged_bytes,created_at FROM attachments WHERE tenant_id=t UNION ALL SELECT charged_bytes,created_at FROM attachment_uploads WHERE tenant_id=t) x WHERE date_trunc('day',created_at,'UTC')=date_trunc('day',r.created_at,'UTC');
 IF d+r.size_bytes>lim THEN UPDATE attachment_uploads SET expires_at=clk() WHERE tenant_id=t AND id=u; RETURN 'no second attempt'; END IF;
 INSERT INTO file_objects VALUES(t,o,r.size_bytes,'reserved',r.expires_at);
 UPDATE attachment_uploads SET object_id=o,charged_bytes=charged_bytes+size_bytes WHERE tenant_id=t AND id=u; RETURN 'ok'; END $$;
CREATE FUNCTION write_object(t int, u uuid) RETURNS void LANGUAGE sql AS $$ INSERT INTO disk SELECT tenant_id,object_id,size_bytes FROM attachment_uploads WHERE tenant_id=t AND id=u $$;
CREATE FUNCTION finish(t int, u uuid) RETURNS text LANGUAGE plpgsql AS $$ BEGIN
 UPDATE file_objects f SET state='stored',expires_at=NULL FROM attachment_uploads a WHERE a.tenant_id=t AND a.id=u AND f.tenant_id=t AND f.id=a.object_id AND f.state='reserved' AND f.expires_at>clk();
 IF NOT FOUND THEN RETURN 'expired'; END IF;
 INSERT INTO attachments SELECT tenant_id,id,object_id,size_bytes,charged_bytes,created_at FROM attachment_uploads WHERE tenant_id=t AND id=u;
 DELETE FROM attachment_uploads WHERE tenant_id=t AND id=u; RETURN 'ok'; END $$;
CREATE FUNCTION del(t int, u uuid) RETURNS void LANGUAGE sql AS $$ UPDATE attachments SET deleted_at=clk() WHERE tenant_id=t AND id=u;
 UPDATE file_objects SET state='doomed' WHERE tenant_id=t AND id=(SELECT object_id FROM attachments WHERE tenant_id=t AND id=u) $$;
-- purge, as the role purge; upload rows go only once their day is over
CREATE PROCEDURE purge() LANGUAGE sql AS $$
 UPDATE file_objects SET state='doomed' WHERE state='reserved' AND expires_at<=clk();
 DELETE FROM disk d USING file_objects f WHERE f.tenant_id=d.tenant_id AND f.id=d.id AND f.state='doomed';
 DELETE FROM file_objects WHERE state='doomed';
 DELETE FROM attachment_uploads WHERE expires_at<=clk() AND created_at<today(); $$;
CREATE PROCEDURE reset() LANGUAGE sql AS $$ DELETE FROM attachments; DELETE FROM attachment_uploads; DELETE FROM file_objects; DELETE FROM disk; UPDATE clock SET t='2027-01-01 10:00+00' $$;
CREATE FUNCTION report(c text) RETURNS SETOF text LANGUAGE sql AS $$
 SELECT format('%s | tenant %s%s: counted today %s MiB, on disk %s MiB',c,t.id,CASE WHEN legal_hold THEN ' (hold)' ELSE '' END,used_today(t.id)>>20,(SELECT coalesce(sum(size_bytes),0)::bigint>>20 FROM disk d WHERE d.tenant_id=t.id)) FROM tenants t ORDER BY t.id $$;
\set MB25 26214400
\set LIM 1073741824

\echo == A. upload 25 MiB and delete it, 60 times, limit 1 GiB, purge after each
SELECT format('DO $x$ DECLARE u uuid; a text; n int:=0; BEGIN PERFORM set_config(''app.t'',''%s'',false); FOR i IN 1..60 LOOP u:=gen_random_uuid(); SET LOCAL ROLE app; SELECT r.ans INTO a FROM reserve(%s,26214400,1073741824,u) r; IF a=''ok'' THEN PERFORM write_object(%s,u); PERFORM finish(%s,u); PERFORM del(%s,u); n:=n+1; END IF; SET LOCAL ROLE purge; CALL purge(); RESET ROLE; END LOOP; RAISE NOTICE ''tenant %s: accepted %%, last answer: %%'',n,a; END $x$',id,id,id,id,id,id) FROM tenants ORDER BY id \gexec
SELECT report('A');
CALL reset();
\echo == B. the object is stored but the upload never finishes; 10 minutes between tries; 60 times
SELECT format('DO $x$ DECLARE u uuid; a text; n int:=0; BEGIN PERFORM set_config(''app.t'',''%s'',false); FOR i IN 1..60 LOOP u:=gen_random_uuid(); SET LOCAL ROLE app; SELECT r.ans INTO a FROM reserve(%s,26214400,1073741824,u) r; IF a=''ok'' THEN PERFORM write_object(%s,u); n:=n+1; END IF; RESET ROLE; UPDATE clock SET t=t+interval ''10 min''; SET LOCAL ROLE purge; CALL purge(); RESET ROLE; END LOOP; RAISE NOTICE ''tenant %s: accepted %%, last answer: %%'',n,a; UPDATE clock SET t=''2027-01-01 10:00+00''; END $x$',id,id,id,id) FROM tenants ORDER BY id \gexec
UPDATE clock SET t='2027-01-01 23:00+00'; SET ROLE purge; CALL purge(); RESET ROLE;
SELECT report('B');
UPDATE clock SET t='2027-01-02 00:00+00'; SET ROLE purge; CALL purge(); RESET ROLE;
SELECT report('B, next day');
CALL reset();
\echo == C. one upload, the browser drops again and again after the object is stored
SELECT format('DO $x$ DECLARE u uuid:=gen_random_uuid(); a text; n int:=1; BEGIN PERFORM set_config(''app.t'',''%s'',false); SET LOCAL ROLE app; PERFORM reserve(%s,26214400,1073741824,u); FOR i IN 1..60 LOOP IF a IS NULL OR a=''ok'' THEN PERFORM write_object(%s,u); a:=again(%s,u,1073741824); IF a=''ok'' THEN n:=n+1; END IF; END IF; SET LOCAL ROLE purge; CALL purge(); SET LOCAL ROLE app; END LOOP; RAISE NOTICE ''tenant %s: attempts %%, last answer: %%, then finish: %%'',n,a,finish(%s,u); END $x$',id,id,id,id,id,id) FROM tenants ORDER BY id \gexec
SELECT report('C');
CALL reset();
\echo == D. reserved at 23:50, one dropped attempt, finished at 00:05: counts for the first day only
UPDATE clock SET t='2027-01-01 23:50+00';
SELECT format('DO $x$ DECLARE u uuid:=md5(''d%s'')::uuid; BEGIN PERFORM set_config(''app.t'',''%s'',false); SET LOCAL ROLE app; PERFORM reserve(%s,26214400,1073741824,u); PERFORM write_object(%s,u); PERFORM again(%s,u,1073741824); END $x$',id,id,id,id,id) FROM tenants ORDER BY id \gexec
SELECT report('D, 23:50');
UPDATE clock SET t='2027-01-02 00:05+00'; SET ROLE purge; CALL purge(); RESET ROLE;
SELECT format('tenant %s: finish %s',id,finish(id,md5('d'||id)::uuid)) FROM tenants ORDER BY id;
SELECT format('tenant %s: charged %s MiB, created_at %s UTC',tenant_id,charged_bytes>>20,created_at AT TIME ZONE 'UTC') FROM attachments ORDER BY 1;
SELECT report('D, 00:05');
CALL reset();
\echo == E. start or finish after the reservation expired, purge has run; and a finished file keeps counting
SELECT format('DO $x$ DECLARE u uuid:=gen_random_uuid(); v uuid:=gen_random_uuid(); BEGIN PERFORM set_config(''app.t'',''%s'',false); SET LOCAL ROLE app; PERFORM reserve(%s,26214400,1073741824,u); PERFORM reserve(%s,26214400,1073741824,v); PERFORM write_object(%s,v); PERFORM finish(%s,v); RESET ROLE; UPDATE clock SET t=''2027-01-01 12:00+00''; SET LOCAL ROLE purge; CALL purge(); RESET ROLE; RAISE NOTICE ''tenant %s: attempt: %%, finish: %%, counted as stored: %% MiB'',again(%s,u,1073741824),finish(%s,u),stored_now(%s)>>20; UPDATE clock SET t=''2027-01-01 10:00+00''; END $x$',id,id,id,id,id,id,id,id,id) FROM tenants ORDER BY id \gexec
````
