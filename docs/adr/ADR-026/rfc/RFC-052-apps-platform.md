---
type: rfc
id: RFC-052
title: "Apps platform: a customer's own code reacts to tickets and schedules, in a sandbox that can only ask our worker for things"
status: REVISED (rev 1, after critique round 1)
date: 2026-12-26
issue: TICK-706
becomes: "ADR-026 (number assumed: ADR-025 is the highest on main)"
would_amend: "ADR-001 A.2, A.3 and a clarification of I8; ADR-012-A2 A2-3, A2-7, A2-8; ADR-023 D9 (CI list); ADR-023-A1 A1-5, A1-9 and its replay limitation; ADR-025 D2, D16, R3; the TICK-705 decision on the process kill"
---

# RFC-052: Apps platform

**What changes:** an administrator can add a small program, an app, to their workspace. It runs when a ticket is created or changed, on a schedule, or when an admin starts it. It can read and change tickets and call outside systems.
**Why:** today every integration needs work from us. Customers can't connect their own Jira or run their own logic.
**What you'll see when it's done:** a new ticket creates an issue in the customer's Jira, and the Jira number appears on the ticket. If our servers crash halfway, there is still only one Jira issue, and the number still arrives. One short moment is the exception: if we crash after Jira answers and before we have saved the answer, there is still only one issue, but the number is lost and an admin sees that the result is unknown.
**Codes used below:**
- **App** = code plus a description of what it needs (the **manifest**), in numbered **versions**. **Installation** = an app switched on for a customer, with its own account ([ADR-025](https://github.com/Navaladi2019/TicketingSystem/blob/main/docs/adr/ADR-025-app-principal-and-scoped-tokens.md)). **Handler** = one function of an app. **Execution** = one run of a handler, retries included. **Attempt** = one try.
- **Trigger** = what started an execution: an event, a schedule or an admin. **Origin** = the change that began a chain of automatic changes. **`call_key`** = the app's own name for one call within an execution.
- **Engine** = the program that runs app code. **`nava-worker`** = our service that does the work. **Turn** = one uninterrupted stretch of app code between two requests to the worker. **qjs** = the JavaScript engine chosen in TICK-705; **wazero** = the WebAssembly runtime under it.
- **Outbox** = the table a change uses to book follow-up work. **Relay** = the process that sends it to **Temporal**, our workflow system. **ACL**, **mask** = which records, and which fields, an account may see.
- **`records:*`** = permission to read or write tickets. **Two-person rule** = the setting that asks a second admin to approve wider access. **Connection** = an outside system an admin set up for an app ([ADR-023-A1](https://github.com/Navaladi2019/TicketingSystem/blob/main/docs/adr/ADR-023-A1-connections.md)); its modes are `repeatable`, `keyed` and `once` (sent at most once).
- **Tier 1**, **Tier 2** = sandbox, container. **S20, S91, S93, S94** = stories: app accounts, apps reach tickets, connections are set up, apps call them. **Slot** = the right to use one engine. **D-n**, **CI-An**, **R-n**, **SP-n** = decisions, tests, risks, spikes here. **SEC-**, **DM-**, **TA-** = findings of the Security & Multi-Tenancy Reviewer, the Postgres & Data Modeling Specialist and the Technical Architect in round 1. **I1 to I9** = the ground rules in ADR-001.

> **Invariants source.** The issue has no project and the project's description is empty, so that check is **incomplete**. I checked against ADR-001 I1 to I9 instead (section 7).

> **Corrected by [ADR-026-E1](../../ADR-026-E1-engine-limits-after-measurement.md)** (ACCEPTED 2027-01-01): D21, D22, D23, D25, the limits for the kill, the first turn and replacing a child in §5 and §8, the import check in §8, and CI-A2 and CI-A7 in §10. Where they differ, the erratum wins.

> **Corrected by [ADR-026-E2](../../ADR-026-E2-three-handlers-one-statement.md)** (PROPOSED 2027-01-01): D6 (one statement), `app_trigger` and the API in §4, the limit of event handlers and the line for the ticket save in §5, SP-1 in §8, and two new tests for §10. Where they differ, the erratum wins once it is accepted.

## 1. Summary

- **App code can only ask.** It runs in its own container with no network, key, database or Temporal access. It sends requests over a channel that `nava-worker` opened, and the worker checks and does each one as the app's own account.
- **A retry sees what the first attempt saw:** the same input, clock and random numbers, and the stored answers of its `once` calls. That closes the gap ADR-023-A1 left open, and it means **keeping ticket content until the execution ends, normally seconds, at worst about 74 hours after the trigger**. This is the main trade-off.
- **New code for an app that reaches tickets needs a second admin**, as a key does. This stays so after the app loses that right. Otherwise one admin could publish code that copies hidden tickets to where they can read them.
- **No Temporal Schedules**, although the issue names them. Only the relay may start workflows (I6), so schedules use the pattern our date sweep already uses.
- **Deferred, with rules fixed now:** containers (Tier 2) and the agent for private databases. A database behind a public REST or OData address works in the first version.
- **One finding changes a TICK-705 decision:** the engine never checks its time limit inside some built-in functions, so the process kill has to be part of the main defence, not only a backstop. The patched copy of qjs may then not be needed at all.

## 2. How it fits together

```mermaid
flowchart LR
  subgraph core["nava-core (API)"]
    W["record write"] --> M{"a trigger<br/>matches?"}
  end
  M -->|"same transaction"| X["app_execution<br/>+ outbox row"]
  C["schedule clock<br/>(per tenant)"] --> X
  A["admin: run now"] --> X
  X --> R["relay"] --> T["Temporal<br/>workflow nava.app"]
  T --> K["nava-worker<br/>app pool"]
  K -->|"opens the channel"| E["nava-engine<br/>app code"]
  K --> P[("PostgreSQL")]
  K -->|"connections"| O["outside system"]
```

```mermaid
sequenceDiagram
  participant W as nava-worker
  participant D as PostgreSQL
  participant E as nava-engine
  W->>D: claim a slot and the attempt, check installation, scopes, ACL
  W->>D: load code and stored input (first attempt: build and store it)
  W->>E: open channel, send code, input, seed, time
  E->>W: request 1 (request.invoke, call_key "create")
  Note over W,E: no app code runs while the worker works
  W->>D: check attempt, installation and scope, claim the call, commit
  Note over W: call the outside system, no transaction open
  W->>D: store the answer
  W-->>E: answer 1
  E->>W: request 2 (records.update, call_key "link")
  W-->>E: answer 2
  E->>W: finished
  W->>D: close the execution, delete stored content
```

## 3. Decisions

### The app and its installation

| # | Decision | What it prevents |
|---|---|---|
| **D1 · app and versions** | Two tenant tables, `app` and `app_version`, shaped like `number_formats`. A version is a manifest plus one JavaScript file of at most 256 KiB. It never changes after publishing. Only a tenant admin who is a person publishes; AI never does. No sharing between customers. | Code that changes after it was approved |
| **D2 · manifest `nava.app/v1`** | JSON Schema 2020-12, unknown keys refused. It lists handlers, the scopes and connections it needs, and a settings schema. It **asks**; it never grants. A setting can't be a secret: keys live only in connections. | An update that gives itself more rights. A key in clear in settings |
| **D3 · the installation picks the version** | `app_installation` gains `app_id`, `app_version` and `settings`, all empty for an app that runs elsewhere and only uses a key. Switching versions is refused with `409 requirements_missing`, naming each scope, connection or operation that is absent. | A half-working app after an update |
| **D4 · a second admin for code** | While the two-person rule is on and the installation **has, or has ever had, a `records:*` scope**, changing its version **or its settings** needs an approved `app_access` request with the new action `version`. It binds the old and new version, the SHA-256 of code and manifest, and the settings. An `add_scope` request, and a rule that names the app, show and bind them too. Same lock and `409 request_mismatch` as ADR-023-A1. **One exemption:** the version and settings given in the `POST` that creates the installation, because no rule names the app yet and whoever approves that rule sees the version. **Any later change needs the approval, the first version of an installation that had none included.** One admin is enough to disable, uninstall or remove scopes. | One admin who can't see HR cases publishing code, or a setting, that copies them to a ticket they can see. The same admin first removing the scope, so that nobody has to agree |
| **D4a · "has ever had" is stored** | `app_installation.records_ever boolean NOT NULL`. It becomes true with the first `records:*` scope, and a trigger refuses to set it back, for every role. A CHECK requires it while such a scope is present. Existing installations start with true. It decides D4, **ADR-023-A1's A1-9 (connections)** and who may see logs. Reinstalling makes a new installation, which starts clean. | Ticket text left in `kv` or logs being opened up by removing a scope |
| **D5 · checked before use** | The worker loads a new version once in the engine, without calling a handler. `check_state` goes from `pending` to `ready` or `refused`. Only a `ready` version can be installed. | The API server parsing customers' code. Broken code found by the first ticket |

```json
{
  "format": "nava.app/v1",
  "host_api": 1,
  "scopes": ["records:read", "records:write"],
  "connections": [{"key": "jira", "operations": ["create_issue"]}],
  "settings": {"type": "object", "properties": {"project": {"type": "string"}}},
  "handlers": [
    {"key": "on_created", "runtime": "sandbox",
     "on": {"event": "record.created", "entity": "incident",
            "when": {"field": {"path": "/category", "op": "eq", "value": "network"}}}},
    {"key": "nightly", "runtime": "sandbox", "on": {"schedule": {"daily": "02:00"}}}
  ]
}
```

### Triggers

| # | Decision | What it prevents |
|---|---|---|
| **D6 · record events** | `record.created` and `record.updated`, with an optional list of changed `fields` and a `when`. The record's own write transaction checks for a match and inserts one `app_execution` row and one outbox row per matching handler. **Subscribing needs `records:read`.** | An event lost, or sent for a change that was rolled back. Ticket content reaching an app without permission |
| **D7 · the app sees only what its account may see** | The worker reads the record **as the app's account**, ACL and masks applied. The handler doesn't start if the record is unreadable, if `when` or `fields` names a field that is masked for the app, or if **every** changed field is masked for it. | An app learning a hidden value, or that one changed, from the fact that it was started |
| **D7a · the reader sees only what they may see** | An execution is left out, and not counted, unless the reader can read the record **and every field that the handler's `when` and `fields` name**, in the version that ran. `GET …/{execution_id}` then gives the 404 of an unknown id. | An admin finding a hidden salary with ten handlers that each test another amount |
| **D8 · schedules through the outbox** | Every 15 minutes at the most often: `every_minutes`, `daily` or `weekly`, in the tenant's time zone. One chain of `app.clock` runs per tenant, built like the [date sweep](https://github.com/Navaladi2019/TicketingSystem/blob/main/docs/architecture/date-sweep.md): it first books its next run, at most an hour ahead, then starts what is due. Moving `app_schedule` to its next time and inserting the execution are one transaction, and only if the planned time is still the old one. Missed times aren't made up: one run for the latest missed time, then the next planned one. If that time is more than 24 h ago, the run shows as `expired`. **Every tenant with an installed app has this chain,** because it also deletes old logs. | A second way to start workflows, past the relay and its tenant checks. The relay also gives up on rows older than 24 h, so one long-dated row per schedule would be fragile |
| **D9 · run now** | An admin who is a person can run any handler. For an event handler they name a record that **they** can read. It appears in the list under D7a. Each run is a new trigger with a new id, and is audited. | An admin probing records they can't see |
| **D10 · conditions** | `when` uses the condition language we have (`internal/condition`). No CEL and no Starlark (section 6). | A second language, and one more engine to keep away from keys |

### Running a handler

| # | Decision | What it prevents |
|---|---|---|
| **D11 · one id, one time** | **The execution id is the id of its outbox row.** There is one row per tenant, installation, handler and trigger, so a redelivery, a retry and a workflow reset all keep it. The trigger time is `app_execution.trigger_at`: for an event, `now()` of the save's transaction; for a schedule, the planned time. **It is write-once by grant:** no role has table-wide UPDATE. Every time window uses the database clock. **A missing or closed execution is final:** the claim returns a non-retryable `closed`, sends nothing and never inserts a row. **This departs from the letter of ADR-023-A1:** the time isn't a workflow input, because our guard lets only ids into Temporal's history. The Technical Architect confirmed it on these conditions. | Two Jira issues after a crash. A reset that gives an old trigger a new time |
| **D12 · one activity, 24 hours** | Workflow `nava.app` runs **one** activity: `ScheduleToCloseTimeout` 24 h, one attempt at most 150 s, a heartbeat every 10 s from a timer, `HeartbeatTimeout` 30 s. While the tenant is suspended the workflow waits first, for at most 24 h by its own timer, then ends. The claim refuses a first attempt more than 24 h after the trigger, and a later one more than 24 h after the input was stored. **An execution still open 49 h after its trigger is shown as `expired`;** nothing has to write that. So nothing is sent later than about 48 h, well inside the 6-day limit. Events older than a day when a suspension ends aren't made up. | Retries that outlive the record of what was sent. Work for a suspended tenant piling up in Temporal |
| **D13 · what is retried** | Our own faults, `throw new nava.RetryLater(seconds)`, and an uncaught `version_conflict`: at most 5 attempts together. Any other error, a time limit or a memory limit is final. **How:** Temporal's `MaximumAttempts` is 0 (no limit), and we count in `app_execution.attempt`, raised in the transaction that takes a slot. The sixth try is a non-retryable error. No free slot is a retryable error that isn't counted, with `NextRetryDelay` 5 s doubling to 60 s, plus jitter. `RetryLater` uses `NextRetryDelay` too. It needs Temporal server 1.24.2 or later; we pin 1.29.7, and the pin list gets a note. | Broken code running for hours. Waiting that uses up the attempts |
| **D13a · when the engine goes away** | The engine kills the child when the channel closes, and enforces the 120 s itself, with TCP keepalive, because a host that loses power doesn't say goodbye. A child that the kernel kills for memory counts as the app's `memory_limit`, final; the child has the highest `oom_score_adj`, so the kernel picks it and not the supervisor. If a whole container disappears twice in one execution, it closes as `engine_lost`. | One script taking down five containers in a row |
| **D14 · every request is checked, late attempts can't write** | **Every request, reads included, checks again that the installation is enabled and has the scope.** Each attempt takes the next `attempt` number. A request that writes also locks the execution row `FOR SHARE` and goes on only if it is open and the number is its own, **in the same transaction as the write**; the write pipeline already runs in its caller's transaction. For a call to an outside system, that check is in the transaction that claims the call, which **commits before the call. No transaction is open during a call.** One exception: storing the answer of a `once` call needs only an open execution, so an answer that arrives late isn't lost. **Limit:** a late attempt can still send a `repeatable` or `keyed` call that it had already checked (R7). | An attempt that Temporal gave up on still writing. A disabled app that carries on. A transaction held for 100 s |
| **D15 · a retry sees the same world** | On the first attempt the worker stores the handler's input: the record as the app may see it, and the settings. The clock is the trigger time and random numbers are seeded from the execution id. The answer of a `once` call is stored **in the transaction that marks it `done`**, after the search for the connection's key, so an answer that contains the key is never stored. `kv` writes store their result in the same transaction as the write. Limits: 64 KiB per answer, 256 KiB per execution; a larger answer replays without a body, as today. **All of it is deleted in the transaction that closes the execution.** Before a retry gets its input, the worker checks `records:read`, the ACL and the masks again; if any became narrower, the execution closes as `access_changed`. | A retry that sends a different body and gets `call_key_reused`. A Jira issue whose number is lost |
| **D16 · fair use** | At most half of the engines run one tenant's code at a time, with at least two engines per deployment. **A slot is a row in `app_engine_slot`,** claimed with `FOR UPDATE SKIP LOCKED` if its `running_until` has passed, for 45 s, and extended by each heartbeat. If extending fails, the worker ends the attempt. A crashed worker's slot frees itself. App executions get their own task queue `nava-app-tq` and their own `nava-worker` deployment. | One customer's slow system stopping everyone's apps, or our own workflows. Two workers that both count 0 and both start |
| **D17 · loops through outside systems** | An app handler starts at most once per origin and record, and its writes count toward I9's depth limit. A loop that leaves us and comes back starts a new origin, so a counter stops it: an execution closes as `loop_held` if **more than 20 executions of the same handler on the same record have an origin in the hour up to its own origin**. Origins are UUIDv7, so the claim index answers this. The worker counts on the first attempt, not in the ticket save. Counting back from its own origin means that 25 changes waiting in a queue hold only the last ones. No event is delivered to an app that runs elsewhere. This settles ADR-025 R3 as *bounded, not detected*. | Ticket → Jira → ticket, for ever |

### The engine

| # | Decision | What it prevents |
|---|---|---|
| **D18 · `nava-engine`** | Its own program and container, 512 MiB, one execution at a time, `GOMEMLIMIT=192MiB` on the child process, as TICK-705 decided. It accepts connections from the app pool of `nava-worker` and opens none. Its network holds nothing else. | App code reaching our network, a key, or Temporal |
| **D19 · the worker opens the channel** | One channel per attempt. The engine is never told the tenant, installation or execution. The worker takes them from its own row, and ignores any such claim. Everything the engine sends is treated as hostile: fixed schema, at most 1 MiB, at most 20 requests per execution. | A sandbox escape that acts for another customer |
| **D20 · no certificate from our CA** | The channel uses TLS from a **separate CA, used and trusted for nothing else**. **Both sides show a certificate,** with different roles for worker and engine. Each engine has its own key, readable by the supervisor and not by the child. Engines can't reach each other. | An escaped script holding a certificate that Temporal's front door accepts (ADR-001 A.2: sandbox hosts hold none), or posing as another engine |
| **D21 · turns** | A request to the worker only puts an entry in a list and returns a promise. The turn ends, the worker does the work with no app code running, and a new turn delivers the answer. Several requests in one turn run one after another, in the order they were queued. **No Go function is exposed to app code.** Limits: 50 ms per turn, 500 ms of code in total, 120 s in all. | The 50 ms limit making a 2 s call to Jira impossible. Go code that ignores the deadline |
| **D22 · the kill is part of the limit** | The supervisor kills the child 5 ms after a turn's limit. **The engine's source shows why this can't be avoided:** it looks at the clock only at calls and backward jumps, not inside `repeat`, `fill`, `sort`, `JSON.stringify` or garbage collection (Technical Architect, quickjs-ng `1be9d97b`). | A script holding an engine for seconds |
| **D23 · a new child for every execution** | The supervisor keeps one spare ready. It took 63 to 71 ms to replace a child in TICK-705, so expect about 15 executions a second per container, not 300. The child runs as its own user on a read-only file system, and can't start or trace other processes. The supervisor ends everything the child leaves behind. | A flaw in the sandbox exposing the next customer's data |
| **D24 · Tier 2 is declared, never chosen by us** | `runtime` is `sandbox` or `container`, per handler. `container` is refused with `runtime_not_available` until TICK-707 is designed. It will use the same channel and requests, and get no more access. | Code moving to a weaker sandbox on its own |
| **D25 · the patched qjs, if we still need it** | With D22 and D23, the patch only gives a nicer error. If SP-2 shows that the unpatched engine is killed in time during `os.sleep` and timer waits, we drop the patch. If not, the Technical Architect owns it and offers it upstream. Either way they rerun the sleep, allocation and isolation tests on every qjs or wazero upgrade, and both libraries join ADR-023 D9's CI list. | A patch that nobody maintains |

### What app code can ask for

Host API version 1. It only grows within version 1. Each request goes through one function in the worker that makes D14's checks and counts the limits.

| Request | Needs | Behaviour |
|---|---|---|
| `records.get(id)`, `records.list(entity, filter, page)` | `records:read` | The same query code as the public API, as the app's account. At most 50 per page |
| `records.update(id, patch, {version, callKey})` | `records:write` | The write pipeline, field checks included. `source = plugin`, the origin kept, depth one higher. The write key is made from execution id and `callKey`, so a retry writes once: **the same `callKey` on the same record returns the first result with `replayed: true`, even if the patch differs**; on another record it gives `call_key_reused`. **`version` is required** (I4). Our examples read the record again with `records.get` just before the update, never using the version from the input, which is the old one on a retry. A stale version gives `version_conflict`; if the app doesn't catch it, the handler is retried (D13) |
| `request.invoke({connection, operation, values, body, callKey})` | An approved connection | ADR-023-A1, unchanged |
| `kv.get(key)`, `kv.set(key, value, {ifVersion, callKey})`, `kv.delete(key, {ifVersion, callKey})` | – | Private to one installation. 1,000 keys of up to 32 KiB. A retry gets the stored result of each write it already made. Audited by a hash of the key name and the version, never by name or value |
| `log(text)` | – | At most 4 KiB per execution, kept 7 days. Shown only if the app **never had** a `records:*` scope (D4a), until ADR-012's rule for AI run text ("the reader may see at least what the app may see") is built |

**An app always acts as itself**, never as the person who changed the ticket. **There is no `records.create` yet:** each new ticket is a new record, so D17's "once per record" doesn't stop an app that answers a new ticket with several more. Trigger: the first customer need, with a limit on created records per origin.

**I8, clarified (CTO ruling).** I8 says tenant code uses "a scoped token". For code that **we run**, in Tier 1 or Tier 2, the channel takes the token's place: rights, tenant and deadline stay in the worker, and nothing exists that could be stolen. Apps that run elsewhere still need a scoped token. ADR-012's text about AI in I8 stays as it is.

### Databases in the customer's network

| # | Decision |
|---|---|
| **D26 · version 1** | A database reachable through a public REST or OData address is an ordinary connection. **We never open a database connection to a customer.** |
| **D27 · later: an agent on the customer's side** | Not built now. It needs its own RFC, which must keep these rules. (1) The agent calls us; we never call in. (2) The database password stays with the agent. (3) App code names a query and gives values; the SQL is a fixed text with parameters. (4) **The agent holds its own list of allowed queries**, so a break-in on our side can't run new SQL. (5) It uses a read-only database account and a read-only transaction; reading the SQL text to find out whether it is a SELECT isn't enough. (6) Its key works for one installation and only for this. (7) Answers obey D15 and the 1 MiB limit. **Trigger:** the first signed customer whose database has no public address |

## 4. Data and API

| Table | Shape |
|---|---|
| **`app`** | PK `(tenant_id, id)`, `key` unique per tenant, `name` |
| **`app_version`** | PK `(tenant_id, app_id, version)`, `manifest jsonb`, `code text`, `sha256`, `created_by`, `check_state`, `check_code`. `nava_worker` may update only the last two |
| **`app_installation`** (ADR-025) | Adds `app_id`, `app_version` (foreign key with `tenant_id`), `settings jsonb`, `records_ever` |
| **`app_trigger`** | One row per event handler of an enabled installation, rewritten when the version or state changes. PK `(tenant_id, entity_definition_id, event, installation_id, handler_key)`, `app_version`, `when`, `fields`. Limits are counted under a per-tenant lock |
| **`app_schedule`**, **`app_clock_head`** | Next planned time per scheduled handler; the live clock run per tenant |
| **`app_execution`** | PK `(tenant_id, id)`. `installation_id`, `handler_key`, `app_version`, `trigger_kind` (`event`, `schedule`, `manual`, `check`, `connection_test`), `record_id`, `origin_id`, `depth`, `trigger_at`, `changed_fields` (names only, unreadable for `nava_app`), `created_at`, `attempt`, `state`, `outcome` (fixed codes). CHECK: an event has a `record_id` and an `origin_id`. No foreign key to `app_installation`, which every matching save would lock. No ticket content |
| **`app_execution_content`** | PK `(tenant_id, execution_id, kind, item)`, `kind` is `input`, `answer` or `kv`. `content bytea` (`jsonb` refuses `\u0000`), `created_at`. **Ticket content.** Never exported |
| **`app_engine_slot`** | PK `(tenant_id, slot)`, `execution_id`, `running_until`. 16 rows, made with the tenant's first app version; the worker uses only as many as D16 allows |
| **`app_kv`** | PK `(tenant_id, installation_id, key)`, `value`, `version` |
| **`app_log`** | PK `(tenant_id, execution_id)`, `installation_id`, `text`, `created_at`. The tenant's `app.clock` run deletes rows older than 7 days |

**Indexes on `app_execution`,** besides the primary key:
- **The claim:** unique `(tenant_id, installation_id, handler_key, record_id, origin_id) WHERE trigger_kind = 'event'`. The insert is the "once per origin" claim, and D17 counts on it. `cascade_start` can't serve, because its `definition_id` is a foreign key to workflow definitions.
- `(created_at)` for the purge, and `(tenant_id, installation_id, id)` for the list.

**Rights**

| Role | May | May not |
|---|---|---|
| `nava_worker` | `UPDATE (attempt, state, outcome)` on `app_execution`; read and write content, `kv`, logs and slots | Set or change `created_at` anywhere, or update `trigger_at` |
| `nava_app` | Insert executions, and the input of a connection test. DELETE on content, `kv` and logs, with SELECT on their key columns | Read stored content or `kv` values. It reads log text only on the route that checks D4a |
| `nava_purge` | SELECT and DELETE through the four policies below, with SELECT on key columns and `created_at` only | See any content |

**Purge: four policies, no hourly job.** Each has its age check inside, on the time the database set. When ADR-022's story lands, they gain its tenant-state clause.

| Table | SELECT and DELETE only where | Why it is safe |
|---|---|---|
| `app_execution` | `created_at < now() - interval '768 hours'` (32 days) | Every execution ends within about 48 h. This also removes one that never closed |
| `app_execution_content` | `created_at < now() - interval '25 hours'` | No attempt may start more than 24 h after the input was stored (D12). If a later attempt finds its input gone, it closes the execution and never builds a new one |

**The CTO signed off four policies with other ages (30 days after close, 72 h), so these need a short confirmation.** No role reaches across tenants for anything else.

- **All** tables have forced row-level security with the standard tenant policy, and an entry in `db/tenant-tables.yaml`. Removing a tenant (ADR-022) deletes their rows.
- **Uninstall** first takes an exclusive advisory transaction lock on the installation id, then changes the state, then deletes triggers, schedules, content, `kv` and logs. **Every `kv` or log write takes the same lock shared, and reads the installation's state in the next statement.** Both run in `READ COMMITTED`. Whichever comes second sees the other, so nothing is left behind.

All routes: tenant admin who is a person; 401; 403 for a non-admin, a host backend and an app; 404 for another tenant's id; invalid input writes nothing; a replay with the same `Idempotency-Key` acts once.

| Operation | Scenarios |
|---|---|
| `POST /apps`, `GET /apps`, `GET /apps/{id}` | 201, 200. 409 key taken |
| `POST /apps/{id}/versions`, `GET …/versions/{n}` | 201 with `check_state: pending`. 422 bad manifest, with a pointer. 422 `runtime_not_available`. 413 too large |
| `POST /app-installations` (ADR-025, extended with `app_id`, `app_version`, `settings`) | 201 without a second admin (D4). 409 `version_not_ready`, `requirements_missing` for scopes. 422 settings don't fit the schema |
| `PUT /app-installations/{id}` (ADR-025, extended) | 200. 409 `version_not_ready`, `requirements_missing`, `second_approval_required`, `request_used`, `request_expired` or `request_mismatch`. 422 settings don't fit the schema. 412, 428 |
| `POST /app-installations/{id}/handlers/{key}:run` | 202 with the execution id. 404 for a record the admin can't read, same as unknown. 409 not enabled |
| `GET /app-installations/{id}/executions`, `GET …/{execution_id}` | 200, ids, codes and times. What D7a hides is missing, not counted, and 404 |
| `POST …/connections/{id}/operations/{key}:test` | 202 with an execution id. **`nava-worker` makes the call,** so `nava-core` never needs the key. The execution then shows our outcome code and the HTTP status, **never the body**. It must start within 1 h. Only `repeatable` operations with method GET or HEAD. Audited, and counted against the connection's limits. 409 suspended, or no key |

## 5. Limits

They protect other customers (I1, I9) and are the same for everyone. **Only the figures marked "measured" are measured;** the rest are proposals for `docs/budgets.md`, to be marked unverified.

| Limit | Value | Basis |
|---|---|---|
| Turn · code in total · execution | 50 ms · 500 ms · 120 s | 50 ms: TICK-705. 120 s covers one call with its retries (about 100 s) |
| Memory | 64 MiB per script, 512 MiB per container | 64 MiB measured. **512 MiB inferred** |
| Engine start with a spare ready, and a 50-field handler, over the network | p95 ≤ 5 ms | Measured 3.75 ms on Linux (TICK-705), before D23 |
| Kill after a turn's limit | 5 ms | **Unverified (SP-2)** |
| Replacing a child | p95 ≤ 75 ms | 63 to 71 ms in TICK-705. **Unverified** under load (SP-2) |
| Container peak with spare and kill | < 450 of 512 MiB | **Unverified (SP-2)** |
| Requests per execution | 20 | Proposal |
| Per tenant | 20 apps, 50 handlers, 10 event handlers per ticket type | The last bounds the work added to a ticket save |
| Ticket save with apps | Create at 8 clients stays ≤ 50 ms p95 with 1 matching handler, and within 1 ms of today with 0 | **Unmeasured (SP-1).** Today it has only 2.8 ms to spare on a small tenant (47.2 of 50 ms). `gapless` types have 8 ms |

**What this means under load.** With two engines, one tenant gets one. If each execution waits 1 s for an outside system, that is about 3,600 an hour. An import of 10,000 tickets then takes just under 3 hours, and ADR-023-A1's limit of 60 calls a minute per app gives the same. More engines are the lever for the first number, not the second. The relay is a third limit: it takes at most 2 rows per tenant and poll, oldest first, so the same tenant's own workflows wait behind an import's app rows. It polls again at once while rows are waiting; SP-1 measures the resulting rate.

## 6. Options considered

| Option | Why it lost |
|---|---|
| **App code calls our public API with a token** (runner-up) | It needs a network path and a stealable token inside the sandbox. It stays the way for apps that run elsewhere |
| Temporal Schedules | The Temporal server would start workflows itself, past the relay, its allow-list and the tenant check |
| One workflow step per request of the app | Ticket content, or many more ids, in Temporal's history, and our workflow code would follow the app's code path |
| Update without a version (Technical Architect, for the crash case) | It breaks I4: a stale write must be a conflict, never last-writer-wins. Reading the record again solves the same case |
| An hourly job that closes dead executions | It would need to reach every tenant. The purge and the 49 h rule do the same (Postgres specialist) |
| Delete `kv` and logs when the last `records:*` scope goes | An admin could destroy an app's state by mistake, and code that copied text elsewhere would still be exempt. "Has ever had" is simpler |
| Bytecode instead of source in the database | QuickJS doesn't verify bytecode it reads, so a changed row could break out of the sandbox |
| Retry without stored content | No personal data at rest for 48 h. But "create an issue, then save its number" fails after any crash between the two, and that is the most common app |
| Store content in the call row | It would end that table's audit and export exemptions (CTO ruling on RFC-051) |
| A Go function for each request, with a deadline | Go code can't be interrupted. TICK-705 measured 150 ms past the limit |
| One long time limit covering code and waiting | An endless loop could then hold an engine for two minutes |
| Reuse the child process between executions | About 20 times the throughput, but an escape would see the next customer's data. Trigger: engines, not waiting, become the bottleneck |
| CEL for conditions | It suits the job: no side effects, not Turing-complete. But our own language already does it, and names every field it reads, which D7 needs. Trigger: a condition that must compute a value |
| Starlark | A general-purpose language, so ADR-023 D9 would keep it out of the worker. Its Go library has a step limit, but says that there is "no way to bound the memory" |
| Only a second admin for scopes, not for code | The approval would cover a name, not what the app does |

## 7. Requirements and invariants

**RFC-051 §10, all eight:**

| # | Met by |
|---|---|
| 1 · id and trigger time; a rerun is a new trigger | D11, D9. **The time comes from a fixed row, not the workflow input** |
| 2 · at most 24 h | D12, CI-A5 |
| 3 · heartbeats | D12: every 10 s |
| 4 · seeded random numbers and clock | D15 |
| 5 · replay without a body | D15: the body is kept until the execution closes |
| 6 · ticket content needs `records:read` | D6, D7 |
| 7 · the execution comes from the worker's channel | D19 |
| 8 · test call; loops; updates that add operations | `:test` route; D17; D3: the admin first adds the operation, with the key, while the old version runs, then switches |

| Invariant | Check |
|---|---|
| **I1, I2, I3** | Standard policies. The tenant comes from the outbox row. No new role; four purge policies, nothing else across tenants |
| **I4, I5** | Writes use the pipeline. Every update carries a version. Reads use the app's ACL and masks |
| **I6** | Only the relay starts `nava.app`. App code runs in an activity. Only ids in history. Needs a policy PR for two workflow types and one queue |
| **I7** | D11, D14, D15. **Limit:** as in ADR-023-A1, a wrongly declared operation can act twice |
| **I8** | D18 to D21, with the clarification in section 3 |
| **I9** | Same rule as ADR-001-A5, with its own claim. **Limit:** claims are purged after 32 days; after that only the depth limit stops an old chain |

## 8. Evidence, and what isn't verified

**My probe** (qjs v0.0.7 without the fork, wazero v1.9.0, Go 1.27.5; code and output attached). It ran on a busy Windows laptop, so the times are rough. It tests behaviour, not speed.

| Case | Result |
|---|---|
| Three requests of 200 ms each, 50 ms limit | Finished after 618 ms in 4 turns. **The limit counts per turn, so waiting is free** |
| Endless loop after a request, also one that catches the interrupt; endless `await` | Stopped after 51 to 79 ms |
| Two runs with the same seed | Same random number and time |
| 1 MiB strings until memory runs out | **5.5 to 11.4 s in one turn.** The 64 MiB cap stopped it, not the 50 ms limit |
| 1,024-element arrays until memory runs out | **1.0 to 1.4 s**, then interrupted |

A Go control that only grows a buffer to 64 MiB took 1.2 s on that laptop, so the times prove little. **The Technical Architect's reading of the engine's source does prove the point** (D22), on any operating system.

**From round 1:** the Postgres specialist showed on PostgreSQL 16.10 that counting engines lets two workers start at limit 1 and that slots don't; that uninstall could leave a `kv` row and the advisory lock prevents it; and that the loop count reads 5 buffers on a record with 15,000 executions. It wasn't a load test.

### The two spikes

Both are `Design spike`, need a CPU slot from the owner, and come before the stories that build on them.

**SP-1 · what apps add to a ticket save.** Create **and update**, `gaps` **and `gapless`** types, with 0, 1 and 10 matching handlers, 8 clients. Runs with and without handlers alternate within one session, because earlier separate runs read anything from 50 to 90 ms. It reports statements and buffers per save, the relay's rate for one tenant, and the fallback, all in one slot.
- **Pass:** section 5's line for 0 and 1 handler. The figure for 10 sets the limit per ticket type.
- **If 10 misses:** one outbox row per save, and the worker does the matching. **If 1 misses:** one statement that inserts all executions and outbox rows, since the fallback hardly helps there.

**SP-2 · the engine on Linux.** A miss changes a number, a size or how often the container restarts, not the shape of the design:

| Case | Pass | If it misses |
|---|---|---|
| Kill during allocation, native functions, `os.sleep` and timers, with the **unpatched** engine | Child dead ≤ 5 ms after the limit, next execution succeeds, 50 of 50 | Only sleeps miss: keep the patch (D25). Otherwise 20 ms, and a higher priority for the supervisor |
| 20 `mem-loop` runs in 512 MiB, **with the spare and a kill each time** | `memory.peak` < 450 MiB, no kernel kill | 768 MiB, or no spare, which costs 63 to 71 ms per start |
| Replacing a child under load | p95 ≤ 75 ms | More containers |
| First turn of a 256 KiB app | ≤ 50 ms | 200 ms for the first turn only. If that misses too, a smaller maximum app |
| An escaped child tries to leave a process or a file behind | Nothing is left for the next execution | **Restart the container after every execution.** Much less capacity, same isolation |
| `import('qjs:os')` and `import('qjs:std')`. **Needs no CPU slot** | Both refused, or a list shows only sleep, clock and timers, and `std.getenv` gives nothing | Refuse the imports in a patch. The engine doesn't ship until this passes |

**Also not verified:** `Date` and `Math.random` can be reached around our replacement, which harms only the app itself. ServiceNow's design, the model for D27, is taken from TICK-702 and wasn't checked again.

## 9. Risks

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **R1** | Ticket content is stored a second time, normally until the execution closes. After a dead workflow it lasts about 26 h from when it was stored, at worst about 74 h from the trigger. Backups keep it as long as they live. Its owner accepted this in round 1, before these exact times were known | Security & Multi-Tenancy Reviewer | First tenant with regulated data |
| **R2** | `kv` can hold personal data that erasing one person won't find. The app guide says: store ids, not text | Security & Multi-Tenancy Reviewer | First erasure request in a tenant with apps |
| **R3** | The second admin approves code they may not understand | Security & Multi-Tenancy Reviewer | Apps from outside authors |
| **R4** | A changed setting needs a second admin too, which is slow for harmless ones | Solution Architect | First complaint. Then: settings that the **approved version's** manifest marks harmless |
| **R5** | We depend on an engine library that hasn't reached 1.0, and perhaps on our own patch of it | Technical Architect | SP-2's result, or a security report |
| **R6** | A busy handler on one ticket can hit the 20-an-hour limit without a loop | Technical Lead | First false `loop_held` |
| **R7** | A late attempt can still send a `repeatable` or `keyed` call, so an older PUT may arrive after a newer one | Solution Architect | First report of an old value coming back |
| **R8** | With two engines, two busy tenants can hold both, and a third waits. The lever is more engines | Technical Lead | Slots are full for more than a minute |
| **R9** | A crash between an outside system's answer and our commit loses the answer. The app gets `outcome_unknown`; nothing is sent twice | Solution Architect | An app needs to look up the real outcome |

## 10. Acceptance tests

| # | Must show |
|---|---|
| **CI-A1** | Tenant B's app, installation, execution, `kv` and connection can't be read, run or named from tenant A: the same answer as an unknown id. An engine that sends another tenant's ids changes nothing |
| **CI-A2** | From inside the engine container: PostgreSQL, Temporal, `nava-core`, another engine, the metadata address and the internet can't be reached. No key file, no certificate of our CA, and the child can't read the engine's own key. A connection without a worker certificate is refused. No program contains both the engine and the code that opens secrets. SP-2's result for `qjs:os` and `qjs:std` still holds |
| **CI-A3** | Without `records:read`, subscribing is refused. An unreadable record, a `when` on a masked field, or a change to masked fields only: the handler doesn't start. **An admin for whom `salary` is masked sees identical answers from the list and by id whether `when: salary > 100000` matched or not** |
| **CI-A4** | The worker is killed (a) after the Jira answer is committed: the retry puts the right number on the ticket, also when the ticket was edited in between; (b) after Jira answered and before the commit: `outcome_unknown`, nothing sent again. One Jira issue in both. (c) A `once` answer that arrives after a newer attempt began is still stored. (d) An answer with `\u0000` is stored |
| **CI-A5** | `ScheduleToCloseTimeout` is at most 24 h. After close, no content row is left, for every outcome. A dead workflow's execution shows as `expired` after 49 h, and its content is gone 26 h after it was stored, **also for a tenant without schedules**. `nava_purge` sees and deletes only expired rows with no `WHERE` clause, and can't read content. `UPDATE app_execution SET trigger_at` fails with 42501 for every role. A closed or purged execution that is redelivered or reset: nothing sent, no row inserted |
| **CI-A6** | Two attempts at once: the older one can't change a ticket or `kv`, or claim a call. A handler that wrote the same `kv` key twice and died is retried without a conflict. A disabled app, or one that lost its scope, can't **read** either, from the next request on |
| **CI-A7** | Endless loop, endless `await`, sleep, regex, and both allocation cases, first and after a request: stopped within 10 ms of the limit, killed if needed, and the next execution succeeds. TICK-705's 20 `mem-loop` runs in 512 MiB |
| **CI-A8** | Alone, an admin can't change version or settings of an app with `records:*`: 409, nothing written. **Also not after removing the scope;** then adding a connection gives 409 too, and logs stay hidden. **Also not from no version to version 1 on an app that a rule names.** `records_ever` can't be set back. An approval for other code, other settings or an older version is refused. Disabling works alone and stops the next request |
| **CI-A9** | A ticket → outside → ticket loop stops after 20 executions in an hour. Two apps that react to each other stop by the depth limit. Of 25 changes that waited in a queue, only those above 20 are held |
| **CI-A10** | A tenant that fills every engine it may use doesn't stop another tenant's handler from starting. Two workers at once with one free slot: one starts. A killed worker's slot is free again within 45 s |
| **CI-A12** | `kv.set` and a log write beside an uninstall, two real transactions, in both orders: no row left |
| **CI-A11** | A schedule runs once per planned time, across a restart, a redelivery, a repeated clock step and both clock changes. After 3 h of downtime it runs once |

## 11. Order of work

| Slice | Content | Waits for |
|---|---|---|
| **0** | SP-1 and SP-2 | A CPU slot from the owner |
| **1 · first handler runs** | Apps and versions, D4, the engine, events, `records.*`, the execution list | S91, slice 0 |
| **2 · connections** | S93 and S94, plus D15's stored answers and the `:test` route | S93: this ADR. **S94: slice 1** |
| **3** | Schedules, `kv`, run now | Slice 1 |
| **4** | Screens, in Stitch first | S92, slice 1 |

**The story to name in TICK-1706's `Depends on:` is slice 1.** D15's stored *input* belongs to slice 1.

**For S91 or the first app story, whichever ships `records:*` scopes first:** `records_ever` (D4a) should be in the same release. If it comes later, every existing installation starts with true.

## 12. Still to confirm

| # | Point | Who |
|---|---|---|
| **1** | SEC-B1, SEC-B2, SEC-B3 resolved | Security & Multi-Tenancy Reviewer |
| **2** | DM-1, DM-2, DM-3 resolved | Postgres & Data Modeling Specialist |
| **3** | Q3's conditions met, and F4 solved without giving up the version | Technical Architect |
| **4** | The purge ages, 32 days and 25 hours, in place of the ones signed off | CTO |

Nothing here needs the owner: no tenant-isolation gap, no vendor, no licence cost. Two engine containers need about 1 GiB of memory per deployment.

## Response — round 1

**All six blocking items are accepted.** None is rejected or deferred.

| Item | Change |
|---|---|
| **SEC-B1** scope removed, data stays | "Has, or has ever had". Stored as `records_ever`, which no role can set back. It decides D4, connections and logs (D4a). Uninstall deletes logs. CI-A8 |
| **SEC-B2** the list reveals masked fields | The reader must be able to read the record and every field that `when` and `fields` name, in the version that ran (D7a). CI-A3 |
| **SEC-B3** "chosen at install" | Only in the `POST` that creates the installation; its fields are now in section 4 (D4). CI-A8 |
| **DM-1** engine count | `app_engine_slot` with `SKIP LOCKED` (D16). `running_until` left `app_execution`. CI-A10 |
| **DM-2** `kv` left after uninstall | The advisory lock, for log writes too (section 4). CI-A12 |
| **DM-3** retry fails on its own `kv` write | Each write's result is stored in `app_execution_content`; `kv` calls take a `callKey` (D15). CI-A6 |

**CTO rulings**

| Ruling | Where |
|---|---|
| Q1: purge conditions 1 to 4 | Section 4, CI-A5. **The ages changed, so this needs a confirmation** |
| The role behind the hourly check | There is no such job any more, so no fifth policy |
| Q4: I8 only for code that we run; every request checked again | Section 3; D14 |
| What if SP-2 misses | Section 8 |

**Technical Architect** (no blocking items)

| Item | Result |
|---|---|
| Q3, conditions 1 to 3 | Taken: D11, CI-A5 |
| F3, F5, F6, F8, F10, F11 | Taken: headline and R9; D14; D13; D13a and D16; D21; section 5 |
| **F4** | **Problem accepted, fix changed.** An optional `version` would break I4, and the pipeline refuses an update without one. Instead the app reads the record again before the update, and an uncaught `version_conflict` is retried. A repeated `callKey` returns the first result |
| **F5, attempt number in the call row** | Not needed as a column. The attempt check is in the same transaction as the claim |
| F7 | Taken, with one difference: the workflow's timer runs 24 h from its own start, because it holds only ids. The claim enforces the exact time |
| F2, F9 | In SP-2; D25 now depends on it |

**Other non-blocking items**

| Items | Result |
|---|---|
| SEC-N1 to SEC-N7, and Security's five conditions for Q1 | Taken |
| Security: run the hourly check in `app.clock` | Replaced by DM-4, which needs no job. `app.clock` deletes old logs, so every tenant with an app has it |
| DM-4 to DM-13, and the six changes to SP-1 | Taken |
