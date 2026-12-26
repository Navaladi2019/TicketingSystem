---
type: rfc
id: RFC-056
title: "A workflow step that calls an app"
status: DRAFT (rev 0, for critique round 1)
date: 2026-12-26
issue: TICK-1738
becomes: "ADR-024-A1 (number assumed: no amendment to ADR-024 exists on main or in an open PR; RFC-055 is the highest RFC, in PR #1482)"
would_amend: "ADR-024 D9, D11, D15; ADR-024-E1 E1-1 to E1-4 (who else closes with a run); ADR-026 D2, D7a, D14, D17, D24 and its rights table; ADR-023-A1 (none of its rules change)"
---

# RFC-056: a workflow step that calls an app

> **Archived.** The decision is [ADR-024-A1](../../../../ADR-024-A1-workflow-step-calls-an-app.md), and it wins where the two differ. This is revision 0; the final text is [revision 1](../RFC-056-workflow-step-calls-an-app.md).

**What changes:** an administrator can add a step to a workflow that uses an installed app, for example "Create a Jira issue". The workflow waits for the app and goes on by how it ended: done, failed, no answer in time, or "we can't tell whether it happened".
**Why:** today a workflow can only change our own records. An administrator can't say "after approval, create the Jira issue, then wait two days".
**What you'll see when it's done:** in the workflow builder, "Create a Jira issue" is in the list of steps. After an approval the issue appears in Jira once, its number is on the ticket, and the next step can use that number. If the connection to Jira breaks at the wrong moment, the ticket takes the path that you drew for "unknown", and no second issue is created.

**Codes used below:**
- **ADR-024** = the workflow builder and run view; **E1** = its erratum about stopping AI agents. **ADR-026** = the apps platform, with its proposal **RFC-052**. **ADR-023-A1** = connections. **ADR-012** = AI in workflows; **E5** = its erratum on deadlines. **ADR-001** = the platform's ground rules, **I1 to I9**; **A5** = its amendment on loops. **ADR-019-A3** = actions on a record type. **ADR-021** = saved positions. D*n* with a document's name is that document's decision; **S1 to S12** are decisions here.
- **Tenant** = one customer. **Run** = one execution of a workflow for one record. **Interpreter** = our Temporal workflow that executes it; **Temporal** = our workflow engine. **`NextStep`** = the interpreter's activity that reads the database and says what comes next; its answer is a **directive**. **Position** = the step a run is on, saved in **`workflow_ref`**, one row per run. **Fence** = the check that refuses a late write of the position. **Way out** = the edge by which a run leaves a step. **Guard** = our check that only ids, fixed codes and times enter Temporal's history.
- **App** = a customer's small program, in numbered **versions**; its **manifest** describes it. **Installation** = an app switched on for a tenant, with its own account. **Handler** = one function of an app. **Execution** = one run of a handler, retries included: one row in **`app_execution`**. **Engine** = the separate program that runs app code. **`nava-worker`** = our service that does the work.
- **Connection** = an outside system that an admin set up for an app, with its allowed **operations**. An operation is `repeatable`, `keyed` (the outside system recognises a repeat) or `once` (sent at most once). **Call row** = our note, committed before a `once` call is sent: `started`, `not_sent` or `done`. **`outcome_unknown`** = it was started, and no answer was saved.
- **Outbox** = the table in which a change books follow-up work. **Relay** = the process that hands it to Temporal, as a workflow's start or as a **signal** that wakes a run. **Origin**, **depth** = the change that began a chain of automatic changes, and how long the chain is.
- **Mask** = the fields an account may not see. **`records:*`** = an app's permission to read or write tickets. **Two-person rule** = the tenant setting under which wider access needs a second admin. **`nava_app`**, **`nava_worker`** = the database roles of our API and of our worker. **Stitch** = our screen design tool. **CI-W*n*** = tests here, **R*n*** = risks here.

> **Invariants source.** The project description is empty, so it defines no invariants and that check is **incomplete**. Checked against ADR-001 I1 to I9 instead (section 6).

