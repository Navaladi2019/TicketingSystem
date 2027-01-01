---
type: rfc
id: RFC-066
title: "Approvals on tickets: a guarded state, a request decided by people, and the last approval moves the ticket"
status: FINAL (rev 5); accepted as ADR-032
date: 2027-01-01
issue: TICK-1997
amends: "ADR-019-A3 (new part `approvals` in the record type's document); ADR-024 D9 (a retry carries the people behind the run), D14 (one more refusal) and D15 (a new port); ADR-019-A1 A1-1 (the "available" switch); ADR-010-A6 A6-5 (the transition formula); ADR-012 D11 (one exception, stated in D3); ADR-004 (new audit subject)"
author: Solution Architect
---

# RFC-066: approvals on tickets

> **Invariants are missing.** The project description is empty, so the eight invariants I should check against aren't there, and that check is **incomplete**. I checked against [ADR-001](https://github.com/Navaladi2019/TicketingSystem/blob/main/docs/adr/ADR-001-platform-blueprint.md) I1 to I9 instead (section 9).
>
> **Final text.** It became [ADR-032](../../ADR-032-approvals-on-tickets.md). The ADR wins where the two differ; this text is binding for the details the ADR leaves out. Earlier versions: [`rev-0`](rev-0/RFC-066-approvals-on-tickets.md), [`rev-1`](rev-1/RFC-066-approvals-on-tickets.md), [`rev-2`](rev-2/RFC-066-approvals-on-tickets.md) (accepted, not merged), [`rev-3`](rev-3/RFC-066-approvals-on-tickets.md) (the workflow builder; withdrawn for [ADR-034](https://github.com/Navaladi2019/TicketingSystem/pull/1684)). Section 17 lists what changed after rev 1, section 19 what changed since rev 2, section 20 what changed after the last check.

**What changes:** an administrator can say that a kind of ticket needs approval before it enters a certain state, and which teams must approve. Nobody and nothing can move the ticket there without it. When the last approver says yes, the ticket moves by itself.
**Why:** companies need approvals for requests, purchases and loans. Today a workflow can only wait for an event called "approve" that nothing ever sends.
**What you'll see when it's done:** you ask for approval on a purchase request. Two people in Finance see it in their list and approve. The ticket becomes "approved", and its history says who decided. If someone changes the amount before that, the approvals given so far no longer count.

**Codes used below:**
- **Gate** = the check that refuses a move into a guarded state. **Request** = one ask for approval of one move. **Stage** = one team and how many of its members must approve. **Opener** = who asked. **Requester** = who raised the ticket.
- **Pipeline** = `internal/records/pipeline`, the one piece of code that saves tickets. **Edge** = an allowed move from one state to another.
- **Actions document** = `nava.actions/v1`, one per record type, with named actions and routing rules ([ADR-019-A3](https://github.com/Navaladi2019/TicketingSystem/blob/main/docs/adr/ADR-019-A3-actions-on-the-record-type.md)).
- **Run** = one execution of a workflow; `workflow_ref` has one row per run. **`NextStep`** = the activity that picks a run's next step. **Signal** = the message that wakes a run. **`workflow_cause`** = one row per start or wake-up of a run.
- **ADR-009** = the job that fills new default values into existing tickets. **ADR-010** = access rules; its A6 = who may make a move. **ADR-012** = AI steps and the two-person rule (A1); its E5 = waits with a stored end. **ADR-024** = the workflow builder: D9 retry, D14 the way out of a refused change, D15 what a run may reach; A1 = steps that call an app; E3 = a repeated step keeps its first answer. **ADR-022** = removing a tenant. **I1 to I9** = ADR-001's ground rules.
- **D*n*** = a decision here, **CI-*n*** = a test, **R*n*** = a risk, **SP-1** = the speed test of the approvals list. **F*n***, **SEC-B*n***, **PG-B*n*** = review findings from the Technical Architect, Security and Postgres, answered in section 16.

## 1. Summary

- **The gate is in the pipeline,** where it checks the edge. Every path saves through it, so every path is held.
- **A database trigger backs it up.** If an old or rolled-back service skips the gate, PostgreSQL refuses the move.
- **The last approval makes the move,** in the same transaction, and changes the state and nothing else.
- **One rule, one place.** Who approves is set once per guarded state, in the actions document. A workflow step asks for the approval but can't choose easier approvers.
- **One rule for who can't approve.** The people behind the ticket, the request and the run are stored with the request. The decision, the check for enough approvers, the list and its count all use that one rule.
- **An edit voids an open request,** except for fields the administrator lists and new default values. This is worked out when someone decides, so it adds nothing to saving.
- **Save cost:** creates and saves that keep the state get no extra statement. A save that changes the state gets one read, plus one lookup inside its own update.
- **Main trade-off:** other fields must be saved before asking, never together with the guarded move.
- **A request can go to one person first:** in turn, or to whoever has the fewest waiting (section 18). Who may approve doesn't change.
- **The gate doesn't wait for a measurement.** SP-1 measured the list, which now examines at most 500 requests at a time (section 10).

## 2. Question 1: where is the gate?

All callers that write tickets go through `Pipeline.Write`: create, edit, transition, named action, workflow step, and the job that fills in new default values. Creates always start in the type's initial state (`pipeline.go:905`), so they can't enter a guarded one.

| Path | A. In the transition rule | **B. In the pipeline** | C. Database trigger | D. In the workflow |
|---|---|---|---|---|
| Transition command | Held | **Held** | Held | Bypassed |
| Ordinary edit | **Bypassed** | **Held** | Held | Bypassed |
| Workflow | **Bypassed** | **Held** | Held | Held only in that workflow |
| Named action | **Bypassed** | **Held** | Held | Bypassed |
| AI or app, later | Bypassed | **Held** | Held | Bypassed |
| An old service that doesn't know approvals | Bypassed | **Bypassed** | Held | Bypassed |
| Added to a create | 0 | **0** | 0 | 0 |
| Added to a save that keeps the state | 0 | **0** | 0 (trigger condition only) | 0 |
| Added to a save that changes the state | 1 read | **1 read, one round trip** | 1 read, no round trip | 0 |
| Who may move is checked first | Yes | **Yes** | After everything else | n/a |

**B, with C behind it.** B gives the right error at the right moment: a caller who may not move the ticket learns nothing about approvals. C alone holds the sixth row. Both read the same small table, `approval_guard`, so there is no second reader of the rule itself.

**What the one read costs.** We have no latency figure for updates. The nearest: one small statement on a create took 1.4 to 1.7 ms (p50, 100 creates a second, `docs/quality/acl-perf-800k.md:105`). (One more small read follows if the type has any approval rule: section 6, "The ticket leaves the state".) I send it **only when the state changes**, not in the batch that precedes every save, because that would add a statement to every update. CI-8 asserts this choice. Moving it later changes no table and no API.

## 3. Decisions

| # | Decision | What it prevents |
|---|---|---|
| **D1 · the gate** | In `Pipeline.update`, after the checks on the caller's rights and the edge: if the state changes and `approval_guard` lists the new state, the save is refused with `approval_required` (409), unless it carries proof (D3). This holds for **every** source, `system` and `workflow` included. | A bypass by edit, action, workflow, AI or app |
| **D2 · the rule** | New part `approvals` of the actions document: per guarded state, 1 to 5 stages in order, each with a team and a number from 1 to 10; `expires_after` (1 hour to 30 days, 7 days if not set); and `ignore_changes`. It guards the **state**, whatever state the ticket comes from. Publish refuses the initial state, and unknown states, teams or fields. A publish that changes `approvals` **in any way** through a host application is refused: 403, nothing written, also for `dry_run`. | A side door through another state. Two places that disagree. A stolen host-page token that removes the rule |
| **D3 · the last approval moves the ticket** | One transaction stores the decision, closes the request as `approved` with `applied_version` = the ticket's next version, and calls the pipeline with the request's id. Details below. | Using an approval twice. An approval that waits while the ticket changes |
| **D4 · a decision is a row** | One row per person and request, never changed. A request closes once. One refusal ends it. "Two of three" is a stage with a team of three and the number 2. Stages run in order, and **a person counts once per request**, also if they are in two of its teams. | Counting a signal as a decision. One person passing two stages |
| **D5 · what voids it** | The request stores a hash of the ticket's fields and their names. Each decision compares it under the ticket's lock. Different: 409 `request_outdated`, and someone must ask again, from the first stage. So does a changed rule **for that state**, except `ask` and `share_after`, which don't decide who may approve. Details below. | Approving 100 and getting 10,000. Passing an old, easier rule |
| **D6 · who may approve** | All of: a staff account (`kind = 'user'`), signed in through our own application (as [ADR-012-E7](https://github.com/Navaladi2019/TicketingSystem/blob/main/docs/adr/ADR-012-E7-approve-from-our-own-application.md)), in the current stage's team now, able to read the ticket, and not one of the **excluded people** or the same person as one of them (section 5). No tenant setting relaxes this. | Approving your own ticket. An app, an AI or a stolen host-page token approving |
| **D7 · one open request per ticket** | A unique index enforces it. A request counts as dead when it is expired, outdated, belongs to an ended run, or its opener can no longer make the move. Asking again replaces a dead one (D12). | Two requests racing for one ticket |
| **D8 · the workflow step** | New step `request_approval` with a target state. It uses D2's rule. Ways out: `next` (moved), `on_rejected`, `on_timeout`, and `on_error` (can't be asked, or withdrawn). Publish requires all four. Section 6. | A run that hangs. Approvers chosen in a workflow |
| **D9 · "Wait for an event"** | Publish accepts only `record_changed`. Versions already published keep running and can be read. This can ship alone, before the rest. | A step that waits for an event nobody sends |
| **D10 · how approvers find out** | A list in the console, "Waiting for my approval", with a count in the menu, and a card on the ticket. No message is sent. | Waiting for the notification product |
| **D11 · the database refuses too** | A trigger on `records` refuses a change into a state listed in `approval_guard`, unless the approved request is there. Ships in release 1. Details below. | An old or rolled-back service letting the move through |
| **D12 · asking again is one sequence** | Replace the old request, keep its people, its run and its signal, and wake the run. Section 6. | A run that waits for a request that no longer exists. Losing an excluded person |
| **D13 to D15** | Withdrawn: [ADR-034](https://github.com/Navaladi2019/TicketingSystem/pull/1684) and rev 3, section 18. | |
| **D16 · who gets asked** | Section 18. | One person with all the approvals |
| **D17 · missing isn't empty** | Section 8. | An unrelated publish that removes every rule |
| **D18 · a changed ticket says so** | Section 8. | Someone acting on an approval that was given for other content |

### D3: what the proof is, and what it replaces

- **The pipeline reads the proof itself,** in this transaction, and doesn't trust its caller: a request for this ticket, `approved`, `from_state` = the stored state, `to_state` = the new one, `applied_version` = expected version + 1, closed in this transaction by this approver.
- **It skips only what a transition by the approver would check about their right to move** (`DecideTransition`). It doesn't skip reading: an approver who can't read the ticket gets 404, before any answer about the request.
- **The data is the state and nothing else.** Anything more is `ErrInvalidCommand`. Such a save **stores no default values** and keeps the ticket's `schema_version`. It checks the ticket as readers see it, with defaults, so it still refuses an invalid one.
- **Only the approvals package may set the field** on the command. A test like `internal/records/arch_test.go` enforces it.
- **The opener is checked again at the last approval,** under the ticket's lock. Security's text, word for word:

  > … a person, enabled, not deleted, **`CanRead` and** `DecideTransition` both say yes, on the ticket's current row with the opener's own shares.

  If not: 409 `opener_cannot_move`, nothing is written, and the request counts as dead. `authz.PrincipalOf` doesn't look at `enabled`, so that is its own check. A request opened by a workflow has no opener to check.

**Why no defaults are lost.** The ADR-009 job finds tickets by the missing field, not by `schema_version` (`internal/schemabackfill/activities.go:210`), and readers see the default either way. So a move that leaves a default out changes nothing for anyone, and the job still fills it in.

### D5: what counts as a change

- **Left out:** the state, the assigned team, the assigned person, and `ignore_changes`. The requester always counts.
- **New default values don't count:** a field that the ticket didn't have when the request was opened **and** that holds the current default is ignored. Anything else that is new, changed or gone voids the request.
- **The hash** is made by PostgreSQL from the stored row, with the expression of `store.PayloadJSON`, never from Go's own encoding. It includes the request's id and is never returned. A format number is stored with it, so a later change is deliberate.
- **Putting a value back** makes the request count again, if it is spelled the same: `100` and `100.0` differ.
- **What the approver saw:** `:approve` requires `If-Match` with the ticket's version: 428 if it is missing, 412 if it is old. The hash covers the time between asking and deciding; `If-Match` covers the time between looking and clicking.

### D11: the trigger

```sql
CREATE TRIGGER records_approval_guard BEFORE UPDATE OF state ON records
  FOR EACH ROW WHEN (OLD.state IS DISTINCT FROM NEW.state)
  EXECUTE FUNCTION records_state_guard();
```

- **One function for two checks.** ADR-034 D5 later replaces this function with one that also checks the arrow. Each refusal has its own SQLSTATE, so the pipeline answers 409 `approval_required` here and ADR-034's codes there. An old process answers 500.
- **The checks run in a fixed order,** so the same save always gets the same error: tenant, closed arrow (403), arrow not checked (retryable), not approved (409). The two in the middle come with ADR-034. **"Retryable" must be answered with a 5xx,** for example 503: the idempotency layer stores every answer below 500 (`internal/platform/idempotency/idempotency.go:626`), so a 409 would be given back for 24 hours to a client that repeats its request with the same key.
- **ADR-034 D5's migration replaces the function and must keep the approval check.** CI-10 runs after both migrations.
- **The version must go up by exactly 1** (`NEW.version = OLD.version + 1`), as ADR-034 D4 asks for its proof too.
- **It first checks the tenant.** It raises an error if `current_setting('app.tenant_id', true)` is missing or isn't `NEW.tenant_id`. Row security returns no rows instead of an error, so without this check a wrong setting would make the guard look empty and let the move through.
- **It then refuses** if `approval_guard` has (tenant, record type, new state) and there is no `approval_request` for this ticket with `state = 'approved'`, this `from_state` and `to_state`, `applied_version = NEW.version` and `closed_at = now()`.
- **The proof is the row, not a session setting.** A setting can be set by any code; the row is written by the decision's code only. This protects against old code, **not against wrong new code**: code that runs as `nava_app` could still write `approved`. CI-4 and the test on who may set the command field cover that. An earlier approval can't be used again, because the ticket's version never repeats.
- **`closed_at` must be written as `now()`,** the transaction's time, not Go's clock and not `clock_timestamp()`. Otherwise every approval is refused.
- **It runs with the caller's rights** (I3 allows no other kind here), so row security applies to both lookups. A role without the right to read the tables gets an error, which also refuses the move. Row security on `approval_guard` uses exactly the condition of the `records` policy.
- **It sets `search_path = pg_catalog, public`** and names its tables with the schema, as the two-person guard does.
- **`approval_guard`** is written in the publish transaction, from the document. A publish by a rolled-back service doesn't touch it. The rows that stay then refuse a move the document would allow, until someone publishes again. It can't be wrong in the other direction, because only code that writes both can publish `approvals`.
- **It also covers the default-filling job,** which runs neither the edge check nor the gate.

### The rule, as an administrator writes it

```json
"approvals": {
  "approved": {
    "expires_after": "P7D",
    "share_after": "PT8H",
    "ignore_changes": ["internal_reference"],
    "stages": [
      { "name": "Manager", "group": "<team id>", "need": 1, "ask": { "by": "least_busy" } },
      { "name": "Finance", "group": "<team id>", "need": 2 }
    ]
  }
}
```

`ask` and `share_after` are optional: section 18.

**Why here and not in the type's state model:** each change there would make a new schema version, and ADR-019-A2 turned down its state lists for that reason. The actions document already checks teams and states and has the publish lock.

### The last approval

```mermaid
sequenceDiagram
  participant B as Approver
  participant C as nava-core
  participant D as PostgreSQL
  participant W as Waiting run
  B->>C: approve, with the ticket version they saw
  C->>D: lock the ticket FOR UPDATE, then the run, then the request
  C->>D: readable? same version? open? in time? unchanged? allowed to decide?
  C->>D: store the decision
  alt more approvals needed
    C-->>B: recorded
  else last one
    C->>D: may the opener still move it?
    C->>D: close the request, move the ticket through the pipeline
    D->>D: the trigger finds the approved request
    C->>D: book the signal
    C-->>B: moved
    D-->>W: signal wakes the run, which reads the request
  end
```

**Lock order, for every writer of `approval_request`: ticket, then run, then request.**

| Who | Lock on the ticket |
|---|---|
| Ask, ask again, approve, refuse, withdraw (`nava-core`) | `FOR UPDATE` from the start, because booking a signal takes that lock anyway (`internal/outbox/outbox.go:182`) |
| A run that opens, replaces or expires a request (`NextStep`) | `FOR UPDATE`, before it locks any run, its own or another's |

If the pipeline refuses the move, for example because a field became required, everything is rolled back: the approver gets 409 `move_refused`, and the request stays open. The answer never names a field that is hidden from the approver.

**ADR-012 D11** says approvals never touch the ticket or its version. That was written for AI suggestions. Here only the **last** approval does, because it changes the state. Earlier ones don't, so they cause no edit conflicts.

## 4. Questions 2 to 8, in short

| Question | Answer |
|---|---|
| 2. What is a decision? | A row, decided once (D4). The signal only wakes the run (D8) |
| 3. What voids it? | Any edit except to the state's own move, team, person, listed fields and new defaults (D5) |
| 4. Who may approve? | D6 and section 5 |
| 5. What ends it? | Section 6 |
| 6. Repeated requests | Confirmed by reading: an edit or transition refused with 409 is stored for 24 hours, and the same key returns it again. **We don't change that.** Nobody repeats the move after approval, because the approval makes it. Asking for approval is a different route with its own key. The console must use a new key for each new click |
| 7. "Wait for an event" | Limited to what is sent (D9), not connected to approvals. An event name can't say who approved what |
| 8. How do approvers find out? | The console list (D10) |

## 5. Question 4: who may not approve

### The excluded people

They are stored with the request when it is opened, in `approval_excluded`, each with a reason:

| Person | Where it comes from |
|---|---|
| The requester | The ticket. Changing it voids the request |
| The ticket's creator | `records.created_by`, which never changes. Empty only if no account created it |
| The opener | Who asked. Must be `kind = 'user'`: an integration account gets 403 `opener_not_a_person` |
| For a workflow's request: everyone behind any start or wake-up of the run | New column `workflow_cause.people` |
| Everyone excluded before, for the same ticket and target state | A new request copies the excluded people from the newest earlier request for the same ticket and target state, **however it ended**, unless it was approved. (D12) |

**Security's text, word for word:**

> For a workflow's request, the people in **every** `workflow_cause` row of the run are excluded, not only the first and the latest. Another run's change, and a retry, copy the people from all rows of that earlier run. If any row is NULL, or the run's start row is gone, the step leaves by `on_error`.
>
> A signal that only reports a result (an approval request that closed or was replaced, an app step, an AI step that no person decided) stores an empty list. If a person accepted or rejected an AI suggestion, that person is stored.

**`workflow_cause.people`** (`uuid[]`) is written with each start and wake-up:

| The run was started or woken by | `people` |
|---|---|
| A person or an integration account | That account |
| Another run's change | Everyone in all rows of that run |
| A retry (ADR-024 D9) | Everyone in all rows of the failed run, plus whoever retried |
| A date, or a signal that only reports a result | Empty list: **nobody** |
| A signal after a person decided an AI suggestion | That person |
| Anything else, or a row written before release 1 | NULL: **not known** |

- **One NULL makes the whole list NULL,** also when it is copied to another run. An empty list adds nobody. In PostgreSQL `'{a}' || NULL` gives `{a}`, so a plain join would hide the gap. The query says it openly: NULL if any row is NULL or the start row is gone, otherwise everyone once. It is part of the existing insert, so CI-8 still holds.
- **What that means for rows from before release 1.** They aren't filled in later. A run with such a row never knows its people. A run that its change starts or wakes, and a retry of it, doesn't either, and so on down the chain. If such a run reaches `request_approval`, it leaves by `on_error`; the ticket doesn't move. A person can then ask for approval on the ticket, or start the workflow again with a change of their own. It ends by itself once those old runs have ended. An API process older than release 1 that is still running, or comes back in a rollback, writes such rows too.
- It is read only by tenant and run, through the index `workflow_cause_ref_newest`.

### When two accounts are the same person

| The excluded account is | Same person if |
|---|---|
| The approver's own account | Always |
| Staff | Same email, or a login in common. Missing email or logins count as the same (today's check, `internal/authz/twoperson.go`) |
| A customer | Same email, or a missing one. Logins aren't compared, because customers have none stored |
| An integration account | Same email, if it has one. Without an email it isn't the same person, but the account itself stays excluded. There are no logins to compare (R3) |

**Emails are compared without case and surrounding spaces,** for every kind of account, as today's check does.

**If an integration account created the ticket or is behind the run, the request shows that to approvers.**

This is **one SQL condition**, used in all five places: the decision, `not_enough_approvers`, the list, its count and the candidates for a pick (section 18). A test runs the same cases through it and through today's Go check for staff. Deleted accounts keep their email and logins (`internal/groupsync/apply.go:505`), so the comparison still works for them.

### Special cases

| Case | What happens |
|---|---|
| The requester is in the approving team | They can't approve; the others can |
| Too few people could approve | Asking is refused: 409 `not_enough_approvers`, naming the stage. It counts enabled staff in the team who pass the condition above, and counts nobody for two stages. It doesn't count who can read the ticket (R2) |
| An approver is away | Any other member decides. No stand-ins in this version |
| Someone joins the team after the request was opened | They may approve. The history shows when they joined |
| An approver was disabled or left the team | They can't decide any more. Decisions they already made stay |
| A stage's team was removed | Asking answers `not_enough_approvers`. The rule page and the publish report show the removed team |
| An approver can't read the ticket | It isn't in their list or count, and deciding answers 404, like an unknown request |
| Fields hidden from the approver | They may decide. The page says "Some fields are hidden from you", without names. The decision stores that fields were hidden. Publish warns if a stage's team can't see a field of the type |
| A customer outside the company | Can't approve, ask or see requests. The guarded move isn't offered, and trying it answers 403. Staff or a workflow asks for them |
| Nobody decides | Time runs out |

**What approvals don't do:** they don't protect a tenant from its own administrators, who can change the rule (R1). The handbook must say so.

## 6. Question 5: the workflow step, and what ends a request

**Asked once.** `NextStep` stores the request in the transaction that saves the run's position. ADR-024-E3 makes a repeat return the same one, so **E3 must ship first or with it.** If the ticket is already in the target state, the run leaves by `next`. If another live request exists, it leaves by `on_error`. (Rev 0 let it join a person's request. I removed that, because someone behind the run might already have approved there.)

**Too late to ask.** A run can start, or reach the step, after the ticket has moved on. So the step has a second required field, `from_state`: the state the ticket must be in when it asks. Publish checks that the type has that move. Under the ticket's lock, `NextStep` compares: another state means no request, and the run leaves by `on_error`. It checks "already in the target state" first.

**New port `Approvals`** (amends D15): open, read, close as expired. The run can't decide.

**Waiting.** `request_approval` returns the directive `approval_wait` {`step`, `signal`, `due_at`}, with `wait_seconds = 0`.
- **The signal id belongs to the (run, step) pair.** It is set when the step first asks, and every replacement request uses it again. The run drops signals with any other id (`interp/workflow.go:321`).
- **`due_at` is the request's `expires_at`.** The timer is `due_at − workflow.Now()`, kept between 1 second and 30 days. After a continue-as-new it is worked out again from `due_at`.
- **The timer only wakes the run; the database decides** (as ADR-012-E5-1). On the signal or the timer, the run calls the read-only activity `ApprovalWaitState`. It looks at the **newest** request of this run and step and answers `closed` with the outcome, `due`, or `wait` with that request's `expires_at`.
- **On `wait`,** the run sets the timer again. **On `closed` or `due`,** it calls `NextStep`, which leaves by the way out that matches the row.
- **Which way out:** approved: `next`. Refused: `on_rejected`. `due` or expired: `on_timeout`. Withdrawn or `moved_away`: `on_error`. **Replaced, and this run has no newer request for the step: `on_error`, even if its time is up as well.** That happens when another run or a person replaced a dead request and the run was no longer waiting, or wasn't told. The row's state is read before the clock.
- **Expiry is one conditional update:** `state = 'pending' AND expires_at <= now()`. If it changes no row, `NextStep` reads the newest request again. So an approval just before the deadline leaves by `next`, and a request just asked again keeps the run waiting.
- **Each approval signal has its own `dedupe_key`:** the request's id and what happened (opened again, approved, refused, withdrawn). Today's key is the run and the ticket's version (`eventsink.SignalDedupeKey`), and asking again, refusing or withdrawing doesn't change the version. With that key a second signal would be dropped without an error.
- **The worker's guard** (`internal/workerguard/results.go`) needs a rule for the result of `ApprovalWaitState`: the outcome and `due_at`. Without it the answer is withheld.
- **Recorded runs** never contain the new kind, so they replay unchanged. Temporal's history gets ids and a time only.

**What has to exist first.** At `fe750b63`, no wait with a stored end is built. The branch of TICK-1354 adds `due_at` and its guard rule for `agent_wait`; `app_wait` is only designed. Approvals add one guard row (`signal` and `due_at` both required), one interpreter branch and the state activity. If they ship before TICK-1354, they build `due_at` too, and the check of running workers from ADR-012-E5-4.

**No shared kind `row_wait`.** I considered one kind for the three waits and decided against it. Each needs its own state activity and its own two releases anyway, so a shared kind saves one row in the guard's table. It would reopen ADR-012-E5 and ADR-024-A1 while `agent_wait` is already being built. The interpreter should share the **code** of the wait instead, and that amends nothing.

### Asking again (D12)

Anyone who may make the move can ask again once the request is dead. One transaction, in this order:

1. **Lock** the ticket `FOR UPDATE`, then the old request's run, then the old request.
2. **Check** the caller: a person, can read the ticket, `If-Match` holds, may make the move. Check that the old request is dead; if it is alive: 409 `approval_pending`.
3. **Close** the old request as `replaced`.
4. **Insert** the new one: first stage, new hash, new `expires_at`, and the same asked people if they can still be asked (section 18). Excluded people = the old ones, plus the new opener (who from then on is checked as in D3, also if a workflow asked first), plus the ticket's creator and its requester now. Too few approvers left: 409, and everything is rolled back.
5. **If the run is open and still at this step,** the new request keeps the run, the step and the signal id, and a signal is booked. The run wakes, reads `wait` and moves its timer. If not, the new request has no run, but keeps the people.

**If the old request belongs to another run,** the new one doesn't take over that run or its signal. The other run gets a signal and leaves by `on_error`.

If the timer fires at the same moment, the ticket's lock decides: either the run expires the old request first and leaves, or it finds the new one and keeps waiting.

### The ticket leaves the state

Otherwise a ticket that comes back, as in a loop "Not approved → Being checked → Waiting", would find its old request still open and couldn't ask for a new one. Or an old approval would count for the new visit.

- **The save that changes the state ends the request** as `moved_away`, in its own transaction, and books the signal. After the ticket's row is updated, and **before** it reads the pending request, it locks the ticket `FOR UPDATE` (the lock that booking the signal takes anyway, `outbox.lockRecordSQL`). Only then does it lock the request's run, then the request. So the ticket's strongest lock always comes before any run lock, as in the event sink.
- **It must be a second read.** The gate's read comes before the lock, so a request opened in between would be missed. The gate's read says whether the type has any approval rule. If not, the second read isn't sent.
- **The last approval** closes its own request as `approved` first, so nothing is left to end.
- **A save by an old process** doesn't end it. While the ticket is elsewhere, the request counts as dead because `from_state` doesn't match. If the ticket comes back before anyone asks again, the request is open again. Its content check still holds. This can only happen during an upgrade or after a rollback.
- **Excluded people are kept.** A new request copies the excluded people from the newest earlier request for the same ticket and target state, **however it ended**, unless it was approved. Otherwise moving a ticket away and back, or letting a request expire, would clear them.

### What ends a request

| What happens | Effect on the request |
|---|---|
| Time is up | No decision is accepted after `expires_at`, by the database's clock. A run closes it and leaves by `on_timeout`. Without a run the row stays `pending` until someone asks again; the list skips it |
| The ticket leaves the state it was asked in | Ended as `moved_away`, for good; a run leaves by `on_error` |
| The opener or a tenant admin withdraws it | Closed; a run leaves by `on_error` |
| The run is stopped or fails | A decision locks the run first and finds it closed: 409 `run_ended`. Stop itself doesn't change. If Temporal ended the run without our code closing its row, the hourly check does it, so the request can look alive for **up to about an hour** |
| The run is retried | It is a new run. It asks again if it starts at this step. An approval that already moved the ticket stands |
| The tenant is suspended | Nobody can decide, and the run is held. The time limit keeps running |
| The tenant is removed | All six tables are exported and deleted (section 7) |

**A workflow that writes the guarded state itself** with `update_record` is refused like anyone else. It takes `on_rejected` if the step has one (amends D14). Otherwise the run fails, with the existing code for a refused transition.

## 7. Tables

| | `approval_request` | `approval_decision` |
|---|---|---|
| Columns | `tenant_id`, `id` (UUIDv7), `record_id`, `from_state`, `to_state`, `rule` (copy), `content_format`, `content_sha256`, `content_fields` (names), `opened_by` (empty for a workflow), `workflow_ref_id`, `step_id`, `signal_id`, `state`, `current_stage`, `current_group_id`, `created_at`, `expires_at`, `share_at` (from when the whole team sees it in the first list; section 18), `closed_by`, `closed_at`, `applied_version` | `tenant_id`, `request_id`, `principal_id`, `stage`, `decision`, `fields_hidden`, `decided_at` |
| Keys | Primary `(tenant_id, id)`; foreign keys to `records`, `groups` and `principals`, each with `tenant_id`. None to `workflow_ref`, whose rows are deleted after 30 days; a missing run counts as ended | Primary `(tenant_id, request_id, principal_id)`; foreign keys to the request and `principals` |
| Indexes | Unique `(tenant_id, record_id) WHERE state = 'pending'`; `(tenant_id, record_id, id DESC)` for a ticket's requests and for deletes; `(tenant_id, current_group_id, expires_at, id) WHERE state = 'pending'` for the list. SP-1 kept it | The primary key |
| States | `pending`, `approved`, `refused`, `withdrawn`, `expired`, `replaced`, `moved_away` | `approve`, `refuse` |
| Protection | Forced row security, one policy per command. **Both roles may insert only `pending`. `nava_worker` may never write `approved` or `refused`.** A trigger refuses any change to a closed request. `applied_version` is set exactly when `approved` | Forced row security. No update or delete right |
| Rights | `nava_app`, `nava_worker`: read, insert, update | `nava_app`: read, insert. `nava_worker`: read |
| Audit | New subject `approval_request`; each insert, decision and close needs its entry in the same transaction. The check on `audit_log` is added `NOT VALID` and validated in a second migration | Covered by the request's entry |
| Kept | As long as the ticket | As long as the ticket |

| | `approval_excluded` | `approval_guard` |
|---|---|---|
| Columns | `tenant_id`, `request_id`, `principal_id`, `reason` | `tenant_id`, `entity_definition_id`, `state` |
| Keys | Primary `(tenant_id, request_id, principal_id)`; foreign keys to the request and `principals`, each with `tenant_id` | Primary: all three; foreign key `(tenant_id, entity_definition_id)` to `entity_definitions` |
| Protection | Forced row security. No update or delete right | Forced row security, with the condition of the `records` policy |
| Rights | `nava_app`, `nava_worker`: read, insert | `nava_app`: read, insert, delete. `nava_worker`: read |
| Kept | As long as the request | As long as the rule |

| | `approval_asked` | `approval_turn` |
|---|---|---|
| Columns | `tenant_id`, `request_id`, `stage`, `principal_id`, `asked_at`, `expires_at` (the request's), `ended_at` (they decided, the stage ended or the request closed). Every way a request ends sets it in the same transaction, also `moved_away`, `replaced` and expired. | `tenant_id`, `entity_definition_id`, `state`, `stage`, `group_id`, `last_principal_id` |
| Keys | Primary `(tenant_id, request_id, stage, principal_id)`; foreign keys to the request and `principals`, each with `tenant_id` | Primary: the first five; foreign keys to `entity_definitions`, `groups` and `principals`, each with `tenant_id` |
| Index | `(tenant_id, principal_id, expires_at, request_id) WHERE ended_at IS NULL`, for the list and for `least_busy` | The primary key |
| Protection | Forced row security | Forced row security |
| Rights | `nava_app`, `nava_worker`: read, insert, update of `ended_at` only | `nava_app`, `nava_worker`: read, insert, update of `last_principal_id` only |
| Audit | The request's entry names who was asked | Exempt: it says nothing that the requests don't |
| Kept | As long as the request | Until the tenant is removed |

Plus one nullable column: `workflow_cause.people uuid[]`.

**Security's text, word for word:**

> `nava_worker` may also read `principals.enabled`, `email` and `federated_links`, for the "same person" condition only. Never `keycloak_user_id`. These values don't go into Temporal, logs or errors.

**Tenant removal (ADR-022, S64):** all six go into `db/tenant-tables.yaml`, with export, delete and `nava_offboard` policies. Order: decisions, excluded and asked people, requests, then `records`, `groups` and `principals`. `approval_guard` and `approval_turn` go before `entity_definitions`, and `approval_turn` also before `groups` and `principals`.

They hold ids, states, field names and a hash, no field values. The pattern comes from `access_change_request`; the table isn't shared, because that one is about admins, whole documents and one approver.

## 8. What changes in what exists

| Component | Change |
|---|---|
| `internal/records/pipeline` | The gate; ending the open request when the ticket leaves its state (section 6); a command field for the request's id; a save with proof stores no defaults, and its audit entry reads the ticket under the schema version it keeps |
| `records` | The trigger (D11). Adding it takes a short lock that blocks writes, with a lock timeout |
| `internal/entityactions`, `PUT …/actions` | Part `approvals`, written to `approval_guard`; refused through a host application if it changes; the report lists workflows that write a guarded state, removed teams, and fields a team can't see. D17, D18 and the warning `editable_after_approval`, all below |
| `PUT /entity-types/{key}/access`, and `:approve` of an access change request | Run the check of `editable_after_approval` and return the warning (D18) |
| `internal/outbox`, `eventsink`, `actionrun`, `datesweep`, retry | Write `workflow_cause.people` |
| `internal/authz` | The one condition for "same person" |
| `db/grants.yaml` | The six tables, and the three columns of `principals` for `nava_worker` (section 7) |
| `GET` and `POST …/transitions` | The list marks moves that need approval (new optional member); the command can answer 409 `approval_required` |
| `PATCH` of a record, `…/actions/{key}` | Can answer 409 `approval_required` |
| New routes | Section 10 |
| `internal/workflow`, `internal/workerguard` | Step package, directive, guard row, `ApprovalWaitState` and its result rule, port; `NextStep` locks the ticket first for this step; `refusedChange` gains one error |
| `waitsignal`, publish check | Only `record_changed` |
| Console | List, ticket card, "Ask for approval" instead of a guarded move. The builder's step shows the rule and doesn't edit it. **No rule editor:** rules are set through the API until ADR-034's drawing exists. Designed in Stitch first |
| Audit subjects, tenant table list, handbook | New entries |

**Existing tickets:** nothing changes until an administrator publishes a rule. Then it applies to every later move. Tickets already in the guarded state stay there. A later schema version can't rename or remove a guarded state or make it the initial one, because publish refuses such changes already (`internal/metadata/classify.go:105`).

**Missing isn't empty (D17).** A process older than release 2 refuses `approvals` as an unknown part. So after a rollback, a client can only publish the document without it, and the rows in `approval_guard` stay. The next publish by a new process, for an unrelated change, would have found no `approvals` in either document and deleted the rows. An outdated client has the same effect. Therefore:
- **`approval_guard` has rows for the type, and the document has no `approvals`:** 422 `approvals_missing`. Removing all rules takes `"approvals": {}`.
- **Through a host application:** 403 if `approvals` differs from the newest document, or if its states differ from the rows in `approval_guard`. This is checked first.
- **The publish report names every state in `approval_guard` that loses its rule.**
- **Until an administrator publishes again,** the rows still refuse the move. Asking answers 409 `rule_missing`, a step leaves by `on_error`, and open requests count as outdated.

**Edits after the approval (D18, R10).** Security's text, word for word:

> **An approval shows when it no longer matches the ticket.** When someone opens the ticket's approvals, the newest approved request is compared with the ticket's current content, using the hash and the rules of D5. If they differ, the answer has `changed_since_approval: true`, and the ticket card says "Changed after approval" beside the approvers' names. This holds in every later state and for every kind of save, also by a workflow. It names no field. It is worked out when read, so no save gets slower.
>
> If publish would warn `editable_after_approval` for a state, approvers see "This ticket can still be changed after approval" before they decide. Publishing access rules runs the same check and returns the same warning.

- **Where:** `changed_since_approval` is on the answer of `GET /records/{entity}/{id}/approval-requests`, and is left out if no request of the ticket was ever approved. The warning for approvers is `editable_after_approval: true` on the open request in the same answer.
- **A false alarm is possible:** if the fill job adds a default value after the approval, and the default is changed after that, the ticket shows as changed. D5 ignores a new field only while it holds the current default.

**When publish warns.** For each guarded state, publish warns `editable_after_approval` if some write rule may match a ticket in that state and covers a field that counts for D5. It names the rule and up to 10 fields. If it can't tell whether the rule matches, it warns.

**Running workflows:** unaffected until then. Afterwards, a run that writes the guarded state is refused, which is why publish lists those workflows.

### Two releases

| | Ships | Why it is safe |
|---|---|---|
| **Release 1** | The tables, the trigger, the gate, `workflow_cause.people`, `approval_wait` and its state activity. Publish still refuses `approvals` | `approval_guard` is empty, so nothing is refused |
| **Release 2** | Publishing `approvals`, the routes and the list. The step opens behind ADR-012-E5-4's check of running workers | An old worker that meets the step fails that run visibly |
| **An API process older than release 1,** left running or rolled back | | **The trigger refuses the guarded move.** That process doesn't know the error and answers 500. It can't read a document with `approvals`, so named actions of that type fail too. Nothing gets through |

No operator switch and no check of API processes is needed for safety. The migration that removes the trigger refuses to run while `approval_guard` has rows.

## 9. Invariants (ADR-001)

| # | Result |
|---|---|
| I1, I2, I3 | Hold. Tenant in every key, forced row security, no new database role, and the trigger runs with the caller's rights |
| I4 | Holds. The move goes through the pipeline with the expected version. It skips the approver's own right to move, with D3's proof in its place |
| I5 | Holds. Reading uses the existing rules. Approving is a new right, given only by D2's rule |
| I6 | Holds. The signal goes through the outbox; the run decides from rows |
| I7 | Holds. One decision per person, one use per approval, asked once per step |
| I8 | Holds. Approvals are configuration. AI can't approve, and can't publish the document |
| I9 | Holds. A person's approval starts a new chain, as any change by a person does |

## 10. API and tests

For every route: another tenant's id is 404 and writes nothing, invalid input writes nothing, and the same `Idempotency-Key` writes once. **An unreadable ticket answers 404 before anything about its request.**

| Operation | Scenarios |
|---|---|
| `POST /records/{entity}/{id}/approval-requests` `{to}` (also asks again) | 201; 403 may not make the move, or `opener_not_a_person`; 404 unreadable; 409 `approval_pending`, `not_guarded`, `rule_missing`, `not_enough_approvers`; 412 and 428 for `If-Match` |
| `GET` of the same | 200 with stages, decisions, who was asked, whether it is expired, outdated or dead for another reason, `changed_since_approval` and `editable_after_approval`; 403 customer; 404 |
| `GET /approval-requests?view=to_decide`, `my_teams` or `opened_by_me` | 200, only tickets the caller can read. `to_decide`: what they may decide, and were asked or the whole team was. `my_teams`: everything they may decide. A page examines at most 500 requests; it can be short or empty and still have a next page |
| `GET /approval-requests/count` | 200 `{count, more}`, the rules of `to_decide`, from at most 500 requests. `more`: there may be others |
| `POST /approval-requests/{id}:approve` | 200 `recorded` or `moved`; 412 and 428 for `If-Match`; 403 `same_person`, `not_an_approver`, or a host application; 404; 409 `request_closed`, `request_expired`, `request_outdated`, `already_decided`, `run_ended`, `opener_cannot_move`, `move_refused` |
| `POST /approval-requests/{id}:refuse` | 200 `refused`; the same refusals, except 412, 428, `opener_cannot_move` and `move_refused` |
| `POST /approval-requests/{id}:withdraw` | 200; 403 neither opener nor admin; 404; 409 `request_closed` |
| `PUT /entity-types/{key}/actions` | Changing `approvals`: 403 through a host application, 200 by the same administrator through our own. 422 `approvals_missing`; 200 for `{}`. 422 for an unknown `ask.by`, or a `share_after` outside its limits |
| `PUT /entity-types/{key}/access`, `POST /access-change-requests/{id}:approve` | 200, with the warning `editable_after_approval` if it applies |
| `PATCH` record, `POST …/transitions`, `POST …/actions/{key}` | 409 `approval_required`, nothing written |

**What the list shows.** Nearest deadline first. Expired requests and ones the reader has decided are left out. Whether a request is outdated or its run has ended is checked **only for the page shown**, and those rows say "Needs asking again". The count doesn't check that, so it can be slightly too high.

**How it is read (SP-1).** In this order: at most 500 candidates, nearest deadline first; may the reader read the ticket; have they decided; are they the same person as someone excluded. `OFFSET 0` keeps PostgreSQL from changing the order. The next page starts after the last **examined** request. The console shows "18+" if `more` is set.

| # | Test | It catches |
|---|---|---|
| **CI-1** | Each path in section 2 tries a guarded move without approval and is refused. A test lists every caller of `Pipeline.Write` and fails on a new one. Review list: no migration changes `records.state` | A bypass |
| **CI-2** | Two approvers at once: with 2 needed, one is recorded and one moves; with 1 needed, one moves and one is refused | A double move |
| **CI-3** | An edit and the last approval at once: either the edit is refused as out of date, or the approval is | Approving other content |
| **CI-4** | An approval used a second time, for another ticket, another state, or in a later transaction is refused, by the gate and by the trigger. A command with proof and any other field is refused | Reuse |
| **CI-5** | Every row of section 5. Includes: requester set to someone else, an edit that starts the run, asking through an integration, a retry by someone else, asking again after an edit. **Mallory sets the amount, which wakes the run, and Carol's later change wakes it again: Mallory is refused.** An app step right before the approval: the request opens. Two approval steps in one run: the last approver of the first may decide in the second. One NULL row: `on_error`, also for a run started by that run. A customer's ticket approved by staff, and refused for staff with the customer's address | Self-approval, outsiders, tickets nobody can approve |
| **CI-6** | Stop, failure, retry, time-up and suspension during a wait; a lost answer, with E3. Asking again wakes the run and moves its deadline. An approval 1 ms before the end, with the timer firing, leaves by `next`. Continue-as-new keeps `due_at`. Another signal doesn't end the wait. Someone asks again, then an approver refuses at the same ticket version: the run wakes both times | A run that hangs, asks twice or times out although approved |
| **CI-7** | Recorded histories replay unchanged, including one recorded at `347af55b` with `wait_signal` and `apply` | Broken replay |
| **CI-8** | Statement counts: a create and a save that keeps the state send exactly what they send today; a state change sends one more, and two if the type has an approval rule | Save cost creeping up |
| **CI-9** | Tenant A can't read, decide, withdraw, list, count or open anything of tenant B, as `nava_app` and `nava_worker`. Neither role can insert an approved request; the worker can't approve | Leaks, forged approvals |
| **CI-10** | **A service without the gate code is refused by the trigger.** The test sends the update that today's code sends. A tenant setting that doesn't match the ticket is refused too. It runs against the function as it stands after this migration and after ADR-034's | An unsafe rollout or rollback |
| **CI-11** | Opener disabled, removed from the team, deleted, or **no longer able to read the ticket** before the last approval: 409, nothing written, and someone else can ask | A move nobody may make |
| **CI-12** | Ask, ask again, approve, refuse, withdraw and expire, each against a save and against a late step attempt: no deadlock. Also a save that moves the ticket away, against a late attempt of an earlier step of the waiting run: no deadlock. Two runs on one ticket, where one replaces the other's request while that run expires it: no deadlock. | PG-B1, B1, B2 |
| **CI-13** | A new default is published while a request is open, and the ticket is reassigned: the request stays valid. The last approval stores only the state, and the fill job still adds the default later | Voided requests, values nobody saw |
| **CI-14** | Opened at 10,000, changed to 100, the approver loads the page, changed back, approve: 412, no decision | Approving something else than what was on the screen |
| **CI-15** | The list, its count, `not_enough_approvers`, the decision and the candidates for a pick agree for every pair in section 5's table, run as `nava_app` and as `nava_worker` | Four rules that drift apart |
| **CI-16** | Picking. 50 requests at once for 10 equally busy people: 5 each, for `round_robin` and `least_busy`. Never picked: someone excluded, the same person under another account, disabled, away, already decided, or unable to read the ticket (`CanRead`, with that person's own shares). Too few left: the whole team sees it at once. The same key twice: one pick. Asked again, after an edit, a refusal or a withdrawal: the same people, and the turn hasn't moved. A colleague approves before `share_after`: accepted. The asked person leaves the team: not in their list, refused. A second stage picks when it starts. The pick's lock is held for longer than 500 ms: the request is saved with a pick by `least_busy`, and for `round_robin` the turn hasn't moved. As `nava_app` and as `nava_worker` | An unfair share, choosing your approver, a pick that becomes a right |
| **CI-17** | An old process publishes without `approvals`. Then a new one: 422, and the rows are still there; through a host application 403; with `{}` the rows are gone. Published again with one of two states: the report names the one that loses its rule. In between, the move is refused and asking answers `rule_missing` | Rules that vanish |
| **CI-18** | The ticket leaves and comes back: the request is `moved_away`, a new one can be asked, people excluded before still are, also if the earlier request expired or was refused. A request opened while the move is being saved is ended too | A ticket that can't ask again |
| **CI-19** | A run reaches the step after the ticket has moved on: no request, `on_error`. Its request was replaced by another run's and its time is up: `on_error`, not `on_timeout` | One visit's run moving the next visit's ticket |
| **CI-20** | 400 is approved, then set to 10,000 in the guarded state, in the next state, and by a workflow: `changed_since_approval` is true each time. Reassigned, or only a field from `ignore_changes` edited: false. An access rule published later that opens the field: the warning appears. | Acting on an approval of other content |

**Speed limits**

| What | Limit | Today |
|---|---|---|
| Create, 8 clients | 50 ms p95 (unchanged) | 47.2 ms at worst. No statement is added |
| Save that changes the state | One more statement (CI-8). Its p95 is measured before and after in the task that builds the gate, trigger included | **No baseline exists** |
| `:approve`, `:refuse` | 250 ms p95 (my proposal, **unverified**), measured in the task that builds them | Not built |
| "Waiting for my approval", and "My teams" | 150 ms p95, as for other lists | SP-1: at most 39 ms and 24 ms (the second not timed in the worst case) |
| Its count | 50 ms p95 | SP-1: at most 34 ms |
| `least_busy`, team of 50 | 50 ms p95 | SP-1: at most 5 ms. With 500 people 16 ms, no limit set |

**SP-1 (`Design spike`, TICK-2005): passed in the repeat run.** Scripts, plans and every run: [`spikes/sp-1`](../spikes/sp-1/).
- **Data:** 800,000 tickets; 10,000 live requests, 10,000 expired but still `pending`, 1 million closed; 3 excluded people each. Readers in 1, 5 and 20 teams, and one who can read almost nothing. 8 clients, as `nava_app`, row security on.
- **Machine:** InstaBox, 4 vCPUs, 8 GB, PostgreSQL 16.10, nothing else running. Slowest p95 of 3 repeats.
- **The first design failed:** list 267 to 384 ms; count 88 to 279 ms for three of the four readers, 24 ms for the one in 20 teams. The same-person check ran for every live request of the reader's teams before the access check.
- **Changed:** the order, and the cap of 500. No table and no index. `approval_excluded` stays a table. `INCLUDE (share_at)` isn't needed.
- **Price (R11):** someone whose first 500 requests are mostly unreadable sees a low number with "+", possibly "0+".
- **Not measured:** HTTP and sign-in, more than 3 record types with approvals, a second page, `round_robin`.

## 11. Not in this version

The tenant's own logic for who gets asked ([future enhancements](../../../future-enhancements/README.md)) · rules per arrow and conditions (ADR-034, part 3) · Named people as approvers · stand-ins and delegation · reminders, email or chat · approving from email or the customer page · customers as approvers · asking for changes instead of refusing · a reason stored with the decision (use a comment) · stages chosen by a field such as the amount (use two target states) · parallel stages · guarding leaving a state · approving a move together with field edits · changing approvers on an open request · two requests for two target states at once · a workflow joining a person's request · a second administrator for changing the rule.

## 12. Options that lost

| Option | Why |
|---|---|
| Gate only in the transition rule, a trigger, or the workflow | Section 2 |
| An operator switch, or API processes that report their release, instead of the trigger | Both miss a process that is rolled back or started later, and that process lets the move through |
| A session setting as the trigger's proof | Any code can set it. The approved row is written only by the decision, and it ties the move to one ticket, version and transaction |
| One shared wait kind, `row_wait` | Section 6 |
| Refuse the last approval when defaults are missing | A published default would block every open request on those tickets until the job has reached them |
| Show new defaults to the approver and store them with the move | Breaks "the state and nothing else", and earlier approvers didn't see them |
| Approve first, the requester moves later | The ticket can change in between, the approval must be marked as used, and the stored refusal of question 6 becomes a real problem |
| Void the request during each edit | Adds work and a lock to every save |
| Void on any new ticket version | Reassigning a ticket would cancel its approvals |
| Approvers defined in the workflow step | A second workflow, or a person, could use easier ones |
| Send an "approve" event to today's waiting step | The signal would be the decision: no record of who, and no rule about who may |
| Extend `access_change_request` | One approver, admins only, and bound to access documents |

## 13. Risks

| # | Risk | Owner | Look again when |
|---|---|---|---|
| R1 | A tenant admin can remove the rule and then move the ticket. It is audited, but needs no second admin. The handbook says so | Security & Multi-Tenancy Reviewer | A tenant needs separation of duties from its admins |
| R2 | Enough team members exist, but too few can read the ticket. A pick skips them; the check when asking doesn't. The request then waits until time runs out | Solution Architect | It happens in a pilot |
| R3 | Someone who holds an integration account's credentials can create or change a ticket with it, let a workflow ask, and approve as themselves. We know the account, not the person. **Medium.** The request shows approvers that an integration account is involved | Security & Multi-Tenancy Reviewer | Integration accounts get a named owner |
| R4 | A busy ticket can void its request again and again if `ignore_changes` is too short | UX Design Lead | More than one in five requests is asked again |
| R5 | A waiting run isn't told that its request is outdated; the ticket card and the list show it | Solution Architect | Notifications are connected |
| R6 | `request_outdated` tells an approver that something changed, perhaps a field hidden from them. Security accepts it as Low | Security & Multi-Tenancy Reviewer | A tenant treats that as confidential |
| R7 | Someone who edited the ticket, but isn't its creator, its requester or behind the request or the run, may approve it | Security & Multi-Tenancy Reviewer | A tenant asks for "nobody who touched it" |
| R8 | Staff accounts without an email or synced logins count as the same person as other staff, so they can't approve and can block others | Solution Architect | A tenant's `not_enough_approvers` comes from missing directory data |
| R10 | After the approval someone may still change the ticket. It isn't prevented, but the ticket shows it. An administrator can prevent it with access rules. A workflow or an app that acts on an approved ticket doesn't check it. Medium. Look again before conditions ship (ADR-034, part 3), or before a workflow or app places orders or pays from an approved ticket. | Security & Multi-Tenancy Reviewer | As stated in the text |
| R11 | The count and the pages look at 500 requests at most, so some readers see "0+" | Solution Architect | A tenant reports it |
| R12 | Someone who asks often could guess from the picks who has fewer approvals waiting, also in teams they don't know. The numbers are never shown. Security accepts it as Low | Security & Multi-Tenancy Reviewer | A tenant treats workload as confidential |

## 14. What I checked, and what I didn't

**Ran for rev 1** on PostgreSQL 16.10 with simplified tables (script and output [`spikes/rev-1`](../spikes/rev-1/)). Correctness only, no timings:

| Case | Result |
|---|---|
| Rev 0's order, a run opens a request against a save, 10 rounds | **5 deadlocks.** Postgres's first finding, reproduced |
| Rev 0's order, approve against a late step attempt, 10 rounds | **10 deadlocks.** The second one, reproduced |
| Rev 1's order: run opens, approve, refuse, withdraw, ask again, run expires, each 10 rounds against a save and 10 against a late attempt | 120 rounds, no deadlock, both sides finished |
| A plain update into the guarded state, as `nava_app` and as `nava_worker` | Refused by the trigger |
| A save that keeps the state; a move to an unguarded state | Saved |
| The last approval; the same approval again; an approval from an earlier transaction; one for another version | Moved; refused; refused; refused |
| Inserting an approved request, as either role; the worker approving | Refused by row security |
| The content check: default filled in, reassigned | Still valid |
| The content check: new field with another value, amount changed, amount removed, `100.0` for `100` | Outdated |

**Ran for rev 0** and still valid, because the order of ticket, run and request is the same ([`spikes/rev-0`](../spikes/rev-0/)): two approvers at once, an edit against the last approval, stop against the approval, second use, another tenant.

**Read in the code** at `347af55b` and `fe750b63`: the pipeline's update and default-filling paths, the two-person check, run causes, signal booking, the fill job, and the wait kind on the TICK-1354 branch.

**Ran for the final text** on PostgreSQL 16.10, the same simplified tables ([`spikes/final`](../spikes/final/)): a wrong or missing tenant setting is refused; a temporary table named `approval_guard` doesn't hide the real one; `clock_timestamp()` is refused and `now()` accepted; the people of a run include every wake-up, and one unknown row or a missing start row makes them unknown, also for the next run.

**Ran for rev 4** on PostgreSQL 16.10, simplified tables ([`spikes/picker`](../spikes/picker/)):

| Case | Result |
|---|---|
| `least_busy`, 50 requests from 10 sessions, 10 people, no lock | 2 to 11 each |
| The same with the lock; also 2 people per request | 5 each; 10 each |
| `round_robin`, no lock; with the lock | 10 each for five people and none for the others; 5 each |
| Both ways of picking mixed with decisions, 500 transactions | No deadlock, no error |
| The list's candidates, six hand-made requests | Right: shared or asked, in time, still open, still in the team |

**Correction to rev 3.** Its lock test assumed that an audit entry locks the tenant's audit chain. At `a645bd9cd8`, `audit.Append` takes no such lock; only the job that seals the chain does. So the 115 deadlocks came from my test tables, not from a danger in our code. That design is withdrawn, and nothing here relies on it.

**Not verified:** anything in Temporal, the real pipeline with the gate and trigger, the "same person" condition in SQL, and the cost of a state change.

**Lock order of the last two fixes** (section 20), run by the reviewers on PostgreSQL 16.10 with simplified tables: as written before, B1 deadlocked in 7 of 10 and in 10 of 10 rounds, B2 in 10 of 10. With the fixes, in none. See [`critique`](../critique/).

## 15. Questions

None is open. Q1 to Q6 are answered in section 16. Q7 (an integration account without an email): yes, on the condition in section 5.

## 16. Response: round 1

### Blocking

| Finding | Answer | Where |
|---|---|---|
| **F1** old or rolled-back API process | **Accepted,** option A. One change: the trigger's proof is the approved row itself, not a session setting | D11, section 8, CI-10 |
| **SEC-B1** one person can ask and approve | **Accepted.** Creator, opener, requester and the people behind the run are stored and kept when asking again. Runs store their people | Section 5, D12, CI-5 |
| **SEC-B2** the opener lost the right | **Accepted.** Completed in section 17 | D3, CI-11 |
| **SEC-B3** approving unseen content | **Accepted.** `If-Match` on `:approve` | D5, CI-14 |
| **SEC-B4** host-page token removes the rule | **Accepted** | D2, section 10 |
| **SEC-B5** customer tickets blocked | **Accepted.** A table per kind of account, used everywhere. Q7 asks about one detail | Section 5, CI-5, CI-15 |
| **PG-B1** two deadlocks | **Accepted,** both reproduced. The order covers every writer | Section 3, CI-12 |
| **PG-B2** missing index | **Accepted,** with UUIDv7 ids | Section 7 |
| **PG-B3** new defaults void requests | **Accepted** | D5, CI-13 |

### Where findings meet

| Topic | One answer |
|---|---|
| Default values | The hash ignores a new field that holds the current default, **and** the last approval stores no defaults. So nothing unseen is saved, and the proof changes only the state (PG-B3, Security N1, third Q3 condition) |
| Who is excluded | One stored list and one SQL condition for all uses (SEC-B1, SEC-B5, SP-1) |
| Asking again | One sequence of five steps (F2, SEC-B1, PG-B1) |

### The rest

| Point | Answer |
|---|---|
| F2, F3, F5, the four Q3 conditions | Accepted: section 6 and D3. `row_wait`: no, section 6 |
| F6, F9, F10, F11, F13 | Accepted: section 6, CI-1, section 5, section 3, section 10 |
| F7 move the gate to `finish` | **Not taken.** `finish` runs after the update, so the trigger would answer first. The trigger covers every kind of save, which is what F7 is after |
| F12 | One read, only when the state changes: section 2, CI-8 |
| Security N1 to N7 | Accepted: D3, `move_refused`, the count, 404 first, row security, joining date, R6 |
| Postgres N1 to N3, Q4 | Accepted: section 7, D5 |
| SP-1 | Widened. Expired and outdated requests are settled in section 10 |

**Changed on my own account:** a workflow no longer joins a person's open request (section 6).

## 17. What changed after rev 1

The Technical Architect and Postgres approved rev 1. Security left three items open and gave a text for each; the CTO ruled to take all three as written. There was no third round.

| From | Change | Where |
|---|---|---|
| Security, SEC-B1 | Every start and wake-up of a run counts; a signal that only reports a result adds nobody | Section 5, CI-5 |
| Security, SEC-B2 | The opener must still be able to read the ticket | D3, CI-11 |
| Security, SEC-B5 | Three more columns of `principals` for the worker; how emails are compared | Sections 5, 7, 8, CI-15 |
| Security, Q7 | Yes; approvers see that an integration account is involved | Section 5, R3 |
| Security, corrections | Row security and the tenant in the keys of both small tables; "can't be forged" was too strong | Sections 3, 7, 12 |
| Technical Architect | The trigger checks the tenant; `closed_at = now()`; a result rule for `ApprovalWaitState` | D11, sections 6, 8, CI-10 |
| Postgres | Own `dedupe_key` per approval signal; unknown people stay unknown; `search_path` | Sections 5, 6, D11, CI-6 |

## 18. Who gets asked

**Why:** the owner asked for approvals to be assigned "based on load", and for "ports and adapters" so that a tenant can bring its own logic.

**The pick decides whose list shows a request first. It is never a right.** D6 alone decides who may approve, for the asked person too. So a wrong pick costs time and nothing else.

### The rule

| Part | Values | If left out |
|---|---|---|
| `ask.by`, per stage | `anyone`, `round_robin`, `least_busy` | `anyone` |
| `share_after`, per state | 15 minutes up to less than `expires_after` | 1 day, or half of `expires_after` if that is shorter. Counted from the start of the stage |

It is called `least_busy` and not `least_open`, because ADR-019's `least_open` counts tickets. `ask` is an object, so that an app can be named in it later.

### The port

```go
// Picker answers "who should be asked?" for one stage. It never decides who may approve.
type Picker interface {
	Pick(ctx context.Context, tx pgx.Tx, a Ask) (Answer, error)
}

type Ask struct {
	RequestID, RecordID, GroupID uuid.UUID
	EntityKey, ToState           string
	Stage, Need                  int
	Candidates                   []uuid.UUID // may approve this stage now, and available
}

// Answer is exactly one of: people in order of preference, the whole team, or later.
type Answer struct {
	People []uuid.UUID
	Team   bool
	Later  bool
}
```

- **The core makes the candidates and checks the answer.** It drops anyone not in `Candidates`, then takes the first `Need` people who can read the ticket (`authz.PrincipalOf`, then `CanRead`, with **that person's own** shares). It looks at no more than 10.
- **Fewer than `Need`:** those found are asked, and `share_at` is now, so the whole team sees it too.
- **`anyone`** returns `Team`. `round_robin` and `least_busy` return up to 10 people.
- **An error in an adapter** rolls the request back, as any other error does. The three adapters only read and write our own tables.

**The fourth adapter, later: the tenant's own logic.** It returns `Later`. The request is saved with no one asked and a short `share_at`, for example 5 minutes. After the commit an installed app (ADR-026) gets the ids of the request and the candidates, and answers through a call that goes through the same check. No answer, a late one or one without a valid person: the team sees the request. Nothing in the tables has to change. **Three conditions for that design:** (1) The answer is checked again when it arrives, under the ticket's lock, against candidates worked out then, not against the list that was sent. (2) It is bound to the request and the stage, and accepted only while the request is `pending` at that stage, and only once: the first valid answer wins. (3) The app adapter never sees `tx`; for example `Pick` only reads, and the core writes `approval_turn`. Still open: whether the app may learn from the list who is excluded, and what it may know about the ticket.

### Candidates

Exactly the people that `not_enough_approvers` counts for the stage (D6, SEC-B1, SEC-B5), minus those who have already decided on this request, minus those switched to not available.

**The switch** is `assignment_availability` from ADR-019-A1, A1-1. No row means available. Whichever of S81 and this is built first creates the table as A1 defines it. Switching off doesn't take back what someone was already asked, as with tickets; the team sees it after `share_after`. `not_enough_approvers` ignores the switch, because someone who is away may still approve.

### Picking

One transaction, after the ticket, the run and the request are locked and the request is written:

1. **Reuse.** Take the newest earlier request for this ticket and target state whose stage has the same team. People asked there who are still candidates are asked again. This holds after an edit, a refusal, a withdrawal and a move away. If that is enough people, stop: the turn doesn't move. This holds for one ticket. Someone can still influence the pick with other tickets. That gains nothing, because anyone who may approve can do so without being picked. Picking spreads work; it isn't a control against collusion. One exception: if the 500 ms wait for the pick's lock ran out, asking again on the same ticket may give another person.
2. **Lock:** `pg_advisory_xact_lock` on "approval_pick" and the tenant, in a statement of its own. The next statement then sees what the previous holder committed. Wait at most 500 ms for this lock, inside a savepoint (`tenancy.QueueUnderLockTimeout`). If the time runs out, go back to the savepoint and pick by `least_busy` without the lock. For `round_robin`, the turn then doesn't move. The result may be less even, but being picked gives no right.
3. **Choose.** `least_busy` counts each candidate's rows in `approval_asked` with `ended_at IS NULL` and `expires_at > now()`, up to 1,000, and orders equal counts by `md5(principal_id || request_id)`. `round_robin` takes the next ids after `last_principal_id` and starts again from the lowest.
4. **Check, store, commit.** Write `approval_asked`, `share_at` and, for `round_robin`, the last person taken. Someone skipped because they can't read the ticket doesn't get the turn back.

**Why one lock per tenant:** people are in several teams, and `least_busy` counts across them. The lock is held for the rest of a short transaction. Only asking and the start of a next stage take it, never an ordinary save. It is always the last lock, so it can't close a circle with the others.

**What the count doesn't know:** a request that is outdated, or whose run has ended, still counts until someone asks again or its time is up.

**Repeats:** the same `Idempotency-Key` writes once. A repeated `NextStep` gets the same request (ADR-024-E3), so there is no second pick.

### What people see

| | "Waiting for my approval" and the count | "My teams" |
|---|---|---|
| You were asked | Yes | Yes |
| A colleague was asked | From `share_at` on | Yes, with their name |
| Nobody was asked | Yes | Yes |

- **The ticket card** names who was asked, for staff who can read the ticket. It doesn't say why, and never shows how many requests someone has.
- **After `share_at`** the asked person still has the request in their list.

**Candidates of the query,** before the steps in section 10:

```sql
(SELECT q.* FROM unnest($3::uuid[]) g(id), LATERAL (
   SELECT q.id, q.record_id, q.expires_at FROM approval_request q
    WHERE q.tenant_id = $1 AND q.state = 'pending' AND q.current_group_id = g.id
      AND q.expires_at > now() AND q.share_at <= now()
    ORDER BY q.expires_at, q.id LIMIT 500) q)
UNION
(SELECT q.id, q.record_id, q.expires_at FROM (
   SELECT a.request_id, a.stage FROM approval_asked a
    WHERE a.tenant_id = $1 AND a.principal_id = $2 AND a.ended_at IS NULL AND a.expires_at > now()
    ORDER BY a.expires_at, a.request_id LIMIT 500) a
   JOIN approval_request q ON q.tenant_id = $1 AND q.id = a.request_id AND q.state = 'pending'
    AND q.current_stage = a.stage AND q.current_group_id = ANY ($3::uuid[]))
```

Both parts together are cut to 500 again. Requests still held back for a colleague are passed over and don't count towards the 500, so a big team with many of them costs more. SP-1's worst case reads past about 5,900 of them and stays within the limits.

### Options that lost

| Option | Why |
|---|---|
| Only the asked person may approve | One absence stops the ticket, and the pick becomes a right |
| A job that hands the request over | `share_at` is compared when the list is read. Nothing can fail to run |
| Counting tickets, or a kept count as in ADR-019-A1 | Tickets say nothing about waiting approvals. The index reads only what one person has open |
| No lock | See section 14 |
| The app answers before the request is saved | A slow app would hold the ticket's lock |
| A new person each time someone asks again | You could ask until you get the approver you like |

## 19. What changed since rev 2

| From | Change | Where |
|---|---|---|
| Owner, CTO | Who gets asked | Section 18, D16, sections 7 and 10 |
| Owner, ADR-034 | Rules are set on the arrow, later. Rev 3's builder part is withdrawn; `workflow_drafts.approvals` isn't needed | D13 to D15, section 8 |
| ADR-034 | One trigger function; the version goes up by 1 | D11 |
| RFC-070 review, CTO | Risk and warning for edits after the approval | R10, section 8 |
| RFC-070 review, CTO | A request ends when the ticket leaves the state; a replaced one never leaves by `on_timeout`; a late run doesn't ask | Section 6, CI-18, CI-19 |
| Security, on RFC-070 | A document without `approvals` removes nothing | D17, section 8, CI-17 |
| SP-1, CTO | Order of the query, at most 500 examined | Section 10, R11 |

**Lock per state or per arrow?** Other approvers for one of two arrows could be added later without changing release 1's tables, because a request stores both states and a copy of its rule. "No approval on this arrow" needs one column on ADR-034's `move_guard`.

**When ADR-034's limits exist,** the last approval also checks that the opener, or the workflow that asked, may still take the arrow (ADR-034, RFC-070 section 5).

## 20. What changed after the last check

Three reviewers checked rev 4. The CTO took every fix, the blocking ones word for word. There was no further round.

| From | Change | Where |
|---|---|---|
| Security, R10 | The ticket shows that it changed after its approval. A warning to the administrator alone isn't enough | D18, section 8, R10, CI-20 |
| Technical Architect, B1 | A save that moves the ticket away locks it `FOR UPDATE` before any run | Section 6, CI-12 |
| Postgres, B2 | `NextStep` locks the ticket `FOR UPDATE`, not `FOR SHARE` | Section 3, CI-12 |
| Security, N1 to N3 | Excluded people are copied however the earlier request ended; whose shares count for a pick; the report names a lost rule | Sections 5, 6, 8, 18, CI-16 to CI-18 |
| Security | What steering the pick can and can't do; R12 | Section 18, section 13 |
| Postgres | At most 500 ms for the pick's lock; `ended_at`; how long `approval_turn` is kept | Sections 7, 18, CI-16 |
| Technical Architect | Order of the trigger's checks; "retryable" is a 5xx; CI-10 after both migrations; three conditions for the tenant's own logic | D11, section 18, CI-10 |
| SP-1 | Passed | Section 10 |
