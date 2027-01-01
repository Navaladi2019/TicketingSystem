---
type: adr
id: ADR-026
title: "Apps platform: a customer's own code reacts to tickets and schedules, in a sandbox that can only ask our worker for things"
status: ACCEPTED
date: 2026-12-26
accepted: 2026-12-26 (Solution Architect verdict, TICK-706)
issue: TICK-706
rfc: RFC-052 rev 1 (docs/adr/ADR-026/rfc/RFC-052-apps-platform.md; rev 0 in rfc/rev-0/)
supersedes: none
amends: "[[ADR-001-platform-blueprint]] A.2 (two workflow types, one task queue), A.3 (four purge policies), I8 (clarified); [[ADR-012-A2-app-keys-need-second-admin]] A2-3, A2-4, A2-7, A2-8 (action `version`); [[ADR-023-adapters-and-secrets]] D9 (CI list); [[ADR-023-A1-connections]] A1-5, A1-9 and its replay limitation; [[ADR-025-app-principal-and-scoped-tokens]] D2, D16, R3; the process-kill decision of TICK-705"
evidence: "docs/adr/ADR-026/spikes/ (PostgreSQL 16.10; qjs v0.0.7, wazero v1.9.0, Go 1.27.5); docs/adr/ADR-026/critique/"
deciders: "Solution Architect (author); Technical Architect (round 1 CHANGES, re-check APPROVE); Security & Multi-Tenancy Reviewer (round 1 CHANGES, re-check APPROVE); Postgres & Data Modeling Specialist (round 1 CHANGES, re-check APPROVE); CTO (approved; signed off four purge policies and the clarification of I8)"
---

# ADR-026: Apps platform

**Status: ACCEPTED, 2026-12-26**, by the Solution Architect, after the comprehension check. The CTO and the three reviewers approved the proposal and found no way for one customer to reach another's data. Nothing is built yet. Two measurements come before the first story that runs app code (see "Order of work").

> **Amended by [ADR-024-A1](ADR-024-A1-workflow-step-calls-an-app.md)** (ACCEPTED 2026-12-26): a workflow can start a handler. D2: a new manifest runtime, `request`, a form without code, and `on.workflow`. D7a: the execution is booked by the workflow's `NextStep`. D14: the check also sets `acted`. D16: `app_engine_slot` gets a second pool, `form`. D17: starts by workflows count too. D24: `nava-worker` runs `request` handlers without the engine. `app_execution` gains `acted` and `unanswered`. **Every place that closes an execution started by a workflow, those in D12, D13, D13a and D14 included, locks the record, the run, its agents and then the execution.**

> **Erratum [ADR-026-E1](ADR-026-E1-engine-limits-after-measurement.md) (ACCEPTED 2027-01-01).** Limits after the measurement SP-2. D21: the first turn of every execution may take 200 ms, compiling included, and apps have no timers. D22, CI-A7: a child is dead at most 20 ms after its limit. D23: a child is replaced within 80 ms (p95) under load, and a container runs at least 15 executions a second. D25: we ship our own build of qjs, which has no `os`, `std` or `bjson`; the patch for sleeps isn't used.

> **Erratum [ADR-026-E2](ADR-026-E2-three-handlers-one-statement.md) (PROPOSED 2027-01-01).** After the measurement SP-1. D6: one SQL statement inserts all rows of a save. At most 3 event handlers per ticket type and event, counted over enabled apps, instead of 10 per type. `app_trigger` gains `app_id`. The line of 1 ms for a save that starts no handler is still open.

