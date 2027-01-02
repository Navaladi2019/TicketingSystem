---
title: "API errors, strict JSON bodies and the request chain"
section: system
status: in-progress
sources: [api/errors.yaml, docs/api/strict-json-bodies.md, internal/platform/strictjson/strictjson.go, internal/platform/apihttp/apihttp.go, internal/server/api.go, internal/platform/problem/problem.go, internal/server/records.go, internal/server/access.go, internal/platform/cors/cors.go, internal/platform/clientgate/clientgate.go, internal/platform/ratelimit/ratelimit.go, internal/platform/config/config.go, internal/server/accessrequests.go, internal/platform/apihttp/actions.go, internal/server/operator_tenant_state.go, internal/server/external_gate.go, internal/server/operator_abandon.go, api/portal.openapi.yaml, internal/server/outside_refusals.go, internal/server/externalaccess.go, internal/server/operator_portal_addresses.go, internal/server/operator_external_connections.go, internal/server/adapters.go, internal/platform/idempotency/secret.go, internal/server/entityactions.go, internal/server/records_actions.go, internal/server/workflowruns.go, internal/server/ai_models.go]
adrs: [ADR-001, ADR-007, ADR-007-A1, ADR-012-A1, ADR-016, ADR-017, ADR-017-E1, ADR-018, ADR-017-E2, ADR-017-E3, ADR-023, ADR-024, ADR-019, ADR-019-A3, ADR-012]
stories: [S6, GO127, S12, S19, S23, S58, S54, S50, S59, S53, S78, S67, S69, S75, S70, S71, S85, S90, S87, S80, S89, S37, S88]
operations: [onboardTenant, createEntityType, publishEntityTypeVersion, putEntityTypeAccess, publishWorkflowDefinitionVersion, createRecord, patchRecord, addRecordComment, addRecordLink, registerEmbeddingClient, getEmbeddingClient, putEmbeddingClient, transitionRecord, putTenantTheme, approveAccessChangeRequest, putTenantAccessTwoPerson, setTenantState, listTenantAudit, abandonTenant, putExternalAccessSettings, createExternalCustomer, putExternalCustomer, createExternalInvitation, approveExternalUser, createPortalAddress, retirePortalAddress, createExternalConnection, putExternalConnection, listAdapters, putAdapter, putWorkflowDefinitionDraft, publishWorkflowDefinitionDraft, deleteWorkflowDefinitionDraft, putWorkflowDefinitionState, putEntityTypeActions, runRecordAction, listRecordRuns, getWorkflowRun, stopWorkflowRun, checkWorkflowDefinitionDraft, retryWorkflowRun, createAIModel, putAIModel, putAISettings, getWorkflowBoard]
packages: [internal/platform/strictjson, internal/platform/apihttp, internal/platform/problem, internal/platform/cors, internal/platform/clientgate]
tests: [TestCheck, TestStrictBodyRefused, TestStrictBodyPassesTheBodyOn, TestStrictBodyRefusalsCoverTheContract, TestParsersRefuseNonStrictJSON, TestEveryTenantWriteRefusesNonStrictJSONAndWritesNothing, TestPatchImmutableFieldIs422AndWritesNothing, TestFormatErrorAndFieldTokenProblemRules, TestCORSHeadersOnEveryStatus, TestCORSPreflightSkipsAuthn, TestNoOriginNoCORSHeaders, TestTick1422ChangeRequestProblems, TestExternalMarkedOperationsAreExactlyE16, TestExternalCallerUnknownRouteKeepsItsAnswer, TestExternalGateRefusesEveryOtherKind, TestExternalRefusalsNameNoHiddenField, TestOutsideUserRaisesTenTicketsAnHour, TestExternalConnectionInvalid, TestExternalConnectionConflicts, TestExternalConnectionSharedIssuer, TestLockHeldTooLong, TestProblemCodes, TestWorkflowDraftSizeLimits, TestWorkflowDraftLimitPerTenant, TestWorkflowDraftPublishAfterAnotherVersion, TestWorkflowDraftETag, TestWorkflowCheckAndPublishSayTheSame, TestWorkflowBlankSetValue, TestWorkflowSecretField, TestWorkflowStoredVersionWithASecretField, TestCheckNullComparison, TestWorkflowStoredVersionThatComparesWithNull, TestPutActionsOrderOfAnswers, TestPutActionsChecksTheDocument, TestPutActionsRefusesASecretShapedValue, TestPutActionsRefusesAChangeTooLargeToRecord, TestActionRefusalsWriteNothing, TestConfigurationWritesRefuseASecretShapedValue, TestRecordRunsWhoGetsWhat, TestWorkflowRunNotFoundIsOneAnswer, TestStopWorkflowRunRefusals, TestDraftCheckWarnsOfAResultHiddenForSome, TestRetryWorkflowRunRefusals, TestARefusedRetryHidesItsReason, TestAIModelRefusedWritesNothing, TestAIModelJobTaken, TestAIModelIfMatch, TestAISettingsRefusedWritesNothing, TestWorkflowBoardEntries]
---

