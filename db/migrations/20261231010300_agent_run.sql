-- TICK-1348 (S37 P13-10; ADR-012 D2, D10; ADR-012-E2, E4, E6, A3; ADR-024-E1):
-- an agent's run, what it said and did, its texts and its secret key.
-- docs/data/ai-tables.md has the diagram and the reasons.
--
--   * agent_run: one row per agent run, kept for good. Retry reads a missing row
--     as "no agent was ever created". It starts open and ends at now(), for every
--     role (agent_run_ends_now): the purge adds the retention to closed_at, and a
--     value near the end of the range would overflow and stop it for every
--     tenant. Ended means closed_at is set, and then
--     exit, applied_count and closed_at are final (agent_run_final).
--     definition_version_id and the starters are copies from the parent's
--     workflow_ref row, which goes 30 days after that run closed; NULL is "not
--     recorded". No role updates them. cost_micros NULL is "unknown", for a
--     model without a price (D-13-22), here and in agent_turn.
--   * agent_turn, agent_action: what the agent said and proposed. The purge
--     empties content and target and keeps the rows.
--   * agent_run_key: 32 random bytes per run. Only nava_worker reads them.
--     agent_run_key_open_run is RESTRICTIVE: no key for an ended run.
--   * agent_payload: a text, stored under its HMAC. Its foreign key points to
--     the key, so that once the key is gone no text can be stored.
--
-- The purge policies: agent_run_purge_select shows nava_purge only runs that
-- have ended and whose retention is over, and every other *_purge policy asks
-- for such a run. So a DELETE or UPDATE without WHERE can't touch an open run.
-- The three partial indexes find what is left to empty, so that a batch needn't
-- read all of the turns, actions and suggestions. It may still read all of
-- agent_run (docs/data/ai-tables.md, Known limits).
--
-- Locks: SHARE ROW EXCLUSIVE on records for the foreign key: writes of records
-- wait, reads go on. Down takes ACCESS EXCLUSIVE on it.
--
-- Down refuses while a run exists.

-- +goose Up

SET LOCAL lock_timeout = '5s';

