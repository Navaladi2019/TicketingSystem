---
type: plan
id: PLAN-019
title: Implementing ADR-019 (one shared model for workflows, assignment and AI, and workflows that start on a date)
adr: "[[ADR-019-tenant-ontology]] (ACCEPTED 2026-12-15, TICK-1558; PR #1303)"
issue: TICK-1564
status: APPROVED (2026-12-15, PLAN VERDICT by the Solution Architect on TICK-1564)
date: 2026-12-15
owner: Technical Lead
---

# PLAN-019: ADR-019, the customer's own model and date starts

## Summary

**What ships:** six stories and one speed test under the feature TICK-1565. Two more, S83 and S84 (typed links), are postponed (D-19-11). Phase 1 is planned in full: a workflow can start on a date, and only when a condition is true. The later stories name their tasks; those are written in full just before each story starts.

| Phase | Item | Issue | What people get | Starts after |
|---|---|---|---|---|
| 1 | P19-01 | TICK-1574 | Nothing yet: the format, and the Temporal server image that must ship first | approval |
| 1 | S77 | TICK-1566 | Nothing yet: the hourly check works, publish refuses it | S53 and P19-01 merged |
| 1 | S78 | TICK-1567 | Publish a workflow that starts "30 days before the end date" | S77 **deployed** |
| — | SP-2 | TICK-1583 | The answer to "is it fast enough at 800,000 records?" | approval, then a CPU slot |
| 2 | S79 | TICK-1568 | Describe record types and the actions allowed on them | S78, then D-19-3 |
| 2 | S80 | TICK-1569 | Run an action; see why a record changed | S79 |
| 3 | S81 | TICK-1570 | Nothing yet: the engine learns the two new steps | SP-2, S80 |
| 3 | S82 | TICK-1571 | Tickets go to people by a table of rules | S81 **deployed** |
| 4 | S83, **postponed** | TICK-1572 | Nothing yet: the database and services learn typed links | D-19-11's trigger, S82 |
| 4 | S84, **postponed** | TICK-1573 | Define link types; use them in actions and rules | S83 **deployed** |
| 5 | S38, S40, S42 | TICK-1331, 1333, 1335 | AI proposes a named action | the owner's go-ahead (D-19-5) |

**Phase 1 tasks:**

| Task | Issue | Role | What | Depends on |
|---|---|---|---|---|
| P19-01 | TICK-1574 | `core-dev` | Read `date.due` and `when`; publish refuses both; Temporal policy. PR into `main` | — |
| P19-02 | TICK-1575 | `postgres-dev` | Three tables, grants, the trigger check | P19-01 |
| P19-03 | TICK-1576 | `core-dev` | Check `when`; start at once when a saved date is already due | P19-02 |
| P19-04 | TICK-1577 | `core-dev` | The sweep and its chain | P19-03 |
| P19-05 | TICK-1578 | `backend-dev` | Restart route, alerts, runbook, S77 kit | P19-04 |
| P19-06 | TICK-1579 | Technical Lead | Handbook, S77 | P19-02 to P19-05 |
| P19-07 | TICK-1580 | `backend-dev` | Publish accepts both; trial run; the date field is protected | S77 |
| P19-08 | TICK-1581 | `qa` | Whole-path test, race test, S78 kit | P19-07 |
| P19-09 | TICK-1582 | Technical Lead | Handbook, S78 | P19-07, P19-08 |

**The one risk that matters most:** the sweep is a chain in which each run books the next. If a link breaks, a tenant's renewals stop and nobody sees it. So P19-04 copies the audit sealer's chain, which is already in use, and both alerts and the restart ship in S77, one release before anyone can publish a date trigger.

```mermaid
flowchart LR
  S53["S53<br/>merged"] --> S77
  A["P19-01<br/>format + server image"] --> S77["S77<br/>date engine"]
  S77 -->|deployed| S78["S78<br/>publish dates"]
  S78 --> S79["S79<br/>describe"] --> S80["S80<br/>run actions"]
  SP2["SP-2<br/>speed test"] --> S81["S81<br/>rule engine"]
  S80 --> S81 -->|deployed| S82["S82<br/>rule tables"]
  SP2 -.-> S83["S83<br/>links engine<br/>(postponed)"]
  S82 -.-> S83 -.->|deployed| S84["S84<br/>link types<br/>(postponed)"]
  S80 --> AI["S40, S42<br/>AI proposes"]
  GO["owner's<br/>go-ahead"] --> AI
```

```mermaid
gantt
  dateFormat YYYY-MM-DD
  axisFormat day %j
  title Phase 1, agent-days from approval (guesses; S53 assumed merged by day 4)
  section Into main
  P19-01 :a, 2026-01-01, 3d
  section S77
  P19-02 :b, after a, 2d
  P19-03 :c, after b, 3d
  P19-04 :d, after c, 4d
  P19-05 :e, after d, 3d
  P19-06 and acceptance :f, after e, 1d
  section S78
  P19-07 :g, after f, 3d
  P19-08 :h, after g, 2d
  P19-09 and acceptance :i, after h, 1d
  section Speed test
  SP-2 prepare :s, 2026-01-01, 3d
```

