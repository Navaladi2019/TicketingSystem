---
title: "Access API: publish, read and explain an entity type's access"
section: system
status: delivered
normative: docs/architecture/access-document-format2.md
sources: [internal/server/access.go, internal/entitytypes/numbering.go, internal/authz/document.go, internal/authz/check.go, internal/authz/policycheck.go, internal/authz/explain.go, internal/platform/config/acl.go, api/openapi.bundled.yaml, docs/architecture/access-document-format2.md, docs/adr/ADR-010-A1-sp2-caps-size-cap-app-only-publish.md, internal/server/access_evaluate.go, internal/server/accessrequests.go, internal/server/twopersonsetting.go, internal/server/groups.go, internal/platform/apihttp/actions.go, api/paths/access-change-requests.yaml, api/paths/groups.yaml, docs/architecture/record-acl.md, docs/adr/ADR-012-A1-ai-drafted-access-two-person.md]
packages: [internal/server, internal/authz]
adrs: [ADR-010, ADR-010-A1, ADR-010-A2, ADR-010-A6, ADR-001, ADR-012-A1, ADR-012-E7]
stories: [S30, S10, S31, S19, S50, S53, S80]
invariants: [I5, I8, I1]
operations: [getEntityTypeAccess, putEntityTypeAccess, explainAccess, evaluateEntityTypeAccess, createAccessChangeRequest, createAccessSettingChangeRequest, listAccessChangeRequests, getAccessChangeRequest, approveAccessChangeRequest, rejectAccessChangeRequest, withdrawAccessChangeRequest, getTenantAccessTwoPerson, putTenantAccessTwoPerson, listGroups]
tables: [acl_versions, access_change_request]
tests: [TestPutAccessFormat2StoresAsSubmittedWithOneAuditEntry, TestPutAccessFormat1IsStoredAsFormat2, TestPutAccessFormat2ForeignIDsAreForeignID, TestPrepareRefusesTheFixture, TestPrepareCapsAreInclusive, TestPrepareByteLimitIsOnStoredTextAndOnMasks, TestPrepareFormat1OverTheChildCapIsChildCount, TestPrepareWarnsOnNotOverCallerLeaves, TestLoadACLMaxDocumentBytes, TestExplainPolicyTraceAndInvalid, TestS30Format2DenyTraceHasAFalseStep, TestS31UnderChecksUnitsAtTheRouteAndGrantsBySubtree, TestSplitCoupledLeavesAPlainACLBodyAlone, TestSplitCoupledTakesTheDefinitionAndFormatOut, TestSplitCoupledRefusals, TestMaskPublishCoupledWithADefinitionThatKeepsTheFieldIsRefused, TestCoupledPublishLinkingAnotherFormatTakesANewEpoch, TestMaskCouplingInvalidReplayAndCrossTenant, TestPutAccessStoresTransitionPolicies, TestPutAccessRefusesMalformedTransitionPolicies, TestPutAccessChecksTransitionTargetsAgainstTheCoupledDefinition, TestTick1422WideningPutNeedsASecondAdmin, TestTwoPersonGate, TestTwoPersonGateOnTheCoupledPublish, TestTick1422FileAChangeRequest, TestTick1422Approve, TestTick1422ApproveRefusals, TestTick1422StaleRequest, TestTick1422RejectAndWithdraw, TestTick1422ListAndGet, TestTick1422ReasonsPointIntoTheStoredDocument, TestTick1422AIRunIDIsRefused, TestTick1422EdgeRefusals, TestTick1422TwoPersonSetting, TestTick1422GroupsSearchAndPages, TestListGroupsRefusals, TestEvaluateAccessReadsNoRecordAndWritesNothing, TestEvaluateAccessRunsOneAtATimePerTenant, TestEvaluateAccessFreesTheSlotHoweverItEnds, TestEvaluateAccessCountsOverlappingMembershipsExactly, TestEvaluateAccessAboveTheCapCountsPerGroup, TestReadsMaskedFieldCoversTheTrace, TestTick1730ApprovalThroughAHostApplicationIsRefused]
---

## Purpose

