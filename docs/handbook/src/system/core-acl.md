---
title: "Core: record ACL (Prepare, PolicyStore.Publish, the planner, CanRead/CanWrite, explain)"
section: system
status: delivered
normative: docs/architecture/record-acl.md
sources: [docs/architecture/record-acl.md, docs/architecture/access-document-format2.md, internal/authz/acl.go, internal/authz/under.go, internal/authz/policyref.go, internal/authz/shape.go, docs/architecture/access-under-leaf.md, docs/adr/ADR-010-A3-records-driven-region-shape.md, docs/adr/ADR-010-A4-r-count-covering-index.md, docs/adr/ADR-010-A5-filter-driven-region-count.md, docs/quality/acl-perf-region.md, internal/authz/aclstore.go, internal/authz/plan.go, internal/authz/branchbound.go, internal/authz/check.go, internal/authz/document.go, internal/authz/convert.go, internal/authz/registry.go, internal/authz/metrics.go, internal/authz/policycheck.go, internal/authz/publish.go, internal/authz/explain.go, internal/authz/caninternal.go, internal/authz/cantransition.go, docs/adr/ADR-010-A6-transition-rule-op.md, internal/server/access.go, internal/onboard/acl.go, tools/acceptance/acld6/main.go, docs/data/acl-format2-caps.md, internal/authz/writefields.go, internal/authz/upgrade.go, internal/server/capabilities.go, docs/adr/ADR-010-A7-write-field-allow-list.md, internal/authz/classify.go, internal/authz/twoperson.go, internal/authz/changerequest.go, internal/authz/changerequest_read.go, internal/authz/impact.go, internal/server/access_evaluate.go, internal/server/accessrequests.go, docs/data/access-change-request.md, docs/adr/ADR-012-A1-ai-drafted-access-two-person.md, docs/data/acl-tables.md, internal/authz/external.go, internal/server/external_types.go, internal/server/entitytypes_outside.go, internal/server/history_outside.go, internal/metadata/visibleschema.go]
packages: [internal/authz, internal/server, internal/onboard]
adrs: [ADR-001, ADR-010, ADR-010-A1, ADR-010-A2, ADR-010-A3, ADR-010-A4, ADR-010-A5, ADR-010-A6, ADR-010-E3, ADR-010-A7, ADR-010-E5, ADR-012-A1, ADR-012-E7, ADR-017, ADR-017-E1, ADR-017-E4]
stories: [S10, S30, S31, S21, S12, S50, S53, S69, S70, S72]
invariants: [I5, I1, I8]
operations: [getEntityTypeAccess, putEntityTypeAccess, explainAccess, getRecord, listRecords, patchRecord, listRecordTransitions, transitionRecord, createRecord, getEntityTypeCapabilities, evaluateEntityTypeAccess, approveAccessChangeRequest]
tables: [acl_versions, record_shares, entity_definitions, groups, principals, org_units, org_unit_members, org_unit_closure, entity_record_estimates, access_change_request]
tests: [TestDecodeFormat2RoundTrips, TestDecodeInvalidFixturesYieldExactlyTheirProblems, TestFormat1ConvertsToGoldenTree, TestPrepareRefusesTheFixture, TestPrepareFormat1IsStoredAsFormat2, TestCheckMaskFields, TestP335ACLPublishWithoutAnAuditEntryIsRefused, TestPolicyStoreReadsTheNewestVersionOfItsTenant, TestAllows, TestACLCanRead, TestACLCanWrite, TestPlanInvalidVoidsThePolicy, TestReadPredicateCountsVoidedOnce, TestCompileReadAgreesWithAllows, TestReadBranchesThreshold, TestReadBranchesFormat1Golden, TestReadBranchBound, TestRegistryKindsAreRendered, TestSharesMatchOnKindAndID, TestWriteScopeIsEnforcedBeforeAndAfter, TestNoPublishedACLRefusesUserWrites, TestI5Agreement, TestI5Format2Agreement, TestI5Format1ConvertedMatchesS10, TestI5SharedWithIsPairMatched, TestExplainMatchesTheEnforcementOnState, TestExplainNeverListsAFieldTheAdminCannotRead, TestExplainPolicyTraceAndInvalid, TestExplainWithNoPolicyDeniesAtVersionZero, TestInternalOp, TestValidOp, TestInternalOpValidation, TestExplainReportsInternal, TestChooseListShapes, TestUnderListChoosesRecords, TestUnderListRecordsShapeAgrees, TestUnderListRecordsPlans, TestUnderListRecordsCountCovered, TestListRecordsChosenByTheSelector, TestUnderListShapesStayInTheTenant, TestAllowsTo, TestAllowsToUnder, TestMalformedTransitionRulesAreVoided, TestPlanOfOtherOpsIgnoresTransitionRules, TestI5TransitionRulesChangeNoOtherOp, TestPublishCheckOfTransitionRules, TestCheckTargets, TestDefaultIncidentRulesLetARequesterReopenAndCancelOnly, TestCheckWrite, TestWriteFieldsAreAllowOnly, TestWriteFieldsNeverReachCompileRead, TestMalformedWriteFieldsVoidThePolicy, TestPublishCheckOfWriteFields, TestWritableOf, TestCallerWrites, TestPutAccessStoresWriteFields, TestPutAccessRefusesMalformedWriteFields, TestRequesterCreateWritesOnlyTheListedFields, TestRequesterPatchWritesOnlyTheListedFields, TestTransitionThroughAWriteGrantNeedsTheStateField, TestDefaultIncidentRulesAreTheContractsDefault, TestClassifyIsSound, FuzzClassifyChange, TestClassifyFailsClosed, TestSPA1ClassifierFalsePositives, TestAccessVersionsAreInsertedBehindTheGate, TestTwoPersonGate, TestApproveChangeRequestPublishesTheStoredPolicy, TestApproveChangeRequestRefusals, TestApproveAndWithdrawRace, TestSharedEmail, TestSharedLink, TestMissingEmailIsNotSeparate, TestImpactCountsEveryMembershipSetOnce, TestImpactFoldStopsWhenTheRequestIsCancelled, TestReadsMaskedFieldCoversTheTrace, TestFloorOnEveryOp, TestFloorHoldsForEveryPolicy, TestFloorRendersOneBranch, TestUnknownKindPlansNothing, TestStaffSQLGolden, TestI5FloorAgreement, TestFloorMutantsAreCaught, TestExternalListUsesTheRequesterIndex, TestExternalFieldsNeedTheListAndTheMasks, TestExternalUnboundSeesNothingAndStaffIsUnchanged, TestExternalSystemColumnsAreReadable, TestExternalEntityTypeNamesNoHiddenField, TestExternalUnlistedTypeAnswersAsUnknown, TestCanInternalRefusesAnOutsideUser, TestFloorByMethod, TestGuestFloorListAgreesWithOpening, TestGuestFloorRendersOneUnit, TestGuestMayCreate, TestCustomerSQLGolden, TestPolicyRefKeepsTheGuestFloor]
---

