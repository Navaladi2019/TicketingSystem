-- ADR-030 D17: a secret's text goes in the transaction that ends its delivery (PostgreSQL 16.10, correctness only)
\set VERBOSITY terse
CREATE FUNCTION app() RETURNS bigint LANGUAGE sql STABLE AS $$ SELECT current_setting('notify.app_id')::bigint $$;
CREATE FUNCTION ten() RETURNS bigint LANGUAGE sql STABLE AS $$ SELECT current_setting('notify.tenant_id')::bigint $$;
CREATE TABLE delivery(app_id bigint, tenant_id bigint, id bigint, state text NOT NULL DEFAULT 'waiting', lease_until timestamptz, cancelled_at timestamptz, finished_at timestamptz, PRIMARY KEY(app_id,tenant_id,id));
CREATE TABLE secret_content(app_id bigint, tenant_id bigint, delivery_id bigint, key_id int NOT NULL, sealed bytea NOT NULL, expires_at timestamptz NOT NULL,
  PRIMARY KEY(app_id,tenant_id,delivery_id), FOREIGN KEY(app_id,tenant_id,delivery_id) REFERENCES delivery);
ALTER TABLE delivery ENABLE ROW LEVEL SECURITY; ALTER TABLE delivery FORCE ROW LEVEL SECURITY;
ALTER TABLE secret_content ENABLE ROW LEVEL SECURITY; ALTER TABLE secret_content FORCE ROW LEVEL SECURITY;
CREATE ROLE notify_api LOGIN; CREATE ROLE notify_worker LOGIN; CREATE ROLE notify_scheduler LOGIN; CREATE ROLE notify_purge LOGIN; CREATE ROLE notify_inbox LOGIN;
CREATE POLICY wall ON delivery TO notify_api,notify_worker USING (app_id=app() AND tenant_id=ten());
CREATE POLICY wall ON secret_content TO notify_api,notify_worker USING (app_id=app() AND tenant_id=ten());
CREATE POLICY sr ON delivery FOR SELECT TO notify_scheduler USING (finished_at IS NULL OR finished_at=now());
CREATE POLICY sw ON delivery FOR UPDATE TO notify_scheduler USING (finished_at IS NULL) WITH CHECK (state IN ('waiting','claimed','expired','unknown','cancelled') AND (finished_at IS NULL OR finished_at=now()));
CREATE POLICY ends_r ON secret_content FOR SELECT TO notify_scheduler USING (EXISTS(SELECT 1 FROM delivery d WHERE d.app_id=secret_content.app_id AND d.tenant_id=secret_content.tenant_id AND d.id=delivery_id AND d.finished_at=now()));
CREATE POLICY ends_d ON secret_content FOR DELETE TO notify_scheduler USING (EXISTS(SELECT 1 FROM delivery d WHERE d.app_id=secret_content.app_id AND d.tenant_id=secret_content.tenant_id AND d.id=delivery_id AND d.finished_at=now()));
CREATE POLICY net_r ON secret_content FOR SELECT TO notify_purge USING (expires_at < now()-interval '15 minutes');
CREATE POLICY net_d ON secret_content FOR DELETE TO notify_purge USING (expires_at < now()-interval '15 minutes');
GRANT SELECT,INSERT,UPDATE ON delivery TO notify_api; GRANT SELECT,UPDATE(state,lease_until,finished_at) ON delivery TO notify_worker,notify_scheduler;
GRANT INSERT, DELETE, SELECT(app_id,tenant_id,delivery_id) ON secret_content TO notify_api;
GRANT SELECT, DELETE ON secret_content TO notify_worker;
GRANT DELETE, SELECT(app_id,tenant_id,delivery_id) ON secret_content TO notify_scheduler;
GRANT DELETE, SELECT(app_id,tenant_id,delivery_id,expires_at) ON secret_content TO notify_purge;
\pset tuples_only on
\pset format unaligned
\echo == S1 api stores five secrets for tenant 11, one for tenant 22
BEGIN; SET LOCAL ROLE notify_api; SELECT set_config('notify.app_id','1',true),set_config('notify.tenant_id','11',true) \g /dev/null
INSERT INTO delivery(app_id,tenant_id,id) SELECT 1,11,g FROM generate_series(1,5) g; INSERT INTO secret_content SELECT 1,11,g,1,'\xaa',now()+interval '10 min' FROM generate_series(1,5) g; COMMIT;
BEGIN; SET LOCAL ROLE notify_api; SELECT set_config('notify.app_id','1',true),set_config('notify.tenant_id','22',true) \g /dev/null
INSERT INTO delivery(app_id,tenant_id,id) VALUES(1,22,1); INSERT INTO secret_content VALUES(1,22,1,1,'\xbb',now()+interval '10 min'); COMMIT;
SELECT 'stored '||count(*) FROM secret_content;
\echo == S2 api cannot read a stored secret back
BEGIN; SET LOCAL ROLE notify_api; SELECT set_config('notify.app_id','1',true),set_config('notify.tenant_id','11',true) \g /dev/null
SELECT sealed FROM secret_content; ROLLBACK;
\echo == S3 scheduler: cannot read text, cannot delete while the delivery is unfinished
BEGIN; SET LOCAL ROLE notify_scheduler; SELECT sealed FROM secret_content; ROLLBACK;
BEGIN; SET LOCAL ROLE notify_scheduler; WITH x AS (DELETE FROM secret_content RETURNING delivery_id) SELECT 'deleted without ending: '||count(*) FROM x; ROLLBACK;
\echo == S4 scheduler expires delivery 1 and deletes only its text, one transaction
BEGIN; SET LOCAL ROLE notify_scheduler; UPDATE delivery SET state='expired',finished_at=now() WHERE app_id=1 AND tenant_id=11 AND id=1;
WITH x AS (DELETE FROM secret_content RETURNING tenant_id,delivery_id) SELECT 'deleted '||string_agg(tenant_id||'/'||delivery_id,',') FROM x; COMMIT;
\echo == S5 a crash (rollback) after both statements keeps both
BEGIN; SET LOCAL ROLE notify_scheduler; UPDATE delivery SET state='unknown',finished_at=now() WHERE app_id=1 AND tenant_id=11 AND id=2; DELETE FROM secret_content WHERE delivery_id=2; ROLLBACK;
SELECT 'delivery 2: '||d.state||', text rows '||(SELECT count(*) FROM secret_content s WHERE s.tenant_id=11 AND s.delivery_id=2) FROM delivery d WHERE tenant_id=11 AND id=2;
\echo == S6 worker ends delivery 3 as accepted; api cancels delivery 4 (erase)
BEGIN; SET LOCAL ROLE notify_worker; SELECT set_config('notify.app_id','1',true),set_config('notify.tenant_id','11',true) \g /dev/null
UPDATE delivery SET state='accepted',finished_at=now() WHERE id=3; DELETE FROM secret_content WHERE delivery_id=3; COMMIT;
BEGIN; SET LOCAL ROLE notify_api; SELECT set_config('notify.app_id','1',true),set_config('notify.tenant_id','11',true) \g /dev/null
UPDATE delivery SET state='cancelled',finished_at=now(),cancelled_at=now() WHERE id=4; DELETE FROM secret_content WHERE delivery_id=4; COMMIT;
SELECT 'left: '||string_agg(tenant_id||'/'||delivery_id,',' ORDER BY tenant_id,delivery_id) FROM secret_content;
\echo == S7 purge as a net: nothing while fresh, then the one long past its expiry
BEGIN; SET LOCAL ROLE notify_purge; WITH x AS (DELETE FROM secret_content RETURNING 1) SELECT 'fresh deleted: '||count(*) FROM x; COMMIT;
UPDATE secret_content SET expires_at=now()-interval '16 min' WHERE delivery_id=5;
BEGIN; SET LOCAL ROLE notify_purge; WITH x AS (DELETE FROM secret_content RETURNING delivery_id) SELECT 'net deleted: '||string_agg(delivery_id::text,',') FROM x; COMMIT;
\echo == S8 inbox role
BEGIN; SET LOCAL ROLE notify_inbox; SELECT count(*) FROM secret_content; ROLLBACK;
