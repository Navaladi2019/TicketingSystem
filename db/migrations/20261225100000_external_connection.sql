-- TICK-1639 (S71 P17-14a; ADR-017 D5, D11, D13; ADR-017-E2 E2-1, E2-2;
-- ADR-017-E3 E3-2, E3-5, E3-6, E3-8): the link between one tenant's support
-- page and one company's sign-in system, and the record of one sign-in under
-- way. Every grant is in db/grants.yaml.
--
--   * external_connection: written by nava_onboard only, on the operator's
--     routes, in the target tenant's transaction. Never deleted, only
--     disabled, so no foreign key to it cascades. client_secret_ref names a
--     secret; it is never the secret.
--   * One enabled connection per customer company
--     (external_connection_one_enabled): a mail domain leads to one place.
--   * external_connection_same_key makes a repeated create safe. It is NULLS
--     NOT DISTINCT, because customer_id is NULL for a tenant's own sign-in.
--   * external_login_state: one row per sign-in sent to a company, for ten
--     minutes at most. created_at is the database's clock: no role may name it
--     in an INSERT.
--   * Two purge policies (E2-1): nava_purge deletes expired sign-in states of
--     every tenant.
--   * external_identity.connection_id gets its foreign key, and nava_onboard
--     reads (tenant_id, connection_id), to know whether anyone has signed in
--     through a connection. external_identity_connection serves that read; it
--     is partial, so an emailed-code or guest identity is not in it.
--   * Audit (db/audited-tables.yaml): external_connection needs an audit_log
--     entry at COMMIT. nava_onboard's generated audit policies admit a
--     provisioning tenant only (ADR-004 R12), so two pinned ones
--     (catalog.PinnedTenantPolicies) admit entries of this subject type, as
--     tenant_limits' do. audit_log_subject_type_check mirrors
--     internal/audit/subjects.
--
-- Locks, all held to COMMIT; lock_timeout bounds each wait for one, not how
-- long it is held:
--   * ACCESS EXCLUSIVE on audit_log, taken first. Every audited write waits
--     while this migration waits for external_identity and builds its index.
--   * SHARE ROW EXCLUSIVE on tenants and external_customer, for the new
--     tables' foreign keys: their writes wait, reads go on.
--   * external_identity: SHARE ROW EXCLUSIVE for its foreign key, SHARE for its
--     index, then ACCESS EXCLUSIVE for ALTER POLICY, which stops reads too.
-- The index reads external_identity once. That table came with S70 and is
-- small; no identity has a connection yet, so the index starts empty.
-- The CHECK on audit_log and the foreign key are NOT VALID here and validated
-- by the next migration.
--
-- Down refuses while an audit entry of the new subject type exists, which is
-- as long as any connection was ever made. It lifts FORCE ROW LEVEL SECURITY
-- on audit_log for that read and restores it in the same transaction.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type IN (
    'record', 'cascade_key', 'entity_definition', 'acl_policy', 'workflow_definition', 'number_format',
    'tenant_setting', 'tenant_limits', 'comment', 'record_link', 'embedding_client', 'audit_export',
    'audit_chain', 'erasure_request', 'access_change_request', 'date_sweep', 'external_access_settings',
    'external_customer', 'external_user', 'external_invitation', 'external_connection')) NOT VALID;

CREATE TABLE external_connection (
    tenant_id         uuid        NOT NULL,
    id                uuid        NOT NULL,
    customer_id       uuid,
    label             text        NOT NULL,
    issuer            text        NOT NULL,
    client_id         text        NOT NULL,
    client_secret_ref text,
    listed            boolean     NOT NULL DEFAULT false,
    sso_only          boolean     NOT NULL DEFAULT false,
    enabled           boolean     NOT NULL DEFAULT true,
    admits_new_people boolean,
    version           bigint      NOT NULL DEFAULT 1,
    created_at        timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT external_connection_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT external_connection_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id),
    CONSTRAINT external_connection_customer_fkey FOREIGN KEY (tenant_id, customer_id)
        REFERENCES external_customer (tenant_id, id),
    CONSTRAINT external_connection_same_key UNIQUE NULLS NOT DISTINCT (tenant_id, customer_id, issuer, client_id),
    CONSTRAINT external_connection_label_check CHECK (char_length(label) BETWEEN 1 AND 60),
    CONSTRAINT external_connection_issuer_check CHECK (char_length(issuer) BETWEEN 1 AND 500),
    CONSTRAINT external_connection_client_id_check CHECK (char_length(client_id) BETWEEN 1 AND 500),
    CONSTRAINT external_connection_client_secret_ref_check CHECK (client_secret_ref ~ '^[a-z0-9][a-z0-9._-]{0,99}$'),
    CONSTRAINT external_connection_listed_check CHECK (NOT listed OR customer_id IS NULL),
    CONSTRAINT external_connection_admits_check CHECK ((admits_new_people IS NOT NULL) = (customer_id IS NULL)),
    CONSTRAINT external_connection_sso_only_check CHECK (NOT sso_only OR customer_id IS NOT NULL),
    CONSTRAINT external_connection_version_check CHECK (version >= 1)
);
CREATE UNIQUE INDEX external_connection_one_enabled ON external_connection (tenant_id, customer_id)
    WHERE enabled AND customer_id IS NOT NULL;
