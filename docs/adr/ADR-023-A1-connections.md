---
type: adr-amendment
id: ADR-023-A1
title: "Amendment A1 to ADR-023: an installed app calls outside systems only through connections that an admin sets up; the app never sees the key"
status: ACCEPTED
date: 2026-12-26
accepted: 2026-12-26 (Solution Architect verdict, TICK-704)
issue: TICK-704
rfc: RFC-051 rev 1 (docs/adr/ADR-023/A1/rfc/RFC-051-connections.md; rev 0 in rfc/rev-0/)
supersedes: none
amends: "[[ADR-023-adapters-and-secrets]] (catalogue: connector `connection.http`, secret kind `connection`); [[ADR-012-A2-app-keys-need-second-admin]] A2-3, A2-4, A2-7, A2-8 (action `connection`; what an `add_scope` approval covers); [[ADR-001-platform-blueprint]] A.3 (two purge policies)"
evidence: "docs/adr/ADR-023/A1/spikes/ (PostgreSQL 16.10, Go 1.27.5); docs/adr/ADR-023/A1/critique/"
deciders: "Solution Architect (author); Technical Architect (round 1 CHANGES, re-check APPROVE); Security & Multi-Tenancy Reviewer (round 1 CHANGES, re-check APPROVE); Postgres & Data Modeling Specialist (round 1 CHANGES, re-check APPROVE); CTO (rulings on the lock, the replay limit, `request_hash` and HTTP/1.1; signed off two purge policies)"
---

# ADR-023 amendment A1: connections

**Status: ACCEPTED, 2026-12-26**, by the Solution Architect, after the comprehension check. All three reviewers approved RFC-051 rev 1 and found no tenant-isolation gap. Their last corrections and the CTO's rulings are in this text. Nothing is built, neither this nor the secret store and app accounts that it rests on.

> **Amended by [ADR-026](ADR-026-apps-platform.md)** (ACCEPTED, 2026-12-26). A1-5: the trigger time comes from a write-once database column, not from the workflow's input. A1-9 applies if the installation has, **or ever had**, a `records:*` scope. The limitation "a replay has no body" is closed for answers up to 64 KiB.

> **Amended by [ADR-023-E1](ADR-023-E1-key-again-for-changed-operations.md)** (ACCEPTED, 2026-12-26). A1-3: more changes to an operation, and any change to how the key is sent, need the key again. A1-4: a value such as `..;` or `;` is refused. A1-8: at most 50 query names per operation and 1,024 bytes per path template. Two more header names are refused.

**What changes:** an admin can give an installed app a named connection to one outside system: its address, a key (the password or token that this system asks for) and a list of allowed actions. The app asks for "create an issue in Jira"; our platform adds the address and the key and makes the call.
**Why:** apps can't call other systems today. If they could do it freely, an app could leak a customer's key, reach our internal network, or send tickets anywhere.
**What you'll see when it's done:** an app creates an issue in the customer's Jira. We never show the key on a screen, write it to a log or hand it to the app. If Jira's answer gets lost, the app is told that the outcome is unknown, and we don't create the issue a second time. (An admin can allow repeats for a system that recognises them.)
**Codes used below:**
- **[ADR-023](ADR-023-adapters-and-secrets.md)** = connectors and the encrypted store for secrets. **[ADR-025](ADR-025-app-principal-and-scoped-tokens.md)** = accounts and keys of installed apps. **[ADR-012-A2](ADR-012-A2-app-keys-need-second-admin.md)** = changes to an app that need a second admin. **[ADR-022](ADR-022-tenant-offboarding.md)** = removing a customer. Their decisions are cited with the document's name.
- **A1-*n*** = a decision here; it is D*n* of the proposal, [RFC-051](ADR-023/A1/rfc/RFC-051-connections.md). **CI-C*n*** = an acceptance test in RFC-051 §9. **C*n*** in the risks table = a residual risk.
- **Tenant** = one customer. **Installation** = one app installed for one tenant. **Operation** = one call that a connection allows. **Execution** = one run of an app's handler, retries included. **Trigger** = what started it: an event, a schedule or an admin. **`call_key`** = the app's own name for one call within an execution.
- **Connector** = a type of integration built into our product, which a tenant admin switches on or off (ADR-023); `connection.http` is the one behind all connections. **Suspended** = a connection that our service has switched off because an answer contained its key; every call then gets `connection_suspended`, and nothing is sent. **Idempotency key** = a value sent with a request so that the outside system can recognise a repeat; it has nothing to do with the secret key.
- **Workflow**, **activity**, **`RunID`** = terms of Temporal, our workflow system: a workflow is a durable process, an activity is one step of it that does the outside work and may be retried, and `RunID` names one run of a workflow. An app's handler runs as an activity in `nava-worker`, which passes the code to the engine.
- **Call row** = our note that a call was sent. **Claim** = writing and committing that note before sending. **`request_hash`** = a fingerprint of what the app asked for, to notice when one `call_key` is used for two different requests.
- **Engine** = the separate program that runs app code. **`nava-worker`** = our service that makes the calls. **`nava-core`** = our API server. `nava_app`, `nava_worker` and `nava_purge` are database roles. **Host backend** = a server account that our operators register. **S85** = the story that builds the secret store. **TICK-704** = the issue of this decision. **`records:*`** = the permission to read or write tickets. **Two-person rule** = the tenant setting `access_two_person`.
- **I1 to I9** = the ground rules in [ADR-001](ADR-001-platform-blueprint.md). **AR-033** = a row in the [accepted-risks register](../security/accepted-risks.md): our outgoing HTTP client checks addresses only if the caller asks for it. **TICK-1703** = the task that fixes it. **TICK-706** = the design of the apps platform, the first user of connections.

