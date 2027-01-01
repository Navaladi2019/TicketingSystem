---
title: "Idempotency"
section: database
status: delivered
tables: [idempotency_keys]
adrs: [ADR-001, ADR-023, ADR-024, ADR-019-A3]
stories: [S78, S85, S90, S80, S89, S88]
operations: [publishWorkflowDefinitionVersion, checkWorkflowDefinitionDraft, publishWorkflowDefinitionDraft, deleteWorkflowDefinitionDraft, putWorkflowDefinitionDraft, putEntityTypeActions, runRecordAction, stopWorkflowRun, retryWorkflowRun]
tests: [TestPassTrialsStoresNoKey, TestIsWorkflowTrial, TestStoredRequestHashesDoNotChange, TestWorkflowDraftDiscardKeyBelongsToItsIfMatch, TestWorkflowDraftPublishRefusalsAndReplay, TestWorkflowDraftReplaySavesOnce, TestActionsTrialRunChangesNoRow, TestActionReplaysItsAnswer, TestActionSentSeveralTimesAtOnceRunsOnce, TestStopWorkflowRun, TestRetryWorkflowRun]
sources: [internal/platform/idempotency/idempotency.go, docs/data/idempotency-lease.md, docs/data/idempotency-response-headers.md, docs/data/purge-indexes.md, internal/platform/idempotency/secret.go, internal/platform/idempotency/hash.go, internal/server/entityactions.go, internal/server/records_actions.go, internal/server/workflowruns.go, internal/server/workflowrunretry.go]
---

`idempotency_keys` is the replay cache for the HTTP `Idempotency-Key`
header (ADR-001 D6), keyed on `(tenant_id, principal_id, key)`. The first
request inserts an `in_flight` row with its request hash. When the request
finishes, the row keeps the status, the body and the allow-listed headers, so
a retry gets the same response. `lease_until` lets a retry take over an
abandoned `in_flight` row with one conditional `UPDATE`, without holding a
transaction while the handler runs. `nava_purge` deletes rows past
`expires_at`.

## A trial run stores no key (S78)

A trial publish of a workflow (`publishWorkflowDefinitionVersion` with `dry_run=true`) needs an `Idempotency-Key` header but stores no row: it writes nothing, so there is nothing to replay. The same key may be sent again, and then used for the real publish (`Middleware.PassTrials`, `TestPassTrialsStoresNoKey`).

The request hash covers the method, the path **with its query string as sent**, and the body. A JSON body is hashed in a canonical form, so reordered keys or different whitespace still replay. The query string is not: two spellings of it are different requests. On that route, `include_already_due=false` and leaving it out hash differently, and reusing the key with the other form is 409.

## Routes that carry a secret (S85)

For a route registered with `Middleware.SecretRoutes`, the request hash is keyed, and only a reply without the secret is stored. No route is registered yet. The rules are on [Stored secrets](../security/15-stored-secrets.md#routes-that-carry-a-secret).

## Drafts of a workflow (S90)

[S90](../stories/s90.md) (TICK-1883, PR #1567):

- **`If-Match` is part of the request** when a draft is published (`draft:publish`) or discarded (`DELETE .../draft`). The body doesn't say which draft is meant, so without this a reused key would replay the answer for an earlier draft. The same key with another `ETag` is 409 (`TestWorkflowDraftPublishRefusalsAndReplay`, `TestWorkflowDraftDiscardKeyBelongsToItsIfMatch`). Every other route hashes as before (`TestStoredRequestHashesDoNotChange`).
- **`draft:check` takes no key:** it writes nothing and is safe to repeat.
- **Known limit:** each saved draft's answer is kept for 24 hours and holds the whole draft, up to about 1 MB. One admin who saves again and again can fill this shared table; only the request rate limit slows it down (AR-TICK-1883-01, in the [register](../security/accepted-risks.md)).

This table is about requests. A workflow step's own write key is in [`record_write_keys`](records.md#the-way-out-of-a-workflow-step-s90).

## Named actions (S80)

[S80](../stories/s80.md) (TICK-1645, TICK-1646):

- **Publishing a document and running an action claim their key in their own transaction.** So a refusal stores no key: correct the request and send it again with the same key.
- **A repeated run answers as the first did** and changes nothing (`TestActionReplaysItsAnswer`). The same request sent several times at once runs once (`TestActionSentSeveralTimesAtOnceRunsOnce`).
- **A trial publish of actions** (`dry_run=true`) stores no key, like that of a workflow (`TestActionsTrialRunChangesNoRow`).

## Stopping a workflow run (S89)

`stopWorkflowRun` ([S89](../stories/s89.md), PR #1606) needs an `Idempotency-Key`. The key is completed in the same transaction as the stop and its audit entry.

- **The same key again** gives the first answer.
- **A new key** for a run that has ended is 409 `run_closed`.

So a client that got no answer sends the same key again; the console does (`TestStopWorkflowRun`).

## Retrying a workflow run (S88)

`retryWorkflowRun` ([S88](../stories/s88.md), PR #1636) works the same way: the key is completed in the transaction that books the new run.

- **The same key again** gives the first answer and starts nothing more (`TestRetryWorkflowRun`).
- **A new key** for a run that was retried is 409 `already_retried`.

The key guards the request. That a change isn't saved twice is the work of the step's [write key](../workflows/nava-interpreter.md#the-start-of-a-retried-run-s90).

## Diagram

<!-- gen:er area=idempotency -->

## Tables

<!-- gen:tables area=idempotency -->
