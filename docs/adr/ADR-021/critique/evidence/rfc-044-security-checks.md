# rfc-044-security-checks: script and output

Copied unchanged from the review attachment on TICK-1585.

````text
CREATE ROLE mv LOGIN; CREATE ROLE exp LOGIN; CREATE ROLE imp LOGIN; CREATE ROLE app LOGIN;
CREATE TABLE tenants(id uuid primary key, state text not null, move_phase text);
CREATE TABLE records(tenant_id uuid, id int, secret text);
INSERT INTO tenants VALUES('aaaaaaaa-0000-4000-8000-000000000001','active'),('bbbbbbbb-0000-4000-8000-000000000002','active');
INSERT INTO records VALUES('aaaaaaaa-0000-4000-8000-000000000001',1,'A'),('bbbbbbbb-0000-4000-8000-000000000002',1,'B-secret');
ALTER TABLE tenants ENABLE ROW LEVEL SECURITY; ALTER TABLE records ENABLE ROW LEVEL SECURITY;
CREATE POLICY s ON tenants FOR SELECT TO mv,exp,imp USING(id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
CREATE POLICY u ON tenants FOR UPDATE TO mv,imp USING(id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
CREATE POLICY e ON records FOR SELECT TO exp USING(tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid AND EXISTS(SELECT 1 FROM tenants t WHERE t.id=records.tenant_id AND t.move_phase IN('copying','moving')));
GRANT SELECT ON tenants TO mv,exp,imp; GRANT UPDATE ON tenants TO mv,imp; GRANT SELECT ON records TO exp;
GRANT SET ON PARAMETER session_replication_role TO imp;
CREATE FUNCTION g() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RAISE EXCEPTION 'transition refused' USING ERRCODE='42501'; END$$;
CREATE TRIGGER g BEFORE UPDATE OF state ON tenants FOR EACH ROW EXECUTE FUNCTION g();
\echo == 1 export role alone, tenant B not moving
SET ROLE exp; SELECT set_config('app.tenant_id','bbbbbbbb-0000-4000-8000-000000000002',false) \g /dev/null
SELECT count(*) FROM records;
\echo == 2 same process also holds the role that opens a move: opens B, then reads B
RESET ROLE; SET ROLE mv; UPDATE tenants SET move_phase='copying' WHERE id='bbbbbbbb-0000-4000-8000-000000000002';
RESET ROLE; SET ROLE exp; SELECT secret FROM records;
\echo == 3 state trigger: origin, replica, replica + ENABLE ALWAYS (as parameter-grant holder)
RESET ROLE; SET ROLE imp; UPDATE tenants SET state='x';
BEGIN; SET LOCAL session_replication_role=replica; UPDATE tenants SET state='x'; ROLLBACK;
RESET ROLE; ALTER TABLE tenants ENABLE ALWAYS TRIGGER g; SET ROLE imp;
BEGIN; SET LOCAL session_replication_role=replica; UPDATE tenants SET state='x'; ROLLBACK;
\echo == 4 relay skip-list when policy/row is missing (fail-open) vs allow-list
RESET ROLE; CREATE ROLE relay; GRANT SELECT ON tenants, records TO relay; CREATE POLICY r ON records FOR SELECT TO relay USING(true);
UPDATE tenants SET move_phase='moving' WHERE id='bbbbbbbb-0000-4000-8000-000000000002';
SET ROLE relay; 
SELECT 'skip-list, policy missing: dispatches '||count(*) FROM records r WHERE NOT EXISTS(SELECT 1 FROM tenants t WHERE t.id=r.tenant_id);
SELECT 'allow-list, policy missing: dispatches '||count(*) FROM records r WHERE EXISTS(SELECT 1 FROM tenants t WHERE t.id=r.tenant_id AND t.move_phase IS NULL);
\echo == 5 parameter grant visible in the catalogue
RESET ROLE; SELECT parname,paracl FROM pg_parameter_acl;

-- ===== OUTPUT
== 1 export role alone, tenant B not moving
0
== 2 same process also holds the role that opens a move: opens B, then reads B
B-secret
== 3 state trigger: origin, replica, replica + ENABLE ALWAYS (as parameter-grant holder)
ERROR:  transition refused
CONTEXT:  PL/pgSQL function g() line 1 at RAISE
== 4 relay skip-list when policy/row is missing (fail-open) vs allow-list
ERROR:  transition refused
CONTEXT:  PL/pgSQL function g() line 1 at RAISE
skip-list, policy missing: dispatches 2
allow-list, policy missing: dispatches 0
== 5 parameter grant visible in the catalogue
session_replication_role|{postgres=sA/postgres,imp=s/postgres}

````