> **Invariants source.** The issue has no project, so no project description defines invariants and that check is **incomplete**. Checked against ADR-001 I1 to I9: all hold. For I7 (no side effect happens twice), see C2.

**What is normative.** This file, plus RFC-051 §3 (tables, grants, API, refused headers, approvals), §4 (limits), §9 (tests) and §10 (what TICK-706 must do). Where they differ, this file wins.

## Decision

| # | Decision |
|---|---|
| **A1-1 · one owner** | A connection belongs to one installation. `nava-worker` takes tenant, installation and execution from its own record, never from app code. Another app's connection, another tenant's and an unknown name give the same answer. Before **every** attempt it checks that the installation, the connector `connection.http` (off by default) and the connection are on. |
| **A1-2 · one address** | One `https` base URL, port 443 or 8443. No list of hosts and no wildcards. A new base URL needs the key again (ADR-023 D4). |
| **A1-3 · declared operations** | An admin declares method, path template, query names, fixed headers and repeat mode. A template starts with `/`. Adding an operation or changing a template needs the key again. |
| **A1-4 · values stay in place** | A value fills one whole path segment or one declared query name. The URL is built from parts, never by joining text. Then scheme, host and port must equal the base URL's, and the base path must match segment by segment. |
| **A1-5 · one id per execution** | The execution id is an input of the activity. Workflow code derives it from tenant, installation, handler and trigger, never from `RunID`. A `keyed` call sends a SHA-256 over tenant, installation, execution, connection, operation and `call_key`. |
| **A1-6 · repeat modes** | **`repeatable`** (GET, HEAD, PUT, DELETE) may be retried. **`keyed`** may be retried: the admin names the header in which the outside system expects an idempotency key, such as `Idempotency-Key`, and every retry sends the same one. **`once`**, the default for POST and PATCH, is sent at most once (next section). **No mode sends anything 6 days after its trigger:** `once` checks this in the claim, the other two in the check before every attempt (A1-1). |
| **A1-7 · what the app gets** | Status, content type, `Retry-After` in seconds, and a UTF-8 text body. The body is searched for the key as received, after JSON unescaping and after URL decoding. **The first hit suspends the connection** before app code learns of it. |
| **A1-8 · limits** | RFC-051 §4: for example 1 MiB per answer after decompression, 5 calls in flight and 120 a minute per tenant. A call over a limit is refused at once. All are proposals, **not measured**. |
| **A1-9 · second admin** | While the two-person rule is on and the installation has any `records:*` scope, creating or changing a connection or entering a key needs a second admin, a replacement for a leaked key included. One admin is enough to delete a connection, clear its key or disable the app. |
| **A1-10 · authentication** | None, one header, or Basic. Never in a URL. |

### How `once` works

1. The checks, the limits, building the URL and opening the key come first, so that a failure there leaves no call row.
2. `nava-worker` claims the call and commits. **Every claim, from no row or from `not_sent`, also checks with the database clock that the trigger is less than 6 days old.**

