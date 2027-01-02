\set ON_ERROR_STOP on
SET maintenance_work_mem = '512MB';
CREATE UNIQUE INDEX approval_request_one_pending ON approval_request (tenant_id, record_id) WHERE state = 'pending';
CREATE INDEX approval_request_record ON approval_request (tenant_id, record_id, id DESC);
CREATE INDEX approval_request_waiting ON approval_request (tenant_id, current_group_id, expires_at, id) WHERE state = 'pending';
CREATE EXTENSION IF NOT EXISTS pg_prewarm;
VACUUM (ANALYZE);
CHECKPOINT;
