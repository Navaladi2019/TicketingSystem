---
title: "Using the TypeScript SDK"
section: operations
status: in-progress
sources: [sdk/ts/package.json, sdk/ts/.nvmrc, sdk/ts/src/index.ts, sdk/ts/src/client.ts, sdk/ts/src/errors.ts, sdk/ts/src/version.ts, sdk/ts/src/total.ts, sdk/ts/test/total.test.ts, make/sdk.mk, scripts/ci/sdk-changed.sh, Taskfile.yml, .github/workflows/ci.yml, docs/quality/ci-pipeline.md, examples/sdk-node/README.md, sdk/ts/src/portal.ts, api/portal.openapi.yaml]
adrs: [ADR-007, ADR-006-A2]
stories: [S25, S21, S47, S48, S49, S51, S76, S70, S85, S87, S89, S88]
operations: [listRecords, getRecord, createRecord, patchRecord, getRecordHistory, listRecordComments, addRecordComment, listRecordTransitions, transitionRecord, listEntityTypes, getEntityTypeCapabilities, listGroups, createEntityType, publishEntityTypeVersion, getEntityTypeVersion, listEntityTypeBackfillFailures, getEntityTypeAccess, putEntityTypeAccess, explainAccess, exportAuditEntries, listRecordRuns, getWorkflowRun, stopWorkflowRun, getWorkflowBoard, retryWorkflowRun]
packages: [sdk/ts]
---

`@nava/sdk` is the TypeScript client for the core API (ADR-007 D10). It runs in Node 20 or later and in browsers. Most of it is generated from `api/openapi.bundled.yaml` into `sdk/ts/src/generated/` by a pinned `openapi-typescript`; a hand-written layer (`sdk/ts/src/client.ts`, `errors.ts`) adds tokens, idempotency keys, versions, cursors and typed errors. It is on the story branch `TICK-801/typescript-sdk` until S25 merges.

## Install

There is no registry package (PLAN-008 D-8-7). Build the tarball, then install it by path:

```sh
task sdk:build                    # npm ci, build into sdk/ts/dist, npm pack -> sdk/ts/nava-sdk-<version>.tgz
cd my-app && npm install ../sdk/ts/nava-sdk-<version>.tgz
```

The CI `sdk` job uploads the same tarball as the `sdk` artifact. The package is ESM only: `import { createClient } from "@nava/sdk"`. In CommonJS, use `await import("@nava/sdk")`; `require` throws `ERR_PACKAGE_PATH_NOT_EXPORTED`.

## Token provider

```js
import { createClient } from "@nava/sdk";

const client = createClient({ baseUrl: "http://127.0.0.1:18080", getToken: async () => myToken() });
```

`getToken` is called before every request and once more after a `401`, and the request is retried once with the new token. The SDK never stores the token. The tenant comes from the token, as for every caller (I2); the SDK cannot choose one. The token comes from your own Keycloak sign-in; `examples/sdk-node/dev-token.mjs` is a local-stack helper only.

## Cookie mode and the sign-in client (S70)

For a page on a tenant's support address, where a [customer signs in](../stories/s70.md):

```js
import { createClient, createPortalClient } from "@nava/sdk";

const signIn = createPortalClient({ baseUrl: location.origin }); // config, puzzle, requestCode, verifyCode, startGuest, lookUpGuest, logout
const client = createClient({ baseUrl: location.origin, cookie: true });
```

With `cookie: true` the SDK sends the browser's session cookie and no `Authorization` header, and does not retry a 401. A client takes either `getToken` or `cookie`, never both. The sign-in types are generated from `api/portal.openapi.yaml`, a separate contract from the main API.

