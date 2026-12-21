-- SP-2 (TICK-1583): ADR-019 annex section 1 tables, plus the round-robin
-- cursor, date_trigger_fired and the action_run audit vocabulary, on top of
-- the repo's own migrations. Spike only: NOT a migration, never copied into
-- db/migrations as is. Run as nava_migrator (the owner of every table), in
-- one transaction: the annex's migration step 1. The five indexes are step 2
-- (03_indexes.sql), built after the seed.
\set ON_ERROR_STOP on
BEGIN;
SET LOCAL lock_timeout = '5s';

-- Annex 1: record_link_types.
CREATE TABLE record_link_types (
    tenant_id     uuid    NOT NULL REFERENCES tenants (id),
    key           text    NOT NULL,
    single_source boolean NOT NULL,
    single_target boolean NOT NULL,
    CONSTRAINT record_link_types_pkey PRIMARY KEY (tenant_id, key),
    CONSTRAINT record_link_types_flags_key UNIQUE (tenant_id, key, single_source, single_target),
    CONSTRAINT record_link_types_key_check CHECK (key <> 'relates_to')
);
ALTER TABLE record_link_types ENABLE ROW LEVEL SECURITY;
ALTER TABLE record_link_types FORCE ROW LEVEL SECURITY;
CREATE POLICY record_link_types_select ON record_link_types FOR SELECT TO nava_app, nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY record_link_types_insert ON record_link_types FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY record_link_types_update ON record_link_types FOR UPDATE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY record_link_types_delete ON record_link_types FOR DELETE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON record_link_types TO nava_app;
GRANT SELECT ON record_link_types TO nava_worker;

-- Annex 1: record_links_removed (insert-only history of removed links).
CREATE TABLE record_links_removed (
    tenant_id        uuid        NOT NULL,
    id               uuid        NOT NULL,
    source_record_id uuid        NOT NULL,
    target_record_id uuid        NOT NULL,
    removed_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT record_links_removed_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT record_links_removed_source_fkey FOREIGN KEY (tenant_id, source_record_id) REFERENCES records (tenant_id, id),
    CONSTRAINT record_links_removed_target_fkey FOREIGN KEY (tenant_id, target_record_id) REFERENCES records (tenant_id, id)
);
CREATE INDEX record_links_removed_source ON record_links_removed (tenant_id, source_record_id);
CREATE INDEX record_links_removed_target ON record_links_removed (tenant_id, target_record_id);
ALTER TABLE record_links_removed ENABLE ROW LEVEL SECURITY;
ALTER TABLE record_links_removed FORCE ROW LEVEL SECURITY;
CREATE POLICY record_links_removed_select ON record_links_removed FOR SELECT TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY record_links_removed_insert ON record_links_removed FOR INSERT TO nava_app, nava_worker
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
GRANT SELECT, INSERT ON record_links_removed TO nava_app;
GRANT INSERT ON record_links_removed TO nava_worker;

-- Annex 1: the live table gains the flags and the system author.
ALTER TABLE record_links
    ADD COLUMN single_source boolean,
    ADD COLUMN single_target boolean,
    ADD COLUMN created_by_system text,
    ALTER COLUMN created_by DROP NOT NULL,
    DROP CONSTRAINT record_links_link_type_check,
    ADD CONSTRAINT record_links_type_flags_check
        CHECK (num_nulls(single_source, single_target) = CASE WHEN link_type = 'relates_to' THEN 2 ELSE 0 END) NOT VALID,
    ADD CONSTRAINT record_links_created_by_system_check CHECK (created_by_system IN ('workflow')) NOT VALID,
    ADD CONSTRAINT record_links_creator_check CHECK (num_nonnulls(created_by, created_by_system) = 1) NOT VALID,
    ADD CONSTRAINT record_links_type_fkey FOREIGN KEY (tenant_id, link_type, single_source, single_target)
        REFERENCES record_link_types (tenant_id, key, single_source, single_target);
CREATE POLICY record_links_select_worker ON record_links FOR SELECT TO nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY record_links_insert_worker ON record_links FOR INSERT TO nava_worker
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY record_links_delete ON record_links FOR DELETE TO nava_app, nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, DELETE ON record_links TO nava_app, nava_worker;

