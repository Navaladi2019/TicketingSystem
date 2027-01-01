---
type: rfc
id: RFC-066
title: "Approvals on tickets: a guarded state, a request decided by people, and the last approval moves the ticket"
status: DRAFT (rev 0)
date: 2027-01-01
issue: TICK-1997
amends: "ADR-019-A3 (new part `approvals` in the record type's document); ADR-024 D14 (one more refusal) and D15 (a new port); ADR-010-A6 A6-5 (the transition formula); ADR-012 D11 (one exception, stated in D3); ADR-004 (new audit subject)"
author: Solution Architect
---

# RFC-066: approvals on tickets

> **Invariants are missing.** The project description is empty, so the eight invariants I should check against aren't there, and that check is **incomplete**. I checked against [ADR-001](https://github.com/Navaladi2019/TicketingSystem/blob/main/docs/adr/ADR-001-platform-blueprint.md) I1 to I9 instead (section 9).
>
> **Number.** RFC-065 is used on TICK-1994. I assumed 066 is free; TICK-1998 is being written at the same time and hasn't named one.

**What changes:** an administrator can say that a kind of ticket needs approval before it enters a certain state, and which teams must approve. Nobody and nothing can move the ticket there without it. When the last approver says yes, the ticket moves by itself.
**Why:** companies need approvals for requests, purchases and loans. Today a workflow can only wait for an event called "approve" that nothing ever sends.
**What you'll see when it's done:** you ask for approval on a purchase request. Two people in Finance see it in their list and approve. The ticket becomes "approved", and its history says who decided. If someone changes the amount before that, the approvals given so far no longer count.

