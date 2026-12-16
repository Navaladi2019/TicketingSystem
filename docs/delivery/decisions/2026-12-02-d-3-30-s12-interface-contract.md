## 2026-12-02: D-3-30 to D-3-33, S12 contract: work notes are the ACL op `internal`; comments and links never change the record

**Decided by:** Technical Lead, when grooming S12 (TICK-338, tasks TICK-902 to TICK-908, 2026-11-15). Folded in here by TICK-908. The full contract is in the TICK-338 description.

**Numbering:** the S12 contract was written as D-3-22 to D-3-25. Those numbers were already taken in PLAN-003 (uniqueness, determinism lint, golang-zod, retired histories), and D-3-26 to D-3-29 are used by earlier entries in this log. In PLAN-003 the S12 decisions are **D-3-30 to D-3-33**. Code comments, the kit and the review notes keep the contract's numbers; read "S12 D-3-22" as D-3-30, and so on.

**Decision:**
- **D-3-30 (S12 D-3-22) Work-note visibility is the ACL op `internal`.** A rule whose `ops` contains `internal` lets its subject read and add work notes on the records it matches. No rule grants it, nobody sees work notes (fail closed). The default incident ACL grants it to `default-admins` and `default-service-desk`, never to a requester rule. Tenants onboarded before S12 have no `internal` grant until an admin republishes the ACL; this is stated in the handbook, not migrated.
- **D-3-31 (S12 D-3-23) Who may do what.** Public comment: `read` on the record. Work note: `internal`. Link: `write` on the source and `read` on the target. Listing comments: `read`; work notes only with `internal`. Listing links: `read`; a link whose other end the caller cannot read is left out (no count, no id).
- **D-3-32 (S12 D-3-24) Comments and links do not change the record.** No version bump, no `If-Match`, no `record.changed` event. Each is one audit entry: `domain=record`, `action=create`, `source=user`, new subject types `comment` and `record_link`.
- **D-3-33 (S12 D-3-25) Cut:** no edit or delete of comments, no unlink *(amended by [ADR-019](../../adr/ADR-019-tenant-ontology.md) D3: actions may remove links, and workflows may write and remove them)*, no workflow-written comments, no attachments, no comment events for workflows.

**Amendments during delivery:**
- 2026-12-01 (TICK-902, PR #1021): `record_links` also gets `record_links_source (tenant_id, source_record_id)`. The `LEAST`/`GREATEST` pair index cannot serve a lookup by source.
- TICK-905 implemented `ListLinks` as one `source = $1 OR target = $1` query (a BitmapOr over both indexes), not the `UNION ALL` written on TICK-338 on 2026-12-01. Same indexes, same result; accepted at the TICK-908 review (Postgres & Data Modeling Specialist).
- 2026-12-02 (TICK-905, PR #1024): body errors on the comment and link POSTs are `422 record_invalid`, not `422 validation_failed` (the 400 for a request that breaks the API contract).

**Dissent:** none recorded. The kit notes that a requester may link from their own `new` ticket (it holds `write` there); that is by D-3-31.

**Deferred:** everything in D-3-33. Trigger: the first story that needs any of them (Epic 05 follow-up). The `EXPLAIN (ANALYZE, BUFFERS)` evidence for the two tables at realistic row counts (`docs/data/comments-links.md`) is owed and waits for a CPU slot; it is tuning, not an acceptance gate.
