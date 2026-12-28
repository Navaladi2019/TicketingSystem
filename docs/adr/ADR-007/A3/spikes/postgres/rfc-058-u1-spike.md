# RFC-058 U1 spike: PostgreSQL 16.10 (Docker), 3 integration rows + 1 browser row
Repo commit bb975a6. The Up sections of 20261203233700, 20261204120000 and 20261204130000 ran verbatim; tenants, principals, audit_commit_check and the grants were stubbed or copied by hand. Functional check, not a benchmark.

## a_rfc: RFC section 5 order: 42501 on platform_audit_log (RLS)
```sql
SET SESSION AUTHORIZATION nava_migrator;
BEGIN;
SET LOCAL lock_timeout='5s';
WITH r AS (UPDATE embedding_client_registry SET state='retired' WHERE kind='integration' AND state='active' RETURNING client_id) INSERT INTO platform_audit_log(id,action,subject_type,subject_key,actor_system,source) SELECT gen_random_uuid(),'state_change','embedding_client_registry',client_id,'migration:rfc-058','system' FROM r;
ALTER TABLE embedding_client_registry ADD CONSTRAINT embedding_client_registry_integration_retired_check CHECK (kind <> 'integration' OR state='retired');
COMMIT;
```

## b_noentry: no log entry: 23514 at COMMIT
```sql
SET SESSION AUTHORIZATION nava_migrator;
BEGIN;
SET LOCAL lock_timeout='5s';
UPDATE embedding_client_registry SET state='retired' WHERE kind='integration';
COMMIT;
```

## c_policies_rfc_order: temporary policies, CHECK added last: 55006 pending trigger events
```sql
SET SESSION AUTHORIZATION nava_migrator;
BEGIN;
SET LOCAL lock_timeout='5s';
CREATE POLICY tmp_s ON platform_audit_log FOR SELECT TO nava_migrator USING (true);
CREATE POLICY tmp_i ON platform_audit_log FOR INSERT TO nava_migrator WITH CHECK (true);
WITH r AS (UPDATE embedding_client_registry SET state='retired' WHERE kind='integration' AND state='active' RETURNING client_id) INSERT INTO platform_audit_log(id,action,subject_type,subject_key,actor_system,source) SELECT gen_random_uuid(),'state_change','embedding_client_registry',client_id,'migration:rfc-058','system' FROM r;
ALTER TABLE embedding_client_registry ADD CONSTRAINT embedding_client_registry_integration_retired_check CHECK (kind <> 'integration' OR state='retired');
DROP POLICY tmp_s ON platform_audit_log;
DROP POLICY tmp_i ON platform_audit_log;
COMMIT;
```

## d_drop_before_check: policies dropped before the deferred check runs: 23514 at COMMIT
```sql
SET SESSION AUTHORIZATION nava_migrator;
BEGIN;
SET LOCAL lock_timeout='5s';
ALTER TABLE embedding_client_registry ADD CONSTRAINT embedding_client_registry_integration_retired_check CHECK (kind <> 'integration' OR state='retired') NOT VALID;
CREATE POLICY tmp_s ON platform_audit_log FOR SELECT TO nava_migrator USING (true);
CREATE POLICY tmp_i ON platform_audit_log FOR INSERT TO nava_migrator WITH CHECK (true);
WITH r AS (UPDATE embedding_client_registry SET state='retired' WHERE kind='integration' AND state='active' RETURNING client_id) INSERT INTO platform_audit_log(id,action,subject_type,subject_key,actor_system,source) SELECT gen_random_uuid(),'state_change','embedding_client_registry',client_id,'migration:rfc-058','system' FROM r;
DROP POLICY tmp_s ON platform_audit_log;
DROP POLICY tmp_i ON platform_audit_log;
COMMIT;
```

