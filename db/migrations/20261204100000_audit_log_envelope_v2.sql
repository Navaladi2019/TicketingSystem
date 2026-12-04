-- TICK-817 (ADR-007 D5, amends ADR-004 R1; PLAN-008 P8-12, contract C5):
-- envelope v2. Two columns hold the v2 envelope members:
--   envelope_version  1 for every row written before this change (v1, the
--                     23-member envelope, its bytes unchanged); 2 for every
--                     row audit.Append writes from now on.
--   via_client_id     the embedding client (host app, the verified token's
--                     azp) the change came through, read by audit.Append
--                     from embedding.FromContext (C1); NULL for a
--                     first-party request, and always NULL in v1.
-- The sealer hashes both into envelope_sha256 for a v2 row (internal/audit/
-- chain); the export and the offline verifier accept chains mixing v1 and v2.
--
-- Online: a constant DEFAULT makes ADD COLUMN metadata-only on the parent and
-- every partition (PostgreSQL 11+ fast default), no rewrite or scan; every
-- existing row reads envelope_version 1, via_client_id NULL, which is exactly
-- the v1 envelope it was sealed as. lock_timeout fails the migration rather
-- than queue the audit writers behind it.
--
-- audit_log_envelope_v2_check refuses a row the sealer could not hash: a
-- version other than 1 or 2, a client id on a v1 row (the downgrade C5
-- forbids), or an empty client id (present text is never empty, export spec
-- section 2 note 5). Every existing row satisfies it; it is added NOT VALID
-- here (catalogue only) and validated by the next migration under SHARE
-- UPDATE EXCLUSIVE, which blocks neither reads nor audit writes.
--
-- R11: the guard's envelope comparison gains both columns, so neither the seal
-- nor the erase transition can change them. Grants (db/grants.yaml,
-- internal/db/audited): INSERT for every R10 writer, SELECT wherever
-- diff_nul_escaped is readable.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log
    ADD COLUMN envelope_version smallint NOT NULL DEFAULT 1,
    ADD COLUMN via_client_id text;

ALTER TABLE audit_log ADD CONSTRAINT audit_log_envelope_v2_check CHECK (
    envelope_version IN (1, 2)
    AND (via_client_id IS NULL OR (envelope_version = 2 AND via_client_id <> ''))) NOT VALID;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION audit_log_guard_update() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $$
DECLARE
    same_envelope boolean :=
        (NEW.tenant_id, NEW.id, NEW.occurred_at, NEW.txid, NEW.domain, NEW.action, NEW.subject_type, NEW.subject_id,
         NEW.entity_definition_id, NEW.version_before, NEW.version_after, NEW.actor_principal_id, NEW.actor_system,
         NEW.source, NEW.source_ref, NEW.change_set_id, NEW.causation_id, NEW.causation_depth, NEW.request_id,
         NEW.backfilled, NEW.content_sha256, NEW.diff_sha256, NEW.diff_truncated, NEW.diff_nul_escaped,
         NEW.envelope_version, NEW.via_client_id)
        IS NOT DISTINCT FROM
        (OLD.tenant_id, OLD.id, OLD.occurred_at, OLD.txid, OLD.domain, OLD.action, OLD.subject_type, OLD.subject_id,
         OLD.entity_definition_id, OLD.version_before, OLD.version_after, OLD.actor_principal_id, OLD.actor_system,
         OLD.source, OLD.source_ref, OLD.change_set_id, OLD.causation_id, OLD.causation_depth, OLD.request_id,
         OLD.backfilled, OLD.content_sha256, OLD.diff_sha256, OLD.diff_truncated, OLD.diff_nul_escaped,
         OLD.envelope_version, OLD.via_client_id);