How every `/api/v1` error looks, and the 422 a request body gets when it has a duplicate member name or invalid UTF-8. The error shape has been on `main` since S6. The strict-body rule is on the story branch `TICK-961/go-1-27-upgrade` until the Go 1.27 story merges to `main`.

## One shape for every error

Every error is RFC 9457 `application/problem+json`. Its `code` comes from one registry, `api/errors.yaml`; a contract test fails on a response whose code is not listed there, and on a listed code no Go constant names. `detail` is fixed text and never echoes request input.

```json
{
  "type": "urn:nava:problem:record_invalid",
  "title": "Record invalid",
  "status": 422,
  "code": "record_invalid",
  "detail": "The record is not accepted. See errors for the failing fields.",
  "instance": "urn:nava:request:…",
  "errors": [{ "pointer": "/body/data/tags/0/label", "rule": "duplicate" }]
}
```

`errors` (when present) lists `{pointer, rule}` pairs. `pointer` is an RFC 6901 pointer, rooted at `/body` for the request body. It says where the problem is and never carries a value.

| Status | Typical codes | Meaning |
|---|---|---|
| 400 | `validation_failed`, `invalid_cursor`, `masked_field` | The request does not match the OpenAPI contract, including JSON that does not parse, or a bad cursor or masked field |
| 401 | `invalid_token`, `tenant_unresolved` | No valid token, or the token maps to no tenant |
| 403 | `forbidden`, `tenant_suspended`, `external_not_allowed` | The token does not allow the operation, the caller's whole organization is suspended, or the operation is closed to outside users |
| 409 | `idempotency_key_reuse`, `domain_claimed` and others | Conflict with stored state |
| 422 | `record_invalid`, `invalid_definition`, … | The body parses but is not accepted |
| 429 | `rate_limited` | Retry after `Retry-After`; other tenants are not affected |

The full list, with each code's status, title and detail, is `api/errors.yaml`.

## Strict JSON bodies (422 `duplicate` / `invalid_utf8`)

Every operation with a request body refuses, at any depth:

| `rule` | The body has | Examples |
|---|---|---|
| `duplicate` | the same member name twice in one object, compared after unescaping | `{"a":1,"a":2}`; `a` and `a` in one object |
| `invalid_utf8` | bytes that are not UTF-8, or a lone surrogate escape | `"\ud800"`, overlong `C0 AF`, UTF-8-encoded surrogate `ED A0 80` |

`encoding/json` v1 kept the last duplicate and turned bad bytes into U+FFFD, so the validator, a handler and PostgreSQL could each read a different document from the same body. Names that differ only by case are different names. A syntax error (truncated body, trailing data) is still `400 validation_failed`.

The answer is `422` with the code the operation already uses for a bad body; no new code was added. `errors` has exactly one entry: the first problem found. For invalid UTF-8 inside a member name the pointer stops at the enclosing object, so the bad bytes are never echoed.

| Operation | `code` |
|---|---|
| `onboardTenant` | `invalid_idp_config` |
| `setTenantState` (S67) | `invalid_tenant_state_change` |
| `abandonTenant` (S75) | `invalid_abandon_request` |
| `createEntityType`, `publishEntityTypeVersion` | `invalid_definition` |
| `putEntityTypeAccess` | `invalid_access_policy` |
| `publishWorkflowDefinitionVersion`; since S90 also `putWorkflowDefinitionDraft`, `publishWorkflowDefinitionDraft`, `putWorkflowDefinitionState` | `workflow_definition_invalid` |
| `createNumberFormat`, `publishNumberFormatVersion`, `republishLinkedTypes` | `number_format_invalid` |
| `putTenantTimeZone`, `putMyTimeZone` | `invalid_time_zone` |
| `putTenantTheme` (S50) | `theme_invalid` |
| `putAdapter` (S85) | `adapter_config_invalid` |
| `putEntityTypeActions` (S80) | `invalid_actions`, rule `duplicate_key` or `invalid`. Unlike the others it can list several problems, at most 100 |
| `runRecordAction` (S80) | `action_inputs_invalid` |
| `createRecord`, `patchRecord`, `transitionRecord` (S50) | `record_invalid` |

```mermaid
flowchart LR
  A["cors, authn, external gate, client gate, rate limit, idempotency"] --> S["StrictBody (strictjson.Check)"]
  S -- "duplicate / invalid_utf8" --> R["422, the route's code"]
  S -- "clean, bytes unchanged" --> V["OpenAPI validator"]
  V --> H["handler parser (strictjson.Unmarshal, encoding/json/v2)"]
```

`StrictBody` (`internal/platform/apihttp`) runs before the OpenAPI validator and passes a clean body on byte for byte. The handler parsers also decode with `encoding/json/v2`, so they refuse the same bodies if ever reached without the middleware. An entity schema with invalid UTF-8 is refused too. `TestStrictBodyRefusalsCoverTheContract` fails when an operation with a body has no code in the table; `TestEveryTenantWriteRefusesNonStrictJSONAndWritesNothing` sends three bad bodies to every tenant write against real PostgreSQL and checks nothing was stored. The normative note is `docs/api/strict-json-bodies.md`.

## Request chain: CORS and the client gate

**S23 (ADR-007 D2, D3, D6).** Every `/api/v1` request goes
through one fixed chain (`internal/server/api.go`):

