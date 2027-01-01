-- TICK-1348 (S37 P13-10; ADR-012-E5 E5-1; ADR-012-A3 P9): ai_suggestion, an
-- action that waits for a person's approval.
--
--   * One row per proposal: UNIQUE (tenant_id, run_id, call_no), for insert-or-get.
--     ai_suggestion_one_open lets a run have one open question. An insert names
--     the first key in ON CONFLICT, so that a second open one fails.
--   * expires_at is set by the insert and has no default. No role updates it.
--   * ai_suggestion_app_decide: nava_app accepts or rejects an open suggestion of
--     its tenant, before it expires, in somebody's name, at now(). A second
--     update policy for nava_app would undo that.
--   * ai_suggestion_decide_once refuses a second decision, by the worker's expiry
--     too, and raises row_version with the one there is.
--   * The purge empties payload, which holds the AI's reason and inputs.
--
-- Locks: SHARE ROW EXCLUSIVE on principals for the foreign key: writes of
-- principals wait, reads go on. Down takes ACCESS EXCLUSIVE on it.
--
-- Down refuses while a row exists.

-- +goose Up

SET LOCAL lock_timeout = '5s';

CREATE TABLE ai_suggestion (
    tenant_id   uuid        NOT NULL,
    id          uuid        NOT NULL DEFAULT gen_random_uuid(),
    run_id      uuid        NOT NULL,
    call_no     int         NOT NULL,
    payload     jsonb,
    status      text        NOT NULL DEFAULT 'pending',
    decided_by  uuid,
    decided_at  timestamptz,
    expires_at  timestamptz NOT NULL,
    row_version bigint      NOT NULL DEFAULT 1,
    CONSTRAINT ai_suggestion_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT ai_suggestion_call_key UNIQUE (tenant_id, run_id, call_no),
    CONSTRAINT ai_suggestion_action_fkey FOREIGN KEY (tenant_id, run_id, call_no)
        REFERENCES agent_action (tenant_id, run_id, call_no),
    CONSTRAINT ai_suggestion_decided_by_fkey FOREIGN KEY (tenant_id, decided_by) REFERENCES principals (tenant_id, id),
    CONSTRAINT ai_suggestion_status_check CHECK (status IN ('pending', 'accepted', 'rejected', 'timed_out')),
    CONSTRAINT ai_suggestion_decided_check CHECK (CASE status
        WHEN 'pending'   THEN decided_by IS NULL AND decided_at IS NULL
        WHEN 'timed_out' THEN decided_by IS NULL
        ELSE decided_by IS NOT NULL AND decided_at IS NOT NULL END)
);
CREATE UNIQUE INDEX ai_suggestion_one_open ON ai_suggestion (tenant_id, run_id) WHERE status = 'pending';
CREATE INDEX ai_suggestion_purge_payload ON ai_suggestion (tenant_id, run_id) WHERE payload IS NOT NULL;
ALTER TABLE ai_suggestion ENABLE ROW LEVEL SECURITY;
ALTER TABLE ai_suggestion FORCE ROW LEVEL SECURITY;
CREATE POLICY ai_suggestion_select ON ai_suggestion FOR SELECT TO nava_app, nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
-- Open only: the worker can't write a decision in a person's name.
CREATE POLICY ai_suggestion_insert ON ai_suggestion FOR INSERT TO nava_worker
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND status = 'pending');
CREATE POLICY ai_suggestion_update ON ai_suggestion FOR UPDATE TO nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY ai_suggestion_app_decide ON ai_suggestion FOR UPDATE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND status = 'pending' AND expires_at > now())
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
        AND status IN ('accepted', 'rejected') AND decided_by IS NOT NULL AND decided_at = now());
CREATE POLICY ai_suggestion_purge_select ON ai_suggestion FOR SELECT TO nava_purge
    USING (EXISTS (SELECT 1 FROM agent_run r WHERE r.tenant_id = ai_suggestion.tenant_id AND r.id = ai_suggestion.run_id));
CREATE POLICY ai_suggestion_purge ON ai_suggestion FOR UPDATE TO nava_purge
    USING (payload IS NOT NULL
        AND EXISTS (SELECT 1 FROM agent_run r WHERE r.tenant_id = ai_suggestion.tenant_id AND r.id = ai_suggestion.run_id))
    WITH CHECK (payload IS NULL);

-- +goose StatementBegin
CREATE FUNCTION ai_suggestion_decide_once() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $$
BEGIN
    IF OLD.status <> 'pending' THEN
        RAISE EXCEPTION 'ai_suggestion %: already %, a decision is final (ADR-012-A3 P9)', OLD.id, OLD.status
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    NEW.row_version := OLD.row_version + 1;
    RETURN NEW;
END
$$;
-- +goose StatementEnd

CREATE TRIGGER ai_suggestion_decide_once BEFORE UPDATE ON ai_suggestion
    FOR EACH ROW
    WHEN ((OLD.status, OLD.decided_by, OLD.decided_at) IS DISTINCT FROM (NEW.status, NEW.decided_by, NEW.decided_at))
    EXECUTE FUNCTION ai_suggestion_decide_once();

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE ai_suggestion NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM ai_suggestion) THEN
        RAISE EXCEPTION 'ai_suggestion has rows: decisions are never dropped'
            USING ERRCODE = 'object_in_use', HINT = 'Fix forward with a new migration.';
    END IF;
END
$$;
-- +goose StatementEnd

DROP TABLE ai_suggestion;
DROP FUNCTION ai_suggestion_decide_once();
