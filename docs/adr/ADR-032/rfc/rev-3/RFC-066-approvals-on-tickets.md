---
type: rfc
id: RFC-066
title: "Approvals on tickets: a guarded state, a request decided by people, and the last approval moves the ticket"
status: PROPOSED (rev 3; rev 2, accepted and not merged, plus section 18); becomes ADR-032
date: 2027-01-01
issue: TICK-1997
amends: "ADR-019-A3 (new part `approvals` in the record type's document); ADR-024 D4, D5 and D8 (the step edits the rule, the draft carries it, the run page shows the approval), D9 (a retry carries the people behind the run), D14 (one more refusal) and D15 (a new port); ADR-010-A6 A6-5 (the transition formula); ADR-012 D11 (one exception, stated in D3); ADR-004 (new audit subject)"
author: Solution Architect
---

# RFC-066: approvals on tickets

> **Archived: rev 3.** Its section 18 (approvals in the workflow builder and on the run page) was withdrawn on 2027-01-01. [ADR-034](https://github.com/Navaladi2019/TicketingSystem/pull/1684) replaces it: the rule is set on the arrow of the main workflow. The text is kept as input for that work.

> **Invariants are missing.** The project description is empty, so the eight invariants I should check against aren't there, and that check is **incomplete**. I checked against [ADR-001](https://github.com/Navaladi2019/TicketingSystem/blob/main/docs/adr/ADR-001-platform-blueprint.md) I1 to I9 instead (section 9).
>
> **Final text.** It became [ADR-032](../../../ADR-032-approvals-on-tickets.md). The ADR wins where the two differ; this text is binding for the details the ADR leaves out. Earlier versions: [`rev-0`](../rev-0/RFC-066-approvals-on-tickets.md), [`rev-1`](../rev-1/RFC-066-approvals-on-tickets.md), [`rev-2`](../rev-2/RFC-066-approvals-on-tickets.md). Section 17 lists what changed after rev 1, section 18 what changed after rev 2.

**What changes:** an administrator can say that a kind of ticket needs approval before it enters a certain state, and which teams must approve. Nobody and nothing can move the ticket there without it. When the last approver says yes, the ticket moves by itself.
**Why:** companies need approvals for requests, purchases and loans. Today a workflow can only wait for an event called "approve" that nothing ever sends.
**What you'll see when it's done:** you ask for approval on a purchase request. Two people in Finance see it in their list and approve. The ticket becomes "approved", and its history says who decided. If someone changes the amount before that, the approvals given so far no longer count.

**Codes used below:**
- **Gate** = the check that refuses a move into a guarded state. **Request** = one ask for approval of one move. **Stage** = one team and how many of its members must approve. **Opener** = who asked. **Requester** = who raised the ticket.
- **Pipeline** = `internal/records/pipeline`, the one piece of code that saves tickets. **Edge** = an allowed move from one state to another.
- **Actions document** = `nava.actions/v1`, one per record type, with named actions and routing rules ([ADR-019-A3](https://github.com/Navaladi2019/TicketingSystem/blob/main/docs/adr/ADR-019-A3-actions-on-the-record-type.md)).
- **Run** = one execution of a workflow; `workflow_ref` has one row per run. **`NextStep`** = the activity that picks a run's next step. **Signal** = the message that wakes a run. **`workflow_cause`** = one row per start or wake-up of a run.
- **ADR-009** = the job that fills new default values into existing tickets. **ADR-010** = access rules; its A6 = who may make a move. **ADR-012** = AI steps and the two-person rule (A1); its E5 = waits with a stored end. **ADR-024** = the workflow builder: D9 retry, D14 the way out of a refused change, D15 what a run may reach; A1 = steps that call an app; E3 = a repeated step keeps its first answer. **ADR-022** = removing a tenant. **I1 to I9** = ADR-001's ground rules.
- **D*n*** = a decision here, **CI-*n*** = a test, **R*n*** = a risk, **SP-1** = an open measurement. **F*n***, **SEC-B*n***, **PG-B*n*** = review findings from the Technical Architect, Security and Postgres, answered in section 16.

## 1. Summary

- **The gate is in the pipeline,** where it checks the edge. Every path saves through it, so every path is held.
- **A database trigger backs it up.** If an old or rolled-back service skips the gate, PostgreSQL refuses the move.
- **The last approval makes the move,** in the same transaction, and changes the state and nothing else.
- **One rule, one place.** Who approves is set once per guarded state, in the actions document. A workflow step shows and edits that rule but stores no copy, so it can't have easier approvers (section 18).
- **One rule for who can't approve.** The people behind the ticket, the request and the run are stored with the request. The decision, the check for enough approvers, the list and its count all use that one rule.
- **An edit voids an open request,** except for fields the administrator lists and new default values. This is worked out when someone decides, so it adds nothing to saving.
- **Save cost:** creates and saves that keep the state get no extra statement. A save that changes the state gets one read, plus one lookup inside its own update.
- **Main trade-off:** other fields must be saved before asking, never together with the guarded move.
- **The gate doesn't wait for a measurement.** One does come before the list is built: SP-1.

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

**What the one read costs.** We have no latency figure for updates. The nearest: one small statement on a create took 1.4 to 1.7 ms (p50, 100 creates a second, `docs/quality/acl-perf-800k.md:105`). I send it **only when the state changes**, not in the batch that precedes every save, because that would add a statement to every update. CI-8 asserts this choice. Moving it later changes no table and no API.

## 3. Decisions

| # | Decision | What it prevents |
|---|---|---|
| **D1 · the gate** | In `Pipeline.update`, after the checks on the caller's rights and the edge: if the state changes and `approval_guard` lists the new state, the save is refused with `approval_required` (409), unless it carries proof (D3). This holds for **every** source, `system` and `workflow` included. | A bypass by edit, action, workflow, AI or app |
| **D2 · the rule** | New part `approvals` of the actions document: per guarded state, 1 to 5 stages in order, each with a team and a number from 1 to 10; `expires_after` (1 hour to 30 days, 7 days if not set); and `ignore_changes`. It guards the **state**, whatever state the ticket comes from. Publish refuses the initial state, and unknown states, teams or fields. A publish that changes `approvals` **in any way** through a host application is refused: 403, nothing written, also for `dry_run`. Section 18 extends this to workflow drafts. | A side door through another state. Two places that disagree. A stolen host-page token that removes the rule |
| **D3 · the last approval moves the ticket** | One transaction stores the decision, closes the request as `approved` with `applied_version` = the ticket's next version, and calls the pipeline with the request's id. Details below. | Using an approval twice. An approval that waits while the ticket changes |
| **D4 · a decision is a row** | One row per person and request, never changed. A request closes once. One refusal ends it. "Two of three" is a stage with a team of three and the number 2. Stages run in order, and **a person counts once per request**, also if they are in two of its teams. | Counting a signal as a decision. One person passing two stages |
| **D5 · what voids it** | The request stores a hash of the ticket's fields and their names. Each decision compares it under the ticket's lock. Different: 409 `request_outdated`, and someone must ask again, from the first stage. So does a changed rule **for that state**. Details below. | Approving 100 and getting 10,000. Passing an old, easier rule |
| **D6 · who may approve** | All of: a staff account (`kind = 'user'`), signed in through our own application (as [ADR-012-E7](https://github.com/Navaladi2019/TicketingSystem/blob/main/docs/adr/ADR-012-E7-approve-from-our-own-application.md)), in the current stage's team now, able to read the ticket, and not one of the **excluded people** or the same person as one of them (section 5). No tenant setting relaxes this. | Approving your own ticket. An app, an AI or a stolen host-page token approving |
| **D7 · one open request per ticket** | A unique index enforces it. A request counts as dead when it is expired, outdated, belongs to an ended run, or its opener can no longer make the move. Asking again replaces a dead one (D12). | Two requests racing for one ticket |
| **D8 · the workflow step** | New step `request_approval` with a target state. It uses D2's rule. Ways out: `next` (moved), `on_rejected`, `on_timeout`, and `on_error` (can't be asked, or withdrawn). Publish requires all four. Section 6. | A run that hangs. Approvers that differ per workflow |
| **D13 to D15 · builder and run view** | The step shows and edits D2's rule; draft and rule are published together; the run page shows the approval. Section 18. | A rule that nobody sees in the workflow. Half a publish |
| **D9 · "Wait for an event"** | Publish accepts only `record_changed`. Versions already published keep running and can be read. This can ship alone, before the rest. | A step that waits for an event nobody sends |
| **D10 · how approvers find out** | A list in the console, "Waiting for my approval", with a count in the menu, and a card on the ticket. No message is sent. | Waiting for the notification product |
| **D11 · the database refuses too** | A trigger on `records` refuses a change into a state listed in `approval_guard`, unless the approved request is there. Ships in release 1. Details below. | An old or rolled-back service letting the move through |
| **D12 · asking again is one sequence** | Replace the old request, keep its people, its run and its signal, and wake the run. Section 6. | A run that waits for a request that no longer exists. Losing an excluded person |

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
  EXECUTE FUNCTION approval_guard_check();
```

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
    "ignore_changes": ["internal_reference"],
    "stages": [
      { "name": "Manager", "group": "<team id>", "need": 1 },
      { "name": "Finance", "group": "<team id>", "need": 2 }
    ]
  }
}
```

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
| A run that opens or expires a request (`NextStep`) | `FOR SHARE`, before it locks its own run |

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
| Everyone excluded on the request it replaces | Copied (D12) |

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

This is **one SQL condition**, used in all four places: the decision, `not_enough_approvers`, the list and its count. A test runs the same cases through it and through today's Go check for staff. Deleted accounts keep their email and logins (`internal/groupsync/apply.go:505`), so the comparison still works for them.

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

**New port `Approvals`** (amends D15): open, read, close as expired. The run can't decide.

**Waiting.** `request_approval` returns the directive `approval_wait` {`step`, `signal`, `due_at`}, with `wait_seconds = 0`.
- **The signal id belongs to the (run, step) pair.** It is set when the step first asks, and every replacement request uses it again. The run drops signals with any other id (`interp/workflow.go:321`).
- **`due_at` is the request's `expires_at`.** The timer is `due_at − workflow.Now()`, kept between 1 second and 30 days. After a continue-as-new it is worked out again from `due_at`.
- **The timer only wakes the run; the database decides** (as ADR-012-E5-1). On the signal or the timer, the run calls the read-only activity `ApprovalWaitState`. It looks at the **newest** request of this run and step and answers `closed` with the outcome, `due`, or `wait` with that request's `expires_at`.
- **On `wait`,** the run sets the timer again. **On `closed` or `due`,** it calls `NextStep`, which leaves by the way out that matches the row.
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
4. **Insert** the new one: first stage, new hash, new `expires_at`. Excluded people = the old ones, plus the new opener, plus the ticket's creator and its requester now. Too few approvers left: 409, and everything is rolled back.
5. **If the run is open and still at this step,** the new request keeps the run, the step and the signal id, and a signal is booked. The run wakes, reads `wait` and moves its timer. If not, the new request has no run, but keeps the people.

If the timer fires at the same moment, the ticket's lock decides: either the run expires the old request first and leaves, or it finds the new one and keeps waiting.

### What ends a request

| What happens | Effect on the request |
|---|---|
| Time is up | No decision is accepted after `expires_at`, by the database's clock. A run closes it and leaves by `on_timeout`. Without a run the row stays `pending` until someone asks again; the list skips it |
| The opener or a tenant admin withdraws it | Closed; a run leaves by `on_error` |
| The run is stopped or fails | A decision locks the run first and finds it closed: 409 `run_ended`. Stop itself doesn't change. If Temporal ended the run without our code closing its row, the hourly check does it, so the request can look alive for **up to about an hour** |
| The run is retried | It is a new run. It asks again if it starts at this step. An approval that already moved the ticket stands |
| The tenant is suspended | Nobody can decide, and the run is held. The time limit keeps running |
| The tenant is removed | All four tables are exported and deleted (section 7) |

**A workflow that writes the guarded state itself** with `update_record` is refused like anyone else. It takes `on_rejected` if the step has one (amends D14). Otherwise the run fails, with the existing code for a refused transition.

## 7. Tables

| | `approval_request` | `approval_decision` |
|---|---|---|
| Columns | `tenant_id`, `id` (UUIDv7), `record_id`, `from_state`, `to_state`, `rule` (copy), `content_format`, `content_sha256`, `content_fields` (names), `opened_by` (empty for a workflow), `workflow_ref_id`, `step_id`, `signal_id`, `state`, `current_stage`, `current_group_id`, `created_at`, `expires_at`, `closed_by`, `closed_at`, `applied_version` | `tenant_id`, `request_id`, `principal_id`, `stage`, `decision`, `fields_hidden`, `decided_at` |
| Keys | Primary `(tenant_id, id)`; foreign keys to `records`, `groups` and `principals`, each with `tenant_id`. None to `workflow_ref`, whose rows are deleted after 30 days; a missing run counts as ended | Primary `(tenant_id, request_id, principal_id)`; foreign keys to the request and `principals` |
| Indexes | Unique `(tenant_id, record_id) WHERE state = 'pending'`; `(tenant_id, record_id, id DESC)` for a ticket's requests and for deletes; `(tenant_id, current_group_id, expires_at, id) WHERE state = 'pending'` for the list (SP-1 may change it) | The primary key |
| States | `pending`, `approved`, `refused`, `withdrawn`, `expired`, `replaced` | `approve`, `refuse` |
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

Plus two nullable columns: `workflow_cause.people uuid[]`, and `workflow_drafts.approvals jsonb` (section 18).

**Security's text, word for word:**

> `nava_worker` may also read `principals.enabled`, `email` and `federated_links`, for the "same person" condition only. Never `keycloak_user_id`. These values don't go into Temporal, logs or errors.

**Tenant removal (ADR-022, S64):** all four go into `db/tenant-tables.yaml`, with export, delete and `nava_offboard` policies. Order: decisions and excluded people, requests, then `records`, `groups` and `principals`. `approval_guard` goes before `entity_definitions`.

They hold ids, states, field names and a hash, no field values. The pattern comes from `access_change_request`; the table isn't shared, because that one is about admins, whole documents and one approver.

## 8. What changes in what exists

| Component | Change |
|---|---|
| `internal/records/pipeline` | The gate; a command field for the request's id; a save with proof stores no defaults, and its audit entry reads the ticket under the schema version it keeps |
| `records` | The trigger (D11). Adding it takes a short lock that blocks writes, with a lock timeout |
| `internal/entityactions`, `PUT …/actions` | Part `approvals`, written to `approval_guard`; refused through a host application if it changes; the report lists workflows that write a guarded state, removed teams, and fields a team can't see |
| `internal/outbox`, `eventsink`, `actionrun`, `datesweep`, retry | Write `workflow_cause.people` |
| `internal/authz` | The one condition for "same person" |
| `db/grants.yaml` | The four tables, and the three columns of `principals` for `nava_worker` (section 7) |
| `GET` and `POST …/transitions` | The list marks moves that need approval (new optional member); the command can answer 409 `approval_required` |
| `PATCH` of a record, `…/actions/{key}` | Can answer 409 `approval_required` |
| New routes | Section 10 |
| `internal/workflow`, `internal/workerguard` | Step package, directive, guard row, `ApprovalWaitState` and its result rule, port; `NextStep` locks the ticket first for this step; `refusedChange` gains one error |
| `waitsignal`, publish check | Only `record_changed` |
| `internal/workflowdefs`, draft routes, run page, `GET /workflow-step-types` | Section 18 |
| Console | List, ticket card, "Ask for approval" instead of a guarded move, rule editor (one component, on the step and on the record type's page), step card and form, publish dialog, approval on the run page. Designed in Stitch first |
| Audit subjects, tenant table list, handbook | New entries |

**Existing tickets:** nothing changes until an administrator publishes a rule. Then it applies to every later move. Tickets already in the guarded state stay there. A later schema version can't rename or remove a guarded state or make it the initial one, because publish refuses such changes already (`internal/metadata/classify.go:105`).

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
| `POST /records/{entity}/{id}/approval-requests` `{to}` (also asks again) | 201; 403 may not make the move, or `opener_not_a_person`; 404 unreadable; 409 `approval_pending`, `not_guarded`, `not_enough_approvers`; 412 and 428 for `If-Match` |
| `GET` of the same | 200 with stages, decisions, and whether it is expired, outdated or dead for another reason; 403 customer; 404 |
| `GET /approval-requests?view=to_decide` or `opened_by_me` | 200, only tickets the caller can read; `to_decide` only those the caller may decide |
| `GET /approval-requests/count` | 200, same rules as the list, at most "99+" |
| `POST /approval-requests/{id}:approve` | 200 `recorded` or `moved`; 412 and 428 for `If-Match`; 403 `same_person`, `not_an_approver`, or a host application; 404; 409 `request_closed`, `request_expired`, `request_outdated`, `already_decided`, `run_ended`, `opener_cannot_move`, `move_refused` |
| `POST /approval-requests/{id}:refuse` | 200 `refused`; the same refusals, except 412, 428, `opener_cannot_move` and `move_refused` |
| `POST /approval-requests/{id}:withdraw` | 200; 403 neither opener nor admin; 404; 409 `request_closed` |
| `PUT /entity-types/{key}/actions` | Changing `approvals`: 403 through a host application, 200 by the same administrator through our own |
| `PATCH` record, `POST …/transitions`, `POST …/actions/{key}` | 409 `approval_required`, nothing written |

**What the list shows.** Nearest deadline first. Expired requests and ones the reader has decided are left out. Whether a request is outdated or its run has ended is checked **only for the page shown**, and those rows say "Needs asking again". The count doesn't check that, so it can be slightly too high.

| # | Test | It catches |
|---|---|---|
| **CI-1** | Each path in section 2 tries a guarded move without approval and is refused. A test lists every caller of `Pipeline.Write` and fails on a new one. Review list: no migration changes `records.state` | A bypass |
| **CI-2** | Two approvers at once: with 2 needed, one is recorded and one moves; with 1 needed, one moves and one is refused | A double move |
| **CI-3** | An edit and the last approval at once: either the edit is refused as out of date, or the approval is | Approving other content |
| **CI-4** | An approval used a second time, for another ticket, another state, or in a later transaction is refused, by the gate and by the trigger. A command with proof and any other field is refused | Reuse |
| **CI-5** | Every row of section 5. Includes: requester set to someone else, an edit that starts the run, asking through an integration, a retry by someone else, asking again after an edit. **Mallory sets the amount, which wakes the run, and Carol's later change wakes it again: Mallory is refused.** An app step right before the approval: the request opens. Two approval steps in one run: the last approver of the first may decide in the second. One NULL row: `on_error`, also for a run started by that run. A customer's ticket approved by staff, and refused for staff with the customer's address | Self-approval, outsiders, tickets nobody can approve |
| **CI-6** | Stop, failure, retry, time-up and suspension during a wait; a lost answer, with E3. Asking again wakes the run and moves its deadline. An approval 1 ms before the end, with the timer firing, leaves by `next`. Continue-as-new keeps `due_at`. Another signal doesn't end the wait. Someone asks again, then an approver refuses at the same ticket version: the run wakes both times | A run that hangs, asks twice or times out although approved |
| **CI-7** | Recorded histories replay unchanged, including one recorded at `347af55b` with `wait_signal` and `apply` | Broken replay |
| **CI-8** | Statement counts: a create and a save that keeps the state send exactly what they send today; a state change sends one more | Save cost creeping up |
| **CI-9** | Tenant A can't read, decide, withdraw, list, count or open anything of tenant B, as `nava_app` and `nava_worker`. Neither role can insert an approved request; the worker can't approve | Leaks, forged approvals |
| **CI-10** | **A service without the gate code is refused by the trigger.** The test sends the update that today's code sends. A tenant setting that doesn't match the ticket is refused too | An unsafe rollout or rollback |
| **CI-11** | Opener disabled, removed from the team, deleted, or **no longer able to read the ticket** before the last approval: 409, nothing written, and someone else can ask | A move nobody may make |
| **CI-12** | Ask, ask again, approve, refuse, withdraw and expire, each against a save and against a late step attempt: no deadlock | PG-B1 |
| **CI-13** | A new default is published while a request is open, and the ticket is reassigned: the request stays valid. The last approval stores only the state, and the fill job still adds the default later | Voided requests, values nobody saw |
| **CI-14** | Opened at 10,000, changed to 100, the approver loads the page, changed back, approve: 412, no decision | Approving something else than what was on the screen |
| **CI-15** | The list, its count, `not_enough_approvers` and the decision agree for every pair in section 5's table, run as `nava_app` and as `nava_worker` | Four rules that drift apart |

**Speed limits**

| What | Limit | Today |
|---|---|---|
| Create, 8 clients | 50 ms p95 (unchanged) | 47.2 ms at worst. No statement is added |
| Save that changes the state | One more statement (CI-8). Its p95 is measured before and after in the task that builds the gate, trigger included | **No baseline exists** |
| `:approve`, `:refuse` | 250 ms p95 (my proposal, **unverified**), measured in the task that builds them | Not built |
| "Waiting for my approval" | 150 ms p95, as for other lists | Unknown: SP-1 |
| Its count | 50 ms p95 (my proposal), capped at "99+" | Unknown: SP-1 |

**SP-1 (`Design spike`, before the list is built).**
- **Data:** a tenant with 800,000 tickets; 10,000 live requests, 10,000 expired but still `pending`, 1 million closed; 3 excluded people per request; some already decided by the reader; one team that holds most of them.
- **Readers:** in 1, 5 and 20 teams, with narrow access rules; 8 clients; as `nava_app` with row security on. Plans are saved.
- **Measured:** a page of 50, and the count, each against its own limit.
- **A fail can change the API and the tables:** a lower cap or no count; another order, or a limit on rows examined; or the excluded people as an array on the request instead of a table. A copy of only `requester_id` isn't enough, because of section 5.
- It needs one CPU slot from the owner, so I haven't run it. The gate doesn't wait for it.

## 11. Not in this version

Named people as approvers · stand-ins and delegation · reminders, email or chat · approving from email or the customer page · customers as approvers · asking for changes instead of refusing · a reason stored with the decision (use a comment) · stages chosen by a field such as the amount (use two target states) · parallel stages · guarding leaving a state · approving a move together with field edits · changing approvers on an open request · two requests for two target states at once · a workflow joining a person's request · a second administrator for changing the rule.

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
| Approvers stored in the workflow step | A second workflow, or a person, could use easier ones |
| Send an "approve" event to today's waiting step | The signal would be the decision: no record of who, and no rule about who may |
| Extend `access_change_request` | One approver, admins only, and bound to access documents |

## 13. Risks

| # | Risk | Owner | Look again when |
|---|---|---|---|
| R1 | A tenant admin can remove the rule and then move the ticket. It is audited, but needs no second admin. The handbook says so | Security & Multi-Tenancy Reviewer | A tenant needs separation of duties from its admins |
| R2 | Enough team members exist, but too few can read the ticket. The request then waits until time runs out | Solution Architect | It happens in a pilot |
| R3 | Someone who holds an integration account's credentials can create or change a ticket with it, let a workflow ask, and approve as themselves. We know the account, not the person. **Medium.** The request shows approvers that an integration account is involved | Security & Multi-Tenancy Reviewer | Integration accounts get a named owner |
| R4 | A busy ticket can void its request again and again if `ignore_changes` is too short | UX Design Lead | More than one in five requests is asked again |
| R5 | A waiting run isn't told that its request is outdated; the ticket card and the list show it | Solution Architect | Notifications are connected |
| R6 | `request_outdated` tells an approver that something changed, perhaps a field hidden from them. Security accepts it as Low | Security & Multi-Tenancy Reviewer | A tenant treats that as confidential |
| R7 | Someone who edited the ticket, but isn't its creator, its requester or behind the request or the run, may approve it | Security & Multi-Tenancy Reviewer | A tenant asks for "nobody who touched it" |
| R8 | Staff accounts without an email or synced logins count as the same person as other staff, so they can't approve and can block others | Solution Architect | A tenant's `not_enough_approvers` comes from missing directory data |
| R9 | Someone who edits one workflow changes the rule for every workflow on that state. The step, the check and the publish dialog name them | UX Design Lead | A tenant is surprised by it |

## 14. What I checked, and what I didn't

**Ran for rev 1** on PostgreSQL 16.10 with simplified tables (script and output [`spikes/rev-1`](../../spikes/rev-1/)). Correctness only, no timings:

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

**Ran for rev 0** and still valid, because the order of ticket, run and request is the same ([`spikes/rev-0`](../../spikes/rev-0/)): two approvers at once, an edit against the last approval, stop against the approval, second use, another tenant.

**Read in the code** at `347af55b` and `fe750b63`: the pipeline's update and default-filling paths, the two-person check, run causes, signal booking, the fill job, and the wait kind on the TICK-1354 branch.

**Ran for the final text** on PostgreSQL 16.10, the same simplified tables ([`spikes/final`](../../spikes/final/)): a wrong or missing tenant setting is refused; a temporary table named `approval_guard` doesn't hide the real one; `clock_timestamp()` is refused and `now()` accepted; the people of a run include every wake-up, and one unknown row or a missing start row makes them unknown, also for the next run.

**Ran for section 18** on PostgreSQL 16.10, simplified tables ([`spikes/builder`](../../spikes/builder/)): 1,200 transactions per order, mixing the publish of both, a publish of actions, switching the workflow and a plain workflow publish. Rule first: 115 deadlocks. Workflow first: none. Two drafts with the same rule, 20 rounds: one published and one refused each time. A late error left both unpublished. A change to another part of the document was kept.

**Not verified:** anything in Temporal, the real pipeline with the gate and trigger, the "same person" condition in SQL, the cost of a state change, and SP-1.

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
| Who is excluded | One stored list and one SQL condition for all four uses (SEC-B1, SEC-B5, SP-1) |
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

## 18. In the workflow builder and the run view

**Why:** the owner asked to "make this approval part of the workflow" so that people "can see whole picture". Rev 2 had the approvers in an editor of their own, and the step named only a target state.

**What stays:** one rule per guarded state, and the gate and the trigger for every path.

### What is stored where

| Place | Holds | Used for |
|---|---|---|
| Actions document, `approvals.<state>` | The rule in force | The gate, asking, the step, the record type's page |
| `workflow_drafts.approvals` | Per state: `{"rule": …, "base": …}`. `base` is the rule the edit started from, `null` for none | Only until the draft is published or discarded |
| The published workflow | `"to_state": "approved"` and the four ways out. **No rule** | The run |
| `approval_request.rule` | The rule when asked | Deciding, and the run page |

The column is `jsonb`, an object, at most 64 KB. It changes the draft's `version`, so the draft's `ETag` covers it. `PUT …/draft` replaces the whole draft, so leaving `approvals` out removes the proposed rule. Drafts aren't audited; the publish writes both audit entries.

### The form

`GET /workflow-step-types` describes the new step with one new kind of form part, `approval_rule`, tied to the field `to_state`. It edits the draft's `approvals`, not the step. It works in the outline too, by keyboard (ADR-024 D3).

`GET /entity-types/{key}/approval-rules` (tenant administrators) returns what the step and the record type's page need: per state the rule in force with the team names, the published workflows that ask for it, and the drafts that propose another rule, with who saved them last. It finds the workflows by reading the current versions of that record type, as the report of `PUT …/actions` does.

### Checking a draft

| Code | Kind | When |
|---|---|---|
| `no_approval_rule` | Problem | An approval step's state has neither a rule in force nor a proposed one |
| `approval_rule_without_step` | Problem | A proposed rule for a state that no approval step of this draft names |
| Codes of the actions document | Problem | At `/approvals/<state>/…`; the builder shows them on the step. A problem in another part of the document, for example a deleted team in a routing rule, names that part |
| `approval_rule_shared` | Warning | Other workflows ask for this state. Names them |
| `approval_rule_refuses` | Warning | A workflow writes this state with `update_record` and would be refused from now on. Names it |
| `approval_requests_outdated` | Warning | Open requests this change voids (D5), as a number, at most "100+" |
| `approval_rule_stays` | Warning | The published version had an approval step for a state and this draft doesn't. The rule stays in force |

The answer also has the old and the new rule per state. Nothing is written. The number counts requests on tickets the administrator may be unable to read. It names none of them.

### Publishing

`POST …/draft:publish` gets the optional `approval_states`: the states whose rule changes. If that isn't exactly the list in the draft: 422 `approval_rule_unconfirmed`. One tenant transaction:

1. Claim the key and check that the caller is a tenant administrator, as today. Refuse a proposed rule through a host application.
2. Lock the draft and compare its `ETag`, as today.
3. If the draft has an approval step: lock the record type (`actionstore.Lock`), **before** the workflow's own check, which may take a weaker lock on the same row.
4. In a statement of its own, read the newest actions document. For each proposed rule compare `base` with the rule in force, as `jsonb`. Different: 409 `approval_rule_changed`, with the rule in force.
5. Put each proposed rule at `approvals.<state>`. Every other part keeps its values, and its numbers as written. If the type has no actions document yet, create one with only `approvals`. If the result equals the document in force, skip step 7.
6. Check and write the workflow version, as today.
7. `actionstore.Publish`: checks the whole document, writes the version, `approval_guard` and the audit entry.
8. Delete the draft and complete the key.

Any error rolls everything back, and the draft is still there. If two drafts change the same rule, the second publish gets the 409. The builder then shows both rules, and the administrator chooses.

**Why the workflow comes before the rule:** both writes end with an audit entry, which locks the tenant's audit chain. Switching a workflow on or off locks the workflow and then the chain. With the rule first, the publish would hold the chain and wait for the workflow: a deadlock (section 14).

**`PUT /workflow-definitions/{key}`,** the publish without a draft, can't carry a rule. It checks `no_approval_rule` only.

**Removing a rule** is possible only with `PUT …/actions`. Its report names the workflows whose approval step would then have no rule. A run that reaches such a step leaves by `on_error`.

### Who may do it

The same right as today on both sides: tenant administrator. SEC-B4 on this route:

| Through a host application | Answer |
|---|---|
| Save a draft that has a proposed rule, or that gets, changes or loses one | 403, nothing written |
| Check or publish a draft that has one | 403, nothing written |
| Discard such a draft | Allowed. No rule changes |
| Save or publish a draft without one | As today. An approval step then uses the rule in force |

The check uses `embedding.FromContext`, as the other refusals of this kind do. Today the workflow routes don't look at it at all.

### The run page

An approval step in `GET /workflow-runs/{id}` gets the member `approval`: `state`, `to_state`, `stages` (team name, how many are needed, decisions with name and time), `waiting_for` (stage, team name, how many are missing), `expires_at`, `needs_asking_again`, and `asked` (how often). It comes from the newest request of this run and step. The request is found through the ticket's index, so no index is added.

- **Hidden steps:** the member is left out with the step. For ADR-024 D8 the step declares the field `state`. Its way out depends on people's decisions and on "has anything changed?", which R6 already accepts.
- **The ticket card** says "asked by a workflow". It names the workflow and links to the run only for those who may see that run.
- **No names of people who could still decide.** Membership changes, we don't check who can read the ticket (R2), and the gaps would show who is excluded. Team and number are always right.

### Tests

| # | Test | It catches |
|---|---|---|
| **CI-16** | An error after either write publishes neither and keeps the draft. Two drafts with the same rule at once: one 201, one 409. Another part changed since: kept. The same key twice: one version of each. Run against a publish of actions and a switch: no deadlock | Half a publish |
| **CI-17** | Each row of the table above, and 200 for the same administrator in our own application | SEC-B4 on a new route |
| **CI-18** | Each code of the check; `approval_states` missing, too short, too long | A rule changed unseen |
| **CI-19** | The published workflow's body holds no rule. After the rule changes, an old version's step shows the new rule, and a run that asked before shows the old one | A second copy |
| **CI-20** | The run page for a tenant administrator, an auditor, staff, a customer and another tenant; with a hidden step; after asking again. No answer names a member who hasn't decided | Leaks through the run page |

### Order

The column ships in release 1. An older process ignores it and can't publish a draft with an approval step, because it doesn't know that step. Everything else ships in release 2, together with the step.