-- D8/D9: the round-robin cursor, one row per (tenant, rule). Not in the annex;
-- the brief (TICK-1583 step 1.1) adds it. Written by publish (nava_app),
-- advanced by ApplyStep (nava_worker).
CREATE TABLE assignment_cursor (
    tenant_id     uuid   NOT NULL REFERENCES tenants (id),
    rule_key      text   NOT NULL,
    next_position bigint NOT NULL DEFAULT 0 CHECK (next_position >= 0),
    CONSTRAINT assignment_cursor_pkey PRIMARY KEY (tenant_id, rule_key)
);
ALTER TABLE assignment_cursor ENABLE ROW LEVEL SECURITY;
ALTER TABLE assignment_cursor FORCE ROW LEVEL SECURITY;
CREATE POLICY assignment_cursor_select ON assignment_cursor FOR SELECT TO nava_app, nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY assignment_cursor_insert ON assignment_cursor FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY assignment_cursor_update ON assignment_cursor FOR UPDATE TO nava_app, nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE ON assignment_cursor TO nava_app;
GRANT SELECT, UPDATE (next_position) ON assignment_cursor TO nava_worker;

-- Annex 2: the sweep's fired rows and per-definition state.
CREATE TABLE date_trigger_fired (
    tenant_id     uuid        NOT NULL,
    record_id     uuid        NOT NULL,
    definition_id uuid        NOT NULL,
    due_value     date        NOT NULL,
    outcome       text        NOT NULL CHECK (outcome IN ('started', 'skipped', 'refused')),
    created_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT date_trigger_fired_pkey PRIMARY KEY (tenant_id, record_id, definition_id, due_value),
    CONSTRAINT date_trigger_fired_record_fkey FOREIGN KEY (tenant_id, record_id) REFERENCES records (tenant_id, id),
    CONSTRAINT date_trigger_fired_definition_fkey FOREIGN KEY (tenant_id, definition_id) REFERENCES workflow_definitions (tenant_id, id)
);
CREATE TABLE date_sweep_state (
    tenant_id         uuid NOT NULL,
    definition_id     uuid NOT NULL,
    sweep_from        date,
    swept_through     date,
    last_completed_at timestamptz,
    CONSTRAINT date_sweep_state_pkey PRIMARY KEY (tenant_id, definition_id),
    CONSTRAINT date_sweep_state_definition_fkey FOREIGN KEY (tenant_id, definition_id) REFERENCES workflow_definitions (tenant_id, id)
);
DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['date_trigger_fired', 'date_sweep_state'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format($p$CREATE POLICY %1$s_select ON %1$I FOR SELECT TO nava_app, nava_worker
            USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)$p$, t);
        EXECUTE format($p$CREATE POLICY %1$s_insert ON %1$I FOR INSERT TO nava_app, nava_worker
            WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)$p$, t);
    END LOOP;
END $$;
CREATE POLICY date_sweep_state_update ON date_sweep_state FOR UPDATE TO nava_app, nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
GRANT SELECT, INSERT ON date_trigger_fired TO nava_app, nava_worker;
GRANT SELECT, INSERT, UPDATE, DELETE ON date_sweep_state TO nava_app;
GRANT SELECT, UPDATE ON date_sweep_state TO nava_worker;

-- Annex 3: audit_log gains subject type action_run and action run.
ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check,
    ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type = ANY (ARRAY['record', 'cascade_key',
        'entity_definition', 'acl_policy', 'workflow_definition', 'number_format', 'tenant_setting',
        'tenant_limits', 'comment', 'record_link', 'embedding_client', 'audit_export', 'audit_chain',
        'erasure_request', 'action_run']));
ALTER TABLE audit_log DROP CONSTRAINT audit_log_action_check,
    ADD CONSTRAINT audit_log_action_check CHECK (action = ANY (ARRAY['create', 'update', 'publish', 'enable',
        'disable', 'delete', 'promote', 'rollback', 'state_change', 'export', 'erase', 'reseed', 'cascade_cycle',
        'cascade_too_deep', 'number_space_exhausted', 'policy_ref_refused', 'read', 'run']));
COMMIT;