ALTER TABLE external_connection ENABLE ROW LEVEL SECURITY;
ALTER TABLE external_connection FORCE ROW LEVEL SECURITY;
CREATE POLICY external_connection_select ON external_connection FOR SELECT TO nava_app, nava_onboard, nava_portal
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_connection_insert ON external_connection FOR INSERT TO nava_onboard
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_connection_update ON external_connection FOR UPDATE TO nava_onboard
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY audit_log_connection_onboard_insert ON audit_log FOR INSERT TO nava_onboard
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
                AND subject_type = 'external_connection');
CREATE POLICY audit_log_connection_onboard_select ON audit_log FOR SELECT TO nava_onboard
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
           AND subject_type = 'external_connection');
CREATE CONSTRAINT TRIGGER external_connection_audit_commit_check
    AFTER INSERT OR DELETE OR UPDATE OF label, issuer, client_id, client_secret_ref, listed, sso_only, enabled, admits_new_people, version
    ON external_connection
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION audit_commit_check('external_connection', 'id');

CREATE TABLE external_login_state (
    tenant_id       uuid        NOT NULL,
    state_hash      bytea       NOT NULL,
    connection_id   uuid        NOT NULL,
    browser_hash    bytea       NOT NULL,
    nonce           text        NOT NULL,
    code_verifier   text        NOT NULL,
    consent_version text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    expires_at      timestamptz NOT NULL,
    used_at         timestamptz,
    CONSTRAINT external_login_state_pkey PRIMARY KEY (tenant_id, state_hash),
    CONSTRAINT external_login_state_connection_fkey FOREIGN KEY (tenant_id, connection_id)
        REFERENCES external_connection (tenant_id, id),
    CONSTRAINT external_login_state_state_hash_check CHECK (octet_length(state_hash) = 32),
    CONSTRAINT external_login_state_browser_hash_check CHECK (octet_length(browser_hash) = 32),
    CONSTRAINT external_login_state_length_check CHECK (expires_at <= created_at + interval '10 minutes')
);
CREATE INDEX external_login_state_purge_expires ON external_login_state (expires_at);
ALTER TABLE external_login_state ENABLE ROW LEVEL SECURITY;
ALTER TABLE external_login_state FORCE ROW LEVEL SECURITY;
CREATE POLICY external_login_state_select ON external_login_state FOR SELECT TO nava_portal
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_login_state_insert ON external_login_state FOR INSERT TO nava_portal
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_login_state_update ON external_login_state FOR UPDATE TO nava_portal
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_login_state_purge_select ON external_login_state FOR SELECT TO nava_purge
    USING (expires_at < now());
CREATE POLICY external_login_state_purge ON external_login_state FOR DELETE TO nava_purge
    USING (expires_at < now());

ALTER TABLE external_identity
    ADD CONSTRAINT external_identity_connection_fkey FOREIGN KEY (tenant_id, connection_id)
        REFERENCES external_connection (tenant_id, id) NOT VALID;
CREATE INDEX external_identity_connection ON external_identity (tenant_id, connection_id) WHERE connection_id IS NOT NULL;
ALTER POLICY external_identity_select ON external_identity TO nava_app, nava_portal, nava_erasure, nava_onboard;

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM audit_log WHERE subject_type = 'external_connection') THEN
        RAISE EXCEPTION 'audit_log has external_connection rows: the older CHECK cannot be restored, and audit rows are never rewritten'
            USING ERRCODE = 'object_in_use',
                  HINT = 'Disable the connections and fix forward with a new migration.';
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE audit_log FORCE ROW LEVEL SECURITY;

ALTER POLICY external_identity_select ON external_identity TO nava_app, nava_portal, nava_erasure;
DROP INDEX external_identity_connection;
ALTER TABLE external_identity DROP CONSTRAINT external_identity_connection_fkey;
DROP POLICY audit_log_connection_onboard_select ON audit_log;
DROP POLICY audit_log_connection_onboard_insert ON audit_log;
DROP TABLE external_login_state, external_connection;

ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type IN (
    'record', 'cascade_key', 'entity_definition', 'acl_policy', 'workflow_definition', 'number_format',
    'tenant_setting', 'tenant_limits', 'comment', 'record_link', 'embedding_client', 'audit_export',
    'audit_chain', 'erasure_request', 'access_change_request', 'date_sweep', 'external_access_settings',
    'external_customer', 'external_user', 'external_invitation')) NOT VALID;
