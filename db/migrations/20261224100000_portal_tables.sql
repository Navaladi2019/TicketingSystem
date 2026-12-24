-- TICK-1534 (S70 P17-08; ADR-017 D3, D4, D7; ADR-017-E2 E2-1, E2-2): the
-- portal tables, what the role nava_portal may do, and the clean-up. The role
-- itself and every grant are in db/grants.yaml.
--
--   * Ten tables, each under ENABLE and FORCE ROW LEVEL SECURITY with one plain
--     tenant policy per command. tenant_id leads every key but
--     portal_address's: a host is used once, over all tenants, for ever.
--   * portal_address_lookup (allow-listed): nava_portal finds the tenant of a
--     live host before any tenant is known. Two columns by grant.
--   * principals_external_*: nava_portal reads and creates outside users only;
--     nava_app updates outside users only.
--   * group_members_insert and org_unit_members_insert also require a principal
--     that is not external, for every role. No role may UPDATE a membership's
--     principal. Group sync writes its principals in an earlier statement than
--     its memberships.
--   * tenants_tenant and external_access_settings_select also admit nava_portal.
--   * external_identity_principal_fkey carries the kind, so an identity can
--     never point at a member of staff.
--   * Six purge policies (E2-1): nava_purge deletes challenges a day old and
--     expired bot proofs and sessions, of every tenant. '24 hours', not
--     '1 day', which can be an hour shorter in a zone with summer time.
--   * Audit (db/audited-tables.yaml): external_customer and its domains need an
--     audit_log entry, portal_address a platform_audit_log one, at COMMIT.
--     audit_log_subject_type_check mirrors internal/audit/subjects.
--
-- Locks: short ACCESS EXCLUSIVE locks on tenants, principals, group_members,
-- org_unit_members, external_access_settings and audit_log for catalogue
-- changes, bounded by lock_timeout; no scan and no rewrite of an existing table. The indexes are on
-- new, empty tables. The CHECK on audit_log is NOT VALID here and validated by
-- the next migration.
--
-- Down refuses while an outside user, a portal address, or an audit entry of a
-- new subject type exists. It lifts FORCE ROW LEVEL SECURITY for those reads
-- and restores it in the same transaction.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type IN (
    'record', 'cascade_key', 'entity_definition', 'acl_policy', 'workflow_definition', 'number_format',
    'tenant_setting', 'tenant_limits', 'comment', 'record_link', 'embedding_client', 'audit_export',
    'audit_chain', 'erasure_request', 'access_change_request', 'date_sweep', 'external_access_settings',
    'external_customer', 'external_user', 'external_invitation')) NOT VALID;

ALTER POLICY tenants_tenant ON tenants TO nava_app, nava_worker, nava_portal;
ALTER POLICY external_access_settings_select ON external_access_settings TO nava_app, nava_portal;

CREATE POLICY principals_external_select ON principals FOR SELECT TO nava_portal
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND kind = 'external');
CREATE POLICY principals_external_insert ON principals FOR INSERT TO nava_portal
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND kind = 'external');
CREATE POLICY principals_external_update ON principals FOR UPDATE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND kind = 'external')
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND kind = 'external');

-- A principal the writer cannot see counts as missing, so it is refused too.
ALTER POLICY group_members_insert ON group_members
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
                AND EXISTS (SELECT 1 FROM principals p
                            WHERE p.tenant_id = group_members.tenant_id AND p.id = group_members.principal_id
                              AND p.kind <> 'external'));
ALTER POLICY org_unit_members_insert ON org_unit_members
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
                AND EXISTS (SELECT 1 FROM principals p
                            WHERE p.tenant_id = org_unit_members.tenant_id AND p.id = org_unit_members.principal_id
                              AND p.kind <> 'external'));

CREATE TABLE portal_address (
    host       text NOT NULL,
    tenant_id  uuid NOT NULL,
    retired_at timestamptz,
    CONSTRAINT portal_address_pkey PRIMARY KEY (host),
    CONSTRAINT portal_address_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id),
    CONSTRAINT portal_address_host_check CHECK (
        octet_length(host) <= 253
        AND host ~ '^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$')
);
CREATE UNIQUE INDEX portal_address_one_live ON portal_address (tenant_id) WHERE retired_at IS NULL;
ALTER TABLE portal_address ENABLE ROW LEVEL SECURITY;
ALTER TABLE portal_address FORCE ROW LEVEL SECURITY;
CREATE POLICY portal_address_select ON portal_address FOR SELECT TO nava_app, nava_onboard
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY portal_address_insert ON portal_address FOR INSERT TO nava_onboard
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY portal_address_update ON portal_address FOR UPDATE TO nava_onboard
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY portal_address_lookup ON portal_address FOR SELECT TO nava_portal
    USING (retired_at IS NULL);
