---
type: rfc
id: RFC-056
title: "A workflow step that calls an app"
status: REVISED (rev 1, after critique round 1)
date: 2026-12-26
issue: TICK-1738
becomes: "ADR-024-A1 (number assumed: no amendment to ADR-024 exists on main or in an open PR; RFC-055 is the highest RFC, in PR #1482)"
would_amend: "ADR-024 D9, D11, D15; ADR-024-E1 E1-1 to E1-4 (who else closes with a run); ADR-026 D2, D7a, D14, D16, D17, D24, its rights table and the lock order of every place that closes an execution; ADR-023-A1 (none of its rules change)"
---

# RFC-056: a workflow step that calls an app

> **Archived.** The decision is [ADR-024-A1](../../../ADR-024-A1-workflow-step-calls-an-app.md), and it wins where the two differ. The reviewers' last points came after this revision and are only there.

**What changes:** an administrator can add a step to a workflow that uses an installed app, for example "Create a Jira issue". The workflow waits for the app and goes on by how it ended: done, failed, no answer in time, or "we can't tell whether it happened".
**Why:** today a workflow can only change our own records. An administrator can't say "after approval, create the Jira issue, then wait two days".
**What you'll see when it's done:** in the workflow builder, "Create a Jira issue" is in the list of steps. After an approval the issue appears in Jira once, its number is on the ticket, and the next step can use that number. If the connection to Jira breaks at the wrong moment, the ticket takes the path that you drew for "unknown", and no second issue is created.

**Codes used below:**
- **ADR-024** = the workflow builder and run view; **E1** = its erratum about stopping AI agents. **ADR-026** = the apps platform, with its proposal **RFC-052**. **ADR-023-A1** = connections. **ADR-012** = AI in workflows; **E5** = its erratum on deadlines. **ADR-001** = the platform's ground rules, **I1 to I9**; **A5** = its amendment on loops. **ADR-019-A3** = actions on a record type. **ADR-021** = saved positions. D*n* with a document's name is that document's decision; **S1 to S12** are decisions here.
- **Tenant** = one customer. **Run** = one execution of a workflow for one record. **Interpreter** = our Temporal workflow that executes it; **Temporal** = our workflow engine. **`NextStep`** = the interpreter's activity that reads the database and says what comes next; its answer is a **directive**. **Position** = the step a run is on, saved in **`workflow_ref`**, one row per run. **Fence** = the check that refuses a late write of the position. **Way out** = the edge by which a run leaves a step. **Guard** = our check that only ids, fixed codes and times enter Temporal's history.
- **App** = a customer's small program, in numbered **versions**; its **manifest** describes it. **Installation** = an app switched on for a tenant, with its own account. **Handler** = one function of an app. **Execution** = one run of a handler, retries included: one row in **`app_execution`**. **Engine** = the separate program that runs app code. **`nava-worker`** = our service that does the work.
- **Connection** = an outside system that an admin set up for an app, with its allowed **operations**. An operation is `repeatable`, `keyed` (the outside system recognises a repeat) or `once` (sent at most once). **Call row** = our note, committed before a `once` call is sent: `started`, `not_sent` or `done`. **`outcome_unknown`** = it was started, and no answer was saved.
- **Outbox** = the table in which a change books follow-up work. **Relay** = the process that hands it to Temporal, as a workflow's start or as a **signal** that wakes a run. **Origin**, **depth** = the change that began a chain of automatic changes, and how long the chain is.
- **Mask** = the fields an account may not see. **`records:*`** = an app's permission to read or write tickets. **Two-person rule** = the tenant setting under which wider access needs a second admin. **`nava_app`**, **`nava_worker`** = the database roles of our API and of our worker. **Stitch** = our screen design tool. **TA-F*n***, **SEC-**, **PG-** = findings of the Technical Architect, the Security & Multi-Tenancy Reviewer and the Postgres & Data Modeling Specialist in round 1. **CI-W*n*** = tests here, **R*n*** = risks here.

> **Invariants source.** The project description is empty, so it defines no invariants and that check is **incomplete**. Checked against ADR-001 I1 to I9 instead (section 6).

## 1. Summary

- **The step calls an app's handler, never a connection directly.** One door, one approval, one account, one log. For "create a Jira issue" without programming, a handler can also be a **form in the manifest** instead of code.
- **It books an execution and waits for it.** Everything ADR-026 decided about retries, `once` calls and stored answers applies unchanged. The interpreter itself never calls anything.
- **A step has at most one execution that did something.** A lost answer leads to its own way out, `on_unknown`, which every such step must draw. **Retry** never repeats a call that may have gone out.
- **The answer isn't kept by the workflow.** The app writes what matters to the record, and later steps read it there.
- **The app counts as a reader of the workflow.** If a choice on the way to the step depends on something the app may not see, nothing is sent.
- **Main trade-off:** a run that failed after the app did something can't be retried by a click. The author has to draw what happens then.

## 2. How it fits together