**Codes used below:**
- **Gate** = the check that refuses a move into a guarded state. **Request** = one ask for approval of one move. **Stage** = one team and how many of its members must approve. **Opener** = who asked. **Requester** = who raised the ticket.
- **Pipeline** = `internal/records/pipeline`, the one piece of code that saves tickets. **Edge** = an allowed move from one state to another.
- **Actions document** = `nava.actions/v1`, one per record type, with named actions and routing rules ([ADR-019-A3](https://github.com/Navaladi2019/TicketingSystem/blob/main/docs/adr/ADR-019-A3-actions-on-the-record-type.md)).
- **Run** = one execution of a workflow; `workflow_ref` has one row per run. **`NextStep`** = the activity that picks a run's next step. **Signal** = the message that wakes a run.
- **ADR-010** = access rules, and its A6 = who may make a move. **ADR-012** = AI steps and the two-person rule (A1). **ADR-024** = the workflow builder: D9 retry, D14 the way out of a refused change, D15 what a run may reach; A1 = steps that call an app; E3 = a repeated step keeps its first answer. **ADR-022** = removing a tenant. **I1 to I9** = ADR-001's ground rules.
- **D*n*** = a decision here, **CI-*n*** = a test, **R*n*** = a risk, **SP-1** = an open measurement.

## 1. Summary

- **The gate is in the pipeline,** at the point where it checks the edge. Every path saves through it, so every path is held.
- **The last approval makes the move,** in the same transaction. There is no "approved but not moved yet", so nothing can change in between, and nobody has to try again.
- **One rule, one place.** Who approves is set once per guarded state, in the actions document. A workflow step asks for the approval but can't choose easier approvers.
- **An edit voids an open request,** except for fields the administrator lists. This is worked out when someone decides, so it adds nothing to saving.
- **Save cost:** creates get nothing extra. A save that changes the state gets one read. Every other save gets nothing.
- **Main trade-off:** a guarded move changes the state and nothing else. Other fields must be saved first.
- **The choice of gate doesn't wait for a measurement.** One does come before the list is built: SP-1.

## 2. Question 1: where is the gate?

All six callers that write tickets go through `Pipeline.Write`: create, edit, transition, named action, workflow step, and the job that fills in new default values. Creates always start in the type's initial state (`pipeline.go:905`), so they can't enter a guarded one.

| Path | A. In the transition rule | **B. In the pipeline** | C. Database trigger | D. In the workflow |
|---|---|---|---|---|
| Transition command | Held | **Held** | Held | Bypassed |
| Ordinary edit | **Bypassed** | **Held** | Held | Bypassed |
| Workflow | **Bypassed** | **Held** | Held | Held only in that workflow |
| Named action | **Bypassed** | **Held** | Held | Bypassed |
| AI or app, later | Bypassed | **Held** | Held | Bypassed |
| Added to a create | 0 | **0** | 0 | 0 |
| Added to a save that keeps the state | 0 | **0** | 0 (trigger condition only) | 0 |
| Added to a save that changes the state | 1 read | **1 read, one round trip** | 1 read, no round trip | 0 |
| Who may move is checked first | Yes | **Yes** | After it | n/a |

**B wins.** A is what question 1 warns about. C is as tight, but it puts a second reader of the rule into SQL, and its error arrives after the other checks. D guards one workflow, not the ticket.

**What one read costs.** We have no latency figure for updates. The nearest: one small statement on a create took 1.4 to 1.7 ms (p50, 100 creates a second, `docs/quality/acl-perf-800k.md:105`). The read is a primary-key lookup of the document's current version; the document itself is cached. If even that is too much, it can join the batch of reads that a save already sends first, which makes it 0 extra round trips. That changes no table and no API, so **the choice doesn't depend on a number we lack.**

## 3. Decisions

| # | Decision | What it prevents |
|---|---|---|
| **D1 · the gate** | In `Pipeline.update`, after the checks on the caller's rights and the edge: if the state changes and the new state is guarded, the save is refused with `approval_required` (409), unless it carries proof (D3). This holds for **every** source, `system` and `workflow` included. | A bypass by edit, action, workflow, AI or app. A caller without the right to move learns nothing about approvals. |
| **D2 · the rule** | New part `approvals` of the actions document: per guarded state, 1 to 5 stages in order, each with a team and a number from 1 to 10; `expires_after` (1 hour to 30 days, 7 days if not set); and `ignore_changes`. It guards the **state**, whatever state the ticket comes from. Publish refuses the initial state, and unknown states, teams or fields. | A side door through another state. Two places that disagree. |
| **D3 · the last approval moves the ticket** | One transaction stores the decision, closes the request as `approved` with `applied_version` = the ticket's next version, and calls the pipeline with the request's id. The gate accepts only a request for this ticket, from this state, to this state, with exactly that version. Only this caller may pass an id (a test enforces it). The opener's right to move was checked when they asked; the approver needs no right to edit. The audit entry names the approver. | Using an approval twice. An approval that waits while the ticket changes. |
| **D4 · a decision is a row** | One row per person and request, never changed. A request closes once. One refusal ends it. "Two of three" is a stage with a team of three and the number 2. Stages run in order, and **a person counts once per request**, also if they are in two of its teams. | Counting a signal as a decision. One person passing two stages. |
| **D5 · what voids it** | The request stores a hash of the ticket's fields, except the state, the assigned team and person, and `ignore_changes`. The requester always counts. Each decision compares it with the ticket under the ticket's lock. Different: 409 `request_outdated`, and someone must ask again, from the first stage. So does a changed rule **for that state**; publishing anything else in the document doesn't matter. | Approving 100 and getting 10,000. Passing an old, easier rule. |
| **D6 · who may approve** | All of: a staff account (`kind = 'user'`), signed in through our own application (as [ADR-012-E7](https://github.com/Navaladi2019/TicketingSystem/blob/main/docs/adr/ADR-012-E7-approve-from-our-own-application.md)), in the current stage's team now, able to read the ticket, and neither its requester nor the opener, nor sharing an email address or login with them. No tenant setting relaxes this. Section 5 has the special cases. | Approving your own ticket. An app, an AI or a stolen host-page token approving. |
| **D7 · one open request per ticket** | A unique index enforces it. A request that is expired, outdated or belongs to an ended run counts as dead, and a new one replaces it. | Two requests racing for one ticket. |
| **D8 · the workflow step** | New step `request_approval` with a target state. It uses D2's rule. Ways out: `next` (moved), `on_rejected`, `on_timeout`, and `on_error` (can't be asked, or withdrawn). Publish requires all four. Section 6. | A run that hangs. Approvers chosen in a workflow. |
| **D9 · "Wait for an event"** | Publish accepts only `record_changed`. Versions already published keep running and can be read. This can ship alone, before the rest. | A step that waits for an event nobody sends. |
| **D10 · how approvers find out** | A list in the console, "Waiting for my approval", with a count in the menu, and a card on the ticket. No message is sent. | Waiting for the notification product. |

### The rule, as an administrator writes it

```json
"approvals": {
  "approved": {
    "expires_after": "P7D",
    "ignore_changes": ["internal_reference"],
    "stages": [
      { "name": "Manager", "group": "<team id>", "need": 1 },
      { "name": "Finance", "group": "<team id>", "need": 2 }
    ]
  }
}
```

**Why here and not in the type's state model:** the state model is loaded on every save already, so it would cost no read. But each change would make a new schema version, and ADR-019-A2 turned down its state lists there for that reason. The actions document already checks teams and states and has the publish lock.

### The last approval

```mermaid
sequenceDiagram
  participant B as Approver
  participant C as nava-core
  participant D as PostgreSQL
  participant W as Waiting run
  B->>C: approve
  C->>D: lock the ticket, then the run (if any), then the request
  C->>D: open? in time? unchanged? may this person decide?
  C->>D: store the decision
  alt more approvals needed
    C-->>B: recorded
  else last one
    C->>D: close the request, move the ticket through the pipeline
    C->>D: book the signal
    C-->>B: moved
    D-->>W: signal wakes the run, which reads the request
  end
```

**Lock order:** ticket, `workflow_ref`, request. It is the order that saves and ADR-024-A1 already use. If the pipeline refuses the move, for example because a field became required, everything is rolled back: the approver gets 409 `move_refused`, and the request stays open.

**ADR-012 D11** says approvals never touch the ticket or its version. That was written for AI suggestions. Here only the **last** approval does, because it changes the state. Earlier ones don't, so they cause no edit conflicts.

## 4. Questions 2 to 8, in short

| Question | Answer |
|---|---|
| 2. What is a decision? | A row, decided once (D4). The signal only wakes the run (D8) |
| 3. What voids it? | Any edit except to the state's own move, team, person and listed fields (D5). If the old value is put back, the request counts again, because approvers judged exactly that content |
| 4. Who may approve? | D6 and section 5 |
| 5. What ends it? | Section 6 |
| 6. Repeated requests | Confirmed by reading: an edit or transition refused with 409 is stored for 24 hours, and the same key returns it again. **We don't change that.** Nobody repeats the move after approval, because the approval makes it. Asking for approval is a different route with its own key. The console must use a new key for each new click |
| 7. "Wait for an event" | Limited to what is sent (D9), not connected to approvals. An event name can't say who approved what |
| 8. How do approvers find out? | The console list (D10) |

## 5. Question 4: special cases

| Case | What happens |
|---|---|
| The requester is in the approving team | They can't approve; the others can |
| Too few people could approve | Asking is refused: 409 `not_enough_approvers`, naming the stage. It counts enabled members without the opener and requester. It doesn't count who can read the ticket (R2) |
| An approver is away | Any other member decides. No stand-ins in this version |
| An approver was disabled or left the team | They can't decide any more. Decisions they already made stay |
| An approver can't read the ticket | It isn't in their list, and deciding answers 404, like an unknown request |
| Fields hidden from the approver | They may decide. The page says "Some fields are hidden from you", without names (Q1) |
| A customer outside the company | Can't approve, ask or see requests. The guarded move isn't offered, and trying it answers 403. Staff or a workflow asks for them |
| Nobody decides | Time runs out |

## 6. Question 5: the workflow step, and what ends a request

The step follows `run_app` (ADR-024-A1), so it needs no new waiting mechanism:
- **Asked once.** `NextStep` stores the request in the transaction that saves the run's position. ADR-024-E3 makes a repeat return the same one, so **E3 must ship first or with it.**
- **New port `Approvals`** (amends D15): open, read, close as expired. The run can't decide.
- **New directive `approval_wait`** with the signal's id and `due_at`. Recorded runs never contain it, so they replay unchanged. Temporal's history gets ids and a time only.
- **If the ticket is already in the target state,** the run leaves by `next`. If a person's live request for the same move exists, the run joins it. Any other live request: `on_error`.
- **Asked again after an edit:** anyone who may make the move can do it. The new request keeps the run, and the run keeps waiting, now until the new time limit.

| What happens | Effect on the request |
|---|---|
| Time is up | No decision is accepted after `expires_at`, by the database's clock. A run leaves by `on_timeout`. No job is needed |
| The opener or a tenant admin withdraws it | Closed; a run leaves by `on_error` |
| The run is stopped or fails | A decision locks the run first and finds it closed: 409 `run_ended`. Stop itself doesn't change |
| The run is retried | It is a new run. It asks again if it starts at this step. An approval that already moved the ticket stands |
| The tenant is suspended | Nobody can decide, and the run is held. The time limit keeps running |
| The tenant is removed | Both tables are exported and deleted (section 7) |

**A workflow that writes the guarded state itself** with `update_record` is refused like anyone else. It takes `on_rejected` if the step has one (amends D14). Otherwise the run fails, with the existing code for a refused transition.

## 7. Tables

| | `approval_request` | `approval_decision` |
|---|---|---|
| Columns | `tenant_id`, `id`, `record_id`, `from_state`, `to_state`, `rule` (copy), `content_sha256`, `opened_by` (empty for a workflow), `workflow_ref_id`, `step_id`, `signal_id`, `state`, `current_stage`, `current_group_id`, `created_at`, `expires_at`, `closed_by`, `closed_at`, `applied_version` | `tenant_id`, `request_id`, `principal_id`, `stage`, `decision`, `decided_at` |
| Keys | Primary `(tenant_id, id)`; foreign keys to `records`, `groups` and `principals`, each with `tenant_id`. None to `workflow_ref`, whose rows are deleted after 30 days; a missing run counts as ended | Primary `(tenant_id, request_id, principal_id)`; foreign keys to the request and `principals` |
| Unique | `(tenant_id, record_id) WHERE state = 'pending'` | |
| List index | `(tenant_id, current_group_id, created_at) WHERE state = 'pending'` (SP-1 may change it) | |
| States | `pending`, `approved`, `refused`, `withdrawn`, `expired`, `replaced` | `approve`, `refuse` |
| Protection | Forced row security, one policy per command. A trigger refuses any change to a closed request. `applied_version` is set exactly when `approved` | Forced row security. No update or delete right |
| Rights | `nava_app`: read, insert, update. `nava_worker`: the same, but never to `approved` or `refused` | `nava_app`: read, insert. `nava_worker`: read |
| Audit | New subject `approval_request`; each insert, decision and close needs its entry in the same transaction | Covered by the request's entry |
| Tenant removal (ADR-022, S64) | In `db/tenant-tables.yaml`: export rows, delete rows, `nava_offboard` read and delete policies. Deleted after the decisions, before `records` | The same, deleted first |
| Kept | As long as the ticket | As long as the ticket |

They hold ids, states and a hash, no field values. The hash includes the request's id and is never returned. The pattern comes from `access_change_request`; the table isn't shared, because that one is about admins, whole documents and one approver.

## 8. What changes in what exists

| Component | Change |
|---|---|
| `internal/records/pipeline` | The gate; a command field for the request's id; a small port that reads the rule |
| `internal/entityactions`, `PUT …/actions` | Part `approvals`; the publish report lists workflows that write a guarded state |
| `GET` and `POST …/transitions` | The list marks moves that need approval (new optional member); the command can answer 409 `approval_required` |
| `PATCH` of a record, `…/actions/{key}` | Can answer 409 `approval_required` |
| New routes | Section 10 |
| `internal/workflow` | Step package, directive, guard rule, port; `refusedChange` gains one error |
| `waitsignal`, publish check | Only `record_changed` |
| Console | List, ticket card, "Ask for approval" instead of a guarded move, rule editor, step form. Designed in Stitch first |
| Audit subjects, tenant table list, handbook | New entries |

**Existing tickets:** nothing changes until an administrator publishes a rule. Then it applies to every later move. Tickets already in the guarded state stay there.

**Running workflows:** unaffected until then. Afterwards, a run that writes the guarded state is refused, which is why publish lists those workflows.

**Two releases, and this is a safety matter.** An older service doesn't know the gate and would let the move through, and it can't parse a document with an unknown part. So release 1 teaches every API and worker process to read and enforce `approvals`, while publish refuses it. Release 2 opens publishing, and the step, behind the check of running workers from ADR-012-E5, widened to cover the API processes.

## 9. Invariants (ADR-001)

| # | Result |
|---|---|
| I1, I2, I3 | Hold. Tenant in every key, forced row security, no new database role |
| I4 | Holds. The move goes through the pipeline with the expected version. **To review:** it skips the approver's own write check, with D3's proof in its place |
| I5 | Holds. Reading uses the existing rules. Approving is a new right, given only by D2's rule |
| I6 | Holds. The signal goes through the outbox; the run decides from rows |
| I7 | Holds. One decision per person, one use per approval, asked once per step |
| I8 | Holds. Approvals are configuration. AI can't approve, and can't publish the document |
| I9 | Holds. A person's approval starts a new chain, as any change by a person does |

## 10. API and tests

For every route: another tenant's id is 404 and writes nothing, invalid input writes nothing, and the same `Idempotency-Key` writes once.

| Operation | Scenarios |
|---|---|
| `POST /records/{entity}/{id}/approval-requests` `{to}` | 201; 403 may not make the move; 404 unreadable; 409 `approval_pending`, `not_guarded`, `not_enough_approvers`; 412 and 428 for `If-Match` |
| `GET` of the same | 200 with stages, decisions, and whether it is expired or outdated; 403 customer; 404 |
| `GET /approval-requests?view=to_decide` or `opened_by_me` | 200, only tickets the caller can read |
| `POST /approval-requests/{id}:approve` and `:refuse` | 200 `recorded`, `moved` or `refused`; 403 `approver_is_requester`, `not_an_approver`, or a host application; 404; 409 `request_closed`, `request_expired`, `request_outdated`, `already_decided`, `run_ended`, `move_refused` |
| `POST /approval-requests/{id}:withdraw` | 200; 403 neither opener nor admin; 409 `request_closed` |
| `PATCH` record, `POST …/transitions`, `POST …/actions/{key}` | 409 `approval_required`, nothing written |

| # | Test | It catches |
|---|---|---|
| **CI-1** | Each path in section 2 tries a guarded move without approval and is refused. A test lists every caller of `Pipeline.Write` and fails on a new one | A bypass |
| **CI-2** | Two approvers at once: with 2 needed, one is recorded and one moves; with 1 needed, one moves and one is refused | A double move |
| **CI-3** | An edit and the last approval at once: either the edit is refused as out of date, or the approval is | Approving other content |
| **CI-4** | An approval used a second time, for another ticket, or for another state is refused | Reuse |
| **CI-5** | Every row of section 5 | Self-approval, outsiders |
| **CI-6** | Stop, failure, retry, time-up and suspension during a wait; a lost answer, with E3 | A run that hangs or asks twice |
| **CI-7** | Recorded histories replay unchanged | Broken replay |
| **CI-8** | Statement counts: a create and a save that keeps the state send exactly what they send today; a state change sends one more | Save cost creeping up |
| **CI-9** | Tenant A can't read, decide or open anything of tenant B, as `nava_app` and `nava_worker`; the worker can't approve | Leaks |
| **CI-10** | A release-1 service with a rule inserted straight into the database enforces it | An unsafe rollout |

**Speed limits**

| What | Limit | Today |
|---|---|---|
| Create, 8 clients | 50 ms p95 (unchanged) | 47.2 ms at worst. No statement is added |
| Save that changes the state | One more statement (CI-8). Its p95 is measured before and after in the task that builds the gate | **No baseline exists** |
| "Waiting for my approval" | 150 ms p95, as for other lists | Unknown: SP-1 |

**SP-1 (`Design spike`, before the list is built).** 10,000 open requests in a tenant with 800,000 tickets, a reader with narrow access rules, 8 clients. Pass: 150 ms p95 for a page of 50. A fail changes the index or adds a table, which is why it comes first. It needs a CPU slot from the owner, so I haven't run it. The gate doesn't wait for it.

## 11. Not in this version

Named people as approvers · stand-ins and delegation · reminders, email or chat · approving from email or the customer page · customers as approvers · asking for changes instead of refusing · a reason stored with the decision (use a comment) · stages chosen by a field such as the amount (use two target states) · parallel stages · guarding leaving a state · approving a move together with field edits · changing approvers on an open request.

## 12. Options that lost

| Option | Why |
|---|---|
| Gate in the transition rule, a trigger, or the workflow | Section 2 |
| Approve first, the requester moves later | The ticket can change in between, the approval must be marked as used, and the stored refusal of question 6 becomes a real problem |
| Void the request during each edit | Adds work and a lock to every save, which has no time to spare |
| Void on any new ticket version | Reassigning a ticket would cancel its approvals |
| Approvers defined in the workflow step | A second workflow, or a person, could use easier ones |
| Send an "approve" event to today's waiting step | The signal would be the decision: no record of who, and no rule about who may |
| Extend `access_change_request` | One approver, admins only, and bound to access documents |

## 13. Risks

| # | Risk | Owner | Look again when |
|---|---|---|---|
| R1 | A tenant admin can remove the rule and then move the ticket. It is audited, but needs no second admin (Q2) | Security & Multi-Tenancy Reviewer | A tenant needs separation of duties from its admins |
| R2 | Enough team members exist, but too few can read the ticket. The request then waits until time runs out | Solution Architect | It happens in a pilot |
| R3 | In a workflow's request, whoever caused the run isn't excluded unless they raised the ticket | Security & Multi-Tenancy Reviewer | A tenant reports it |
| R4 | A busy ticket can void its request again and again if `ignore_changes` is too short | UX Design Lead | More than one in five requests is asked again |
| R5 | A waiting run isn't told that its request is outdated; the ticket card shows it | Solution Architect | Notifications are connected |
| R6 | `request_outdated` tells an approver that something changed, perhaps a field hidden from them | Security & Multi-Tenancy Reviewer | A tenant treats that as confidential |

## 14. What I checked, and what I didn't

**Ran** on PostgreSQL 16.10, with simplified tables and the lock order above (script and output attached as `rfc-066-locks.txt`):

| Case | Result |
|---|---|
| 2 needed, two approvers at once, 20 rounds | Always one recorded, one moved, version up by 1 |
| 1 needed, two at once, 20 rounds | Always one moved, one refused |
| Edit against the last approval, 30 rounds | 22 times the edit was refused, 8 times the approval. Never both saved |
| Stop against the approval, 30 rounds | 20 times moved and then stopped, 10 times `run_ended` |
| Second use; same person twice; change of a closed request; second open request | All refused |
| Another tenant reads, decides, opens | Nothing, `not_found`, refused |

**Read in the code** at `347af55b`: all callers of the pipeline, the create rule, and the stored refusal that the impact review had marked as inferred.

**Not verified:** anything in Temporal (`approval_wait` is designed like `app_wait`, which isn't built either), the real pipeline with the gate, the cost of a state change, and SP-1.

## 15. Questions for the reviewers

| # | Question | For | My proposal |
|---|---|---|---|
| Q1 | May someone approve a ticket with fields hidden from them? | Security | Yes, with the notice. Refusing would block approvals wherever one field is hidden |
| Q2 | Should removing or easing a rule need a second admin? | Security | Not in this version (R1) |
| Q3 | Is D3's proof enough to skip the approver's write check? | Security, Technical Architect | Yes: one caller, one version, checked under the ticket's lock |
| Q4 | Is a hash of the ticket's JSON as PostgreSQL returns it stable enough, also across a database upgrade? | Postgres | I think so. A change would void open requests, which is safe |
| Q5 | Is the one-per-ticket index right, or should it be one per target state? | Postgres, Technical Architect | One per ticket |
| Q6 | Can the release check of ADR-012-E5 also cover API processes? | Technical Architect | If not, an operator switch after the upgrade |
