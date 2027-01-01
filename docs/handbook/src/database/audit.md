---
title: "Audit log and seal chain"
section: database
status: delivered
tables: [audit_log, audit_log_default, audit_chain_head, platform_audit_log]
adrs: [ADR-004, ADR-004-A1, ADR-004-E1, ADR-004-E9, ADR-004-E10, ADR-001-A6, ADR-006-A3, ADR-015, ADR-012-A1, ADR-019, ADR-004-A3, ADR-016, ADR-017, ADR-018, ADR-017-E2, ADR-017-E3, ADR-023, ADR-024, ADR-019-A3, ADR-012]
stories: [S18, S21d, S12, S23, S33, S59, S53, S77, S78, S67, S69, S75, S70, S71, S85, S90, S80, S89, S37, S88]
sources: [docs/data/audit-log.md, docs/adr/ADR-004-audit-log.md, internal/audit/entry.go, internal/entitytypes/audit.go, internal/server/records.go, db/migrations/20261115090000_audit_log_action_number_space_exhausted.sql, db/migrations/20261120160100_audit_log_action_policy_ref_refused.sql, internal/authz/policyref.go, db/migrations/20261126150000_audit_log_diff_nul_escaped.sql, db/migrations/20261127100000_audit_log_nul_escaped_gate_drop.sql, db/audited-tables.yaml, db/migrations/20261201120000_audit_log_subject_comment_record_link.sql, internal/audit/subjects/subjects.go, internal/audit/read/read.go, db/migrations/20261203233500_audit_log_subject_embedding_client.sql, db/migrations/20261203233600_audit_log_subject_embedding_client_validate.sql, db/migrations/20261204100000_audit_log_envelope_v2.sql, db/migrations/20261204100300_audit_log_action_read.sql, db/migrations/20261204120000_platform_audit_log.sql, docs/data/platform-audit-log.md, internal/audit/platform/platform.go, internal/onboard/store.go, db/migrations/20261205120000_tenant_platform_audit_commit_checks.sql, db/migrations/20261214103000_access_change_request.sql, db/migrations/20261214160000_two_person_guard.sql, db/migrations/20261217100000_access_two_person_operator.sql, internal/authz/twoperson.go, internal/audit/platform/detail.go, docs/data/access-change-request.md, internal/audit/platform/tenantentries.go, internal/server/operator_tenant_state.go, internal/onboard/abandonstore.go, internal/externalaccess/putsettings.go, internal/externalaccess/customers.go, internal/externalaccess/invitations.go, internal/externalaccess/people.go, internal/portaladdress/portaladdress.go, db/migrations/20261225100000_external_connection.sql, db/migrations/20261228150000_secret_store_audit_check.sql, internal/adapter/catalog/store.go, internal/secret/store.go, internal/workflowdefs/state.go, internal/workflowdefs/workflowdefs.go, docs/data/entity-actions.md, internal/audit/read/actionruns.go, internal/server/workflowruns.go, internal/ai/settings/store.go, internal/ai/settings/tenant.go, db/migrations/20261231010000_ai_audit_checks.sql]
tests: [TestListTenantAuditBadInput, TestTICK817EnvelopeV2Columns, TestTick815ReadAction, TestTick1266PA3AppendOnly, TestTick1266PA4RegistryCommitCheck, TestTick1267PA6PlatformEntriesNeverReachTenants, TestTick1270PA4TenantCommitChecks, TestTick1270PA7OnboardingWritesOneEntryPerChangingStep, TestAuditEntryCoversTheWholeVersion, TestAlteringAStoredVersionBreaksItsAuditHash, TestTICK1455OnboardingEntryHashRecomputes, TestDecisionWithoutItsEntryDoesNotCommit, TestApproveChangeRequestPublishesTheStoredPolicy, TestTick1420SettingChangesAreAudited, TestTick1420ActivationEntryIsNotTheOverride, TestTick1422OperatorOverride, TestSetTenantStateSuspendAndReactivate, TestListTenantAudit, TestBeforeStateCoversEveryLegalTransition, TestTenantDetailJSONCarriesReasonAndReference, TestAbandonTenantRepeatWritesNothing, TestTick1522BindingDeleteNeedsEntry, TestOutsideAccessWritesOneEntryEach, TestOutsideAccessChangeFailsWithItsEntry, TestAuditedSettingsHoldNoFreeText, TestTICK1534AuditAtCommit, TestPortalAddressLifeCycle, TestTICK1639AuditAtCommit, TestTICK1644AuditAtCommit, TestMaskRedactsEveryActionRun, TestNoOtherRouteShowsAnActionsInputs, TestActionEntriesDoNotFillARecordsHistory, TestDiffLimitIsMaxOps, TestRecordUpdateOfTooManyValuesIsRefused, TestTICK1958AuditValues, TestStopWorkflowRun, TestAuditFiltersByWorkflowRun, TestRetryWorkflowRun, TestTICK1348AuditAtCommit, TestAIModelVersions, TestAISettingsPut, TestAIReplayWritesOnce, TestTICK1968AuditActionUpDownUp]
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
S18), `policy_ref_refused` (ADR-010 D9, S32), `read` (ADR-007-A1),
`restart` (ADR-019 D11, S77; [below](#date-sweep-restart-s77)), `run`
(S80, [below](#actions-s80)) and `stop`
(S89, [below](#stopping-a-workflow-run-s89)). A `number_space_exhausted` entry records a create refused because its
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

**Subject types `comment` and `record_link` (S12).** On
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

**Envelope v2 (S23, ADR-007 D5, TICK-817).** Two columns record
which host app a change came through. `envelope_version` is 1 for every row
written before S23 (the v1 envelope, its bytes unchanged) and 2 for every row
`audit.Append` writes after it. `via_client_id` is the host app's Keycloak
client id (the verified token's `azp`), read from the client gate's context
(`embedding.FromContext`), never from the request; it is NULL for a
first-party request and always NULL on a v1 row. Both columns have a
constant default, so adding them rewrote no partition
(`20261204100000`). `audit_log_envelope_v2_check` refuses a version other
than 1 or 2, a client id on a v1 row and an empty client id; it was added
`NOT VALID` and validated in the next migration. The sealer hashes both
members into a v2 row's envelope, so the chain covers them (see
[audit chain](../security/10-audit-chain.md#envelope-v2-s23-story-branch)).
The read API does not return `via_client_id` yet; the export does (decision
2026-12-04, TICK-817). `TestTICK817EnvelopeV2Columns` proves the columns.

**The `read` action (S23, TICK-815).** `GET
/api/v1/embedding-clients/{client_id}` is audited: a 200 writes one `config`
/ `read` entry under subject type `embedding_client`, with `version_before`
and `version_after` the row version read. `audit_log_action_check` gained
`read` (`20261204100300`); Down refuses while any `read` row exists.
`TestTick815ReadAction` proves it.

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

## What an entity type version's entry covers

Creating a type and publishing a version each write one `config` entry for the
whole version, not only its schema (ADR-004 R3, TICK-1455). The document is
read from the stored row:

| Member | What it is |
|---|---|
| `schema` | The JSON Schema |
| `fixed_columns` | Which properties live in record columns |
| `states` | The states and the moves allowed between them |
| `layout` | The form layout, `null` when unset |
| `number_format` | The pinned number format, `{id, version, compiled}`, `null` when unset |
| `categories` | S59: the categories as stored. The member is there only when the version has them, so the hash of every version without categories is unchanged |

- **The diff** goes from the previous version's document to this one, so its
  paths start with the member: `/schema/properties/note`, `/layout/pinned`.
- **`content_sha256`** is the SHA-256 of that document's `jsonb::text`, with
  `schema` replaced by `schema_sha256` (hex), so it covers the schema's exact
  bytes. Altering any of these columns in a stored version makes the hash
  differ. This query recomputes it, and shows the entry's beside it:

```sql
SELECT v.version, encode(a.content_sha256, 'hex') AS logged,
       encode(sha256(convert_to(jsonb_build_object(
         'schema_sha256', encode(sha256(convert_to(v.schema::text, 'UTF8')), 'hex'),
         'fixed_columns', v.fixed_columns, 'states', v.states, 'layout', v.layout,
         'number_format', CASE WHEN v.number_format_id IS NOT NULL THEN jsonb_build_object(
           'id', v.number_format_id, 'version', v.number_format_version, 'compiled', v.number_compiled) END
       ) || CASE WHEN v.categories IS NULL THEN '{}'::jsonb
               ELSE jsonb_build_object('categories', v.categories::jsonb) END
       )::text, 'UTF8')), 'hex') AS recomputed
FROM entity_definition_versions v
JOIN audit_log a ON a.tenant_id = v.tenant_id AND a.subject_id = v.definition_id
 AND a.subject_type = 'entity_definition' AND a.version_after = v.version
WHERE v.tenant_id = :'tenant' ORDER BY v.definition_id, v.version;
```

- **Secrets.** The scan of R6 covers every member, so a secret-shaped section
  title is refused with `422 config_secret_in_content` at
  `/definition/layout/sections/0/title`, and nothing is written.
- **Onboarding's entry** has the same hash and no diff: `nava_onboard` cannot
  read the stored version, so it hashes what it inserts.
- **Older entries stay as they are**, because the log is sealed. One whose
  `content_sha256` equals the version's `schema_sha256` proves the schema only,
  and its diff paths start at the schema (`/properties/note`).

## A category change in a record entry (S59)

Built by [S59](../stories/s59.md) ([ADR-015](../adr/adr-015.md) D5, D7; TICK-1463, TICK-1464).

**What the diff shows.** When a ticket changes category, the server also moves category fields in the same write: it [sets aside](records.md#set-aside-values-dormantdata-s59) the fields the new category lacks and brings back the ones it set aside before. The record's `update` entry is one diff of `data`, before to after. So **a change at the selector (`/category`) in a ticket entry's diff means the server also moved category fields**: the `remove` and `add` ops of category fields in that entry may be the server's, not the user's. The entry does not say which values the server moved and which the user sent; it carries no marker and names no field for the move.

- **`dormant_data` is not in the diff.** It is audited (`records.audited_columns` in `db/audited-tables.yaml`, and the commit check's `UPDATE OF` list), so a write to it without an entry fails at commit, but it is not a payload column: the entry's `content_sha256` and diff cover `data` only. A set-aside value can be found in the history entry that last wrote it into `data`.
- **The API says so.** The `diff` description of an audit entry in `api/paths/audit.yaml` notes that the server's set-aside moves can appear in it.

**Hidden category: the whole diff is redacted (amends ADR-004 R7).** For a reader who may not read a type's selector, an entry whose diff has any op with a `path` or `from` at or under the selector or any category field, or on the whole document, has its whole diff redacted: `{"redacted":"diff"}`, `diff_redacted` true, no salt. Redacting only the category-field ops would still hint at the category through their number. This applies to the audit list and the audit export (`read.FieldMasks.Whole`, `read.TouchesFields`; `ACL.ReadMasks` returns a `Category` list per type). See [Field masks](../system/core-masks.md#hidden-category-s59). Proving tests: `TestMaskRedactsAWholeDiffTouchingAHiddenCategory`, `TestHiddenCategoryRedactsWholeAuditDiffs`, `TestCategoryChangeAudit`.

## Access change requests (S53)

Story [S53](../stories/s53.md), [ADR-012-A1](../adr/adr-012-a1.md) A1-8
(TICK-1419, TICK-1420). Migration `20261214103000` adds the subject type
**`access_change_request`** (subject id the request id) and attaches the
`audit_commit_check` trigger to the
[`access_change_request` table](acl.md#change-requests-accesschangerequest-s53):
every INSERT, and every change of a decision column, needs an entry about the
request in the same transaction, or **the commit fails**
(`TestDecisionWithoutItsEntryDoesNotCommit`). Every write is therefore audited:

| Event | Entry |
|---|---|
| Filed | `config` / `create`, actor the requester, the request as its diff (kind, rules and masks or setting value, reasons, expiry) |
| Approved, rejected, withdrawn | `config` / `state_change`, actor the decider, the diff of the state |
| An approved `acl` request is published | also one `acl_policy` / `publish` entry, actor the **approver**, with `causation_id` = the request's `create` entry |
| An approved `setting` request is applied | also one `tenant_setting` entry for `access_two_person`, with the same `causation_id` |

The database enforces the request's own entries; the `causation_id` link is
the service's (`authz.ApproveChangeRequest`), checked by
`TestApproveChangeRequestPublishesTheStoredPolicy` and step 3 of the S53 kit.

**The setting.** Every change of `tenants.access_two_person` by `nava_app` needs
a `tenant_setting` entry for the tenant in the same transaction
(`tenants_access_two_person_audit_commit_check`, 23514 at COMMIT); the column is
`mirror_exempt` from the platform `tenants` entry, like `time_zone`. The
operator override by `nava_onboard` instead needs a **platform** entry, below.

## Date sweep restart (S77)

[S77](../stories/s77.md) (ADR-019 D11, TICK-1575, TICK-1578) adds the action
**`restart`** and the subject type **`date_sweep`**, whose subject id is the
tenant's id (a tenant has one chain). Both CHECKs were widened `NOT VALID` in
`20261218140000` and validated in `20261218140100`; they mirror
`audit.Actions()` and `subjects.All()`.

One entry is written per successful `POST /api/v1/workflows/date-sweep:restart`:
domain `config`, action `restart`, actor the tenant admin, and a `diff` with the
old `next_at` and the new run's outbox id. Its id is the answer's `restart_id`.
A refused restart (409 `date_sweep_alive` or `date_sweep_absent`) writes
nothing. The three date-sweep tables themselves are exempt from the audit log
([Workflow state](workflow-state.md#date-triggers-s77)).

## Publishing a date trigger (S78)

The `workflow_definition` entry of a `date.due` version carries one more operation in its `diff`: `{"op": "add", "path": "/include_already_due", "value": true}` (or `false`). The choice is a query parameter, not part of the stored body, so this entry is where to look when someone asks why old dates fired. It is the value sent: on a republish with the same `field` and `offset` it had no effect. A trial run writes no entry.

## Switching a workflow off or on (S90)

`putWorkflowDefinitionState` writes one `config` entry on the `workflow_definition`: `disable` or `enable`, with `/enabled` in its `diff`. Its content hash is that of the current version. Asking for the state the workflow already has writes nothing. Saving, checking or discarding a draft writes no entry; publishing one writes the usual entry: `create` for version 1, `publish` after that ([Workflow state](workflow-state.md#drafts-on-and-off-and-retries-s90)).

## Platform audit log

**S23; ADR-004-A3 (accepted on `main`, TICK-1260), TICK-1266,
TICK-1267.** A write that belongs to no tenant, such as the operator
registering a host app in `embedding_client_registry`, cannot go in a
tenant's chain. It goes in `platform_audit_log`, a global table with no
`tenant_id` and no foreign key to `tenants`, so an entry outlives an
offboarded tenant. Design note:
[`docs/data/platform-audit-log.md`](../../../data/platform-audit-log.md).

- **Only `nava_onboard`** reads and writes it, under ENABLE + FORCE RLS with
  exactly two policies, both on the A.3 allow-list. A role granted access by
  mistake still reads 0 rows (`TestTick1266PA2GrantedByMistakeReadsNothing`).
- **Append-only for every role, the owner and superusers included.** A row
  trigger pins `occurred_at = now()` and `txid = pg_current_xact_id()`; a
  statement trigger refuses UPDATE, DELETE and TRUNCATE with `42501`
  (`TestTick1266PA3AppendOnly`). The catalogue gate pins both triggers enabled.
- **Commit check.** `platform_audit_commit_check` is attached to every table
  under `platform:` in `db/audited-tables.yaml`: `embedding_client_registry`
  (S23) and, on the S33 story branch, the five tenant lifecycle tables (see
  below). A checked write commits only with an entry of the same transaction
  for the same subject and key, else `23514 platform_audit_missing`
  (`TestTick1266PA4RegistryCommitCheck`, `TestTick1270PA4TenantCommitChecks`).
  One entry covers every checked row of that subject in the transaction.
- **One writer.** `platform.AppendPlatform` (`internal/audit/platform`) with a
  sealed actor (`operator:<sub>` or `onboarding`) and a sealed detail type;
  the navalint analyzer `platformaudit` keeps the table name out of tenant
  code. A platform entry never reaches a tenant's export or read API
  (`TestTick1267PA6PlatformEntriesNeverReachTenants`).
- **Indexes.** The primary key and `platform_audit_log_commit_key (txid,
  subject_type, subject_key, action)`, which serves the commit check. About
  10^4 rows a year: no partitioning.

### Onboarding entries (S33 story branch)

**S33, ADR-004-A3 Task B (A3-11, A3-14, A3-15), TICK-1270.** Migration
`20261205120000` moves `tenants`, `tenant_identity_binding`,
`tenant_email_domain`, `tenant_admin_group` and `tenant_auditor_group` from
`exempt:` to `platform:`. Each onboarding step in `internal/onboard`
(`store.go`) writes one entry, subject `tenant`, key = the tenant id, actor
the system constant `onboarding`, source `onboarding`, in the step's own transaction:

| Step | Checked write | Entry | Detail (`TenantDetail`) |
|---|---|---|---|
| `Begin` | `tenants` INSERT, its `tenant_email_domain` rows | `create` | state `provisioning`, email domains |
| `Bind` | `tenant_identity_binding` INSERT | `update` | issuer, org id, IdP aliases |
| `recordGroup` admins, auditors; the P5-23 auditor reconcile | pointer INSERT | `update` | `admin_group_id` or `auditor_group_id` |
| `Activate` | `tenants.state` `provisioning` -> `active` | `state_change` | the new state |

- **Rows-changed rule (A3-14).** A step writes its entry only when its
  guarded statement changed a row: the pointer insert reads
  `RowsAffected()` after `ON CONFLICT DO NOTHING`, `Activate` only when
  `WHERE state = 'provisioning'` matched. A replay, or the reconcile on a tenant that already
  has its pointer, writes nothing and needs nothing, since no trigger fires
  (`TestTick1270PA7OnboardingWritesOneEntryPerChangingStep`).
  `tenants` has two triggers, INSERT and `UPDATE OF state WHEN (OLD.state IS
  DISTINCT FROM NEW.state)`. Since S63, `SET state = state` is refused with
  `42501` (`TestTick1270PA4TenantCommitChecks`,
  [Tenancy](tenancy.md#states-and-suspension-s63)).
- **No email address in an entry.** `TenantDetail` has no field for one.
- **Mirror-exempt writes** commit with no entry (`mirror_exempt` in the
  manifest, A3-11): `nava_groupsync` DELETE on the two pointer tables,
  directly or through `REFERENCES groups ON DELETE CASCADE`, because Keycloak
  is the source and keeps its admin events (R-A3-6); and `nava_app` UPDATE of
  `tenants.time_zone`, which is audited as `tenant_setting` in the tenant's
  own `audit_log`. `pending_invite` stays exempt.
- **No backfill (R-A3-4).** Lifecycle history starts at this migration.
  Tenants onboarded before it have no entries; `tenants.created_at` and
  `state` remain.
- **Fixtures.** Every test fixture that writes the five tables goes through
  one `platformtest` helper, and a guard test refuses a fixture that writes
  them directly (TICK-1269). An operator who re-records a group pointer by
  hand writes the entry in the same transaction
  (`docs/operator/onboarding.md`).

### Suspend and reactivate entries (S67)

[S67](../stories/s67.md), [ADR-016](../adr/adr-016.md) D10 (TICK-1495). Each
change writes one entry in the same transaction: subject `tenant`, key the
tenant id, action `state_change`, actor `operator:<sub>`. A refused request and
a retry write nothing. No migration was needed: `detail` is JSON.

| New `TenantDetail` member | What it holds |
|---|---|
| `reason_code` | One of the fixed reasons, such as `nonpayment` |
| `reference` | An optional ticket id, up to 64 of `[A-Za-z0-9._/-]`, checked for secret shapes |

**Reading them.** `listTenantAudit` (`GET
/api/v1/operator/tenants/{tenant}/audit`) returns every entry of one tenant,
onboarding's included, newest first.

- **The filter is in the query.** `nava_onboard` may read the whole log, so
  `platform.ListTenantEntries` always filters on subject type and key. A cursor
  from another tenant's history is `400 invalid_cursor` (`TestListTenantAuditBadInput`).
- **`before_state` is worked out,** because the entry stores only new values.
  Suspended means it was `active`. Active means it was `suspended` if there is
  a reason code, else `provisioning`. `abandoned` (S75) means it
  was `provisioning` (`TestBeforeStateCoversEveryLegalTransition`).
- **No index serves this read yet.** It is deferred until the route's p95
  passes 500 ms or the table passes 100,000 rows
  ([decision](../../../delivery/decisions/2026-12-21-s67-history-index-deferred.md)).

### Cancel entries (S75)

[S75](../stories/s75.md), [ADR-018](../adr/adr-018.md) D8 (TICK-1525, story
branch). A cancel of a failed setup writes its entries as the operator
(`operator:<sub>`), subject `tenant`, each in the transaction it records:

| Transaction | Entry | Detail |
|---|---|---|
| The tenant becomes `abandoned` and its binding is deleted | `state_change` | the new state, `reason_code`, `reference` |
| A repeat finds a binding a late setup left, and deletes it | `update` | `idp_aliases` removed, without its value |
| The email domains are freed | `update` | `freed_email_domains` |

- **An entry holds only what changed.** The two `update` entries do not name the
  state, because it is `abandoned` before and after.
- **A repeat that changes nothing writes nothing** (`TestAbandonTenantRepeatWritesNothing`).
- **The binding's delete is checked too.** The commit check on
  `tenant_identity_binding` also fires on DELETE (amends A3-11), for every
  role, superusers included (`TestTick1522BindingDeleteNeedsEntry`).
- **What was deleted in Keycloak is not in this log.** `nava-onboard` logs the
  counts, without email addresses.

### The two-person override (S53)

`nava-onboard two-person-off` (TICK-1422, ADR-012-A1 A1-12 and OQ1) turns
`tenants.access_two_person` off for a tenant with one admin. It writes one
platform entry: subject `tenant`, key the tenant id, action **`update`**, actor
`operator:<sub>`, and a `TenantDetail` with `access_two_person: false` and the
operator's `reason` (checked for secret shapes like the rest of the detail).
The deferred trigger `tenants_access_two_person_operator_audit_check` refuses
the commit (23514) without it; an activation's `state_change` entry does not
count (`TestTick1420ActivationEntryIsNotTheOverride`). It runs for
`nava_onboard` only. It is not a `platform_audit_commit_check`, which would
make the column one only `nava_onboard` may write (A3-10 rule (i)).

### Outside-access settings (S69)

[S69](../stories/s69.md) adds the subject type `external_access_settings`
(TICK-1512): one `config` entry per change of a tenant's
[outside-access settings](identity.md#outside-users-s69), with the tenant id as
subject and the row's version. The commit check refuses a change without it.
Since S70 administrators write them by API.

### Outside-access entries (S70)

[S70](../stories/s70.md) (TICK-1537, [ADR-017-E2](../adr/adr-017-e2.md) E2-2). Each
change by an administrator writes one entry in the same transaction; a repeat
that changes nothing writes none (`TestOutsideAccessWritesOneEntryEach`). Since S72
staff who replace or cancel a guest's code, and a customer who claims a ticket,
write one too; it names the person who did it.

| Subject type | Written when | It holds |
|---|---|---|
| `external_access_settings` | the settings change | the settings before and after. A free text shows only as `(set)` or `(changed)` |
| `external_customer` | a company or its domains change | name, on or off, domains. For a removed domain also the domains and how many people went back to `pending` |
| `external_invitation` | someone is invited, or an invitation is withdrawn | company, expiry, used, withdrawn. No email address |
| `external_connection` (S71) | the operator adds or changes a [company connection](identity.md#company-sign-in-tables-s71) | the connection before and after, with issuer and client id. For the secret, only that its name changed |
| `external_user` | a person is approved, disabled or enabled; a guest's code is replaced or cancelled, or their ticket claimed ([S72](../stories/s72.md)) | the state or the switch; for a code `guest_code` `replaced` or `revoked`; for a claim `state` `retired`. No name, address, code or hash |

- **Inviting someone who waits for approval approves them,** so it writes two entries.
- **Support addresses** are the operator's: an `update` entry in the
  [platform audit log](#platform-audit-log), subject `tenant`.
- **Who checks.** The database refuses a change of the settings, a company, a
  domain, an address or a connection without its entry (`TestTICK1534AuditAtCommit`,
  `TestTICK1639AuditAtCommit`). For
  invitations and people only tests do (AR-TICK-1517-01).
- **Sign-ins are not here.** `nava-portal` logs each one with the tenant, the
  person's id, the method and the result, never an address.

## Connectors and secrets (S85)

[S85](../stories/s85.md) (TICK-1664, TICK-1665, TICK-1667) adds two subject types.
Both are `config` entries, written in the same transaction as the change. The
database refuses the commit without them (`TestTICK1664AuditAtCommit`).

| Subject type | Actions | It holds |
|---|---|---|
| `tenant_adapter` | `enable` or `disable` when that changes, otherwise `update`; `create` when the platform stores the default for a first use | On or off, the version and the configuration, before and after |
| `tenant_secret` | `create`, `update`, `delete` | The kind and the version. Never the value or a key |

- **Every accepted change of a connector writes one,** also when nothing differs. A repeat with the same `Idempotency-Key` writes none.
- **A key rotation writes none.** `tenant_secret_key` is exempt: a wrap is another lock on the same value. The operator's command log is the record.

## Actions (S80)

[S80](../stories/s80.md) (TICK-1644, TICK-1645, TICK-1647) adds two subject types for [named actions](../workflows/named-actions.md):

| Subject type | Action | Written when | Subject |
|---|---|---|---|
| `entity_actions` (`config`) | `publish` | An action document is published. A trial run writes none | The record type |
| `action_run` (`record`) | `run` | An action ran, in the same transaction as the record's own entry for the changed fields. A refused run writes none | The record |

**Who sees the inputs.** An `action_run` entry holds the inputs, and an input can fill a field that some readers can't see. So the audit list and the export show its `diff` as `{"redacted":"diff"}`, without a salt, to everyone, administrators included (`TestMaskRedactsEveryActionRun`). The record's history leaves these entries out (`TestActionEntriesDoNotFillARecordsHistory`). Only [`GET …/decisions`](../workflows/named-actions.md#who-sees-the-inputs) shows inputs, for each reader separately (`TestNoOtherRouteShowsAnActionsInputs`).

If an `action_run` entry is too long to store whole, only inputs are left out, and `decisions` says so with `inputs_truncated`.

**Erasing a person's data must include `action_run` entries,** not only `record`: they hold values someone typed in. Their subject id is the record's.

**The console's audit log screen doesn't offer these two types in its filter yet.** `GET /api/v1/audit/entries?subject_type=action_run` works.

## Stopping a workflow run (S89)

When a tenant admin stops a run, [S89](../stories/s89.md) (PR #1606) writes one entry, in the same transaction as the stop (`TestStopWorkflowRun`).

| Part | Value |
|---|---|
| Domain, action | `record`, `stop` |
| Subject type, subject id | `workflow_run`, the run's id |
| Type of record | `entity_definition_id` |
| Actor | the person |
| `diff` | only the ticket's id (`record_id`) |

- **It names neither the workflow nor the step.** The audit list isn't filtered by who may see a run, so an auditor could otherwise learn which workflow a hidden run belongs to. They still see that a run on this ticket was stopped, by whom and when.
- **No entry** for a refused stop, or for a run that the [hourly check](../workflows/run-check.md) closed.
- **To list the stops:** `GET /api/v1/audit/entries?subject_type=workflow_run`. The export takes the same filter (PR #1623, `TestAuditFiltersByWorkflowRun`), and so does the console's audit log since [S88](../stories/s88.md) (PR #1633).
- **Migrations:** `20261230030000` and `20261230030100`. Going back is refused while an entry uses one of the two new values (`TestTICK1958AuditValues`).

## AI models and settings (S37)

[S37](../stories/s37.md) (PRs #1634 and #1643) adds three subject types. All are `config` entries, written in the same transaction as the change. The database refuses the commit without them (`TestTICK1348AuditAtCommit`).

| Subject type | Actions | It holds |
|---|---|---|
| `tenant_ai_settings` | `enable` or `disable` when AI is switched, otherwise `update` | On or off, the allowed region and the retention days, before and after. The subject is the tenant |
| `ai_model_config` | `create`, `update` | The job, the address and the provider's model name, or the installation model's name; the region and the prices, before and after |
| `agent_version` | none yet: no route writes one | |

- **Every accepted change writes one,** also when nothing differs. A repeat with the same `Idempotency-Key` writes none (`TestAIReplayWritesOnce`).
- **The six tables of an agent's run are exempt.** They change no record; an action that does is audited when it runs. `db/audited-tables.yaml` gives each reason.

## Retrying a workflow run (S88)

When a tenant admin retries a failed run, [S88](../stories/s88.md) (PR #1636) writes one entry, in the same transaction as the new run (`TestRetryWorkflowRun`). It is like that of a stop, with these differences:

| Part | Value |
|---|---|
| Action | `retry` |
| Subject id | the **failed** run's id |
| `diff` | `record_id`, `new_run_id`, and `old_origin_id`: the origin of the failed run's chain, `null` if it is no longer known. The new run begins [a chain of its own](../system/core-cascades.md#a-start-by-retry-s88) |

- **It names neither the workflow nor the step,** for the same reason as a stop. The run is deleted 30 days after it ends, and then nobody can tell which workflow it was (AR-TICK-1563-08).
- **No entry** for a refused retry.
- **Migrations:** `20261231020000` and `20261231020100`. Going back is refused while an entry has this action (`TestTICK1968AuditActionUpDownUp`).

## How large one change may be

One change may have at most 200,000 changed values and a diff of 32 MiB. A larger change is refused with 422 `change_too_large`, and nothing is written (PR #1574, `TestDiffLimitIsMaxOps`, `TestRecordUpdateOfTooManyValuesIsRefused`). The entry itself stores at most 65,536 bytes of the diff: above that it keeps the first whole operations that fit and sets `diff_truncated`. A change at both limits needs up to 291 MiB of memory while it is checked:

<!-- gen:accepted-risks ids=AR-TICK-1645-01 -->

## Diagram

<!-- gen:er area=audit -->

## Tables

<!-- gen:tables area=audit -->