| Order | Middleware | Can answer | Notes |
|---|---|---|---|
| 1 | `cors` (`internal/platform/cors`) | 204 to a preflight | Outermost. With an `Origin`, every response, 401, 403 and 429 included, echoes it in `Access-Control-Allow-Origin` with `Vary: Origin` and exposes `ETag, Location, Retry-After`. A preflight answers `GET, POST, PUT, PATCH, DELETE`, `Authorization, Content-Type, Idempotency-Key, If-Match, Nava-SDK` and `Max-Age: 7200` with no lookup. Never `Allow-Credentials`. No `Origin`: no CORS headers. The echo is not an access decision. |
| 2 | `authn` (`internal/platform/auth`; on a support address `internal/platform/portalsession`, S70) | 401 | Resolves the tenant and sets `Principal.ClientID` from the token's `azp`. |
| 2a | external gate (`internal/server/external_gate.go`, S69) | 403 `external_not_allowed`, 403 `forbidden` | Staff and integrations pass. An outside user passes only on operations marked `x-nava-external: true`. Any other kind is refused. |
| 3 | `clientgate` (`internal/platform/clientgate`) | 403 `client_not_enabled`, 403 `origin_not_allowed` | First-party clients (`NAVA_FIRST_PARTY_CLIENTS`) pass with no lookup; any other client needs an enabled row of its tenant, and a listed origin when it sends one. `nava-portal` passes only for an outside user, with no lookup; an outside user with any other id is refused (S69). Operator routes and the operator-only process skip it. See [host apps](../security/11-host-apps.md). |
| 4 | `ratelimit` | 429 `rate_limited` with `Retry-After` | Tenant bucket, plus the host app's `(tenant, client)` sub-bucket of `rate_limit_share`; both tokens or neither. |
| 5 | `idempotency`, then `StrictBody` | 400, 409, 422 | As below. |

The gate runs before the limiter, so a disabled host app gets 403, never 429.
`NAVA_ENV=dev` is the one switch that lets a tenant list an `http://localhost`
origin; every other value is production. The new error codes are in
`api/errors.yaml`: `client_not_enabled`, `origin_not_allowed`, and for the
host-app routes `embedding_client_exists`, `invalid_embedding_client`,
`embedding_client_not_registered`, `unknown_field` and
`embedding_client_invalid`.

## Access-policy `under` codes (S31)

