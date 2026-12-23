---
title: "Comments, work notes and record links"
section: database
status: in-progress
tables: [comments, record_links]
adrs: [ADR-001, ADR-004]
stories: [S12, S69]
sources: [docs/data/comments-links.md, db/migrations/20261201120200_comments_record_links.sql, db/migrations/20261201120000_audit_log_subject_comment_record_link.sql, db/migrations/20261201120100_audit_log_subject_comment_record_link_validate.sql, db/grants.yaml, db/audited-tables.yaml, internal/records/store/comments.go]
tests: [TestTick902Grants, TestTick902TenantIsolation, TestTick902InsertOnly, TestTick902AuditCommitCheck, TestTick902Checks, TestTick902IndexSet, TestTick902SubjectTypes]
---

**On the S12 story branch `TICK-338/comments-notes-links`, not yet on
`main`.** Two tenant tables hold what S12 adds to a record:

- **`comments`**: one row per comment. `visibility` is `public` (everyone
  who reads the record sees it) or `internal` (a **work note**: only a caller
  holding the ACL op `internal` sees or adds one, see [Access control and
  masks](acl.md#the-op-internal-s12)). `body` is 1 to 65,536 characters.
  `author_id` names the principal who wrote it. The API hides it from an
  outside user, except on their own comments
  ([person ids and labels](../system/core-write-pipeline.md#person-ids-and-labels-s69)).
- **`record_links`**: one row per link between two records of the same
  tenant. `link_type` is `relates_to`, the only type so far. The link is
  stored once, from `source_record_id` to `target_record_id`, and shows on
  both records. A self link is refused by a `CHECK`; a second link between
  the same two records with the same type, in either direction, is refused
  by the unique index `record_links_pair`, keyed on the unordered pair.

Both tables are **insert-only** (S12 cut: no edit, no delete, no unlink).
`nava_app` has `SELECT` and `INSERT` and nothing else; no other role has any
grant. RLS is `ENABLE` and `FORCE`, with one policy per command `TO
nava_app`. Every foreign key carries `tenant_id` (PostgreSQL runs FK checks
as the table owner and so ignores RLS), so a comment or a link can never
name another tenant's record or principal.

Neither table changes the record it belongs to. A comment or a link does not
bump `records.version`, needs no `If-Match` and starts no workflow. Each row
is written with exactly one [audit entry](audit.md) in the same transaction,
subject type `comment` or `record_link`. Both tables are under `audited` in
`db/audited-tables.yaml` with `audited_columns: []`, so a row with no audit
entry for its subject fails at `COMMIT` with `23514`. Only
`internal/records/pipeline` and `internal/records/store` write them
(`internal/records/arch_test.go`). How a caller reaches them is on
[core-write-pipeline](../system/core-write-pipeline.md#comments-and-links-s12).

## Access patterns

| Pattern | Index |
|---|---|
| A record's comments, oldest first, keyset paged (`ListComments`) | `comments_record (tenant_id, record_id, created_at, id)` |
| A record's links, both directions, oldest first, capped at MaxLinks (`ListLinks`: `source = $1 OR target = $1`) | `record_links_source`, `record_links_target` (BitmapOr) |
| Refuse a duplicate link in either direction | `record_links_pair (tenant_id, LEAST(source, target), GREATEST(source, target), link_type)`, unique |

`record_links_source` was added at review (TICK-902): the pair index cannot
answer `source_record_id = $1`, because its second key equals the source
only when the source is the smaller id. The index choices follow from the
leading columns of each query. Measured plans at realistic row counts
(10 million comments, 2 million links) are still owed and wait for a CPU
slot; see `docs/data/comments-links.md`.

## Diagram

<!-- gen:er area=comments-links -->

## Tables

<!-- gen:tables area=comments-links -->
