## 2026-12-21: S67 (suspend a tenant, TICK-1488): the index for a tenant's history is deferred
- **Decided by:** the Technical Lead, after the Principal Software Engineer's review of PR #1398 (TICK-1495).
- **What:** `GET /api/v1/operator/tenants/{tenant}/audit` reads `platform_audit_log` by subject and sorts by time. No index serves that order today, so the read scans the table.
- **Decision:** ship without the index `platform_audit_log (subject_type, subject_key, occurred_at DESC, id DESC)`.
- **Why:** the log grows by about 10,000 rows a year, and only operators read it, one tenant at a time.
- **Revisit when:** a history page shows up as slow, or the table passes about 1 million rows. Owner then: the Postgres & Data Modeling Specialist.
- **Dissent:** none.
