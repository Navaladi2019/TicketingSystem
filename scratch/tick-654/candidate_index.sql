-- TICK-654 candidate, applied by hand between the "before" and "after" runs
-- ONLY if the share arm breaks the 50 ms budget (see README.md). Not a
-- migration yet: if the numbers justify it, it becomes one (CONCURRENTLY, in
-- its own non-transactional goose file).
--
-- Leads with (tenant_id, principal_kind, principal_id) as the issue asks; the
-- trailing record_id lets the share arm's lookup run index-only (the arm
-- reads only record_id from record_shares).

CREATE INDEX CONCURRENTLY IF NOT EXISTS record_shares_principal_kind
    ON record_shares (tenant_id, principal_kind, principal_id, record_id);

VACUUM (ANALYZE) record_shares;
