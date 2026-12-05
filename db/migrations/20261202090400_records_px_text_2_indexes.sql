-- TICK-1216 (S21d T1; ADR-006-A3 A3-1; ADR-006-E3 E3-4 (b), ADR-006-E4
-- E4-1 (b)): slot px_text_2's two partial indexes, both
-- WHERE px_text_2 IS NOT NULL, so a type that promotes nothing into the slot
-- adds no entry to them.
--   records_px_text_2_grp, the page under a row ACL with a group branch:
--     (tenant_id, entity_definition_id, px_text_2, assignment_group_id, px_list_at DESC, id DESC)
--   records_px_text_2_plain, the page with no ACL or none with a group branch (P-2):
--     (tenant_id, entity_definition_id, px_text_2, px_list_at DESC, id DESC)
-- Both lead with tenant_id. Plans and write cost: SP-4 (TICK-1213),
-- docs/adr/ADR-006/spikes/a3-promoted-slots/sp4/.
--
-- Online: CREATE INDEX CONCURRENTLY, in a NO TRANSACTION file. A failed build
-- leaves an INVALID index, which the DO block drops on the re-run
-- (TestNoTransactionMigrationsAreIdempotent); a valid one is kept.

-- +goose NO TRANSACTION
-- +goose Up

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_index WHERE indexrelid = to_regclass('records_px_text_2_grp') AND NOT indisvalid) THEN
        DROP INDEX records_px_text_2_grp;
    END IF;
    IF EXISTS (SELECT 1 FROM pg_index WHERE indexrelid = to_regclass('records_px_text_2_plain') AND NOT indisvalid) THEN
        DROP INDEX records_px_text_2_plain;
    END IF;
END
$$;
-- +goose StatementEnd
CREATE INDEX CONCURRENTLY IF NOT EXISTS records_px_text_2_grp
    ON records (tenant_id, entity_definition_id, px_text_2, assignment_group_id, px_list_at DESC, id DESC)
    WHERE px_text_2 IS NOT NULL;
CREATE INDEX CONCURRENTLY IF NOT EXISTS records_px_text_2_plain
    ON records (tenant_id, entity_definition_id, px_text_2, px_list_at DESC, id DESC)
    WHERE px_text_2 IS NOT NULL;

-- +goose Down

DROP INDEX CONCURRENTLY IF EXISTS records_px_text_2_plain;
DROP INDEX CONCURRENTLY IF EXISTS records_px_text_2_grp;
