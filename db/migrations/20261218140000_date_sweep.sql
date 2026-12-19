-- P19-02 (TICK-1575, ADR-019 D11, annex sections 2 and 4): the three tables
-- behind date triggers, the date.due trigger value, and the audit values of
-- the date-sweep restart route.
--
-- date_sweep_head: one row per tenant, naming the only valid next date.sweep
-- run (next_outbox_id) and when it is due (next_at). Both are NULL while the
-- chain has ended, both set while it runs (date_sweep_head_next_check). No
-- foreign key to outbox: its rows are purged. The first date-trigger publish
-- inserts the row (P19-04); this migration adds none. Never deleted.
--
-- date_sweep_state: one row per (tenant, date-trigger definition). sweep_from
-- NULL means no floor; swept_through NULL means never swept. The worker moves
-- swept_through and last_completed_at only; publishing creates, resets or
-- deletes the row.
--
-- date_trigger_fired: one row per (tenant, record, definition, due date), the
-- once-per-date key. outcome is started, skipped (when was false) or refused
-- (the start would have been a loop). 208 bytes a row with its key (annex 2).
-- due_value is record data: it is erased with the record and never goes into
-- an outbox key or payload.
--
-- Tenant tables: tenant_id leads every key, RLS is ENABLEd and FORCEd, one
-- policy per command with the canonical tenant predicate, and every foreign
-- key is composite with tenant_id, because PostgreSQL runs foreign-key checks
-- as the table owner and so ignores RLS: tenant A cannot write a row naming
-- tenant B's record or definition (CI-10). No ON DELETE rule, as on every
-- other table: whoever erases a record or a definition deletes its rows here
-- first (Epic 30, S64), with the grants and policies it adds then. Every
-- foreign key is inline in its CREATE TABLE (TICK-715 FK guard).
--
-- nava_purge reads date_sweep_head across tenants for the "chain dead" alert,
-- so its one SELECT policy has no tenant predicate, as
-- audit_chain_head_purge_select: it shows only heads more than 10 minutes
-- overdue, and its grant is SELECT on tenant_id and next_at only
-- (db/grants.yaml). The USING text is datesweep.DeadPredicate
-- (internal/datesweep), which the restart route evaluates too; the catalog
-- guard pins its deparsed form, datesweep.DeadPolicyQual.
--
-- No new index (annex 2): every lookup is a primary-key probe, and the sweep
-- reads due records from ADR-006's rfv_ts_value and records_px_ts_1_plain.
-- The fired table's record foreign key is served by its primary key's
-- leading (tenant_id, record_id); its definition foreign key and the state
-- table's are not scanned, because definitions are never deleted (Epic 30
-- adds what its erasure needs).
--
-- Closed vocabularies, each dropped and re-added NOT VALID here (catalogue
-- only, every existing row satisfies the wider list) and validated by the
-- next migration under SHARE UPDATE EXCLUSIVE:
--   * workflow_definition_versions_trigger_on_check gains date.due
--     (def.Triggers);
--   * audit_log_action_check gains restart (audit.Actions);
--   * audit_log_subject_type_check gains date_sweep (subjects.All), the
--     restart route's subject, subject_id the tenant's id.
--
-- Down refuses while any workflow version uses date.due or any audit entry
-- uses restart or date_sweep: the narrower CHECKs would not hold for them,
-- and neither row is ever rewritten. As in 20261204100300, Down lifts FORCE
-- ROW LEVEL SECURITY for the guards and restores it in the same transaction.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE workflow_definition_versions DROP CONSTRAINT workflow_definition_versions_trigger_on_check;
ALTER TABLE workflow_definition_versions ADD CONSTRAINT workflow_definition_versions_trigger_on_check
    CHECK (trigger_on IN ('record.created', 'record.updated', 'date.due')) NOT VALID;

ALTER TABLE audit_log DROP CONSTRAINT audit_log_action_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_action_check CHECK (action IN (
    'create', 'update', 'publish', 'enable', 'disable', 'delete', 'promote', 'rollback',
    'state_change', 'export', 'erase', 'reseed', 'cascade_cycle', 'cascade_too_deep',
    'number_space_exhausted', 'policy_ref_refused', 'read', 'restart')) NOT VALID;

ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type IN (
    'record', 'cascade_key', 'entity_definition', 'acl_policy', 'workflow_definition', 'number_format',
    'tenant_setting', 'tenant_limits', 'comment', 'record_link', 'embedding_client', 'audit_export',
    'audit_chain', 'erasure_request', 'access_change_request', 'date_sweep')) NOT VALID;

CREATE TABLE date_sweep_head (
    tenant_id      uuid        NOT NULL,
    version        bigint      NOT NULL DEFAULT 0,
    next_outbox_id uuid        NULL, -- UUIDv7, the next date.sweep run's outbox row
    next_at        timestamptz NULL,
    CONSTRAINT date_sweep_head_pkey PRIMARY KEY (tenant_id),
    CONSTRAINT date_sweep_head_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id),
    CONSTRAINT date_sweep_head_next_check CHECK ((next_outbox_id IS NULL) = (next_at IS NULL))
);
ALTER TABLE date_sweep_head ENABLE ROW LEVEL SECURITY;
ALTER TABLE date_sweep_head FORCE ROW LEVEL SECURITY;

