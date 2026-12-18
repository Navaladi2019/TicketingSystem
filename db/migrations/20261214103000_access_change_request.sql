-- TICK-1419 (S53 P13A1-03; ADR-012-A1 A1-8, A1-12, Consequences, A6): the
-- storage of the two-person rule for widening access changes.
--
-- access_change_request (A1-8): one request to publish a widening ACL
-- (kind 'acl') or to turn the two-person setting off (kind 'setting').
-- Tenant-leading keys, ENABLE + FORCE RLS, one policy per command for
-- nava_app and no DELETE policy (a request is withdrawn, never deleted).
-- CHECKs:
--   * kind: an 'acl' request has definition_id, base_acl_version, rules and
--     masks and no setting_value; a 'setting' request has setting_value and
--     none of the four.
--   * applied_version is set exactly when an 'acl' request is approved, and
--     the partial unique key (tenant_id, definition_id, applied_version)
--     makes a published version the result of at most one request (single
--     use).
--   * decided_by and decided_at are set together, exactly when the request
--     left 'pending'. Expiry is computed at read and decide time (database
--     now() against expires_at), never stored as a state.
--   * expires_at is after created_at. The writer sets it from the platform
--     config (default 7 d, bounds 1 h to 30 d); there is no column default.
-- ai_run_id has no FK yet: agent_run arrives with S37 and TICK-1432 adds it.
-- Every FK is inline in the CREATE TABLE (TICK-715 FK guard).
-- One secondary index, (tenant_id, state, created_at), for the list route;
-- the single-use key also serves lookups by (tenant_id, definition_id).
--
-- The commit check (ADR-004 R12) is attached with the new subject type
-- access_change_request, subject_id the request id: every INSERT, and every
-- UPDATE of a decision column, needs an audit entry about the request in the
-- same transaction (create, approve, reject, withdraw). The publish entry of
-- an approval is a separate acl_policy entry.
--
-- audit_log_subject_type_check mirrors internal/audit/subjects exactly
-- (TestP510bSubjectTypesMirrorRegistry): it is replaced by the same list plus
-- access_change_request, NOT VALID here, validated by the next migration
-- under SHARE UPDATE EXCLUSIVE.
--
-- Columns on existing tables, each a catalogue-only change (a NULL column,
-- or a non-volatile default stored as the attribute's missing value; no
-- table rewrite):
--   * acl_versions.change_request_id: the approved request a version came
--     from. Its FK is added in the statement that adds the column, so every
--     existing row is NULL and MATCH SIMPLE checks none (TICK-715 exemption).
--   * group_members.added_at DEFAULT now() (A6, D-13A1-6): existing rows read
--     the migration time, earlier than any request, so existing admins can
--     approve. groupsync inserts only new pairs and never rewrites one, so
--     the value survives a re-sync. Nullable: a NULL refuses the approval.
--   * tenants.access_two_person DEFAULT true (A1-12, D-13A1-7): on for every
--     tenant, existing ones included.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type IN (
    'record', 'cascade_key', 'entity_definition', 'acl_policy', 'workflow_definition', 'number_format',
    'tenant_setting', 'tenant_limits', 'comment', 'record_link', 'embedding_client', 'audit_export',
    'audit_chain', 'erasure_request', 'access_change_request')) NOT VALID;

