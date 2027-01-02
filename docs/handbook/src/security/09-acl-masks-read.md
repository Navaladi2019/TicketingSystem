---
title: "9. ACL and field masks on the read side"
section: security
status: delivered
sources: [console/e2e/canary/README.md, console/e2e/canary/canary.spec.ts, console/e2e/canary/harness.ts, console/e2e/canary/screens.ts, console/e2e/canary/routes.ts, console/e2e/canary/real-stack.ts, internal/tenancy/isolation/console_paths.go, internal/server/capabilities.go, internal/authz/capabilities.go, docs/security/s10-acl-attacks.md, docs/security/s30-composable-access-rules.md, docs/security/s31-org-unit-isolation.md, internal/authz, internal/tenancy/isolation/acl_attack_paths.go, internal/records/pipeline/acl_under_filter_isolation_integration_test.go, internal/tenancy/isolation/s12_attack_paths.go, docs/reviews/tick-906-s12-isolation-attacks.md, docs/security/accepted-risks.md, internal/authz/writefields.go, internal/server/records_write_fields_integration_test.go, docs/adr/ADR-010-A7-write-field-allow-list.md, docs/adr/ADR-012-A1-ai-drafted-access-two-person.md, docs/data/access-change-request.md, internal/authz/twoperson.go, internal/authz/changerequest.go, internal/onboard/twoperson.go, internal/authz/external.go, internal/server/external_gate.go, internal/server/history_outside.go, internal/server/person_labels.go, docs/data/acl-tables.md, internal/ai/runview/level.go, internal/server/records_decisions.go, internal/audit/read/actionruns.go]
evidence: [docs/security/s10-acl-attacks.md, docs/security/s30-composable-access-rules.md, docs/security/s31-org-unit-isolation.md, docs/reviews/tick-906-s12-isolation-attacks.md]
adrs: [ADR-013, ADR-001, ADR-010, ADR-010-A1, ADR-010-A2, ADR-010-A5, ADR-010-E4, ADR-010-A7, ADR-012-A1, ADR-012-E7, ADR-017, ADR-017-E1, ADR-019, ADR-019-A3, ADR-024, ADR-024-E4, ADR-012-A3, ADR-012-E9, ADR-019-E3]
invariants: [I5, I1]
stories: [S31, S10, S30, S12, S46, S47, S48, S49, S76, S60, S61, S53, S55, S69, S70, S80, S89, S88, S39]
tables: [records, record_shares, acl_versions, org_units, org_unit_members, org_unit_closure, entity_record_estimates, tenant_identity_binding, access_change_request, external_access_settings, workflow_ref, workflow_walk_log, agent_run, agent_turn, agent_action]
packages: [internal/authz, internal/tenancy/isolation, internal/workflow/visibility, internal/ai/runview]
tests: [TestRegisteredPaths, TestShapeDropsMaskedFieldsAndNeverMutates, TestCheckMaskFields, TestEveryMaskOnAFieldMustAdmit, TestRowDependentMaskSubjectsNeverMatch, TestExplainNeverListsAFieldTheAdminCannotRead, TestExplainMatchesTheEnforcementOnState, TestExplainAccessNamesTheRuleAndHidesWhatTheAdminCannotRead, TestRequireTenantAdminTxNeverReadsGroupsOrPaths, TestMaskedFieldInFilterIsRefusedBeforeSQL, TestMaskedFieldInSortIsRefusedBeforeSQL, TestMaskedFieldInDefaultSortIsRefusedBeforeSQL, TestListRecordsMaskedSortKeyInCursor, TestListRecordsItemsAreShaped, TestHistoryOfAMaskedOnlyChange, TestPatchIsNoOracleForAMaskedField, TestUnreadableRecordIsTheMissingRecord, TestListRecordsHidesUnreadableFromPageAndTotal, TestUniqueViolationDoesNotIdentifyAnUnreadableRecord, TestNotFoundBodyIsIdenticalAndHasNoInstance, TestListRecordsCrossTenant, TestListRecordsFilterOnAnotherTenantsGroup, TestAuditEntriesMaskFieldsHiddenFromTheReader, TestRecordHistoryNeverShowsTheOrgUnit, TestAuditListMasksOrgUnitWithTheRequester, TestAuditListOrgUnitMaskIsPerTenant, TestAddOrgUnitMasks, TestExportAppliesTheCallersFieldMasks, TestTICK1120NoRoleUpdatesRecordOrgUnit, TestOrgUnitFKRefused, TestPolicyTest_UnderResolvesAsARecordReadDoes, TestPutAccessFormat2ForeignIDsAreForeignID, TestTICK940ForeignIDs, TestS30RefNeverResolvesAcrossTenantsOrVersions, TestS30VoidedPolicyGrantsNothingAnywhere, TestS30Format2DenyTraceHasAFalseStep, TestS30ExplainerStaysInItsTenantUnderFormat2, TestS30AnotherTenantsKeyIsTheUnknownKeyForGetAndPut, TestS30MasksBehaveTheSameUnderEitherFormat, TestS31UnderChecksUnitsAtTheRouteAndGrantsBySubtree, TestRuntimeRolesCannotSkipTheTenantIDTrigger, TestTICK940WorkerCannotPublish, TestRecordNeverGetsAnotherTenantsOrgUnit, TestCreateRefusesOrgUnitInBody, TestTICK947RecordOrgUnitIsTenantScoped, TestUnderSetIgnoresForgedCrossTenantAndTombstonedRows, TestTICK947MembershipConstraints, TestUnderSetBoundInOneTenantGrantsNothingToAnother, TestDirectoryPayloadNeverUntombstonesAnotherTenantsUnit, TestTICK947GroupsyncCannotDeleteOrgUnits, TestPrimaryOrgUnitPathOnlyInAnotherTenantSetsNoPrimary, TestCreateAfterSyncWithForeignPrimaryPathLeavesOrgUnitNull, TestUnderListShapesStayInTheTenant, TestListResponseNamesNoShapeEstimateOrProbe, TestTICK1070EstimatesRegistered, TestTICK1070WorkerReadsBindingTenantOnly, TestListCommentsHidesWorkNotesFromTheRequester, TestHistoryHidesWorkNoteEntriesFromTheRequester, TestAnUnreadableTargetInTheCallersOwnTenantIsTheMissingTarget, TestTick902TenantIsolation, TestRequesterCreateWritesOnlyTheListedFields, TestWriteFieldsSayNothingAboutAnotherRequestersIncident, TestCapabilitiesWritableFollowsTheWriteFields, TestWriteFieldsNeverReachCompileRead, TestAccessVersionsAreInsertedBehindTheGate, TestClassifyIsSound, TestApproveChangeRequestRefusals, TestSharedEmail, TestSharedLink, TestMissingEmailIsNotSeparate, TestIntegrationRequesterIsNotASecondPerson, TestStoredRequestOfAnIntegrationIsNotApproved, TestApproveAndWithdrawRace, TestEvaluateAccessReadsNoRecordAndWritesNothing, TestImpactCountsOnlyTheTransactionsTenant, TestReadsMaskedFieldCoversTheTrace, TestTick1730ApprovalThroughAHostApplicationIsRefused, TestActionCriterionOnAHiddenFieldAlwaysRefuses, TestActionAnswersDoNotDependOnAHiddenValue, TestActionNotFoundIsOneAnswer, TestActionNeedsEveryWriteRight, TestDecisionsHideWhatTheReaderMayNotSee, TestDecisionsNeverCrossTenants, TestWorkflowRunAtAHiddenChoice, TestARunStartedAtAHiddenChoiceIsHidden, TestAHiddenTriggerHidesTheRun, TestAFailureInTheWalkOfAHiddenChoiceLooksLikeOneAfterIt, TestAFailureThatCanBeOfAHiddenStepHasNoCode, TestWhatCannotBeResolvedIsHidden, TestAMaskOutlivesItsField, TestRecordRunsWhoGetsWhat, TestRecordRunsPaging, TestWorkflowRunNotFoundIsOneAnswer, TestStopWorkflowRunRefusals, TestWorkflowRunRefusedChange, TestRetryWorkflowRunRefusals, TestWorkflowBoardWhoGetsWhat, TestARetriedRunShowsNothingToAReaderWithAHiddenChoice, TestWorkflowBoardLimitTellsNothingOfUnseenRuns, TestWorkflowBoardHiddenChoice, TestLevelOf, TestAIRunWithItsOutcomeHidden, TestAIRunOfARetriedRun, TestAIRunNotFoundIsOneAnswer, TestAIRunsOfAWorkflowRun, TestWorkflowRunNamesItsAIRuns, TestDecisionsOfWorkflowsAndAI, TestDecisionsOfAnAIRunStartedFromAnotherType, TestDecisionsOfARetriedRunsAIRun, TestAIRunInFull, TestTurnRead, TestAIRunWithAMaskOfARemovedField]
---

