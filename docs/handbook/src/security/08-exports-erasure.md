---
title: "8. Audit export and erasure"
section: security
status: delivered
sources: [docs/security/audit-erasure-export-isolation.md, internal/server/audit_erasure_isolation_integration_test.go, internal/server/audit_export.go, internal/server/audit_export_fieldmask_integration_test.go, internal/audit, docs/api/audit-export-v1.md, docs/adr/ADR-004-audit-log.md, docs/adr/ADR-004-A1-diff-read-role.md, docs/security/accepted-risks.md]
evidence: [docs/security/audit-erasure-export-isolation.md]
adrs: [ADR-004, ADR-004-A1, ADR-004-E1, ADR-004-E10, ADR-015, ADR-019-A3, ADR-012-E6, ADR-012]
invariants: [I1, I3]
stories: [S13, S16, S31, S59, S80, S37]
operations: [exportAuditEntries]
tables: [audit_log, audit_chain_head, agent_turn, agent_action, ai_suggestion, agent_run_key, agent_payload]
packages: [internal/audit, internal/server]
tests: [TestCIA4EraseNeverCrossesTenants, TestCIA4NoTenantContextReachesNothing, TestCIA4ExportAndStubsNeverCrossTenants, TestCIA4ExportLeaseIsPerTenant, TestCIA4ReseedReadsOnlyItsOwnHead, TestCIA5ExportBytesCarryNoCanary, TestCIA7AppAndWorkerCannotErase, TestCIA7SecondEraseIsRejected, TestCIA7ErasureCannotReadDiff, TestCIA7NulledDiffWithoutEraseEntryIsTampered, TestCIA7EraseVerifiesPendingThenPass, TestNoBinaryLinksTheEraseHelper, TestP510bErasureCannotReadDiff, TestReseedGateIsTenantScoped, TestExportAppliesTheCallersFieldMasks, TestExportMaskedEntriesCarryTheMarkerAndNoSalt, TestExportWithMaskedFieldsStillVerifies, TestOverlappingExportsKeepTheirOwnMasks, TestExportFailsClosedWhenAMaskReadFails, TestExportGateComesBeforeTheMaskRead, TestMaskRedactsEveryActionRun, TestOnlyDecisionsReadsRawActionRuns, TestTICK1348PurgeOnlyEndedRunsPastRetention, TestTICK1348PurgeKeepsTheRows, TestTICK1348PurgeLateWrites]
---

## Boundary

Tenant B, holding a valid token or a database login bound to tenant B, must
not export, erase, hide or learn the existence of tenant A's audit entries.
Only the `nava_erasure` role can erase, it cannot read what it erases, and
every erasure must be visible to the offline verifier. Inside one tenant, an
export must not show a value that the caller's access policy masks.

## Enforcement point

Lowest layer first (ADR-004 R11, R17, R19 to R24, ADR-004-A1):

- **`audit_log` RLS** on every read and every erase transition.
- **Column grants.** Only `nava_erasure` may update the erase columns;
  `nava_app` and `nava_worker` get 42501. `nava_erasure`'s `SELECT` grant
  leaves out `diff` and `diff_salt`, and only `nava_audit_reader` may read them.
- **R11 `BEFORE UPDATE` trigger.** An entry can be erased once; a second
  erase is rejected.
- **Export, lease and reseed predicates.** The export page read, the export
  lease and the reseed gate each filter on the caller's tenant, under RLS.
  The lease is a per-tenant row, so one tenant's export never blocks
  another's.
- **Write-time and read-time secret checks.** Secret values are refused at
  write (R6) and masked at read (R7), so they never reach export bytes.