CREATE CONSTRAINT TRIGGER portal_address_platform_audit_commit_check
    AFTER INSERT OR UPDATE OF retired_at ON portal_address
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION platform_audit_commit_check('tenant', 'tenant_id');

CREATE TABLE external_customer (
    tenant_id uuid    NOT NULL,
    id        uuid    NOT NULL,
    name      text    NOT NULL,
    enabled   boolean NOT NULL DEFAULT true,
    version   bigint  NOT NULL DEFAULT 1,
    CONSTRAINT external_customer_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT external_customer_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id),
    CONSTRAINT external_customer_version_check CHECK (version >= 1)
);
ALTER TABLE external_customer ENABLE ROW LEVEL SECURITY;
ALTER TABLE external_customer FORCE ROW LEVEL SECURITY;
CREATE POLICY external_customer_select ON external_customer FOR SELECT TO nava_app, nava_portal
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_customer_insert ON external_customer FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_customer_update ON external_customer FOR UPDATE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE CONSTRAINT TRIGGER external_customer_audit_commit_check
    AFTER INSERT OR DELETE OR UPDATE OF name, enabled, version ON external_customer
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION audit_commit_check('external_customer', 'id');

CREATE TABLE external_customer_domain (
    tenant_id   uuid NOT NULL,
    domain      text NOT NULL,
    customer_id uuid NOT NULL,
    CONSTRAINT external_customer_domain_pkey PRIMARY KEY (tenant_id, domain),
    CONSTRAINT external_customer_domain_customer_fkey FOREIGN KEY (tenant_id, customer_id)
        REFERENCES external_customer (tenant_id, id),
    CONSTRAINT external_customer_domain_domain_check CHECK (
        octet_length(domain) <= 253
        AND domain ~ '^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$')
);
ALTER TABLE external_customer_domain ENABLE ROW LEVEL SECURITY;
ALTER TABLE external_customer_domain FORCE ROW LEVEL SECURITY;
CREATE POLICY external_customer_domain_select ON external_customer_domain FOR SELECT TO nava_app, nava_portal
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_customer_domain_insert ON external_customer_domain FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_customer_domain_delete ON external_customer_domain FOR DELETE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE CONSTRAINT TRIGGER external_customer_domain_audit_commit_check
    AFTER INSERT OR DELETE ON external_customer_domain
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION audit_commit_check('external_customer', 'customer_id');

-- One way one person signs in. connection_id gets its foreign key with
-- external_connection (S71).
CREATE TABLE external_identity (
    tenant_id      uuid        NOT NULL,
    id             uuid        NOT NULL,
    principal_id   uuid        NOT NULL,
    principal_kind text        NOT NULL DEFAULT 'external',
    method         text        NOT NULL,
    connection_id  uuid,
    subject        text        NOT NULL,
    customer_id    uuid,
    email_domain   text,
    state          text        NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT external_identity_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT external_identity_subject_key UNIQUE NULLS NOT DISTINCT (tenant_id, method, connection_id, subject),
    CONSTRAINT external_identity_principal_fkey FOREIGN KEY (tenant_id, principal_id, principal_kind)
        REFERENCES principals (tenant_id, id, kind),
    CONSTRAINT external_identity_customer_fkey FOREIGN KEY (tenant_id, customer_id)
        REFERENCES external_customer (tenant_id, id),
    CONSTRAINT external_identity_principal_kind_check CHECK (principal_kind = 'external'),
    CONSTRAINT external_identity_method_check CHECK (method IN ('email', 'oidc', 'guest')),
    CONSTRAINT external_identity_connection_check CHECK ((method = 'oidc') = (connection_id IS NOT NULL)),
    CONSTRAINT external_identity_state_check CHECK (state IN ('unused', 'pending', 'active', 'retired'))
);
CREATE INDEX external_identity_principal ON external_identity (tenant_id, principal_id);
CREATE INDEX external_identity_email_domain ON external_identity (tenant_id, email_domain);
ALTER TABLE external_identity ENABLE ROW LEVEL SECURITY;
ALTER TABLE external_identity FORCE ROW LEVEL SECURITY;
CREATE POLICY external_identity_select ON external_identity FOR SELECT TO nava_app, nava_portal, nava_erasure
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_identity_insert ON external_identity FOR INSERT TO nava_portal
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_identity_update ON external_identity FOR UPDATE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_identity_delete ON external_identity FOR DELETE TO nava_erasure
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

