---
type: adr
id: ADR-032
title: "Approvals on tickets: a guarded state opens only with an approved request, and the last approval moves the ticket"
status: ACCEPTED
date: 2027-01-01
accepted: 2027-01-01 (Solution Architect verdict, TICK-1997, PR #1675)
issue: TICK-1997
rfc: "RFC-066 final text (docs/adr/ADR-032/rfc/RFC-066-approvals-on-tickets.md; revised five times; earlier versions in rfc/rev-0/ to rfc/rev-3/)"
supersedes: none
amends: "ADR-019-A3 (new part `approvals`); ADR-024 D9, D14, D15; ADR-010-A6 A6-5; ADR-012 D11; ADR-004 (new audit subject); ADR-022 (six more tables); ADR-019-A1 A1-1 (the "available" switch also counts for approvals)"
evidence: "docs/adr/ADR-032/spikes/ (PostgreSQL 16.10, simplified tables; SP-1 on the real migrations); docs/adr/ADR-032/critique/"
deciders: "Solution Architect (author); Technical Architect, Postgres & Data Modeling Specialist, Security & Multi-Tenancy Reviewer (each CHANGES on the last check, with texts that resolve it, all taken word for word); CTO (took every fix; withdrew their own ruling on R10)"
---

# ADR-032: Approvals on tickets

**Status: ACCEPTED, 2027-01-01**, by the Solution Architect, after the comprehension check. The Technical Architect, Postgres and Security each asked for a last change and gave its text. The CTO took all of them, and they are in here word for word. Nothing is built yet.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1 to I9 ("Invariants", below).

**What changes:** an administrator can say that a kind of ticket needs approval before it enters a certain state, and which teams must approve. Nobody and nothing can move the ticket there without it. When the last approver says yes, the ticket moves by itself. The administrator can also have each request go to one person: in turn, or whoever has the fewest approvals waiting.
**Why:** companies need approvals for requests, purchases and loans. Today an automated series of steps can only wait for an event called "approve" that nothing ever sends.
**What you'll see when it's done:** you ask for approval on a purchase request. Two people in Finance see it in their list and approve. The ticket becomes "approved", and its history says who decided. If someone changes the amount before that, the approvals given so far no longer count.

**Codes used below**
- **Guarded state** = a state that needs approval. **Request** = one ask for approval of one move. **Stage** = one team and how many of its members must approve. **Opener** = who asked. **Requester** = the person the ticket is for, an ordinary field that can be changed. **Creator** = who created the ticket.
- **Pipeline** = `internal/records/pipeline`, the one piece of code that saves tickets. **Gate** = this decision's check in it. **Actions document** = one JSON document per record type with its named actions and routing rules ([ADR-019-A3](ADR-019-A3-actions-on-the-record-type.md)).
- **Run** = one execution of a workflow. **`workflow_cause`** = one row per start or wake-up of a run. **Signal** = the message that wakes a run. **`NextStep`** = the worker's code that picks a run's next step. **`on_error`** and similar names = a step's ways out. **App step**, **AI step** = a workflow step that calls an installed app, or asks an AI agent; its **suggestion** is a change that a person accepts or rejects. **`record_changed`** = the event "the ticket was saved", the only one that is ever sent. **Temporal** = the engine that executes runs.
- **`DecideTransition`**, **`CanRead`** = today's checks that a person may move, or read, a ticket. **Host application** = another company's page that shows our tickets with our script. **`nava_app`**, **`nava_worker`** = the database roles of the API and of the worker. **Row security** = PostgreSQL's rule that a role sees only its tenant's rows. **`principals`** = our table of accounts; `federated_links` = the logins of an account at its company. **Share** = a right to one ticket, given to one person or team. **Publish** = an administrator puts a new version of the actions document or of a workflow into use. **Version** of a ticket = a number that goes up by 1 with every save.
- [**ADR-009**](ADR-009-schema-version-backfill.md) = the job that fills new default values into existing tickets. [**ADR-012-E5**](ADR-012-E5-deadlines-and-retry-spacing.md) = waits with a stored end, and the check of running workers. [**ADR-024**](ADR-024-workflow-builder-and-run-view.md) = the workflow builder; its [**E3**](ADR-024-E3-a-repeated-walk-keeps-its-first-answer.md) = a repeated step keeps its first answer.
- **Asked person** = a team member a request is meant for first. **Pick** = choosing them. **Port** = a fixed question in our code; an **adapter** is one way to answer it. **[ADR-034](https://github.com/Navaladi2019/TicketingSystem/pull/1684)** = one main workflow per kind of ticket: a drawing in which administrators set states, moves and approval rules. An **arrow** is a move in it.
- **D*n*** = a decision here. **CI-*n*** = a test in the RFC. **R*n*** = a risk. **SP-1** = the speed test of the approvals list. **SEC-B1**, **B2**, **B5** = Security's three points.

**What is normative.** This file holds the decisions. For everything it leaves out (columns, routes, error codes, tests, order of steps), the final text of [RFC-066](ADR-032/rfc/RFC-066-approvals-on-tickets.md) is binding. If the two differ, this file wins.

## Decision

| # | Decision |
|---|---|
| **D1 · the gate** | In `Pipeline.update`, after the checks on the caller's rights: a change into a guarded state is refused with 409 `approval_required`, whoever or whatever makes it. It costs one read, only when the state changes. if the record type has any approval rule, a state change then does one more small read, for D7. |
| **D2 · the rule** | New part `approvals` of the actions document: per guarded state, 1 to 5 stages in order, a time limit for the whole request (1 hour to 30 days, 7 days if not set), and fields whose changes don't matter. The state in which tickets start can't be guarded, and a ticket can't be created in any other. A publish that changes the rule through a host application is refused with 403. rules are set with `PUT /entity-types/{key}/actions` until ADR-034's drawing exists. There is no other editor. |
| **D3 · the last approval moves the ticket** | One transaction stores the decision, closes the request and moves the ticket. The pipeline reads the approved request itself. The move changes the state and nothing else, and stores no default values. The opener is checked again at that moment: see SEC-B2. |
| **D4 · a decision is a row** | One per person and request, never changed. One refusal ends the request. A person counts once, also if they are in two of its teams. |
| **D5 · what voids a request** | Any change of the ticket, except to the state, team, assigned person and listed fields, and except a field that is new since asking and holds the current default. The database compares a hash when someone decides. `:approve` must name the ticket version the approver saw: 412 if it is old. |
| **D6 · who may approve** | Staff in the current stage's team, in our own application, who can read the ticket. Never an **excluded person** or the same person under another account: see SEC-B1 and "Same person". |
| **D7 · one open request per ticket** | Enforced by a unique index. A dead request (expired, outdated, run ended, opener can't move it) is replaced when someone asks again. **When the ticket leaves the state it was asked in, the request ends for good** (`moved_away`), in the same save. If the ticket comes back, someone must ask again. |
| **D8 · the workflow step** | `request_approval` asks and waits, with four required ways out: approved, refused, time up, error. A withdrawn request leaves by error. While a request is outdated, the run keeps waiting until someone asks again or time is up. A signal or the timer only wakes the run; the row decides. If a person's request is already open, it leaves by `on_error`. the step names the state the ticket must be in when it asks. If the ticket has already moved on, it doesn't ask and leaves by `on_error`. So does a run whose request was replaced by another run's or ended by a move, never by `on_timeout`. If a person asks again, the run keeps waiting (D12). |
| **D9 · "Wait for an event"** | Publish accepts only `record_changed`. This can ship alone. |
| **D10 · finding out** | A list "Waiting for my approval" with a count, and a card on the ticket. No message is sent. **The count, and each page of the list, look at no more than 500 requests.** The menu then shows "18+". See "The list". |
| **D11 · the database refuses too** | A trigger on `records` refuses a change into a state listed in the new table `approval_guard`, unless the approved request is there. So an old or rolled-back API process can't let a move through. |
| **D12 · asking again** | One transaction: lock the ticket, the run, the old request; replace the request; keep its excluded people, its run and its signal; wake the run, which reads the new deadline. The same people are asked as before, if they still can be. |
| **D13 to D15** | Withdrawn. They put the rule into the workflow builder. [ADR-034](https://github.com/Navaladi2019/TicketingSystem/pull/1684) replaces D13 and D14: the rule is set on the arrow, and the step only shows it. D15, approvals on the run page, comes with ADR-034's part 2. |
| **D16 · who gets asked** | Each stage says who is asked first: `anyone`, `round_robin` (take turns) or `least_busy`. That decides whose list shows the request first. **It never changes who may approve (D6).** |
| **D17 · missing isn't empty** | If the record type has guarded states and the published document has no `approvals`: 422 `approvals_missing`. Removing every rule takes `"approvals": {}`. The publish report names every state in `approval_guard` that loses its rule. |
| **D18 · a changed ticket says so** | After its approval, a ticket that no longer matches says "Changed after approval". Nothing is blocked. Text below. |

### Who gets asked (D16)

```mermaid
flowchart LR
  A["A stage starts"] --> B["List who may approve:<br/>D6, and available"]
  B --> P{{"Port: who should<br/>be asked?"}}
  P --> C["anyone"]
  P --> D["round_robin:<br/>take turns"]
  P --> E["least_busy: fewest<br/>approvals waiting"]
  P -.->|later| F["the tenant's own app"]
  C --> W["The whole team sees it"]
  D --> G["Check: on the list,<br/>can read the ticket"]
  E --> G
  F -.-> G
  G -->|yes| H["Only they see it in their list.<br/>The team does after share_after"]
  G -->|"too few"| W
```

| Question | Answer |
|---|---|
| **Who can be picked?** | Everyone who could approve this stage now (D6, SEC-B1, SEC-B5), hasn't decided on this request, is switched to **available** and can read the ticket: `CanRead`, with **that person's own** shares. The stage's number is how many are picked |
| **Does the "available" switch apply?** | Yes, ADR-019-A1's switch, for both `round_robin` and `least_busy`. It only affects picking: someone who is away may still approve, and keeps what they were asked. Until S81 builds the switch, everyone counts as available |
| **What does `least_busy` count?** | A person's approvals that are waiting for them: asked, not decided, not expired, across all teams and record types. Not tickets. Equal numbers are ordered by a hash of person and request |
| **Many requests at once?** | One pick at a time per tenant, under a lock held until the request is saved. So each pick sees the one before. A pick waits at most 500 ms for the lock, then picks by `least_busy` without it, and the turn of `round_robin` doesn't move. Otherwise one busy tenant could hold up other tenants' workflows. In a test, 50 simultaneous requests gave each of 10 people exactly 5. Without the lock it was 2 to 11 |
| **Asked again, or sent twice?** | Sent twice: one request, one pick. Asked again for the same move: the same people, if they can still be picked, and the turn doesn't move on. This holds for one ticket. Someone can still influence the pick with other tickets. That gains nothing, because anyone who may approve can do so without being picked. Picking spreads work; it isn't a control against collusion. One exception: if the 500 ms wait for the pick's lock ran out, asking again on the same ticket may give another person. |
| **When does the rest of the team see it?** | In "Waiting for my approval" after `share_after`: 1 day if not set, or half the time limit if that is shorter, counted from the start of the stage. **At once** if fewer people could be picked than the stage needs. **At any time** under "My teams", where they may approve it too |
| **Next stage?** | Picked when the stage starts, in the transaction of the approval before it |

**The port returns people, "the whole team", or "later".** "Later" is for the fourth adapter, the tenant's own logic as an installed app. It answers after the request is saved, and the same check runs on its answer. No answer, or a wrong one: the whole team sees the request. So an app can't approve, can't choose someone who may not, and can't slow down a save. It is in the [list of future enhancements](../future-enhancements/README.md), with three conditions for its design, and not in this version.

### The list (SP-1)

SP-1 ran with 800,000 tickets, 10,000 open requests and 8 clients, on a machine with nothing else running (InstaBox, 4 vCPUs, 8 GB). **Everything passes.** No table, index or cap had to change since rev 4 of the RFC. Slowest p95 of 3 repeats, over all readers:

| | Limit | As first designed (one run) | Half of the requests have one person asked | Worst case: nearly all still held back |
|---|---|---|---|---|
| List, per page | 150 ms | 267 to 384 ms | **29 ms** | **39 ms** |
| Count | 50 ms | 24 to 279 ms | **29 ms** | **34 ms** |
| "My teams" | 150 ms | not measured | **24 ms** | not timed |
| `least_busy`, team of 50 | 50 ms | new | **4 ms** | **5 ms** |

- **Query order:** nearest deadline first, then access, then "already decided", then "same person".
- **The count returns `more`.** A page of the list can be short, or empty, and still have a next one.
- **The price:** someone who can't read most of their team's requests sees a low number with "+", possibly "0+".
- **Not measured:** HTTP and sign-in, more than 3 record types, a second page, `round_robin`.

### Who can't approve (SEC-B1)

The requester, the creator, the opener, the people behind the run, and those excluded before. They are stored with the request in `approval_excluded`. A new request copies the excluded people from the newest earlier request for the same ticket and target state, **however it ended**, unless it was approved. The opener must be a person, not an integration account (a program's login).

> For a workflow's request, the people in **every** `workflow_cause` row of the run are excluded, not only the first and the latest. Another run's change, and a retry, copy the people from all rows of that earlier run. If any row is NULL, or the run's start row is gone, the step leaves by `on_error`.
>
> A signal that only reports a result (an approval request that closed or was replaced, an app step, an AI step that no person decided) stores an empty list. If a person accepted or rejected an AI suggestion, that person is stored.

The list is the new column `workflow_cause.people`. **An empty list means "nobody"; NULL means "not known",** and one NULL makes a run's whole list unknown. Joining lists must keep that: in PostgreSQL `'{a}' || NULL` gives `{a}`, so the query writes NULL if any part is NULL.

**Rows written before release 1 are NULL and stay NULL.** So a run that such a run started or woke, or that retries it, has unknown people too, and so on down the chain. Its `request_approval` leaves by `on_error` and the ticket doesn't move. A person can then ask on the ticket, or make a change that starts a new run. This ends once those old runs have ended. An API process older than release 1 writes such rows as well.

### The opener at the last approval (SEC-B2)

> … a person, enabled, not deleted, **`CanRead` and** `DecideTransition` both say yes, on the ticket's current row with the opener's own shares.

Otherwise: 409 `opener_cannot_move`, nothing is written, and someone else can ask. A workflow's request has no opener. If a person asks again for it, that person becomes the opener and is checked.

### Same person (SEC-B5)

| Excluded account | Same person as the approver if |
|---|---|
| Staff | Same email or a login in common. Missing ones count as the same |
| Customer | Same email, or none stored |
| Integration account | Same email, if it has one. Without one it isn't the same person, but the account itself stays excluded. **The request shows approvers when an integration account created the ticket or is behind the run** |

Emails are compared without case and surrounding spaces, for every kind of account. **If an excluded customer has no stored email, or an excluded staff member no stored email or logins, nobody can approve.** Asking is then refused with `not_enough_approvers`. That is intended: we can't rule out that it is the same person. One SQL condition serves the decision, the check for enough approvers, the list, its count and the pick.

> `nava_worker` may also read `principals.enabled`, `email` and `federated_links`, for the "same person" condition only. Never `keycloak_user_id`. These values don't go into Temporal, logs or errors.

### When the ticket changes after its approval (D18)

> **An approval shows when it no longer matches the ticket.** When someone opens the ticket's approvals, the newest approved request is compared with the ticket's current content, using the hash and the rules of D5. If they differ, the answer has `changed_since_approval: true`, and the ticket card says "Changed after approval" beside the approvers' names. This holds in every later state and for every kind of save, also by a workflow. It names no field. It is worked out when read, so no save gets slower.
>
> If publish would warn `editable_after_approval` for a state, approvers see "This ticket can still be changed after approval" before they decide. Publishing access rules runs the same check and returns the same warning.

### The trigger (D11)

**One function for two checks.** ADR-034 D5 later adds its check of the arrow to this function, so it is called `records_state_guard`. Each refusal has an SQLSTATE of its own. "Not approved" becomes 409 `approval_required`.

**The checks run in a fixed order,** so the same save always gets the same error: tenant, closed arrow (403), arrow not checked (retryable), not approved (409). The two in the middle come with ADR-034. **"Retryable" must be answered with a 5xx,** for example 503: the idempotency layer stores every answer below 500 (`internal/platform/idempotency/idempotency.go:626`), so a 409 would be given back for 24 hours to a client that repeats its request with the same key.

- **Tenant first:** it raises an error if `current_setting('app.tenant_id', true)` is missing or isn't the ticket's tenant. Row security would return no rows and make the guard look empty. `approval_guard` has the same row-security condition as `records`.
- **Its proof** is a request that is approved, for this ticket, from this state, to this state and for exactly this version, with `closed_at = now()`. The version must be exactly 1 higher than before. The last approval writes that version itself, as the ticket's version at that moment plus 1, so an earlier reassignment does no harm. The close must therefore write `now()`, the transaction's time.
- **It runs with the caller's rights,** sets `search_path = pg_catalog, public` and names its tables with the schema.
- **It protects against old code, not against wrong new code:** code running as `nava_app` could write an approved request. Two tests cover that: CI-4 tries an approval twice, for another ticket, another state and in a later transaction, and another fails if any code but the approvals package passes a request to the pipeline.

### Tables, locks and signals

- **Six new tables:** `approval_request`, `approval_decision`, `approval_excluded`, `approval_guard`, and `approval_asked` (who was asked, per stage) and `approval_turn` (whose turn it was last). All have forced row security and the tenant in every key and foreign key, also the one from `approval_guard` to `entity_definitions`. Both roles may insert only `pending` requests; the worker can never write `approved` or `refused`.
- **Lock order for every writer:** ticket, run, request, then the pick. The API and `NextStep` both lock the ticket `FOR UPDATE` before any run. A save that ends a request locks the ticket `FOR UPDATE` before the run.
- **Each approval signal has its own `dedupe_key`,** from the request's id and what happened. Today's key, run plus ticket version, would drop a second signal at the same version.
- **`ApprovalWaitState`,** the worker's read of a waiting request, needs a rule in `internal/workerguard/results.go`. That code lets only listed kinds of results into Temporal's history, and would hold back the answer (the outcome, and `due_at` = when the wait ends).
- **Two arrows with different rules, later:** other approvers per arrow need no change to these tables, because a request stores both states and a copy of its rule. "No approval on this arrow" needs one column on ADR-034's `move_guard`.
- **Missing isn't empty (D17).** This can really happen: a rolled-back process, or an outdated client, publishes a document without `approvals`. The guard's rows stay, but the next unrelated publish would have deleted them. So publish compares with the rows in `approval_guard` as well as with the newest document. A host application gets 403 if either comparison shows a change. While the newest document has no rule for a guarded state, nobody can ask and nobody gets through, until an administrator publishes again.

### Order of work

1. **Release 1:** tables, trigger, gate, `workflow_cause.people`, the wait. Publish still refuses `approvals`.
2. **Release 2:** publishing, routes, who gets asked, and the step behind ADR-012-E5's check of running workers. ADR-024-E3 ships before or with the step.
3. **Not here:** screens for setting rules. They come with ADR-034.

## Consequences

- Creates, and saves that keep the state, get no extra statement. A state change gets one read and the trigger's lookup, and one more read if the type has approval rules. That cost is **unmeasured**; the task that builds the gate measures before and after.
- Other fields must be saved before asking. A save that changes them together with the guarded move is refused like any other without approval.
- Publish warns (`editable_after_approval`) if the access rules may let someone edit, in the guarded state, a field that an approval depends on. If it can't tell, it warns too. Publishing access rules does the same (D18).
- The handbook must say that approvals don't protect a tenant from its own administrators.

## API test scenarios

The full list per status is in the RFC, section 10. For every route: another tenant's id is 404, invalid input writes nothing, a repeated `Idempotency-Key` writes once, and an unreadable ticket is 404 before anything about its request.

| Operation | Scenarios |
|---|---|
| `POST` and `GET /records/{entity}/{id}/approval-requests` | 201, 200, with `changed_since_approval` once one is approved; 403 may not move it, not a person, or a customer; 409 for an open request, a state without a rule, or too few approvers; 412, 428 |
| `GET /approval-requests`, `…/count` | 200, only what the caller can read. `to_decide`: only what they may decide and were asked, or the whole team was. `my_teams`: also what a colleague was asked. `more`, and an empty page with a next one |
| `POST /approval-requests/{id}:approve`, `:refuse`, `:withdraw` | 200; 403 same person, not in the team, host application; 409 closed, expired, outdated, run ended, opener can't move it; approve: 412, 428 |
| `PUT /entity-types/{key}/actions` | Changing `approvals`: 403 through a host application, 200 through our own. 422 `approvals_missing`; 200 with `"approvals": {}`. 422 for an unknown `ask`, or a `share_after` that isn't shorter than the time limit |
| `PUT /entity-types/{key}/access`, and the approval of an access change | 200, with the warning `editable_after_approval` if it applies |
| `PATCH` record, `POST …/transitions`, `POST …/actions/{key}` | 409 `approval_required`, nothing written |

**Tests that came with the reviews** (all of CI-1 to CI-20 are in the RFC, section 10):

| Test | Case |
|---|---|
| **CI-5** (SEC-B1) | Mallory sets the amount, which wakes the run; Carol's later change wakes it again; Mallory can't approve. An app step right before the approval. Two approval steps in one run. One NULL row, also in the run that started this one |
| **CI-6** | Someone asks again, then an approver refuses at the same ticket version: the run wakes both times |
| **CI-10** | The update that today's code sends is refused by the trigger; so is one with a tenant setting that doesn't match. Run again after ADR-034's migration replaces the function |
| **CI-12** | No deadlock: a save that moves the ticket away, against a late attempt of an earlier step of the waiting run: no deadlock. Two runs on one ticket, where one replaces the other's request while that run expires it: no deadlock. |
| **CI-11** (SEC-B2) | The opener disabled, removed from the team, deleted, or no longer able to read the ticket |
| **CI-15** (SEC-B5) | The "same person" condition gives the same answers as `nava_app` and as `nava_worker`, in all five places |
| **CI-16** (D16) | 50 requests at once, 10 equally busy people: 5 each, for both ways of picking. Someone excluded, away or unable to read the ticket is never picked; reading is checked with that person's own shares. Asked again: the same person. A colleague approves before `share_after`: accepted |
| **CI-17** (D17) | An old process publishes without `approvals`, then a new one does, also through a host application: 422 or 403, and the guard's rows are still there. `{}` removes them. Publishing one of two rules: the report names the state that loses its rule |
| **CI-18** (D7) | The ticket leaves and comes back: the old request is ended, its run leaves by `on_error`, and a new one can be asked. People excluded on the old one stay excluded, also if it expired or was refused |
| **CI-19** (D8) | A run starts after the ticket has moved on: no request. A request was replaced by another run's, and then time is up: `on_error` |
| **CI-20** (D18) | 400 is approved, then set to 10,000 in the guarded state, in the next state, and by a workflow: `changed_since_approval` is true each time. Reassigned, or only a field from `ignore_changes` edited: false. An access rule published later that opens the field: the warning appears. |

## Invariants

All hold. Details: RFC section 9.

- **I1 to I3** (tenant wall, verified tenant, least rights): the tenant is in every key, and no role is added. The worker reads three more columns, inside its tenant. Nobody gets a right by being asked.
- **I4, I7** (one write path, safe to repeat): every move goes through the pipeline, and an approval works once.
- **I5, I8** (access rules, AI and contracts): approving is a right that only D2's rule gives. AI can't approve.
- **I6, I9** (workflows, chains): signals go through the outbox. Recorded runs don't contain the new step, so they replay unchanged.

## Risks and residuals

| # | Residual | Rating | Owner | Revisit trigger |
|---|---|---|---|---|
| **R1** | A tenant's administrator can remove the rule and then move the ticket. It is logged | Accepted for this version | Security & Multi-Tenancy Reviewer | A tenant needs separation from its own administrators |
| **R3** | Someone who holds an integration account's credentials can create or change a ticket with it and approve as themselves | Medium | Security & Multi-Tenancy Reviewer | Integration accounts get a named owner |
| **R6** | An approver learns that something changed, perhaps a hidden field | Low | Security & Multi-Tenancy Reviewer | A tenant treats that as confidential |
| **R7** | Someone who edited the ticket, but isn't an excluded person, may approve it | Low † | Security & Multi-Tenancy Reviewer | A tenant asks for "nobody who touched it" |
| **R10** | After the approval someone may still change the ticket. It isn't prevented, but the ticket shows it. An administrator can prevent it with access rules. A workflow or an app that acts on an approved ticket doesn't check it. Medium. Look again before conditions ship (ADR-034, part 3), or before a workflow or app places orders or pays from an approved ticket. | Medium | Security & Multi-Tenancy Reviewer | As stated in the text |
| **R11** | "Waiting for my approval" can show too low a number with "+", even "0+", to someone who can't read most of their team's requests. The list still has them, on later pages | Low † | Solution Architect | A tenant reports it |
| **R12** | Someone who asks often could guess from the picks who has fewer approvals waiting. The numbers are never shown | Low | Security & Multi-Tenancy Reviewer | A tenant treats workload as confidential |

† the author's rating; the others are Security's. R2, R4, R5 and R8 concern availability only and are in the RFC, section 13. R9 was withdrawn with rev 3.

## Rejected options

| Option | Why |
|---|---|
| The gate in the transition rule or in the workflow | An ordinary edit gets around it |
| Only the trigger | Its error comes last, so someone who may not move the ticket would learn about approvals |
| An operator switch, or API processes that report their release | Both miss a process that is rolled back or started later |
| A session setting as the trigger's proof | Any code can set it |
| Void on every new ticket version | Reassigning would cancel approvals |
| Approvers chosen in the workflow step | A second workflow could use easier ones |
| Only the asked person may approve | One absence stops the ticket. It would also make the pick a right, which a tenant's app would then hand out |
| Hide the request from the team for good, or hand it over with a timer | The first stops on an absence, the second needs a job. `share_after` is only compared when the list is read |
| `least_busy` counts tickets, as `least_open` in ADR-019 does | Someone with few tickets can have many approvals waiting |
| Pick without a lock, as ADR-019-A1 accepts for tickets | 2 to 11 requests per person in our test instead of 5. Approvals are rare enough for a lock |
| A lock on every ticket after its approval (R10) | It also stops ordinary edits, such as adding the order number |
| Only a warning to the administrator (R10) | The approver, and whoever acts on the approval, would never see it. Security overruled it |

More in the RFC, section 12.

**Dissent:** none.

## Competitive Gate (ADR-008)

[ADR-008](ADR-008-competitive-gate.md) asks of every decision whether it makes us measurably better than Salesforce, ServiceNow or Freshworks, and whether it repeats one of their known problems. "None" is a valid pass.

**Result:** PASS
1. **Axis moved:** none.
2. **Pain points:** avoids none in the register, and risks repeating none.
3. **Measured by:** not applicable, because no claim is made.
4. **Parity:** I1 to I9 unchanged.
