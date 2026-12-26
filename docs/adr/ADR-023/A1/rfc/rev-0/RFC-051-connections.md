---
type: rfc
id: RFC-051
title: "Connections: how an installed app calls an outside system without seeing the key"
status: DRAFT (rev 0, for critique round 1)
date: 2026-12-26
issue: TICK-704
becomes: "ADR-023-A1 (amendment to ADR-023)"
also_amends: "ADR-012-A2 A2-3, A2-4, A2-8 (one more action that needs a second admin)"
main_read_at: 30adf313
---

# RFC-051: Connections

**What changes:** an admin can give an installed app a named connection to one outside system. The app asks for "create an issue in Jira"; our platform adds the address and the key and makes the call.
**Why:** apps can't call other systems today. If they could do it freely, an app could leak a customer's key, reach our internal network, or send tickets anywhere.
**What you'll see when it's done:** an app creates an issue in the customer's Jira. The key appears in no screen, log or app code. If Jira's answer gets lost, the issue isn't created twice.
**Codes used below:**
- **ADR-023** = the accepted design for connectors and stored secrets, **ADR-025** = for app accounts and keys, **ADR-012-A2** = for changes to an app that need a second admin. Their D*n* and A2-*n* are cited with the document's name; a bare **D*n*** is a decision here.
- **Installation** = one app installed for one customer. **Operation** = one call that a connection allows. **Execution** = one run of an app's handler, including its retries. **Engine** = the separate program that runs app code. **`nava-worker`** = our service that makes the calls. **`records:*`** = the permission to read or write tickets.
- **AR-033** = the open risk that our outgoing HTTP client has no address check unless a caller asks for one. **TICK-706** = the design of the apps platform, the first user of connections. **S85, S86** = the stories that build the secret store and its first outgoing use. **I1 to I9** = the invariants in ADR-001.

> **Invariants source.** The issue has no project, so no project description defines invariants and that check is **incomplete**. Checked against ADR-001 I1 to I9 (section 6).

## 1. Summary

- **Amend ADR-023; no new ADR and no second store.** ADR-023 already decides storage, encryption, who may unlock, and the call wrapper. Only the connection itself is open.
- **One connection = one installation, one base URL, one credential, and a list of operations.** App code names an operation and gives values. It never gives a URL, a header or a key.
- **A call that can't be repeated safely is sent at most once.** If its answer is lost, the app gets `outcome_unknown`. This is the main trade-off.
- **A second admin approves a connection for an app that can reach tickets.** Otherwise one admin could point the app at their own server and read tickets that are hidden from them.
- **AR-033 closes in code separately,** by making every caller state its address policy (section 5).
- **Nothing is built from this until TICK-706 is accepted,** because nothing can use a connection before that.

## 2. Gap check

| TICK-704 "Must cover" | Result | Where |
|---|---|---|
| Credential reference | **Covered** | ADR-023 D1 (one store), D4 (credential belongs to its destination), Consequences row TICK-704 (kind `connection`) |
| Base URL or host allow-list, path templates | **Open** | RFC-049 §7 leaves "hosts, paths, limits and AR-033" to this issue → D1 to D4 |
| Secret never visible to tenant code | **Covered for storage**, one hole open | ADR-023 D3, D6, D9. Open: the outside system can repeat the key in its answer → D7 |
| Secret never in definitions, logs or audit | **Covered for the store**, one hole open | ADR-023 D4, D6, D7, D8. Open: an admin can paste a key into a path or fixed header → D3 |
| Every call uses `EgressPublicOnly` | **Rule covered**, default open | ADR-023 D18; `docs/architecture/outbound-egress.md`. Code: section 5 |
| Timeouts | **Mechanism covered**, values open | ADR-023 D18 → D8 |
| Response-size cap, per-tenant rate limits | **Open** | → D8 |
| Runs in a Temporal activity | **Covered** | RFC-049 §3 (secret opened inside the activity), which ADR-023 makes normative |
| Idempotency key | **Partly covered** | ADR-023 D18: retry only with a key. Open: where the key comes from, and systems that accept none → D5, D6 |
| 3xx is a failure | **Covered** | `outbound-egress.md` (refused by default); ADR-023 D4 (no credential to another host) |
| App identity | **Covered** | ADR-025 D1, D2. Its keys are for calls **to** us and never enter this store |

