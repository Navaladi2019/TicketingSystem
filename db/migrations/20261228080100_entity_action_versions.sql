-- TICK-1644 (S80 P19-11; ADR-019-A3 "The table"), 2 of 4: the published
-- versions of an entity type's action document. Every grant is in
-- db/grants.yaml.
--
--   * One row per published version, never changed. No role has UPDATE or
--     DELETE, and no policy admits either.
--   * doc is json, not jsonb, so the stored text is the published bytes:
--     doc_sha256 and the 262,144-byte limit are both taken from it (as
--     workflow_definition_versions.body).
--   * published_by is NULL only for a version that onboarding or the operator
--     command wrote.
--   * The primary key is the only index: every read names the type.
--   * Audit (db/audited-tables.yaml): a version needs an audit_log entry of
--     subject type entity_actions, for the same entity type, at COMMIT.
--
-- Its own transaction, apart from the audit CHECKs: see 20261228080000.
--
-- Locks, held to COMMIT; lock_timeout bounds each wait for one:
--   * Up: SHARE ROW EXCLUSIVE on entity_definitions, then on principals, for
--     the foreign keys. Their writes wait, reads go on. No request writes both
--     in one transaction.
--   * Down: ACCESS EXCLUSIVE on this table, and by DROP TABLE on
--     entity_definitions and principals too, because the foreign keys'
--     triggers there go. Reads of both wait as well, so a request that uses
--     both can deadlock with a rollback; PostgreSQL then cancels one of them.
--
-- Down refuses while a version exists. It lifts FORCE ROW LEVEL SECURITY for
-- that read.

-- +goose Up

SET LOCAL lock_timeout = '5s';

CREATE TABLE entity_action_versions (
    tenant_id            uuid        NOT NULL,
    entity_definition_id uuid        NOT NULL,
    version              integer     NOT NULL,
    doc                  json        NOT NULL,
    doc_sha256           bytea       NOT NULL,
    published_by         uuid,
    published_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT entity_action_versions_pkey PRIMARY KEY (tenant_id, entity_definition_id, version),
    CONSTRAINT entity_action_versions_entity_definition_fkey FOREIGN KEY (tenant_id, entity_definition_id)
        REFERENCES entity_definitions (tenant_id, id),
    CONSTRAINT entity_action_versions_published_by_fkey FOREIGN KEY (tenant_id, published_by)
        REFERENCES principals (tenant_id, id),
    CONSTRAINT entity_action_versions_version_check CHECK (version >= 1),
    CONSTRAINT entity_action_versions_doc_check CHECK (json_typeof(doc) = 'object'),
    CONSTRAINT entity_action_versions_doc_sha256_check
        CHECK (doc_sha256 = sha256(convert_to(doc::text, 'UTF8'))),
    CONSTRAINT entity_action_versions_doc_size_check
        CHECK (octet_length(convert_to(doc::text, 'UTF8')) <= 262144)
);
ALTER TABLE entity_action_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE entity_action_versions FORCE ROW LEVEL SECURITY;

-- No UPDATE or DELETE policy: there is nothing to allow.
CREATE POLICY entity_action_versions_select ON entity_action_versions FOR SELECT TO nava_app, nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY entity_action_versions_insert ON entity_action_versions FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

CREATE CONSTRAINT TRIGGER entity_action_versions_audit_commit_check
    AFTER INSERT OR DELETE ON entity_action_versions
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION audit_commit_check('entity_actions', 'entity_definition_id');

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE entity_action_versions NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM entity_action_versions) THEN
        RAISE EXCEPTION 'entity_action_versions has rows: published action documents are never deleted'
            USING ERRCODE = 'object_in_use', HINT = 'Fix forward with a new migration.';
    END IF;
END
$$;
-- +goose StatementEnd

DROP TABLE entity_action_versions;