Three tenant-admin routes manage an entity type's access. Since S30 the access
rules are a **format-2 document** of named conditions and policies
(ADR-010). The route takes format 1 (the S10 array of rules) or format 2,
always stores format 2, and always returns format 2. How the stored document
is evaluated is on [Core: record ACL](core-acl.md); the document grammar is in
the normative [access-document-format2.md](../../../architecture/access-document-format2.md).

| Route | Operation | What it does |
|---|---|---|
| `GET /api/v1/entity-types/{key}/access` | `getEntityTypeAccess` | The newest version, `rules` in format 2 (a stored format-1 row is converted on read), `masks`, and the version as `ETag` |
| `PUT /api/v1/entity-types/{key}/access` | `putEntityTypeAccess` | Publishes version N+1 with `If-Match: N`. Body `{"rules": ..., "masks": [...]}`. Accepted lints come back in `warnings` |
| `GET /api/v1/access/explain` | `explainAccess` | Why one user can or cannot read one record |

A record type's [named actions](../workflows/named-actions.md#publishing) (S80) are a separate document, with routes of the same shape under `…/actions`. They never widen what these access rules allow.

## The document

```json
{"format": 2,
 "conditions": [
   {"name": "in_assigned_group", "expr": {"cmp": {"column": "assignment_group_id", "op": "in", "caller": "my_groups"}}},
   {"name": "is_requester",      "expr": {"cmp": {"column": "requester_id", "op": "eq", "caller": "self"}}}],
 "policies": [
   {"name": "agents_see_group_not_raised", "ops": ["read"],
    "when": {"all": [{"member_of": {"groups": ["<group id>"]}},
                     {"ref": "in_assigned_group"},
                     {"not": {"ref": "is_requester"}}]}}]}
```

