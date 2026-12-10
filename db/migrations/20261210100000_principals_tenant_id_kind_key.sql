-- TICK-1451 (S58, ADR-013-A1 A1-2a): a unique key on principals
-- (tenant_id, id, kind), so principal_preferences can reference the kind with
-- a composite foreign key (a person's preference cannot belong to an
-- integration principal).
--
-- Online: CREATE UNIQUE INDEX CONCURRENTLY, alone in a NO TRANSACTION file,
-- then the constraint is attached with USING INDEX (a catalogue change). A
-- failed build leaves an INVALID index, which the first DO block drops on the
-- re-run; the second DO block adds the constraint only when it is missing
-- (TestNoTransactionMigrationsAreIdempotent).

-- +goose NO TRANSACTION
-- +goose Up

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_index WHERE indexrelid = to_regclass('principals_tenant_id_kind_key') AND NOT indisvalid) THEN
        DROP INDEX principals_tenant_id_kind_key;
    END IF;
END
$$;
-- +goose StatementEnd
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS principals_tenant_id_kind_key
    ON principals (tenant_id, id, kind);

-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'principals_tenant_id_kind_key' AND conrelid = 'principals'::regclass) THEN
        ALTER TABLE principals ADD CONSTRAINT principals_tenant_id_kind_key UNIQUE USING INDEX principals_tenant_id_kind_key;
    END IF;
END
$$;
-- +goose StatementEnd

-- +goose Down

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'principals_tenant_id_kind_key' AND conrelid = 'principals'::regclass) THEN
        ALTER TABLE principals DROP CONSTRAINT principals_tenant_id_kind_key;
    END IF;
END
$$;
-- +goose StatementEnd
DROP INDEX CONCURRENTLY IF EXISTS principals_tenant_id_kind_key;
