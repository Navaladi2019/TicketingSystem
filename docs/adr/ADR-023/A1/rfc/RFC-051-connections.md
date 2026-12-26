---
type: rfc
id: RFC-051
title: "Connections: how an installed app calls an outside system without seeing the key"
status: REVISED (rev 1, after critique round 1)
date: 2026-12-26
issue: TICK-704
becomes: "ADR-023-A1 (amendment to ADR-023)"
also_amends: "ADR-012-A2 A2-3, A2-4, A2-7, A2-8 (new action; what an add_scope approval covers)"
main_read_at: 30adf313
---

# RFC-051: Connections

> **Archived as the reviewers approved it (rev 1, 2026-12-25).** [ADR-023-A1](../../../ADR-023-A1-connections.md) wins where they differ. It changes seven points:
> 1. `once` calls use HTTP/1.1 only.
> 2. The worker never puts an idempotency header name in the header map of a `once` call.
> 3. The 6-day check also covers the claim from `not_sent` to `started`.
> 4. `request_hash` is plain SHA-256. **There is no `NAVA_CONNECTION_HASH_KEY_FILE`.**
> 5. Uninstall updates the installation row before it deletes connections.
> 6. After a suspension, the guessed key isn't always gone: an admin can enter the same one again.
> 7. AR-033 ships in TICK-1703.
>
> **[ADR-023-E1](../../../ADR-023-E1-key-again-for-changed-operations.md)** (PROPOSED, 2026-12-26) changes D2 to D4, "Refused header names", §4 (Size), CI-C3 and CI-C11, and wins over both.

**What changes:** an admin can give an installed app a named connection to one outside system. The app asks for "create an issue in Jira"; our platform adds the address and the key and makes the call.
**Why:** apps can't call other systems today. If they could do it freely, an app could leak a customer's key, reach our internal network, or send tickets anywhere.
**What you'll see when it's done:** an app creates an issue in the customer's Jira. The key appears in no screen, log or app code. If Jira's answer gets lost, the issue isn't created twice.
**Codes used below:**
- **ADR-023** = the accepted design for connectors and stored secrets, **ADR-025** = for app accounts and keys, **ADR-012-A2** = for changes to an app that need a second admin. Their D*n* and A2-*n* are cited with the document's name; a bare **D*n*** is a decision here.
- **Installation** = one app installed for one customer. **Operation** = one call that a connection allows. **Execution** = one run of an app's handler, including its retries. **Engine** = the separate program that runs app code. **`nava-worker`** = our service that makes the calls. **`records:*`** = the permission to read or write tickets.
- **Execution id** = the number that stays the same for one execution, however often it is retried. **Call row** = our note that a call was sent. **Claim** = writing that note before sending.
- **TA-, SEC-, DM-** = findings of the Technical Architect, the Security & Multi-Tenancy Reviewer and the Postgres & Data Modeling Specialist in round 1.
- **AR-033** = the open risk that our outgoing HTTP client has no address check unless a caller asks for one. **TICK-706** = the design of the apps platform, the first user of connections. **S85, S86** = the stories that build the secret store and its first outgoing use. **I1 to I9** = the invariants in ADR-001.

> **Invariants source.** The issue has no project, so no project description defines invariants and that check is **incomplete**. Checked against ADR-001 I1 to I9 (section 6).

## 1. Summary