CREATE TABLE external_invitation (
    tenant_id    uuid        NOT NULL,
    id           uuid        NOT NULL,
    email        text        NOT NULL,
    customer_id  uuid,
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL,
    used_at      timestamptz,
    withdrawn_at timestamptz,
    CONSTRAINT external_invitation_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT external_invitation_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id),
    CONSTRAINT external_invitation_customer_fkey FOREIGN KEY (tenant_id, customer_id)
        REFERENCES external_customer (tenant_id, id),
    CONSTRAINT external_invitation_email_check CHECK (email = lower(email))
);
CREATE UNIQUE INDEX external_invitation_one_open ON external_invitation (tenant_id, email)
    WHERE used_at IS NULL AND withdrawn_at IS NULL;
ALTER TABLE external_invitation ENABLE ROW LEVEL SECURITY;
ALTER TABLE external_invitation FORCE ROW LEVEL SECURITY;
CREATE POLICY external_invitation_select ON external_invitation FOR SELECT TO nava_app, nava_portal, nava_erasure
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_invitation_insert ON external_invitation FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_invitation_update ON external_invitation FOR UPDATE TO nava_app, nava_portal
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_invitation_delete ON external_invitation FOR DELETE TO nava_erasure
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

-- created_at is the database's clock: the purge policy and the limits both
-- count from it, and no role may name it in an INSERT.
CREATE TABLE external_challenge (
    tenant_id    uuid        NOT NULL,
    id           uuid        NOT NULL,
    address_key  text        NOT NULL,
    code_hmac    bytea       NOT NULL,
    browser_hash bytea       NOT NULL,
    attempts     integer     NOT NULL DEFAULT 0,
    over_limit   boolean     NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL,
    used_at      timestamptz,
    CONSTRAINT external_challenge_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT external_challenge_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id),
    CONSTRAINT external_challenge_code_hmac_check CHECK (octet_length(code_hmac) = 32),
    CONSTRAINT external_challenge_browser_hash_check CHECK (octet_length(browser_hash) = 32),
    CONSTRAINT external_challenge_attempts_check CHECK (attempts >= 0)
);
CREATE INDEX external_challenge_address ON external_challenge (tenant_id, address_key, created_at);
CREATE INDEX external_challenge_purge_created ON external_challenge (created_at);
ALTER TABLE external_challenge ENABLE ROW LEVEL SECURITY;
ALTER TABLE external_challenge FORCE ROW LEVEL SECURITY;
CREATE POLICY external_challenge_select ON external_challenge FOR SELECT TO nava_portal
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_challenge_insert ON external_challenge FOR INSERT TO nava_portal
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_challenge_update ON external_challenge FOR UPDATE TO nava_portal
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_challenge_purge_select ON external_challenge FOR SELECT TO nava_purge
    USING (created_at < now() - interval '24 hours');
CREATE POLICY external_challenge_purge ON external_challenge FOR DELETE TO nava_purge
    USING (created_at < now() - interval '24 hours');

CREATE TABLE external_code_day (
    tenant_id uuid    NOT NULL,
    day       date    NOT NULL,
    new_codes integer NOT NULL DEFAULT 0,
    all_codes integer NOT NULL DEFAULT 0,
    CONSTRAINT external_code_day_pkey PRIMARY KEY (tenant_id, day),
    CONSTRAINT external_code_day_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id),
    CONSTRAINT external_code_day_counts_check CHECK (new_codes >= 0 AND all_codes >= 0)
);
ALTER TABLE external_code_day ENABLE ROW LEVEL SECURITY;
ALTER TABLE external_code_day FORCE ROW LEVEL SECURITY;
CREATE POLICY external_code_day_select ON external_code_day FOR SELECT TO nava_portal
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_code_day_insert ON external_code_day FOR INSERT TO nava_portal
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_code_day_update ON external_code_day FOR UPDATE TO nava_portal
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

CREATE TABLE external_bot_proof (
    tenant_id  uuid        NOT NULL,
    proof_hash bytea       NOT NULL,
    expires_at timestamptz NOT NULL,
    CONSTRAINT external_bot_proof_pkey PRIMARY KEY (tenant_id, proof_hash),
    CONSTRAINT external_bot_proof_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id),
    CONSTRAINT external_bot_proof_proof_hash_check CHECK (octet_length(proof_hash) = 32)
);
CREATE INDEX external_bot_proof_purge_expires ON external_bot_proof (expires_at);
ALTER TABLE external_bot_proof ENABLE ROW LEVEL SECURITY;
ALTER TABLE external_bot_proof FORCE ROW LEVEL SECURITY;
CREATE POLICY external_bot_proof_insert ON external_bot_proof FOR INSERT TO nava_portal
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_bot_proof_purge_select ON external_bot_proof FOR SELECT TO nava_purge
    USING (expires_at < now());