CREATE TABLE access_change_request (
    tenant_id        uuid        NOT NULL,
    id               uuid        NOT NULL,
    kind             text        NOT NULL,
    definition_id    uuid        NULL,
    base_acl_version integer     NULL,
    rules            jsonb       NULL,
    masks            jsonb       NULL,
    setting_value    boolean     NULL,
    reasons          jsonb       NOT NULL DEFAULT '[]',
    requested_by     uuid        NOT NULL,
    ai_run_id        uuid        NULL,
    state            text        NOT NULL DEFAULT 'pending',
    created_at       timestamptz NOT NULL DEFAULT now(),
    expires_at       timestamptz NOT NULL,
    decided_by       uuid        NULL,
    decided_at       timestamptz NULL,
    applied_version  integer     NULL,
    CONSTRAINT access_change_request_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT access_change_request_definition_fkey FOREIGN KEY (tenant_id, definition_id)
        REFERENCES entity_definitions (tenant_id, id),
    CONSTRAINT access_change_request_requested_by_fkey FOREIGN KEY (tenant_id, requested_by)
        REFERENCES principals (tenant_id, id),
    CONSTRAINT access_change_request_decided_by_fkey FOREIGN KEY (tenant_id, decided_by)
        REFERENCES principals (tenant_id, id),
    CONSTRAINT access_change_request_kind_check CHECK (kind IN ('acl', 'setting')),
    CONSTRAINT access_change_request_acl_columns_check CHECK (
        (kind = 'acl'
            AND definition_id IS NOT NULL AND base_acl_version IS NOT NULL
            AND rules IS NOT NULL AND masks IS NOT NULL AND setting_value IS NULL)
        OR (kind = 'setting'
            AND definition_id IS NULL AND base_acl_version IS NULL
            AND rules IS NULL AND masks IS NULL AND setting_value IS NOT NULL)),
    CONSTRAINT access_change_request_base_version_check CHECK (base_acl_version >= 0),
    CONSTRAINT access_change_request_reasons_check CHECK (jsonb_typeof(reasons) = 'array'),
    CONSTRAINT access_change_request_state_check CHECK (state IN ('pending', 'approved', 'rejected', 'withdrawn')),
    CONSTRAINT access_change_request_expires_check CHECK (expires_at > created_at),
    CONSTRAINT access_change_request_decision_check CHECK (
        (decided_by IS NULL) = (decided_at IS NULL) AND (decided_at IS NULL) = (state = 'pending')),
    CONSTRAINT access_change_request_applied_check CHECK (
        (applied_version IS NOT NULL) = (state = 'approved' AND kind = 'acl'))
);
CREATE UNIQUE INDEX access_change_request_applied_key ON access_change_request (tenant_id, definition_id, applied_version)
    WHERE applied_version IS NOT NULL;
CREATE INDEX access_change_request_list ON access_change_request (tenant_id, state, created_at);
ALTER TABLE access_change_request ENABLE ROW LEVEL SECURITY;
ALTER TABLE access_change_request FORCE ROW LEVEL SECURITY;

CREATE POLICY access_change_request_select ON access_change_request FOR SELECT TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY access_change_request_insert ON access_change_request FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY access_change_request_update ON access_change_request FOR UPDATE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

CREATE CONSTRAINT TRIGGER access_change_request_audit_commit_check
    AFTER INSERT OR DELETE OR UPDATE OF state, decided_by, decided_at, applied_version ON access_change_request
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION audit_commit_check('access_change_request', 'id');

ALTER TABLE acl_versions
    ADD COLUMN change_request_id uuid NULL,
    ADD CONSTRAINT acl_versions_change_request_fkey FOREIGN KEY (tenant_id, change_request_id)
        REFERENCES access_change_request (tenant_id, id);

ALTER TABLE group_members ADD COLUMN added_at timestamptz NULL DEFAULT now();

ALTER TABLE tenants ADD COLUMN access_two_person boolean NOT NULL DEFAULT true;

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE tenants DROP COLUMN IF EXISTS access_two_person;
ALTER TABLE group_members DROP COLUMN IF EXISTS added_at;
ALTER TABLE acl_versions DROP COLUMN IF EXISTS change_request_id;
DROP TABLE IF EXISTS access_change_request;

-- Safe only while no audit entry has subject_type access_change_request: the
-- narrower CHECK is NOT VALID, so such rows stay, but a later VALIDATE (a
-- dump and restore) would refuse them.
ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type IN (
    'record', 'cascade_key', 'entity_definition', 'acl_policy', 'workflow_definition', 'number_format',
    'tenant_setting', 'tenant_limits', 'comment', 'record_link', 'embedding_client', 'audit_export',
    'audit_chain', 'erasure_request')) NOT VALID;