## Boundary

A user of the right tenant whom the record ACL does not admit, or who may not
read a masked field, learns nothing about that record or field through any
read surface: get, list (filter, sort, total, cursor), history, the access
explainer, or an error response. A record they cannot see answers exactly like
a record that does not exist.

## Enforcement point

`internal/authz` is the one authorization layer (ADR-001 I5), evaluated inside
the query and in the caller's tenant transaction:

- **Rows.** `CompileRead` turns the tenant's published policy into the
  `WHERE` of the record query, with the share `EXISTS` matched on `tenant_id`
  and the `(kind, id)` pair. `canRead` maps a hidden record to the
  missing-record 404, before `If-Match`, so there is no 403 or 412 oracle.
- **Fields.** `authz.Shape` drops masked fields from every response body,
  including history `before` and `after` (`changed` is computed after
  shaping). History also drops `org_unit_id` for every reader, because no mask
  can name it. The audit list and the audit export redact masked fields, and
  `org_unit_id` with a masked requester (TICK-1119, TICK-1127).
- **Queries.** `checkPlan` (`authz.CheckQueryFields`) refuses a filter or sort
  on a masked field with a 400 **before any SQL runs**, so neither the result,
  the total nor the timing depends on the hidden value.
- **Explainer.** Requires the tenant admin first, runs in the caller's tenant,
  and lists only masked fields the admin can read.
- **Subjects.** `authz.NotInTenant` refuses another tenant's group or user in a
  policy or mask, with the same 422 as an unknown id (`foreign_id` in a
  format-2 document; the id is not echoed). Since S30 the database repeats
  it: the `acl_versions_tenant_ids` trigger (`SECURITY INVOKER`) refuses a
  row naming another tenant's id, and no runtime role can turn it off.
- **Composed rules (S30).** A `ref` resolves only inside the same document
  and version, never across tenants. A policy the planner cannot use is
  **voided**: it grants nothing on any read surface and the explainer lists
  it under `invalid`. Only `nava_app` may insert an `acl_versions` row
  (ADR-010-A1 A1-3).

How the ACL is compiled and how masks apply are on
[Core: ACL](../system/core-acl.md) and [Core: field masks](../system/core-masks.md).

```mermaid
sequenceDiagram
    participant D as Desk agent (tenant A, not admitted to cost)
    participant API as nava-core
    participant Z as authz
    participant PG as PostgreSQL (nava_app, RLS)
    D->>API: GET /api/v1/records/incident?filter[cost]=600
    API->>Z: checkPlan(filter, sort)
    Z-->>API: cost is masked for this caller
    API-->>D: 400, no page, no total, no SQL run
    D->>API: GET /api/v1/records/incident/{admin-only record}
    API->>PG: CompileRead WHERE (policy, tenant A)
    PG-->>API: no row
    API-->>D: 404, byte-identical to a random id
```

## Proving tests