- **Amend ADR-023; no new ADR and no second store.** ADR-023 already decides storage, encryption, who may unlock, and the call wrapper. Only the connection itself is open.
- **One connection = one installation, one base URL, one credential, and a list of operations.** App code names an operation and gives values. It never gives a URL, a header or a key.
- **A call that can't be repeated safely is sent at most once.** If its answer is lost, the app gets `outcome_unknown`. This is the main trade-off.
- **A second admin approves a connection for an app that can reach tickets.** Otherwise one admin could point the app at their own server and read tickets that are hidden from them.
- **AR-033 closes in its own PR to `main`,** by making every caller state its address policy (section 5).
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
| **D1 · one installation owns it** | A connection belongs to exactly one `app_installation`. `nava-worker` takes tenant, installation and execution from its own execution record, never from app code. The app names the connection by its key, unique per installation. A name it doesn't own gives the same `connection_not_found` as one that doesn't exist. **Before every attempt, retries included,** one read transaction checks that the installation is `enabled`, that the connector `connection.http` is on (new in ADR-023's catalogue, off by default) and that the connection isn't suspended, and loads the secret, only of kind `connection`. Uninstall deletes connections, then their secrets. | One app using another app's key. A disabled app that still sends its retries |
| **D2 · one base URL, no host list** | `https`, a host, port 443 or 8443, and an optional path. No user info, query, fragment, placeholder, `%`, `\`, or `.` or `..` segment. An app that needs two hosts gets two connections. A changed base URL needs a new credential value (ADR-023 D4). | A key sent to a second host. A wildcard such as `*.example.com` that covers a host someone else controls |
| **D3 · operations are declared** | Each has a key, method, path template, allowed query names, fixed headers, a request type (JSON or none) and a repeat mode (D6). **A template starts with `/`,** and its fixed segments follow D4's rules for values. **Adding an operation or changing a path template needs a new credential value,** or `422 credential_required`; removing one doesn't. Refused header names are listed under the table. Fixed values are stored in clear and shown to every admin (C6). | App code choosing its own path or headers. An admin who doesn't know the key sending it to a new place. Request smuggling |
| **D4 · values can't leave their place** | A path placeholder fills one whole segment and is percent-encoded. Empty values, `.`, `..` and values with `/`, `\`, `%` or a control character are refused with `invalid_parameter`; nothing is sent. Query values are encoded and must use a declared name. **The URL is built from parts, never by joining text.** Before sending, scheme, host and port must equal the base URL's, and the base path must match segment by segment. | A value such as `../admin`, or a template such as `@attacker.net/x`, taking the key elsewhere |
| **D5 · one id per execution, one key per call** | **The execution id is an input of the activity.** Workflow code derives it from tenant, installation, handler and the id of the trigger (the event's outbox row, or the schedule and its planned time). It is never made inside the activity and never uses `RunID`. App code gives each call a `call_key` of 1 to 128 bytes, unique in its execution. The key sent to a `keyed` system is a SHA-256 over tenant, installation, execution, **connection id**, operation and `call_key`. | A retry, a workflow reset or an event delivered twice making new keys. Two connections with the same operation sharing one key |
| **D6 · three repeat modes** | **`repeatable`:** GET, HEAD, PUT, DELETE. May be retried. **`keyed`:** the outside system accepts an idempotency header, whose name the operation gives; may be retried with the same key. **`once`:** the default for POST and PATCH. Sent at most once, by the claim described below. **No mode sends anything 6 days after the trigger:** `execution_expired`. | Two issues or two payments after a crash (I7) |
| **D7 · what comes back** | Status, `Content-Type` as a parsed media type, `Retry-After` as a number of seconds, and the body; no other header. Text only: a `Content-Encoding` that we didn't decode, a charset other than UTF-8 or a body that isn't valid UTF-8 fails with `response_unsupported`. For every status, the body is searched for the credential and its Basic form three times: as received, after JSON unescaping, after URL decoding. **A hit suspends the connection** (below). The app gets our code for any failure, never a network error text. | A debugging endpoint that echoes our request giving the key to app code. App code testing guesses of a weak password |
| **D8 · limits** | Section 4. A call over the rate or in-flight limit is refused at once with `rate_limited`; it never waits in the activity. One client has a 30 s timeout, and each operation sets its own deadline. All attempts and waits count toward the handler's own deadline. | One slow system or one tenant using up the workers |
| **D9 · a second admin for apps that reach tickets** | While `access_two_person` is on and the installation has any `records:*` scope, these need an approved `app_access` request with the new action `connection`: creating a connection, changing its base URL, operations or authentication, and entering a credential, **a replacement for a leaked one included**. What an approval covers is listed below. **One admin is enough** to delete a connection, to clear its key, or to disable the app. | One admin who can't see HR cases pointing the HR app at their own server. A new key for the same shared service counts too: it can be the admin's own account there |
| **D10 · authentication** | `none`, `header` (a name and optional prefix, such as `Authorization: Bearer`) or `basic` (the user name is configuration without `:`, the password is the secret). A credential has at least 8 bytes. Never in a URL. | Keys in the outside system's access logs. A short password found in an answer by chance |

**Refused header names (D3).** Hop-by-hop headers, `TE`, `Accept-Encoding`, `Host`, `Content-Length`, `Cookie`, `Authorization`, `Proxy-*`, `Forwarded`, `X-Forwarded-*`, `X-Real-IP`, `X-HTTP-Method-Override`, trace headers, `Idempotency-Key`, `X-Idempotency-Key`, and the connection's own credential and idempotency headers. The same list applies to the name chosen for the `header` scheme, except `Authorization`. **The two idempotency names matter for `once`:** Go's HTTP client resends a POST by itself when it carries one of them. In a probe, a server that dropped the connection after reading the POST received it twice; without the header, once. Only `keyed` sets its header, and there a resend carries the same key.

### How `once` works

1. Do everything that can fail first: D1's checks, limits, URL, opening the secret.
2. **Claim, and commit, before sending.** The same statement checks with the database clock that `now()` is less than 6 days after the trigger's time. The other two modes check this in D1's read transaction.

| What the claim finds | What happens |
|---|---|
| No row | Insert it as `started`, commit, send |
| `not_sent`, same request | `UPDATE … SET state = 'started' WHERE … AND state = 'not_sent'`. Send only if it changed one row |
| `started` | `outcome_unknown`; nothing is sent |
| `done` | The stored outcome and status with `replayed: true`, no body; nothing is sent |
| Any state, another `request_hash` | `call_key_reused`; nothing is sent |

3. **Store the result** with `context.WithoutCancel` and a 5 s limit, so a cancelled attempt still records it.
   - `not_sent`, only if no connection to the outside system was ever ready (`httptrace` `GotConn` never fired). That covers name lookup, refused addresses and TLS failures. It is stricter than the Technical Architect's `WroteRequest`: a server may act on a request that we failed to finish writing.
   - `done`, with our outcome code and the status.
   - If storing fails, the row stays `started`, and a call that succeeded is later reported as `outcome_unknown`. Known and accepted.

**Why overlapping attempts are safe:** only the attempt whose claim commits sends anything. Temporal can run two at once.

**Why the 7-day purge is safe:** a row is never older than its trigger, so it still exists when the 6-day limit stops all sending. The day between them covers a call in progress and clock differences.

**`request_hash`** is an HMAC-SHA-256 over connection id, operation, and the values and body that the app supplied, each with its length. The built URL is left out, so an admin's edit between retries doesn't look like another request. Its key is a new file of 32 random bytes, `NAVA_CONNECTION_HASH_KEY_FILE`, the same on every `nava-worker` and held by nothing else. `nava-worker` can't use ADR-023's pepper, which only `nava-core` holds. Without the file, `once` calls are refused with `connection_unavailable`. If it is replaced, retries then in progress get `call_key_reused` and send nothing.

**Limitation:** a replay has no body. A handler that creates an issue and then fails can't get the issue's number on its retry. Storing parts of the body would put tenant content in the call row (CTO ruling). TICK-706 must revisit this before the first app with more than one step.

### Suspension after a repeated key

1. The worker sets `suspended_at` on the connection and writes an audit entry, in one transaction. Only then does the app get `response_contains_credential`. If the transaction fails, the activity fails and app code doesn't continue.
2. Every later call gets `connection_suspended`.
3. **Who may turn it back on:** a tenant admin who is a person, **by entering a credential**. There is no separate "resume". D9 applies as for any new credential, so with `records:*` a second admin is needed. The key that was being guessed is gone by then, so guessing at it can't continue. The admin should first remove the operation that repeats the key.

Up to five calls per worker may already be in flight when the first hit arrives. They can still tell app code a little (C1).

### What an approval covers

| Approval | Stores | Checked when it is used |
|---|---|---|
| **`connection`** (new) | Create or update; for an update, the connection id and its `version`; the full definition; whether a new credential will be entered; installation; requester | All equal the request being made, and the `version` is still current. Otherwise `409 request_mismatch`, nothing written |
| **`add_scope`** (extended) | Also the id and `version` of **every** connection of the installation, read by the server when the request is filed | The set is the same: none added, removed or changed. Otherwise `409 request_mismatch` |

- The approver sees the definition itself, not a hash. A request to add a `records:*` scope, or a rule that names the app, lists the app's connections and who last changed each.
- The screen says that we can't tell whose account a new key belongs to, and asks the approver to confirm it with the requester (C4).
- **One lock for all of it.** Every connection write, including a new or cleared key, takes `SELECT state, scopes … FROM app_installation … FOR NO KEY UPDATE`. Only after that does it read the scopes and `access_two_person`, count connections, and check `state = 'enabled'` (for delete and clear, any state). This conflicts with the `UPDATE` that scope changes and uninstall already make (ADR-025 D15), so they can't overlap. The installation's own `version` doesn't change.
- Lock order: change request, installation, connection, secret.
- Every such write raises the connection's `version`. Suspension doesn't, because it changes nothing that was approved.

**Clearing a key.** One admin can clear it at once: calls get `credential_needed`, the definition stays, and entering the new key follows D9. The screen says that only revoking the key at the provider ends a leak.

**Who runs what.** App code runs in the engine, which holds no key (ADR-023 D9). It asks `nava-worker`, which makes the call through `adapter.Invoke` in the activity that is running the handler. How the engine and worker talk is TICK-706's decision; D1 binds it: the worker supplies tenant, installation and execution.

```mermaid
sequenceDiagram
  participant E as Engine (app code)
  participant W as nava-worker
  participant D as PostgreSQL
  participant X as Outside system
  E->>W: connection, operation, values, call_key
  W->>D: installation enabled, connector on, not suspended, load connection and sealed secret
  Note over W: check limits, build the URL, open the secret<br/>no database connection held
  W->>D: if mode is once, claim the call and commit
  W->>X: HTTPS, public address only, no redirect
  X-->>W: answer, size capped
  Note over W: search the answer for the key
  W->>D: if mode is once, store outcome and status
  W-->>E: status, two headers, body
```

### Tables

| Table | Shape |
|---|---|
| **`app_connection`** | PK `(tenant_id, id)`. `installation_id` (FK with `tenant_id`), `connection_key`, `base_url`, `auth_scheme`, `auth_config jsonb`, `operations jsonb`, `credential_ref` (FK `(tenant_id, credential_ref)` to `tenant_secret`), `suspended_at`, `version`, `updated_by`, timestamps. `UNIQUE (tenant_id, installation_id, connection_key)`, `UNIQUE (tenant_id, credential_ref)`. `CHECK (octet_length(operations::text) <= 65536)`. CHECK: scheme `none` has no credential. Any other scheme without one means "key needed". Audited. No further index |
| **`app_connection_call`** | Mode `once` only. PK `(tenant_id, installation_id, execution_id, call_key)`. `connection_id` (no foreign key, so deleting a connection doesn't erase the protection), `operation`, `request_hash`, `state` (`started`, `not_sent`, `done`), `outcome` (our closed code), `status`, `created_at` (database clock). `CHECK (octet_length(call_key) BETWEEN 1 AND 128)`. CHECK: `done` has an outcome. Plain index on `(created_at)` for the purge. Exempt from audit: no tenant content |
| **`access_change_request`** (ADR-012-A2) | Action `connection` joins `key` and `add_scope`. New columns: `connection_op`, `connection_id`, `connection_version`, `connection_definition jsonb`, `credential_change`, and `connection_versions jsonb` for `add_scope`. The CHECK that ties columns to a kind gains both cases. `nava_app` may insert them, never update them |

| Role | `app_connection` | `app_connection_call` | Other tables |
|---|---|---|---|
| `nava_app` | SELECT, INSERT, DELETE. UPDATE on named columns, never `tenant_id`, `id`, `installation_id` or `connection_key` | none | as today |
| `nava_worker` | SELECT. UPDATE on `suspended_at` only | SELECT. INSERT without `created_at`. UPDATE on `state`, `outcome`, `status` | `app_installation`: SELECT `(tenant_id, id, state)`. `tenant_secret`: its policy gains kind `connection`. `audit_log`: INSERT for the suspension entry, generated from `db/audited-tables.yaml` |
| `nava_purge` | none | DELETE. SELECT on the four key columns and `created_at` | |

- Both new tables have forced row-level security and the standard tenant policy. Two extra policies let `nava_purge` work across tenants, one for SELECT and one for DELETE, each `USING (created_at < now() - interval '168 hours')`. **The CTO signed these off.** When ADR-022's story lands, both gain its tenant-state clause.
- `tenant_secret`'s `kind` gains `connection`, under the outbound key pair.
- Tenant removal and export (ADR-022 D16): `app_connection` is exported without `credential_ref`, `delete: rows`, `external: [secrets]`. `app_connection_call` is `export: none`, `delete: rows`. Connections are deleted before secrets.

### API

Under `/api/v1/app-installations/{id}/connections`. Only a tenant admin who is a person; no app scope exists for it. Writes take `Idempotency-Key`, and updates and deletes take `If-Match`. The credential is a value in the body, and answers show only `credential_set`, `replaced_at` and `suspended_at`. There is no "test connection" button: ADR-023 D18 forbids calls that nobody asked for, and a test the admin asks for is left to TICK-706.

| Operation | Scenarios |
|---|---|
| Every operation | 401; 403 for a non-admin, a host backend and an app; 404 for another tenant's id, same as unknown |
| `GET /`, `GET /{connection_id}` | 200, never a credential |
| `POST /` | 201; a replay writes once. 409 key taken, limit reached, installation not enabled, or `second_approval_required`. 422 for a bad base URL, template, header, mode or missing credential. A refusal writes nothing |
| `PUT /{connection_id}` | 200; with a credential it also ends a suspension. 412 stale. 422 `credential_required` for a new base URL, operation or path template without a value. 409 as above, and `request_used`, `request_expired` or `request_mismatch` for the approval |
| `DELETE /{connection_id}/credential` | 204 with one admin; the secret is gone, the definition stays, `credential_set: false`. 412 stale. A replay changes nothing |
| `DELETE /{connection_id}` | 204 with one admin; the secret is gone. 412 stale. A replay changes nothing |

## 4. Limits

**Proposed, not measured.** They bound the damage and aren't performance targets; the story puts them in `docs/budgets.md`, marked unverified.

| Limit | Value | Reason |
|---|---|---|
| One attempt | 10 s default, 30 s maximum per operation | 10 s is today's client default |
| Attempts | 3 in all, for `repeatable` and `keyed`, after a timeout, 429, 502, 503 or 504 | `Retry-After` is honoured if it fits the deadline |
| Last send after the trigger | 6 days | One day less than the call row lives |
| Request body | 256 KiB | |
| Response body | 1 MiB **after decompression**; above that `response_too_large` | The engine's memory cap is 64 MiB (TICK-705). A compressed answer can't get past the limit |
| Calls in flight | 5 per tenant per worker | A slow system holds five calls, not the whole worker |
| Rate | 120 a minute per tenant, of which one installation gets at most half; above that `rate_limited`, nothing sent | Same half share as ADR-025 D12 |
| Size | 10 connections per installation, 50 operations each | |
| Size, added by ADR-023-E1 | 50 query names per operation, 1,024 bytes per path template | Comparing every name with all others takes seconds on a long list |

The existing limiter (`internal/platform/ratelimit`) counts per process, so with *n* workers a tenant can reach *n* times the rate. Accepted as C3 below.

## 5. AR-033

**State of `main` at `30adf313`:** still open in code.

- `EgressAny` is the zero value (`internal/platform/telemetry/egress.go:21`). I ran a probe: a client built with `OutboundOptions{}` reached a loopback server.
- **No caller is exposed today.** The one caller that takes a customer's URL, the AI model adapter, sets `EgressPublicOnly` in its constructor (`internal/ai/model/openaicompat/openaicompat.go:43`). Its tests refuse loopback, private and metadata addresses, and a DNS answer that changes; I ran them, all pass. The agent client in PR #1460 (TICK-1344, in review) sets it too.
- So the register's own exit condition is met for that first caller, and its text "no such caller exists today" is out of date. **The next caller can still forget,** so I wouldn't close the row on that alone.

**The change that closes it** (`confirmed` by the Technical Architect):

1. `NewOutboundClient` takes the policy as a required argument, so leaving it out doesn't compile. The zero value of `Egress` becomes invalid and returns an error.
2. The five production calls that rely on the default state `EgressAny`: `cmd/nava-core/deps.go:47`, `cmd/nava-core/identity.go:47`, `cmd/nava-groupsync/main.go:80`, `cmd/nava-onboard/main.go:216` and `internal/operatorcli/run.go:88`. All reach addresses that we configure. Tests change the same way.
3. A lint rule (`forbidigo`) allows `telemetry.EgressAny` only in those places, in the AI adapter's client for our own models, and in two test helpers that the linter treats as normal code: `internal/identity/keycloak/keycloaktest/keycloaktest.go:154` and `vanish.go:93`. A new use needs a reviewed change to `.golangci.yml`.
4. A case in `internal/platform/lintfixture` uses `telemetry.EgressAny`, so `task lint:fixture` proves that the rule fires.
5. Red first: a test that the zero value is refused. Then update `outbound-egress.md` and set AR-033 to Closed, reopened by any new entry on the lint list that takes a customer's URL.

**Ships as its own PR to `main`** (CTO ruling), in a task that the CTO asked the Technical Lead to create on 2026-12-25. TICK-1672 stays as it is. Connections must not be released while AR-033 is open.

## 6. Invariants

| | Check |
|---|---|
| **I1, I2** | Forced row-level security on both tables. Tenant, installation and execution come from the worker, never from app code |
| **I3** | No new role. Two new purge policies, signed off by the CTO, each with the age check inside. Grants by column |
| **I4, I5** | A connection, its secret and its audit entry commit together. Other tenants', other apps' and unknown names give one answer |
| **I6** | Calls run in activities. Workflow history holds ids, never a body or key |
| **I7** | D5, D6 and the claim. **Limit:** `keyed` and `repeatable` rely on the outside system behaving as the admin declared (C2) |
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
| Store selected parts of the answer for a replay | Tenant content in the call row, which ends its audit and export exemptions (CTO ruling) |
| A "leaked key" exception to the second admin | It would be the way around D9 (Security ruling). Clearing the key stops the leak at once |
| A "resume" button after a suspension | App code could then test one more batch of guesses each time |
| Derive the hash key from the outbound private key | Key rotation would make running retries look like other requests, and one key would have two uses |
| Second admin only when the host changes | On a shared service, a new key or path is a new recipient (D9) |
| OAuth 2 client credentials now | Needs a token cache, a second address and refresh handling. Trigger: the first customer system that offers nothing else |

## 8. Risks

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **C1** | An outside system can return the key in a form that D7 doesn't search: reversed, hashed, or escaped twice. Calls already in flight when a hit suspends the connection can each still show app code whether they hit | Security & Multi-Tenancy Reviewer | A tenant can install apps it didn't write |
| **C2** | A wrongly declared `keyed` or `repeatable` operation can act twice. So can a `keyed` system that forgets keys sooner than our last retry | Solution Architect | First report of a double action |
| **C3** | Rate and in-flight limits are per worker process | Technical Architect | More than four workers, or a complaint from an outside system |
| **C4** | The approver sees the address, but can't see whose account a new key belongs to. The screen says so (accepted by its owner) | Security & Multi-Tenancy Reviewer | A key turns out to be the requester's own |
| **C5** | An app that may read tickets can send them to its approved address. That is what the second admin agrees to | Security & Multi-Tenancy Reviewer | A tenant asks for field-level limits on what leaves |
| **C6** | A key that an admin pastes into a path or fixed header is stored in clear. The API docs and the screen must say so | Security & Multi-Tenancy Reviewer | First such key found |
| **C7** | `outcome_unknown` can be reported for a call that succeeded, if the database is unreachable when the result is stored | Solution Architect | An app needs to look up the real outcome |
| **C8** | Adding an operation means entering the key again, so an app update can need whoever holds the key | Technical Lead | TICK-706 designs app updates |
| **K1** (ADR-023) | A taken-over `nava-worker` can read every tenant's outgoing keys. Connections add more keys to that | Security & Multi-Tenancy Reviewer | As in ADR-023 |

## 9. Acceptance tests

| # | Must show |
|---|---|
| **CI-C1** | Tenant B's connection, another app's connection in the same tenant, and an unknown name give the same answer, and no request is sent |
| **CI-C2** | Through the real connection call: loopback, private, link-local and metadata addresses, `http`, another port, and a DNS answer that changes are refused. A redirect fails, and its target gets no request |
| **CI-C3** | Every bad value, template and base path is refused before sending, with `@attacker.net/x` and `.attacker.net/x` among the templates. A fuzz test over all three: nothing accepted changes scheme, host or port, or leaves the base path. Base `/v1` doesn't match `/v1evil` |
| **CI-C4** | A marker key is in no log, span, metric, audit entry, workflow history, export, stored reply or call row. An answer that repeats it plain, in Basic form, with `\/`, with `\u` escapes or URL-encoded suspends the connection. Any other encoding or charset fails. `Content-Type` and `Retry-After` can't carry it. After one hit, the next call sends nothing, and only a new credential ends that |
| **CI-C5a** | Real Temporal server and PostgreSQL. Attempt 1 is held after the answer and before storing; attempt 2 starts on a second worker. It gets `outcome_unknown`, and the outside system has exactly one request. Attempt 1 is released: `done`, and attempt 3 gets `replayed` |
| **CI-C5b** | Two attempts claim at the same moment, 50 rounds: at most one request and exactly one row each. The same for two attempts that claim a `not_sent` row |
| **CI-C5c** | A trigger 6 days and 1 second old: `execution_expired`, nothing sent, in all three modes |
| **CI-C5d** | Refused address, failed name lookup and failed TLS leave `not_sent`, and the retry sends once. A connection dropped after the request is read leaves one request and `outcome_unknown`. A fixed header `Idempotency-Key` is refused |
| **CI-C6** | Every retry of one execution carries the same key, also after a workflow reset and after the same event is delivered twice. Two executions never share one |
| **CI-C7** | A 1 MiB + 1 answer, and a small compressed one that expands past 1 MiB, fail with `response_too_large`, and a replay says the same |
| **CI-C8** | Tenant A at its rate or in-flight limit is refused at once and doesn't delay or refuse B |
| **CI-C9** | On an app with `records:read`, one admin alone can't create a connection, change it, enter a new key or end a suspension: `409`, nothing written. An approval used twice, or for another definition, is refused. **(a)** A connection edited, added or removed after an `add_scope` request was filed: `409 request_mismatch`. **(b)** Two real transactions, a connection write and an added scope: never both without approval. **(c)** An approval without a new key, used with one: `409 request_mismatch`. Delete and clear work alone |
| **CI-C10** | After uninstall or disable, the next call and the next retry fail. After uninstall, no connection or secret row is left, also when a create runs at the same time (two real transactions). Two creates at the limit of 10: one succeeds |
| **CI-C11** | A changed base URL, an added operation or a changed path template, each without a value: 422, nothing written, no request to the new address |
| **CI-C12** | One run calls `jira-eu` and `jira-us` with the same operation, `call_key` and body: the second gets `call_key_reused`, never the first one's result. In mode `keyed`, their keys differ |
| **CI-C13** | `nava_purge` sees and deletes only rows older than 168 hours, with no `WHERE` clause. The grants equal the table in section 3 |

## 10. Required of TICK-706

One list, so that nothing here depends on memory. **These bind the apps platform design.**

| # | Requirement | From |
|---|---|---|
| 1 | The workflow passes the execution id and the trigger's time as activity input, as in D5. An admin's manual rerun is a new trigger | TA-B2 |
| 2 | The handler activity's `ScheduleToCloseTimeout` is at most 24 hours, checked by a test. The 6-day limit is the backstop | TA-B1 |
| 3 | The activity sends heartbeats from a timer while a call runs, or its `HeartbeatTimeout` exceeds the longest call with its retries (about 100 s) | TA N7 |
| 4 | The engine seeds its random numbers and clock from the execution, or app authors are told that `call_key` and body must depend only on the handler's input. Otherwise a retry looks like a new call | TA N4 |
| 5 | Revisit the replay without a body before the first app with more than one step | TA N3, CTO |
| 6 | Any ticket content given to app code, events included, requires `records:read`. Otherwise D9 doesn't apply | SEC N3 |
| 7 | The worker takes the execution from the channel it opened to the engine, never from an id that the engine sends | SEC N4 |
| 8 | Decide on a test call that an admin asks for, on loops through outside systems (ADR-025 R3), and on app updates that add operations (C8) | this RFC |

## 11. Evidence and what is not verified

| Claim | Basis |
|---|---|
| Only the committed claim sends; overlap is real at SDK v1.49.0 | Technical Architect, round 1 (source and PostgreSQL docs); two overlapping inserts left one row (Postgres specialist, 16.10) |
| Without the installation lock, a create during uninstall leaves a connection; with it, none | Postgres specialist, two real transactions |
| The purge needs the index: 9,616 buffers without, 69 with, on a last empty batch of 500,000 rows | Postgres specialist |
| The template attacks, escaping, compression and guessing are possible in rev 0 | Security's Go probe |
| Go resends a POST with `Idempotency-Key` or `X-Idempotency-Key`; `GotConn` doesn't fire on a refused connection, failed lookup or failed TLS | My probe, Go 1.27.5, attached |

**Not verified:** the numbers in section 4 (no load data); the cost of searching a 1 MiB answer three times; that all tests pass with section 5's change, which nobody has built; the new `not_sent` claim and the approval checks, which CI-C5b and CI-C9 test in the build story.

## Response — round 1

**All seven blocking items are accepted.** None is rejected or deferred.

| Item | Change |
|---|---|
| **TA-B1** retry cut-off | No call is sent 6 days after the trigger, checked with the database clock in the claim (D6, "How `once` works"). It counts from the trigger, not from a start time that a rerun could reset. The 24-hour rule and its test are TICK-706's (section 10, 2). CI-C5c |
| **TA-B2** execution id | An activity input, derived in workflow code from the trigger, never from `RunID` (D5). I chose deriving over `SideEffect`: a reset to a point before the side effect would make a new id. CI-C6 |
| **SEC-B1** path templates | All three fixes (D2 to D4). CI-C3, CI-C11 |
| **SEC-B2** what an approval covers | All three fixes ("What an approval covers"), with the CTO's lock. The definition is stored, not hashed. CI-C9 a to c |
| **SEC-B3** repeated key | All four fixes (D7, "Suspension after a repeated key"). Turning it back on means entering a credential, under D9. CI-C4 |
| **DM-1** connection in the call record | `connection_id` is in the row, the sent key and `request_hash`; the primary key is unchanged. The hash is an HMAC. CI-C12 |
| **DM-2** installation lock | `FOR NO KEY UPDATE` before every check and count, in every connection write. CI-C10 |

**Non-blocking**

| Items | Result |
|---|---|
| TA N1, N2, N5, N6, n1, n2, n3 | Taken. N1 uses `not_sent` with a claim, and tests `GotConn` instead of `WroteRequest` (reason in "How `once` works"). n2 needs a new key file, because `nava-worker` holds no suitable key |
| TA N3 | Recorded as a limitation (CTO ruling) |
| TA N4, N7; SEC N3, N4 | Section 10 |
| SEC N1, N2, N5, N6, N7 | Taken |
| DM-3 to DM-9 | Taken. DM-8's columns follow SEC-B2 |
| **Rejected** | None |

**Added by me, not asked for:** the two idempotency header names are refused, because Go would otherwise send a `once` call twice; credentials have at least 8 bytes; and only UTF-8 text answers are supported, so an app can't download files through a connection in this version.