CREATE TABLE agent_run (
    tenant_id             uuid        NOT NULL,
    id                    uuid        NOT NULL,
    run_key               text        NOT NULL,
    workflow_id           text        NOT NULL,
    step_id               uuid        NOT NULL,
    subject_record_id     uuid        NOT NULL,
    agent_key             text        NOT NULL,
    agent_version         int         NOT NULL,
    model_config_id       uuid        NOT NULL,
    model_config_version  int         NOT NULL,
    loop_pin              text,
    status                text        NOT NULL DEFAULT 'starting',
    autonomy              text        NOT NULL,
    exit                  text,
    applied_count         smallint,
    usage                 jsonb       NOT NULL DEFAULT '{}',
    cost_micros           bigint,
    chain_head            bytea,
    definition_version_id uuid,
    starter_version_ids   uuid[],
    starter_step_ids      uuid[],
    created_at            timestamptz NOT NULL DEFAULT now(),
    closed_at             timestamptz,
    CONSTRAINT agent_run_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT agent_run_run_key_key UNIQUE (tenant_id, run_key),
    CONSTRAINT agent_run_record_fkey FOREIGN KEY (tenant_id, subject_record_id) REFERENCES records (tenant_id, id),
    CONSTRAINT agent_run_agent_version_fkey FOREIGN KEY (tenant_id, agent_key, agent_version)
        REFERENCES agent_version (tenant_id, agent_key, version),
    CONSTRAINT agent_run_model_config_fkey FOREIGN KEY (tenant_id, model_config_id, model_config_version)
        REFERENCES ai_model_config (tenant_id, id, version),
    CONSTRAINT agent_run_status_check
        CHECK (status IN ('starting', 'running', 'waiting', 'succeeded', 'failed', 'cancelled')),
    CONSTRAINT agent_run_autonomy_check CHECK (autonomy IN ('suggest', 'apply', 'act')),
    CONSTRAINT agent_run_usage_check CHECK (jsonb_typeof(usage) = 'object'),
    CONSTRAINT agent_run_cost_check CHECK (cost_micros >= 0),
    CONSTRAINT agent_run_chain_head_check CHECK (octet_length(chain_head) = 32),
    CONSTRAINT agent_run_closed CHECK ((closed_at IS NOT NULL) = (status IN ('succeeded', 'failed', 'cancelled'))),
    CONSTRAINT agent_run_exit CHECK (CASE status
        WHEN 'succeeded' THEN exit IS NOT NULL AND exit IN ('next', 'on_rejected', 'on_timeout')
        WHEN 'failed'    THEN exit IS NOT NULL AND exit = 'on_error'
        ELSE exit IS NULL END),
    CONSTRAINT agent_run_applied CHECK ((applied_count IS NULL) = (exit IS NULL)
        AND applied_count >= 0 AND (exit <> 'on_rejected' OR applied_count = 0)),
    -- As workflow_ref_starters_check (20261230020000).
    CONSTRAINT agent_run_starters_check CHECK (
        CASE WHEN starter_version_ids IS NULL OR starter_step_ids IS NULL
             THEN starter_version_ids IS NULL AND starter_step_ids IS NULL
             ELSE cardinality(starter_version_ids) = cardinality(starter_step_ids)
                  AND coalesce(array_ndims(starter_version_ids), 1) = 1
                  AND coalesce(array_ndims(starter_step_ids), 1) = 1
                  AND num_nulls(VARIADIC starter_version_ids) = 0
                  AND num_nulls(VARIADIC starter_step_ids) = 0 END)
);
CREATE INDEX agent_run_open ON agent_run (tenant_id, workflow_id) WHERE closed_at IS NULL;
ALTER TABLE agent_run ENABLE ROW LEVEL SECURITY;
ALTER TABLE agent_run FORCE ROW LEVEL SECURITY;
CREATE POLICY agent_run_select ON agent_run FOR SELECT TO nava_app, nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY agent_run_insert ON agent_run FOR INSERT TO nava_worker
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND status = 'starting');
CREATE POLICY agent_run_update ON agent_run FOR UPDATE TO nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
-- ADR-024-E1 E1-5: the stop. A second update policy for nava_app would undo it.
CREATE POLICY agent_run_app_stop ON agent_run FOR UPDATE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND closed_at IS NULL)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
        AND status = 'cancelled' AND closed_at = now());
CREATE POLICY agent_run_purge_select ON agent_run FOR SELECT TO nava_purge
    USING (closed_at + make_interval(days => COALESCE((SELECT s.turn_text_retention_days
        FROM tenant_ai_settings s WHERE s.tenant_id = agent_run.tenant_id), 30)) <= now());

-- +goose StatementBegin
CREATE FUNCTION agent_run_final() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $$
BEGIN
    RAISE EXCEPTION 'agent_run %: already %, the end of a run is final (ADR-012-A3 P9)', OLD.id, OLD.status
        USING ERRCODE = 'insufficient_privilege';
END
$$;
-- +goose StatementEnd

CREATE TRIGGER agent_run_final BEFORE UPDATE ON agent_run
    FOR EACH ROW
    WHEN (OLD.closed_at IS NOT NULL AND (OLD.status, OLD.exit, OLD.applied_count, OLD.closed_at)
        IS DISTINCT FROM (NEW.status, NEW.exit, NEW.applied_count, NEW.closed_at))
    EXECUTE FUNCTION agent_run_final();

-- +goose StatementBegin
CREATE FUNCTION agent_run_ends_now() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $$
BEGIN
    RAISE EXCEPTION 'agent_run %: a run ends at now(), not at %', OLD.id, NEW.closed_at
        USING ERRCODE = 'insufficient_privilege';
END
$$;
-- +goose StatementEnd

CREATE TRIGGER agent_run_ends_now BEFORE UPDATE ON agent_run
    FOR EACH ROW
    WHEN (OLD.closed_at IS NULL AND NEW.closed_at IS NOT NULL AND NEW.closed_at <> now())
    EXECUTE FUNCTION agent_run_ends_now();