```mermaid
sequenceDiagram
  participant I as Interpreter (NextStep)
  participant D as PostgreSQL
  participant R as Relay
  participant A as nava-worker (app execution)
  participant X as Outside system
  I->>D: one transaction: position, execution, outbox row
  Note over I: waits for the signal, or until due_at
  R->>A: starts nava.app
  A->>X: call through the connection
  X-->>A: answer
  A->>D: write the number to the record, as the app
  A->>D: one transaction: close the execution, book the signal
  R-->>I: signal, an id only
  I->>D: AppWaitState, read only: closed or due?
  I->>D: NextStep: read how it ended, choose the way out
```

## 3. Decisions

### What the step calls (question 1)

| # | Decision | What it prevents |
|---|---|---|
| **S1 · one step type, `run_app`** | It names an app, a handler, the handler's inputs, a time limit and its ways out. **It never names a connection.** The handler must say in its manifest that workflows may call it: `"on": {"workflow": {"entity": "incident", …}}`. The type must be the workflow's own record type. **Such a handler needs `records:read`,** as subscribing to events does (ADR-026 D6); otherwise the version is refused. So the app has `records_ever`, and its later versions and its connections need the second admin. | A second way to use a customer's key, with its own approval and rules for hidden fields |
| **S2 · a handler without code** | A third `runtime` beside `sandbox` and `container`: **`request`**. It is a form in the manifest: one operation, a template for its values and body, and which parts of the answer go into which record fields. `nava-worker` runs it itself, as the app's account, with the same requests as code would make: read the record, `request.invoke`, `records.update`. A template can put in a record field, a setting or an input, and can join texts. It has no conditions, loops or expressions. So it isn't tenant code under ADR-023 D9, just as our workflow definitions aren't, and it needs no engine. [Its conditions](#conditions-for-a-request-handler) are part of this decision. | Writing JavaScript to create one Jira issue. Waiting for the engine before this step is of any use |
| **S3 · the interpreter gets a fourth port** | `AppCalls`, with three functions: book, read, close. It touches `app_execution` only. The call itself is made by the app execution through the connector port, so ADR-024 D15 (4) stands as written; D15 (3) names four ports instead of three. | Outside calls, keys or answers in the interpreter |

```json
{"key": "create_issue", "runtime": "request", "label": "Create a Jira issue",
 "on": {"workflow": {
   "entity": "incident",
   "inputs": {"issue_type": {"label": "Issue type", "enum": ["Bug", "Task"]}},
   "results": {"created": {"label": "Created"}}}},
 "request": {
   "connection": "jira", "operation": "create_issue",
   "body": {"fields": {
     "summary": {"$join": [{"$field": "/number"}, ": ", {"$field": "/title"}]},
     "issuetype": {"name": {"$input": "issue_type"}},
     "project": {"key": {"$setting": "project"}}}}},
 "save": [{"from": "/key", "to": "jira_key"}]}
```

#### Conditions for a `request` handler

1. **One pass, on parsed JSON.** Values are put into the parsed template and encoded once. The result is never read as a template again, so a ticket titled `{"$setting": "x"}` stays text. No template library.
2. **Names are fixed.** Connection, operation, object keys and `save` targets are literals in the manifest.
3. **Limits** (proposals, not measured): template 16 KiB, 10 levels deep, 200 inserted values, 20 `save` entries. The finished body is capped at 256 KiB, as for every connection.
4. **The answer** is searched for the connection's key **before** it is parsed. `save` takes plain JSON pointers to single values of at most 4 KiB, and the write pipeline checks them. A crash in the parser ends only that execution.
5. **Same door.** Each read, call and write passes ADR-026 D14's checks. It runs only in the app deployment, on `nava-app-tq`.
6. **It takes a lease, though not an engine.** `app_engine_slot` gets a `pool` in its key: `engine` as today, and `form` with **5 rows per tenant**. Claim, 45 s lease, heartbeat and the rule "a retry waits while an earlier attempt's lease is live" are ADR-026's. So a retry during a slow answer waits for that answer, and one tenant's import holds at most 5 places. The 5 is a proposal, not measured.

### Booking, waiting, ways out (question 2)