| The claim finds | Result |
|---|---|
| No row, or `not_sent` for the same request | `started`, commit, send |
| `started` | `outcome_unknown`, nothing sent |
| `done` | The stored outcome and status, without a body; nothing sent |
| Another `request_hash` | `call_key_reused`, nothing sent |

3. It stores the result: `not_sent` only if no connection to the outside system was ever ready (Go's `GotConn` hook never fired), otherwise `done`.

**Go must not resend a `once` call by itself.** It can, in two ways, so there are two rules:

- **HTTP/1.1 only.** `once` calls use a client limited to HTTP/1.1 (`Transport.Protocols` with only `SetHTTP1`). Over HTTP/2, Go resends a POST when the server refuses the stream; in the spike the server received one request 5 times. `repeatable` and `keyed` keep HTTP/2. **Cost: a `once` operation can't reach a system that speaks only HTTP/2.** The shared client (`telemetry.OutboundOptions`) gets an option for this.
- **No idempotency header.** The API refuses `Idempotency-Key` and `X-Idempotency-Key` as fixed headers. Only a `keyed` operation may send one, through its own setting. `nava-worker` also never puts either name in the header map of a `once` call, **not even with an empty value**, because Go checks only whether the name is there.

**Why rows can be purged after 7 days:** a row is never older than its trigger, so it still exists when the 6-day check stops all sending.

**`request_hash`** is a plain SHA-256 over connection id, operation, and the values and body from the app, each with its length. It never appears in logs, audit entries or exports. It needs no key file.

**Limitation:** a replay has no body. A handler that creates an issue and then fails can't get the issue's number on its retry. TICK-706 must revisit this before the first app with more than one step.

### After a suspension

A tenant admin who is a person turns the connection back on by entering a key, under A1-9. There is no "resume" button. **The API text and the screen say: "Enter a new key, not the same one."** We can't check that, because `nava-core` can't open the old key (C1).

### Locks and approvals

- **Every connection write** first takes `FOR NO KEY UPDATE` on the installation row. Only then does it read state, scopes and the two-person setting, and count connections.
- **Uninstall** updates the installation row **first**, then deletes the connections in a **separate statement**, in `READ COMMITTED`. In the other order, a connection created at the same moment would be left behind with its key.
- **How an approval works** (ADR-012-A2): the first admin files a request, a second admin approves it, and then the first admin repeats the original call and names the request. That call is the "use" below, and it works once.
- **A `connection` approval** stores create or update, the connection's id and version, its full definition, and whether a key will be entered. **An `add_scope` approval**, which lets an app read or write tickets, also stores the id and version of every connection. Any difference at use gives `409 request_mismatch`.

### Data

- **New tables:** `app_connection` (audited) and `app_connection_call` (`once` only, kept 7 days, no tenant content). `access_change_request` gains the approval's columns.
- **`nava_purge`** gets two policies on `app_connection_call`, for SELECT and DELETE, each limited to `created_at < now() - interval '168 hours'`. Signed off by the CTO.
- Columns, checks, indexes and grants are in RFC-051 §3.

```mermaid
sequenceDiagram
  participant E as Engine (app code)
  participant W as nava-worker
  participant D as PostgreSQL
  participant X as Outside system
  E->>W: connection, operation, values, call_key
  W->>D: check what is switched on, load the sealed key
  Note over W: limits, URL, open the key
  W->>D: once only: claim and commit
  W->>X: HTTPS, public address, no redirect
  X-->>W: answer
  Note over W: search the answer for the key
  W->>D: once only: store the outcome
  W-->>E: status, two headers, body
```

## Consequences

- **AR-033** is closed by TICK-1703, its own PR to `main` (RFC-051 §5). No caller is exposed today. **Connections must not be released while AR-033 is open.**
- **Nothing is built before TICK-706 is accepted,** because nothing can use a connection before that. The secret store (S85) must exist too.
- **TICK-706 must meet the eight requirements in RFC-051 §10.** The four that protect safety: the workflow supplies the execution id and trigger time; a handler retries for at most 24 hours; ticket content reaches app code only with `records:read`; and the worker takes the execution from the channel it opened to the engine, never from an id the engine sends.
- **Not possible in this version:** downloading files (UTF-8 text only), OAuth 2, and a "test connection" button.

## Acceptance tests and API scenarios

CI-C1 to CI-C13 are in RFC-051 §9. Changed here:

| # | Test |
|---|---|
| **CI-C5c**, added case | A `not_sent` row whose trigger is 6 days and 1 second old: `execution_expired`, nothing sent |
| **CI-C5d**, added cases | An HTTP/2 server that answers `REFUSED_STREAM` after reading the request: a `once` POST arrives at most once, also when the server offers HTTP/1.1 too. The header map of a `once` call holds neither idempotency name |
| **CI-C10**, clarified | The create that runs beside an uninstall uses the real uninstall route |
| **CI-C13**, added case | `request_hash` is in no log, audit entry or export |

Under `/api/v1/app-installations/{id}/connections`. Every operation also has 401, 403 for a non-admin, a host backend and an app, and 404 for another tenant's id.

| Operation | Scenarios |
|---|---|
| `GET /`, `GET /{connection_id}` | 200, never a key |
| `POST /` | 201; a replay writes once. 409 name taken, limit reached, installation not enabled, or `second_approval_required`. 422 invalid address, template, header or mode, or missing key. Invalid input writes nothing |
| `PUT /{connection_id}` | 200. 412 stale. 422 `credential_required` for a new address, operation or template without a key. 409 as above, or `request_used`, `request_expired`, `request_mismatch`. A replay writes once |
| `DELETE /{connection_id}/credential` | 204 with one admin; the definition stays. 412 stale. A replay changes nothing |
| `DELETE /{connection_id}` | 204 with one admin; the secret is gone. 412 stale. A replay changes nothing |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **C1** | An outside system can return the key in a form we don't search for, such as reversed or escaped twice. **Guessing:** if the outside system repeats what the app sends, the app can send guesses at a weak password, and a suspension tells it that one was right. The first hit ends this, unless an admin enters the **same** key again; then the app can test one more batch. Calls in flight at the first hit can each still show whether they hit | Security & Multi-Tenancy Reviewer | A tenant can install apps it didn't write |
| **C2** | An operation wrongly declared `keyed` or `repeatable` can act twice. So can a system that forgets keys sooner than our last retry | Solution Architect | First report of a double action |
| **C3** | Rate and in-flight limits count per worker process | Technical Architect | More than four workers, or a complaint from an outside system |
| **C4** | The approver sees the address, but not whose account a new key belongs to. The screen says so | Security & Multi-Tenancy Reviewer | A key turns out to be the requester's own |
| **C5** | An app that may read tickets can send them to its approved address | Security & Multi-Tenancy Reviewer | A tenant asks for limits per field |
| **C6** | A key pasted into a path or fixed header is stored in clear. The API docs and the screen say so | Security & Multi-Tenancy Reviewer | First such key found |
| **C7** | A call that succeeded is reported as `outcome_unknown` if its result can't be stored | Solution Architect | An app needs to look up the real outcome |
| **C8** | An app update that adds an operation needs the key again | Technical Lead | TICK-706 designs app updates |

ADR-023's K1 also grows: a taken-over `nava-worker` could read these keys too. C1 to C8 are in the [accepted-risks register](../security/accepted-risks.md) as AR-TICK-704-01 to -08.

## Rejected options

| Option | Why |
|---|---|
| Close TICK-704 and leave this to TICK-706 (runner-up) | It fits, but A1-6 and A1-9 needed their own security review |
| A new ADR | Everything here rests on ADR-023's store, destination rule and call wrapper |
| A list of hosts, or a full URL from app code | One key could reach several hosts. Checking a URL and calling it can disagree |
| One connection for all of a tenant's apps | Any app could use any key. Trigger: a tenant enters the same key for a third app |
| Send an idempotency header everywhere and always retry | Systems that ignore the header would act twice |
| Stop HTTP/2 resends by hiding the body's rewind function | A later change could undo it unnoticed, and a POST without a body would still be resent |
| Store parts of the answer for replays | Tenant content in the call row (CTO ruling) |
| An HMAC for `request_hash` | A new key file on every worker, and one more way to fail, to protect a hash that lives 7 days. Its only extra reader would hold a database copy, which already contains the tickets |
| No second admin for a leaked key | It would be the way around A1-9. Clearing the key stops the leak at once |

**Dissent:** none.

## Competitive Gate (ADR-008)

**Result:** N/A. Groundwork with no tenant-facing measure of its own: no app can use a connection before TICK-706, which carries the gate.