## Purpose

Each entity type has a versioned, allow-only access policy. Since S30 it is a
**format-2 document**: named conditions, combined with `all`, `any` and `not`
into named policies (ADR-010). It is handled in four steps: the admin's JSON
is decoded and checked, the document is published as a new `acl_versions`
row, every read and write is evaluated against the newest version by **one
planner rendered twice** (Go and SQL), and the explainer reports a decision
with the same planner. The model is in the normative
[record-acl.md](../../../architecture/record-acl.md), the document grammar in
[access-document-format2.md](../../../architecture/access-document-format2.md).
The routes, the check order and every problem code are on the
[Access API page](access-api.md); field masks are on [core-masks](core-masks.md).

## Entry point

- HTTP: `getEntityTypeAccess`, `putEntityTypeAccess`, `explainAccess` in
  `internal/server/access.go` (tenant admins only, `authz.RequireTenantAdminTx`
  first; the byte limit is checked before it).
- Evaluation: `authz.ACL` (`internal/authz/aclstore.go`), the
  `authz.Authorizer` the pipeline and the record handlers hold.

```mermaid
flowchart LR
    subgraph S1["1. Decode and Prepare (document.go, check.go)"]
      J[PUT body JSON] --> SZ["CheckSize: byte limit<br/>on rules and masks"]
      SZ --> DC["Decode: format 1 or 2;<br/>format 1 converted (convert.go)"]
      DC --> PR["Prepare: refs, cycles, caps,<br/>not_available, lints"]
      PR --> CM["CheckMaskFields, NotInTenant<br/>(foreign_id)"]
    end
    subgraph S2["2. PolicyStore.PublishPrepared (publish.go)"]
      CM --> LK["lock entity_definitions row"]
      LK --> IN["INSERT acl_versions N+1 (format 2)<br/>+ audit config/publish entry"]
    end
    subgraph S3["3. Evaluate (plan.go, acl.go, aclstore.go)"]
      IN --> PS["PolicyStore.Current: newest row,<br/>Decode (format 1 converted on read)"]
      PS --> PL["plan(): expand refs, check caps,<br/>fold caller leaves; invalid voids"]
      PL --> AL["Allows (Go, one row):<br/>ACL.CanRead / ACL.CanWrite"]
      PL --> CR["ReadPredicate: ReadBranches up to 16,<br/>else CompileRead (SQL for lists)"]
    end
    subgraph S4["4. Explain (explain.go)"]
      PS --> EX["authz.Explain: policy, trace,<br/>invalid, masked fields"]
    end
```

## Steps

