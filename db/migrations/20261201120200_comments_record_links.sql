-- TICK-902 (S12 P3-50; PLAN-003 "Tables"; the S12 interface contract on
-- TICK-338, D-3-22 to D-3-25): comments and links between records.
--
--   comments      a public comment or an internal work note on one record.
--                 Listed per record, oldest first, with keyset paging:
--                 comments_record (tenant_id, record_id, created_at, id). The
--                 same index backs the records foreign key.
--   record_links  an undirected relates_to link between two records of one
--                 tenant. record_links_pair, a unique index on the unordered
--                 pair, refuses A->B after B->A. A record's links are those
--                 where it is the source or the target: record_links_source
--                 and record_links_target, one probe each, which also back the
--                 two records foreign keys (a record delete probes them
--                 instead of scanning the table). record_links_pair cannot
--                 serve "source = $1": its leading key after tenant_id is
--                 LEAST(source, target), which equals the source only when the
--                 source is the smaller id.
--
-- Both are tenant tables: tenant_id leads every key and index, RLS is ENABLEd
-- and FORCEd, and every foreign key is composite, because PostgreSQL runs
-- foreign-key checks as the table owner and so ignores RLS: tenant A cannot
-- comment on, link to or from, or name as author tenant B's record or
-- principal.
--
-- Insert-only (D-3-25: no edit, no delete, no unlink): nava_app gets SELECT
-- and INSERT (db/grants.yaml), one policy per command; there is no UPDATE or
-- DELETE grant or policy, and no other role has anything. No sequence (I8):
-- ids are UUIDv7 from the pipeline (P3-51).
--
-- Audit (db/audited-tables.yaml, ADR-004 decision 2): every row needs, in its
-- transaction, an audit_log entry whose subject is the row (subject_type
-- comment or record_link, subject_id its id); the constraint triggers below
-- enforce it at COMMIT. Insert-only, so they have no UPDATE event.
--
-- New, empty tables: only the foreign keys take a lock on existing tables
-- (SHARE ROW EXCLUSIVE on records and principals, milliseconds), so plain
-- CREATE INDEX.

-- +goose Up

SET LOCAL lock_timeout = '5s';

CREATE TABLE comments (
    tenant_id  uuid        NOT NULL,
    id         uuid        NOT NULL,
    record_id  uuid        NOT NULL,
    visibility text        NOT NULL,
    body       text        NOT NULL,
    author_id  uuid        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT comments_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT comments_record_fkey FOREIGN KEY (tenant_id, record_id)
        REFERENCES records (tenant_id, id),
    CONSTRAINT comments_author_fkey FOREIGN KEY (tenant_id, author_id)
        REFERENCES principals (tenant_id, id),
    CONSTRAINT comments_visibility_check CHECK (visibility IN ('public', 'internal')),
    CONSTRAINT comments_body_check CHECK (char_length(body) BETWEEN 1 AND 65536)
);
CREATE INDEX comments_record ON comments (tenant_id, record_id, created_at, id);
ALTER TABLE comments ENABLE ROW LEVEL SECURITY;
ALTER TABLE comments FORCE ROW LEVEL SECURITY;

-- No UPDATE or DELETE policy: there is nothing to allow.
CREATE POLICY comments_select ON comments FOR SELECT TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY comments_insert ON comments FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

CREATE CONSTRAINT TRIGGER comments_audit_commit_check
    AFTER INSERT OR DELETE ON comments
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION audit_commit_check('comment', 'id');

CREATE TABLE record_links (
    tenant_id        uuid        NOT NULL,
    id               uuid        NOT NULL,
    source_record_id uuid        NOT NULL,
    target_record_id uuid        NOT NULL,
    link_type        text        NOT NULL,
    created_by       uuid        NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT record_links_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT record_links_source_fkey FOREIGN KEY (tenant_id, source_record_id)
        REFERENCES records (tenant_id, id),
    CONSTRAINT record_links_target_fkey FOREIGN KEY (tenant_id, target_record_id)
        REFERENCES records (tenant_id, id),
    CONSTRAINT record_links_created_by_fkey FOREIGN KEY (tenant_id, created_by)
        REFERENCES principals (tenant_id, id),
    CONSTRAINT record_links_link_type_check CHECK (link_type IN ('relates_to')),
    CONSTRAINT record_links_self_check CHECK (source_record_id <> target_record_id)
);
CREATE UNIQUE INDEX record_links_pair ON record_links
    (tenant_id, LEAST(source_record_id, target_record_id), GREATEST(source_record_id, target_record_id), link_type);
CREATE INDEX record_links_source ON record_links (tenant_id, source_record_id);
CREATE INDEX record_links_target ON record_links (tenant_id, target_record_id);
ALTER TABLE record_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE record_links FORCE ROW LEVEL SECURITY;

-- No UPDATE or DELETE policy: there is nothing to allow.
CREATE POLICY record_links_select ON record_links FOR SELECT TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY record_links_insert ON record_links FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

CREATE CONSTRAINT TRIGGER record_links_audit_commit_check
    AFTER INSERT OR DELETE ON record_links
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION audit_commit_check('record_link', 'id');

-- +goose Down

SET LOCAL lock_timeout = '5s';

-- Drops the tables with their policies, indexes, triggers and grants. Safe
-- only before S12 ships: afterwards it deletes every comment and link.
DROP TABLE record_links;
DROP TABLE comments;