CREATE POLICY external_bot_proof_purge ON external_bot_proof FOR DELETE TO nava_purge
    USING (expires_at < now());

CREATE TABLE external_session (
    tenant_id   uuid        NOT NULL,
    token_hash  bytea       NOT NULL,
    identity_id uuid        NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    expires_at  timestamptz NOT NULL,
    idle_at     timestamptz NOT NULL,
    CONSTRAINT external_session_pkey PRIMARY KEY (tenant_id, token_hash),
    CONSTRAINT external_session_identity_fkey FOREIGN KEY (tenant_id, identity_id)
        REFERENCES external_identity (tenant_id, id),
    CONSTRAINT external_session_token_hash_check CHECK (octet_length(token_hash) = 32)
);
CREATE INDEX external_session_identity ON external_session (tenant_id, identity_id);
CREATE INDEX external_session_purge_expires ON external_session (expires_at);
ALTER TABLE external_session ENABLE ROW LEVEL SECURITY;
ALTER TABLE external_session FORCE ROW LEVEL SECURITY;
CREATE POLICY external_session_select ON external_session FOR SELECT TO nava_app, nava_portal, nava_erasure
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_session_insert ON external_session FOR INSERT TO nava_portal
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_session_update ON external_session FOR UPDATE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_session_delete ON external_session FOR DELETE TO nava_app, nava_portal, nava_erasure
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_session_purge_select ON external_session FOR SELECT TO nava_purge
    USING (expires_at < now());
CREATE POLICY external_session_purge ON external_session FOR DELETE TO nava_purge
    USING (expires_at < now());

CREATE TABLE external_consent (
    tenant_id   uuid        NOT NULL,
    identity_id uuid        NOT NULL,
    version     text        NOT NULL,
    accepted_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT external_consent_pkey PRIMARY KEY (tenant_id, identity_id, version),
    CONSTRAINT external_consent_identity_fkey FOREIGN KEY (tenant_id, identity_id)
        REFERENCES external_identity (tenant_id, id)
);
ALTER TABLE external_consent ENABLE ROW LEVEL SECURITY;
ALTER TABLE external_consent FORCE ROW LEVEL SECURITY;
CREATE POLICY external_consent_select ON external_consent FOR SELECT TO nava_app, nava_portal, nava_erasure
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_consent_insert ON external_consent FOR INSERT TO nava_portal
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_consent_delete ON external_consent FOR DELETE TO nava_erasure
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE principals NO FORCE ROW LEVEL SECURITY;
ALTER TABLE audit_log NO FORCE ROW LEVEL SECURITY;
ALTER TABLE portal_address NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM principals WHERE kind = 'external') THEN
        RAISE EXCEPTION 'principals has external rows: the older schema cannot hold how they sign in'
            USING ERRCODE = 'object_in_use',
                  HINT = 'There is no rollback after the first outside user (ADR-017). Switch outside access off in external_access_settings and fix forward.';
    END IF;
    IF EXISTS (SELECT 1 FROM audit_log WHERE subject_type IN ('external_customer', 'external_user', 'external_invitation')) THEN
        RAISE EXCEPTION 'audit_log has outside-user rows: the older CHECK cannot be restored, and audit rows are never rewritten'
            USING ERRCODE = 'object_in_use',
                  HINT = 'Fix forward with a new migration.';
    END IF;
    IF EXISTS (SELECT 1 FROM portal_address) THEN
        RAISE EXCEPTION 'portal_address has rows: a host is never given to another tenant, and dropping the table would forget which are used'
            USING ERRCODE = 'object_in_use',
                  HINT = 'Fix forward with a new migration.';
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE audit_log FORCE ROW LEVEL SECURITY;
ALTER TABLE principals FORCE ROW LEVEL SECURITY;

DROP TABLE external_consent, external_session, external_bot_proof, external_code_day, external_challenge,
    external_invitation, external_identity, external_customer_domain, external_customer, portal_address;

ALTER POLICY org_unit_members_insert ON org_unit_members
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
ALTER POLICY group_members_insert ON group_members
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
DROP POLICY principals_external_update ON principals;
DROP POLICY principals_external_insert ON principals;
DROP POLICY principals_external_select ON principals;
ALTER POLICY external_access_settings_select ON external_access_settings TO nava_app;
ALTER POLICY tenants_tenant ON tenants TO nava_app, nava_worker;

ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type IN (
    'record', 'cascade_key', 'entity_definition', 'acl_policy', 'workflow_definition', 'number_format',
    'tenant_setting', 'tenant_limits', 'comment', 'record_link', 'embedding_client', 'audit_export',
    'audit_chain', 'erasure_request', 'access_change_request', 'date_sweep', 'external_access_settings')) NOT VALID;
