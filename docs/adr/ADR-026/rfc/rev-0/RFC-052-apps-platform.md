---
type: rfc
id: RFC-052
title: "Apps platform: a customer's own code reacts to tickets and schedules, in a sandbox that can only ask our worker for things"
status: DRAFT (rev 0, before critique round 1)
date: 2026-12-26
issue: TICK-706
becomes: "ADR-026 (number assumed: ADR-025 is the highest on main)"
would_amend: "ADR-001 A.2, A.3 and the wording of I8; ADR-012-A2 A2-3, A2-7, A2-8; ADR-023 D9 (CI list); ADR-023-A1 A1-5 and its replay limitation; ADR-025 D2, D16, R3; the TICK-705 decision on the process kill"
---

# RFC-052: Apps platform

**What changes:** an administrator can add a small program, an app, to their workspace. It runs when a ticket is created or changed, on a schedule, or when an admin starts it. It can read and change tickets and call outside systems.
**Why:** today every integration needs work from us. Customers can't connect their own Jira or run their own logic.
**What you'll see when it's done:** a new ticket creates an issue in the customer's Jira, and the Jira number appears on the ticket. If our servers crash halfway, there is still only one Jira issue, and the number still arrives.
**Codes used below:**
- **App** = code plus a description of what it needs (the **manifest**), in numbered **versions**. **Installation** = an app switched on for a customer, with its own account ([ADR-025](https://github.com/Navaladi2019/TicketingSystem/blob/main/docs/adr/ADR-025-app-principal-and-scoped-tokens.md)). **Handler** = one function of an app. **Execution** = one run of a handler, retries included. **Attempt** = one try.
- **Trigger** = what started an execution: an event, a schedule or an admin. **Origin** = the change that began a chain of automatic changes. **`call_key`** = the app's own name for one call within an execution.
- **Engine** = the program that runs app code. **`nava-worker`** = our service that does the work. **Turn** = one uninterrupted stretch of app code between two requests to the worker. **qjs** = the JavaScript engine chosen in TICK-705; **wazero** = the WebAssembly runtime under it.
- **Outbox** = the table a change uses to book follow-up work. **Relay** = the process that sends it to **Temporal**, our workflow system. **ACL**, **mask** = which records, and which fields, an account may see.
- **`records:*`** = permission to read or write tickets. **Two-person rule** = the setting that asks a second admin to approve wider access. **Connection** = an outside system an admin set up for an app ([ADR-023-A1](https://github.com/Navaladi2019/TicketingSystem/blob/main/docs/adr/ADR-023-A1-connections.md)); its modes are `repeatable`, `keyed` and `once` (sent at most once).
- **Tier 1**, **Tier 2** = sandbox, container. **S20, S91, S93, S94** = stories: app accounts, apps reach tickets, connections are set up, apps call them. **D-n**, **CI-An**, **R-n**, **SP-n** = decisions, tests, risks, spikes here. **I1 to I9** = the ground rules in ADR-001.

> **Invariants source.** The issue has no project and the project's description is empty, so that check is **incomplete**. I checked against ADR-001 I1 to I9 instead (section 7).

## 1. Summary

- **App code can only ask.** It runs in its own container with no network, key, database or Temporal access. It sends requests over a channel that `nava-worker` opened, and the worker checks and does each one as the app's own account.
- **A retry sees what the first attempt saw:** the same input, clock and random numbers, and the stored answers of its `once` calls. That closes the gap ADR-023-A1 left open, and it means **keeping ticket content for up to about 48 hours**. This is the main trade-off.
- **New code for an app that reaches tickets needs a second admin**, as a key does. Otherwise one admin could publish code that copies hidden tickets to where they can read them.
- **No Temporal Schedules**, although the issue names them. Only the relay may start workflows (I6), so schedules use the pattern our date sweep already uses.
- **Deferred, with rules fixed now:** containers (Tier 2) and the agent for private databases. A database behind a public REST or OData address works in the first version.
- **One finding changes a TICK-705 decision:** a script that allocates a lot of memory ran 1 to 11 s past the 50 ms limit in my probe. The process kill has to be part of the main defence, not only a backstop.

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
  W->>D: claim the attempt, check installation, scopes, ACL
  W->>D: load code and stored input (first attempt: build and store it)
  W->>E: open channel, send code, input, seed, time
  E->>W: request 1 (request.invoke, call_key "create")
  Note over W,E: no app code runs while the worker works
  W->>D: check the attempt is still current, then do it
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
| **D4 · a second admin for code** | While the two-person rule is on and the installation has any `records:*` scope, changing its version **or its settings** needs an approved `app_access` request with the new action `version`. It binds the old and new version, the SHA-256 of code and manifest, and the settings. An `add_scope` request, and a rule that names the app, show and bind them too. Same lock and `409 request_mismatch` as ADR-023-A1. **The version chosen at install is exempt,** as the first key is in ADR-025: no rule names the app yet, so it reads nothing, and whoever approves that rule sees the version. **One admin is enough** to disable, uninstall or remove scopes. | One admin who can't see HR cases publishing code, or a setting, that copies them to a ticket they can see |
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
| **D7 · the app sees only what its account may see** | The worker reads the record **as the app's account**, ACL and masks applied. The handler doesn't start if the record is unreadable, or if `when` or `fields` names a field that is masked for the app. | An app learning a hidden value from the fact that it was started |
| **D8 · schedules through the outbox** | Every 15 minutes at the most often: `every_minutes`, `daily` or `weekly`, in the tenant's time zone. One chain of `app.clock` runs per tenant, built like the [date sweep](https://github.com/Navaladi2019/TicketingSystem/blob/main/docs/architecture/date-sweep.md): it first books its next run, at most an hour ahead, then starts what is due. Missed times aren't made up: one run, then the next planned time. | A second way to start workflows, past the relay and its tenant checks. The relay also gives up on rows older than 24 h, so one long-dated row per schedule would be fragile |
| **D9 · run now** | An admin who is a person can run any handler. For an event handler they name a record that **they** can read. Each run is a new trigger with a new id, and is audited. | An admin probing records they can't see |
| **D10 · conditions** | `when` uses the condition language we have (`internal/condition`). No CEL and no Starlark (section 6). | A second language, and one more engine to keep away from keys |

### Running a handler

| # | Decision | What it prevents |
|---|---|---|
| **D11 · one id, one time** | **The execution id is the id of its outbox row.** There is one row per tenant, installation, handler and trigger, so a redelivery, a retry and a workflow reset all keep it. The trigger time is `app_execution.trigger_at`: the commit time of an event, or the planned time. No role may update it. **This departs from the letter of ADR-023-A1:** the time isn't a workflow input, because our guard lets only ids into Temporal's history. | Two Jira issues after a crash |
| **D12 · one activity, 24 hours** | Workflow `nava.app` waits while the tenant is suspended, then runs **one** activity: `ScheduleToCloseTimeout` 24 h, one attempt at most 150 s, a heartbeat every 10 s from a timer, `HeartbeatTimeout` 30 s. An execution that hasn't started 24 h after its trigger closes as `expired`. So nothing is sent later than about 48 h, well inside the 6-day limit. | Retries that outlive the record of what was sent |
| **D13 · what is retried** | Our own faults: at most 5 attempts. An app can ask with `throw new nava.RetryLater(seconds)`, within the same 5. Any other error, a time limit or a memory limit is final. Waiting for a free engine isn't an attempt. | Broken code running for hours |
| **D14 · late attempts can't write** | Each attempt takes the next `attempt` number. Every request that writes or sends locks the execution row `FOR SHARE` and goes on only if it is open and the number is its own. It also checks again that the installation is enabled and has the scope. | An attempt that Temporal gave up on still writing. A disabled app that carries on |
| **D15 · a retry sees the same world** | On the first attempt the worker stores the handler's input: the record as the app may see it, and the settings. The clock is the trigger time and random numbers are seeded from the execution id. The answer of a `once` call is stored **in the transaction that marks it `done`**, up to 64 KiB each and 256 KiB per execution; a larger one replays without a body, as today. **All of it is deleted in the transaction that closes the execution.** If the app has lost sight of the record, or its mask changed, the execution closes as `access_changed`. | A retry that sends a different body and gets `call_key_reused`. A Jira issue whose number is lost |
| **D16 · fair use** | At most half of the engines run one tenant's code at a time, counted in the database, at least two engines per deployment. App executions get their own task queue `nava-app-tq` and their own `nava-worker` deployment. | One customer's slow system stopping everyone's apps, or our own workflows |
| **D17 · loops through outside systems** | An app handler starts at most once per origin and record, and its writes count toward I9's depth limit. A loop that leaves us and comes back starts a new origin, so a counter stops it: **more than 20 executions of one handler on one record in an hour** close as `loop_held`, and the admin sees it. No event is delivered to an app that runs elsewhere. This settles ADR-025 R3 as *bounded, not detected*. | Ticket → Jira → ticket, for ever |

### The engine

| # | Decision | What it prevents |
|---|---|---|
| **D18 · `nava-engine`** | Its own program and container, 512 MiB, one execution at a time, `GOMEMLIMIT=192MiB` on the child process, as TICK-705 decided. It accepts connections from the app pool of `nava-worker` and opens none. Its network holds nothing else. | App code reaching our network, a key, or Temporal |
| **D19 · the worker opens the channel** | One channel per attempt. The engine is never told the tenant, installation or execution. The worker takes them from its own row, and ignores any such claim. Everything the engine sends is treated as hostile: fixed schema, at most 1 MiB, at most 20 requests per execution. | A sandbox escape that acts for another customer |
| **D20 · no certificate from our CA** | The channel uses TLS from a **separate CA, used for nothing else**. | An escaped script holding a certificate that Temporal's front door accepts (ADR-001 A.2: sandbox hosts hold none) |
| **D21 · turns** | A request to the worker only puts an entry in a list and returns a promise. The turn ends, the worker does the work with no app code running, and a new turn delivers the answer. **No Go function is exposed to app code.** Limits: 50 ms per turn, 500 ms of code in total, 120 s in all. | The 50 ms limit making a 2 s call to Jira impossible. Go code that ignores the deadline |
| **D22 · the kill is part of the limit** | The supervisor kills the child 5 ms after a turn's limit. Heavy allocation needs this, not only stuck Go code (section 8). | A script holding an engine for seconds |
| **D23 · a new child for every execution** | The supervisor keeps one spare ready. It took 63 to 71 ms to replace a child in TICK-705, so expect about 15 executions a second per container, not 300. | A flaw in the sandbox exposing the next customer's data |
| **D24 · Tier 2 is declared, never chosen by us** | `runtime` is `sandbox` or `container`, per handler. `container` is refused with `runtime_not_available` until TICK-707 is designed. It will use the same channel and requests, and get no more access. | Code moving to a weaker sandbox on its own |
| **D25 · fork owner** | The Technical Architect owns the 3-part qjs patch, offers it upstream, and reruns the sleep, allocation and isolation tests on every qjs or wazero upgrade. Both join ADR-023 D9's CI list. | A patch that nobody maintains |

### What app code can ask for

Host API version 1. It only grows within version 1. Each request goes through one function in the worker that checks scope, attempt, installation and limits.

| Request | Needs | Behaviour |
|---|---|---|
| `records.get(id)`, `records.list(entity, filter, page)` | `records:read` | The same query code as the public API, as the app's account. At most 50 per page |
| `records.update(id, patch, {version, callKey})` | `records:write` | The write pipeline, field checks included. `source = plugin`, the origin kept, depth one higher. The write key is made from execution id and `callKey`, so a retry writes once. A stale version gives `version_conflict` |
| `request.invoke({connection, operation, values, body, callKey})` | An approved connection | ADR-023-A1, unchanged |
| `kv.get`, `kv.set(key, value, {ifVersion})`, `kv.delete` | – | Private to one installation. 1,000 keys of up to 32 KiB. Audited by key name and version, never by value |
| `log(text)` | – | At most 4 KiB per execution, kept 7 days. Shown only if the app has no `records:*` scope, until ADR-012's rule for AI run text ("the reader may see at least what the app may see") is built |

**An app always acts as itself**, never as the person who changed the ticket. **There is no `records.create` yet:** each new ticket is a new record, so D17's "once per record" doesn't stop an app that answers a new ticket with several more. Trigger: the first customer need, with a limit on created records per origin.

I8 says tenant code uses "a scoped token". Here the channel takes the token's place: rights, tenant and deadline stay in the worker, and nothing exists that could be stolen. That is stricter, but the words differ, so **the ADR would clarify I8**. The CTO should rule on this.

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
| **`app_installation`** (ADR-025) | Adds `app_id`, `app_version` (foreign key with `tenant_id`), `settings jsonb` |
| **`app_trigger`** | One row per event handler of an enabled installation, rewritten when the version or state changes. PK `(tenant_id, entity_definition_id, event, installation_id, handler_key)` |
| **`app_schedule`**, **`app_clock_head`** | Next planned time per scheduled handler; the live clock run per tenant |
| **`app_execution`** | PK `(tenant_id, id)`. `installation_id`, `handler_key`, `app_version`, `trigger_kind`, `record_id`, `origin_id`, `depth`, `trigger_at`, `attempt`, `state`, `outcome` (fixed codes), `running_until`. **Unique `(tenant_id, installation_id, handler_key, record_id, origin_id)` for events:** the insert is the "once per origin" claim. No ticket content |
| **`app_execution_content`** | Stored input and `once` answers. PK `(tenant_id, execution_id, item)`. **Ticket content.** Never exported, deleted at close |
| **`app_kv`** | PK `(tenant_id, installation_id, key)`, `value`, `version`, and the execution and `call_key` of the last write, so that a retry isn't a conflict |

- **All** have forced row-level security with the standard tenant policy, and an entry in `db/tenant-tables.yaml`. Uninstall deletes triggers, schedules, content and `kv`.
- **`app_execution` has its own claim,** because `cascade_start.definition_id` is a foreign key to workflow definitions.
- **An hourly check** closes executions still open after 49 h and deletes their content. No Temporal call is needed, because D12 bounds the time.
- **Four new policies across tenants for `nava_purge`:** SELECT and DELETE on `app_execution` (closed more than 30 days ago) and on `app_execution_content` (older than 72 h, as a safety net). **The CTO must sign these off.**

All routes: tenant admin who is a person; 401; 403 for a non-admin, a host backend and an app; 404 for another tenant's id; invalid input writes nothing; a replay with the same `Idempotency-Key` acts once.

| Operation | Scenarios |
|---|---|
| `POST /apps`, `GET /apps`, `GET /apps/{id}` | 201, 200. 409 key taken |
| `POST /apps/{id}/versions`, `GET …/versions/{n}` | 201 with `check_state: pending`. 422 bad manifest, with a pointer. 422 `runtime_not_available`. 413 too large |
| `PUT /app-installations/{id}` (ADR-025, extended) | 200. 409 `version_not_ready`, `requirements_missing`, `second_approval_required`, `request_used`, `request_expired` or `request_mismatch`. 422 settings don't fit the schema. 412, 428 |
| `POST /app-installations/{id}/handlers/{key}:run` | 202 with the execution id. 404 for a record the admin can't read, same as unknown. 409 not enabled |
| `GET /app-installations/{id}/executions`, `GET …/{execution_id}` | 200, ids, codes and times. Executions on records the reader can't see are missing and not counted |
| `POST …/connections/{id}/operations/{key}:test` | 200 with our outcome code and the HTTP status, **never the body**. Only `repeatable` operations with method GET or HEAD. Audited, and counted against the connection's limits. 409 suspended, or no key |

## 5. Limits

They protect other customers (I1, I9) and are the same for everyone. **Only the figures marked "measured" are measured;** the rest are proposals for `docs/budgets.md`, to be marked unverified.

| Limit | Value | Basis |
|---|---|---|
| Turn · code in total · execution | 50 ms · 500 ms · 120 s | 50 ms: TICK-705. 120 s covers one call with its retries (about 100 s) |
| Memory | 64 MiB per script, 512 MiB per container | 64 MiB measured. **512 MiB inferred** |
| Engine start and 50-field handler, over the network | p95 ≤ 5 ms | Measured 3.75 ms, without D23 |
| Requests per execution | 20 | Proposal |
| Per tenant | 20 apps, 50 handlers, 10 event handlers per ticket type | The last bounds the work added to a ticket save |
| Added to a ticket save | ≤ 1 ms p95 with no matching handler | **Unmeasured (SP-1).** Create at 8 clients has only 2.8 ms to spare on a small tenant (47.2 of 50 ms) |

**What this means under load.** With two engines, one tenant gets one. If each execution waits 1 s for an outside system, that is about 3,600 an hour. An import of 10,000 tickets then takes just under 3 hours, and ADR-023-A1's limit of 60 calls a minute per app gives the same. More engines are the lever for the first number, not the second.

## 6. Options considered

| Option | Why it lost |
|---|---|
| **App code calls our public API with a token** (runner-up) | It needs a network path and a stealable token inside the sandbox. It stays the way for apps that run elsewhere |
| Temporal Schedules | The Temporal server would start workflows itself, past the relay, its allow-list and the tenant check |
| One workflow step per request of the app | Ticket content, or many more ids, in Temporal's history, and our workflow code would follow the app's code path |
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
| **I1, I2, I3** | Standard policies. The tenant comes from the outbox row. No new role; four purge policies |
| **I4, I5** | Writes use the pipeline. Reads use the app's ACL and masks |
| **I6** | Only the relay starts `nava.app`. App code runs in an activity. Only ids in history. Needs a policy PR for two workflow types and one queue |
| **I7** | D11, D14, D15. **Limit:** as in ADR-023-A1, a wrongly declared operation can act twice |
| **I8** | D18 to D21. Wording to clarify |
| **I9** | Same rule as ADR-001-A5, with its own claim. **Limit:** claims are purged after 30 days; after that only the depth limit stops an old chain |

## 8. Evidence, and what isn't verified

**My probe** (qjs v0.0.7 without the fork, wazero v1.9.0, Go 1.27.5; code and output attached). It ran on a busy Windows laptop, so the times are rough. It tests behaviour, not speed.

| Case | Result |
|---|---|
| Three requests of 200 ms each, 50 ms limit | Finished after 618 ms in 4 turns. **The limit counts per turn, so waiting is free** |
| Endless loop after a request, also one that catches the interrupt; endless `await` | Stopped after 51 to 79 ms |
| Two runs with the same seed | Same random number and time |
| 1 MiB strings until memory runs out | **5.5 to 11.4 s in one turn.** The 64 MiB cap stopped it, not the 50 ms limit |
| 1,024-element arrays until memory runs out | **1.0 to 1.4 s**, then interrupted |

A Go control that only grows a buffer to 64 MiB took 1.2 s on that laptop, so Linux should be much faster. **Whether it stays under 50 ms there is unknown.** TICK-705 ran its memory cases with a 3 s limit, so it couldn't show this.

| Not verified | How | When |
|---|---|---|
| **SP-1 · cost of matching in a ticket save**, with 0, 1 and 10 handlers. `Design spike`, needs a CPU slot | Our create benchmark. **If it misses,** the save writes one outbox row and the worker does the matching | Before the event story |
| **SP-2 · the engine on Linux with the fork:** the kill on allocation, a 256 KiB app, a new child per execution, and TICK-705's 512 MiB test. `Design spike`, needs a CPU slot | TICK-705's harness | Before the engine story |
| `Date` and `Math.random` can be reached around our replacement | Known and accepted: it only harms the app itself | – |
| ServiceNow's design, the model for D27 | Taken from TICK-702, not checked again | With D27's RFC |

## 9. Risks

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **R1** | Ticket content is stored a second time, for up to about 48 h, and in backups as long as those live | Security & Multi-Tenancy Reviewer | First tenant with regulated data |
| **R2** | `kv` can hold personal data that erasing one person won't find. The app guide says: store ids, not text | Security & Multi-Tenancy Reviewer | First erasure request in a tenant with apps |
| **R3** | The second admin approves code they may not understand | Security & Multi-Tenancy Reviewer | Apps from outside authors |
| **R4** | A changed setting needs a second admin too, which is slow for harmless ones | Solution Architect | First complaint. Then: settings the manifest marks harmless |
| **R5** | We maintain a fork of a library that hasn't reached 1.0 | Technical Architect | Upstream refuses the option, or a security report |
| **R6** | A busy handler on one ticket can hit the 20-an-hour limit without a loop | Technical Lead | First false `loop_held` |

## 10. Acceptance tests

| # | Must show |
|---|---|
| **CI-A1** | Tenant B's app, installation, execution, `kv` and connection can't be read, run or named from tenant A: the same answer as an unknown id. An engine that sends another tenant's ids changes nothing |
| **CI-A2** | From inside the engine container: PostgreSQL, Temporal, `nava-core`, the metadata address and the internet can't be reached. No key file, no certificate of our CA. No program contains both the engine and the code that opens secrets |
| **CI-A3** | Without `records:read`, subscribing is refused. An unreadable record, or a `when` on a masked field: the handler doesn't start, and nothing shows the app or a reader why |
| **CI-A4** | The worker is killed after Jira answered and before the ticket is updated. The retry updates the ticket with the right number, and Jira has one issue. Also with the ticket edited in between |
| **CI-A5** | `ScheduleToCloseTimeout` is at most 24 h. After close, no content row is left, for every outcome. A dead workflow's execution is closed and emptied within 50 h |
| **CI-A6** | Two attempts at once: the older one can't write, send or change `kv` |
| **CI-A7** | Endless loop, endless `await`, sleep, regex, and both allocation cases, first and after a request: stopped within 10 ms of the limit, killed if needed, and the next execution succeeds. TICK-705's 20 `mem-loop` runs in 512 MiB |
| **CI-A8** | Alone, an admin can't change version or settings of an app with `records:*`: 409, nothing written. An approval for other code, other settings or an older version is refused. Disabling works alone and stops the next request |
| **CI-A9** | A ticket → outside → ticket loop stops after 20 executions in an hour. Two apps that react to each other stop by the depth limit |
| **CI-A10** | A tenant that fills every engine it may use doesn't stop another tenant's handler from starting |
| **CI-A11** | A schedule runs once per planned time, across a restart, a redelivery and both clock changes. After 3 h of downtime it runs once |

## 11. Order of work

| Slice | Content | Waits for |
|---|---|---|
| **0** | SP-1 and SP-2 | A CPU slot from the owner |
| **1 · first handler runs** | Apps and versions, D4, the engine, events, `records.*`, the execution list | S91, slice 0 |
| **2 · connections** | S93 and S94, plus D15's stored answers and the `:test` route | S93: this ADR. **S94: slice 1** |
| **3** | Schedules, `kv`, run now | Slice 1 |
| **4** | Screens, in Stitch first | S92, slice 1 |

**The story to name in TICK-1706's `Depends on:` is slice 1.** D15's stored *input* belongs to slice 1.

## 12. Questions for the reviewers

| # | Question | Who |
|---|---|---|
| **Q1** | Is storing content until the execution closes (D15, R1) acceptable, and are the four purge policies? | CTO, Security & Multi-Tenancy Reviewer |
| **Q2** | Does a changed setting need the second admin (D4, R4)? I chose yes, the safer side | Security & Multi-Tenancy Reviewer |
| **Q3** | Does a trigger time read from a fixed row meet requirement 1 (D11)? | Technical Architect, who raised it |
| **Q4** | Is clarifying I8 enough for a channel in place of a token? | CTO |
| **Q5** | Are the unique index as the claim, and the count for D17, right for `app_execution`? | Postgres & Data Modeling Specialist |

Nothing here needs the owner: no tenant-isolation gap, no vendor, no licence cost. Two engine containers need about 1 GiB of memory per deployment.
