-- SP-F2 of ADR-033 (TICK-2021): the three tables of RFC-067 §3. Throwaway, not a
-- migration. Run once by the owner of the platform tables' database, on the
-- migrated schema. Left out because nothing here measures them: the rights and
-- policies of nava_worker and nava_purge.

CREATE UNIQUE INDEX comments_visibility_key ON comments (tenant_id, record_id, id, visibility);

CREATE TABLE file_objects (
    tenant_id            uuid   NOT NULL REFERENCES tenants (id),
    id                   uuid   NOT NULL,
    purpose              text   NOT NULL CHECK (purpose = 'attachment'),
    size_bytes           bigint NOT NULL CHECK (size_bytes BETWEEN 1 AND 26214400),
    outside_principal_id uuid,
    state                text   NOT NULL CHECK (state IN ('reserved', 'stored', 'doomed')),
    expires_at           timestamptz,
    PRIMARY KEY (tenant_id, id)
);
CREATE INDEX file_objects_expires ON file_objects (expires_at) WHERE state <> 'stored';

CREATE TABLE attachment_uploads (
    tenant_id     uuid        NOT NULL,
    id            uuid        NOT NULL,
    object_id     uuid        NOT NULL,
    record_id     uuid        NOT NULL,
    comment_id    uuid,
    visibility    text        NOT NULL CHECK (visibility IN ('public', 'internal')),
    file_name     text        NOT NULL CHECK (octet_length(file_name) BETWEEN 1 AND 255),
    media_type    text        NOT NULL,
    size_bytes    bigint      NOT NULL CHECK (size_bytes BETWEEN 1 AND 26214400),
    created_by    uuid        NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    attempt_until timestamptz,
    expires_at    timestamptz NOT NULL,
    charged_bytes bigint      NOT NULL CHECK (charged_bytes >= size_bytes),
    PRIMARY KEY (tenant_id, id),
    FOREIGN KEY (tenant_id, record_id) REFERENCES records (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES principals (tenant_id, id),
    FOREIGN KEY (tenant_id, record_id, comment_id, visibility) REFERENCES comments (tenant_id, record_id, id, visibility)
);
CREATE INDEX attachment_uploads_created ON attachment_uploads (tenant_id, created_at);
CREATE INDEX attachment_uploads_record ON attachment_uploads (tenant_id, record_id);

CREATE TABLE attachments (
    tenant_id       uuid        NOT NULL,
    id              uuid        NOT NULL,
    object_id       uuid        NOT NULL,
    record_id       uuid        NOT NULL,
    comment_id      uuid,
    visibility      text        NOT NULL CHECK (visibility IN ('public', 'internal')),
    file_name       text,
    media_type      text        NOT NULL,
    size_bytes      bigint      NOT NULL CHECK (size_bytes BETWEEN 1 AND 26214400),
    sha256          bytea       NOT NULL CHECK (octet_length(sha256) = 32),
    block_hashes    bytea       NOT NULL,
    state           text        NOT NULL DEFAULT 'scanning' CHECK (state IN ('scanning', 'ready', 'blocked')),
    block_reason    text,
    scanner_version text,
    scanned_at      timestamptz,
    uploaded_by     uuid        NOT NULL,
    created_at      timestamptz NOT NULL,
    charged_bytes   bigint      NOT NULL,
    deleted_at      timestamptz,
    deleted_by      uuid,
    PRIMARY KEY (tenant_id, id),
    CHECK (octet_length(block_hashes) = 32 * ((size_bytes + 1048575) / 1048576)),
    FOREIGN KEY (tenant_id, record_id) REFERENCES records (tenant_id, id),
    FOREIGN KEY (tenant_id, uploaded_by) REFERENCES principals (tenant_id, id),
    FOREIGN KEY (tenant_id, record_id, comment_id, visibility) REFERENCES comments (tenant_id, record_id, id, visibility)
);
CREATE INDEX attachments_record ON attachments (tenant_id, record_id, created_at, id);
CREATE INDEX attachments_comment ON attachments (tenant_id, comment_id) WHERE comment_id IS NOT NULL;
CREATE INDEX attachments_created ON attachments (tenant_id, created_at);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['file_objects', 'attachment_uploads', 'attachments'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format($p$CREATE POLICY app_select ON %I FOR SELECT TO nava_app USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)$p$, t);
        EXECUTE format($p$CREATE POLICY app_insert ON %I FOR INSERT TO nava_app WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)$p$, t);
        EXECUTE format($p$CREATE POLICY app_update ON %I FOR UPDATE TO nava_app USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
            WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)$p$, t);
    END LOOP;
END $$;
CREATE POLICY app_delete ON attachment_uploads FOR DELETE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

GRANT SELECT, INSERT ON file_objects, attachment_uploads, attachments TO nava_app;
GRANT UPDATE (state, expires_at) ON file_objects TO nava_app;
GRANT UPDATE (object_id, attempt_until, expires_at, charged_bytes) ON attachment_uploads TO nava_app;
GRANT DELETE ON attachment_uploads TO nava_app;
GRANT UPDATE (deleted_at, deleted_by, file_name) ON attachments TO nava_app;

-- As comments: every row needs its audit entry at COMMIT.
CREATE CONSTRAINT TRIGGER attachments_audit_commit_check
    AFTER INSERT OR DELETE ON attachments DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION audit_commit_check('attachment', 'id');

-- The subject type 'attachment', beside whatever main has.
DO $$
DECLARE def text := (SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conrelid = 'audit_log'::regclass AND conname = 'audit_log_subject_type_check');
BEGIN
    ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
    EXECUTE 'ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check '
        || replace(replace(def, 'ARRAY[', 'ARRAY[''attachment''::text, '), ' NOT VALID', '') || ' NOT VALID';
END $$;
