-- TICK-1461 (S59, ADR-015 D5): records.dormant_data, the values a record set
-- aside when it left a category, keyed by category:
-- {"hardware":{"device_model":"X1"}}. NULL = nothing set aside. The write
-- pipeline alone writes it, on a category change; no API returns it.
--
-- Online:
--   - ADD COLUMN with no default is a catalogue change: no rewrite, every
--     existing row reads NULL.
--   - The audit commit check is replaced with one whose UPDATE OF list adds
--     dormant_data: db/grants.yaml gives nava_app and nava_worker UPDATE on
--     the column, and CI-A3 requires every updatable column to be audited
--     (db/audited-tables.yaml). The drop and the create run in this
--     transaction, so no write runs between them unchecked.
--   - Both lock records for catalogue changes only, a few milliseconds.
--     lock_timeout makes the migration fail and be re-run instead of queueing
--     behind a long record transaction.
--
-- RLS is per row and covers the column.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE records ADD COLUMN dormant_data jsonb;

DROP TRIGGER records_audit_commit_check ON records;
CREATE CONSTRAINT TRIGGER records_audit_commit_check
    AFTER INSERT OR DELETE OR UPDATE OF version, schema_version, state, requester_id, assignee_id,
        assignment_group_id, org_unit_id, updated_at, data, dormant_data, causation_origin_id, causation_depth ON records
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION audit_commit_check('record', 'id');

-- +goose Down

SET LOCAL lock_timeout = '5s';

-- Deletes every set-aside value for good: they are stored nowhere else. The
-- trigger depends on the column, so it goes back first; dropping the column
-- drops its grants with it.
DROP TRIGGER records_audit_commit_check ON records;
CREATE CONSTRAINT TRIGGER records_audit_commit_check
    AFTER INSERT OR DELETE OR UPDATE OF version, schema_version, state, requester_id, assignee_id,
        assignment_group_id, org_unit_id, updated_at, data, causation_origin_id, causation_depth ON records
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION audit_commit_check('record', 'id');
ALTER TABLE records DROP COLUMN dormant_data;