**Estimate:** phase 1 takes 18 to 25 days, counting one review round per task. Phases 2 to 4 take another 50 to 75; that still counts the postponed S83 and S84, so the work that ships now takes less. Both are guesses; the second is the weaker one, because SP-2 can change the tables. The critical path of phase 1 is every task in a row: each needs the one before.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-19-1** | **Every new step or trigger is two stories** (D14): one that reads it and refuses to publish it, one that publishes it. The second one's PR into `main` waits until the first is deployed. **Exception while no installation exists** (ruling on TICK-1567): D14 protects a rollback, and with no installation there is no older release to go back to and nothing stored, so the second story may merge without the first being deployed. This covers S78 and S81 to S82, and ends when the first installation exists. Before S79's document has links, rule sets or side effects that aren't built, publish refuses them with `not_available`. |
| **D-19-2** | **P19-01 goes straight into `main`.** It carries the Temporal server's list of allowed workflow types, which must be deployed before S77. No open story touches its files. |
| **D-19-3** | **Phase 1 goes right after S53 and before S63.** S77 and S78 have high priority on the board, S63 has medium. The cost: the stories from S63 on, including outside users (S70), start 15 to 21 days later. vknavaladi can turn this around any time before S53 merges, without a change to this plan. **Phases 2 to 4 have medium priority and follow S75.** |
| **D-19-4** | **Tasks of S79 to S84 are written just before each story starts.** Their bodies would be stale by then, and SP-2 can change them. The same goes for their fresh-reader checks. Each story already names its tasks, roles and tests. |
| **D-19-5** | **Q3: S38 doesn't wait for actions; S40 and S42 wait for S80.** S38 only reads the names in `apply.actions` and refuses to publish. S40 and S42 run actions, so they need S80. All three stay parked until vknavaladi releases the AI work on TICK-1327. No release accepts `apply.fields`: a test in TICK-1354 and one in TICK-1360 prove it. |
| **D-19-6** | **Q4: the first side effect is `start_workflow`,** and the only one in phase 2. It needs nothing new, and the loop test (CI-12) needs it. Next: notifications, once there is mail. Last: webhooks, which need stored secrets. |
| **D-19-7** | **Phase 1's condition language is small:** `all`, `any`, `not` and one leaf that compares a field (`eq`, `ne`, `in`), with the meaning a `condition` step has today. It has its own package, `internal/condition`. Phase 2 adds leaves to it. |
| **D-19-8** | **No new columns for the trigger.** Services read field, offset and `when` from the stored definition. Offsets are whole days. |
| **D-19-9** | **A failing record also raises "sweep stuck".** `last_completed_at` moves only when every due record of that definition was settled. The alert then covers what a live chain would hide. |
| **D-19-10** | **No grooming meeting** (precedents D-16-7, D-18-6): the ADR had a critique round, rulings and a re-check. The fresh-reader checks ran on S77, S78, SP-2 and the seven phase 1 tasks that aren't handbook updates. They found three gaps that would have stopped a task and about 50 larger open choices; the bodies now answer them. Minor ones are left to the implementer. |
| **D-19-11** | **Typed links are postponed** (vknavaladi, 2026-12-16, TICK-1583). S83 and S84 are parked, and publish keeps refusing link types and `linked`. Trigger: a customer needs a rule that a field on the record can't handle. Before S83 starts, the links part of ADR-019-A2 must pass its speed test and the owner must accept a total limit on links read. |

## Confirmed by the Solution Architect

The ADR left these open. The Solution Architect approved each answer on TICK-1564, with the binding additions in the last column; they are in the named task bodies.

| # | Question | The plan's answer | Added by the ruling |
|---|---|---|---|
| **C1** | How does an admin say "include", and see the count first? | Two query parameters on publish, `include_already_due` and `dry_run`. The body is stored byte for byte, so they can't go there | A `dry_run` writes nothing, not even the idempotency record, and counts with the first sweep's own query. `include_already_due` is in the key's fingerprint and in the publish audit entry (P19-07) |
| **C2** | What does the `start_workflow` side effect start? | The named workflow's current version, on the action's own record, whatever that workflow's trigger is. Another record type is refused at publish | Version chosen in the action's transaction; the start uses `ClaimStart`, never `ClaimRootStart`; the target's `when` and trigger are ignored; no fired row (S80) |
| **C3** | The offset or the field changes, and the new one leads to a date value that already fired for that record. Does it fire again? | No. The key in the annex is record, workflow and date value | The handbook says a changed offset never makes the same date fire twice (P19-04, P19-06) |
| **C4** | `when` on `record.updated`: does each later edit start the workflow again while the condition stays true? | Yes. D10 tests the record after the write. "Only when it becomes true" would be a new rule | That would need an ADR amendment. The handbook says it plainly; the S78 kit shows two edits giving two starts (P19-06, P19-08) |
| **C5** | How is a restart audited? | Action `restart`, subject `date_sweep`: new values in the audit tables' checks (P19-02) | `subject_id` is the tenant id; `diff` holds the old `next_at` and the new outbox id; refusals and replays write nothing (P19-05) |