`putEntityTypeAccess` answers `422 invalid_access_policy` for an `under` leaf
that lists the same org unit twice: rule `under_duplicate_id`, with one entry
at each repeat's pointer, for example `/rules/policies/1/when/under/of/2`
(ADR-010-A2 A2-8). Its siblings are `under_nested` (a unit and one of its
ancestors) and `under_sets_exceeded` (more than 4 distinct start sets in a
policy). The full list is on the [access API page](access-api.md#problem-codes).

## Comment and link codes (S12)

On the S12 story branch (`TICK-338/comments-notes-links`, not yet on
`main`), `api/errors.yaml` gains two codes for `addRecordLink`:

| Code | Status | When |
|---|---|---|
| `link_target_not_found` | 422 | The record to link to does not exist, cannot be read by the caller, is of another type than `target_entity` names, or is another tenant's. The cases share one body, so a link attempt reveals nothing about the target. |
| `link_exists` | 409 | The two records are already linked with this type, in either direction. Nothing was added. |

A body error on `addRecordComment` or `addRecordLink` (an empty or
over-long body, an unknown visibility, a self link, an unknown link type) is
`422 record_invalid`, the code create and PATCH use for the same kind of
failure. `400 validation_failed` stays the answer to a request that breaks the
API contract itself. The full table of each route's answers is on
[core-write-pipeline](core-write-pipeline.md#comments-and-links-s12).

## Field-number codes (S19)

On the S19 story branch (`TICK-678/field-number-tokens`, not yet on
`main`), `api/errors.yaml` gains two codes, and `number_format_invalid`
gains the field-token rules:

| Code | Status | When |
|---|---|---|
| `field_immutable` | 422 | `patchRecord` (or a workflow write, or the schema backfill) changes or removes the stored value of an `x-nava-immutable` property. One `errors[]` entry per property, pointer `/data/<key>`, rule `immutable`; the value is never echoed. Nothing is written. |
| `mask_conflicts_number_format` | 422 | `putEntityTypeAccess` would hide a field the type's number format puts in the number from a role that can read the type. Pointer `/masks`, rule `field:<key>`. Nothing is written; the fix is a coupled publish ([access API](access-api.md#coupled-publish-s19-story-branch)). |
| `number_format_invalid` | 422 | Also, on a type publish, a `{field:<key>}` token whose property is not `required`, not `immutable`, not an `enum` with every value mapped, or `masked` (pointer `/definition/schema/properties/<key>`), and on a format write, `cardinality` (more than 1,000 code combinations). |

## Form layout code (S54)

| Code | Status | When |
|---|---|---|
| `invalid_layout` | 422 | `publishEntityTypeVersion` or a coupled `putEntityTypeAccess` sends a `definition.layout` that breaks a rule, or `createEntityType` sends one at all. One `errors[]` entry per place, up to 100, with pointers under `/definition/layout`. Nothing is written. A publish that also makes a breaking schema change gets `schema_breaking_change` instead, unless the layout's shape itself is wrong. The rules are on [metadata engine](core-metadata.md#form-layout-s54). |

## Theme codes (S50)

Delivered by [S50](../stories/s50.md). Both come
from `putTenantTheme` only, and nothing is written.

| Code | Status | When | Extra members of `errors[]` |
|---|---|---|---|
| `theme_invalid` | 422 | A setting or value is not accepted | `mode`, `token`, `reason`: `unknown_token`, `unknown_member`, `type`, `non_ascii`, `forbidden_character`, `grammar`, `range` or `unknown_font`. The value is never echoed, and neither is an odd token name |
| `theme_contrast` | 422 | A colour pair is too low in contrast; the first failing pair is named | `mode`, `pair`, `ratio`, `required` |

The rules are on [The tenant theme](tenant-theme.md). `transitionRecord` adds no
code; its answers are on [the write pipeline](core-write-pipeline.md#transitions-the-state-only-update-s50).

## Date trigger codes (S78)

Built by [S78](../stories/s78.md) ([ADR-019](../adr/adr-019.md) D10, D11). One new code, and new rules under an existing one. Nothing is written.

| Code | Status | When | `errors[].rule` |
|---|---|---|---|
| `trigger_reference` | 422 | `publishEntityTypeVersion`, or a coupled `putEntityTypeAccess`, removes a field a current date trigger uses, or drops its filterable flag or `format: date`. Pointer `/definition/schema/properties/<field>`; `detail` names the workflow | `trigger_reference` |
| `workflow_definition_invalid` | 422 | `publishWorkflowDefinitionVersion`: the date trigger's field is not a filterable `format: date` property (`/trigger/field`) | `date_field_required` |
| `workflow_definition_invalid` | 422 | A `when` names a property the record type lacks (inside `/trigger/when`) | `unknown_field` |
| `workflow_definition_invalid` | 422 | `include_already_due=true` without a date trigger (`/trigger/on`) | `invalid` |

The S77 rule `not_available` on `/trigger/on` and `/trigger/when` is gone, with one exception since [S80](../stories/s80.md): the condition `linked` inside `/trigger/when` answers `not_available`, because conditions on linked records are planned but not built. Any other unknown condition stays `invalid`. A malformed workflow body lists at most 100 places. The whole publish route: [Date sweep](../workflows/date-sweep.md#publish-one).

## Workflow draft codes (S90)

Built by [S90](../stories/s90.md) ([ADR-024](../adr/adr-024.md) D1, D4). Three new codes. None of these answers writes anything.

| Code | Status | When | Extra members |
|---|---|---|---|
| `version_changed` | 409 | `draft:publish`, and the draft was made from another version than the current one. The draft is kept (`TestWorkflowDraftPublishAfterAnotherVersion`) | which version is current, who published it and when |
| `draft_too_large` | 422 | a part of a saved draft is over its limit (`TestWorkflowDraftSizeLimits`) | `errors[]` names the part |
| `if_match_required` (older code) | 428 | saving a draft with neither `If-Match` nor `If-None-Match: *`, or discarding or publishing one without `If-Match` | none |
| `too_many_drafts` | 422 | a new draft when the tenant has 500 (`TestWorkflowDraftLimitPerTenant`) | none |
| `version_conflict` (older code) | 412 | the draft isn't the one `If-Match` names, or `If-None-Match: *` found one (`TestWorkflowDraftETag`) | who saved the current draft and when; the current `ETag` is in the header |

`draft_too_large` is about the layout, the name and the labels. A workflow body that is too large never gets it: a request over 1 MiB in total is refused first, with 400 `validation_failed` at `/body` (`max_size`).

**Secrets.** Publishing refuses a value that looks like a secret, in the workflow or in its name, labels or layout, with 422 `config_secret_in_content`, and a change that is too large, or nested more than about 250 levels deep, with 422 `change_too_large`. A trial run (`dry_run=true`) and `draft:check` give the same answer. `errors[]` says where the secret is, never its value. Creating or changing a record that is nested too deep gets the same `change_too_large` (PR #1586; it was a 500 before). Three things to know:

- Problems with the workflow come first; the secret is reported once there are none.
- `draft:check` looks for a secret only while the draft is based on the current version. Otherwise a publish would answer 409 `version_changed` first.
- `POST .../versions` keeps the previous version's name, layout and labels, so its 422 can point to a place that isn't in the request. Publish a draft with the corrected text instead.

**More exact words under `workflow_definition_invalid`.** Every way to publish, and `draft:check`, now use the same words (`TestWorkflowCheckAndPublishSayTheSame`). Six cases that were `invalid` have their own (`TestProblemCodes`), so a client that compares with `invalid` must know them:

| `errors[].rule` | Where it points |
|---|---|
| `loop` | the edge that closes a loop |
| `unreachable` | the step nothing leads to |
| `missing_target` | the edge, or `/start`, that names no step |
| `duration_out_of_range` | a wait under 1 second or over 30 days |
| `duplicate_key` | the key of the second step that has it |
| `required` | the missing property; since [S87](../stories/s87.md) also a blank value (`""`) in a step's `set`, if the field's schema refuses it (`TestWorkflowBlankSetValue`). A text field that accepts an empty text may be blank, which clears it |
| `secret_field` | since [S87](../stories/s87.md), any use of a field marked `x-nava-secret` or `writeOnly`, whatever the value: a step's `set/<field>`, the `field` of a condition or a branch case (`/cases/<n>/field`), or the place in `/trigger/when` that names it (`TestWorkflowSecretField`). It is a new word, not one that was `invalid` |
| `null_comparison` | since TICK-1966, a `null` that a condition compares with: the `value` in `/trigger/when`, of a condition or of a branch case (`/cases/<n>/value`), or an element of an `in` list (`/value/1`). A new word too (`TestCheckNullComparison`) |

**Why `secret_field`:** a published version and its audit entry hold the value, and auditors read both (ADR-004 R6). Versions published before still load and run, and publishing such a workflow again is refused (`TestWorkflowStoredVersionWithASecretField`). A value saved in a **draft** can be read only by the tenant's administrators, and saving a draft writes nothing to the audit log.

**Why `null_comparison`:** an empty field equals nothing, not even `null`. So "assignee is not `null`" is true for every record, and "assignee is `null`" doesn't find a record without an assignee. A condition can't say "is empty" yet. Versions published before still load and run as they did, and publishing such a workflow again is refused (`TestWorkflowStoredVersionThatComparesWithNull`). A draft with `null` can still be saved.

One answer holds the problems of every check that can run, one for each place and at most 100. A pointer names the step by its key, such as `/steps/wait/next`.

## Workflow run codes (S89)

Built by [S89](../stories/s89.md) ([ADR-024](../adr/adr-024.md) D7, D8; PR #1606). One new code: `run_closed`.

| Request | Answer | When |
|---|---|---|
| `listRecordRuns` | 403 `forbidden` | the caller raised the ticket, and is neither tenant admin nor auditor |
| | 404 `not_found` | the caller can't read the ticket, or there is none |
| `getWorkflowRun` | 404 `not_found` | in every other case than "a tenant admin or auditor who may see this run". Staff get it for every id, decided from their role before the run is read (`TestWorkflowRunNotFoundIsOneAnswer`) |
| `stopWorkflowRun` | 403 `forbidden` | the caller isn't a tenant admin, or isn't a person. Decided before the run is looked up |
| | 404 `not_found` | the run is unknown or hidden from the caller |
| | 409 `run_closed` | the run had already ended. Nothing was changed |

The refusals of a stop come in this order (`TestStopWorkflowRunRefusals`), and write nothing.

**A warning in `draft:check`.** `warnings` may now hold `result_hidden_for_some`, with the step and a pointer such as `/steps/<key>/result`: some people can't see how the workflow ended, because a mask hides a field it decides on. It comes only when there are no problems, and never stops a publish (`TestDraftCheckWarnsOfAResultHiddenForSome`).

## Retry and board codes (S88)

Built by [S88](../stories/s88.md) ([ADR-024](../adr/adr-024.md) D8, D9; PRs #1636, #1642). Three new codes: `not_retryable`, `already_retried` and `workflow_off`.

| Request | Answer | When |
|---|---|---|
| `retryWorkflowRun` | 403 `forbidden` | the caller isn't a tenant admin, or isn't a person. Decided before the run is looked up |
| | 404 `not_found` | the run is unknown or hidden from the caller |
| | 409 `not_retryable` | the run didn't fail, or can't be retried: it was ended by the loop limit, or its failed step isn't known |
| | 409 `already_retried` | another run retries it |
| | 409 `workflow_off` | the workflow is switched off |
| `getWorkflowBoard` | 403 `forbidden` | the caller is neither tenant admin nor auditor |
| | 404 `not_found` | an unknown key, one with only a draft, another tenant's, or a version the workflow doesn't have. All the same |
| | 400 | `runs` is something else than `failed`, `hidden` or a step's id, or the cursor is wrong |

The refusals of a retry come in this order and write nothing (`TestRetryWorkflowRunRefusals`). A 409 says no more than its code.

**`retry` on the run page** says beforehand whether a retry is possible: `allowed`, and a `reason` if not (`loop_limit`, `other`, `already_retried`, `workflow_off`). If the reader may not know why the run failed, the first two become `null` (`TestARefusedRetryHidesItsReason`). For an auditor `allowed` is always false, with `reason` `null` if a tenant admin could retry the run. `retry` is `null` if the run didn't fail. `ai_step` and `applied_unknown` are documented but not sent yet; they come with AI steps (S38, TICK-1977).

**A step's id that isn't on the caller's board** gives an empty list, not an error, so nobody can test for hidden steps (`TestWorkflowBoardEntries`).

## Category codes (S59)

Built by [S59](../stories/s59.md) ([ADR-015](../adr/adr-015.md)). One new code; the rest are rules under existing codes.

| Code | Status | When | `errors[].rule` |
|---|---|---|---|
| `categories_not_enabled` | 422 | a create or publish sets `categories` while `NAVA_CATEGORIES_ENABLED` is off ([Turn on categories](../operations/categories.md)). Nothing written | `not_enabled`, one error at `/definition/categories` |
| `invalid_definition` | 422 | `categories` breaks D1 to D3: shape, selector, size, a forbidden keyword on a category field | `category_field_conflict` when two categories define one name differently, or a category reuses a shared name; otherwise the usual rules |
| `record_invalid` | 422 | a ticket carries another category's field | `not_in_category` |
| `record_invalid` | 422 | a required category field is missing on create, on a category change, or removed by a save; or, on a category change, the caller may not read it and did not send it (D8) | `required` |
| `record_invalid` | 422 | the ticket enters a retired category | `category_retired`, at the selector |
| `field_not_writable` | 422 | the caller may not read the selector and sends it or a category field (D7) | `mask` |
| `masked_field` | 400 | the same caller filters on one | none |

A record error's pointer is `/data/<field>`; a definition error's is under `/definition/categories`.

## Outside user codes (S69)

Added by [S69](../stories/s69.md) ([ADR-017](../adr/adr-017.md) D9 and D17).

| Code | Status | When |
|---|---|---|
| `external_not_allowed` | 403 | An outside user calls an operation that is not open to them. It is answered right after sign-in is checked: no rate-limit token is used, no idempotency row is written and the body is not read. An unknown path or method keeps its 404 or 405 |
| `external_unique_field` | 422 | A create or publish of a type on the tenant's outside-access list has a unique field that outside users may write. Pointer `/definition/schema/properties/<field>`. Nothing is written |
| `external_requester_missing` | 422 | The same, and the type has no requester field, so its tickets would have no owner. Pointer `/definition/fixed_columns`. Nothing is written |

A type that breaks both rules answers `external_unique_field`, with both pointers
in `errors`.

An operation is opened by the extension `x-nava-external: true` in the OpenAPI
files. `TestExternalMarkedOperationsAreExactlyE16` pins the list to the 14 (13 before S72) that
[ADR-017-E1](../adr/adr-017-e1.md) names, so opening another one takes a decision,
not only an edit. Refusals are counted by `nava.external.refused`, by route.

## Support page codes (S70)

Added by [S70](../stories/s70.md) ([ADR-017](../adr/adr-017.md)). No body error writes anything.

**From `nava-portal`,** on the [sign-in operations](nava-portal.md#what-it-serves):

| Code | Status | When |
|---|---|---|
| `bot_proof_refused` | 403 | The puzzle is unsolved, expired, used or another tenant's |
| `invalid_email` | 422 | Not an email address |
| `code_refused` | 401 | Wrong, expired or used code, too many tries, another browser, or an address that may not sign in. Always the same body |
| `consent_required` | 422 | The current consent text was not accepted. No try is used |

**From the administrator's and operator's routes:**

| Code | Status | When |
|---|---|---|
| `invalid_external_access` | 422 | A settings, customer or invitation body has a bad value. `errors[]` names each |
| `public_domain` | 422 | A public mail provider's domain for a customer, while `public_domains` is off |
| `domain_taken` | 409 | Another customer of the tenant has the domain |
| `already_invited` | 409 | The address has a live invitation |
| `not_pending` | 409 | Approving someone who isn't waiting |
| `invalid_portal_address` | 422 | A bad slug or body |
| `host_taken`, `tenant_has_address` | 409 | The address was ever in use; the tenant already has one |

`external_unique_field` and `external_requester_missing` (above) also answer the
settings write, with pointers under `/types`.

**For an outside user on `/api/v1`:**

- **503 `retry_later`,** with `Retry-After`, when the session can't be checked. All the operations open to them declare it. They stay signed in.
- **429 `rate_limited`** on `createRecord` after ten new tickets in an hour (`TestOutsideUserRaisesTenTicketsAnHour`).
- **A refusal names no hidden field.** Pointers to fields they may not know become one error, `/data` with rule `refused` (`TestExternalRefusalsNameNoHiddenField`).
- **`masked_field`** answers a filter or sort on any property they may not read, whether or not it exists. On an unlisted property a sort used to be `validation_failed`.
- On a support address, a token instead of a cookie is 401, both together 403 `forbidden`, a write from another page 403 `origin_not_allowed`, and an operator route 404.

## Company sign-in codes (S71)

Added by [S71](../stories/s71.md) ([ADR-017-E3](../adr/adr-017-e3.md)).

**From the operator's connection routes,** on `nava-onboard`. A refusal writes nothing.

| Code | Status | When |
|---|---|---|
| `invalid_external_connection` | 422 | A bad value; `errors[]` names each. `/issuer` also when it isn't public `https`, or its name doesn't resolve |
| `shared_issuer` | 422 | An issuer many organisations share, such as Google's, where it would let in outsiders |
| `connection_exists` | 409 | The same company, issuer and client id exist with other values |
| `connection_already_enabled` | 409 | The customer company already has an enabled connection |
| `connection_in_use` | 409 | Changing the issuer or client id after someone has signed in through it |

**From `nava-portal`:**

- **`consent_required`** also answers `POST /portal/sso/start`.
- **503 `retry_later`** answers `POST /portal/code/verify` when an administrator's or operator's change holds the tenant's rules for more than 2 seconds. No try is used (`TestLockHeldTooLong`).
- **A failed company sign-in has no code.** The browser goes to a fixed page with no reason; the reason is in the log.

## Guest codes (S72)

Added by [S72](../stories/s72.md) ([ADR-017-E1](../adr/adr-017-e1.md), [ADR-017-E4](../adr/adr-017-e4.md)). A refusal writes nothing, except that a refused lookup uses up its puzzle.

| Code | Status | When |
|---|---|---|
| `guest_ticket_exists` | 409 | `createRecord`: this guest already has their one ticket. It comes before the body is checked |
| `not_a_guest_ticket` | 409 | Replace or cancel: no guest raised this ticket and is still its requester, or it was claimed |
| `guest_ticket_closed` | 409 | Replace: the ticket is finished and hasn't changed for 30 days, or its type is no longer open to outside users |
| `code_already_issued` | 409 | Replace, sent again with the same `Idempotency-Key`. The new code was in the first answer only (`TestAReplacedCodeIsShownOnce`) |

- **From `nava-portal`:** a lookup answers 401 `code_refused` for every code that opens nothing (`TestRefusedGuestCodesLookAlike`), and a start can answer 422 `consent_required`.
- **A claim that moves nothing is one 404 `not_found`,** whatever the reason (`TestClaimRefusals`). A guest who claims gets 403 `external_not_allowed`, staff 403 `forbidden`.
- **429 `rate_limited`:** lookups and claims, each 10 an hour from one network and 1,000 at one tenant.
- **`method_not_available` is gone.** It refused to switch guests on, and no request can get it any more.

## Connector and secret codes (S85)

Added by [S85](../stories/s85.md) ([ADR-023](../adr/adr-023.md)). A refusal writes nothing.

| Code | Status | When |
|---|---|---|
| `adapter_version_unsupported` | 422 | `putAdapter` with a version that this release doesn't have. A deprecated version is accepted |
| `adapter_config_invalid` | 422 | `putAdapter`: the configuration doesn't fit the version's schema, holds a value that looks like a credential, or can't be stored; or the body isn't strict JSON. `errors[]` points below `/config` and never repeats a value |
| `adapter_disabled` | 422 | For routes that need a connector the tenant has switched off. No route answers it yet; S34 brings the first |
| `secret_store_not_available` | 422 | A route that carries a secret, on an installation without the pepper file. Since S37 also a [model](#ai-model-and-settings-codes-s37) with a key, on every installation, until S86 ([why](../security/15-stored-secrets.md#routes-that-carry-a-secret)) |

`putAdapter` also answers `404 not_found` for an unknown connector, `400
unknown_field` for any other member, `428 if_match_required`, and `412
version_conflict` with the current `ETag`. An outdated `If-Match` together with
a value that looks like a credential is 412. `403 forbidden` answers anyone but
an administrator who is a person, and also an administrator who comes through a
host app.

## AI model and settings codes (S37)

Added by [S37](../stories/s37.md) (PR #1643, [AI models and settings](ai-models.md)). A refusal writes nothing (`TestAIModelRefusedWritesNothing`, `TestAISettingsRefusedWritesNothing`). `errors[]` names the field, never its value.

| Code | Status | When |
|---|---|---|
| `unknown_ai_role` | 422 | The model is for a job that doesn't exist |
| `unknown_region` | 422 | A model's region, or the region AI is limited to, isn't one of the installation's |
| `region_not_allowed` | 422 | A region for an installation model. The server sets it |
| `unknown_installation_model` | 422 | The installation has no model with that name |
| `price_not_allowed` | 422 | A price for an installation model, or on an installation without a currency |
| `ai_model_url_refused` | 422 | The address isn't public `https` on port 443 or 8443, or its name can't be found. The answer never says which |
| `ai_model_invalid` | 422 | Another value that isn't allowed, for example both an address and an installation model; or the body isn't strict JSON |
| `ai_settings_invalid` | 422 | Retention days outside 0 to 36,500, or the body isn't strict JSON |
| `ai_role_taken` | 409 | Another model of the customer already does the job |

A missing required field or a wrong type is `400 validation_failed`, any other field `400 unknown_field`.

A model with a `credential` is 422 `secret_store_not_available` until S86. Both `PUT` routes also answer `428 if_match_required` and `412 version_conflict` with the current `ETag` (`TestAIModelIfMatch`). Settings never saved have version 0. `403 forbidden` answers anyone but an administrator who is a person, and [some changes through a host app](ai-models.md#through-a-host-app).

## Action codes (S80)

Added by [S80](../stories/s80.md) ([ADR-019-A3](../adr/adr-019-a3.md)). A refusal writes nothing, not even the `Idempotency-Key`.

| Code | Status | When |
|---|---|---|
| `invalid_actions` | 422 | `putEntityTypeActions`: the document isn't accepted. `errors[]` lists each problem's place and rule, at most 100 ([all rules](../../../architecture/entity-actions.md)) |
| `action_inputs_invalid` | 422 | `runRecordAction`: an input is missing, unknown or of the wrong type, names a person or team that doesn't exist, or looks like a secret. `errors[]` points to the input below `/inputs`, or to `/inputs` for a problem with all of them, and never repeats a value. A repeated member name is at `/body/inputs/…`, rule `duplicate` |
| `action_criteria_failed` | 422 | `runRecordAction`: the action's conditions aren't met. It never says which ([why](../workflows/named-actions.md#why-a-refusal-doesnt-say-which-condition-failed)) |

The form of the body is checked first: a repeated member or invalid UTF-8 is 422 with the codes above, and an unknown member beside `inputs` is 400 `unknown_field`. After that, in this order:

- **Publishing:** 403 `forbidden`, 404 `not_found`, 428 `if_match_required`, 412 `version_conflict`, then 422 `invalid_actions`, `config_secret_in_content` or `change_too_large` (`TestPutActionsOrderOfAnswers`).
- **Running:** 404 `not_found`, 428, 412, 403, then the two codes above, then what the save itself refuses, as for a `PATCH`.

**Secrets in settings (PR #1574).** Access rules, access change requests, number formats, the display name, embedding clients and workflow publishing now answer 422 `config_secret_in_content` for a value that looks like a secret. They answered 500 before (`TestConfigurationWritesRefuseASecretShapedValue`).

## Suspension codes (S67)

Added by [S67](../stories/s67.md) ([ADR-016](../adr/adr-016.md)).

| Code | Status | When |
|---|---|---|
| `tenant_suspended` | 403 | Any tenant route, for a token that passes every other check while its tenant is suspended. Fixed text: "Your organization's access is suspended. Contact your administrator." No `WWW-Authenticate`, because a new token would not help. Match on the code, not on 403 |
| `onboarding_tenant_suspended` | 409 | `onboardTenant` repeated for a tenant that is now suspended. Nothing changes; reactivate the tenant instead |
| `invalid_tenant_state_change` | 422 | `setTenantState` with a bad state, reason code or `reference`, a wrong `confirm_domain`, or a `confirm_domain` on a reactivation. `errors[]` gives the pointer and rule, never the value |
| `tenant_provisioning` | 409 | `setTenantState` on a tenant whose setup is not finished |

`setTenantState` also answers `428 if_match_required` and `412
version_conflict`; `listTenantAudit` answers `400 invalid_cursor` for an
`after` that is not an entry of that tenant.

## Cancel codes (S75)

Added by [S75](../stories/s75.md) ([ADR-018](../adr/adr-018.md)).
What an operator does about each: [Cancel a failed setup](../operations/cancel-setup.md#if-the-command-refuses).

| Code | Status | When |
|---|---|---|
| `onboarding_abandoned` | 409 | `onboardTenant` with the request key of a cancelled setup, with any valid body, or a running setup that finds it was cancelled. Use a new `Idempotency-Key` |
| `tenant_abandoned` | 409 | `setTenantState` on a cancelled tenant. Nothing changes |
| `invalid_abandon_request` | 422 | `abandonTenant` with a bad body, reason or `reference`, or a `confirm_domain` that is not this tenant's. `errors[]` gives the pointer and rule, never the value |
| `tenant_not_abandonable` | 409 | `abandonTenant` on an active or suspended tenant. Nothing changes |
| `tenant_busy` | 409 | A setup or a cancel of this tenant is running. Nothing changes |
| `abandon_conflict` | 409 | An account or the IdP is tied to something outside the tenant. The tenant is still `provisioning` if the tie was found first, else `abandoned` with its clean-up pending; the domains stay reserved. A person removes the tie in Keycloak, then repeats the cancel |
| `abandon_incomplete` | 503 | The setup is cancelled but its clean-up stopped; the domains stay reserved. Repeat the cancel. There is no `Retry-After` |

`abandonTenant` also answers `503 retry_later` when Keycloak cannot be checked
or no connection is free. Nothing has changed then.

## Two-person codes (S53)

Delivered by S53 ([ADR-012-A1](../adr/adr-012-a1.md)). The routes are on [Access API](access-api.md#two-person-approval-s53).

| Code | Status | When |
|---|---|---|
| `second_approval_required` | 409 | `PUT .../access` widens access, or `PUT /tenant/settings/access-two-person` turns the rule off, while the rule is on. `reasons[]` (code and pointer) says why. Nothing written |
| `not_widening` | 409 | A change request for a change that needs no approval |
| `request_expired` | 409 | Approving a request past its `expires_at` |
| `request_stale` | 409 | Approving a request whose base version is no longer the newest |
| `request_decided` | 409 | Approving, rejecting or withdrawing a request already decided |
| `approver_is_requester` | 403 | The requester approves their own request |
| `approver_not_separate` | 403 | The approver cannot be shown to be another person (shared email or federated identity, missing data), or became an admin after the request |
| `requester_not_user` | 403 | An integration files a request |
| `masked_field` | 400 | `GET /access/explain` when the decision tests a field hidden from the asking admin; no decision, no field named |
| `invalid_access_policy` | 422 | A non-null `ai_run_id` (until S56), pointer `/ai_run_id` |
| `rate_limited` | 429 | A second `access:evaluate` of the tenant while one runs on the replica, with `Retry-After: 1` |
