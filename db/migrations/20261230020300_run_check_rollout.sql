-- TICK-1946 (ADR-024 D7): the first hourly check of tenants that already have
-- workflows.
--
-- Every run.check books the tenant's next one, and publishing a workflow or
-- switching one on books the first (runcheck.EnsureChain). A tenant that
-- published before this release and does neither would have no check, and its
-- dead runs would look open for ever. This migration books one check, due now,
-- for every tenant with a workflow definition.
--
-- It writes no other data and reads only tenants and workflow_definitions: one
-- small insert per such tenant. The row is EnqueueRunCheck's
-- (internal/outbox/runcheck.go) for a delay of 0 and an interval of one hour:
-- dedupe_key run.check:<start of the hour in Unix seconds>, target_key
-- run.check:<own id>, causation its own id at depth 0, payload {}. A second
-- run in the same hour inserts nothing; in another hour it inserts a second
-- check, and the two chains become one at their next booking.
--
-- Tenant scoping: per tenant it sets app.tenant_id transaction-locally and
-- names the tenant in every predicate. The nava_migrator policies it needs
-- (FORCE RLS applies to the owner) exist only inside this transaction, and the
-- closing check fails the migration if one is left (R26.3).

-- +goose Up

SET LOCAL lock_timeout = '5s';

-- RFC 9562 UUIDv7 for the outbox ids, as 20261127110400 builds them.
-- +goose StatementBegin
CREATE FUNCTION run_check_rollout_uuidv7() RETURNS uuid
    LANGUAGE plpgsql VOLATILE SECURITY INVOKER SET search_path = pg_catalog AS $$
DECLARE
    b bytea := uuid_send(gen_random_uuid());
BEGIN
    b := overlay(b PLACING substring(int8send(floor(extract(epoch FROM clock_timestamp()) * 1000)::bigint) FROM 3)
                 FROM 1 FOR 6);
    b := set_byte(b, 6, (get_byte(b, 6) & 15) | 112); -- version 7
    RETURN encode(b, 'hex')::uuid;
END
$$;
-- +goose StatementEnd

CREATE POLICY rcr_tenants ON tenants FOR SELECT TO nava_migrator
    USING (true);
CREATE POLICY rcr_definitions ON workflow_definitions FOR SELECT TO nava_migrator
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
-- ON CONFLICT reads the conflicting row.
CREATE POLICY rcr_outbox_select ON outbox FOR SELECT TO nava_migrator
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
           AND kind = 'run.check');
CREATE POLICY rcr_outbox_insert ON outbox FOR INSERT TO nava_migrator
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
                AND kind = 'run.check');

-- +goose StatementBegin
DO $$
DECLARE
    tid uuid;
    oid uuid;
    n bigint;
    booked bigint := 0;
BEGIN
    FOR tid IN SELECT id FROM tenants ORDER BY id LOOP
        PERFORM set_config('app.tenant_id', tid::text, true);
        IF NOT EXISTS (SELECT 1 FROM workflow_definitions WHERE tenant_id = tid) THEN
            CONTINUE;
        END IF;
        oid := run_check_rollout_uuidv7();
        INSERT INTO outbox (id, tenant_id, kind, kind_version, dedupe_key, target_key, target_seq,
                            causation_id, causation_depth, payload)
        VALUES (oid, tid, 'run.check', 1,
                'run.check:' || (floor(extract(epoch FROM now()) / 3600) * 3600)::bigint,
                'run.check:' || oid::text, 0, oid, 0, '{}')
        ON CONFLICT ON CONSTRAINT outbox_dedupe_key DO NOTHING;
        GET DIAGNOSTICS n = ROW_COUNT;
        booked := booked + n;
    END LOOP;
    PERFORM set_config('app.tenant_id', '', true);
    RAISE NOTICE 'run_check_rollout booked=%', booked;
END
$$;
-- +goose StatementEnd

DROP POLICY rcr_outbox_insert ON outbox;
DROP POLICY rcr_outbox_select ON outbox;
DROP POLICY rcr_definitions ON workflow_definitions;
DROP POLICY rcr_tenants ON tenants;
DROP FUNCTION run_check_rollout_uuidv7();

-- R26.3: no nava_migrator policy outlives the migration.
-- +goose StatementBegin
DO $$
DECLARE
    left_over text;
BEGIN
    SELECT string_agg(format('%s.%I', polrelid::regclass, polname), ', ') INTO left_over
    FROM pg_policy WHERE 'nava_migrator'::regrole = ANY (polroles);
    IF left_over IS NOT NULL THEN
        RAISE EXCEPTION 'run_check rollout: nava_migrator policies left over: %', left_over;
    END IF;
END
$$;
-- +goose StatementEnd

-- +goose Down

-- The booked checks are data, not schema: nothing to undo.
SELECT 1;
