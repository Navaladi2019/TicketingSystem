-- The open-run index with step_id: every position update writes all indexes.
CREATE INDEX workflow_ref_open ON workflow_ref (tenant_id, definition_id, step_id, outbox_id) WHERE closed_at IS NULL;