The S10 attack rows (P3-37) are registered isolation paths under CI-8, run by
`TestRegisteredPaths` through the real handler as `nava_app` via PgBouncer;
each row and its red mutation is in
[s10-acl-attacks.md](../../../security/s10-acl-attacks.md#rows).

| Surface | Test |
|---|---|
| Filter, sort, default sort on a masked field: 400 before SQL | `TestMaskedFieldInFilterIsRefusedBeforeSQL`, `TestMaskedFieldInSortIsRefusedBeforeSQL`, `TestMaskedFieldInDefaultSortIsRefusedBeforeSQL`, `TestCheckMaskFields` |
| A masked sort key never enters a cursor | `TestListRecordsMaskedSortKeyInCursor` |
| List and get bodies are shaped | `TestListRecordsItemsAreShaped`, `TestShapeDropsMaskedFieldsAndNeverMutates` |
| History of a change to a masked field only | `TestHistoryOfAMaskedOnlyChange` |
| PATCH is no oracle for a masked value | `TestPatchIsNoOracleForAMaskedField` |
| GET, history and PATCH (no, `*`, stale and current `If-Match`) on a record the ACL denies answer exactly like a missing record, and the refused PATCH writes nothing | `TestUnreadableRecordIsTheMissingRecord` (the admin's GET of the same record is the control) |
| An unreadable match is in neither the page nor `total` | `TestListRecordsHidesUnreadableFromPageAndTotal` |
| A unique-violation 409 caused by an unreadable record names no id or number of it and carries no `Location` or `ETag` | `TestUniqueViolationDoesNotIdentifyAnUnreadableRecord` |
| The not-found body itself is fixed and has no `instance` (supporting, not the proof above) | `TestNotFoundBodyIsIdenticalAndHasNoInstance` |
| Another tenant's records and groups in a list | `TestListRecordsCrossTenant`, `TestListRecordsFilterOnAnotherTenantsGroup` |
| Explainer lists only what the admin may read, and matches enforcement | `TestExplainNeverListsAFieldTheAdminCannotRead`, `TestExplainMatchesTheEnforcementOnState`, `TestExplainAccessNamesTheRuleAndHidesWhatTheAdminCannotRead`, `TestRequireTenantAdminTxNeverReadsGroupsOrPaths` |
| Every mask on a field must admit; row-dependent mask subjects never match | `TestEveryMaskOnAFieldMustAdmit`, `TestRowDependentMaskSubjectsNeverMatch` |
| Masks on the audit list and the audit export | `TestAuditEntriesMaskFieldsHiddenFromTheReader`, `TestExportAppliesTheCallersFieldMasks` ([Audit export and erasure](08-exports-erasure.md)) |
| A ticket's org unit: never in history; hidden in audit entries when the requester is masked | `TestRecordHistoryNeverShowsTheOrgUnit`, `TestAuditListMasksOrgUnitWithTheRequester`, `TestAuditListOrgUnitMaskIsPerTenant`, `TestAddOrgUnitMasks` |

### S21: filters on flagged data fields (story branch)

On
`TICK-739/filterable-fields`, not yet on `main`, the masked check still runs
first, then the field-index registry: not flagged is `400
field_not_filterable`, indexing is `422 field_not_ready` with only the whole
percentage, and a ready field compiles to an `EXISTS` inside the same ACL
statement, so a hidden record never reaches the page or `total`. S21 attack
row 2 (CI-8) shows a value present only in a record the agent cannot read
gives the same bytes as a value nobody has, for every operator, and a masked
field is the same `400 masked_field` in every registry state
(`TestListFilterRowACLOracle`; [S21 attack paths](../stories/s21.md#attack-paths)).

### S30: composed rules (TICK-943)

The S30 rows are in
[s30-composable-access-rules.md](../../../security/s30-composable-access-rules.md#attack-table).

| Attack | Result | Test |
|---|---|---|
| Tenant A's document names tenant B's group, user or principal | 422 `foreign_id`, same bytes as an unknown id; a direct insert gets 23514 from the trigger | `TestPutAccessFormat2ForeignIDsAreForeignID`, `TestTICK940ForeignIDs` |
| A `ref` to a name defined only in tenant B's document or an older version | 422 `unresolved_ref`, same bytes as a name nobody defined | `TestS30RefNeverResolvesAcrossTenantsOrVersions` |
| A voided policy stored past the checks | Grants nothing on list, read or PATCH (the missing-record 404, never 412 or 428); listed in the explainer's `invalid` | `TestS30VoidedPolicyGrantsNothingAnywhere`, `TestS30Format2DenyTraceHasAFalseStep` |
| Tenant A's explainer pointed at tenant B's record, user or group | The missing-record 404; no tenant B policy or condition name | `TestS30ExplainerStaysInItsTenantUnderFormat2` |
| Tenant B's admin `GET`/`PUT` on a key only tenant A has | The unknown-key 404, no `ETag` | `TestS30AnotherTenantsKeyIsTheUnknownKeyForGetAndPut` |
| Masks under format 2 | Same bodies and `masked_fields` as format 1 | `TestS30MasksBehaveTheSameUnderEitherFormat` |
| `under` with tenant B's org unit | 422 `foreign_id` at the id's pointer from the route (TICK-950), the same body as a tombstoned or unknown unit; a direct insert gets 23514 `foreign_id` from the trigger (TICK-947, which closed `AR-S30-01`) | `TestS31UnderChecksUnitsAtTheRouteAndGrantsBySubtree` |
| A runtime role skips the tenant-id trigger, or `nava_worker` publishes | 42501 for every runtime role; the worker's insert fails | `TestRuntimeRolesCannotSkipTheTenantIDTrigger`, `TestTICK940WorkerCannotPublish` |

## Region access (S31)

The full review is [s31-org-unit-isolation.md](../../../security/s31-org-unit-isolation.md)
(TICK-952): **no exploitable isolation gap**. Every guard holds at the
database: FORCE RLS on `org_units`, `org_unit_members` and
`org_unit_closure`, grants, and foreign keys that carry `tenant_id`. The
`under` leaf and the primary-unit lookup also filter by tenant on top of RLS.

| Attack | Result | Test |
|---|---|---|
| Read or write tenant B's `org_unit_members` as any runtime role | Only A's rows are read; every write is refused (42501 or 23503) or reaches 0 rows | the `org_unit_members:` paths in `internal/tenancy/isolation/registry.go` |
| Give a record of A a unit of B, through the body or a forged primary membership | The body is `422 field_not_writable` for every source; the forged lookup fails closed on `records_org_unit_fkey` | `TestRecordNeverGetsAnotherTenantsOrgUnit`, `TestCreateRefusesOrgUnitInBody`, `TestTICK947RecordOrgUnitIsTenantScoped`; by INSERT, by constraint name and as both roles in `internal/tenancy/isolation/org_unit_fk_paths.go` (TICK-1126, `TestOrgUnitFKRefused`) |
| Move a ticket to another unit, own tenant included, with an UPDATE as `nava_app` or `nava_worker` | 42501: neither role has UPDATE on the column (TICK-1120). The tenant foreign key stays below it | `TestTICK1120NoRoleUpdatesRecordOrgUnit`, `TestTICK947RecordOrgUnitIsTenantScoped` |
| A workflow policy test answers `under` from B's membership, or `not under` true for a record inside the unit | Resolved as a record read resolves it, in the run's tenant (TICK-1114). A resolve error is a retry, never an answer | `TestPolicyTest_UnderResolvesAsARecordReadDoes` |
| A tombstoned unit, or a forged member of one, grants through `under` | Refused by the live FK; a forged row adds nothing to U, nor does its live subtree | `TestUnderSetIgnoresForgedCrossTenantAndTombstonedRows`, `TestTICK947MembershipConstraints` |
| U holds a unit of B, or a binding made in A is evaluated for B | Never; a binding for another tenant voids the policy, `not under` included | `TestUnderSetBoundInOneTenantGrantsNothingToAnother` |
| A crafted directory payload un-tombstones, renames or reparents B's unit | Nothing of B changes; group sync has no `DELETE` on `org_units` | `TestDirectoryPayloadNeverUntombstonesAnotherTenantsUnit`, `TestTICK947GroupsyncCannotDeleteOrgUnits` |
| `nava_primary_org_unit` names a path that exists only in B | No primary is set, so a new ticket's unit stays NULL | `TestPrimaryOrgUnitPathOnlyInAnotherTenantSetsNoPrimary`, `TestCreateAfterSyncWithForeignPrimaryPathLeavesOrgUnitNull` |
| Read or write tenant B's closure rows as any runtime role | Only A's rows are read; every write is refused or reaches 0 rows, and a row that mixes A and B fails a tenant foreign key (23503) | the `org_unit_closure:` paths in `internal/tenancy/isolation/registry.go` and `closure_paths.go` |
| Read or write tenant B's record estimates | `nava_app` and `nava_worker` read only A's rows; the app's write and every cross-tenant worker write are refused or reach 0 rows | the `entity_record_estimates:` paths in `internal/tenancy/isolation/registry.go`, kept by `TestTICK1070EstimatesRegistered` |
| `nava_worker` uses `binding_lookup` to read tenant B's identity binding | It reads the `tenant_id` column only; its read of B's issuer and org is denied (42501) | `TestTICK1070WorkerReadsBindingTenantOnly` |
| Tenant B holds closure rows with A's unit ids and records under them, to move A's probe count or list | A's probe, C3, W0, CC and R see none of them; neither the probe count, the folded probe's closure count n nor A's shape choice changes, and B's `entity_record_estimates` row is never read for A (ADR-010-A3 A3-7) | `TestUnderListShapesStayInTheTenant` |
| Read the shape, K\*, N̂_e, α, U_cert, R's cap or a probe count from a list response or an application log line | None appears under C3, W0, R or the rare-type W0 | `TestListResponseNamesNoShapeEstimateOrProbe` |

An orphaned unit (its parent missing, which only a forged row can produce)
has no closure row, so `under` is false and `not under` is true for it. The
count of such units is the metric `groupsync_org_closure_unrooted_units`, and
`GroupsyncOrgUnitsUnrooted` fires when it grows.

**The filter probe (ADR-010-A5 A5-9).** With an eligible text filter the
probe and driver F also read `rfv_text`, with the field id and value as bound
parameters; a request never supplies SQL text, and a masked field is refused
before any probe. Every such read carries `tenant_id`, on top of the table's
forced row-level security. f, i\*, m′, F\*, γ, T_min and the count shape reach
no response, log line or span with a tenant or user id. Time-to-response can
reveal an estimate of how many records of the type, in the caller's tenant,
hold a filtered value, counting records the caller cannot read; the selector's
threshold min(F\*, m′/γ) is never below 1,000 records (`AR-TICK-1040-01`).
`TestUnderListFilterCrossTenant` puts tenant B's `rfv_text` rows with A's
value under A's field id and checks that A's f, shape, rows and total do not
change, once more with the explicit `tenant_id` removed from the probe and the
driver, so row-level security alone holds.

**Within one tenant.** The list shape the probe picks can show in latency
whether more than K\* records sit under a policy's units: one coarse bit,
counting records the caller cannot read, inherent to ADR-010-A2 and accepted
as `AR-TICK-1040-01`. ADR-010-A3's shape R adds three more such bits, all
inside the tenant: whether N̂_e exceeds α·U_cert (about 33,400), whether S
has at least ⌈N̂_e/α⌉ units, and whether S has at least 20,222 units.
**Across tenants,** a list count that PostgreSQL answers with a Seq Scan of
`records` takes time over other tenants' rows too, so it can hint at their
total volume; no row, total or shape crosses (`AR-TICK-1143-01`).
ADR-010-A4's covering `records_list_updated` removes this for R's
unfiltered count; it remains under a filter the index does not hold, in a
negated R arm, in small tables and in counts that are not R. A slow probe's SQL
text includes `LIMIT K*+1`, so keep `log_min_duration_statement` and
`auto_explain` off for the app role and never ship the PostgreSQL server log
anywhere a tenant can read it. A cancelled or failed probe is logged whatever
these settings are, so the log rule is the one that must hold. A user moved out of a unit keeps `under`
access until the next sync (`AR-TICK-901-01`, ADR-010 R3). A wrong closure row
outside the touched subtrees, which only a group-sync bug or a database
credential can write, lasts until an applied run with no tree change
(`AR-TICK-1118-01`). After an operator repairs a stored `org_unit_id` property,
no mask can be added for the old name (`AR-S31-04`).

## Comments, work notes and links (S12, story branch)

On `TICK-338/comments-notes-links`, not yet on `main`. The boundary above
now covers three more things: a **work note** reaches only a caller holding
the ACL op `internal` on its record ([core-acl](../system/core-acl.md#the-op-internal-work-notes-s12-story-branch)),
a **link** shows only when the caller can read the record at its other end,
and neither a comment nor a link route tells a hidden record from a missing
one. Enforcement:

- **Work notes are filtered in the query.** `store.ListComments` leaves them
  out when the caller lacks `internal`, so page sizes, cursors and
  `next_cursor` say nothing about them. History selects only the comment ids
  the caller may see. Adding one without `internal` is `403 forbidden`, and
  only after the record itself was found readable, so the 403 is no oracle.
- **Links are filtered on their far end.** A link whose other end the caller
  cannot read is dropped from the list and from history, incoming and
  outgoing alike, with no count and no id. Linking to a missing, unreadable,
  other-type or other-tenant target is one `422 link_target_not_found` body.
- **One 404.** Every comment and link route answers a missing, unreadable or
  other-tenant record with the same 404, which carries no `instance`.
- **Database.** `comments` and `record_links` are FORCE-RLS, insert-only for
  `nava_app` only, and every FK carries `tenant_id`
  ([tables](../database/comments-links.md)).

Attack rows (TICK-906, `internal/tenancy/isolation/s12_attack_paths.go`; the
review note is [tick-906-s12-isolation-attacks.md](../../../reviews/tick-906-s12-isolation-attacks.md)).
Each was shown red by removing the one check it guards:

| Row | Case | Attack | Turned red by removing |
|---|---|---|---|
| S12 1 | CI-2 | Tenant B posts comments, work notes and links on A's records, links its own record to them, and lists their comments, links and history; A links to B's record | the `recordForRead` gate on the comment list |
| S12 2 | CI-8 | The requester through every read path: list, cursor pages, the agent's cursor, history and its pages, links, audit entries, the S16 export | the `includeInternal` filter on `ListComments` |
| S12 3 | CI-8 | `link_target_not_found` for a missing versus an unreadable target, before and after linking (`link_exists` oracle); an unreadable source; an incoming link from a hidden record | the read check on the link target; the far-end swap in `readableLinks` |
| S12 4 | CI-2 | `AddComment` / `AddLink` with tenant B's actor or record ids in A's transaction | the actor-tenant check in `readableRecord` |
| S12 5 | CI-8 | The ACL is republished without `internal`: the desk's work notes vanish at once | `CanInternal` (by treating `write` as `internal`) |
| S12 6 | CI-8 | History leaves out a `record_link` entry whose other end the caller cannot read | the `readableLinks` filter on history; the far-end swap |
| S12 7 | CI-8 | A replayed `POST /links` with one `Idempotency-Key` writes once; the same key from another principal or tenant is its own request | the links route bypassing the idempotency middleware |

All seven pass without their mutation (2026-12-02). No exploitable finding.
The I5 agreement suite also checks `CompileOp(internal)` against
`Allows(internal)`.

## The browser canary (CI-C5)

The server drops masked fields before they leave `nava-core`; the canary
proves that no browser screen ever receives one (ADR-013 D5, PLAN-014
contract C4, TICK-1379). It seeds a record whose type masks `secret` from the
masked role, with `secret` = `CANARY-M-<uuid>` and a readable sibling
`visible` = `CANARY-V-<uuid>`, also in its history, an audit diff and the
export range. It then walks every registered console screen as the masked
role. A screen fails when:

- `CANARY-M` appears in any response or request body, download, the DOM
  (form values included), browser storage or the clipboard, as plain text,
  JSON `\u`-escaped, URL-encoded (either hex case) or base64. A gzip or zip
  (xlsx) download is unpacked first; a download that cannot be read or
  decoded is a failure;
- the key `secret` appears in a record-carrying response
  (`/api/v1/records/...`); it may still appear in the schema, the
  capabilities answer and `masked_field`, and an audit diff may keep the
  op's path only with the value `{"redacted":"mask"}`;
- `CANARY-V` is **not** on the screen: the positive control, so a screen
  that never loaded the record cannot pass.

**The full walk (S49, TICK-1389).** Every console screen that loads ticket
data is in it:

| Area | Screens walked | What the walk does there |
|---|---|---|
| [Portal](../system/console-portal.md) (S47) | My requests, the raise form, the request | Submits the form. Checks the details, history and comments one by one, and clicks every **Copy id** button. Opens the dialog of the first action the request offers ([S52](../stories/s52.md)) |
| [Workspace](../system/console-workspace.md) (S48, S76) | The queue, its No group view, New ticket, the ticket | Submits the form. Checks the details, conversation and history one by one, and clicks every **Copy id** button |
| [Admin](../system/console-admin.md) (S49, S61) | A type's Fields and Categories tabs, the audit log, the export | Opens the record's audit entry. Downloads the export as JSON Lines and as CSV, and needs `CANARY-V` in each file |

The Fields and Categories tabs read the type's definition, never a ticket, so they can't show a ticket's value. They are walked for leaks, but the "mask removed" red path leaves them out. The Categories tab came with [S61](../stories/s61.md).

The walk lets a request go straight to Keycloak only when it goes to Keycloak's own origin **and** a `/realms/` path. Before S61 the path alone was enough, so a console page under `/realms/` would have skipped the stub (`console/e2e/canary/gaps.spec.ts`).

Each part must show `CANARY-V` on its own, so one failed call cannot hide
behind another. Each **Copy id** button must copy a principal id.

### Types with categories (S60)

Added in [S60](../stories/s60.md). The raise form, New ticket and the ticket page are walked again on a type with [categories](../system/core-masks.md#hidden-category-s59). These screens are named `categories: …`, and the canary sits in a category field. There are two runs:

| Masked | Must be in no API response and nowhere on the page |
|---|---|
| One category field | That field's name and value |
| The category itself | The category, every category field, and the value |

The type's own definition (`getEntityType`) is exempt: it is configuration and names every field, as `schema` always has (`AR-TICK-1366-04`). Each run has its own red path: with the mask removed, all three screens must fail.

These walks run against the stub only, because the real-stack canary type has no categories. On the real stack, `console/e2e/category-stack.spec.ts` checks both masks in three browsers on the portal's form and request page. No browser test opens the workspace on the real stack as a user with a masked category or category field; the security review accepted that gap as Low (TICK-1456), because those pages use the same record endpoints, which `TestHiddenCategoryIsNeverRead`, `TestHiddenCategoryIsNeverWritten` and `TestHiddenCategoryIsOnNoRecordRead` cover.

### Access change requests (S55)

Added in [S55](../stories/s55.md). The list of access change requests and the page of one request are walked as `approvals: …`. They hold rules, field names and counts, never a record. The stub's requester has `CANARY-V` in their name, so a page that never loaded fails. With the mask removed the answers carry `CANARY-M`, and both screens must fail.

They run against the stub only: on a real stack a request needs a second admin, and the canary has one. The security review accepted that (`AR-S55-02`). The [S55 kit](../../../acceptance/S55/README.md) is the real-stack check of these screens. It masks a salary of 424242 from everyone but HR, and fails if that number is in the page text or an API answer of anyone else it signs in. Hanna, in HR, must see it, which proves the mask is what hides it. The kit runs on every pull request into the S55 story branch, and after that only by hand. So run it by hand when a change touches these screens or the `:evaluate` route.

**What the page sends** is checked too (TICK-1429). A write whose body the browser does not give to the test is a failure, because it was not checked. A Blob or beacon body in WebKit is the known exception.

### Adding a console route

**A new route turns the `console` job red until it is covered.**
`console/e2e/canary/routes.ts` reads the route table in
`console/src/routes/router.tsx`. Each route needs one of these, in the same
change:

1. A `registerScreen` call in `console/e2e/canary/screens.ts`, when the screen
   loads ticket data. It opens each tab and panel, starts each download, and
   checks `CANARY-V` in each part.
2. A one-line reason in `NO_RECORD_ROUTES` (`routes.ts`), when it loads none.
   Today: `/`, the type picker, the types list, new type, edit type, the
   access rules page, the portal theme and the two-person setting.

A reason for a route that is gone, or that has a screen, is red too. A
download in a format the walk cannot read fails as well. The steps are in the
canary's [README](../../../../console/e2e/canary/README.md).

### The walk runs on the production bundle

S46 had no record screen, so it used a test-only route in a separate canary
build. TICK-1389 retired both, because the real screens now make every check
it made, so the walk runs on the production bundle. A bundle that holds the
route's marker is still refused by `task console:embed` and by `nava-core` at
start-up.

The capabilities endpoint (`GET /api/v1/entity-types/{key}/capabilities`)
lists `readable` and `writable` from the same mask code the record routes
use (since ADR-010-A7, `writable` is also cut to what the caller's `write`
policies list); `TestCapabilitiesEqualAuthzForEveryMaskFixtureField` checks them
field by field against `authz` for every mask fixture.

**Red paths (permanent).** The walk runs in `console/e2e/canary/canary.spec.ts`
against a stub that answers as `nava-core` does, and in `real-stack.spec.ts` against the real stack, every screen in Chromium,
Firefox and WebKit: the portal as the requester, the workspace and admin
screens as the admin, whom the mask hides the field from too (TICK-1470,
TICK-1389: a canary type per engine, seeded through the API; the red path
removes the mask through `PUT .../access`). It must be green for the
masked role, and red for each mutation: the mask removed (`secret` returned),
the record not loaded (`CANARY-V` missing), only the record `GET` failing
while the lists, history and comments load, a route with no screen, and a
bundle holding the canary route's marker. A response the browser cannot
read is a failure too, unless it is a redirect. These
are `Browser` paths in the isolation registry (`console_paths.go`);
`TestBrowserPathsExist` fails if one is renamed, removed or skipped.

## Write fields and masks (ADR-010-A7)

A mask and a write rule's `fields` list both stop a field being written, but
they are different tools:

| | Field mask | `fields` on a `write` policy |
|---|---|---|
| What it limits | read and write of the field, for the subjects it names | write only; the field stays readable |
| Who it can name | groups, users, org units; never "the requester" (a row-dependent subject never matches) | anyone the policy's condition admits, the requester included |
| Where it is checked | `CanWriteFields`, first in the pipeline | `CanWrite`, after the row check, before any lookup ([Core: ACL](../system/core-acl.md#write-fields-adr-010-a7)) |
| Effect on reads and lists | hides the value everywhere | none: Go only, never in `CompileRead` or a list query |

Both must pass. `fields` never widens what a reader sees: `CompileRead` is
byte-identical with and without it (`TestWriteFieldsNeverReachCompileRead`).

The field check must not become an oracle. The security review asked for three
tests, all delivered by TICK-1550:

| # | Attack | Expected | Proving test |
|---|---|---|---|
| S1 | A requester creates an incident naming another user as requester **and** setting `assignee` | `403 forbidden`, not 422: the row check answers first | `TestRequesterCreateWritesOnlyTheListedFields` |
| S2 | Requester A patches requester B's `new` incident in the same tenant, sending `assignee` | What it answers without `assignee` (404 when unreadable, else 403), never 422 | `TestWriteFieldsSayNothingAboutAnotherRequestersIncident` |
| S3 | A tenant-A requester sends a real tenant-B group id, and a random UUID, in the group field; then patches a tenant-B incident | The same `422 field_not_writable` both times, with no group lookup and nothing written; the tenant-B record is the same 404 as a random id | attack 9 in `internal/tenancy/isolation/acl_attack_paths.go` (`s10WriteFields`) |

`GET .../capabilities` `writable` now also follows the write policies
(`TestCapabilitiesWritableFollowsTheWriteFields`). It is still a hint: every
write is checked on its own row. Residuals AR-TICK-1546-01 and
AR-TICK-1546-02 are on the [ADR-010-A7 page](../adr/adr-010-a7.md#residuals).

## Named actions (S80)

A [named action](../workflows/named-actions.md) reads fields to check its conditions, so its answers must not become a way to ask about hidden ones.

| Attack | Answer | Proving test |
|---|---|---|
| Run an action whose condition reads a hidden field, to learn its value | Always the same refusal, whatever the field holds | `TestActionCriterionOnAHiddenFieldAlwaysRefuses`, `TestActionAnswersDoNotDependOnAHiddenValue` |
| Run "Assign to person" with only read access, to learn who is in a team | 403, before inputs and conditions are looked at | `TestActionNeedsEveryWriteRight` |
| Run an action on a record that can't be read, or on another tenant's | The same 404 as for a record that doesn't exist | `TestActionNotFoundIsOneAnswer` |
| Read an input that filled a hidden field | `hidden`, without the value | `TestDecisionsHideWhatTheReaderMayNotSee` |
| Read another tenant's decisions | 404 | `TestDecisionsNeverCrossTenants` |

Someone who may write a record can still find out whether a person is in a team, by trying "Assign to person" (AR-TICK-1595-04, [Named actions](../workflows/named-actions.md#accepted-risks)).

## Workflow runs (S89)

A run's path depends on the ticket's values, so its page must not become a way to ask about hidden ones. The rules are on [Masks](../system/core-masks.md#workflow-runs-s89).

| Attack | Answer | Proving test |
|---|---|---|
| Open a run that decided on a hidden field, to see which way it went | The page stops at the decision | `TestWorkflowRunAtAHiddenChoice` |
| Compare failed runs, to learn whether they got past the hidden decision | The same answer for a failure at it and after it | `TestAFailureInTheWalkOfAHiddenChoiceLooksLikeOneAfterIt` |
| See that a second workflow started, which only the hidden decision could start | That run is a 404 and isn't in the list | `TestARunStartedAtAHiddenChoiceIsHidden` |
| Count the rows of a page of runs, to notice one that was left out | Each page is filled up | `TestRecordRunsPaging` |
| Try run ids, also of another tenant | One 404 for all | `TestWorkflowRunNotFoundIsOneAnswer` |
| Read the ticket's runs as the person who raised it | 403 | `TestRecordRunsWhoGetsWhat` |
| Stop a run without being a tenant admin | 403, before the run is looked up | `TestStopWorkflowRunRefusals` |
| Retry a run without being a tenant admin, or as a program's account (S88) | 403, before the run is looked up | `TestRetryWorkflowRunRefusals` |
| Retry another tenant's run, or read its board (S88) | The 404 of one that doesn't exist | `TestRetryWorkflowRunRefusals`, `TestWorkflowBoardWhoGetsWhat` |
| Retry a run, and see from the new one which way the first went (S88) | The new run shows no steps, reason or result | `TestARetriedRunShowsNothingToAReaderWithAHiddenChoice` |
| Watch the board, to see which way a run went after a hidden decision (S88) | It stays under **Hidden step**, at the decision and after it | `TestWorkflowBoardHiddenChoice` |
| Learn from the board that runs on unreadable tickets exist (S88) | They aren't counted, and no number is shown past the limit | `TestWorkflowBoardLimitTellsNothingOfUnseenRuns` |
| Learn why a change was refused | Only the way out, never the reason (AR-TICK-1881-01) | `TestWorkflowRunRefusedChange` |

The board's and retried runs' rules are on [Masks](../system/core-masks.md#the-board-and-retried-runs-s88) too. The browser canary walks the run page and the board, on the stub only: its real stack starts no run (`console/e2e/canary/README.md`).

<!-- gen:accepted-risks ids=AR-TICK-1563-01,AR-TICK-1958-01,AR-TICK-1963-01,AR-TICK-1963-02,AR-TICK-1881-01,AR-TICK-1876-09 -->

## AI runs (S39)

What an AI did at a workflow step can tell what a hidden field holds, and its texts can quote one. So a tenant administrator gets one of three levels: nothing, "the step was reached", or everything. Everything is only for someone from whom no field of the ticket's type is hidden. The rules are on [AI run view](../system/ai-run-view.md#three-levels).

| Attack | Answer | Proving test |
|---|---|---|
| Open the AI run as an administrator with a hidden field, to learn whether the suggestion was accepted | Only that the step was reached, by which AI and when. Accepted, rejected and waiting look the same | `TestAIRunWithItsOutcomeHidden` |
| Remove the field from the type, so that the mask hides nothing that exists | Still the same | `TestAIRunWithAMaskOfARemovedField` |
| Try ids of AI runs: another tenant's, on a ticket that can't be opened, or behind a hidden decision | One 404 for all | `TestAIRunNotFoundIsOneAnswer` |
| List a workflow run's AI runs, to count the hidden ones | They are missing, without a hint | `TestAIRunsOfAWorkflowRun` |
| Retry a failed run, to see from its AI run where the first one failed | 404 for everyone from whom a choice is hidden | `TestAIRunOfARetriedRun`, `TestDecisionsOfARetriedRunsAIRun` |
| Find the AI run's id on the workflow run's page without `ai.runs.read` | `null` | `TestWorkflowRunNamesItsAIRuns` |
| Read the ticket's `decisions`, to see what the workflow or the AI did | Those entries are left out before the page limit, so no page is short | `TestDecisionsOfWorkflowsAndAI`, `TestDecisionsOfAnAIRunStartedFromAnotherType` |
| Look for the model server's own data in the full answer | In no answer: the code names each part it shows | `TestTurnRead`, `TestAIRunInFull` |

**To close before S81:** `decisions` checks what started the run for entries of an AI, but not yet for those of a workflow. Nothing writes a workflow's entry today, and S81 (TICK-1570) may not go into `main` without that check.

<!-- gen:accepted-risks ids=AR-TICK-1876-06,AR-TICK-1876-08,AR-TICK-1348-02 -->

## Two-person approval (S53)

Story [S53](../stories/s53.md), [ADR-012-A1](../adr/adr-012-a1.md) A1-6 to
A1-12. One admin, or one stolen admin session, can no longer widen access
alone.

**The rule.** While `tenants.access_two_person` is on (the default for every
tenant), any publish that widens an entity type's access needs a change
request approved by a second tenant admin. The check is in `authz.publishRaw`,
the only code that inserts into `acl_versions`, under the type's row lock, so
every publish path meets it, the coupled publish and onboarding included
(`TestAccessVersionsAreInsertedBehindTheGate`). The classifier fails closed:
what it cannot prove narrowing is widening (`TestClassifyIsSound`). The
approved version is the stored request's bytes, re-checked at approval, with
`published_by` the approver. Turning the rule off is itself a request a second
admin approves, and the database refuses any other way for `nava_app`
([guard](../database/acl.md#the-guard-on-tenantsaccesstwoperson)).

**Approver separation.** At approval the approver must be:

| Check | Refused with |
|---|---|
| A tenant admin, read in the transaction | `403 forbidden` |
| The approver is a person, not an integration or AI | `403 forbidden` |
| On a first-party client. An approval through a host application, `browser` or `integration`, is refused, because a script on a host page can read the user's token ([ADR-012-E7](../adr/adr-012-e7.md)) | `403 forbidden` |
| The requester is a person | `403 requester_not_user` at filing; `403 approver_not_separate` at approval of a stored request (`TestStoredRequestOfAnIntegrationIsNotApproved`) |
| Not the requester (also a database CHECK) | `403 approver_is_requester` |
| No shared email (case and surrounding space ignored), no shared federated identity (provider and user id), and an admin since before the request (`group_members.added_at`) | `403 approver_not_separate` |
| Unknown counts as not separate: a missing email on either side, NULL `added_at` or `federated_links`, a common provider with no user id | `403 approver_not_separate` |

Tests: `TestApproveChangeRequestRefusals`, `TestSharedEmail`,
`TestSharedLink`, `TestMissingEmailIsNotSeparate`,
`TestIntegrationRequesterIsNotASecondPerson`,
`TestStoredRequestOfAnIntegrationIsNotApproved`, `TestApproveAndWithdrawRace`,
`TestTick1730ApprovalThroughAHostApplicationIsRefused`.
The table is tenant-scoped under forced RLS and in the isolation registry; a
request of another tenant is the same 404 as an unknown one.

**The dry run and the explainer.** `access:evaluate` reads no record, share or
comment and answers only counts, never values or ids
(`TestEvaluateAccessReadsNoRecordAndWritesNothing`,
`TestImpactCountsOnlyTheTransactionsTenant`). The explainer answers
`400 masked_field`, with no decision, when the decision tests a field hidden
from the asking admin; otherwise each call leaked one bit of the hidden value
(`TestReadsMaskedFieldCoversTheTrace`).

**Residuals** (ADR-012-A1 Risks; owner the Security & Multi-Tenancy Reviewer
unless stated):

| # | Residual | Revisit when |
|---|---|---|
| R1 | One person with two separate admin accounts in the identity provider can approve their own change. The separation checks narrow it; they cannot close it. | Any incident, or a tenant asks for separation by device or identity provider. |
| R5 | Widening through group membership in the identity provider is outside the rule. | A tenant asks for approval of membership changes. |
| R9 | Widening by record data (a field a condition tests) or by org-unit moves is outside the rule (Low). | A tenant asks, or an incident. |
| OQ1 | A tenant with one admin cannot approve anything while the rule is on. The answer is default on plus an audited operator override, `nava-onboard two-person-off` ([nava-onboard](../system/nava-onboard.md#turning-the-two-person-rule-off-for-a-one-admin-tenant-s53)). Owner: vknavaladi. | The owner changes the default. |

**Accepted risks.** `AR-TICK-1421-01` (one tenant's dry runs can keep a core
busy on each replica; one at a time per tenant and replica, 429 above that)
and `AR-TICK-1422-01` (the operator override counts the admins and writes in
two transactions, so an admin added in between is missed). Low, not
registered: with several operators configured, `--operator` is the caller's
own claim; the command does not authenticate it, and it runs only where the
`nava_onboard` database URL is.

<!-- gen:accepted-risks ids=AR-TICK-1421-01,AR-TICK-1422-01 -->

## Outside users (S69)

[S69](../stories/s69.md), [ADR-017](../adr/adr-017.md) D8 and D9. A tenant's
rules were written for staff, so on their own they would show one customer
another's tickets. An outside user passes these checks in order:

1. **Operations.** Only the 13 marked `x-nava-external: true`
   ([API errors](../system/api-errors.md#outside-user-codes-s69)).
2. **Types.** Only types the tenant listed, while access is on.
3. **Rows.** Only tickets they requested: [the floor](../system/core-acl.md#outside-users-the-own-tickets-floor-s69).
4. **Fields.** Only listed fields that the masks also admit.
5. **People.** No staff id ([labels](../system/core-write-pipeline.md#person-ids-and-labels-s69)).

| Attack | Result | Test |
|---|---|---|
| Read another person's ticket under a rule that lets everyone read | The missing-record 404; absent from lists and totals | `TestExternalReadsOwnTicketOnly`, `TestExternalCallerSeesOnlyItsOwnRecords`, `TestI5FloorAgreement` |
| Read another tenant's tickets | Nothing | `TestExternalCallerStaysInItsTenant` |
| Call any operation that is not marked | `403 external_not_allowed`, body not read, nothing written | `TestExternalCallerIsRefusedEveryUnmarkedOperation`, `TestExternalUnmarkedWritesWriteNothing` |
| Filter or sort on a hidden field | `400 masked_field`, the same as for a field that doesn't exist (S70) | `TestExternalListSeesOnlyOwnTicketsAndRefusesHiddenFields`, `TestExternalListTellsNoHiddenNameFromUnknown` |
| Learn a hidden field's name from a refused create or transition (S70) | One error, `/data` with rule `refused` | `TestExternalRefusalsNameNoHiddenField` |
| Write a field that is not listed | `422 field_not_writable` | `TestExternalUnlistedFieldsAreHiddenAndRefused` |
| Find out that a type exists but is closed | The same answer as an unknown type | `TestExternalUnlistedTypeAnswersAsUnknown` |
| Learn a hidden field's name from the type's definition | Not named anywhere in it | `TestExternalEntityTypeNamesNoHiddenField` |
| Learn who the staff are from comments or history | No id; a label instead | `TestExternalCommentsHideStaffIdentity`, `TestExternalHistoryDropsInvisibleEntriesBeforePaging` |
| Find an old assignee through a renamed field | Hidden | `TestExternalHistoryHidesAnOldVersionsAssignee`, `TestOutsideOldVersionRecordDropsItsOwnPersonFields` |
| Follow a link to a ticket of a closed type | The link is dropped | `TestExternalHistoryHidesALinkToAHiddenType` |
| Gain rights through a group | An outside user has no groups | `TestPrincipalOfCarriesKindAndNoExternalGroups` |
| Reach the API as a kind the code does not know | 401 at sign-in; if it got past that, `403 forbidden`, and the planner grants nothing | `TestExternalGateRefusesEveryOtherKind`, `TestUnknownKindPlansNothing` |

**Turned red by** taking the floor out, or adding it after the "all rows" check:
`TestFloorMutantsAreCaught` does both.

**One residual, RR10 (Low):** a ticket's version and time of change still move when
staff change something hidden. The second one S69 left is fixed: on a ticket moved
from one outside user to another, the first one's replies read "Another person",
not the tenant's name (S70, `TestOutsideLabelsAfterATicketMoves`).

<!-- gen:accepted-risks ids=AR-TICK-176-11 -->

## Fixture that turns it red

Each S10 row was shown red by a named mutation: `checkPlan` returning nil
gives 200 on a masked filter; `canRead` answering 403 fails the oracle check;
no shaping puts `cost` into history `after`; the explainer's `Readable` filter
dropped names a field the admin cannot read. Row 7 (share forgery) needs both
the tenant predicate dropped **and** RLS off on `record_shares` to go red,
which shows the two layers are independent.

## Accepted risks

Errors and logs are part of the read side: AR-006 (a recovered panic value is
logged as is) and AR-010 (`error.type` export shape) apply here.

S30 added `AR-S30-01` (`under` refused at the route only), closed by TICK-947,
and `AR-TICK-971-01` (a crafted document costs up to about 90 ms per publish
at the default byte limit, about 340 ms at the 128 KiB ceiling), on the
[ADR-010-A1 page](../adr/adr-010-a1.md#residuals) and in
[accepted-risks.md](../../../security/accepted-risks.md).

<!-- gen:accepted-risks ids=AR-006,AR-010,AR-TICK-653-01,AR-TICK-653-02,AR-TICK-1040-01,AR-TICK-1143-01,AR-TICK-1118-01,AR-S31-01,AR-S31-04,AR-S31-05,AR-TICK-1546-01,AR-TICK-1546-02 -->

## Related

- [Opaque tokens](06-opaque-tokens.md), for cursors.
- [ACL tables](../database/acl.md).
