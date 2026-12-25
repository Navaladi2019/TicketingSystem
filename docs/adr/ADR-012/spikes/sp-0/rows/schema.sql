-- Spike-only tables (TICK-1339, SP-0), shaped after RFC-030 section 6. Not a
-- migration: the tests create them in a throwaway database. P13-10 owns the
-- real ones.
CREATE ROLE spike_worker LOGIN PASSWORD 'spike' NOSUPERUSER NOBYPASSRLS;

CREATE TABLE agent_payload (
    tenant_id uuid NOT NULL,
    sha256    bytea NOT NULL,
    encoding  text NOT NULL,
    data      bytea NOT NULL,
    PRIMARY KEY (tenant_id, sha256)
);
CREATE TABLE agent_run (
    tenant_id     uuid NOT NULL,
    id            uuid NOT NULL,
    workflow_id   text NOT NULL,
    ticket        text NOT NULL,
    can_pending   boolean NOT NULL DEFAULT false,
    provider_fail boolean NOT NULL DEFAULT false,
    timeout_ms    integer NOT NULL DEFAULT 0,
    status        text NOT NULL DEFAULT 'running',
    outcome       text NOT NULL DEFAULT '',
    PRIMARY KEY (tenant_id, id),
    UNIQUE (tenant_id, workflow_id)
);
CREATE TABLE ai_suggestion (
    tenant_id uuid NOT NULL,
    run_id    uuid NOT NULL,
    call_id   text NOT NULL,
    confirm_id text NOT NULL,
    tool      text NOT NULL,
    args      text NOT NULL,
    decision  text NOT NULL DEFAULT 'pending',
    PRIMARY KEY (tenant_id, run_id, call_id)
);
CREATE TABLE agent_turn (
    tenant_id uuid NOT NULL,
    run_id    uuid NOT NULL,
    turn_no   integer NOT NULL,
    reply     text NOT NULL,
    PRIMARY KEY (tenant_id, run_id, turn_no)
);
CREATE TABLE tool_result (
    tenant_id uuid NOT NULL,
    run_id    uuid NOT NULL,
    call_id   text NOT NULL,
    result    text NOT NULL,
    PRIMARY KEY (tenant_id, run_id, call_id)
);
-- One row per applied write (CI-3): attempts counts every execution.
CREATE TABLE effect (
    tenant_id uuid NOT NULL,
    key       text NOT NULL,
    tool      text NOT NULL,
    attempts  integer NOT NULL DEFAULT 1,
    PRIMARY KEY (tenant_id, key)
);
-- Every outbound model call, one row each, never deduplicated (CI-2).
CREATE TABLE model_call (
    tenant_id uuid NOT NULL,
    run_id    uuid NOT NULL,
    at        timestamptz NOT NULL DEFAULT clock_timestamp()
);
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['agent_payload','agent_run','ai_suggestion','agent_turn','tool_result','effect','model_call'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY p ON %I TO spike_worker USING (tenant_id = current_setting(''app.tenant_id'')::uuid) WITH CHECK (tenant_id = current_setting(''app.tenant_id'')::uuid)', t);
    EXECUTE format('GRANT SELECT, INSERT, UPDATE ON %I TO spike_worker', t);
  END LOOP;
END $$;