**Found during the check, not in the issue:** ADR-012-A2 needs a second admin before an app's key can reach tickets, but says nothing about where the app may send them. → D9

## 3. Decisions

| # | Decision | What it prevents |
|---|---|---|
| **D1 · one installation owns it** | A connection belongs to exactly one `app_installation`. `nava-worker` takes the installation from its own execution record, never from app code. The app names the connection by its key, unique per installation. A name it doesn't own gives the same `connection_not_found` as one that doesn't exist. Before loading the secret, the worker checks in the same transaction that the installation is `enabled` and that the connector `connection.http` is on (new in ADR-023's catalogue, off by default). Uninstall deletes connections, then their secrets. | One app using another app's key |
| **D2 · one base URL, no host list** | `https`, a host, port 443 or 8443, and an optional path. No user info, query, fragment or placeholder. An app that needs two hosts gets two connections. A changed base URL needs a new credential value (ADR-023 D4). | A key sent to a second host. A wildcard such as `*.example.com` that covers a host someone else controls |
| **D3 · operations are declared** | Each has a key, method, path template, allowed query names, fixed headers, a request type (JSON or none) and a repeat mode (D6). The API refuses hop-by-hop headers, `Host`, `Content-Length`, `Cookie`, `Authorization`, `Proxy-*`, trace headers, the credential's header and the idempotency header. Fixed values are stored in clear and shown to every admin; we can't detect a key pasted into one (C6). | App code choosing its own path or headers. Request smuggling |
| **D4 · values can't leave their place** | A path placeholder fills one whole segment and is percent-encoded. Empty values, `.`, `..` and values with `/`, `\`, `%` or a control character are refused with `invalid_parameter`; nothing is sent. Query values are encoded and must use a declared name. The final URL must still start with the base URL. | A value such as `../admin` reaching another path on the same host with the customer's key |
| **D5 · the idempotency key is ours** | App code gives each call a `call_key`, unique in its execution. The key is a SHA-256 over tenant, installation, execution, operation and `call_key`. The execution id is a random uuid from the worker and stays the same across Temporal retries. | A retried handler making new keys. App code choosing a key that collides with another app's |
| **D6 · three repeat modes** | **`repeatable`:** GET, HEAD, PUT, DELETE. May be retried. **`keyed`:** the outside system accepts an idempotency header, whose name the operation gives; may be retried with the same key. **`once`:** the default for POST and PATCH. Never retried. The worker commits a row in `app_connection_call` **before** sending. A repeat that finds this row without a result gets `outcome_unknown`; one that finds a result gets its status with `replayed: true` and no body. | Two issues or two payments after a crash (I7) |
| **D7 · what comes back** | Status, `Content-Type`, `Retry-After` and the body; no other header. If the body contains the credential as stored, or in its Basic form, the call fails with `response_contains_credential`. The app gets our code for any failure, never a network error text. | A debugging endpoint that echoes our request giving the key to app code |
| **D8 · limits** | Section 4. All attempts and waits count toward the handler's own deadline. | One slow system or one tenant using up the workers |
| **D9 · a second admin for apps that reach tickets** | While `access_two_person` is on and the installation has any `records:*` scope, these need an approved `app_access` request with the new action `connection`: creating a connection, changing its base URL, operations or authentication, and entering a new credential. The approval names the installation, the requester and a hash of the full definition without the secret; the approver sees the definition. It works once (ADR-012-A2 A2-5). A request to add a `records:*` scope, or a rule that names the app, also lists the app's connections and who last changed each. **One admin is enough** to delete a connection or disable the app. | One admin who can't see HR cases pointing the HR app at their own server. A new credential for the same shared service counts too: it can be the admin's own account there |
| **D10 · authentication** | `none`, `header` (a name and optional prefix, such as `Authorization: Bearer`) or `basic` (the user name is configuration, the password is the secret). Never in a URL. | Keys in the outside system's access logs |

**Who runs what.** App code runs in the engine, which holds no key (ADR-023 D9). It asks `nava-worker`, which makes the call through `adapter.Invoke` in the activity that is running the handler. How the engine and worker talk is TICK-706's decision; D1 binds it: the worker supplies tenant, installation and execution.

```mermaid
sequenceDiagram
  participant E as Engine (app code)
  participant W as nava-worker
  participant D as PostgreSQL
  participant X as Outside system
  E->>W: operation, values, call_key
  W->>D: installation enabled, connector on, load connection and sealed secret
  W->>D: if mode is once, commit the call row
  Note over W: open the secret, no database connection held
  W->>X: HTTPS, public address only, no redirect
  X-->>W: answer, size capped
  W->>D: if mode is once, store the status
  W-->>E: status, two headers, body
```

### Tables

| Table | Shape |
|---|---|
| **`app_connection`** | PK `(tenant_id, id)`. `installation_id` (FK with `tenant_id`), `connection_key`, `base_url`, `auth_scheme`, `auth_config jsonb`, `operations jsonb` (at most 64 KiB), `credential_ref` (FK to `tenant_secret`), `version`, `updated_by`, timestamps. `UNIQUE (tenant_id, installation_id, connection_key)`, `UNIQUE (tenant_id, credential_ref)`. CHECK: no credential exactly when the scheme is `none`. Audited. `nava_app` reads and writes; `nava_worker` reads |
| **`app_connection_call`** | Mode `once` only. PK `(tenant_id, installation_id, execution_id, call_key)`. `operation`, `request_hash`, `state` (`started`, `done`), `status`, `created_at`. No body and no foreign key to the connection, so deleting one doesn't erase the protection. The same `call_key` with another request gives `call_key_reused`. `nava_worker` inserts, reads and updates `state` and `status`. Kept 7 days; TICK-706 must keep a handler's retries well below that. Exempt from audit: no tenant content |

Both have forced row-level security and the standard tenant policy. Purging the second table needs two cross-tenant policies for `nava_purge`, **which the CTO must sign off** (as in ADR-025). `tenant_secret`'s `kind` gains `connection`, under the outbound key pair. Tenant removal deletes connections before secrets (ADR-022). The Postgres & Data Modeling Specialist should review the DDL.

### API

Under `/api/v1/app-installations/{id}/connections`. Only a tenant admin who is a person; no app scope exists for it. Writes take `Idempotency-Key`, and updates and deletes take `If-Match`. The credential is a value in the body, and answers show only `credential_set` and `replaced_at`. There is no "test connection" button: ADR-023 D18 forbids calls that nobody asked for, and a test the admin asks for is left to TICK-706.

| Operation | Scenarios |
|---|---|
| Every operation | 401; 403 for a non-admin, a host backend and an app; 404 for another tenant's id, same as unknown |
| `GET /`, `GET /{connection_id}` | 200, never a credential |
| `POST /` | 201; a replay writes once. 409 key taken, or `second_approval_required`. 422 for a bad base URL, template, header, mode or missing credential. A refusal writes nothing |
| `PUT /{connection_id}` | 200. 412 stale. 422 `credential_required` for a new base URL without a value. 409 as above, also when the approval is used, expired, or for another definition |
| `DELETE /{connection_id}` | 204 with one admin; the secret is gone |

## 4. Limits

**Proposed, not measured.** They bound the damage and aren't performance targets; the story puts them in `docs/budgets.md`.

| Limit | Value | Reason |
|---|---|---|
| One attempt | 10 s default, 30 s maximum per operation | 10 s is today's client default |
| Attempts | 3 in all, for `repeatable` and `keyed`, after a timeout, 429, 502, 503 or 504 | `Retry-After` is honoured if it fits the deadline |
| Request body | 256 KiB | |
| Response body | 1 MiB **after decompression**; above that `response_too_large` | The engine's memory cap is 64 MiB (TICK-705). A compressed answer can't get past the limit |
| Calls in flight | 5 per tenant per worker | A slow system holds five calls, not the whole worker |
| Rate | 120 a minute per tenant, of which one installation gets at most half; above that `rate_limited`, nothing sent | Same half share as ADR-025 D12 |
| Size | 10 connections per installation, 50 operations each | |

The existing limiter (`internal/platform/ratelimit`) counts per process, so with *n* workers a tenant can reach *n* times the rate. Accepted as C3 below.

## 5. AR-033

**State of `main` at `30adf313`:** still open in code.

- `EgressAny` is the zero value (`internal/platform/telemetry/egress.go:21`). I ran a probe: a client built with `OutboundOptions{}` reached a loopback server.
- **No caller is exposed today.** The one caller that takes a customer's URL, the AI model adapter, sets `EgressPublicOnly` in its constructor (`internal/ai/model/openaicompat/openaicompat.go:43`). Its tests refuse loopback, private and metadata addresses, and a DNS answer that changes; I ran them, all pass. The agent client in PR #1460 (TICK-1344, in review) sets it too.
- So the register's own exit condition is met for that first caller, and its text "no such caller exists today" is out of date. **The next caller can still forget,** so I wouldn't close the row on that alone.

**The change that closes it:**

1. `NewOutboundClient` takes the policy as a required argument, so leaving it out doesn't compile. The zero value of `Egress` becomes invalid and returns an error.
2. The five production calls that rely on the default state `EgressAny`: two in `cmd/nava-core`, one each in `cmd/nava-groupsync`, `cmd/nava-onboard` and `internal/operatorcli`. All reach addresses that we configure. Tests change the same way.
3. A lint rule (`forbidigo`) allows `telemetry.EgressAny` only in those places and in the AI adapter's client for our own models. A new use needs a reviewed change to `.golangci.yml`.
4. Red first: a test that the zero value is refused. Then update `outbound-egress.md` and set AR-033 to Closed, reopened by any new entry on the lint list that takes a customer's URL.

**Ships in TICK-1672** (S86). It builds `adapter.Invoke`, the one path for outgoing connector calls (ADR-023 D18). These four points aren't in its text yet; the Technical Lead needs to add them. **Cost:** it waits behind S85 and S86, so AR-033 stays open until then, with no exposed caller. To close it sooner, the same four points work as a small separate PR to `main`; they depend on nothing. Connections must not be released while AR-033 is open.

## 6. Invariants

| | Check |
|---|---|
| **I1, I2** | Forced row-level security on both tables. Tenant, installation and execution come from the worker, never from app code |
| **I3** | No new role. Two new purge policies, to be signed off |
| **I4, I5** | A connection, its secret and its audit entry commit together. Other tenants', other apps' and unknown names give one answer |
| **I6** | Calls run in activities. Workflow history holds ids, never a body or key |
| **I7** | D5 and D6. **Limit:** `keyed` and `repeatable` rely on the outside system behaving as the admin declared (C2) |
| **I8** | App code has no network, key or Temporal access |
| **I9** | An outside system that calls back into our API starts a new chain, as in ADR-025 R3. Only rate limits stop such a loop. TICK-706 settles R3 |

## 7. Options considered

| Option | Why it lost |
|---|---|
| **Close TICK-704 and leave the rest to TICK-706** (runner-up) | It fits, since TICK-706 is the only user. But TICK-706 already carries the manifest, events, engine service and database gateway, and D6 and D9 need their own security review |
| New ADR | Every decision hangs on ADR-023's store, destination rule and call wrapper. A second document could contradict it |
| A host allow-list per connection | One credential could go to several hosts, against ADR-023 D4 |
| App code gives a full URL, checked against a list | Checking a URL and calling it can disagree. With templates there is nothing to parse |
| Connections shared by all of a tenant's apps | Any app could use any key. Trigger: a tenant enters the same key for a third app |
| Retry everything with an idempotency header | Systems that ignore the header would act twice |
| Record every call, not only `once` | One more write per read call, with no gain |
| Second admin only when the host changes | On a shared service, a new key or path is a new recipient (D9) |
| OAuth 2 client credentials now | Needs a token cache, a second address and refresh handling. Trigger: the first customer system that offers nothing else |

## 8. Risks

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **C1** | An outside system can return the key in a changed form, such as reversed or hashed, and D7 won't see it | Security & Multi-Tenancy Reviewer | A tenant can install apps it didn't write |
| **C2** | A wrongly declared `keyed` or `repeatable` operation can act twice | Solution Architect | First report of a double action |
| **C3** | Rate and in-flight limits are per worker process | Technical Architect | More than four workers, or a complaint from an outside system |
| **C4** | The approver sees the address, but can't see whose account a new key belongs to | Security & Multi-Tenancy Reviewer | A key turns out to be the requester's own |
| **C5** | An app that may read tickets can send them to its approved address. That is what the second admin agrees to | Security & Multi-Tenancy Reviewer | A tenant asks for field-level limits on what leaves |
| **C6** | A key that an admin pastes into a path or fixed header is stored in clear. The API docs and the screen must say so | Security & Multi-Tenancy Reviewer | First such key found |
| **K1** (ADR-023) | A taken-over `nava-worker` can read every tenant's outgoing keys. Connections add more keys to that | Security & Multi-Tenancy Reviewer | As in ADR-023 |

## 9. Acceptance tests

| # | Must show |
|---|---|
| **CI-C1** | Tenant B's connection, another app's connection in the same tenant, and an unknown name give the same answer, and no request is sent |
| **CI-C2** | Through the real connection call: loopback, private, link-local and metadata addresses, `http`, another port, and a DNS answer that changes are refused. A redirect fails, and its target gets no request |
| **CI-C3** | Every D4 value is refused before sending. A fuzz test: no accepted value changes the host or leaves the base path |
| **CI-C4** | A marker key is in no log, span, metric, audit entry, workflow history, export, stored reply or call row. An outside system that repeats it, plain or in Basic form, causes `response_contains_credential` |
| **CI-C5** | Mode `once`: kill the worker after the request is received and before the result is stored. The retry gets `outcome_unknown` and the outside system has exactly one request. Two attempts at once: one request |
| **CI-C6** | Mode `keyed`: every retry of one execution carries the same key; two executions never share one |
| **CI-C7** | A 1 MiB + 1 answer, and a small compressed one that expands past 1 MiB, fail with `response_too_large` |
| **CI-C8** | Tenant A at its rate or in-flight limit doesn't delay or refuse B |
| **CI-C9** | On an app with `records:read`, one admin alone can't create a connection, change it or enter a new key: `409`, nothing written. An approval for another definition, or used twice, is refused. Delete works alone |
| **CI-C10** | After uninstall or disable, the next call fails; after uninstall, no connection or secret row is left |
| **CI-C11** | A changed base URL without a value: 422, nothing written, no request to the new address |

## 10. Not verified

- The numbers in section 4 (no load data).
- That `go vet` and all tests pass with section 5's change. I counted the calls with a search; I didn't make the change.

## 11. Questions for the reviewers

1. **Security & Multi-Tenancy Reviewer:** is D9 the right line? It also makes an urgent key replacement wait for a second admin, although deleting the connection doesn't.
2. **Technical Architect:** does CI-C5's crash order hold when Temporal starts a second attempt while the first still runs?
3. **CTO:** sign-off for the two purge policies; and AR-033 in TICK-1672, or as its own PR now?

No question for the owner: no tenant-isolation gap, no vendor and no recurring cost.