CREATE TABLE agent_turn (
    tenant_id    uuid        NOT NULL,
    run_id       uuid        NOT NULL,
    turn_no      int         NOT NULL,
    role         text        NOT NULL,
    content      jsonb,
    content_hash bytea       NOT NULL,
    prev_hash    bytea       NOT NULL,
    hash         bytea       NOT NULL,
    tokens_in    int         NOT NULL DEFAULT 0,
    tokens_out   int         NOT NULL DEFAULT 0,
    latency_ms   int         NOT NULL DEFAULT 0,
    cost_micros  bigint,
    reported     boolean     NOT NULL DEFAULT false,
    created_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT agent_turn_pkey PRIMARY KEY (tenant_id, run_id, turn_no),
    CONSTRAINT agent_turn_run_fkey FOREIGN KEY (tenant_id, run_id) REFERENCES agent_run (tenant_id, id),
    CONSTRAINT agent_turn_turn_no_check CHECK (turn_no >= 0),
    CONSTRAINT agent_turn_hashes_check
        CHECK (octet_length(content_hash) = 32 AND octet_length(prev_hash) = 32 AND octet_length(hash) = 32),
    -- Below 2^53, the largest integer the hashed JSON holds exactly (E6-3).
    CONSTRAINT agent_turn_numbers_check CHECK (tokens_in >= 0 AND tokens_out >= 0 AND latency_ms >= 0
        AND cost_micros BETWEEN 0 AND 9007199254740991)
);
CREATE INDEX agent_turn_purge_content ON agent_turn (tenant_id, run_id) WHERE content IS NOT NULL;
ALTER TABLE agent_turn ENABLE ROW LEVEL SECURITY;
ALTER TABLE agent_turn FORCE ROW LEVEL SECURITY;
CREATE POLICY agent_turn_select ON agent_turn FOR SELECT TO nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY agent_turn_insert ON agent_turn FOR INSERT TO nava_worker
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY agent_turn_purge_select ON agent_turn FOR SELECT TO nava_purge
    USING (EXISTS (SELECT 1 FROM agent_run r WHERE r.tenant_id = agent_turn.tenant_id AND r.id = agent_turn.run_id));
CREATE POLICY agent_turn_purge ON agent_turn FOR UPDATE TO nava_purge
    USING (content IS NOT NULL
        AND EXISTS (SELECT 1 FROM agent_run r WHERE r.tenant_id = agent_turn.tenant_id AND r.id = agent_turn.run_id))
    WITH CHECK (content IS NULL);

CREATE TABLE agent_action (
    tenant_id       uuid        NOT NULL,
    run_id          uuid        NOT NULL,
    call_no         int         NOT NULL,
    attempt         int         NOT NULL DEFAULT 1,
    input_round     int         NOT NULL DEFAULT 0,
    kind            text        NOT NULL,
    target          jsonb,
    policy          text        NOT NULL,
    gate            text,
    status          text        NOT NULL DEFAULT 'staged',
    idempotency_key text        NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT agent_action_pkey PRIMARY KEY (tenant_id, run_id, call_no),
    CONSTRAINT agent_action_idempotency_key_key UNIQUE (tenant_id, idempotency_key),
    CONSTRAINT agent_action_run_fkey FOREIGN KEY (tenant_id, run_id) REFERENCES agent_run (tenant_id, id),
    CONSTRAINT agent_action_call_no_check CHECK (call_no >= 0),
    CONSTRAINT agent_action_attempt_check CHECK (attempt >= 1),
    CONSTRAINT agent_action_input_round_check CHECK (input_round >= 0),
    CONSTRAINT agent_action_policy_check CHECK (policy IN ('auto', 'auto_above_threshold', 'needs_approval')),
    CONSTRAINT agent_action_status_check CHECK (status IN ('staged', 'applied', 'void'))
);
CREATE INDEX agent_action_purge_target ON agent_action (tenant_id, run_id) WHERE target IS NOT NULL;
ALTER TABLE agent_action ENABLE ROW LEVEL SECURITY;
ALTER TABLE agent_action FORCE ROW LEVEL SECURITY;
CREATE POLICY agent_action_select ON agent_action FOR SELECT TO nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY agent_action_insert ON agent_action FOR INSERT TO nava_worker
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY agent_action_update ON agent_action FOR UPDATE TO nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY agent_action_purge_select ON agent_action FOR SELECT TO nava_purge
    USING (EXISTS (SELECT 1 FROM agent_run r WHERE r.tenant_id = agent_action.tenant_id AND r.id = agent_action.run_id));