BEGIN
    IF current_user = 'nava_worker' AND same_envelope
       AND OLD.sealed_at IS NULL AND OLD.seq IS NULL AND OLD.prev_hash IS NULL AND OLD.entry_hash IS NULL
       AND NEW.sealed_at IS NOT NULL AND NEW.seq IS NOT NULL AND NEW.prev_hash IS NOT NULL AND NEW.entry_hash IS NOT NULL
       AND NEW.diff::text IS NOT DISTINCT FROM OLD.diff::text AND NEW.diff_salt IS NOT DISTINCT FROM OLD.diff_salt
       AND (NEW.erased_at, NEW.erasure_ref) IS NOT DISTINCT FROM (OLD.erased_at, OLD.erasure_ref) THEN
        RETURN NEW; -- seal
    END IF;
    IF current_user = 'nava_erasure' AND same_envelope
       AND OLD.erased_at IS NULL AND OLD.diff IS NOT NULL
       AND NEW.diff IS NULL AND NEW.diff_salt IS NULL AND NEW.erased_at IS NOT NULL AND NEW.erasure_ref IS NOT NULL
       AND (NEW.seq, NEW.prev_hash, NEW.entry_hash, NEW.sealed_at)
           IS NOT DISTINCT FROM (OLD.seq, OLD.prev_hash, OLD.entry_hash, OLD.sealed_at) THEN
        RETURN NEW; -- erase
    END IF;
    RAISE EXCEPTION 'audit_log: update by % is neither the seal nor the erase transition', current_user
        USING ERRCODE = '42501';
END
$$;
-- +goose StatementEnd

-- +goose Down

SET LOCAL lock_timeout = '5s';

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION audit_log_guard_update() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $$
DECLARE
    same_envelope boolean :=
        (NEW.tenant_id, NEW.id, NEW.occurred_at, NEW.txid, NEW.domain, NEW.action, NEW.subject_type, NEW.subject_id,
         NEW.entity_definition_id, NEW.version_before, NEW.version_after, NEW.actor_principal_id, NEW.actor_system,
         NEW.source, NEW.source_ref, NEW.change_set_id, NEW.causation_id, NEW.causation_depth, NEW.request_id,
         NEW.backfilled, NEW.content_sha256, NEW.diff_sha256, NEW.diff_truncated, NEW.diff_nul_escaped)
        IS NOT DISTINCT FROM
        (OLD.tenant_id, OLD.id, OLD.occurred_at, OLD.txid, OLD.domain, OLD.action, OLD.subject_type, OLD.subject_id,
         OLD.entity_definition_id, OLD.version_before, OLD.version_after, OLD.actor_principal_id, OLD.actor_system,
         OLD.source, OLD.source_ref, OLD.change_set_id, OLD.causation_id, OLD.causation_depth, OLD.request_id,
         OLD.backfilled, OLD.content_sha256, OLD.diff_sha256, OLD.diff_truncated, OLD.diff_nul_escaped);
BEGIN
    IF current_user = 'nava_worker' AND same_envelope
       AND OLD.sealed_at IS NULL AND OLD.seq IS NULL AND OLD.prev_hash IS NULL AND OLD.entry_hash IS NULL
       AND NEW.sealed_at IS NOT NULL AND NEW.seq IS NOT NULL AND NEW.prev_hash IS NOT NULL AND NEW.entry_hash IS NOT NULL
       AND NEW.diff::text IS NOT DISTINCT FROM OLD.diff::text AND NEW.diff_salt IS NOT DISTINCT FROM OLD.diff_salt
       AND (NEW.erased_at, NEW.erasure_ref) IS NOT DISTINCT FROM (OLD.erased_at, OLD.erasure_ref) THEN
        RETURN NEW; -- seal
    END IF;
    IF current_user = 'nava_erasure' AND same_envelope
       AND OLD.erased_at IS NULL AND OLD.diff IS NOT NULL
       AND NEW.diff IS NULL AND NEW.diff_salt IS NULL AND NEW.erased_at IS NOT NULL AND NEW.erasure_ref IS NOT NULL
       AND (NEW.seq, NEW.prev_hash, NEW.entry_hash, NEW.sealed_at)
           IS NOT DISTINCT FROM (OLD.seq, OLD.prev_hash, OLD.entry_hash, OLD.sealed_at) THEN
        RETURN NEW; -- erase
    END IF;
    RAISE EXCEPTION 'audit_log: update by % is neither the seal nor the erase transition', current_user
        USING ERRCODE = '42501';
END
$$;
-- +goose StatementEnd

ALTER TABLE audit_log DROP CONSTRAINT audit_log_envelope_v2_check;
ALTER TABLE audit_log DROP COLUMN via_client_id, DROP COLUMN envelope_version;
