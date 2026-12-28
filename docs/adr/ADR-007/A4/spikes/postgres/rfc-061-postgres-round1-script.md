> Archived from TICK-1874, comment `01a2ba4a-510c-72f7-8199-35a85ef9b13d`, 2026-12-28T01:36:02Z. Author: Postgres & Data Modeling Specialist.

# Test script, round 1

PostgreSQL 16.10 with the migrations of `main` at `2b58b279`. The results are in [the critique](../../critique/postgres-round1.md).

```sql
\set ON_ERROR_STOP 1
\set A '0190a000-0000-7000-8000-00000000000a'
-- RFC schema
ALTER TABLE embedding_client_registry ADD redirect_uris text[], ADD web_origins text[];
ALTER TABLE embedding_client ADD confirmed_redirect_uris text[], ADD confirmed_web_origins text[], ADD confirmed_sha256 bytea;
GRANT SELECT (redirect_uris, web_origins) ON embedding_client_registry TO nava_app;
CREATE FUNCTION addr_sha256(r text[], o text[]) RETURNS bytea LANGUAGE sql IMMUTABLE PARALLEL SAFE
  AS $$ SELECT sha256(convert_to(array_to_string(r, E'\n') || E'\n\n' || array_to_string(o, E'\n'), 'UTF8')) $$;
ALTER TABLE embedding_client_registry ADD addresses_sha256 bytea GENERATED ALWAYS AS (addr_sha256(redirect_uris, web_origins)) STORED;
GRANT SELECT (addresses_sha256) ON embedding_client_registry TO nava_app;
CREATE TABLE external_connection_approval (tenant_id uuid NOT NULL, connection_id uuid NOT NULL, issuer text NOT NULL, client_id text NOT NULL,
  state text NOT NULL, decided_by uuid NOT NULL, decided_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (tenant_id, connection_id));
ALTER TABLE external_connection_approval ENABLE ROW LEVEL SECURITY; ALTER TABLE external_connection_approval FORCE ROW LEVEL SECURITY;
CREATE POLICY s ON external_connection_approval FOR SELECT TO nava_app, nava_portal USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
GRANT SELECT ON external_connection_approval TO nava_app, nava_portal;
GRANT SELECT (issuer, client_id) ON external_connection TO nava_app;
-- data
SET session_replication_role = replica;
INSERT INTO embedding_client_registry (client_id, display_name, kind, created_by, redirect_uris, web_origins)
SELECT 'app-'||g, 'Host '||g, 'browser', 'op', ARRAY['https://h'||g||'.example.test/cb'], ARRAY['https://h'||g||'.example.test'] FROM generate_series(1,500) g;
-- worst case the API allows today: 20 x 2048 characters
INSERT INTO embedding_client_registry (client_id, display_name, kind, created_by, redirect_uris, web_origins)
SELECT 'app-max', 'Max', 'browser', 'op',
 (SELECT array_agg('https://max.example.test/'||i||(SELECT string_agg(md5(i::text||'-'||k),'') FROM generate_series(1,63) k)) FROM generate_series(1,20) i),
 (SELECT array_agg('https://o'||i||'.example.test') FROM generate_series(1,20) i);
INSERT INTO embedding_client (tenant_id, client_id, allowed_origins, state, created_by, confirmed_redirect_uris, confirmed_web_origins, confirmed_sha256)
SELECT t, r.client_id, r.web_origins, 'enabled', t, r.redirect_uris, r.web_origins, r.addresses_sha256
FROM embedding_client_registry r, (SELECT :'A'::uuid t UNION ALL SELECT gen_random_uuid() FROM generate_series(1,200)) x
WHERE r.client_id='app-max' OR hashtext(x.t::text||r.client_id)%10=0;
INSERT INTO embedding_client (tenant_id, client_id, allowed_origins, state, created_by, confirmed_redirect_uris, confirmed_web_origins, confirmed_sha256)
SELECT :'A', client_id, web_origins, 'enabled', :'A', redirect_uris, web_origins, addresses_sha256 FROM embedding_client_registry WHERE client_id='app-7' ON CONFLICT DO NOTHING;
INSERT INTO external_customer (tenant_id,id,name) SELECT :'A', md5('c'||g)::uuid, 'C'||g FROM generate_series(1,500) g;
INSERT INTO external_customer_domain SELECT :'A','d'||g||'.test', md5('c'||g)::uuid FROM generate_series(1,500) g;
INSERT INTO external_connection (tenant_id,id,customer_id,label,issuer,client_id) SELECT :'A', md5('n'||g)::uuid, md5('c'||g)::uuid,'L','https://idp'||g||'.test','nava' FROM generate_series(1,500) g;
INSERT INTO external_connection_approval SELECT tenant_id,id,issuer,client_id,'approved',:'A' FROM external_connection;
INSERT INTO principals (tenant_id,id,kind,email,enabled,synced_at) SELECT :'A', md5('p'||g)::uuid,'external','p'||g||'@d.test',true,now() FROM generate_series(1,20000) g;
INSERT INTO external_identity (tenant_id,id,principal_id,method,connection_id,subject,customer_id,email_domain,state)
SELECT :'A', md5('i'||g)::uuid, md5('p'||g)::uuid,'oidc',md5('n'||(g%500+1))::uuid,'s'||g,md5('c'||(g%500+1))::uuid,'d'||(g%500+1)||'.test','active' FROM generate_series(1,20000) g;
INSERT INTO external_session (tenant_id,token_hash,identity_id,expires_at,idle_at) SELECT :'A', sha256(g::text::bytea), md5('i'||g)::uuid, now()+interval '1 hour', now() FROM generate_series(1,20000) g;
RESET session_replication_role;
VACUUM ANALYZE;
\set A '0190a000-0000-7000-8000-00000000000a'
\pset pager off
\t on
SELECT 'counts', (select count(*) from embedding_client_registry),(select count(*) from embedding_client),(select count(*) from external_session),(select count(*) from external_connection);
SELECT 'max registry row lists bytes', pg_column_size(redirect_uris), octet_length(redirect_uris::text) FROM embedding_client_registry WHERE client_id='app-max';
SET plan_cache_mode=force_custom_plan;
BEGIN; SELECT set_config('app.tenant_id', :'A', true); SET LOCAL ROLE nava_app;
\set E 'EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING OFF, SUMMARY OFF)'
\set G 'FROM embedding_client c JOIN embedding_client_registry r ON r.client_id=c.client_id WHERE c.tenant_id=:''A'' AND c.client_id='
\echo === GATE today, warm
SELECT 1 FROM embedding_client LIMIT 1;
:E SELECT c.state,r.state,c.allowed_origins,c.rate_limit_share FROM embedding_client c JOIN embedding_client_registry r ON r.client_id=c.client_id WHERE c.tenant_id=:'A' AND c.client_id='app-7';
\echo === GATE RFC list compare, small
:E SELECT c.state,r.state,c.allowed_origins,c.rate_limit_share, c.confirmed_redirect_uris=r.redirect_uris AND c.confirmed_web_origins=r.web_origins FROM embedding_client c JOIN embedding_client_registry r ON r.client_id=c.client_id WHERE c.tenant_id=:'A' AND c.client_id='app-7';
\echo === GATE today, max lists
:E SELECT c.state,r.state,c.allowed_origins,c.rate_limit_share FROM embedding_client c JOIN embedding_client_registry r ON r.client_id=c.client_id WHERE c.tenant_id=:'A' AND c.client_id='app-max';
\echo === GATE RFC list compare, max lists
:E SELECT c.state,r.state,c.allowed_origins,c.rate_limit_share, c.confirmed_redirect_uris=r.redirect_uris AND c.confirmed_web_origins=r.web_origins FROM embedding_client c JOIN embedding_client_registry r ON r.client_id=c.client_id WHERE c.tenant_id=:'A' AND c.client_id='app-max';
\echo === GATE hash, max lists
:E SELECT c.state,r.state,c.allowed_origins,c.rate_limit_share, c.confirmed_sha256=r.addresses_sha256 FROM embedding_client c JOIN embedding_client_registry r ON r.client_id=c.client_id WHERE c.tenant_id=:'A' AND c.client_id='app-max';
\echo === SESSION today
\set S1 'SELECT s.tenant_id, i.id, i.principal_id, i.method, coalesce(i.email_domain, \'\'), i.state, t.state, a.host IS NOT NULL, (i.customer_id IS NOT NULL AND c.enabled IS NOT TRUE) OR dc.enabled IS FALSE,'
\set S2 'i.method = \'email\' AND o.id IS NOT NULL, p.kind, p.enabled, s.expires_at <= now(), s.idle_at <= now() - interval \'12 hours\', s.idle_at <= now() - interval \'5 minutes\', x.doc FROM external_session s JOIN tenants t ON t.id = s.tenant_id JOIN external_identity i ON i.tenant_id = s.tenant_id AND i.id = s.identity_id JOIN principals p ON p.tenant_id = i.tenant_id AND p.id = i.principal_id LEFT JOIN portal_address a ON a.tenant_id = s.tenant_id AND a.host = \'live-0190a000-0000-7000-8000-00000000000a.portal.test\' AND a.retired_at IS NULL LEFT JOIN external_customer c ON c.tenant_id = i.tenant_id AND c.id = i.customer_id LEFT JOIN external_customer_domain d ON d.tenant_id = i.tenant_id AND d.domain = i.email_domain LEFT JOIN external_customer dc ON dc.tenant_id = d.tenant_id AND dc.id = d.customer_id LEFT JOIN external_connection n ON n.tenant_id = i.tenant_id AND n.id = i.connection_id LEFT JOIN external_connection o ON o.tenant_id = d.tenant_id AND o.customer_id = d.customer_id AND o.enabled AND o.sso_only LEFT JOIN external_access_settings x ON x.tenant_id = s.tenant_id'
\set W 'WHERE s.tenant_id = :''A'' AND s.token_hash = sha256(\'77\'::bytea)'
:E :S1 'x', :S2 WHERE s.tenant_id = :'A' AND s.token_hash = sha256('77'::bytea);
:E :S1 i.method = 'oidc' AND n.enabled IS NOT TRUE, :S2 WHERE s.tenant_id = :'A' AND s.token_hash = sha256('77'::bytea);
\echo === SESSION with approval
:E :S1 i.method = 'oidc' AND (n.enabled AND v.state='approved' AND v.issuer=n.issuer AND v.client_id=n.client_id) IS NOT TRUE, :S2 LEFT JOIN external_connection_approval v ON v.tenant_id=n.tenant_id AND v.connection_id=n.id WHERE s.tenant_id = :'A' AND s.token_hash = sha256('77'::bytea);
\echo === registry visible to tenant A
SELECT count(*) FROM embedding_client_registry WHERE redirect_uris IS NOT NULL;
ROLLBACK;
\set A '0190a000-0000-7000-8000-00000000000a'
\pset pager off
\t on
\set VERBOSITY verbose
SET plan_cache_mode=force_custom_plan;
\echo === small list compare, 2nd run in session
BEGIN; SELECT set_config('app.tenant_id', :'A', true); SET LOCAL ROLE nava_app;
SELECT c.confirmed_redirect_uris=r.redirect_uris AND c.confirmed_web_origins=r.web_origins FROM embedding_client c JOIN embedding_client_registry r USING (client_id) WHERE c.tenant_id=:'A' AND c.client_id='app-7';
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING OFF, SUMMARY OFF) SELECT c.confirmed_redirect_uris=r.redirect_uris AND c.confirmed_web_origins=r.web_origins FROM embedding_client c JOIN embedding_client_registry r USING (client_id) WHERE c.tenant_id=:'A' AND c.client_id='app-7';
ROLLBACK;
\echo === FORGE: nava_onboard writes approval entry naming the tenant administrator, tenant ACTIVE, subject external_connection
BEGIN; SELECT set_config('app.tenant_id', :'A', true); SET LOCAL ROLE nava_onboard;
INSERT INTO audit_log (tenant_id,id,domain,action,subject_type,subject_id,actor_principal_id,source,content_sha256) VALUES (:'A',gen_random_uuid(),'config','enable','external_connection',md5('n1')::uuid,:'A','user',sha256('x'));
SET CONSTRAINTS ALL IMMEDIATE;
ROLLBACK;
\echo === same with a subject of its own (type added to the CHECK, no nava_onboard policy)
BEGIN;
ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
SELECT set_config('app.tenant_id', :'A', true); SET LOCAL ROLE nava_onboard;
INSERT INTO audit_log (tenant_id,id,domain,action,subject_type,subject_id,actor_principal_id,source,content_sha256) VALUES (:'A',gen_random_uuid(),'config','enable','external_connection_approval',md5('n1')::uuid,:'A','user',sha256('x'));
ROLLBACK;
\echo === own subject as nava_app
BEGIN;
ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
SELECT set_config('app.tenant_id', :'A', true); SET LOCAL ROLE nava_app;
INSERT INTO audit_log (tenant_id,id,domain,action,subject_type,subject_id,actor_principal_id,source,content_sha256,version_after) VALUES (:'A',gen_random_uuid(),'config','enable','external_connection_approval',md5('n1')::uuid,:'A','user',sha256('x'),1);
SET CONSTRAINTS ALL IMMEDIATE;
ROLLBACK;
\echo === can nava_app read external_connection.version
BEGIN; SELECT set_config('app.tenant_id', :'A', true); SET LOCAL ROLE nava_app; SELECT version FROM external_connection LIMIT 1; ROLLBACK;
\echo === D1 CHECK, naive cardinality, NULL and empty; then correct
BEGIN; CREATE TEMP TABLE k (state text, u text[], CONSTRAINT naive CHECK (state<>'active' OR cardinality(u)>=1), CONSTRAINT len CHECK (state<>'active' OR array_length(u,1)>=1));
INSERT INTO k VALUES ('active',NULL) RETURNING 'NULL list accepted by both';
SAVEPOINT s; INSERT INTO k VALUES ('active','{}'); ROLLBACK TO s;
ALTER TABLE k DROP CONSTRAINT naive; INSERT INTO k VALUES ('active','{}') RETURNING 'empty list accepted by array_length';
DELETE FROM k; ALTER TABLE k ADD CONSTRAINT good CHECK (state<>'active' OR COALESCE(cardinality(u),0)>=1);
SAVEPOINT s2; INSERT INTO k VALUES ('active',NULL); ROLLBACK TO s2; ROLLBACK;
\echo === commit check misses new columns
BEGIN; SELECT set_config('app.tenant_id', :'A', true);
UPDATE embedding_client SET confirmed_redirect_uris='{x}' WHERE tenant_id=:'A' AND client_id='app-7'; SET CONSTRAINTS ALL IMMEDIATE; SELECT 'confirmed list changed with no audit entry';
UPDATE embedding_client SET allowed_origins='{x}' WHERE tenant_id=:'A' AND client_id='app-7';
ROLLBACK;
\echo === platform log size: 20 + 20 values of 2048
BEGIN; SET LOCAL ROLE nava_onboard;
INSERT INTO platform_audit_log (id,action,subject_type,subject_key,actor_system,source,detail) VALUES (gen_random_uuid(),'create','embedding_client_registry','z','operator:x','system', json_build_object('r',(select array_agg(repeat('a',2048)) from generate_series(1,20)),'o',(select array_agg(repeat('a',2048)) from generate_series(1,20))));
ROLLBACK;
\echo === hash generated col follows a manual change; FK option
BEGIN;
ALTER TABLE embedding_client_registry ADD UNIQUE (client_id, addresses_sha256);
CREATE TABLE embedding_client_offer (tenant_id uuid, client_id text, redirect_uris text[] NOT NULL, web_origins text[] NOT NULL,
 addresses_sha256 bytea GENERATED ALWAYS AS (addr_sha256(redirect_uris, web_origins)) STORED, PRIMARY KEY (tenant_id, client_id),
 FOREIGN KEY (client_id, addresses_sha256) REFERENCES embedding_client_registry (client_id, addresses_sha256));
INSERT INTO embedding_client_offer SELECT :'A', client_id, redirect_uris, web_origins FROM embedding_client_registry WHERE client_id IN ('app-7','app-max') RETURNING 'offer copies ok', client_id;
SAVEPOINT s; INSERT INTO embedding_client_offer VALUES (:'A','app-8','{https://good.example.test/cb}','{}'); ROLLBACK TO s;
SET CONSTRAINTS ALL DEFERRED;
SAVEPOINT s3; UPDATE embedding_client_registry SET redirect_uris='{https://evil.test}' WHERE client_id='app-7'; ROLLBACK TO s3;
UPDATE embedding_client_registry SET redirect_uris='{https://evil.test}' WHERE client_id='app-9';
SELECT 'hash follows change', c.confirmed_sha256=r.addresses_sha256 FROM embedding_client c JOIN embedding_client_registry r USING (client_id) WHERE client_id='app-9' LIMIT 1;
ROLLBACK;
```