| # | Step | Where | Invariant | Proving test |
|---|---|---|---|---|
| 1 | Check the byte limit on `rules` and `masks`, measured as stored `jsonb` text, before a connection is taken | `authz.CheckSize` (`check.go`) | ADR-010-A1 A1-2 | `TestPrepareByteLimitIsOnStoredTextAndOnMasks` |
| 1a | Decode the grammar: format 1 (converted, D12) or format 2; names, one kind per node, 1 to 16 children, no repeated key | `authz.Decode`, `ConvertFormat1` (`document.go`, `convert.go`) | A stored policy always decodes | `TestDecodeFormat2RoundTrips`, `TestDecodeInvalidFixturesYieldExactlyTheirProblems`, `TestFormat1ConvertsToGoldenTree` |
| 1b | Whole-document checks: refs resolve, no cycle, depth 8, 64 policies, 128 leaves per policy and per document, at most 4 distinct `under` start sets per policy, no duplicate or nested `under` ids; lints; the stored canonical text | `authz.Prepare` (`check.go`) | D4; the database `CHECK` gives one of the same problems | `TestPrepareRefusesTheFixture`, `TestPrepareFormat1IsStoredAsFormat2` |
| 1c | Mask fields must be top-level properties of the current schema; every id must be a live group, user or org unit of the transaction's tenant | `authz.CheckMaskFields`, `authz.NotInTenant` (`explain.go`) | I1: foreign and unknown ids answer alike (`foreign_id`) | `TestCheckMaskFields` |
| 2 | Publish version N+1 (always format 2) under the entity type's row lock, with one `config` / `publish` audit entry in the same transaction; only `nava_app` may insert | `PolicyStore.PublishPrepared`, `PolicyStore.PublishIfNone` for the onboarding default (`publish.go`) | `audit_commit_check` refuses an unaudited insert | `TestP335ACLPublishWithoutAnAuditEntryIsRefused` |
| 3 | Load the newest policy of the type in the caller's transaction; refuse a principal of another tenant first | `PolicyStore.Current`, `PolicyStore.QueuePolicy`, `ACL.policy` | No published version fails closed | `TestPolicyStoreReadsTheNewestVersionOfItsTenant`, `TestNoPublishedACLRefusesUserWrites` |
| 3a | Plan once per request: for each policy granting the op, expand refs, check caps, fold the caller's leaves (`member_of`, `self`, `my_groups`; `under` after `ResolveUnder` binds U). A policy that fails is **voided**: it grants nothing and adds one to `authz_policy_invalid_total{entity_type}` | `plan()` (`plan.go`) | D5: invalid grants nothing; NULL makes a leaf false | `TestPlanInvalidVoidsThePolicy`, `TestReadPredicateCountsVoidedOnce` |
| 3b | Read one record: `ACL.CanRead` -> `Allows(pol, p, read, row)`; shares loaded pair-matched by `SharesFor` | `aclstore.go`, `acl.go` | Unreadable is the same 404 as missing | `TestAllows`, `TestACLCanRead`, `TestSharesMatchOnKindAndID` |
| 3c | Write: `ACL.CanWrite(before, after, written fields)`; both rows must be in write scope, then each field the caller wrote must be covered on each side ([write fields](#write-fields-adr-010-a7)) | `aclstore.go`, `writefields.go` | A write cannot move a record out of scope; 403 before 422 | `TestACLCanWrite`, `TestWriteScopeIsEnforcedBeforeAndAfter`, `TestCheckWrite` |
| 3d | List: `ReadPredicate` renders the same plan as SQL inside the query, as branches (one index each) up to the SP-2 threshold, else as one `CompileRead` predicate | `acl.go` | I5: ACL inside the query, Go and SQL agree | `TestCompileReadAgreesWithAllows`, `TestReadBranchesThreshold`, `TestReadBranchesFormat1Golden`, `TestI5Agreement`, `TestI5Format2Agreement`, `TestI5Format1ConvertedMatchesS10`, `TestI5SharedWithIsPairMatched` |
| 4 | Explain: the target user's decision with the same plan: the granting `policy`, a `trace` of each named condition reached, voided policies as `invalid`, and only the masked fields the asking admin may read | `authz.Explain`, `authz.PrincipalOf` (`explain.go`) | The explainer cannot disagree with enforcement | `TestExplainMatchesTheEnforcementOnState`, `TestExplainPolicyTraceAndInvalid`, `TestExplainNeverListsAFieldTheAdminCannotRead`, `TestExplainWithNoPolicyDeniesAtVersionZero` |

## The SP-2 branch threshold (ADR-010 D6)

A list query answers each branch from its own index and merges them, which
is fast when one branch is heavy. Branch `i` repeats the negation of the
branches before it, so the SQL text and its planning time grow with the
square of the branch count. SP-2 (TICK-933, `docs/data/acl-format2-caps.md`)
measured the crossover:

- **Threshold: 16 branches in total** across a document's read policies,
  `maxReadBranches` in `internal/authz/acl.go`. TICK-1004 exports it so
  `tools/acceptance/acld6` stops keeping its own copy.
- **At most 16:** `ReadBranches` returns one branch per disjunct and the list
  query uses them.
- **Above 16:** `ReadBranches` returns no branch, the caller falls back to
  the single `CompileRead` predicate (the slower OR form, same rows), and
  `authz_read_branches_fallback_total{entity_type}` goes up by one.
  `ReadPredicate` plans once, so a fallback and a voided policy are each
  counted once per request. Both counters carry the entity type key, never a
  tenant id.
- **`ReadBranchBound(doc)`** (`branchbound.go`) is the most branches a
  document can give any caller, following every shape a node can fold to.
  The D6 check (`tools/acceptance/acld6`, run by the S30 kit) compares it with
  the threshold for each tenant's newest document. On the S30 fresh stack the
  maximum is 4.

`authz_read_branches_fallback_total` should stay at zero; a rise means a
tenant's document lists more than 16 read branches and its lists use the
slower form. `authz_policy_invalid_total` above zero fires the
`AuthzPolicyInvalid` alert ([observability](../operations/observability.md)).

## `caller: my_groups` with one group (ADR-010-E3, S21 story branch)

On `TICK-739/filterable-fields` (TICK-1084), not yet on `main`, the SQL text
of `caller: my_groups` depends on how many groups the caller has
([ADR-010-E3](../adr/adr-010-e3.md), CI-6 rewrite (c)):

| Caller's groups | Renders | Why |
|---|---|---|
| none | false (fail-closed, unchanged) | D5: a caller value that is empty grants nothing |
| exactly one | `assignment_group_id = $n::uuid`, a `uuid.UUID` argument | PG 16 reads `records_list_group` in order for a scalar `=`, so the band (ii) page reads a page of rows, not the whole group (0.99 ms instead of 61.3 ms, TICK-1049) |
| two or more | `assignment_group_id = ANY($n::uuid[])` (unchanged, E3-2) | |

Literal lists stay `= ANY`, and `record_shares` is unchanged. The rewrite
applies everywhere the condition renders (`CompileRead` and `ReadBranches`),
with the same visible rows and order (E3-4). The golden normalizes only this
rewrite (E3-3).

**Deferred: multi-group callers (TICK-1089, backlog).** For two or more groups
the `= ANY` form can still read every row of every group and sort: 33–45 ms
single-client on TICK-1084's fixture, over A2's 20.6 ms page assumption
(`AR-TICK-1085-01`). The proposed fix renders one scalar branch per group in
`ReadBranches` and needs a CI-6 erratum (ADR-010-E4) first. **Trigger:** a
seeded or onboarded tenant whose agents belong to more than one assignment
group and list through band (ii), or a fresh-stack cell with a multi-group
caller whose page statement exceeds 20.6 ms or whose list p95 exceeds 350 ms.

## The under leaf (S31)

`{"under": {"of": "caller"}}` holds when the record's `org_unit_id` is at or
below one of the caller's org units; `{"under": {"of": [ids]}}` when it is at
or below one of the listed units. Those start units are **U**. Both
renderings read `org_unit_closure` ([Org units](../database/org-units.md)):
Go never builds the subtree, and no request walks the tree. Normative note:
`docs/architecture/access-under-leaf.md`; decision: ADR-010 D7 as amended by
[ADR-010-A2](../adr/adr-010-a2.md).

- **Resolve first.** `authz.ResolveUnder` runs before `Allows`, `CompileRead`
  or `ReadList`, and inside `TestPolicyRef` (a workflow policy test, TICK-1114), in one statement: the caller's units, and for one record
  the rows' ancestors in U. A policy whose `under` was not resolved for the
  principal is voided as `under_unresolved` (fails closed, counted in
  `authz_policy_invalid_total`). U is made `DISTINCT` and canonical on every
  request.
- **One record** (`Allows`): one closure primary-key `EXISTS`.
- **NULL and tombstones.** A record with no unit is never under anything, so
  `not under` is true for it. A tombstoned unit, and every unit below it, has
  no closure row and is outside every region. A caller with no units gets
  `under caller` false.

### The list page: C3, W0 or R (ADR-010-A2 A2-5, A2-5a, A2-9; ADR-010-A3; ADR-010-A4)

A list's region term (an `under` leaf, or an `all` with one as a child)
picks its SQL shape per request. The shape changes the SQL text only, never
the rows (A2-6, A3-4): every shape computes the predicate `Allows` computes,
so a wrong estimate or probe count costs time, never rows.

**Which leaves are probed.** Only an `under` leaf that drives a term of the
list is probed and gets a shape. A leaf that drives no term, for example a
`not under` leaf alone in its branch, keeps A2's text (TICK-1139). So "per
surviving `under` leaf" in A3-2 means per leaf that drives a term.

```mermaid
flowchart TD
    L[list request: ResolveUnder, then ChooseListShapes] --> T{an under leaf drives a term?}
    T -- no --> X[no probe, no estimate read; A2's text]
    T -- yes --> E["read N̂_e from entity_record_estimates<br/>K* = clamp(0.8 × √(page × N̂_e), 1000, 20000)<br/>no row: K* = 1000"]
    E --> RA{"row exists and N̂_e ≤ K*? (A2-5a)"}
    RA -- yes --> W2["page W0, count W0, no probe"]
    RA -- no --> KN{"N̂_e known and N̂_e ≤ α·U_cert (about 33,400)?"}
    KN -- "no (no row, or a large type)" --> P["P3 alone: records under the canonical distinct U, capped at K* + 1"]
    KN -- yes --> FP{"folded probe: closure count n,<br/>stopped at U_hash = 20,222"}
    FP -- "⌈N̂_e/α⌉ ≤ n < U_hash" --> R["R: page and count read the type's records,<br/>hashed closure set"]
    FP -- "n < ⌈N̂_e/α⌉, or n = U_hash (P3 in the same statement)" --> M
    P --> M{m ≤ K*?}
    M -- yes --> C3["page C3: MATERIALIZED CTE, then sort; count CC"]
    M -- no --> W0["page W0: sort-index walk with a closure probe per row; count CC"]
    P -. error .-> F[500, never another shape]
    FP -. "error, or no P3 value off the R path" .-> F
```

| Statement | What it does |
|---|---|
| P3, the probe | Counts the type's records under U, stopping at K\* + 1. With eligible filters the same statement also counts their matches (driver F, below) |
| Folded probe (A3-2 step 4) | One statement: counts the closure rows of U, stopping at U_hash, and computes P3 only in the `ELSE` of a `CASE`, so P3 never executes on an R path (`FoldedProbeStatement`) |
| C3 page | Reads the region's records into a `MATERIALIZED` CTE, then sorts and takes the page. Chosen when m ≤ K\* |
| W0 page | Walks the sort index and probes the closure primary key for each row (`OFFSET 0` SubPlan). Chosen above K\*, and for a rare type (A2-5a) |
| CC count | The region term's count under C3 and W0, except under A2-5a: the units of U not below another unit of U, then each unit's closure, then at most 1,001 records (`TotalCap` + 1) |
| R page and count (A3-1) | `((r.org_unit_id IN (SELECT descendant_id FROM org_unit_closure WHERE tenant_id = $t AND ancestor_id = ANY($U))) IS TRUE)`. The page walks `records_list_updated` in order; the count keeps the 1,001 cap and has no closure driver and no `MATERIALIZED` CTE |

**The selector, in order** (A3-2, `ChooseListShapes` and `probeLeaf` in
`internal/authz/shape.go`), for each leaf that drives a term:

1. **A2-5a first.** N̂_e ≤ K\*: W0 for the page and the count, no probe.
2. **No estimate row:** never R. P3 runs as in A2.
3. **N̂_e > α · U_cert** (about 33,400): R is impossible, so P3 runs alone and
   the closure count is skipped. The ticket type at bench scale (N̂_e
   400,000) never pays it.
4. **Otherwise the folded probe.** R when ⌈N̂_e/α⌉ ≤ n < U_hash. Otherwise
   P3's value, computed in the same statement, picks C3 or W0 and the count
   stays CC, exactly as in A2. A subtree of U_hash units or more never gets R,
   so R never runs without its hashed closure set.

### The count under a selective text filter: driver F (ADR-010-A5)

When a list filters on one value of a text field, a leaf's **count** can be
driven by the records holding that value instead of by the units. The page,
the rows, the total and the count budget do not change.

- **Eligible filter (A5-1).** A field stored in `rfv_text`, compared with `eq`
  (or `in` with one value), with no open ADR-009 backfill window on it, after
  the masked-field gate. The route resolves the window before the probe.
- **Probe (A5-4, A5-5).** The same single statement also returns, for the first
  three eligible filters by field id, `f_i` capped at 2,501; f is the smallest
  and i\* its filter (a tie picks the lower field id). When f ≤ F\*, P3 is
  capped at max(K\*, 12,500) + 1 and gives m′; P3 is skipped only on an R path
  with f > F\*.
- **Selector (A5-3), per leaf, after A3.** F iff f ≤ F\* = 2,500,
  γ·f ≤ m′ (γ = 5) and m′ ≥ 5,000 (γ·T_min, T_min = K\*'s floor). F also
  replaces an R count. A rare type (A2-5a) runs no probe and never gets F.
- **Count shape per leaf.** CC, R or F (`ListShapes`).
- **The text (A5-2).** `SELECT DISTINCT record_id` of i\*'s value, then a
  `LATERAL` read of each record that meets the arm's whole condition, its
  region leaf as W0. The inner `LIMIT 1001` is the fence that keeps
  `records` on the inner side of the nested loop. The inner read needs custom
  plans (`plan_cache_mode` on `nava_app`, A5-R2).

**Computed constants, not settings** (A3-3). Like K\*, they guard a budget
every tenant shares, so no tenant or operator sets them:

| Constant | Value | Where it comes from |
|---|---|---|
| α (`alpha`) | 3.3 | Where R and A2 cost the same on `bench_conc` (SP-1f, TICK-1092): N̂_e = α·\|S\| |
| U_cert (`uCert`) | 10,111 | The certified unit count (A2-7), the threshold of `GroupsyncOrgUnitsAboveCertified`; one test keeps the two equal |
| U_hash (`uHash`) | 20,222 = 2·U_cert | The largest subtree, exclusive, for which R runs. The CI plan test pins `hashed SubPlan` at 10,111 and 20,222 units |
| F\* (`FStar`) | 2,500 | The most matches F drives (A5-3); f is counted up to 2,501. SP-1h's largest f under 30 ms was 4,000; a 3,033-unit caller with spread tickets reads 30.8 ms there |
| γ (`gamma`) | 5 | One F match costs about five CC tickets (A5-3) |
| T_min (`tMin`) | 1,000 = `KStarMin` | With m′ ≥ γ·T_min, the threshold timing can reveal never drops below 1,000 records; a test keeps the two equal |

**Why R.** Under A2 the region term starts from the units, so a
*concentrated* type (few records under S, many elsewhere) still visits every
unit of S, at 3.4 to 5.9 µs per unit. R starts from the type's records and
keeps those whose unit is in S, so its cost follows the type's size, not the
subtree's. `IS TRUE` stops PostgreSQL from pulling the sublink up into a
semi-join, which would let the planner drive the term from the units again.
R has no `org_unit_id IS NOT NULL` conjunct: `NULL IN (…)` is NULL and `IS
TRUE` makes it false, so `not under` stays true for a record with no unit.

**The R count's plan (ADR-010-A4).** Since TICK-1158 (PR #930),
`records_list_updated` holds `org_unit_id` as an `INCLUDE` column
([Records](../database/records.md)). R's count text is unchanged, and:

- **An un-negated R count is an Index Only Scan** of `records_list_updated`,
  filter `(hashed SubPlan 1) IS TRUE`. Its range starts at `tenant_id`, so
  it reads at most the calling tenant's index entries of the type (N̂_e,
  which the selector caps at about 33,400) plus visibility-map pages, and no
  row of another tenant (A4-8). CI-3 and CI-4 pin this
  (`TestUnderListRecordsPlans`, `TestUnderListRecordsCountCovered`).
- **The page arm is unchanged** (A4-3): it reads every column, so it stays an
  `Index Scan` of `records_list_updated`.
- **What still plans as before A4.** A filter the index does not hold
  (`state IN (…)`, a data filter, A4-R2), and an R arm that follows another
  policy branch, whose negation names a column the index does not hold, such
  as `requester_id` (A4-R5). Those read the heap and keep the old plan choice,
  a Seq Scan included.
- **Without the covering index the plan was not stable** (A3-R2, TICK-1143).
  Whether the unordered R count was a Seq Scan of the whole table, a read of
  `records_org_unit` or of the type's slice depended on the table's rows
  against N̂_e and on the calling tenant's share of the table, with several
  cells near a cost tie. A4 removed that dependence for the unfiltered count.
- **The A4-4 fallback did not fire.** Every CI pin showed an Index Only Scan,
  so no `ORDER BY` was added to the count (TICK-1158).
- **The visibility map matters.** The Index Only Scan stays cheap only while
  `records` is mostly all-visible. Where autovacuum lags, the planner costs
  heap fetches and can return to the old plan class (A3-R2 trigger 4).
- **Generic plans (A2-R4 as reworded by A4-7).** R's count plans with the
  statement's values (`QueryExecModeExec`; `plan_cache_mode =
  force_custom_plan` on `nava_app`, `db/grants.yaml`). Before A4, under
  `force_generic_plan` the count was a Seq Scan in four of five measured
  cells. With A4 the generic plan is reported by CI-8, not pinned; TICK-1158
  reported an Index Only Scan. A change to cached or prepared statements
  re-runs the plan test under `force_generic_plan`.

**The rerun after A3** (TICK-1105, 2026-11-29): every row passes 150 ms p95;
the worst is 124.73 ms (250k wide world, m = 0, agents). A2-R6 is closed.
R can still cost up to +32 ms p95 over A2 below the α ratio when the regional
arm matches nothing (A3-R1, accepted as margin). Results:
[Benchmarks](../benchmarks/index.md).

- **K\*** = clamp(0.8 × √(page × N̂_e), 1,000, 20,000), about 3,600 at bench
  scale. N̂_e is the tenant's live-record estimate for the type, refreshed
  hourly ([Record estimates](../database/record-estimates.md)). No row means
  K\* = 1,000 and the probe runs.
- **Rare-type shortcut (A2-5a).** A type with N̂_e ≤ K\* skips the probe and
  uses W0 for both the page and the count.
- **Bounded probes.** One probe per distinct region leaf of the plan, so at
  most 16 (`ReadBranchThreshold`) per list, each of at most 20,001 records,
  plus one lookup per live unit under U (about 10 µs each, no cap). Where R is
  possible the folded probe adds a closure count of at most 20,222 rows
  (about 5.5 ms off the R path, about 11 ms at worst on it). Security's
  finding on that load is deferred with a trigger (`AR-S31-05`,
  [decision](../../../delivery/decisions/2026-11-25-s31-probe-load-deferred.md)).
- **Fail closed.** A probe error, or no P3 value when R is not chosen,
  returns 500. There is no fallback shape.
- **Nothing leaks.** The shape, the probe count, the closure count n, R's
  cap, K\*, N̂_e, α and U_cert reach no response, header, application log
  line or error text. Every statement binds the transaction's tenant, the
  value set in `app.tenant_id`. Within one tenant, page latency can still
  show which shape was chosen: whether more than K\* records sit under U,
  whether N̂_e exceeds α·U_cert, whether S has at least ⌈N̂_e/α⌉ units, and
  whether S has at least 20,222 units (`AR-TICK-1040-01`). A count read by a
  Seq Scan can also take time over other tenants' rows (`AR-TICK-1143-01`).
- **Metrics** (no tenant label): `authz_under_list_shape_total{shape}`, with
  `shape` `c3`, `walk` (A2-5a counts as `walk`), `records` (R); a term
  whose count is F is also counted as `filter`, `authz_under_filter_probe_total{outcome}`, and the
  histogram `authz_under_probe_seconds`, which also covers the folded probe.
- **No size cap.** The old 10,000-unit `MaxUnderSet`, its 500
  `access_scope_too_large` and `authz_under_set_too_large_total` are gone
  (TICK-1034). The tree is certified to 10,111 live units per tenant; above
  that `GroupsyncOrgUnitsAboveCertified` fires, and group sync never refuses
  a sync ([nava-groupsync](nava-groupsync.md)).

**Operations note (TICK-1036 security review).** A slow P3 probe's SQL text
includes `LIMIT K*+1`, and the folded probe's binds carry R's cap and U_hash. Keep `log_min_duration_statement` and `auto_explain`
off for the app role, and never ship the PostgreSQL server log anywhere a
tenant can read it. A cancelled or failed probe is logged whatever these
settings are (`log_min_error_statement` defaults to `error`), so the log rule
is the one that must hold.

### Publish checks for under

| Check | Answer |
|---|---|
| A listed unit is another tenant's, tombstoned or unknown | `422 foreign_id` at `.../under/of/<i>`, the id not echoed |
| More than 4 distinct U in one policy, refs expanded | `422 under_sets_exceeded` at `/rules/policies/<i>` |
| One `of` lists a unit twice | `422 under_duplicate_id` at each repeat's `.../under/of/<i>` (A2-8) |
| One `of` lists a unit and one of its ancestors | `422 under_nested` at that leaf's `.../under/of` |

The database `CHECK` repeats `under_sets_exceeded`; the trigger
`acl_versions_tenant_ids` repeats `foreign_id`.
`under_nested` has no database backstop: it reads the closure, which a
`CHECK` cannot.

**Freshness.** The closure is as current as the last group sync. Until it
runs, a tombstoned or moved unit still grants its old subtree (ADR-010 R3).

## The op `internal`: work notes (S12, story branch)

On `TICK-338/comments-notes-links`, not yet on `main` (TICK-902; S12 D-3-22
= PLAN-003 D-3-30). A rule's `ops` may hold `read`, `write` and now
`internal` (`authz.OpInternal`; `authz.ValidOp` is the one list, mirrored by
the database check, see [Access control and
masks](../database/acl.md#the-op-internal-s12)). `internal` lets the rule's
subject read and add work notes on the records it matches. It is planned like
any op: `plan(pol, p, OpInternal)`, so a policy that does not name it grants
nothing, and a voided policy grants nothing (fail closed). An outside user
never holds `internal`, whatever a policy says (S69,
`TestCanInternalRefusesAnOutsideUser`).

| Where | What |
|---|---|
| `ACL.CanInternal(ctx, tx, p, entity, row)` (`caninternal.go`) | The one-record check behind adding a work note and reading work notes: `nil` or `ErrForbidden`. A principal of another tenant is `ErrForbidden`. `under` is resolved first, as for `CanRead`. It is its own interface, `authz.InternalChecker`, so `Authorizer` keeps its shape; a pipeline whose authorizer lacks it refuses every work note (`TestAnAuthorizerWithoutTheInternalCheckRefusesWorkNotes`). |
| `authz.CompileOp(pol, p, op, alias, argBase)` (`acl.go`) | `CompileRead` generalised to any op. The I5 agreement suite runs `CompileOp(internal)` against `Allows(internal)` on the same generated policies, principals and records (`I5 agreement, op internal`). |
| `authz.Explain` | Also reports `internal`: whether the target user may read and add work notes on the record, by the same `Allows` (`explainAccess` response field `internal`). |
| `onboard.DefaultIncidentRules` | Grants `internal` to the admins rule and the service-desk rule, never to a requester rule. Tenants onboarded before S12 get it only when an admin republishes the ACL. |

## The op `transition` (S50)

Delivered by [S50](../stories/s50.md) (TICK-1404,
[ADR-010-A6](../adr/adr-010-a6.md)). A `transition` policy lets its subject
move a matching record into one of the states in its `to` list, and nothing
else. It exists because `write` was the only right that allowed a status
change, and `write` also allows editing every unmasked field.

- **The "from" side** is the policy's condition, tested on the row **before**
  the change. `requester` is the stored `requester_id`, never a value in the
  request.
- **Allow-only.** It adds one way to change the state. It takes nothing from a
  `write` holder, and never satisfies `write`, so `patchRecord` is unchanged.
- **The state model still decides.** A rule whose `to` names a state the type
  can no longer reach grants nothing.
- **Used only by** the [transitions routes](core-write-pipeline.md#transitions-the-state-only-update-s50).

| Where | What |
|---|---|
| `authz.AllowsTo(pol, p, row, to)` (`acl.go`) | The one decision. `to` is an input, so plain `Allows(transition)` always denies: it has no target to check |
| `ACL.CanTransition` (`cantransition.go`) | The check the pipeline calls: `nil` or `ErrForbidden`. Another tenant's principal is `ErrForbidden`; `under` is resolved against the row first. It is its own interface, `authz.TransitionChecker`; an authorizer without it grants moves only through `write` |
| `toProblem` (`policycheck.go`) | The one pairing rule: `transition` is a policy's **only** op and has a non-empty `to`; no other policy has one. The publish check refuses a bad pair with `422`, and the planner **voids** a stored one |
| `CheckTargets` | At publish, every `to` must be a state of the type's published model, else `unknown_state`. In a coupled publish it is checked against the definition being published |
| `CompileOp(transition)` | Always `false`: Go only, no SQL form. No list can ask "which records may I reopen", and the Go/SQL agreement tests leave the op out on purpose (A6-6) |

`to` entries count toward the 128-leaf caps. A `transition` policy changes no
answer of `read`, `write` or `internal` (`TestI5TransitionRulesChangeNoOtherOp`).

**The default incident rules** (`onboard.DefaultIncidentRules`) gain two, both
for the requester:

| Rule | From | To |
|---|---|---|
| `default-requester-reopen` | `resolved` | `in_progress` |
| `default-requester-cancel` | `new`, `in_progress` | `cancelled` |

They go only to a tenant with no incident rules yet (`PublishIfNone`). On an
incident type with no `cancelled` state the Cancel rule is left out, because
an unknown target would make the whole default refused
(`WithoutUnreachableTransitions`).

## Write fields (ADR-010-A7)

Delivered by TICK-1550 ([ADR-010-A7](../adr/adr-010-a7.md)). A policy that
grants `write` may carry `fields`, the top-level properties it lets its subject
write. With no `fields` it covers every property, as before. It exists because
`write` on the requester's own `new` incident let them set the assignee, team
and priority and skip triage, and a mask cannot stop that: a mask never matches
"the requester", and it would also hide the field from them.

```json
{"name": "own_new", "ops": ["read", "write"], "fields": ["short_description", "description"],
 "when": {"all": [{"ref": "is_requester"}, {"cmp": {"column": "state", "op": "eq", "values": ["new"]}}]}}
```

```mermaid
flowchart TD
    A["CanWrite(before row, after row, written fields)"] --> B{"each row admitted<br/>by some write policy?"}
    B -- no --> F["ErrForbidden, 403"]
    B -- yes --> C{"each written field: on each row,<br/>some policy admitting that row<br/>lists it or has no fields?"}
    C -- no --> N["*ErrFieldNotWritable, 422<br/>names the uncovered fields"]
    C -- yes --> OK[allowed]
```

- **Write only.** `fields` limits `write` and nothing else. It is never part of
  the row check, of a read or of SQL: `Allows`, `CompileRead` and `CompileOp`
  answer byte for byte the same with and without it (A7-4). No list query sees it.
- **Per-side union coverage (A7-2).** Every written field must be covered by
  some write policy that admits the after row and, on an update, by some write
  policy that admits the before row. Each side is a union, so adding a policy
  never turns an allowed write into a refusal: the rule stays allow-only.
- **403 before 422 (A7-3).** The row check runs first. A caller with no write
  on the record gets `403 forbidden` and learns nothing from the field check;
  an uncovered field is `422 field_not_writable` naming it.
- **Placed before the unique and group lookups.** `CanWrite` decides before the unique checks,
  the group lookup and every write, so the 422 is the same for a real group id
  of another tenant and a random UUID. A refusal writes no record, audit or
  outbox row.
- **Written fields are the caller's.** `callerWrites` (pipeline) takes every
  key sent on a create, before the defaults, and on an update every key of the
  patch whose value differs from the stored one. A default, the requester
  filled in for the caller, or any other server-made change is not a written
  field.
- **Transitions.** Moving a record through `write` writes the state property,
  so a policy whose `fields` omits `state` does not move it. A `transition`
  rule has no `fields` and is unaffected.
- **Masks stay separate.** The mask check (`CanWriteFields`) runs earlier, and
  both must pass. See [core-masks](core-masks.md).

| Where | What |
|---|---|
| `checkWrite` (`writefields.go`) | The one decision: rows first, then per-side coverage; returns `ErrForbidden` or `*ErrFieldNotWritable{Fields}` |
| `fieldsProblem` (`policycheck.go`) | The publish check refuses, and the planner **voids**, `fields` on a policy without `write` (`value`), an empty list (`empty`) or a repeated name (`duplicate`). The route and onboarding also refuse a name that is not a top-level schema property (`field`) |
| `authz.WritableFields` | What `GET .../capabilities` reports as `writable`: the masks' answer cut to what the caller's `write` policies list (A7-6). A hint for a screen, not a check |
| `PolicyStore.LimitWriteFields` (`upgrade.go`) | Publishes the next version with `fields` added to one named policy; used only by `reconcile-default-acl` ([nava-onboard](nava-onboard.md#default-access-rules-and-reconcile-default-acl)) |
| `acl_versions_rules_check` | The database repeats the grammar checks ([database](../database/acl.md#write-fields-adr-010-a7)) |

**The default incident rules** (`onboard.DefaultIncidentRules`, A7-7):
`default-requester-new` now has `fields: ["short_description", "description"]`.
Only the admins and the service desk write the other incident fields; Reopen
and Cancel are unchanged. A tenant whose admin published their own incident
rules keeps the old behaviour until the admin adds `fields`.

**One list for create and update.** `writable` does not say which side it is
for, so a form may offer a field the server then refuses. The default rules do
this for a service-desk member creating a ticket with no assignment group: they
write it only as its requester. So the create forms leave out defaults the user
did not change, and show the `422` on the field
([ADR-010-E5](../adr/adr-010-e5.md)). The server is unchanged: a default sent
explicitly is still refused.

**Upgrade order.** A `nava-core` from before TICK-1550 cannot read a stored
document with `fields` and fails closed on it, so upgrade every `nava-core`
before running `reconcile-default-acl`.

## Two-person approval (S53)

Story [S53](../stories/s53.md), [ADR-012-A1](../adr/adr-012-a1.md) A1-6 to
A1-8 and A1-12. Routes: [Access API](access-api.md#two-person-approval-s53).
Tables: [database](../database/acl.md#change-requests-accesschangerequest-s53).
Data note: [`docs/data/access-change-request.md`](../../../data/access-change-request.md).

### The classifier: `ClassifyChange` (`classify.go`)

`authz.ClassifyChange(old, new)` answers `initial`, `narrowing` or
`widening`, with every reason when widening. It reads no data and **fails
closed**: a change is narrowing only when that is provable, and anything it
cannot decide is `widening` with reason `undecidable` (also when a document's
refs expand past its node budget). Narrowing means every new policy granting an
op matches an old one granting it with the same or a stricter `when` (same
expanded tree, or `all[old, extra…]`), with ops, `to` states and subjects each a
subset; and every old mask on a field is still covered by a new mask whose
`read` and `write` are subsets. A masked property that the new document drops is
widening. Documents are compared in canonical `Prepare` form, format 1 decoded
first, refs expanded, policies matched by content, not by name.

The reasons (`policy_added`, `op_added`, `condition_relaxed`,
`transition_to_added`, `subject_added`, `mask_removed`, `mask_relaxed`,
`mask_property_dropped`, `undecidable`) carry a pointer into the new document
and never an id or a value. `ClassifyDraft` (`impact.go`) is the same classifier
against the published version, for the dry run.

Tests: `TestClassifyIsSound` (a soundness property: no change classified
narrowing grants any principal anything more), `FuzzClassifyChange`,
`TestClassifyFailsClosed`, and `TestSPA1ClassifierFalsePositives` (spike SP-A1:
how often an equivalent rewrite is called widening).

### The gate in `publishRaw` (`publish.go`, `twoperson.go`)

`publishRaw` holds the only insert into `acl_versions`. Every publish path
reaches it after the type's row lock: `PUT …/access` (also the coupled publish),
`PublishIfNone` (onboarding), `LimitWriteFields` (the reconcile command) and the
test seam. `TestAccessVersionsAreInsertedBehindTheGate` checks that no other
code inserts.

```mermaid
flowchart TD
    P["publishRaw, under the type's lock"] --> V{"has the type a version?"}
    V -- no --> I["insert the version and its audit entry"]
    V -- yes --> C{"ClassifyChange against the newest version"}
    C -- narrowing --> I
    C -- widening --> S{"tenants.access_two_person?"}
    S -- off --> I
    S -- on --> A{"an approval of this request,<br/>same definition, version and bytes?"}
    A -- yes --> I
    A -- no --> R["SecondApprovalError with the reasons:<br/>409 second_approval_required, nothing written"]
```

The approval reaches `publishRaw` in an unexported field that only the approve
path sets, so no caller can pass a bypass. Test fixtures that publish widening
versions turn the rule off as the superuser (`acltest.TwoPersonOff`).

### Change requests (`changerequest.go`)

| Operation | Checks | Errors |
|---|---|---|
| `CreateChangeRequest` | No AI run; tenant admin; a person; base version is the newest; ids are the tenant's; the change widens | `ErrAIRunNotAccepted`, `ErrForbidden`, `ErrRequesterNotUser`, conflict, `InvalidPolicyError`, `ErrNotWidening` |
| `ApproveChangeRequest` | Lock the request, then the type. No AI run; a person; on a first-party client ([ADR-012-E7](../adr/adr-012-e7.md)); tenant admin; not the requester; separate. Pending, not expired, not stale. The stored policy checked again, same bytes, still widening. Then publish with `published_by` the approver. | `ErrNoChangeRequest`, `ErrAIRunNotAccepted`, `ErrApproverNotUser`, `ErrApproverClient`, `ErrForbidden`, `ErrApproverIsRequester`, `ErrApproverNotSeparate`, `ErrRequestDecided`, `ErrRequestExpired`, `ErrRequestStale`, `InvalidPolicyError`, `ErrNotWidening` |
| `RejectChangeRequest` | Lock; tenant admin; pending | `ErrNoChangeRequest`, `ErrForbidden`, `ErrRequestDecided` |
| `WithdrawChangeRequest` | Lock; the requester; pending | `ErrNoChangeRequest`, `ErrNotRequester`, `ErrRequestDecided` |

**Separate** means the approver and the requester are both users (not
integrations), share no email (compared without case and surrounding space),
share no federated identity (provider and user id), and the approver's admin
membership (`group_members.added_at`) is older than the request. Unknown is
refused: a missing email on either side, a NULL `added_at` or NULL
`federated_links`, or a link to a common provider with no user id. All of it is
read at approval, so a request can wait until a missing email is set and group
sync has run.

The route adds the checks that need the type's definition (mask fields,
policy fields, transition targets, the number-format coupling), in the same
transaction, for a filing and an approval as for a `PUT`. The request is marked
approved before its version is published, so the caller must roll back on any
error; `tenancy.InTenantTx` does.

A setting request (`kind = 'setting'`) is approved under the same checks and
sets `tenants.access_two_person` instead of publishing; the database guard
refuses turning the rule off any other way
([guard](../database/acl.md#the-guard-on-tenantsaccesstwoperson)).

## The dry run (S53)

`POST …/access:evaluate` (ADR-012-A1 A1-9, TICK-1421,
`internal/server/access_evaluate.go`, `internal/authz/impact.go`) runs the
publish route's checks on a draft and, when there are no problems, classifies it
and counts its impact. The normative text is
[record-acl.md, "The dry run"](../../../architecture/record-acl.md#the-dry-run-adr-012-a1-a1-9-tick-1421).

```mermaid
flowchart LR
  D[draft document, masks] --> C[the publish route's checks]
  C -- any problem --> P[200 problems, no counts]
  C -- none --> K[ClassifyDraft]
  C -- none --> S[membership sets from principals and group_members]
  S --> F[fold the planner once per set, for the published version and the draft]
  K --> R[200 classification and impact]
  F --> R
```

- **Who is counted:** the tenant's users, disabled ones included; integrations
  are left out, even when a policy names one.
- **Sets** (`ReadImpactSets`): users are grouped by their direct memberships
  projected onto the groups either version names, the predicate `principalSQL`
  uses. A user either version names is folded alone. Each set is folded once
  per version (`Fold`) to `all`, `conditional` or `none` per op; masks include
  the computed category masks (ADR-015 D7). The plan is a probe plan, so
  `under` is always conditional.
- **Above 256 sets** (`DefaultImpactSets`) each named group is folded as if it
  were the user's only one, and the answer says `approximate` (ADR-012-A1 R10).
- **One at a time** per tenant and replica (`dryRunSlots`, in memory), taken
  after the admin check: a second call is 429. The fold runs after the
  transaction and stops when the request is cancelled. Accepted risk
  `AR-TICK-1421-01`; budget 2 s p95 in `docs/budgets.md`.

## The explainer and masked fields (S53)

`authz.ReadsMaskedField` (`explain.go`, A1-10) reports whether the read or
`internal` decision the explainer would give tests a column mapped from a
property masked from the asking admin, counting named conditions folded out of
the tree. When it does, `GET /access/explain` answers `400 masked_field` with
no decision, no trace and no field named: an allow or deny would tell the admin
one bit of the hidden value per call. `TestReadsMaskedFieldCoversTheTrace`
covers it.

## Outside users: the own-tickets floor (S69)

Built by [S69](../stories/s69.md) (TICK-1513, TICK-1514;
[ADR-017](../adr/adr-017.md) D8 and D9). An outside user
(`principals.kind = 'external'`) sees only tickets they requested, whatever the
access document says. This **floor** is in the planner, not in the document, so
no administrator can switch it off.

| Caller's kind | What `plan()` returns |
|---|---|
| `user`, `integration` | the document's policies, as before |
| `system` (a workflow or tool; in memory only, never stored) | the same |
| `external` | `requester_id = me AND` each policy; nothing for `internal`, or without an id. For a guest also `created_by = me` ([below](#a-guests-floor-s72)) |
| unset or unknown | nothing |

```mermaid
flowchart LR
  D[policy document] --> P["plan(): fold each policy<br/>for the caller"]
  P --> K{kind}
  K -->|staff, system| R[renderings]
  K -->|external| F["floor: requester_id = me<br/>AND policy"] --> R
  K -->|unset, unknown| N[no policy]
```

- **It goes on before the planner looks for a policy that is always true.** So
  "everyone may read" never becomes "all rows" for an outside user.
- **A list is one term:** `requester_id = me AND (P1 OR P2 …)`, read through the
  index `records_list_requester`. No branches, no org-unit driver
  (`TestFloorRendersOneBranch`, `TestExternalListUsesTheRequesterIndex`).
- **Staff SQL is byte-identical** to before (`TestStaffSQLGolden`).
- **Go, SQL and an independent reference agree** (`TestI5FloorAgreement`). The
  test also breaks the floor in two ways on every CI run and must catch both.

### A guest's floor (S72)

Built by [S72](../stories/s72.md) (TICK-1724, [ADR-017-E4](../adr/adr-017-e4.md) E4-1). Staff can name a guest as the requester of other tickets, but a guest's code opens only the one they raised.

| Sign-in method | Floor |
|---|---|
| `email`, `oidc` (a customer) | `requester_id = me` |
| `guest`, none, or one the code doesn't know | `requester_id = me AND created_by = me` |

- **A forgotten method shows less, never more.** Callers built without a session, such as the access explainer's, read the method from `external_identity` (`TestPolicyRefKeepsTheGuestFloor`).
- **The two conditions are one marked unit.** Moved apart, `created_by` ends up inside the OR of the rules, and the list shows a guest tickets that opening them refuses (`TestGuestFloorListAgreesWithOpening`, in every rule order).
- **Customers' SQL didn't change** (`TestCustomerSQLGolden`). A tenant's own rules can't name `created_by` (`TestRulesCannotNameCreatedBy`).

### Types and fields

On top of the floor, an outside user gets only what the tenant listed in
[`external_access_settings`](../database/identity.md#outside-users-s69), read on
every request.

| Rule | Where |
|---|---|
| A field is readable (writable) only when it is on the type's `read` (`write`) list **and** every mask admits the caller. Reads, filters, sorts, writes, capabilities and history all follow | `authz.Readable`, `authz.Writable`, `BindExternal` |
| The assignee and the assignment group are never readable or writable. The requester is never writable; a create sets it to the caller | `BindExternal` |
| `created_at`, `updated_at` and `number` name no person, so they are readable unless a mask hides them | `authz.SystemColumns` |
| A category field is hidden when its category selector is not on the read list | `BindExternal` |
| With no lists bound, nothing is readable or writable | `externalAdmits` |
| A type that is not listed, or any type while access is off, answers like an unknown type | `server.currentType` |
| A link to a ticket of a hidden type is dropped, as for a missing ticket | `ACL.CanRead` |
| An old ticket is shaped by its own version's fields, so a renamed assignee field stays hidden | `server.dropPeopleFields` |

**Fields keep the tenant's written order** in what an outside user gets of a type (S70, `TestOutsideVersionKeepsTheWrittenOrder`), so the support page's form follows it.

**`getEntityType` names no hidden field.** For an outside user the schema, fixed
columns, layout, categories and form schema keep only fields they may read or
write, and `schema_sha256` is the hash of what they get. `states` stays whole,
because it names states and moves, not fields (`server.outsideVersion`,
`metadata.VisibleSchema`).

What an outside user sees of history and of the people in it is on the
[write pipeline page](core-write-pipeline.md#person-ids-and-labels-s69).

## The node registry (ADR-010 D11)

`authz.Kinds()` lists every node kind with `SQLSafe` and `Available`.
`TestRegistryKindsAreRendered` fails a kind that is available but has no Go
rendering, SQL rendering or I5 generator coverage. Since S31 every kind,
`under` included, is both `SQLSafe` and `Available`.

## Errors

| Error | HTTP |
|---|---|
| request refused by the API middleware (body not a JSON object, no `Idempotency-Key`) | `400 validation_failed` |
| `rules` or `masks` over the byte limit | `422 invalid_access_policy`, `document_too_large` |
| not a tenant admin (`RequireTenantAdminTx`) | `403 forbidden` |
| unknown or foreign entity type, no published version (GET), unknown record or user (explain) | `404 not_found` (one body) |
| `If-Match` missing or `*` | `428 if_match_required` |
| `*authz.ConflictError` (stale `If-Match`) | `412 version_conflict` with the current `ETag` |
| `Decode` / `Prepare` / `CheckMaskFields` / `NotInTenant` problems, or a 23514 from `acl_versions` | `422 invalid_access_policy` with pointers ([codes](access-api.md#problem-codes)) |
| `authz.ErrNotVisible` on a record read | `404 not_found` |
| `authz.ErrForbidden` on a write | `403 forbidden` |
| `*authz.ErrFieldNotWritable` from `CanWrite` (a written field no matching `write` policy lists) | `422 field_not_writable`, one pointer per field |

## Notes

- There is no separate "compiler" stage: `CompileRead` and `ReadBranches`
  are the SQL rendering of the same plan `Allows` evaluates.

## Links

- Tables `acl_versions`, `record_shares`: [database section](../database/acl.md).
- Routes and problem codes: [Access API](access-api.md).
- Masks: [core-masks](core-masks.md). Where the pipeline calls the ACL:
  [core-write-pipeline](core-write-pipeline.md).
- Isolation and ACL guarantees: [security section](../security/09-acl-masks-read.md).
- Two-person approval and the dry run: [S53](../stories/s53.md), [ADR-012-A1](../adr/adr-012-a1.md).
