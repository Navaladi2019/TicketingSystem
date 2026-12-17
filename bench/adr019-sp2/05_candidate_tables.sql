-- SP-2 candidate fixes for the two assignment misses. Spike only, run by the
-- `fixes` step as nava_migrator after each restore.
\set ON_ERROR_STOP on
BEGIN;
-- round_robin_claim: a step's position, taken in a short transaction of its
-- own, so a retry reads the same position back.
CREATE TABLE assignment_claim (
    tenant_id       uuid   NOT NULL REFERENCES tenants (id),
    idempotency_key text   NOT NULL,
    position        bigint NOT NULL,
    CONSTRAINT assignment_claim_pkey PRIMARY KEY (tenant_id, idempotency_key)
);
-- least_open_counter: open records per person, kept by every write that
-- changes a record's assignee or its open/closed state.
CREATE TABLE assignee_open_count (
    tenant_id    uuid   NOT NULL REFERENCES tenants (id),
    principal_id uuid   NOT NULL,
    open_count   bigint NOT NULL,
    CONSTRAINT assignee_open_count_pkey PRIMARY KEY (tenant_id, principal_id)
) WITH (fillfactor = 50);
DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['assignment_claim', 'assignee_open_count'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format($p$CREATE POLICY %1$s_worker ON %1$I TO nava_worker
            USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
            WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)$p$, t);
    END LOOP;
END $$;
GRANT SELECT, INSERT ON assignment_claim TO nava_worker;
GRANT SELECT, INSERT, UPDATE ON assignee_open_count TO nava_worker;
COMMIT;