| # | Decision | What it prevents |
|---|---|---|
| **S4 · book once** | When a walk reaches a `run_app` step, `NextStep` does the following **in the transaction that saves the position**: insert the execution (`trigger_kind = 'workflow'`) and its outbox start row. `UNIQUE (tenant_id, run_id, step_id)` allows one. **It may insert only in a transaction that moves the saved position to this step, and only after the fenced update has changed one row.** If the position is this step already, or the run took over an execution (S9), it uses that row. **If that row is missing, it was purged, and that is final:** the run fails with `app_result_expired` and can't be retried. `NextStep` returns the new directive `app_wait` with the step, the signal id and `due_at`. | Two executions after a crash or a repeated `NextStep`. A second call after a tenant was suspended for longer than the 32 days for which executions are kept |
| **S5 · signals wake, rows decide** (as in ADR-012 D3 and E5-1) | **Every** transaction that closes the execution also books the signal, with a number from `workflow_ref.signal_seq`, if the run is open. On the signal or the timer, the interpreter first calls a **read-only** activity, **`AppWaitState`**. It answers `closed`, `due`, `missing`, or `wait` with `due_at`. Only on the first three does it call `NextStep` from this step, and **that walk always leaves the step** or fails the run. If `NextStep` finds the execution still open and not due, it writes nothing and returns a retryable error. **`due_at`** is the database's time at booking plus the step's `timeout`: 1 minute to 2 days, **24 hours if not set**. Every execution has ended after about 48 h anyway (ADR-026 D12). A lost signal only delays the run until `due_at`. | A run that hangs on a lost message. An answer taken from a message instead of from our own row. Several walks that start at one step, which would break the fence |
| **S6 · four ways out** | See the table below. `NextStep` picks the **first row that applies**. | "It worked" for a call whose answer we never saw |
| **S7 · time is up** | `NextStep` closes the execution as `timed_out` and deletes its stored content, in the transaction that moves the run on. From then on ADR-026 D14 refuses each of its requests. **So no execution outlives its step.** | An app that changes the ticket after the workflow has gone another way |

| First that applies | Way out | If not drawn |
|---|---|---|
| **1.** The depth limit or `loop_held` stopped it (S12) | None: the run fails with `loop_limit` | – |
| **2.** `unanswered` is true: a `once` call of this execution was started, and no answer was saved | **`on_unknown`** | **Publish refuses the step** |
| **3.** The handler ended normally | The edge of the result it returned, otherwise `next` | `next` is required |
| **4.** Time was up | `on_timeout` | The run fails, code `app_timeout` |
| **5.** Anything else: the app's error, a limit, app off, record not readable | `on_failed` | The run fails, with that code |

- **Row 2 is our decision, not the app's.** ADR-026 tells the app `outcome_unknown` and lets it end normally. An app that ignores this would send the workflow down "it worked". So one unanswered `once` call is enough for `on_unknown`, also when time was up. The cost: an app that looked the issue up and found it can't say so (R2).
- **`on_failed` and `on_timeout` don't mean that nothing happened.** An app can create an issue and then fail. The form says: "Some of the app's work may already be done."
- **`app_execution.unanswered`** is a new column. The worker recomputes it from the call rows in each transaction that claims a `once` call or stores its result, with the execution locked `FOR UPDATE`. After closing it doesn't change. **S6, S9 and the run page read only this column.** Call rows are purged after 7 days, and in the reviewer's test "unknown" then became "it worked".
- **An execution that can't start is stored all the same,** already closed, with `acted = false`, its code and its signal: `app_off`, `app_removed`, `handler_changed`, `choice_hidden_from_app`. So every case takes the same path through S5, and S9 finds a row.
- **Results** are keys with labels, declared in the manifest, at most 10. A result without an edge of its own takes `next`, so a new app version may add one.
- **For a `request` handler:** a 2xx answer whose `save` fields were written gives its result. A record that changed meanwhile is read again and retried, as in ADR-026 D13. The issue's number then comes from the stored answer, not from a second call.

#### The fence around this step

ADR-024 proves its fence from "the saved step never equals the start of an older walk again". That needs exactly one walk that starts at a step, or an order that doesn't rest on the clock. Two rules give that:

1. **Waiting makes no walks** (S5). A continue-as-new during the wait carries the step and the signal id, and goes back to `AppWaitState`, never to `NextStep`. It doesn't need to carry `due_at`: `AppWaitState` returns it.
2. **A walk that books its own first step is accepted only if there is no saved position, or the saved step is this one.** ADR-024's third rule (same walk, not older by the clock) doesn't apply to it. This happens when `run_app` is the first step of a workflow, or a retry begins there. Then two walks start at the step, the booking one and the leaving one. `NextStep` tells them apart by the signal id, which only the leaving walk passes.

I ran both on a model of the fence with every order of the clocks and one late attempt at every later point ([script](../spikes/solution-architect/fence_model.py), [output](../spikes/solution-architect/fence_output.txt)):

| Case | Without rule 2 | With rule 2 |
|---|---|---|
| Step reached from another step | 0 of 36 wrong | 0 of 36 |
| `run_app` is the first step, or a retry begins there | **3 of 36 wrong** | 0 of 36 |
| Rev 0: an early wake makes an extra walk | 12 of 240 wrong | 12 of 240, so rule 1 is needed too |

### Stop and retry (question 3)

| # | Decision | What it prevents |
|---|---|---|
| **S8 · whatever closes a run closes its execution** | This extends E1-1 and E1-2 to `app_execution`: stop, the run's own end or failure, and the hourly check. Stop sets `state = 'closed'`, `outcome = 'cancelled'` and deletes the stored content. A request that was already sent can't be called back, and its answer isn't stored. **No new request starts.** One `keyed` or `repeatable` call that had already passed its check can still go out (ADR-026 R7). The app's last write either commits before the stop or doesn't happen, because D14 makes every write hold the execution row `FOR SHARE`, after the record lock. **The run page then says: "A request to {app} may already have been sent."** The stop dialog gains: "A request already sent to another system can't be taken back." | A stopped workflow whose app goes on |
| **S9 · retry never repeats what may have happened** | A new column, `app_execution.acted`, starts as false; a trigger refuses to set it back, for every role. The worker sets it in ADR-026 D14's check, before the first record write, `kv` write, or `keyed` or `repeatable` call other than GET or HEAD. Storing the result `done` sets it too, and closing sets it if `unanswered` is true. A `once` call that never got a connection (`not_sent`) doesn't count. | A second Jira issue by clicking **Retry** |

