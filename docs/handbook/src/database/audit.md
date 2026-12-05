---
title: "Audit log and seal chain"
section: database
status: delivered
tables: [audit_log, audit_log_default, audit_chain_head]
adrs: [ADR-004, ADR-004-A1, ADR-004-E1, ADR-004-E9, ADR-004-E10, ADR-001-A6, ADR-006-A3]
stories: [S18, S21d, S12]
sources: [docs/data/audit-log.md, docs/adr/ADR-004-audit-log.md, internal/audit/entry.go, internal/server/records.go, db/migrations/20261115090000_audit_log_action_number_space_exhausted.sql, db/migrations/20261120160100_audit_log_action_policy_ref_refused.sql, internal/authz/policyref.go, db/migrations/20261126150000_audit_log_diff_nul_escaped.sql, db/migrations/20261127100000_audit_log_nul_escaped_gate_drop.sql, db/audited-tables.yaml, db/migrations/20261201120000_audit_log_subject_comment_record_link.sql, internal/audit/subjects/subjects.go, internal/audit/read/read.go]
---

`audit_log` is one append-only log for every audited table (ADR-004). An
audited write must insert its entry in the same transaction, or a deferred
commit-check trigger fails the commit. A sealer (`nava_worker`) then chains
each tenant's entries with `seq`, `prev_hash` and `entry_hash`.
`audit_chain_head` holds each tenant's chain position and its export lease.

**Partitioning.** `audit_log` is `PARTITION BY RANGE (occurred_at)` with one
`DEFAULT` partition, `audit_log_default`. Partition management (new ranges,
detaching old ones) belongs to Epic 30. The key shape is fixed now, so that
later work attaches and detaches partitions instead of rewriting the table.
Because of the partitioning:

- the primary key and the commit-check key include `occurred_at`. `seq` has a
  plain, non-unique index, because a unique key cannot span partitions; the
  verifier reports duplicate or missing `seq` values.
- a `BEFORE INSERT` trigger rejects any `occurred_at` other than `now()`. It
  never rewrites the value: a rewrite could move the row to another partition,
  which PostgreSQL 16 refuses.
- the `DEFAULT` partition has no policy and no grant, so a runtime role
  reaches its rows only through the parent.
- each partition sets `n_distinct = 1` on `occurred_at`, so the planner keeps
  the tenant-led indexes. Epic 30 must set it on every partition it creates.

**Actions.** `action` is a closed list, mirrored by `audit_log_action_check`
and `audit.Actions()` (`internal/audit/entry.go`): `create`, `update`,
`publish`, `enable`, `disable`, `delete`, `promote`, `rollback`,
`state_change`, `export`, `erase`, `reseed`, `cascade_cycle`,
`cascade_too_deep` (ADR-004-E1), `number_space_exhausted` (ADR-004-E9,
S18) and `policy_ref_refused` (ADR-010 D9, S32). A `number_space_exhausted` entry records a create refused because its
number format's scope is full: domain `record`, subject `entity_definition`
(the type), both versions NULL, and a `diff` of one `add` of `/number_space`
with `epoch`, `scope_key`, `width` and `counter`; never the attempted record
data. It is written in a transaction of its own on the API pool, after the
refused create's transaction has ended, never on the allocator pool. The
CHECK was widened `NOT VALID` (`20261115090000`), then validated
(`20261115090100`). S18 also adds the subject types `number_format` and
`tenant_setting`.

A `policy_ref_refused` entry records a workflow `condition` step whose
named-policy test found no policy of that name for the record's entity type
(S32). Domain `config`, subject the entity type's `acl_policy` (the same
subject as the admin's access publishes), `actor_system: workflow`,
`source: workflow`, no `actor_principal_id`. It does not hold the name:
`content_sha256` is the SHA-256 of `<entity_type>/<name>`. It is written in
the worker's tenant transaction of the test, which reads `principals` and
`group_members` through TICK-1025's grants. The CHECK was widened `NOT VALID`
(`20261120160100`), then validated (`20261120160200`).