## Files shared with other stories

No two open stories may change the same file (`docs/delivery/branching-strategy.md`), so these decide the order.

| Files | This plan | Also changed by |
|---|---|---|
| `db/migrations/*`, `db/grants.yaml`, `db/audited-tables.yaml`, `internal/db/**`, `internal/tenancy/isolation/**` | S77, S79 to S81, S83 | S53, S63, S67, S69 to S75 |
| `api/**`, `sdk/ts/**`, `internal/server/**` | S77 to S80, S82 to S84 | S53, S63, S67, S69 to S75 |
| `internal/workflow/{def,interp}/**`, `internal/workerguard/**`, `cmd/nava-worker/**` | P19-01 (`def` only), S77, S81 | S63, S38 |
| `internal/workflowdefs/**` | P19-01, S78, S79, S82 | S40 |
| `internal/records/pipeline/**`, `internal/records/cascade/**`, `internal/outbox/**` | S77, S80, S81, S83 | S36, S69 |
| `internal/entitytypes/**` | S78, S79 | S69 |
| `temporal-server/authz/**` | P19-01 | S38 |
| `cmd/nava-purge/**` | S77 | S37, S70 |

S63 gives each worker activity a "held" or "exempt" mark, checked by a test. Because it now comes after S77, it must mark `date.sweep.Book` and `date.sweep.Sweep` too. Done on approval: S63 (TICK-1480) lists S78 under `Depends on:`, and P16-02 (TICK-1490) marks both exempt.

## Upgrade

1. The Temporal server image from P19-01.
2. S77: migrations, then every service. An older `nava-worker` doesn't know `date.sweep`, but nothing starts one yet.
3. Check that both date metrics are reported and `DateSweepCheckDown` is quiet.
4. S78. Going back to S77 afterwards is safe: it runs published date triggers and only refuses new ones. Going back further is not.

## The cut

- **No screens.** Publishing workflows, the model and the rules is by API only; the ADR decides no screen. Trigger: vknavaladi asks, or the workflow builder (TICK-1563) starts again. The design in Stitch comes first.
- **No job that erases or purges records exists yet**, so the parts of CI-1, CI-9 and CI-18 about purging and erasing are tested with helpers. Whoever builds it (Epic 30, TICK-33; or S64, TICK-1481) must also erase `date_trigger_fired`, the links from both ends, and the inputs of actions. P19-02's document and the later ones say so.
- **Other side effects** than `start_workflow`: D-19-6.
- The ADR's own list, "Cut from rev 1", stays cut.

## Where each acceptance test is

| CI | Task |
|---|---|
| 1 | P19-11 (tables), P19-13 (document), P19-15 (inputs), P19-20 (rule sets), P19-25 and P19-28 (links) |
| 2 | P19-26 |
| 3 | P19-26 (list, history), P19-28 (`linked`), P19-29 (every pair of types); TICK-1361 (AI tools) |
| 4 | P19-15 |
| 5 | P19-19 (engine), P19-22 (whole path) |
| 6 | P19-19, P19-23 (on the stack) |
| 7 | P19-15 (no write access is 403); TICK-1360, TICK-1361, TICK-1363 (AI) |
| 8 | P19-12 (publish), P19-15 (running), P19-28 (hidden link) |
| 9 | P19-16 |
| 10 | P19-04, P19-02 (direct insert), P19-08 (on the stack) |
| 11 | P19-04 (same date), P19-03 (different dates) |
| 12 | P19-15 (route), P19-19 (step) |
| 13 | P19-04, P19-07 (through the API) |
| 14 | P19-04 (nothing missed), P19-05 (alerts, 409) |
| 15, 20 | P19-04 |
| 16 | P19-03 (save), P19-04 (next sweep) |
| 17 | P19-03 (edit), P19-04 (sweep), P19-07 (through the API) |
| 18 | P19-26, P19-28 |
| 19 | P19-03, P19-04 |
| 21 | P19-25 |

## Invariants check (ADR-001)

| # | Where it is enforced |
|---|---|
| I1, I2 tenants apart | Every new table has forced RLS and two-tenant tests in its own task. The sweep takes its tenant only from the worker guard (P19-04). Security reviews every PR on the sweep, links, the action route and `decisions` |
| I3 least privilege | P19-02: each grant is listed; `nava-purge` sees two columns of dead chains only |
| I4 one write path | P19-15, P19-19: actions and steps write through the one pipeline |
| I5 no leak by reading | P19-16 (inputs), P19-26 and P19-28 (links), P19-12 and P19-15 (criteria) |
| I6 workflows start only from the outbox | P19-04: the sweep and its next run are outbox rows; the server refuses child starts. The Technical Architect reviews P19-01, P19-03, P19-04 and P19-19 |
| I7 nothing twice | P19-04: the fired row and the record lock. P19-08: the race test |
| I8 AI proposes only | TICK-1360, 1361, 1363 |
| I9 loops stop | P19-03: a save never makes a new origin, with a mutant test. P19-04: only the sweep may |
