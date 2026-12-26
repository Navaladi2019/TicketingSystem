-- The open-run index without step_id: a position update can stay HOT.
CREATE INDEX workflow_ref_open ON workflow_ref (tenant_id, definition_id, outbox_id) WHERE closed_at IS NULL;