**What changes:** a customer's administrator can add a small program, an app, to their workspace. It runs when a ticket is created or changed, on a schedule, or when an admin starts it. It can read and change tickets and call other systems, such as Jira (a tool for tracking work), once an admin has set up the connection.
**Why:** today every link to another system needs work from us. Customers can't connect their own Jira or add their own logic. Accounts for apps and connections to outside systems are decided, but not built.
**What you'll see when it's done:** a new ticket creates an issue in the customer's Jira, and the Jira number appears on the ticket. If our servers crash halfway, there is never a second Jira issue, and the number still arrives. One short moment is the exception: if we crash between getting ready to send and saving Jira's answer, we can't know whether the issue was created. We don't send again, and the app is told that the result is unknown.
**Codes used below:**
- **App** = code plus a **manifest**, the description of what it needs, in numbered **versions**. **Tenant** = one customer. **Installation** = an app switched on for a tenant, with its own account ([ADR-025](ADR-025-app-principal-and-scoped-tokens.md)). **Handler** = one function of an app. **Execution** = one run of a handler, retries included. **Attempt** = one try. **Trigger** = what started an execution: an event, a schedule or an admin. **Origin** = the change that began a chain of automatic changes.
- **Connection** = an outside system that an admin set up for an app ([ADR-023-A1](ADR-023-A1-connections.md)). An operation on it is `repeatable`, `keyed` (the outside system recognises a repeat) or `once` (sent at most once). **`call_key`**, `callKey` in app code = the app's own name for one call within an execution. **Call row** = our note that a `once` call is about to be sent, committed before sending. **`outcome_unknown`** = what the app gets if that note exists and no answer was saved.
- **`nava-core`** = our API server. **`nava-worker`** = our service that does background work. **Engine**, `nava-engine` = the separate program that runs app code; its **supervisor** process starts one **child** process per execution and can kill it. **Slot** = the right to use one engine; it lasts 45 s unless extended (its **lease**). **Channel** = the encrypted connection that the worker opens to the engine for one attempt; both sides show a certificate, and only messages of a fixed form pass (RFC-052 D19, D20). **Turn** = one uninterrupted stretch of app code between two requests to the worker. **qjs** = the JavaScript engine chosen in **TICK-705**; **wazero** = the WebAssembly runtime under it.
- **Temporal** = our workflow system. An **activity** is one step of a workflow, retried by Temporal; it sends **heartbeats** to show that it is alive. **Outbox** = the table in which a change books follow-up work. **Relay** = the process that hands it to Temporal. **Clock run** = the workflow that starts due schedules.
- **ACL**, **mask** = which records, and which fields, an account may see. **`records:*`** = permission to read or write tickets. **Two-person rule** = the tenant setting under which wider access needs a second admin. **`app_access`** = the approval request for apps ([ADR-012-A2](ADR-012-A2-app-keys-need-second-admin.md)); its action says what is approved: a key, a scope, a `connection` (new or changed) or, new here, a `version`. `nava_app`, `nava_worker`, `nava_purge` = database roles. **`kv`** = an app's small private store; `ifVersion` in a write means "only if the entry still has this version". **`app_execution`** = one row per execution. **`app_execution_content`** = its stored input, answers and `kv` results.
- **D-*n*** = a decision, with the same number as in [RFC-052](ADR-026/rfc/RFC-052-apps-platform.md). **CI-A*n*** = an acceptance test in RFC-052 §10. **R*n*** = a residual risk. **SP-1, SP-2** = two spikes still to run. **I1 to I9** = the ground rules in [ADR-001](ADR-001-platform-blueprint.md): I4 = a write based on an old version is refused, I7 = no side effect happens twice, I8 = tenant code reaches data only through our interfaces, I9 = chains of automatic changes end. **S20, S85, S91 to S94** = stories: app accounts, the secret store, apps reach tickets, app screens, connections are set up, apps call them. **TICK-707** = the design of containers for apps. **ADR-022** = removing a tenant. **CPU slot** = time on a test machine that the product owner allots; it has nothing to do with an engine slot. **Stitch** = our screen design tool.

> **Invariants source.** The issue has no project, so no project description defines invariants and that check is **incomplete**. Checked against ADR-001 I1 to I9: all hold, with I8 clarified below. Limits on I7 and I9 are R7 and D17.