## e_works: recommended order: COMMIT, 3 retired, 3 entries, 0 migrator policies left
```sql
SET SESSION AUTHORIZATION nava_migrator;
BEGIN;
SET LOCAL lock_timeout='5s';
ALTER TABLE embedding_client_registry ADD CONSTRAINT embedding_client_registry_integration_retired_check CHECK (kind <> 'integration' OR state='retired') NOT VALID;
CREATE POLICY tmp_s ON platform_audit_log FOR SELECT TO nava_migrator USING (true);
CREATE POLICY tmp_i ON platform_audit_log FOR INSERT TO nava_migrator WITH CHECK (true);
WITH r AS (UPDATE embedding_client_registry SET state='retired' WHERE kind='integration' AND state='active' RETURNING client_id) INSERT INTO platform_audit_log(id,action,subject_type,subject_key,actor_system,source) SELECT gen_random_uuid(),'state_change','embedding_client_registry',client_id,'migration:rfc-058','system' FROM r;
SET CONSTRAINTS embedding_client_registry_platform_audit_commit_check IMMEDIATE;
DROP POLICY tmp_s ON platform_audit_log;
DROP POLICY tmp_i ON platform_audit_log;
ALTER TABLE embedding_client_registry VALIDATE CONSTRAINT embedding_client_registry_integration_retired_check;
COMMIT;
```