-- No DELETE policy: a head is never deleted.
CREATE POLICY date_sweep_head_select ON date_sweep_head FOR SELECT TO nava_app, nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY date_sweep_head_insert ON date_sweep_head FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY date_sweep_head_update ON date_sweep_head FOR UPDATE TO nava_app, nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
-- The chain-dead alert (annex 2, Alerts): datesweep.DeadPredicate, every tenant.
CREATE POLICY date_sweep_head_purge_select ON date_sweep_head FOR SELECT TO nava_purge
    USING (next_at < now() - interval '10 minutes');

CREATE TABLE date_sweep_state (
    tenant_id         uuid        NOT NULL,
    definition_id     uuid        NOT NULL,
    sweep_from        date        NULL,
    swept_through     date        NULL,
    last_completed_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT date_sweep_state_pkey PRIMARY KEY (tenant_id, definition_id),
    CONSTRAINT date_sweep_state_definition_fkey FOREIGN KEY (tenant_id, definition_id)
        REFERENCES workflow_definitions (tenant_id, id)
);
ALTER TABLE date_sweep_state ENABLE ROW LEVEL SECURITY;
ALTER TABLE date_sweep_state FORCE ROW LEVEL SECURITY;

CREATE POLICY date_sweep_state_select ON date_sweep_state FOR SELECT TO nava_app, nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY date_sweep_state_insert ON date_sweep_state FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY date_sweep_state_update ON date_sweep_state FOR UPDATE TO nava_app, nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY date_sweep_state_delete ON date_sweep_state FOR DELETE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

CREATE TABLE date_trigger_fired (
    tenant_id     uuid        NOT NULL,
    record_id     uuid        NOT NULL,
    definition_id uuid        NOT NULL,
    due_value     date        NOT NULL,
    outcome       text        NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT date_trigger_fired_pkey PRIMARY KEY (tenant_id, record_id, definition_id, due_value),
    CONSTRAINT date_trigger_fired_record_fkey FOREIGN KEY (tenant_id, record_id)
        REFERENCES records (tenant_id, id),
    CONSTRAINT date_trigger_fired_definition_fkey FOREIGN KEY (tenant_id, definition_id)
        REFERENCES workflow_definitions (tenant_id, id),
    CONSTRAINT date_trigger_fired_outcome_check CHECK (outcome IN ('started', 'skipped', 'refused'))
);
ALTER TABLE date_trigger_fired ENABLE ROW LEVEL SECURITY;
ALTER TABLE date_trigger_fired FORCE ROW LEVEL SECURITY;

-- No UPDATE or DELETE policy: a fired row is never changed, and the record
-- erasure that deletes it brings its own (Epic 30).
CREATE POLICY date_trigger_fired_select ON date_trigger_fired FOR SELECT TO nava_app, nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY date_trigger_fired_insert ON date_trigger_fired FOR INSERT TO nava_app, nava_worker
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE workflow_definition_versions NO FORCE ROW LEVEL SECURITY;
ALTER TABLE audit_log NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM workflow_definition_versions WHERE trigger_on = 'date.due') THEN
        RAISE EXCEPTION 'workflow_definition_versions has date.due rows: the two-trigger CHECK cannot be restored, and published versions are never rewritten'
            USING ERRCODE = 'object_in_use';
    END IF;
    IF EXISTS (SELECT 1 FROM audit_log WHERE action = 'restart' OR subject_type = 'date_sweep') THEN
        RAISE EXCEPTION 'audit_log has restart or date_sweep rows: the older CHECKs cannot be restored, and audit rows are never rewritten'
            USING ERRCODE = 'object_in_use';
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE audit_log FORCE ROW LEVEL SECURITY;
ALTER TABLE workflow_definition_versions FORCE ROW LEVEL SECURITY;

DROP TABLE date_trigger_fired;
DROP TABLE date_sweep_state;
DROP TABLE date_sweep_head;

ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type IN (
    'record', 'cascade_key', 'entity_definition', 'acl_policy', 'workflow_definition', 'number_format',
    'tenant_setting', 'tenant_limits', 'comment', 'record_link', 'embedding_client', 'audit_export',
    'audit_chain', 'erasure_request', 'access_change_request')) NOT VALID;

ALTER TABLE audit_log DROP CONSTRAINT audit_log_action_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_action_check CHECK (action IN (
    'create', 'update', 'publish', 'enable', 'disable', 'delete', 'promote', 'rollback',
    'state_change', 'export', 'erase', 'reseed', 'cascade_cycle', 'cascade_too_deep',
    'number_space_exhausted', 'policy_ref_refused', 'read')) NOT VALID;

ALTER TABLE workflow_definition_versions DROP CONSTRAINT workflow_definition_versions_trigger_on_check;
ALTER TABLE workflow_definition_versions ADD CONSTRAINT workflow_definition_versions_trigger_on_check
    CHECK (trigger_on IN ('record.created', 'record.updated')) NOT VALID;