For [guests](../system/nava-portal.md#guests-s72) (S72): `signIn.startGuest` returns the code, `signIn.lookUpGuest` takes it, and on the main client `guestTickets.claim(code, { idempotencyKey })` is for a signed-in customer and `guestTickets.reissueCode` for staff. Never cache or log what `startGuest` and `reissueCode` return: the code is shown once.

## Records

| Call | Request | Notes |
|---|---|---|
| `records.list(type, { filter, sort, pageSize })` | `GET /api/v1/records/{entity}` | async iterator; follows `next_cursor` until the last page. `filter: { status: "new" }` becomes `filter[status]=new`, an array becomes `filter[status][in]=a,b`, and `filter: { assignment_group: { empty: true } }` becomes `filter[assignment_group][empty]=true` (assignment group, assignee or requester only; S76). `sort: "state"` sorts up and `"-state"` down; the default is `-updated_at` (S48) |
| `records.listPage(type, { filter, sort, pageSize, cursor })` | `GET /api/v1/records/{entity}` | one page, with its `next_cursor` and total, for a screen that pages on demand |
| `records.get(type, id)` | `GET /api/v1/records/{entity}/{id}` | returns `{ record, version }` |
| `records.create(type, data, { idempotencyKey })` | `POST /api/v1/records/{entity}` | sends `Idempotency-Key`; a random UUID when you give none. The same key in the same tenant answers the same record |
| `records.update(type, id, patch, { version, state })` | `PATCH /api/v1/records/{entity}/{id}` | merge patch with `If-Match: W/"<version>"` and a fresh `Idempotency-Key`. `state` moves the record to a new state; with an empty `patch` only the state is sent (S48) |
| `records.history(type, id, { cursor, limit })` | `GET /api/v1/records/{entity}/{id}/history` | one page of changes, newest first, without the fields masked for the caller |
| `records.comments.list(type, id, { cursor, limit })` | `GET /api/v1/records/{entity}/{id}/comments` | one page, oldest first; a caller without the `internal` right gets public comments only (S47) |
| `records.comments.add(type, id, body, { visibility, idempotencyKey })` | `POST /api/v1/records/{entity}/{id}/comments` | `public` unless you say `internal` (S47) |
| `records.transitions.list(type, id, { acceptLanguage })` | `GET /api/v1/records/{entity}/{id}/transitions` | the moves the caller may make now, as `[{ to, label }]`; maybe empty (S51) |
| `records.transitions.take(type, id, to, { version, comment, idempotencyKey })` | `POST /api/v1/records/{entity}/{id}/transitions` | moves the record to `to`; an optional `comment` is added as a public comment in the same transaction, before the move (if either fails, neither happens); returns `{ record_id, state, version }` only (S51) |
| `entityTypes.list({ cursor, limit })` | `GET /api/v1/entity-types` | one page, ordered by key (S47) |
| `entityTypes.capabilities(key)` | `GET /api/v1/entity-types/{key}/capabilities` | what the caller may do with the type; a hint for a screen (S47) |
| `groups.list()` | `GET /api/v1/groups` | every live group of the tenant as `{ items: [{ id, path }], truncated }`; tenant admins only, anyone else gets a 403 `NavaProblem` (S76) |

<!-- gen:operations ids=listRecords,getRecord,createRecord,patchRecord,getRecordHistory,listRecordComments,addRecordComment,listRecordTransitions,transitionRecord,listEntityTypes,getEntityTypeCapabilities,listGroups -->

`principals.list(ids)` returns display names for up to 100 ids (ids outside the caller's tenant are absent). `entityTypes.get(key)` (the published version) and `audit.listPage()` are there too. The two [connector](../system/connectors.md) operations, `listAdapters` and `putAdapter` (S85), have generated types but no call of their own yet. Attachments and the admin calls not listed [below](#admin-calls-s49) are not in the v1 layer; the generated types for them are exported (`paths`, `components`, `operations`) and `createRawClient(baseUrl)` gives the raw generated client.

## Admin calls (S49)

Most are for tenant admins only; anyone else gets a 403 `NavaProblem`. The exceptions are in the Notes column. `audit.export` also works for members of the tenant's auditors group. The [admin console](../system/console-admin.md) is built on these.

| Call | Request | Notes |
|---|---|---|
| `entityTypes.create(body, { idempotencyKey })` | `POST /api/v1/entity-types` | the type and its version 1 |
| `entityTypes.publish(key, body, { version, idempotencyKey })` | `POST /api/v1/entity-types/{key}/versions` | the next version; `version` is the one you read and goes in `If-Match`. A stale one is a 412 `VersionConflict` |
| `entityTypes.version(key, n)` | `GET /api/v1/entity-types/{key}/versions/{n}` | one published version; open to any user of the tenant |
| `entityTypes.backfillFailures(key, { cursor, limit })` | `GET /api/v1/entity-types/{key}/backfill/failures` | the records the newest backfill could not rewrite; a non-admin gets 404, not 403 |
| `access.get(key)` | `GET /api/v1/entity-types/{key}/access` | the rules and masks; 404 when none were ever published |
| `access.put(key, { rules, masks }, { version, idempotencyKey })` | `PUT /api/v1/entity-types/{key}/access` | `version` is the one you read, or `0` after a 404 |
| `access.explain({ entity, record, user })` | `GET /api/v1/access/explain` | why that user can or cannot read that record |
| `audit.export(opts, { onProgress, signal })` | `GET /api/v1/audit/entries:export` | the whole file as a Blob, held in memory; `onProgress` gets the bytes so far. 409 while another export runs for the tenant |

**Always send the full `masks` list to `access.put`.** Leaving `masks` out removes every mask, and the hidden fields become visible.

Pass the same `idempotencyKey` when you retry a submit, and a new one after any edit.

<!-- gen:operations ids=createEntityType,publishEntityTypeVersion,getEntityTypeVersion,listEntityTypeBackfillFailures,getEntityTypeAccess,putEntityTypeAccess,explainAccess,exportAuditEntries -->

## Workflow calls (S87)

`workflows` has the calls of the [workflow builder](../system/console-admin.md#workflows-s87). All are for tenant admins; auditors may use `list`, `versions`, `version`, `stepTypes`, `board` and `boardRuns`.

| Call | Request |
|---|---|
| `workflows.list({ cursor, limit })` | `GET /api/v1/workflow-definitions` |
| `workflows.versions(key, { limit })`, `workflows.version(key, n)` | `GET .../{key}/versions`, `GET .../{key}/versions/{n}` |
| `workflows.board(key, { version })` | `GET .../{key}/board`: the runs per step, for a [board](../system/console-admin.md#the-board-of-a-workflow-s88) (S88) |
| `workflows.boardRuns(key, runs, { version, cursor, limit })` | the same with `runs`, which is `failed`, `hidden` or a step's id: one page of its runs, oldest first |
| `workflows.stepTypes()` | `GET /api/v1/workflow-step-types` |
| `workflows.draft(key)` | `GET .../{key}/draft`, with its `etag` |
| `workflows.saveDraft(key, json, { etag, idempotencyKey })` | `PUT .../{key}/draft`; `etag: null` creates one |
| `workflows.discardDraft(key, { etag, idempotencyKey })` | `DELETE .../{key}/draft` |
| `workflows.check(key)` | `POST .../{key}/draft:check` |
| `workflows.publishDraft(key, { etag, includeAlreadyDue, idempotencyKey })` | `POST .../{key}/draft:publish` |
| `workflows.setEnabled(key, enabled, { idempotencyKey })` | `PUT .../{key}/state` |

In a board, a count is `{ count, not_all_counted }`. If `not_all_counted` is true, `count` is `null`. Don't show that as 0.

**`version` and `draft` return the answer as text, and `saveDraft` takes text.** `JSON.parse` rounds long numbers such as `9007199254740993`, so a workflow that was parsed and sent back could change without anyone touching it.

## Run calls (S89)

| Call | Request | Who |
|---|---|---|
| `records.runs(type, id, { cursor, limit })` | `GET /api/v1/records/{entity}/{id}/runs` | staff who may read the ticket |
| `workflowRuns.get(id)` | `GET /api/v1/workflow-runs/{id}` | tenant admins and auditors |
| `workflowRuns.stop(id, { idempotencyKey })` | `POST /api/v1/workflow-runs/{id}:stop` | tenant admins |
| `workflowRuns.retry(id, { idempotencyKey })` (S88) | `POST /api/v1/workflow-runs/{id}:retry`; the answer is the new run, whose `state` is `unknown` until it has started | tenant admins |

If a stop or a retry gets no answer, send it again with the same `idempotencyKey`.

## List totals: `describeTotal`

A list page's `total` is `integer | null` and `total_state` is `exact`, `capped` or `unknown` ([ADR-006-A2](../adr/adr-006-a2.md) A2-1; `total_capped` is deprecated). `unknown` means the count ran out of its time budget: the page is complete, `total` is `null`, and it must never be shown as 0. `describeTotal` (`sdk/ts/src/total.ts`, added in S21 by TICK-1050) turns a page into text:

```js
import { describeTotal } from "@nava/sdk";

let best, listed = 0;
for (const page of pages) {              // pages of one result set, in order
  listed += page.items.length;
  best = describeTotal(page, listed, best);
  render(best.text);                     // "1,234", "1,000+", "150+" or "many"
}
```

| `total_state` | `text` | `value` |
|---|---|---|
| `exact` | the number, `en-US` grouping (`"1,234"`) | `total` |
| `capped` | `"1,000+"` | 1000 |
| `unknown`, `best` is `exact` or `capped` | `best`, kept | `best.value` |
| `unknown`, `listed` ≥ 1 | `"N+"` (`"150+"`) | `null` |
| `unknown`, nothing listed | `"many"` | `null` |

It returns `{ text, state, value }` (`TotalView`). Pass the view of the previous page as `best` so a later `unknown` page does not replace a known total. An `exact` or `capped` page with `total: null` breaks the contract and throws a `TypeError`. `TotalState` and `TotalView` are exported types.

## Errors

Every non-2xx answer throws. The classes are exported from the package.

| Class | When | Fields |
|---|---|---|
| `NavaProblem` | any RFC 9457 problem | `status`, `code` (registered in `api/errors.yaml`), `title`, `detail`, `fields` (`[{ pointer, rule }]`, e.g. `/data/priority enum`), `indexProgress` (on `422 field_not_ready`: how much of the field is indexed, 0 to 100; S48) |
| `VersionConflict` | `412`: the `version` you sent is not the newest | as `NavaProblem` |
| `RateLimited` | `429` | adds `retryAfter`, the advised wait in seconds from `Retry-After` |

Branch on the class or on `code`, never on `title` or `detail`. A body that is not JSON still gives a `NavaProblem` with `code: "unknown"`. The SDK does not retry a 412 or a 429 for you.

## Versioning (D11)

SDK major = API major (`/api/v1` gives `1.x`); a minor is additive; a patch is an SDK fix. The version is in `sdk/ts/package.json` and `SDK_VERSION` (`sdk/ts/src/version.ts`) and is currently `1.0.0-alpha.1`. Every request sends `Nava-SDK: ts/<version>`. The header is diagnostic only: the server never trusts it or decides anything by it.

## Regeneration rule (D-8-5)

Whoever changes the contract regenerates the SDK. Any PR that changes `api/openapi.bundled.yaml` also runs `task sdk:gen` and commits `sdk/ts/src/generated/`. The output is a pure function of the bundle, so two stories that both change the bundle do not count as a new file overlap; a merge conflict in `generated/` is resolved by regenerating, never by hand. Never edit `generated/` by hand.

## The `sdk` CI job

The `sdk` job in `.github/workflows/ci.yml` (TICK-827, RFC-017 CI-E10) runs on the Node pinned in `sdk/ts/.nvmrc`:

1. `make check-sdk-generated`: reruns the generator over the bundle and fails when `sdk/ts/src/generated` differs or gains an untracked file, with `run task sdk:gen and commit the result (CI-E10)`.
2. `make sdk-lint` (strict type-check) and `make sdk-test` (unit and type tests).
3. `make sdk-pack`: the tarball becomes the `sdk` artifact. Nothing is published.

It runs only when `api/`, `sdk/`, `make/sdk.mk`, `scripts/ci/sdk-changed.sh` or `ci.yml` changed (`make ci-sdk-changed`), with the same full-run, lint-only, push and story-branch rules as `temporal-server`; `full-suite` accepts a skipped `sdk` only when that step said `false`. Budget: about 1 minute, timeout 10 (`docs/quality/ci-pipeline.md`).

The SDK's integration tests against the running stack (`sdk/ts/test/integration/`, TICK-829) run in the `stack` job as the stack case `sdk_ts`. On a laptop, with the stack up and seeded: `make sdk-integration`.

## Local commands

| Command | What it does |
|---|---|
| `task sdk:gen` | regenerate `sdk/ts/src/generated/` from the bundle |
| `task sdk:test` | strict type-check and the SDK tests |
| `task sdk:build` | build into `sdk/ts/dist` and `npm pack` the tarball |

A worked example is `examples/sdk-node/` (S25). See [S25](../stories/s25.md) and [ADR-007](../adr/adr-007.md).