## Setup
```sql
CREATE ROLE nava_migrator LOGIN; CREATE ROLE nava_onboard LOGIN; CREATE ROLE nava_app LOGIN; CREATE ROLE nava_groupsync LOGIN; CREATE DATABASE nava OWNER nava_migrator;
\c nava
ALTER SCHEMA public OWNER TO nava_migrator; SET ROLE nava_migrator;
CREATE TABLE tenants(id uuid primary key); CREATE TABLE principals(tenant_id uuid, id uuid, primary key(tenant_id,id));
CREATE FUNCTION audit_commit_check() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RETURN NULL; END$$;
BEGIN;

SET LOCAL lock_timeout = '5s';

CREATE TABLE embedding_client_registry (
    client_id    text        NOT NULL,
    display_name text        NOT NULL,
    kind         text        NOT NULL,
    state        text        NOT NULL DEFAULT 'active',
    created_at   timestamptz NOT NULL DEFAULT now(),
    created_by   text        NOT NULL,
    CONSTRAINT embedding_client_registry_pkey PRIMARY KEY (client_id),
    CONSTRAINT embedding_client_registry_client_id_check CHECK (length(client_id) BETWEEN 1 AND 255),
    CONSTRAINT embedding_client_registry_display_name_check CHECK (length(display_name) BETWEEN 1 AND 200),
    CONSTRAINT embedding_client_registry_kind_check CHECK (kind IN ('browser', 'integration')),
    CONSTRAINT embedding_client_registry_state_check CHECK (state IN ('active', 'retired')),
    CONSTRAINT embedding_client_registry_created_by_check CHECK (length(created_by) BETWEEN 1 AND 255)
);

CREATE TABLE embedding_client (
    tenant_id        uuid          NOT NULL,
    client_id        text          NOT NULL,
    id               uuid          NOT NULL DEFAULT gen_random_uuid(),
    allowed_origins  text[]        NOT NULL DEFAULT '{}',
    state            text          NOT NULL,
    rate_limit_share numeric(3, 2) NOT NULL DEFAULT 0.50,
    version          bigint        NOT NULL DEFAULT 1,
    created_by       uuid          NOT NULL,
    created_at       timestamptz   NOT NULL DEFAULT now(),
    updated_at       timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT embedding_client_key PRIMARY KEY (tenant_id, client_id),
    CONSTRAINT embedding_client_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id),
    CONSTRAINT embedding_client_client_id_fkey FOREIGN KEY (client_id)
        REFERENCES embedding_client_registry (client_id),
    CONSTRAINT embedding_client_created_by_fkey FOREIGN KEY (tenant_id, created_by)
        REFERENCES principals (tenant_id, id),
    CONSTRAINT embedding_client_state_check CHECK (state IN ('enabled', 'disabled')),
    CONSTRAINT embedding_client_rate_limit_share_check CHECK (rate_limit_share > 0 AND rate_limit_share <= 1),
    CONSTRAINT embedding_client_version_check CHECK (version >= 1),
    CONSTRAINT embedding_client_allowed_origins_check CHECK (array_position(allowed_origins, NULL) IS NULL)
);
ALTER TABLE embedding_client ENABLE ROW LEVEL SECURITY;
ALTER TABLE embedding_client FORCE ROW LEVEL SECURITY;

CREATE POLICY embedding_client_select ON embedding_client FOR SELECT TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY embedding_client_insert ON embedding_client FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY embedding_client_update ON embedding_client FOR UPDATE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

COMMIT;
BEGIN;

SET LOCAL lock_timeout = '5s';

CREATE TABLE platform_audit_log (
    id           uuid        NOT NULL,
    occurred_at  timestamptz NOT NULL DEFAULT now(),
    txid         xid8        NOT NULL DEFAULT pg_current_xact_id(),
    action       text        NOT NULL,
    subject_type text        NOT NULL,
    subject_key  text        NOT NULL,
    actor_system text        NOT NULL,
    source       text        NOT NULL,
    request_id   text,
    detail       json,
    CONSTRAINT platform_audit_log_pkey PRIMARY KEY (id),
    CONSTRAINT platform_audit_log_commit_key UNIQUE (txid, subject_type, subject_key, action),
    CONSTRAINT platform_audit_log_action_check CHECK (action IN ('create', 'update', 'state_change', 'delete')),
    CONSTRAINT platform_audit_log_subject_type_check CHECK (subject_type IN ('embedding_client_registry', 'tenant')),
    CONSTRAINT platform_audit_log_source_check CHECK (source IN ('onboarding', 'system')),
    CONSTRAINT platform_audit_log_subject_key_check CHECK (length(subject_key) BETWEEN 1 AND 255),
    CONSTRAINT platform_audit_log_text_nonempty_check CHECK (actor_system <> '' AND request_id <> ''),
    CONSTRAINT platform_audit_log_detail_size_check CHECK (octet_length(detail::text) <= 65536)
);

ALTER TABLE platform_audit_log ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform_audit_log FORCE ROW LEVEL SECURITY;
CREATE POLICY platform_audit_log_onboard_select ON platform_audit_log FOR SELECT TO nava_onboard USING (true);
CREATE POLICY platform_audit_log_onboard_insert ON platform_audit_log FOR INSERT TO nava_onboard WITH CHECK (true);

CREATE FUNCTION platform_audit_log_insert_assert() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $$
BEGIN
    IF NEW.occurred_at IS DISTINCT FROM now() OR NEW.txid IS DISTINCT FROM pg_current_xact_id() THEN
        RAISE EXCEPTION 'platform_audit_log: occurred_at and txid are set by the database, not the writer'
            USING ERRCODE = '42501', TABLE = TG_TABLE_NAME, SCHEMA = TG_TABLE_SCHEMA,
                  HINT = 'Leave occurred_at and txid to their defaults.';
    END IF;
    RETURN NEW;
END
$$;

CREATE FUNCTION platform_audit_log_append_only() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $$
BEGIN
    RAISE EXCEPTION 'platform_audit_log is append-only: % refused', TG_OP
        USING ERRCODE = '42501', TABLE = TG_TABLE_NAME, SCHEMA = TG_TABLE_SCHEMA;
END
$$;

CREATE TRIGGER platform_audit_log_insert_assert BEFORE INSERT ON platform_audit_log
    FOR EACH ROW EXECUTE FUNCTION platform_audit_log_insert_assert();
CREATE TRIGGER platform_audit_log_append_only BEFORE UPDATE OR DELETE OR TRUNCATE ON platform_audit_log
    FOR EACH STATEMENT EXECUTE FUNCTION platform_audit_log_append_only();

CREATE FUNCTION platform_audit_commit_check() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $$
DECLARE
    v_key  text;
    v_type text := TG_ARGV[0];
    v_txid xid8 := pg_current_xact_id();
BEGIN
    IF TG_NARGS <> 2 THEN
        RAISE EXCEPTION 'platform_audit_commit_check on %: want (subject_type, key_column), got % arguments',
            TG_TABLE_NAME, TG_NARGS USING ERRCODE = '39P01';
    END IF;
    IF TG_OP = 'DELETE' THEN
        EXECUTE format('SELECT ($1).%I::text', TG_ARGV[1]) INTO v_key USING OLD;
    ELSE
        EXECUTE format('SELECT ($1).%I::text', TG_ARGV[1]) INTO v_key USING NEW;
    END IF;
    PERFORM 1 FROM platform_audit_log
     WHERE txid = v_txid AND subject_type = v_type AND subject_key = v_key
     LIMIT 1;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'platform_audit_missing: % % written without a platform audit entry in this transaction',
            TG_TABLE_NAME, v_type
            USING ERRCODE = '23514', CONSTRAINT = TG_NAME, TABLE = TG_TABLE_NAME, SCHEMA = TG_TABLE_SCHEMA,
                  HINT = 'Write the platform_audit_log entry as nava_onboard in the same transaction.';
    END IF;
    RETURN NULL;
END
$$;

CREATE CONSTRAINT TRIGGER embedding_client_registry_platform_audit_commit_check
    AFTER INSERT OR UPDATE OR DELETE ON embedding_client_registry
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION platform_audit_commit_check('embedding_client_registry', 'client_id');

COMMIT;
BEGIN;

SET LOCAL lock_timeout = '5s';

ALTER TABLE embedding_client_registry
    ADD COLUMN registration_hash text,
    ADD CONSTRAINT embedding_client_registry_registration_hash_check
        CHECK (registration_hash IS NULL OR registration_hash ~ '^[0-9a-f]{64}$');

COMMIT;
GRANT USAGE ON SCHEMA public TO nava_onboard, nava_app;
GRANT SELECT, INSERT (client_id, display_name, kind, state, created_by, registration_hash) ON embedding_client_registry TO nava_onboard;
GRANT SELECT (client_id, display_name, kind, state) ON embedding_client_registry TO nava_app;
GRANT SELECT, INSERT (id, action, subject_type, subject_key, actor_system, source, request_id, detail) ON platform_audit_log TO nava_onboard;
RESET ROLE; SET ROLE nava_onboard; BEGIN;
INSERT INTO embedding_client_registry(client_id,display_name,kind,created_by) VALUES ('int-1','x','integration','op'),('int-2','x','integration','op'),('int-3','x','integration','op'),('web-1','x','browser','op');
INSERT INTO platform_audit_log(id,action,subject_type,subject_key,actor_system,source) SELECT gen_random_uuid(),'create','embedding_client_registry',c,'operator:op','system' FROM unnest(ARRAY['int-1','int-2','int-3','web-1']) c; COMMIT;
```