CREATE POLICY agent_action_purge ON agent_action FOR UPDATE TO nava_purge
    USING (target IS NOT NULL
        AND EXISTS (SELECT 1 FROM agent_run r WHERE r.tenant_id = agent_action.tenant_id AND r.id = agent_action.run_id))
    WITH CHECK (target IS NULL);

CREATE TABLE agent_run_key (
    tenant_id uuid  NOT NULL,
    run_id    uuid  NOT NULL,
    key       bytea NOT NULL,
    CONSTRAINT agent_run_key_pkey PRIMARY KEY (tenant_id, run_id),
    CONSTRAINT agent_run_key_run_fkey FOREIGN KEY (tenant_id, run_id) REFERENCES agent_run (tenant_id, id),
    CONSTRAINT agent_run_key_key_check CHECK (octet_length(key) = 32)
);
ALTER TABLE agent_run_key ENABLE ROW LEVEL SECURITY;
ALTER TABLE agent_run_key FORCE ROW LEVEL SECURITY;
CREATE POLICY agent_run_key_select ON agent_run_key FOR SELECT TO nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY agent_run_key_insert ON agent_run_key FOR INSERT TO nava_worker
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY agent_run_key_open_run ON agent_run_key AS RESTRICTIVE FOR INSERT TO nava_worker
    WITH CHECK (EXISTS (SELECT 1 FROM agent_run r
        WHERE r.tenant_id = agent_run_key.tenant_id AND r.id = agent_run_key.run_id AND r.closed_at IS NULL));
CREATE POLICY agent_run_key_purge_select ON agent_run_key FOR SELECT TO nava_purge
    USING (EXISTS (SELECT 1 FROM agent_run r WHERE r.tenant_id = agent_run_key.tenant_id AND r.id = agent_run_key.run_id));
CREATE POLICY agent_run_key_purge ON agent_run_key FOR DELETE TO nava_purge
    USING (EXISTS (SELECT 1 FROM agent_run r WHERE r.tenant_id = agent_run_key.tenant_id AND r.id = agent_run_key.run_id));

CREATE TABLE agent_payload (
    tenant_id  uuid        NOT NULL,
    run_id     uuid        NOT NULL,
    mac        bytea       NOT NULL,
    encoding   text        NOT NULL,
    bytes      bytea       NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT agent_payload_pkey PRIMARY KEY (tenant_id, run_id, mac),
    CONSTRAINT agent_payload_key_fkey FOREIGN KEY (tenant_id, run_id) REFERENCES agent_run_key (tenant_id, run_id),
    CONSTRAINT agent_payload_mac_check CHECK (octet_length(mac) = 32)
);
ALTER TABLE agent_payload ENABLE ROW LEVEL SECURITY;
ALTER TABLE agent_payload FORCE ROW LEVEL SECURITY;
CREATE POLICY agent_payload_select ON agent_payload FOR SELECT TO nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY agent_payload_insert ON agent_payload FOR INSERT TO nava_worker
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY agent_payload_purge_select ON agent_payload FOR SELECT TO nava_purge
    USING (EXISTS (SELECT 1 FROM agent_run r WHERE r.tenant_id = agent_payload.tenant_id AND r.id = agent_payload.run_id));
CREATE POLICY agent_payload_purge ON agent_payload FOR DELETE TO nava_purge
    USING (EXISTS (SELECT 1 FROM agent_run r WHERE r.tenant_id = agent_payload.tenant_id AND r.id = agent_payload.run_id));

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE agent_run NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM agent_run) THEN
        RAISE EXCEPTION 'agent_run has rows: without them a retry could start an agent a second time'
            USING ERRCODE = 'object_in_use', HINT = 'Fix forward with a new migration.';
    END IF;
END
$$;
-- +goose StatementEnd

DROP TABLE agent_payload, agent_run_key, agent_action, agent_turn, agent_run;
DROP FUNCTION agent_run_final();
DROP FUNCTION agent_run_ends_now();