## 1. Summary

- **The step calls an app's handler, never a connection directly.** One door, one approval, one account, one log. For "create a Jira issue" without programming, a handler can also be a **form in the manifest** instead of code.
- **It books an execution and waits for it.** Everything ADR-026 decided about retries, `once` calls and stored answers applies unchanged. The interpreter itself never calls anything.
- **A step has at most one execution that did something.** A lost answer leads to its own way out, `on_unknown`, which every such step must draw. **Retry** never repeats a call that may have gone out.
- **The answer isn't kept by the workflow.** The app writes what matters to the record, and later steps read it there.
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
  I->>D: read how it ended, choose the way out
```

## 3. Decisions

### What the step calls (question 1)

| # | Decision | What it prevents |
|---|---|---|
| **S1 · one step type, `run_app`** | It names an app, a handler, the handler's inputs, a time limit and its ways out. **It never names a connection.** The handler must say in its manifest that workflows may call it: `"on": {"workflow": {"entity": "incident", …}}`. The type must be the workflow's own record type. | A second way to use a customer's key, with its own approval and rules for hidden fields |
| **S2 · a handler without code** | A third `runtime` beside `sandbox` and `container`: **`request`**. It is a form in the manifest: one operation, a template for its values and body, and which parts of the answer go into which record fields. `nava-worker` runs it itself, as the app's account, with the same requests as code would make: read the record, `request.invoke`, `records.update`. A template can put in a record field, a setting or an input, and can join texts. It has no conditions, loops or expressions. So it isn't tenant code under ADR-023 D9, just as our workflow definitions aren't, and it needs no engine and takes no engine slot. | Writing JavaScript to create one Jira issue. Waiting for the engine before this step is of any use |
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

### Booking, waiting, ways out (question 2)

| # | Decision | What it prevents |
|---|---|---|
| **S4 · book once** | When a walk reaches a `run_app` step, `NextStep` does the following **in the transaction that saves the position**, so the fence and the "run is open" check cover it: insert the execution (`trigger_kind = 'workflow'`) and its outbox start row, or find the one that this run already has for this step. `UNIQUE (tenant_id, run_id, step_id)` decides. It returns the new directive `app_wait` with the step, the signal id and `due_at`. | Two executions after a crash, a repeated `NextStep` or a continue-as-new |
| **S5 · signals wake, rows decide** (as in ADR-012 D3 and E5-1) | The transaction that closes the execution also books the signal, with a number from `workflow_ref.signal_seq`, if the run is open. The interpreter then calls `NextStep` for the same step, which reads the row. **`due_at`** is the database's time at booking plus the step's `timeout`: 1 minute to 2 days, **24 hours if not set**. Every execution has ended after about 48 h anyway (ADR-026 D12). If the signal is lost, `due_at` still ends the wait. If the timer fires early, the run waits again. | A run that hangs on a lost message. An answer taken from a message instead of from our own row |
| **S6 · four ways out** | See the table below. `NextStep` picks the **first row that applies**. | "It worked" for a call whose answer we never saw |
| **S7 · time is up** | `NextStep` locks the execution, closes it as `timed_out` and deletes its stored content, in the transaction that moves the run on. From then on ADR-026 D14 refuses each of its requests. **So no execution outlives its step.** | An app that changes the ticket after the workflow has gone another way |

| First that applies | Way out | If not drawn |
|---|---|---|
| **1.** The depth limit or `loop_held` stopped it (S12) | None: the run fails with `loop_limit` | – |
| **2.** A `once` call of this execution is still `started` | **`on_unknown`** | **Publish refuses the step** |
| **3.** The handler ended normally | The edge of the result it returned, otherwise `next` | `next` is required |
| **4.** Time was up | `on_timeout` | The run fails, code `app_timeout` |
| **5.** Anything else: the app's error, a limit, app off, record not readable | `on_failed` | The run fails, with that code |

- **Row 2 is our decision, not the app's.** ADR-026 tells the app `outcome_unknown` and lets it end normally. An app that ignores this would send the workflow down "it worked". So one unanswered `once` call is enough for `on_unknown`, also when time was up. The cost: an app that looked the issue up and found it can't say so (R2).
- **`on_failed` and `on_timeout` don't mean that nothing happened.** An app can create an issue and then fail. The form says: "Some of the app's work may already be done."
- **Results** are keys with labels, declared in the manifest, at most 10. A result without an edge of its own takes `next`, so a new app version may add one.
- **For a `request` handler:** a 2xx answer whose `save` fields were written gives its result. A record that changed meanwhile is read again and retried, as in ADR-026 D13. The issue's number then comes from the stored answer, not from a second call.

### Stop and retry (question 3)

| # | Decision | What it prevents |
|---|---|---|
| **S8 · whatever closes a run closes its execution** | This extends E1-1 and E1-2 to `app_execution`: stop, the run's own end or failure, and the hourly check. Stop sets `state = 'closed'`, `outcome = 'cancelled'` and deletes the stored content. A request that was already sent can't be called back. Its answer isn't stored, and nothing more is sent. The app's last write either commits before the stop or doesn't happen, because D14 makes every write hold the execution row `FOR SHARE`. **The run page then says: "A request to {app} may already have been sent."** The stop dialog gains: "A request already sent to another system can't be taken back." | A stopped workflow whose app goes on |
| **S9 · retry never repeats what may have happened** | A new column, `app_execution.acted`, starts as false and never goes back. The worker sets it in ADR-026 D14's check, before the first record write, `kv` write, or `keyed` or `repeatable` call other than GET or HEAD. At close it is also set if any call row is `started` or `done`. A `once` call that never got a connection (`not_sent`) doesn't count. | A second Jira issue by clicking **Retry** |

**What Retry does if the run failed at a `run_app` step.** The retry transaction reads the failed run's execution for that step, which is closed and so can't change:

| It finds | Then |
|---|---|
| No execution, and the saved position is an earlier step | Retry as today. The step books its execution when it is reached |
| Ended normally, or unknown; only our own next walk failed | The new run **takes over** that execution (`workflow_ref.app_execution_id`) and leaves by its way out. Nothing is called |
| Failed or timed out, `acted` is false (app was off, Jira couldn't be reached) | The new run books a new execution |
| Failed or timed out, `acted` is true | 409 `not_retryable`, reason `app_may_have_acted` |
| The row should exist but is purged | 409 `not_retryable` |

A retry of a retry reads the execution that the last run used, taken over or its own. So the chain never loses sight of one that acted. A run that failed at a **later** step is retried from there and never comes back to the app.

### Which data leaves, and who allows it (question 4)

| # | Decision | What it prevents |
|---|---|---|
| **S10 · the app's own rights are the limit** | The step hands over the record's id and the inputs, **no field values**. The app reads the record as its own account, with its access rules and masks. So a field can go out only if (1) the app has `records:read`, (2) an access rule names the app, and (3) its mask shows the field. With the two-person rule on, a second admin approved (1), (2), the connection and the app version, templates included (ADR-025 D13 to D16, ADR-023-A1 A1-9, ADR-026 D4). If a `request` template names a field hidden from the app, the execution fails with `field_not_readable` before anything is sent. **Publishing a workflow needs no second admin,** because the author can't choose what goes out: **an input is always a choice from a closed list** (`enum`, or yes/no) in the approved manifest, never free text. | An admin who may not see HR cases drawing a step that sends them to a project they can read. That is why ADR-026 D4 covers settings too |
| **S10a · who sees the result** | For ADR-024 D8, the step is a choice whose fields we can't list, because app code may read anything its account may. So its ways out are treated like those of `update_record` with `on_rejected`: what follows is hidden from a reader from whom **any** field of the record type is hidden. **The app's list of executions follows as well:** one started by a workflow is left out, not counted, and 404, unless the reader also may see that step of that run. This adds to ADR-026 D7a. If the run is already purged, it is left out. | A colleague learning a hidden salary from "Failed" or "Created", on the run page or in the app's list |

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
| Upgrade that breaks one of these | **The upgrade is refused:** 409 `workflow_uses_handler`, with the workflows' names. Only current, switched-on definitions count | Runs on older definition versions: `on_failed`, `handler_changed` | Finishes on its old version |

**Switching off and removing are never refused.** The dialog lists the workflows that use the app. An emergency stop must not wait for workflow edits.

### The form (question 7)

`run_app` is registered once, like every step type (ADR-024 D13), with its schema, ways out, handler, guard rule and hold rule. `GET /workflow-step-types` returns **one entry for each handler that workflows may call**, of the workflow's record type, from enabled installations: type `run_app`, app and handler filled in, the label from the manifest, a JSON Schema for the inputs, and the labels of the results. The builder's **Add a step** menu shows them in a group per app, with no new layout. Labels are the customer's text: at most 80 characters, shown as plain text only.

New codes in `draft:check`. Errors: `app_unknown`, `app_removed`, `handler_not_callable`, `input_invalid`, `required` (also for a missing `on_unknown`), `too_many_app_steps` (above 10 per workflow, as for AI steps). Warnings: `app_off`, and `connection_not_ready` for a `request` handler.

### Loops

**S12.** An execution started by a workflow carries the run's **origin**, and is **one deeper** than the run's last cause. The app's writes are one deeper again. So a chain "workflow, app, record, workflow" reaches the depth limit like any other, and a workflow still starts at most once per origin and record (A5).

- **The signal back to the run doesn't become its new cause.** Otherwise a workflow with a few app steps in a row would hit the depth limit of 8 without any loop. It is safe: definitions have no loops, each step books once, and whatever the app changed carries its own, greater depth to everyone else.
- **ADR-026 D17, "once per origin and record", stays a rule for events.** Two steps of one workflow may call the same handler. The bound here is one execution per run and step.
- **D17's 20 an hour counts both kinds together:** executions of one handler on one record, started by events or by workflows. This stops ticket → Jira → ticket loops through a workflow as well. `loop_held` fails the run with `loop_limit`, and it can't be retried (ADR-024 D9, D14).

## 4. Data and rights

| Object | Change |
|---|---|
| **`app_execution`** | `trigger_kind` gains `workflow`. New, all empty for other kinds: `run_id` (the run's outbox id), `step_id`, `definition_version_id`, `due_at`, `result`. New for all: `acted boolean NOT NULL DEFAULT false`. CHECK: `workflow` has a record, an origin and the first four. No foreign key to `workflow_ref`, which is purged at another time. Inputs aren't stored here: they are read from the definition version |
| **Indexes** | Unique `(tenant_id, run_id, step_id) WHERE trigger_kind = 'workflow'`. For S12's count: `(tenant_id, installation_id, handler_key, record_id, origin_id) WHERE trigger_kind = 'workflow'`, beside the existing one for events |
| **`workflow_ref`** | `app_execution_id`, set only when a retry takes over an execution. `wait_until` holds `due_at`, so the hourly check leaves waiting runs alone |
| **`workflow_app_use`** (new) | PK `(tenant_id, definition_version_id, step_id)`; `installation_id`, `handler_key`. Written by publish, never changed. Index `(tenant_id, installation_id)`. Ids only. Forced row security; entries in `db/tenant-tables.yaml` and ADR-022's lists |
| **`nava_worker`** | INSERT on `app_execution` as today, with the new columns. UPDATE also on `acted` and `result` |
| **`nava_app`** | UPDATE `(state, outcome)` on `app_execution`, for the stop only, with the policy below. It already may delete the content |

```sql
CREATE POLICY app_execution_app_stop ON app_execution FOR UPDATE TO nava_app
  USING      (tenant_id = <tenant setting> AND trigger_kind = 'workflow' AND state <> 'closed')
  WITH CHECK (tenant_id = <tenant setting> AND trigger_kind = 'workflow'
              AND state = 'closed' AND outcome = 'cancelled');
