-- TICK-1882 (ADR-024 D1, D5): workflow_drafts, the one saved draft of a
-- workflow. A draft exists before its workflow does, so its key is the
-- workflow's key and it has no foreign key to workflow_definitions.
--
--   id            new for every new draft. With version it makes the ETag, so a
--                 draft that was discarded and made again matches no old one.
--   body          json, as workflow_definition_versions.body: the bytes the
--                 author saved. It may be an invalid workflow.
--   base_version  the published version it was made from; 0 = never published.
--   version       set by the API, as updated_at; there is no trigger.
--
-- Sizes are octet_length of the column's text. A CHECK with json_typeof or
-- jsonb_typeof refuses a JSON null, and an empty column passes.
--
-- Rights (db/grants.yaml): nava_app only, in its own tenant. It never updates
-- tenant_id, key, id, created_by or created_at. Not audited
-- (db/audited-tables.yaml): a draft changes nothing that runs.
--
-- No index beyond the key: every read is by key, or lists one tenant's drafts.
--
-- Locks: SHARE ROW EXCLUSIVE on tenants and principals for the foreign keys,
-- for a catalogue change: their writes wait, reads go on.
--
-- Down refuses while a draft exists, because it is work nobody can get back.

-- +goose Up

SET LOCAL lock_timeout = '5s';

CREATE TABLE workflow_drafts (
    tenant_id     uuid        NOT NULL,
    key           text        NOT NULL,
    id            uuid        NOT NULL,
    body          json        NOT NULL,
    layout        json,
    name          text,
    labels        jsonb       NOT NULL DEFAULT '{}',
    result_labels jsonb       NOT NULL DEFAULT '{}',
    base_version  integer     NOT NULL,
    version       bigint      NOT NULL DEFAULT 1,
    created_by    uuid        NOT NULL,
    updated_by    uuid        NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT workflow_drafts_pkey PRIMARY KEY (tenant_id, key),
    CONSTRAINT workflow_drafts_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id),
    CONSTRAINT workflow_drafts_created_by_fkey FOREIGN KEY (tenant_id, created_by)
        REFERENCES principals (tenant_id, id),
    CONSTRAINT workflow_drafts_updated_by_fkey FOREIGN KEY (tenant_id, updated_by)
        REFERENCES principals (tenant_id, id),
    CONSTRAINT workflow_drafts_key_check CHECK (key ~ '^[a-z][a-z0-9_]{1,40}$'),
    CONSTRAINT workflow_drafts_body_check
        CHECK (json_typeof(body) = 'object' AND octet_length(body::text) <= 1048576),
    CONSTRAINT workflow_drafts_layout_check
        CHECK (json_typeof(layout) = 'object' AND octet_length(layout::text) <= 262144),
    CONSTRAINT workflow_drafts_name_check CHECK (char_length(name) BETWEEN 1 AND 200),
    CONSTRAINT workflow_drafts_labels_check
        CHECK (jsonb_typeof(labels) = 'object' AND octet_length(labels::text) <= 65536),
    CONSTRAINT workflow_drafts_result_labels_check
        CHECK (jsonb_typeof(result_labels) = 'object' AND octet_length(result_labels::text) <= 65536),
    CONSTRAINT workflow_drafts_base_version_check CHECK (base_version >= 0),
    CONSTRAINT workflow_drafts_version_check CHECK (version >= 1)
);
ALTER TABLE workflow_drafts ENABLE ROW LEVEL SECURITY;
ALTER TABLE workflow_drafts FORCE ROW LEVEL SECURITY;

CREATE POLICY workflow_drafts_select ON workflow_drafts FOR SELECT TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY workflow_drafts_insert ON workflow_drafts FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY workflow_drafts_update ON workflow_drafts FOR UPDATE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY workflow_drafts_delete ON workflow_drafts FOR DELETE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

-- +goose Down

SET LOCAL lock_timeout = '5s';

-- FORCE hides every row from the owner. This takes ACCESS EXCLUSIVE, so no
-- draft is saved between the check and the DROP.
ALTER TABLE workflow_drafts NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM workflow_drafts) THEN
        RAISE EXCEPTION 'workflow_drafts has drafts: dropping the table would lose unpublished work'
            USING ERRCODE = 'object_in_use',
                  HINT = 'Publish or discard every draft first, or fix forward with a new migration.';
    END IF;
END
$$;
-- +goose StatementEnd

DROP TABLE workflow_drafts;