- **Read-time field masks (TICK-1127, S31).** The export applies the caller's
  field masks as the audit list does, in JSON Lines and CSV, sealed and
  unsealed, and masks `org_unit_id` when the requester is masked. In a masked
  entry the value reads `{"redacted":"mask"}`, `diff_redacted` is true and
  there is no `diff_salt`; the chain still verifies, but that diff's own hash
  cannot be checked from the file. Masks are read after the permission gate and
  before the lease: a failed read is a 500 with no file bytes, no lease and no
  `audit/export` entry. Each request has its own copy of the exporter. Before
  TICK-1127 the export applied no field mask (`TODO-S10-01` in
  `docs/delivery/todo.md`), so a file downloaded earlier can hold values that
  were masked for its reader.
- **`diff_nul_escaped` in the export format (ADR-004-E10).** The format id
  stays v1. In JSON Lines the envelope member is emitted only when true; an
  absent member means false, and `false`, `null` or any other value is
  `malformed_line`. In CSV it is a column right after `diff_truncated`
  (38 columns): an empty cell means the member is omitted, `true` means true,
  and anything else is `malformed_line`. A file with the pre-E10 37-column
  header still verifies, every row reading false; a 38-column row under that
  header is `malformed_line` (`TestCSVPreE10FixturesVerify`,
  `TestCSVPreE10HeaderRefusesE10Row`, `TestDiffNULEscapedExported`,
  `TestDiffNULEscapedEncodings`). The normative text is
  [audit-export-v1.md](../../../api/audit-export-v1.md) §3 note 6 and §5.
- **The erase helper is test-only.** No `cmd/*` binary links
  `internal/audit/erasetest`.
- **Offline verifier, step 7.** A diff nulled without a sealed erase entry
  verifies `tampered`; an unsealed erase verifies `pending` (see
  [audit chain](10-audit-chain.md)).

```mermaid
sequenceDiagram
    autonumber
    participant B as Tenant B (valid token / nava_erasure in B)
    participant API as nava-core (nava_app, reader pool)
    participant PG as PostgreSQL (RLS, grants, R11 trigger)
    B->>PG: erase A's entry ids with app.tenant_id = B
    PG-->>B: 0 rows (audit_log RLS), no erase entry written
    B->>PG: nava_app / nava_worker run the erase transition
    PG-->>B: 42501 (column grant)
    B->>API: GET /api/v1/audit/entries:export (filter on A's record id)
    API->>PG: page read WHERE tenant_id = B, under RLS
    API-->>B: B's entries only, same shape as for an unknown id
    B->>API: export while A holds its lease
    API-->>B: 200 (the lease is per tenant)
```

## Proving tests

| Guard | Test |
|---|---|
| `audit_log` RLS | `TestCIA4EraseNeverCrossesTenants`, `TestCIA4NoTenantContextReachesNothing` |
| Erase-column grants | `TestCIA7AppAndWorkerCannotErase` |
| R11 trigger | `TestCIA7SecondEraseIsRejected` |
| No `diff` read for `nava_erasure` | `TestCIA7ErasureCannotReadDiff`, `TestP510bErasureCannotReadDiff` |
| Verifier step 7 | `TestCIA7NulledDiffWithoutEraseEntryIsTampered`, `TestCIA7EraseVerifiesPendingThenPass` |
| Export page and stubs | `TestCIA4ExportAndStubsNeverCrossTenants` |
| Export lease | `TestCIA4ExportLeaseIsPerTenant` |
| Reseed gate | `TestCIA4ReseedReadsOnlyItsOwnHead`, `TestReseedGateIsTenantScoped` |
| No secret in export bytes | `TestCIA5ExportBytesCarryNoCanary` |
| Caller's field masks on the export | `TestExportAppliesTheCallersFieldMasks`, `TestExportMaskedEntriesCarryTheMarkerAndNoSalt` (both formats, with a no-mask control) |
| A masked export still verifies | `TestExportWithMaskedFieldsStillVerifies` |
| Overlapping exports keep their own masks | `TestOverlappingExportsKeepTheirOwnMasks` |
| A failed mask read fails closed; the permission gate comes first | `TestExportFailsClosedWhenAMaskReadFails`, `TestExportGateComesBeforeTheMaskRead` |
| Erase helper not shipped | `TestNoBinaryLinksTheEraseHelper` |