**What Retry does if the run failed at a `run_app` step.** The retry transaction reads the failed run's execution for that step, which is closed and so can't change:

| It finds | Then |
|---|---|
| No execution, and the saved position is an earlier step | Retry as today. The step books its execution when it is reached |
| Ended normally, or `unanswered`; only our own next walk failed | The new run **takes over** that execution (`workflow_ref.app_execution_id`) and leaves by its way out. Nothing is called |
| Failed or timed out, `acted` is false (app was off, a choice was hidden from it, Jira couldn't be reached) | The new run books a new execution |
| Failed or timed out, `acted` is true | 409 `not_retryable`, reason `app_may_have_acted` |
| The row should exist but is purged | 409 `not_retryable` |

A retry of a retry reads the execution that the last run used, taken over or its own. So the chain never loses sight of one that acted. A run that failed at a **later** step is retried from there and never comes back to the app.

### Which data leaves, and who allows it (question 4)

| # | Decision | What it prevents |
|---|---|---|
| **S10 · the app's own rights are the limit** | The step hands over the record's id and the inputs, **no field values**. The app reads the record as its own account, with its access rules and masks. So a field can go out only if (1) the app has `records:read`, (2) an access rule names the app, and (3) its mask shows the field. With the two-person rule on, a second admin approved (1), (2), the connection and the app version, templates included (ADR-025 D13 to D16, ADR-023-A1 A1-9, ADR-026 D4). If a `request` template names a field hidden from the app, the execution fails with `field_not_readable` before anything is sent. **Publishing a workflow needs no second admin (S10b closes the way around this),** because the author can't choose what goes out: **an input is always a choice from a closed list** (`enum`, or yes/no) in the approved manifest, never free text. The approver sees every value of each list, because a value may name a destination. | An admin who may not see HR cases drawing a step that sends them to a project they can read. That is why ADR-026 D4 covers settings too |
| **S10b · the app is a reader of the path** | Which branch was taken, and so which input is sent, can itself carry a value. When booking, `NextStep` therefore checks **as the app's account** that it can read the record, and that no choice on **any** path from the definition's start to this step is hidden from it. The trigger and the chain of starters count too. It uses ADR-024 D8's function, so the answer depends on the definition and the app's mask, never on which branch was taken. Ways out of another app's step count as hidden if any field of the type is hidden from this app; earlier steps of the same installation don't count. If the check fails: `on_failed`, code `choice_hidden_from_app`, nothing sent. `draft:check` warns with the same function. | An admin who may not see a diagnosis drawing one branch per diagnosis, each sending another letter to their own server |
| **S10a · who sees the result** | For ADR-024 D8, the step is a choice whose fields we can't list, because app code may read anything its account may. So its ways out are treated like those of `update_record` with `on_rejected`: from a reader from whom **any** field of the record type is hidden, we hide **which way out was taken, the failure code, `may_have_sent`, the reason why Retry is refused,** and everything that follows. They see that the step was reached, then "Further steps hidden". The approver of an app is told: "Results are shown to everyone who can read all fields of the ticket." **The app's list of executions follows as well:** one started by a workflow is left out, not counted, and 404, unless the reader also may see that step of that run. This adds to ADR-026 D7a. If the run is already purged, it is left out. | A colleague learning a hidden salary from "Failed" or "Created", on the run page or in the app's list |

### Where the answer is kept (question 5)

| # | Decision | What it prevents |
|---|---|---|
| **S11 · on the record, or nowhere** | What a later step needs, the app writes to a record field: `save`, or `records.update` in code. That is an ordinary change by the app: checked, masked and audited, and it needs `records:write`. The next walk reads the record fresh, so a `condition` can test `/jira_key`. **There are no step outputs and no run variables.** Temporal's history gets the step id, the signal id and `due_at`. The step log gets ids, the way out and a fixed code. The full answer lives only in `app_execution_content`, until the execution closes (ADR-026 D15). | A second store of ticket content with its own masks, purge and export |

### When the app changes (question 6)

A workflow names the app by its key. **Publish resolves it to the installation** and stores that in a new table `workflow_app_use`. An app that was removed and installed again is a new installation, so the workflow must be published again: old workflows don't revive, as old access rules don't (ADR-025 D2). The **app version isn't pinned**. The step uses the one the installation has when it books, and an execution keeps its version until it closes. Pinning would keep code running that an admin has replaced, perhaps because of a leak.

| Event | Published workflow | A run that reaches the step | A run already waiting |
|---|---|---|---|
| App switched off, connector off, connection suspended or without a key | Stays published. The list and `draft:check` warn `app_off` | `on_failed` at once, code `app_off`, nothing sent. Can be retried after it is switched on | Its next request is refused, and it ends as failed (ADR-026 D14) |
| App removed | Stays published, with the warning `app_removed`. A new publish is refused | As above, `app_removed` | As above |
| Upgrade that keeps the handler, its record type and every input value in use | Nothing to do | Uses the new version | Finishes on its old version |
| Upgrade that breaks one of these | **The upgrade is refused:** 409 `workflow_uses_handler`, with the workflows' names. Only current, switched-on definitions count. **Switching a workflow on again runs the same check** | Runs on older definition versions: `on_failed`, `handler_changed` | Finishes on its old version |

**Switching off and removing are never refused.** The dialog lists the workflows that use the app. An emergency stop must not wait for workflow edits.

**Publish and upgrade at the same moment:** publish, and switching on, lock the installation row `FOR SHARE` (several by rising id) and then read its version. The upgrade locks it `FOR NO KEY UPDATE` and reads `workflow_app_use` in a **separate** statement after that. Whichever comes second sees the other.

### The form (question 7)

`run_app` is registered once, like every step type (ADR-024 D13), with its schema, ways out, handler, guard rule and hold rule. `GET /workflow-step-types` returns **one entry for each handler that workflows may call**, of the workflow's record type, from enabled installations: type `run_app`, app and handler filled in, the label from the manifest, a JSON Schema for the inputs, and the labels of the results. The builder's **Add a step** menu shows them in a group per app, with no new layout. Labels are the customer's text: at most 80 characters, shown as plain text only.

New codes in `draft:check`. Errors: `app_unknown`, `app_removed`, `handler_not_callable`, `input_invalid`, `required` (also for a missing `on_unknown`), `too_many_app_steps` (above 10 per workflow, as for AI steps). Warnings: `app_off`, `choice_hidden_from_app`, and `connection_not_ready` for a `request` handler.

### Loops

**S12.** An execution started by a workflow carries the run's **origin**, and is **one deeper** than the run's last cause. The app's writes are one deeper again. So a chain "workflow, app, record, workflow" reaches the depth limit like any other, and a workflow still starts at most once per origin and record (A5).

- **The signal back to the run doesn't become its new cause.** Otherwise a workflow with a few app steps in a row would hit the depth limit of 8 without any loop. It is safe: definitions have no loops, each step books once, and whatever the app changed carries its own, greater depth to everyone else.
- **ADR-026 D17, "once per origin and record", stays a rule for events.** Two steps of one workflow may call the same handler. The bound here is one execution per run and step.
- **D17's 20 an hour counts both kinds together:** executions of one handler on one record, started by events or by workflows. This stops ticket → Jira → ticket loops through a workflow as well. The count is a `UNION ALL` with one arm per kind, the kind written as fixed text, and `LIMIT 21` outside. With `IN (…)` or a parameter, PostgreSQL can't use the partial indexes and reads the whole table (7,570 pages against 8). `loop_held` fails the run with `loop_limit`, and it can't be retried (ADR-024 D9, D14).

## 4. Data and rights

| Object | Change |
|---|---|
| **`app_execution`** | `trigger_kind` gains `workflow`. New, all empty for other kinds: `run_id` (the run's outbox id), `step_id`, `definition_version_id`, `due_at`, `result`. New for all: `acted` and `unanswered`, both `boolean NOT NULL DEFAULT false`; only executions started by workflows use them. The CHECK is below. No foreign key to `workflow_ref`, which is purged at another time. Inputs aren't stored here: they are read from the definition version |
| **Indexes** | Unique `(tenant_id, run_id, step_id) WHERE trigger_kind = 'workflow'`. For S12's count: `(tenant_id, installation_id, handler_key, record_id, origin_id) WHERE trigger_kind = 'workflow'`, beside the existing one for events |
| **`app_engine_slot`** | `pool` (`engine`, `form`) joins the key; 5 `form` rows per tenant |
| **`workflow_ref`** | `app_execution_id`, set only when a retry takes over an execution. No foreign key: with one, purging the run fails. `wait_until` holds `due_at`, so the hourly check leaves waiting runs alone |
| **`workflow_app_use`** (new) | PK `(tenant_id, definition_version_id, step_id)`; `installation_id`, `handler_key`. Foreign keys, both with `tenant_id`, to the installation and the definition version. Written by publish, never changed. Index `(tenant_id, installation_id)`. Ids only. Forced row security; entries in `db/tenant-tables.yaml` and ADR-022's lists |
| **`nava_worker`** | INSERT on `app_execution` as today, with the new columns. UPDATE also on `acted`, `unanswered` and `result` |
| **`nava_app`** | UPDATE `(state, outcome)` on `app_execution`, for the stop only, with the policy below. **This stays its only UPDATE policy on the table,** because PostgreSQL joins policies with OR. It gets **no INSERT on the new columns**. It already may delete the content |

```sql
CHECK (CASE WHEN trigger_kind = 'workflow'
  THEN num_nulls(record_id, origin_id, run_id, step_id, definition_version_id, due_at) = 0
  ELSE num_nonnulls(run_id, step_id, definition_version_id, due_at, result) = 0 END)

CREATE POLICY app_execution_app_stop ON app_execution FOR UPDATE TO nava_app
  USING      (tenant_id = <tenant setting> AND trigger_kind = 'workflow' AND state <> 'closed')
  WITH CHECK (tenant_id = <tenant setting> AND trigger_kind = 'workflow'
              AND state = 'closed' AND outcome = 'cancelled');
```

**Lock order:** the record, if at all; the run's `workflow_ref` row; its agents' rows (E1-4); then `app_execution`. In detail:

- **Every transaction that closes a `workflow` execution** reads `run_id` without a lock (it never changes), locks `workflow_ref` `FOR UPDATE`, then the execution `FOR UPDATE`, and checks the state again. This holds for the normal end, time-up, stop, the hourly check, and each place where ADR-026 closes one: the start of an attempt that finds five used up (D13), the 24 h limits (D12), `engine_lost` (D13a) and a refused request (D14). **For these executions, the start of an attempt therefore locks the run's row first, always.**
- **`NextStep`** locks `workflow_ref` at the start of its transaction, then the execution, evaluates the fence, and books the next execution last. If the fenced update changes no row, everything is rolled back.
- **`NextStep` locks the record even before that, `FOR SHARE`, if the definition has a step that waits for a change of the record.** Today's code takes that lock when a walk ends in such a wait (`internal/workerguard/cause.go`, `recordVersionSQL`). Taken after `workflow_ref`, it would deadlock with a ticket save, which locks the record and then the run. Whether a definition has such a step is known before the walk.
- **The app's writes** lock the record, then the execution `FOR SHARE`. If a `request` handler saves and closes in one transaction, the order is record, run, execution.

**Rollout, in two releases:** release N teaches workers the directive `app_wait`, which the guard admits only with a signal and a `due_at`, and the small result of `AppWaitState`: a word from a closed list and `due_at`. Both activities are held for a suspended tenant. Release N+1 lets tenants publish the step, behind the same check of the workers as for AI steps (E5-4).

**Migration:** the columns don't rewrite the table. The CHECK is added `NOT VALID` and validated afterwards; both indexes are built `CONCURRENTLY`, each in its own migration.

**Suspended tenant:** `NextStep` is held, as for every step. An execution waits up to 24 h (ADR-026 D12). When the tenant returns, the run takes the way out that the row says.

### API scenarios

For all: 401; 403 for the wrong role; another tenant's id gives 404; invalid input writes nothing; a replay with the same `Idempotency-Key` acts once.

| Operation | Scenarios |
|---|---|
| `GET /workflow-step-types` | 200 with one entry per callable handler; none for a switched-off app, another record type or another tenant's app |
| `draft:check`, `draft:publish` | 200 with each code above; 422 for errors on publish. Publish writes `workflow_app_use` in the same transaction |
| `POST /apps/{id}/versions` | 201 with a `request` handler; 422 for a workflow handler without `records:read`, a free-text input, an unknown template key, or `on_unknown` as a result key |
| `PUT /app-installations/{id}` | 409 `workflow_uses_handler`; 200 after the workflow is changed or switched off. Disable: always 200 |
| Switch a workflow on | 409 `handler_changed` if its handler no longer fits |
| `POST /workflow-runs/{id}:stop` | 200 closes run and execution, one audit entry; 409 `run_closed` leaves both |
| `POST /workflow-runs/{id}:retry` | Each row of S9's table |
| `GET /workflow-runs/{id}` | 200 with app, handler, state, way out, code, and `may_have_sent`; hidden as in S10a |
| `GET /app-installations/{id}/executions`, `…/{execution_id}` | Hidden, not counted, or 404 as in S10a |

## 5. Options considered

| Option | Why it lost |
|---|---|
| **The step names a connection's operation, and the workflow holds the field mapping** (runner-up) | Shortest path for the author. But the mapping decides what leaves, so each publish of such a workflow would need ADR-026 D4's second admin. And a connection belongs to one app: whose account would the step use? S2 gives the same result, approved once and usable in many workflows |
| Both a handler step and an operation step | Two sets of rules for retry, stop, masks and approval, for one need |
| Only handlers with code | Works, but "create a Jira issue" would need JavaScript, against "configuration over code", and would wait for the engine |
| The interpreter calls the app as an activity or a child workflow | An activity would hold a worker for up to 24 h of retries. A child would be started without the relay, which I6 forbids for anything not covered by ADR-012 |
| Free-text inputs | The author could redirect approved data. Trigger: a real need. Then: publishing with such a step needs a second admin |
| Step outputs as run variables | S11. Trigger: a workflow needs an answer that doesn't belong on any record |
| A second admin for each publish of a workflow with an app step (Security's alternative to S10b) | Also safe, but every later edit of a branch would wait for a second person |
| Carry `due_at` through a continue-as-new (Technical Architect) | The carried references hold ids only. `AppWaitState` returns it anyway |
| Retry with a warning, "the app may have acted" | It asks a person to decide what we can't show them, and a wrong click makes a second issue. On `on_unknown` the author can assign a person first |
| `on_unknown` optional | The author would learn of it when it happens, and by then the run can't be retried |
| Pin the app version in the workflow | Keeps replaced code running, and an old approval alive |
| Refuse to disable an app that a workflow uses | Delays an emergency stop |

## 6. Invariants

| Invariant | Check |
|---|---|
| **I1 to I3** | Tenant from the run's verified header; all rows under forced row security. One new right for `nava_app`, held to closing a workflow's open execution as cancelled. No new role, nothing across tenants |
| **I4, I5** | The app's writes use the write pipeline as its own account, with a version. S10a for readers |
| **I6** | The relay starts the execution and delivers the signal; no new Temporal right. Only ids and `due_at` in history |
| **I7** | S4, S5, S6, S9. **Limits,** as before: an operation wrongly declared `keyed` or `repeatable` can act twice (ADR-023-A1 C2) |
| **I8** | Code runs only in the engine. S2's form isn't code |
| **I9** | S12 |

## 7. Evidence, and what isn't verified

| Point | Evidence |
|---|---|
| The fence around this step | My model, above. The Technical Architect showed the fault of rev 0 with ADR-024's own function |
| Policy, unique key, no foreign keys, both purge faults, publish beside upgrade, the count | The Postgres specialist on PostgreSQL 16.10, cut-down tables: scripts and output on TICK-1738. Function and page counts, not speed |
| Cost for ticket saves with event handlers | About one byte per row, measured before `unanswered` was added, and no entries in the new indexes. **Time per save is left to ADR-026's SP-1** |
| **Not run** | `unanswered`; the "only when the position moves" rule; the lock order (CI-W4); the `form` pool; S10b on a real definition |

## 8. Risks

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **R1** | A run that failed after the app did something can't be retried. The author must draw `on_failed`, or an admin finishes by hand | Solution Architect | Second complaint |
| **R2** | An app that looked up the real outcome still ends in `on_unknown` | Solution Architect | An app does such a lookup. Then: a host request that settles one `callKey` |
| **R3** | Many agents may not see what follows an app step, because one hidden field of the type hides it. This widens ADR-024 R10 | UX Design Lead | Tenants report missing results |
| **R4** | **In two steps, a hidden value can still leave:** one workflow copies it into a field that the app may see, a second one sends that field. It needs an app that a second admin approved for these records (if the two-person rule is on), and leaves an audited change on the ticket. Accepted by its owner; it extends `AR-TICK-1563-02` | Security & Multi-Tenancy Reviewer | A tenant asks for a warning, or fields get confidentiality levels |
| **R5** | With two engines, a tenant's code handlers do about 3,600 executions an hour at 1 s each (RFC-052, calculated). `request` handlers have 5 places per tenant, and the connection's limit of 60 calls a minute per app gives the same 3,600. A big import can push app steps past a short `timeout` | Technical Lead | `app_timeout` above 1% of app steps |
| **R6** | After a stop or `on_unknown` nobody is told when a late answer does arrive | Solution Architect | An admin asks for it |
| **R7** | A result can say something about another record that the app read, to someone who sees only this one. The app could write the same into the ticket. Accepted by its owner | Security & Multi-Tenancy Reviewer | A tenant treats results as confidential |
| **R8** | An app with a mask can't be used after a branch on a field it may not see, even if the author means no harm. `draft:check` says so before publishing | Solution Architect | Tenants ask for it |

## 9. Acceptance tests

| # | Must show |
|---|---|
| **CI-W1** | Approval, then a `request` handler against a stand-in for Jira: one issue, the number on the ticket, and a following `condition` on that field takes the right edge. The history holds no field value, label or answer |
| **CI-W2** | Killed (a) after the booking commits, (b) after the call and before the answer is saved, (c) after the answer and before `save`, (d) after closing and before the signal: one execution and one issue in all. (b) takes `on_unknown`, the others `next`. A slow answer during a retry: the retry waits and takes `next`. A handler with code that swallows `outcome_unknown` and ends normally also takes `on_unknown` |
| **CI-W3** | Time is up while a `once` call is open: `on_unknown`. Without one: `on_timeout`. After that the app's next request is refused and the record doesn't change |
| **CI-W4** | Stop during a call: run and execution closed, content gone, nothing sent or written afterwards. Stop, closing app, time-up and hourly check at once, **with an attempt that starts and finds five used up, and a ticket save beside a walk that ends in a wait for a change of the record**, many rounds: no deadlock, never one row open and the other closed. **Must fail with the lock order reversed** |
| **CI-W5** | Each row of S9's table. Three retries in a row, where the second run's execution acted: the third is refused. Two retries at once: one starts. **With the purge run as `nava_purge`:** a retry on day 8 of an unknown outcome still takes `on_unknown`; a tenant suspended for 33 days gets `app_result_expired`, and nothing is sent |
| **CI-W6** | An admin hidden from HR cases can't make approved data go elsewhere: a free-text input is refused at publish of the app; a template with a field hidden from the app sends nothing. **An app without `records:read` can't offer a workflow handler. Two records that differ only in a field hidden from the app, with a branch on that field and another input in each branch: nothing is sent for either, and the way out is the same.** A ticket titled `{"$setting": "x"}` arrives as text. For a reader with one masked field, run page and execution list are identical whether the app ended as created or failed |
| **CI-W7** | Each row of the table in "When the app changes", removal and new installation included |
| **CI-W8** | Ticket → Jira → ticket through a workflow stops after 20 executions in an hour, events and workflows counted together; the plan uses both partial indexes. Five app steps in a row don't hit the depth limit. Two workflows that call apps that change each other's record stop by depth |
| **CI-W9** | Tenant A can't name, book, read or cancel tenant B's app, handler or execution. `nava_app` can't reopen an execution, close one as anything but `cancelled`, touch one that an event started, insert one that looks started by a workflow, or write another column. `acted` can't be set back by any role |
| **CI-W10** | The Technical Architect's cases 12 to 17, the model's three cases, a timer that fires before `due_at`, a continue-as-new during the wait, and a signal that arrives before the wait, twice, or never. **Without rule 1 or rule 2 of "The fence around this step", a case must fail** |
| **CI-W11** | A tenant with more than 5 `request` executions doesn't stop another tenant's from starting. A killed worker's place is free again within 45 s |

## 10. Screens to design in Stitch

By the UX Design Lead, after acceptance and before any frontend task:

1. **Builder · Add a step:** app steps in a group per app, and the empty state "No app offers a step for this record type".
2. **Builder · step form:** inputs, time limit, the ways out with their texts, and the warning for an app that is off.
3. **Canvas and outline:** the step with up to four ways out plus results.
4. **Run page:** waiting for the app, each way out, "A request to {app} may already have been sent", Retry refused with its reason, and the same page for a reader who may not see the way out.
5. **Stop dialog:** the added sentence.
6. **Workflow list:** the warning "Uses an app that is off or removed".
7. **App screens (S92):** the workflows that use this app, in the disable, remove and upgrade dialogs; and how an approver sees a `request` handler, with every value of each input list.

## 11. Order of work

| Slice | Content | Waits for |
|---|---|---|
| **1** | The step with `request` handlers: S1 to S12 and the `form` pool, without the engine | S87, S94's call path, ADR-026's tables for apps, versions and executions |
| **2** | Handlers with code | ADR-026 slice 1 |

S94 depends today on the first story that runs a handler. The Technical Lead decides in the plan whether slice 1 may come before the engine.

## 12. For the re-check

| # | Item | Who |
|---|---|---|
| **1** | TA-F1 resolved, **and rule 2 of the fence, which goes beyond your fix**. The lock order, with the added rule for the record lock | Technical Architect |
| **2** | SEC-B1 resolved (S1, S10b). The conditions for `request` handlers and the `form` pool | Security & Multi-Tenancy Reviewer |
| **3** | PG-1 and PG-2 resolved (`unanswered`, S4) | Postgres & Data Modeling Specialist |

Nothing here needs the owner: no tenant-isolation gap found, no vendor, no licence cost.

## Response, round 1

**All four blocking items are accepted.** None is rejected or deferred.

| Item | Change |
|---|---|
| **TA-F1** wait walks break the fence | `AppWaitState`; one walk leaves the step (S5). **Added:** your fix assumes that only one walk starts at the step. If `run_app` is the first step, or a retry begins there, two do, and 3 of 36 orders still went wrong. Rule 2 closes that |
| **SEC-B1** the path carries hidden values | `on.workflow` needs `records:read` (S1). The app is checked as a reader of the path (S10b). R4 reworded. CI-W6 |
| **PG-1** "unknown" becomes "worked" | Column `unanswered`; call rows are never read after closing (S6, S9) |
| **PG-2** a purged execution is booked again | Insert only when the position moves to the step; a missing row is final (S4) |

| Non-blocking | Result |
|---|---|
| TA-F2, F3, F4 | Taken (section 4). **Added to F4:** where a definition waits for a change of the record, the record is locked before the run |
| TA-F1, `due_at` carried through a continue-as-new | Not needed ("The fence around this step") |
| SEC-N1 | Taken: the `form` pool |
| SEC-N2 to SEC-N7, the six conditions for Q3, results about other records | Taken: S10a, section 4, S9, S8, "An execution that can't start", `workflow_app_use`, S2, R7 |
| PG-3 to PG-8, rollout | Taken: S12, "When the app changes", section 4 |

## Competitive Gate (ADR-008), first view

Moves X2 (change cost): using another system in a workflow goes from "not possible" to one step. Not measured. The full gate comes with the amendment.