**Subject types `comment` and `record_link` (S12, story branch).** On
`TICK-338/comments-notes-links`, not yet on `main`, each comment, work note
and record link is one entry: domain `record`, action `create`, `source:
user`, subject (`comment` or `record_link`, the row's id), and the
`entity_definition_id` of the (source) record. The diff holds the object
created: `{record_id, visibility, body}` for a comment,
`{source_record_id, target_record_id, link_type}` for a link. The record's
own `version` does not move and no record `update` entry is written (S12
D-3-24). A new subject type is a platform migration (ADR-004 R2): the CHECK
was widened `NOT VALID` (`20261201120000`), then validated
(`20261201120100`). `audit/subjects` maps the two types to their tables for
the commit check.

**A record's history** (`getRecordHistory`, `read.RecordEntriesWith`) now
also returns the entries of the record's comments and of links where the
record is either end, oldest first, under the same entry cap. The reader's
role cannot read `comments` or `record_links`, so the handler lists, in its
own `nava_app` transaction, the comment ids the caller may see (work notes
only with the op `internal`) and the link ids whose other end the caller may
read, and the reader selects only those. An entry of a hidden work note or of
an unreadable link is never selected, so it is neither shown nor counted.
These entries carry ids and a comment body, never record data, so the
type's secret-field masking does not apply to them. The audit timeline
(`listAuditEntries`) and the audit export are not filtered by the record ACL,
by design: a holder of `audit.read` without the op `internal` still sees
work-note bodies and link ids there. This is within the tenant, not an
isolation gap.

**`diff_nul_escaped` (ADR-004-E10).** A `boolean NOT NULL DEFAULT false`
column beside `diff_truncated`. It is true when the previous schema the
entry's `diff` was built from held a NUL character, which `jsonb` cannot
store, so each NUL was written as the text `\u0000` first (TICK-1121). Rows
written before E10 all read false; the constant default made the column
metadata-only on every partition (`20261126150000`). `audit_log_guard_update`
was recreated with the column in its envelope comparison, so neither the seal
nor the erase transition, and no role, can change it. It is an envelope
member emitted only when true, so the chain covers it (see
[audit chain](../security/10-audit-chain.md)). Until that member was on
`main`, a `BEFORE INSERT` trigger refused a true flag with `23514`; TICK-1170
step 2 dropped it (`20261127100000`). The audit read API returns it on every
entry as `diff_nul_escaped`, always present, boolean.
`TestTICK1170DiffNULEscapedColumn` proves the column, its grants and the
guard.

Only `nava_audit_reader` reads `diff` and `diff_salt` (ADR-004-A1). The
migrator generates the `audit_log` policies from `db/audited-tables.yaml`.

**Derived columns (S21d story branch, TICK-1216).** `db/audited-tables.yaml`
has a third class besides `audited` and `exempt`: `derived`, a list of columns
of an audited table that are derived from another column of the same row and
can be rebuilt from it. A role may `UPDATE` a derived column with no audit
entry: the commit check's `UPDATE OF` list leaves it out, and CI-A3 accepts it
as updatable outside `audited_columns`. Manifest validation refuses a derived
column that is in `audited_columns` (so in the audit diff) or in
`metadata.PayloadColumns()` (so in any entry's content). The only entry is
`records.px_num_1`, `px_num_2`, `px_text_1`, `px_text_2`, `px_ts_1` and
`px_list_at`, the promoted filter slots: the value is already audited in
`data`, and the promote and demote sweeps that rewrite only these columns are
bookkeeping. See [Records](records.md#promoted-filter-slots-s21d-story-branch)
and the [generated list](roles-and-grants.md#audited-and-exempt-tables).

## Diagram

<!-- gen:er area=audit -->

## Tables

<!-- gen:tables area=audit -->