The CI-A4 and CI-A5 tests run through the real handler, sealer and offline
verifier in `make test-integration`.

## Fixture that turns it red

Each guard was shown red with only that guard removed; the table with each
mutation and its result is in
[audit-erasure-export-isolation.md](../../../security/audit-erasure-export-isolation.md#guards-and-their-red-runs).
For example, with `audit_log` RLS disabled tenant B erases tenant A's entry,
and with the R11 trigger disabled a second erase moves `erasure_ref`. Each
test pins its own layer: the masker failing closed, or the read-time mask,
is not counted as the guard.

## Set-aside category values (S59)

Built by [S59](../stories/s59.md) (ADR-015 R2). When a ticket changes category, the values of fields the new category lacks are kept in `records.dormant_data`, the [set-aside column](../database/records.md#set-aside-values-dormantdata-s59), until the ticket returns. No API returns or deletes them, yet they may be personal data.

- **Erasure** of a person's data (Epic 30) must clear their values in `dormant_data` as well as in `data`, or a value they asked to have erased survives, set aside, and comes back when the ticket returns to that category.
- **A person's data export** (Epic 30) must include `dormant_data`, marked as set aside.
- **The audit export** is not affected: `dormant_data` is in no entry's diff. The value is in the diff of the entry that last wrote it into `data`, which the audit erasure already covers.
- **A hidden category** redacts the whole diff of an entry that touches it, in the export too ([Audit log](../database/audit.md#a-category-change-in-a-record-entry-s59)).

## Inputs of named actions (S80)

An `action_run` entry holds what someone filled in when they ran a [named action](../workflows/named-actions.md).

- **The export never shows it.** The whole `diff` is `{"redacted":"diff"}` without a salt, for every caller (`TestMaskRedactsEveryActionRun`). The chain still verifies, but that diff's own hash can't be checked from the file.
- **One route reads the inputs,** `GET …/decisions`. `TestOnlyDecisionsReadsRawActionRuns` fails when any other code does.
- **Erasure** of a person's data (Epic 30) must include `action_run` entries, not only `record`. Both have the record's id as subject.

## AI texts (S37)

What an AI agent reads, says and proposes can hold personal data. [S37](../stories/s37.md) (PR #1634) built where it is stored and how it goes; no agent runs before S38.

- **It goes by itself.** After the customer's retention, 30 days by default, [the purge](../system/nava-purge.md#the-ais-texts-and-keys-s37) removes the texts, then the run's key (`TestTICK1348PurgeOnlyEndedRunsPastRetention`). The time counts from the end of the run, so a run that stays open keeps its texts.
- **What stays gives no text away.** The hashes are made with the run's key. Without it, nobody can test a guessed text against them ([ADR-012-E6](../adr/adr-012-e6.md)).
- **A late text is refused in `agent_payload`** once the key is gone. A late turn, tool call or suggestion is still stored, and the next pass empties its text (`TestTICK1348PurgeLateWrites` checks this for a turn).
- **The audit export has none of these tables.** Once an agent changes a record (from S38), the values it wrote are in the record and its audit entry, like anyone's change. This purge doesn't remove them.
- **Erasure** of a person's data (Epic 30) must also cover texts whose retention isn't over: `agent_payload`, `agent_turn.content`, `agent_action.target` and `ai_suggestion.payload`.
- **A backup made before the purge** still holds the text and its key (AR-TICK-1348-03).

## Accepted risks

<!-- gen:accepted-risks ids=AR-TICK-409-06,AR-TICK-549-01,AR-TICK-1457-02,AR-TICK-1348-03 -->

## Related

- [Audit chain](10-audit-chain.md), where an erasure must stay visible.
- [Audit tables](../database/audit.md).