```

**Lock order:** the record, if at all; the run's `workflow_ref` row; its agents' rows (E1-4); then `app_execution`. **This binds the app's own closing transaction too:** it needs the run's row for the signal number, so it locks that row **before** the execution. It knows the run from `run_id`, which never changes. In the other order, a stop and a closing app would deadlock.

**Rollout, in two releases:** release N teaches workers the directive `app_wait`, which the guard admits only with a signal and a `due_at`. Release N+1 lets tenants publish the step, behind the same check of the workers as for AI steps (E5-4).

**Suspended tenant:** `NextStep` is held, as for every step. An execution waits up to 24 h (ADR-026 D12). When the tenant returns, the run takes the way out that the row says.

### API scenarios

For all: 401; 403 for the wrong role; another tenant's id gives 404; invalid input writes nothing; a replay with the same `Idempotency-Key` acts once.

| Operation | Scenarios |
|---|---|
| `GET /workflow-step-types` | 200 with one entry per callable handler; none for a switched-off app, another record type or another tenant's app |
| `draft:check`, `draft:publish` | 200 with each code above; 422 for errors on publish. Publish writes `workflow_app_use` in the same transaction |
| `POST /apps/{id}/versions` | 201 with a `request` handler; 422 for a free-text input, an unknown template key, or `on_unknown` as a result key |
| `PUT /app-installations/{id}` | 409 `workflow_uses_handler`; 200 after the workflow is changed or switched off. Disable: always 200 |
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
| **I7** | S4, S6, S9. **Limits,** as before: an operation wrongly declared `keyed` or `repeatable` can act twice (ADR-023-A1 C2) |
| **I8** | Code runs only in the engine. S2's form isn't code |
| **I9** | S12 |

## 7. Not verified

Nothing here was run. What I'd like the reviewers to attack or test:

1. **The fence when a walk starts and ends at the same step** (an early wake). ADR-024 argues from "definitions have no loops". Here a late attempt of such a walk can pass the second rule after a newer one. My reading: it can only write the same position again, because it leaves the step only if the execution was closed, and that is final. It could still set `walk_scheduled_at` back. `verify-by-spike`, on the eleven cases of ADR-024.
2. **The lock order** in section 4, with stop, close, time-up and the hourly check at once.
3. **One transaction in `NextStep`** for reading the execution, walking, saving the position and booking the next one. Today the walk's reads and the write are separate.
4. **The hourly count over two partial indexes** (S12), and what the new columns add to a ticket save with event handlers. ADR-026's SP-1 hasn't run yet, so it can include the columns. No extra CPU slot.

## 8. Risks

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **R1** | A run that failed after the app did something can't be retried. The author must draw `on_failed`, or an admin finishes by hand | Solution Architect | Second complaint |
| **R2** | An app that looked up the real outcome still ends in `on_unknown` | Solution Architect | An app does such a lookup. Then: a host request that settles one `callKey` |
| **R3** | Many agents may not see what follows an app step, because one hidden field of the type hides it. This widens ADR-024 R10 | UX Design Lead | Tenants report missing results |
| **R4** | An author can use a condition on a hidden field to decide whether the app runs, and see the effect in the outside system. Same class as `AR-TICK-1563` on authors copying hidden values | Security & Multi-Tenancy Reviewer | A tenant treats workflow authors as untrusted |
| **R5** | With two engines, a tenant's code handlers do about 3,600 executions an hour at 1 s each (RFC-052, calculated). A big import can push app steps past a short `timeout`. `request` handlers are bound only by the connection's limits | Technical Lead | `app_timeout` above 1% of app steps |
| **R6** | After a stop or `on_unknown` nobody is told when a late answer does arrive | Solution Architect | An admin asks for it |

## 9. Acceptance tests

| # | Must show |
|---|---|
| **CI-W1** | Approval, then a `request` handler against a stand-in for Jira: one issue, the number on the ticket, and a following `condition` on that field takes the right edge. The history holds no field value, label or answer |
| **CI-W2** | Killed (a) after the booking commits, (b) after the call and before the answer is saved, (c) after the answer and before `save`, (d) after closing and before the signal: one execution and one issue in all. (b) takes `on_unknown`, the others `next`. A handler with code that swallows `outcome_unknown` and ends normally also takes `on_unknown` |
| **CI-W3** | Time is up while a `once` call is open: `on_unknown`. Without one: `on_timeout`. After that the app's next request is refused and the record doesn't change |
| **CI-W4** | Stop during a call: run and execution closed, content gone, nothing sent or written afterwards. Stop, closing app, time-up and hourly check at once, many rounds: no deadlock, never one row open and the other closed. **Must fail with the lock order reversed** |
| **CI-W5** | Each row of S9's table. Three retries in a row, where the second run's execution acted: the third is refused. Two retries at once: one starts |
| **CI-W6** | An admin hidden from HR cases can't make approved data go elsewhere: a free-text input is refused at publish of the app; a template with a field hidden from the app sends nothing. For a reader with one masked field, run page and execution list are identical whether the app ended as created or failed |
| **CI-W7** | Each row of the table in "When the app changes", removal and new installation included |
| **CI-W8** | Ticket → Jira → ticket through a workflow stops after 20 executions in an hour, events and workflows counted together. Five app steps in a row don't hit the depth limit. Two workflows that call apps that change each other's record stop by depth |
| **CI-W9** | Tenant A can't name, book, read or cancel tenant B's app, handler or execution. `nava_app` can't reopen an execution, close one as anything but `cancelled`, touch one that an event started, or write another column |
| **CI-W10** | Fence cases with a walk that starts and ends at the `run_app` step, and a signal that arrives before the wait, twice, or never |

## 10. Screens to design in Stitch

By the UX Design Lead, after acceptance and before any frontend task:

1. **Builder · Add a step:** app steps in a group per app, and the empty state "No app offers a step for this record type".
2. **Builder · step form:** inputs, time limit, the ways out with their texts, and the warning for an app that is off.
3. **Canvas and outline:** the step with up to four ways out plus results.
4. **Run page:** waiting for the app, each way out, "A request to {app} may already have been sent", and Retry refused with its reason.
5. **Stop dialog:** the added sentence.
6. **Workflow list:** the warning "Uses an app that is off or removed".
7. **App screens (S92):** the workflows that use this app, in the disable, remove and upgrade dialogs; and how an approver sees a `request` handler.

## 11. Order of work

| Slice | Content | Waits for |
|---|---|---|
| **1** | The step with `request` handlers: S1 to S12 without the engine | S87, S94's call path, ADR-026's tables for apps, versions and executions |
| **2** | Handlers with code | ADR-026 slice 1 |

S94 depends today on the first story that runs a handler. The Technical Lead decides in the plan whether slice 1 may come before the engine.

## 12. Questions for the reviewers

| # | Question | Who |
|---|---|---|
| **Q1** | Points 1 to 3 of section 7 | Technical Architect |
| **Q2** | Is it right that publishing such a workflow needs no second admin (S10)? Is S10a enough, given that the app may also read other records? | Security & Multi-Tenancy Reviewer |
| **Q3** | Is a `request` handler outside ADR-023 D9's "tenant code"? It parses a hostile answer of up to 1 MiB in the process that holds keys, which `nava-worker` already does to search it for the key | Security & Multi-Tenancy Reviewer |
| **Q4** | The policy, the two indexes and the missing foreign key in section 4, and point 4 of section 7 | Postgres & Data Modeling Specialist |

Nothing here needs the owner: no tenant-isolation gap known, no vendor, no licence cost.

## Competitive Gate (ADR-008), first view

Moves X2 (change cost): using another system in a workflow goes from "not possible" to one step. Not measured. The full gate comes with the amendment.
