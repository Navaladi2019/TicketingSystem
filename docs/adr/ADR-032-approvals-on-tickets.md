---
type: adr
id: ADR-032
title: "Approvals on tickets: a guarded state opens only with an approved request, and the last approval moves the ticket"
status: ACCEPTED
date: 2027-01-01
accepted: 2027-01-01 (Solution Architect verdict, TICK-1997, PR #1675)
issue: TICK-1997
rfc: "RFC-066 final text (docs/adr/ADR-032/rfc/RFC-066-approvals-on-tickets.md; rev 0 and rev 1 in rfc/rev-0/ and rfc/rev-1/)"
supersedes: none
amends: "ADR-019-A3 (new part `approvals`); ADR-024 D9, D14, D15; ADR-010-A6 A6-5; ADR-012 D11; ADR-004 (new audit subject); ADR-022 (four more tables)"
evidence: "docs/adr/ADR-032/spikes/ (PostgreSQL 16.10, simplified tables); docs/adr/ADR-032/critique/"
deciders: "Solution Architect (author); Technical Architect, Postgres & Data Modeling Specialist (round 1 CHANGES, re-check APPROVE); Security & Multi-Tenancy Reviewer (re-check CHANGES, with three texts that resolve it); CTO (ruled to take the three texts as written)"
---

# ADR-032: Approvals on tickets

**Status: ACCEPTED, 2027-01-01,** by the Solution Architect, after the CTO's check and the comprehension check. The Technical Architect and the Postgres specialist approve. Security's last three points are resolved by the texts quoted below. Nothing is built yet.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1 to I9 ("Invariants", below).

**What changes:** an administrator can say that a kind of ticket needs approval before it enters a certain state, and which teams must approve. Nobody and nothing can move the ticket there without it. When the last approver says yes, the ticket moves by itself.
**Why:** companies need approvals for requests, purchases and loans. Today an automated series of steps can only wait for an event called "approve" that nothing ever sends.
**What you'll see when it's done:** you ask for approval on a purchase request. Two people in Finance see it in their list and approve. The ticket becomes "approved", and its history says who decided. If someone changes the amount before that, the approvals given so far no longer count.

**Codes used below**
- **Guarded state** = a state that needs approval. **Request** = one ask for approval of one move. **Stage** = one team and how many of its members must approve. **Opener** = who asked. **Requester** = the person the ticket is for, an ordinary field that can be changed. **Creator** = who created the ticket.
- **Pipeline** = `internal/records/pipeline`, the one piece of code that saves tickets. **Gate** = this decision's check in it. **Actions document** = one JSON document per record type with its named actions and routing rules ([ADR-019-A3](ADR-019-A3-actions-on-the-record-type.md)).
- **Run** = one execution of a workflow. **`workflow_cause`** = one row per start or wake-up of a run. **Signal** = the message that wakes a run. **`NextStep`** = the worker's code that picks a run's next step. **`on_error`** and similar names = a step's ways out. **App step**, **AI step** = a workflow step that calls an installed app, or asks an AI agent; its **suggestion** is a change that a person accepts or rejects. **`record_changed`** = the event "the ticket was saved", the only one that is ever sent. **Temporal** = the engine that executes runs.
- **`DecideTransition`**, **`CanRead`** = today's checks that a person may move, or read, a ticket. **Host application** = another company's page that shows our tickets with our script. **`nava_app`**, **`nava_worker`** = the database roles of the API and of the worker. **Row security** = PostgreSQL's rule that a role sees only its tenant's rows. **`principals`** = our table of accounts; `federated_links` = the logins of an account at its company. **Share** = a right to one ticket, given to one person or team. **Publish** = an administrator puts a new version of the actions document or of a workflow into use. **Version** of a ticket = a number that goes up by 1 with every save.
- [**ADR-009**](ADR-009-schema-version-backfill.md) = the job that fills new default values into existing tickets. [**ADR-012-E5**](ADR-012-E5-deadlines-and-retry-spacing.md) = waits with a stored end, and the check of running workers. [**ADR-024**](ADR-024-workflow-builder-and-run-view.md) = the workflow builder; its [**E3**](ADR-024-E3-a-repeated-walk-keeps-its-first-answer.md) = a repeated step keeps its first answer.
- **D*n*** = a decision here. **CI-*n*** = a test in the RFC. **R*n*** = a risk. **SP-1** = an open measurement. **SEC-B1**, **B2**, **B5** = Security's three points.

**What is normative.** This file holds the decisions. For everything it leaves out (columns, routes, error codes, tests, order of steps), the final text of [RFC-066](ADR-032/rfc/RFC-066-approvals-on-tickets.md) is binding. If the two differ, this file wins.

## Decision

| # | Decision |
|---|---|
| **D1 · the gate** | In `Pipeline.update`, after the checks on the caller's rights: a change into a guarded state is refused with 409 `approval_required`, whoever or whatever makes it. It costs one read, only when the state changes. |
| **D2 · the rule** | New part `approvals` of the actions document: per guarded state, 1 to 5 stages in order, a time limit for the whole request (1 hour to 30 days, 7 days if not set), and fields whose changes don't matter. The state in which tickets start can't be guarded, and a ticket can't be created in any other. A publish that changes the rule through a host application is refused with 403. |
| **D3 · the last approval moves the ticket** | One transaction stores the decision, closes the request and moves the ticket. The pipeline reads the approved request itself. The move changes the state and nothing else, and stores no default values. The opener is checked again at that moment: see SEC-B2. |
| **D4 · a decision is a row** | One per person and request, never changed. One refusal ends the request. A person counts once, also if they are in two of its teams. |
| **D5 · what voids a request** | Any change of the ticket, except to the state, team, assigned person and listed fields, and except a field that is new since asking and holds the current default. The database compares a hash when someone decides. `:approve` must name the ticket version the approver saw: 412 if it is old. |
| **D6 · who may approve** | Staff in the current stage's team, in our own application, who can read the ticket. Never an **excluded person** or the same person under another account: see SEC-B1 and "Same person". |
| **D7 · one open request per ticket** | Enforced by a unique index. A dead request (expired, outdated, run ended, opener can't move it) is replaced when someone asks again. |
| **D8 · the workflow step** | `request_approval` asks and waits, with four required ways out: approved, refused, time up, error. A withdrawn request leaves by error. While a request is outdated, the run keeps waiting until someone asks again or time is up. A signal or the timer only wakes the run; the row decides. If a person's request is already open, it leaves by `on_error`. |
| **D9 · "Wait for an event"** | Publish accepts only `record_changed`. This can ship alone. |
| **D10 · finding out** | A list "Waiting for my approval" with a count, and a card on the ticket. No message is sent. |
| **D11 · the database refuses too** | A trigger on `records` refuses a change into a state listed in the new table `approval_guard`, unless the approved request is there. So an old or rolled-back API process can't let a move through. |
| **D12 · asking again** | One transaction: lock the ticket, the run, the old request; replace the request; keep its excluded people, its run and its signal; wake the run, which reads the new deadline. |

### Who can't approve (SEC-B1)

The requester, the creator, the opener, everyone excluded on a replaced request, and the people behind the run. They are stored with the request in `approval_excluded`. The opener must be a person, not an integration account (a program's login).

> For a workflow's request, the people in **every** `workflow_cause` row of the run are excluded, not only the first and the latest. Another run's change, and a retry, copy the people from all rows of that earlier run. If any row is NULL, or the run's start row is gone, the step leaves by `on_error`.
>
> A signal that only reports a result (an approval request that closed or was replaced, an app step, an AI step that no person decided) stores an empty list. If a person accepted or rejected an AI suggestion, that person is stored.

The list is the new column `workflow_cause.people`. **An empty list means "nobody"; NULL means "not known",** and one NULL makes a run's whole list unknown. Joining lists must keep that: in PostgreSQL `'{a}' || NULL` gives `{a}`, so the query writes NULL if any part is NULL.

**Rows written before release 1 are NULL and stay NULL.** So a run that such a run started or woke, or that retries it, has unknown people too, and so on down the chain. Its `request_approval` leaves by `on_error` and the ticket doesn't move. A person can then ask on the ticket, or make a change that starts a new run. This ends once those old runs have ended. An API process older than release 1 writes such rows as well.

### The opener at the last approval (SEC-B2)

> … a person, enabled, not deleted, **`CanRead` and** `DecideTransition` both say yes, on the ticket's current row with the opener's own shares.

Otherwise: 409 `opener_cannot_move`, nothing is written, and someone else can ask. A workflow's request has no opener.

### Same person (SEC-B5)

| Excluded account | Same person as the approver if |
|---|---|
| Staff | Same email or a login in common. Missing ones count as the same |
| Customer | Same email, or none stored |
| Integration account | Same email, if it has one. Without one it isn't the same person, but the account itself stays excluded. **The request shows approvers when an integration account created the ticket or is behind the run** |

Emails are compared without case and surrounding spaces, for every kind of account. **If an excluded customer has no stored email, or an excluded staff member no stored email or logins, nobody can approve.** Asking is then refused with `not_enough_approvers`. That is intended: we can't rule out that it is the same person. One SQL condition serves the decision, the check for enough approvers, the list and its count.

> `nava_worker` may also read `principals.enabled`, `email` and `federated_links`, for the "same person" condition only. Never `keycloak_user_id`. These values don't go into Temporal, logs or errors.

### The trigger (D11)

- **Tenant first:** it raises an error if `current_setting('app.tenant_id', true)` is missing or isn't the ticket's tenant. Row security would return no rows and make the guard look empty. `approval_guard` has the same row-security condition as `records`.
- **Its proof** is a request that is approved, for this ticket, from this state, to this state and for exactly this version, with `closed_at = now()`. The last approval writes that version itself, as the ticket's version at that moment plus 1, so an earlier reassignment does no harm. The close must therefore write `now()`, the transaction's time.
- **It runs with the caller's rights,** sets `search_path = pg_catalog, public` and names its tables with the schema.
- **It protects against old code, not against wrong new code:** code running as `nava_app` could write an approved request. Two tests cover that: CI-4 tries an approval twice, for another ticket, another state and in a later transaction, and another fails if any code but the approvals package passes a request to the pipeline.

### Tables, locks and signals

- **Four new tables:** `approval_request`, `approval_decision`, `approval_excluded`, `approval_guard`. All have forced row security and the tenant in every key and foreign key, also the one from `approval_guard` to `entity_definitions`. Both roles may insert only `pending` requests; the worker can never write `approved` or `refused`.
- **Lock order for every writer:** ticket, run, request. The API locks the ticket `FOR UPDATE`, `NextStep` locks it `FOR SHARE`.
- **Each approval signal has its own `dedupe_key`,** from the request's id and what happened. Today's key, run plus ticket version, would drop a second signal at the same version.
- **`ApprovalWaitState`,** the worker's read of a waiting request, needs a rule in `internal/workerguard/results.go`. That code lets only listed kinds of results into Temporal's history, and would hold back the answer (the outcome, and `due_at` = when the wait ends).

### Order of work

1. **Release 1:** tables, trigger, gate, `workflow_cause.people`, the wait. Publish still refuses `approvals`.
2. **Release 2:** publishing, routes, and the step behind ADR-012-E5's check of running workers. ADR-024-E3 ships before or with the step.
3. **SP-1, an open `Design spike`, before the approvals list is built.** It measures the list and its count with 800,000 tickets and 10,000 open requests. The limits are 150 ms p95 for a page of the list and 50 ms p95 for the count. A miss can change the API or the tables. If release 1 has shipped the tables by then, that means one more migration. **It needs a CPU slot from the owner** and hasn't run. The gate doesn't wait for it.

## Consequences

- Creates, and saves that keep the state, get no extra statement. A state change gets one read and the trigger's lookup. That cost is **unmeasured**; the task that builds the gate measures before and after.
- Other fields must be saved before asking. A save that changes them together with the guarded move is refused like any other without approval.
- The handbook must say that approvals don't protect a tenant from its own administrators.

## API test scenarios

The full list per status is in the RFC, section 10. For every route: another tenant's id is 404, invalid input writes nothing, a repeated `Idempotency-Key` writes once, and an unreadable ticket is 404 before anything about its request.

| Operation | Scenarios |
|---|---|
| `POST` and `GET /records/{entity}/{id}/approval-requests` | 201, 200; 403 may not move it, not a person, or a customer; 409 for an open request, a state without a rule, or too few approvers; 412, 428 |
| `GET /approval-requests`, `…/count` | 200, only what the caller can read and, for "to decide", may decide |
| `POST /approval-requests/{id}:approve`, `:refuse`, `:withdraw` | 200; 403 same person, not in the team, host application; 409 closed, expired, outdated, run ended, opener can't move it; approve: 412, 428 |
| `PUT /entity-types/{key}/actions` | Changing `approvals`: 403 through a host application, 200 through our own |
| `PATCH` record, `POST …/transitions`, `POST …/actions/{key}` | 409 `approval_required`, nothing written |

**Tests that came with the reviews** (all of CI-1 to CI-15 are in the RFC, section 10):

| Test | Case |
|---|---|
| **CI-5** (SEC-B1) | Mallory sets the amount, which wakes the run; Carol's later change wakes it again; Mallory can't approve. An app step right before the approval. Two approval steps in one run. One NULL row, also in the run that started this one |
| **CI-6** | Someone asks again, then an approver refuses at the same ticket version: the run wakes both times |
| **CI-10** | The update that today's code sends is refused by the trigger; so is one with a tenant setting that doesn't match |
| **CI-11** (SEC-B2) | The opener disabled, removed from the team, deleted, or no longer able to read the ticket |
| **CI-15** (SEC-B5) | The "same person" condition gives the same answers as `nava_app` and as `nava_worker`, in all four places |

## Invariants

All hold. Details: RFC section 9.

- **I1 to I3** (tenant wall, verified tenant, least rights): the tenant is in every key, and no role is added. The worker reads three more columns, inside its tenant.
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

† the author's rating; the others are Security's. R2, R4, R5 and R8 concern availability only and are in the RFC, section 13.

## Rejected options

| Option | Why |
|---|---|
| The gate in the transition rule or in the workflow | An ordinary edit gets around it |
| Only the trigger | Its error comes last, so someone who may not move the ticket would learn about approvals |
| An operator switch, or API processes that report their release | Both miss a process that is rolled back or started later |
| A session setting as the trigger's proof | Any code can set it |
| Void on every new ticket version | Reassigning would cancel approvals |
| Approvers chosen in the workflow step | A second workflow could use easier ones |

More in the RFC, section 12.

**Dissent:** none.

## Competitive Gate (ADR-008)

[ADR-008](ADR-008-competitive-gate.md) asks of every decision whether it makes us measurably better than Salesforce, ServiceNow or Freshworks, and whether it repeats one of their known problems. "None" is a valid pass.

**Result:** PASS
1. **Axis moved:** none.
2. **Pain points:** avoids none in the register, and risks repeating none.
3. **Measured by:** not applicable, because no claim is made.
4. **Parity:** I1 to I9 unchanged.