- Node kinds: `all`, `any`, `not`, `ref`, `member_of`, `cmp`, `shared`,
  `under`. Since S31 `under` is available: `{"under": {"of": "caller"}}`
  (the caller's own units) or `{"under": {"of": ["<unit id>", ...]}}`; a
  record matches when its org unit is at or below one of them
  ([the under leaf](core-acl.md#the-under-leaf-s31)).
- Names match `^[a-z][a-z0-9_]{0,62}$` and are unique among conditions and
  among policies.
- Allow-only: an operation is granted when any policy listing it matches.
- A format-1 body is converted (each rule becomes one policy) and stored as
  format 2. A rule id that is not a valid name is renamed in place, for
  example `r-desk` becomes `r_desk`. Only a format-1 row stored before S30
  keeps its original id, as `legacy_id`, when it is read.

## Transition policies (S50)

Delivered by [S50](../stories/s50.md). A policy
may grant `transition` instead of `read`, `write` or `internal`
([ADR-010-A6](../adr/adr-010-a6.md)). It lets its subject move a matching
record into one of the states of `to`:

```json
{"name": "reopen", "ops": ["transition"], "to": ["in_progress"],
 "when": {"all": [{"ref": "is_requester"},
                  {"cmp": {"column": "state", "op": "in", "values": ["resolved"]}}]}}
```

| Mistake | Answer: `422 invalid_access_policy` |
|---|---|
| `transition` together with another op | `value` at `.../ops` |
| `to` on a policy that does not grant `transition` | `value` at `.../to` |
| `transition` with no `to`, or an empty one | `required` or `empty` at `.../to` |
| A `to` that is not a state of the type | `unknown_state`; in a coupled publish, the states are those of the definition in the same body |
| A group or user of another tenant | `foreign_id`, as for every policy |

**Give every `transition` policy a "from" condition.** Without one it matches
the record in every state. What the rule grants, and where it is checked, is on
[Record ACL](core-acl.md#the-op-transition-s50).

## PUT check order

The order decides which answer a caller gets when more than one thing is
wrong.

| # | Check | Answer |
|---|---|---|
| 0 | Request refused by the API middleware: body not a JSON object, no `Idempotency-Key` | `400 validation_failed` |
| 1 | `rules` or `masks` larger than the byte limit (before any connection is taken) | `422 invalid_access_policy`, `document_too_large` |
| 2 | Caller is not a tenant admin | `403 forbidden` |
| 3 | Unknown or foreign entity type | `404 not_found` |
| 4 | `If-Match` missing or `*` | `428 if_match_required` |
| 5 | `If-Match` is not the newest version | `412 version_conflict`, with the current `ETag` |
| 6 | Grammar, references, caps, mask fields, ids not in this tenant | `422 invalid_access_policy` with every problem and its pointer |
| 6a | S19, coupled publish only: the body's `definition` and `number_format` are published as by `POST .../versions` (same checks, same answers) in the same transaction | `422 number_format_invalid`, `schema_breaking_change`, ... |
| 6b | S19: re-check masks against the type's current number format (`Store.CheckMaskCoupling`) | `422 mask_conflicts_number_format` |
| 6c | S53: the change widens access and the tenant's two-person rule is on | `409 second_approval_required` with `reasons` ([two-person approval](#two-person-approval-s53)) |
| 7 | Insert the version and one `acl_policy` audit entry | `200` with the new `ETag` |

Step 1 comes first so an oversized body costs no database connection
(ADR-010-A1 A1-2c). The `acl_versions` `CHECK` constraints and the tenant-id
trigger repeat steps 1 and 6; if one of them refuses (SQLSTATE 23514), the
route maps it to the same 422, never a 500.

## Coupled publish (S19, story branch)

On the story branch `TICK-678/field-number-tokens` (TICK-681, ADR-005 §3.4).
If a field mask would hide a property the type's number format puts in every
number (`{field:<key>}`), and any policy grants `read`, the publish is
refused with `422 mask_conflicts_number_format` (pointer `/masks`, rule
`field:<key>`; the detail names the format and the fix). To mask the field
anyway, send in the same body:

- `definition`: the next definition version, shaped as in
  `POST /entity-types/{key}/versions`, with the same `layout` rules (S54: absent
  keeps the current [form layout](core-metadata.md#form-layout-s54), `null`
  removes it, a bad one is `422 invalid_layout` and the ACL is not written);
- `number_format`: `{id, version}` of a format without the field (a new
  epoch), or `null` for the default numbering.

Both versions are written in one transaction, or neither. A definition that
still uses the field is refused the same way. `If-Match` here is the ACL
version: the definition publish takes no expected version and builds on the
type's current one, as `POST .../versions` does without `If-Match`. Numbers
already issued are not changed (AR-TICK-653-01). A body with neither member
is a plain ACL publish, unchanged.

## Problem codes

Every 422 from the access document is `invalid_access_policy` (S19 adds
`mask_conflicts_number_format` and the coupled definition's own codes,
above). Each entry in `errors` has a JSON
`pointer` into the request body and a `rule` naming the problem:

- **Access-document checks** (the table below) point into the document,
  prefixed `/rules` or `/masks`, for example `/rules/policies/0/when`.
- **Request-boundary checks** run first, before the document is read
  (strict JSON, TICK-964). A body that repeats a key
  is refused there with a pointer prefixed `/body`, for
  example `/body/rules/format` with rule `duplicate`. Nothing is stored.
- **An unknown top-level key** in a format-2 body points at the body root,
  for example `/extra` with rule `unknown_key` (TICK-1017), never under
  `/rules` or `/masks`.

| Rule | Meaning |
|---|---|
| `required`, `type`, `value`, `empty`, `unknown_key`, `duplicate`, `condition` | Shape errors, shared with format 1 |
| `invalid_name` | A condition or policy name does not match the name pattern |
| `duplicate_name` | Two conditions, or two policies, have the same name |
| `unresolved_ref` | A `ref` names no condition |
| `ref_cycle` | Conditions refer to each other in a loop |
| `child_count` | An `all` or `any` has no child or more than 16 (also a format-1 rule whose converted tree has more than 16, TICK-996) |
| `depth_exceeded` | A policy is nested more than 8 deep after `ref` expands |
| `policy_leaves_exceeded` | A policy has more than 128 leaves after `ref` expands |
| `policies_exceeded` | More than 64 policies |
| `document_leaves_exceeded` | More than 128 leaves across every policy |
| `unknown_state` | S50: a `transition` policy's `to` names a state the entity type does not have ([transition policies](#transition-policies-s50)) |
| `foreign_id` | A group, user or org-unit id that is not a live id of the caller's tenant. Another tenant's id, a tombstoned unit and an unknown id answer the same, and the id is not echoed |
| `under_sets_exceeded` | A policy names more than 4 distinct `under` start sets after `ref` expands (`{"of": "caller"}` is one; the same ids in any order are one), at `/rules/policies/<i>` |
| `under_duplicate_id` | One `under` `of` lists the same unit twice, at each repeat's `.../under/of/<i>` (ADR-010-A2 A2-8) |
| `under_nested` | One `under` `of` lists a unit and one of its ancestors, at that leaf's `.../under/of` |
| `not_available` | A node kind that is not available. Since S31 every kind is available, so no current document gets it |
| `document_too_large` | `rules` or `masks` is over the byte limit, measured as the stored `jsonb` text |

**The byte limit appears only here.** The `detail` of a
`document_too_large` error says "The rules exceed the platform's configured
limit of N bytes, measured on the stored form." No other response, header or
route reports it. The limit is the operator setting
[`NAVA_ACL_MAX_DOCUMENT_BYTES`](../operations/acl-document-limit.md); the
other caps are fixed. The cap table, as published limits, is on the
[S30 page](../stories/s30.md#published-limits).

A publish can be accepted with a lint in `warnings` (`pointer`, `code`).
Today the only lint is `not_over_caller_leaf`: a `not` over a test of the
caller, which is true for a caller with no id or no groups.

## Explain response

`explainAccess` runs the same planner as enforcement, for the target user,
in the caller's tenant.

| Field | Meaning |
|---|---|
| `decision` | `allow` or `deny` |
| `policy` | The first policy that grants read; absent on a deny |
| `rule_id` | Kept for one release (ADR-010 D10): the policy's original format-1 id when it was converted from one, else the policy name; `null` on a deny |
| `trace` | Each named condition reached, with `condition`, `policy` and its boolean `value` |
| `invalid` | Each voided policy, with `policy`, `code` and its `/policies/<index>` pointer. A voided policy grants nothing (D5) and is counted in `authz_policy_invalid_total` |
| `masked_fields` | Fields hidden from the target user that the asking admin may read. When the decision itself tests a field hidden from the admin, there is no answer at all: `400 masked_field` (S53) |
| `acl_version` | The version evaluated |

## Two-person approval (S53)

Story [S53](../stories/s53.md), [ADR-012-A1](../adr/adr-012-a1.md) A1-7 to
A1-12. Every route below is tenant-admin only (`RequireTenantAdminTx`, first,
in the route's own transaction): anyone else gets `403 forbidden`, and an id
or key of another tenant is the same `404` as an unknown one. What the server
decides, and why, is on [Core: record ACL](core-acl.md#two-person-approval-s53).
The screens are [S55](../stories/s55.md): [the admin console](console-admin.md#the-impact-of-a-change-s55).

### `PUT …/access` and a widening change

After the checks in [PUT check order](#put-check-order), the publish compares
the new document with the newest version under the type's lock
(`authz.ClassifyChange`). While the tenant's rule is on, a **widening**
change answers `409 second_approval_required` with `reasons[]` and writes
nothing; a narrowing change, or the type's first version, is published as
before. Each reason has a `code` (`policy_added`, `op_added`,
`condition_relaxed`, `transition_to_added`, `subject_added`, `mask_removed`,
`mask_relaxed`, `mask_property_dropped` or `undecidable`) and a JSON
`pointer` into the body `PUT` takes, for example `/rules/policies/3/to/1` or
`/masks/2`.

A non-null `ai_run_id` is `422 invalid_access_policy` at `/ai_run_id` on `PUT`
and on a filing: AI drafting comes with S56. A null one is accepted.

### The dry run: `POST …/access:evaluate`

`evaluateEntityTypeAccess` takes the draft `{document, masks}` and an optional
`If-Match` (a stale one is `412`), and answers `200 {problems, classification,
impact}`:

| Member | Meaning |
|---|---|
| `problems` | What the publish would refuse, with a pointer, a code and an English message that never repeats a value of the draft. When there are any, `classification` and `impact` are null. |
| `classification` | `initial`, `narrowing` or `widening`, with the reasons above; the same classifier as the publish gate. |
| `impact` | For each op (`read`, `write`, `internal`, `transition`) and each masked field: how many of the tenant's users hold it in `all` records, `conditional`ly or in `none`, before and after. `principals_total` counts the tenant's users, disabled ones included; integrations are left out. `approximate` is true above 256 membership sets. |

- **It writes nothing and reads no record, share or comment**
  (`TestEvaluateAccessReadsNoRecordAndWritesNothing` captures its statements).
  So it is the one `POST` that takes **no `Idempotency-Key`**: it is registered
  with `idempotency.Middleware.PassReads`.
- **One at a time per tenant and replica.** A second call while one runs is
  `429 rate_limited` with `Retry-After: 1`. The slot is released however the
  call ends (`TestEvaluateAccessFreesTheSlotHoweverItEnds`), and the count runs
  after the transaction, so it holds no pool connection. One tenant can still
  keep about one core busy on each replica: accepted risk `AR-TICK-1421-01`.
  Its budget (2 s p95) is in [Benchmarks](../benchmarks/index.md).
- Any other body member, `explain` included, is `400 unknown_field`; a repeated
  member name is `422 invalid_access_policy`.

How the counts are computed is on [Core: record ACL](core-acl.md#the-dry-run-s53).

### Change requests

| Route | Operation | Does |
|---|---|---|
| `POST /api/v1/entity-types/{key}/access-change-requests` | `createAccessChangeRequest` | Files `{document, masks, base_acl_version}`: 201 `pending`. A stale base is `412`; a narrowing change is `409 not_widening`; the publish checks give the same `422`s as `PUT`; an integration is `403 requester_not_user`. |
| `POST /api/v1/access-change-requests` | `createAccessSettingChangeRequest` | Files `{"kind": "setting", "setting_value": false}`: turning the two-person rule off. |
| `GET /api/v1/access-change-requests` | `listAccessChangeRequests` | The tenant's requests, filtered by `state` and `entity_type`, paged with `cursor`. |
| `GET /api/v1/access-change-requests/{id}` | `getAccessChangeRequest` | One request, with the computed `expired` and `stale`. |
| `POST /api/v1/access-change-requests/{id}:approve` | `approveAccessChangeRequest` | Publishes the stored bytes, `published_by` the approver, and answers 200 with the new version. A setting request sets the rule instead. |
| `POST /api/v1/access-change-requests/{id}:reject` | `rejectAccessChangeRequest` | Any tenant admin rejects a pending request. |
| `POST /api/v1/access-change-requests/{id}:withdraw` | `withdrawAccessChangeRequest` | The requester withdraws it; anyone else is `403`. |

A request answer carries `id`, `kind`, `entity_type`, `base_acl_version`,
`document`, `masks`, `setting_value`, `reasons`, `requested_by`, `ai_run_id`
(always null), `state`, `created_at`, `expires_at`, `expired`, `stale`,
`decided_by`, `decided_at` and `applied_version`.

An approver who is not a person (an integration or AI) gets `403 forbidden`; there is no `approver_not_user` code. An approval sent through a [host application](../security/11-host-apps.md) also gets `403 forbidden`, and nothing is written; filing, rejecting and withdrawing work from one ([ADR-012-E7](../adr/adr-012-e7.md)). An approval is also refused with `403 approver_is_requester`, `403
approver_not_separate`, `409 request_expired`, `409 request_stale`, `409
request_decided`, or the publish checks' `422` (a group the request names was
removed since). A rejection and a withdrawal of a decided request are `409
request_decided`. The writes take an `Idempotency-Key`; a replay writes once.

`POST /api/v1/access-change-requests/{id}` with no verb is `405` with `Allow:
GET, HEAD` (`apihttp.ActionMux`); an unknown verb is `404`.

### The setting: `/api/v1/tenant/settings/access-two-person`

`getTenantAccessTwoPerson` answers `{enabled}` with an `ETag`.
`putTenantAccessTwoPerson` takes `{enabled}` with `If-Match`. Turning it **on**
is written at once, with a `tenant_setting` audit entry. Turning it **off** is
`409 second_approval_required`: the admin files a setting request and a second
admin approves it, which sets `{"enabled": false}`. A tenant with one admin
asks the operator ([nava-onboard](nava-onboard.md#turning-the-two-person-rule-off-for-a-one-admin-tenant-s53)).

### Groups: `GET /api/v1/groups`

`listGroups` lists the tenant's live groups as `{id, name, path}`, sorted by
path, at most 1,000 a page. `q` keeps the groups whose path contains it,
without case; `next_cursor` (present when `truncated` is true) is passed back
as `cursor`. Any other query parameter is refused. Tenant admins only. It
writes nothing.

### The explainer and masked fields

`GET /api/v1/access/explain` answers `400 masked_field`, with no decision, no
trace and no field named, when the read or `internal` decision for the user
tests a field the asking admin cannot read (A1-10). Otherwise each call told
the admin one bit of the hidden value.

## Proving tests

| Behaviour | Test |
|---|---|
| Format 2 stored as submitted, one audit entry | `TestPutAccessFormat2StoresAsSubmittedWithOneAuditEntry` |
| Format 1 stored as format 2 | `TestPutAccessFormat1IsStoredAsFormat2` |
| Every code and pointer of the shared fixture | `TestPrepareRefusesTheFixture` |
| Caps are inclusive; byte limit on stored text and on masks | `TestPrepareCapsAreInclusive`, `TestPrepareByteLimitIsOnStoredTextAndOnMasks` |
| Format 1 over the child cap is `child_count` | `TestPrepareFormat1OverTheChildCapIsChildCount` |
| Foreign ids are `foreign_id` | `TestPutAccessFormat2ForeignIDsAreForeignID` |
| `under` org-unit ids checked at the route (`foreign_id`), and grants by live subtree | `TestS31UnderChecksUnitsAtTheRouteAndGrantsBySubtree` |
| Lint on `not` over a caller test | `TestPrepareWarnsOnNotOverCallerLeaves` |
| The setting's default and range | `TestLoadACLMaxDocumentBytes` |
| Explainer `policy`, `trace`, `invalid` | `TestExplainPolicyTraceAndInvalid`, `TestS30Format2DenyTraceHasAFalseStep` |
| S53: a widening `PUT` is 409 and writes nothing | `TestTick1422WideningPutNeedsASecondAdmin`, `TestTwoPersonGate`, `TestTwoPersonGateOnTheCoupledPublish` |
| S53: filing, approving, refusals, the stale request | `TestTick1422FileAChangeRequest`, `TestTick1422Approve`, `TestTick1422ApproveRefusals`, `TestTick1422StaleRequest`, `TestTick1422RejectAndWithdraw`, `TestTick1422ListAndGet` |
| S53: reasons point into the stored document | `TestTick1422ReasonsPointIntoTheStoredDocument` |
| S53: `ai_run_id` refused; 405 and other edges | `TestTick1422AIRunIDIsRefused`, `TestTick1422EdgeRefusals` |
| S53: the setting | `TestTick1422TwoPersonSetting` |
| S53: `GET /groups` search and pages | `TestTick1422GroupsSearchAndPages`, `TestListGroupsRefusals` |
| S53: the dry run reads no record, one at a time | `TestEvaluateAccessReadsNoRecordAndWritesNothing`, `TestEvaluateAccessRunsOneAtATimePerTenant`, `TestEvaluateAccessCountsOverlappingMembershipsExactly`, `TestEvaluateAccessAboveTheCapCountsPerGroup` |
| S53: the explainer's `masked_field` | `TestReadsMaskedFieldCoversTheTrace` |

## Links

- Evaluation, planner and the list read path: [Core: record ACL](core-acl.md).
- The table and its constraints: [Access control and masks](../database/acl.md).
- Operator setting: [Access document size limit](../operations/acl-document-limit.md).
- Stories: [S30](../stories/s30.md), [S31](../stories/s31.md), [S53](../stories/s53.md); decisions: [ADR-010](../adr/adr-010.md), [ADR-010-A1](../adr/adr-010-a1.md), [ADR-010-A2](../adr/adr-010-a2.md), [ADR-012-A1](../adr/adr-012-a1.md).