**What is normative.** This file, plus RFC-052 §3 (decisions in full, manifest, host API), §4 (tables, rights, API), §5 (limits), §8 (the spikes' pass marks) and §10 (tests). Where they differ, this file wins. **Six changes and one addition to rev 1 are marked ▲.**

## Decision

**App code can only ask.** It runs in its own container with no network, key, database or Temporal access. `nava-worker` opens a channel to it, checks each request and does it as the app's own account.

| # | Decision |
|---|---|
| **D1 to D3 · app, version, manifest** | A version is a manifest (`nava.app/v1`) and one JavaScript file of at most 256 KiB, and never changes. The manifest asks for rights and never grants any. The installation picks the version. Only a tenant admin who is a person publishes. |
| **D4 · second admin for code** | While the two-person rule is on and the installation **has, or ever had, a `records:*` scope**, changing its version or settings needs an approved `app_access` request with the action `version`. It binds the code's hash, the manifest and the settings. The only exemption is the version and settings in the `POST` that creates the installation: that app sees no ticket until an access rule names it, and whoever approves that rule sees the version and settings. **D4a:** "ever had" is a column, `records_ever`, which no role can set back. ▲ **A `version` or `connection` request can be filed whenever `records_ever` is true**, also when the app has no such scope now. Otherwise that app could never be updated again. |
| **D5 · checked before use** | The worker loads a new version once in the engine, without calling a handler. If it doesn't load, it is refused and can't be installed. |
| **D6, D7 · events** | The ticket's own transaction inserts the execution and its outbox row, for all matching handlers with one statement *(ADR-026-E2)*. The app sees the ticket as its own account, masks applied. The handler doesn't start if its condition names a field hidden from the app, or if every changed field is hidden. **D7a:** a person sees an execution only if they can read the ticket and every field its condition names. |
| **D8, D9 · schedules, run now** | One clock run per tenant, started through the outbox. **No Temporal Schedules.** An admin can run a handler on a ticket that they can read. |
| **D10 · conditions** | The condition language that our workflows already use (`internal/condition`). No CEL and no Starlark, two general expression languages. |
| **D11, D12 · one id, 24 hours** | The execution id is its outbox row's id. The trigger time is a column that no role can update. One activity per execution, retried for at most 24 h; an attempt lasts at most 150 s. A closed or missing execution is final. |
| **D13 · five attempts** | Counted in `app_execution.attempt`, not by Temporal. Waiting for a slot isn't counted. **D13a:** if a whole engine container disappears twice in one execution, it closes as `engine_lost`. ▲ **Added while writing this ADR:** the losses are counted in a new column, `app_execution.engine_losses`, which `nava_worker` may update. Rev 1 didn't say where. |
| **D14, D15 · retries** | Every request, reads included, checks again that the installation is enabled and has the scope. A write also checks, in its own transaction, that the attempt is still the newest, so a late attempt can't write to our database (outside calls: R7). A retry gets the stored input, a clock set to the trigger time, random numbers seeded from the execution id, and the stored answers. The details are below. |
| **D16 · fair use** | At most half of the engines run one tenant's code. A slot is a row in `app_engine_slot`. ▲ **The row also holds the `attempt`. A worker extends or frees a slot only if execution and attempt are its own.** Otherwise a late first attempt could free the slot that the second one is using. |
| **D17 · loops** | A handler starts once per origin and record. More than 20 executions of one handler on one record in an hour close as `loop_held`. |
| **D18 to D23 · engine** | One execution at a time, in a new child process. Its own network and its own certificate authority. 50 ms per turn (200 ms for the first one, *ADR-026-E1*), 500 ms of code in total, 120 s in all, 64 MiB. No timers and no imports *(ADR-026-E1)*. **The supervisor kills the child 5 ms after the limit.** That kill is part of the main defence, because the engine never looks at the clock inside some built-in functions. |
| **D24, D25** | Containers for apps are declared in the manifest but refused until TICK-707. Our patch of qjs stays only if SP-2 shows that we need it. *It does: one patch that takes out three modules, in our own build (ADR-026-E1).* |
| **D26, D27 · databases** | A database behind a public REST or OData address is an ordinary connection. We never open a database connection to a customer. An agent inside the customer's network needs its own RFC, under the rules in RFC-052 §3. |

**I8, clarified (CTO).** I8 says that tenant code uses a scoped token, a key with limited rights. For code that **we run**, the channel takes the token's place: rights, tenant and deadline stay in the worker, so nothing exists that could be stolen. Apps that run elsewhere still need a token. What ADR-012 added to I8 about AI is unchanged.

### What a retry gets ▲

**Starting an attempt** is one transaction, in this order:

1. Lock the execution row. If it is closed or missing: `closed`, final.
2. **Does an earlier attempt of this execution still hold a slot whose lease hasn't run out?** Then stop here, with a retryable error. Nothing is written, so the try isn't counted. Temporal tries again after 5 s, then in growing steps up to 60 s.
3. Take a free slot. If there is none: the same uncounted retry.
4. Raise `attempt`, or close the execution if five are used up.

The lock makes two new attempts take turns, so both can't pass step 2. A worker never extends a slot past its attempt's 150 s, so the wait is bounded. After a crash, the lease runs out within 45 s.

**A `once` call from an earlier attempt then gives:**

| What the call row says | The retry gets |
|---|---|
| `done` | The stored answer. Nothing is sent |
| `started`, and the earlier slot is live | This can't happen: step 2 made the retry wait |
| `started`, and the earlier slot ran out or was freed | `outcome_unknown`. Nothing is sent |

After `outcome_unknown` the app decides what to do, for example writing "please check Jira" on the ticket. The execution can then end normally.

If the old answer still arrives and the execution is open, it is stored, and a further attempt gets it. This is the Technical Architect's rule with the CTO's order. **It goes one step further: it holds for every new attempt**, not only for one that repeats a waiting call. The worker can't know in advance which calls the app will make, and it also makes R7 rarer. The cost: a retry after a crash can start up to 45 s later.

**`kv` writes.** ▲ On a retry, the worker looks up the stored result of the same `callKey` **before** it checks `ifVersion`. In the other order, the retry would fail on the version that its own first write had raised. These results don't count toward the 256 KiB of stored answers per execution, so a large Jira answer can't make a `kv` write fail.

### Data

Tables and rights are in RFC-052 §4. All tables have forced row-level security.

- ▲ **`created_at` is set by the database.** Neither `nava_app` nor `nava_worker` can set it, on insert or later: their INSERT rights leave that column out.
- **Four policies for `nava_purge`**, SELECT and DELETE on two tables, signed off by the CTO. The age check is inside each policy, and the role can't read any content. When ADR-022's story lands, they gain its extra clause for tenants that are being removed.

| Table | Deletes rows older than | Why that is safe |
|---|---|---|
| `app_execution_content` | 25 hours | No attempt starts more than 24 h after the input was stored, and one lasts at most 150 s. If the input is gone, the execution closes and never builds a new one |
| `app_execution` | 768 hours (32 days) | An execution ends within about 48 h: up to 24 h until its workflow starts, then up to 24 h of tries. This also removes one that never closed |

```mermaid
flowchart LR
  subgraph core["nava-core (API)"]
    W["ticket saved"] --> M{"a handler<br/>matches?"}
  end
  M -->|"same transaction"| X["app_execution<br/>+ outbox row"]
  C["clock run<br/>(per tenant)"] --> X
  A["admin: run now"] --> X
  X --> R["relay"] --> T["Temporal<br/>workflow nava.app"]
  T --> K["nava-worker"]
  K -->|"opens the channel"| E["nava-engine<br/>app code"]
  K --> P[("PostgreSQL")]
  K -->|"connections"| O["outside system"]
```

## Consequences

- **ADR-023-A1's gap is closed:** a retry gets the stored body of a `once` answer, up to 64 KiB. Its rule A1-9 now reads "has, or ever had, a `records:*` scope".
- **ADR-025 R3 is settled as bounded, not detected:** D17 stops a loop through an outside system after 20 rounds an hour. No event goes to an app that runs elsewhere.
- **Ticket content is stored a second time** until the execution closes (R1). This is the main trade-off.
- **Capacity is small at first.** With two engines, a tenant gets one. If each execution waits 1 s for an outside system, that is at most about 3,600 an hour, calculated, not measured. More engines raise it.
- **New to operate:** `nava-engine` (owner Technical Architect), a second `nava-worker` deployment for the queue `nava-app-tq`, and one more certificate authority. If all engines are down, executions wait uncounted for up to 24 h; tickets can still be saved.
- **Not in this version:** creating records from an app, sharing apps between tenants, containers, private databases.

### Order of work

| Slice | Content | Waits for |
|---|---|---|
| **0** | SP-1 (what apps add to a ticket save) and SP-2 (the engine on Linux). Both are `Design spike` | A CPU slot from the owner |
| **1** | The first handler runs: apps, versions, D4, the engine, events, `records.*`, the execution list | S91, slice 0 |
| **2** | Connections: S93, S94, stored answers, an admin's test call to a connection | S93, which runs no app code: this ADR. **S94: slice 1** |
| **3** | Schedules, `kv`, run now | Slice 1 |
| **4** | Screens, designed in Stitch first | S92, slice 1 |

`records_ever` ships with whichever release first ships `records:*` scopes. If SP-1 or SP-2 misses, RFC-052 §8 names the fallback: for example a lower limit of handlers per ticket type, a larger container, or restarting it after every execution. None changes the shape of this design.

## Acceptance tests and API scenarios

CI-A1 to CI-A12 are in RFC-052 §10, and the API scenarios per operation in §4. ▲ Changed or added:

| # | Test |
|---|---|
| **CI-A4c**, replaced | (1) A worker loses Temporal, but not the database, while Jira is answering. The next attempt waits, `attempt` doesn't rise, and nothing is sent twice. If the first attempt saves the answer and dies before the end, the next one gets the number. (2) The lease has run out: `outcome_unknown`, nothing sent. An answer that arrives now is still stored |
| **CI-A5**, added | An INSERT that names `created_at` fails with 42501, for `nava_app` and `nava_worker`, on both purged tables |
| **CI-A6**, added | A `kv.set` with `ifVersion` whose attempt then died: the retry gets the first result, not a conflict. The same with 256 KiB of answers already stored |
| **CI-A7**, added | The container disappears twice: `engine_lost`, final |
| **CI-A8**, added | An app whose `records:*` scope was removed: a `version` and a `connection` request can be filed (201), approved and used once. For an app that never had one: 422, nothing to approve |
| **CI-A10**, added | An old attempt that extends or frees "its" slot after a newer one took it changes no row. Two new attempts of one execution at once: one starts |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **R1** | Ticket content is stored a second time, normally until the execution closes. If its workflow dies, it lasts about 26 h from when it was stored, at worst about 74 h from the trigger (stored at 48 h, deletable 25 h later, by an hourly job). Backups keep it as long as they live. ▲ Accepted by its owner and the CTO with these times | Security & Multi-Tenancy Reviewer | First tenant with regulated data |
| **R2** | `kv` can hold personal data that erasing one person won't find. The app guide says: store ids, not text | Security & Multi-Tenancy Reviewer | First erasure request in a tenant with apps |
| **R3** | The second admin approves code that they may not understand | Security & Multi-Tenancy Reviewer | Apps from outside authors |
| **R4** | A harmless changed setting needs a second admin too | Solution Architect | First complaint |
| **R5** | We depend on an engine library that hasn't reached 1.0, and on our own patch and build of it *(ADR-026-E1)* | Technical Architect | A security report, a qjs upgrade, or its authors take the patch |
| **R6** | A busy handler on one ticket can hit the limit of 20 an hour without a loop | Technical Lead | First false `loop_held` |
| **R7** | A late attempt can still send a `repeatable` or `keyed` call that it had already checked, so an older PUT may arrive after a newer one | Solution Architect | First report of an old value coming back |
| **R8** | With two engines, two busy tenants can hold both, and a third waits | Technical Lead | Slots are full for more than a minute |
| **R9** | A crash between writing the call row and saving the answer leaves the result unknown: the call may or may not have arrived. Nothing is sent twice | Solution Architect | An app needs to look up the real outcome |

They are in the [accepted-risks register](../security/accepted-risks.md) as AR-TICK-706-01 to -09.

**Partly measured:** what apps add to a ticket save. SP-1 has a result for saves that start a handler; for those that start none, the line of 1 ms is open *(ADR-026-E2)*. SP-2 measured the kill time, container size and restart time *(ADR-026-E1)*. The limits in RFC-052 §5 are proposals unless marked "measured"; they are in [budgets](../budgets.md) as unverified.

## Rejected options

RFC-052 §6 has all fifteen. The ones that matter most:

| Option | Why |
|---|---|
| App code calls our public API with a token (runner-up) | It needs a network path and a stealable token inside the sandbox. It stays the way for apps that run elsewhere |
| Retry without stored content | "Create an issue, then save its number" would fail after any crash between the two, and that is the most common app |
| One workflow step per request of the app | Ticket content, or many more ids, in Temporal's history |
| Temporal Schedules | Temporal would start workflows itself, past the relay and its tenant check |
| Reuse the child process between executions | About 20 times the throughput, but an escape would see the next tenant's data. Trigger: engines, not waiting, become the bottleneck |
| Second admin for scopes only, not for code | The approval would cover a name, not what the app does |
| An update without a version | It breaks I4: a stale write must be a conflict |
| `outcome_unknown` at once for a call that is still waiting | The app would go on without a number that arrives a second later |

**Dissent:** none.

## Competitive Gate (ADR-008)

**Result:** PASS with accepted risk CP-SF-02
1. **Axis moved:** none measured. Outside X2's defined count, a tenant's own logic goes from "not possible without us" to one publish.
2. **Pain points:** avoids CP-FW-02 (shallow customisation), because a tenant's own code can react to tickets, and CP-SN-03 (upgrades cost rework), because apps use a versioned host API that only grows within version 1 and can't modify our product. Risks repeating CP-SF-02 (governor limits): our limits are required by I1 and I9, published and the same for everyone. They fail two of ADR-008 D11's five points: most aren't measured yet, and a time or memory limit can hit after a side effect. Waiting for an answer doesn't count toward code time. Owner: Solution Architect. Revisit with the results of SP-1 and SP-2, or when a pilot tenant hits a limit.
3. **Measured by:** SP-1, SP-2, CI-A7, CI-A10 (all planned).
4. **Parity:** I1 to I7 and I9 unchanged; I8 clarified for code that we run.