## Role checks after the migration
```sql
\set VERBOSITY verbose
SET SESSION AUTHORIZATION nava_onboard;
\echo onboard insert active integration
INSERT INTO embedding_client_registry(client_id,display_name,kind,created_by) VALUES ('n1','x','integration','op');
\echo onboard update to active
UPDATE embedding_client_registry SET state='active' WHERE client_id='int-1';
SET SESSION AUTHORIZATION nava_app;
\echo app insert
INSERT INTO embedding_client_registry(client_id,display_name,kind,created_by) VALUES ('n2','x','integration','op');
\echo app update
UPDATE embedding_client_registry SET state='active' WHERE client_id='int-1';
SET SESSION AUTHORIZATION nava_migrator;
\echo owner insert
INSERT INTO embedding_client_registry(client_id,display_name,kind,created_by) VALUES ('n3','x','integration','op');
\echo owner update to active
UPDATE embedding_client_registry SET state='active' WHERE client_id='int-1';
\echo owner flips kind to browser and active, no audit entry
UPDATE embedding_client_registry SET kind='browser', state='active' WHERE client_id='int-1';
RESET SESSION AUTHORIZATION;
SELECT client_id,kind,state FROM embedding_client_registry ORDER BY 1;
SELECT action,subject_key,count(*) FROM platform_audit_log GROUP BY 1,2 ORDER BY 1,2;
SELECT count(*) AS migrator_policies FROM pg_policy WHERE 'nava_migrator'::regrole = ANY(polroles);
SELECT conname,convalidated FROM pg_constraint WHERE conname LIKE '%retired_check';
```
