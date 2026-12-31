---
type: plan
id: PLAN-019
title: Implementing ADR-019 (workflows that start on a date, and actions and routing rules on each record type)
adr: "[[ADR-019-tenant-ontology]] (ACCEPTED 2026-12-14, TICK-1558; PR #1303), as amended by [[ADR-019-A1-assignment-fairness-and-link-cap]] (PR #1315), [[ADR-019-A3-actions-on-the-record-type]] (PR #1345) and [[ADR-019-A2-unfinished-links-and-load]] (PR #1324, lists and load only)"
issue: TICK-1564; revised for A3 on TICK-1623 and for A2 on TICK-1650
status: APPROVED (2026-12-15, TICK-1564). Phases 2 and 3 revised for A3, APPROVED (2026-12-21, PLAN VERDICT by the Solution Architect on TICK-1623). S80 to S82 revised for A2, APPROVED (2026-12-25, PLAN VERDICT by the Solution Architect on TICK-1650)
date: 2026-12-15
owner: Technical Lead
---

# PLAN-019: ADR-019, date starts, and actions and routing rules on each record type

> **Revised 2026-12-21 for ADR-019-A3 (TICK-1623).** Each record type now has its own document with its actions and rules; there is no shared document. S79 is merged into S80. A3-n and A3-Tn are the amendment's rules and tests, A1-n and A1-Tn those of the first amendment. **S80 to S84 are on the owner's hold: approving this revision releases nothing.** (Since then the owner released S80, on 2026-12-25.)
>
> **Revised 2026-12-25 for ADR-019-A2 (TICK-1650), lists and load only.** A record type's document lists its `finished_states` and its `paused_states`, in place of A1's one list of open states. `least_open` picks the person with the fewest records on neither list (D-19-19). No task is added, moved or released, and the estimate stays. A2-n and A2-Tn are its rules and tests. Its links part is set aside, and nothing here plans it.

> **Order, 2026-12-25 ([PLAN-024](plan-adr-024.md), D-24-1):** the run view (S89, TICK-1677) goes between S80 and S81, after the secret store (S85, TICK-1661, PLAN-023). Whichever of S89 and S81 comes second joins the two up (D-24-5).

> **Order, 2026-12-27** (vknavaladi, [decision of 2026-12-27](decisions/2026-12-27-workflows-ai-connectors-first.md)): S80 started that day, in S72's place, beside S36 and S85. S81 and S82 follow once S80 is merged. This replaces the order in D-19-3 and in the note above.
>
> **Order, 2026-12-27, second change** ([PLAN-024](plan-adr-024.md), D-24-12): S80 pauses after TICK-1644 until S36 is merged. S81 waits for S80, S90 and S89; S82 follows S81 and S87. S90 already builds the `apply` instruction and the stored way out of a step.
>
> **Order, 2026-12-30** ([decision](decisions/2026-12-30-s88-before-s81.md)): the owner's hold on S81 has ended. S88 (TICK-1680, board and Retry) goes first, and S81 starts when it is in `main`. P19-19 then also builds retry, the board and the run page for the two steps.

## Summary

**What ships:** five stories under the feature TICK-1565. S77 and S78 are done: a workflow can start on a date, and only when a condition is true. S80 lets people run named actions, and S81 and S82 route tickets by a table of rules. S83 and S84 (typed links) are postponed (D-19-11). S80 to S82 name their tasks here; those are written in full just before each story starts (D-19-4).

| Phase | Item | Issue | What people get | Starts after |
|---|---|---|---|---|
| 1 | P19-01, S77, S78 | TICK-1574, 1566, 1567 | **Done.** Publish a workflow that starts "30 days before the end date" | — |
| — | SP-2 | TICK-1583 | **Reported.** Two misses for `least_open`, accepted by the owner. Only a measurement of the date sweep is left, and nothing here waits for it | — |
| 2 | S79 | TICK-1568 | **Merged into S80** (D-19-12) | — |
| 2 | S80 | TICK-1569 | Describe the actions of a record type, run one, and see why a record changed | **Done** 2026-12-30 |
| 3 | S81 | TICK-1570 | Say who is available for work. The engine learns the two new steps, but publish refuses them | S88 in `main` |
| 3 | S82 | TICK-1571 | Tickets go to people by a table of rules | S81 **deployed** (D-19-1) |
| 4 | S83, **postponed** | TICK-1572 | Nothing yet: the database and services learn typed links | D-19-11's trigger, S82 |
| 4 | S84, **postponed** | TICK-1573 | Define link types; use them in actions and rules | S83 **deployed** |
| 5 | S38, S40, S42 | TICK-1331, 1333, 1335 | AI proposes a named action | the owner's go-ahead (D-19-5) |

**Phase 1 tasks, all done:**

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

**Phase 2 and 3 tasks.** Each story's issue has the detail.

**Issues of S80** (TICK-1569): P19-11 TICK-1644, P19-12 TICK-1643, P19-13 TICK-1645, P19-15 TICK-1646, P19-16 and P19-14 together TICK-1647, P19-17 TICK-1649. TICK-1648, first opened for P19-14, is cancelled.

| Task | Story | Role | What | Depends on |
|---|---|---|---|---|
| P19-11 | S80 | `postgres-dev` | `entity_action_versions`, the empty pin column and its key, the audit values | — |
| P19-12 | S80 | `core-dev` | `internal/entityactions`: read and check the document; criteria, hidden fields, "is in the chosen team". Went straight into `main` (PR #1452) | — |
| P19-13 | S80 | `backend-dev` | `GET`, `PUT`, trial run and old versions of the document; report and warnings | P19-11, P19-12 |
| P19-14 | S80 | `backend-dev` | Two ready-made actions: onboarding, the operator command; the S80 kit | P19-13, P19-15, P19-16 |
| P19-15 | S80 | `core-dev` | Run an action in one pass of the write pipeline; its `action_run` entry | P19-11, P19-12 |
| P19-16 | S80 | `backend-dev` | `decisions`, and masks in the audit list, export and history | P19-15 |
| P19-17 | S80 | Technical Lead | Handbook, S80 | P19-11 to P19-16 |
| P19-18 | S81 | `postgres-dev` | Turn cursor, availability, kept counts and their trigger and fill, worker rights (the stored way out of a step comes with S90, P24-11) | — |
| P19-19 | S81 | `core-dev` | Both steps, as step packages (P24-10) that can't be published yet; `ApplyStep`, the three strategies; load from the two state lists. An `action` step's `Reads` names the fields of its criteria, also without `on_rejected` (ADR-012-A3, D8-a). Retry at both steps, and hiding on the board and the run page, because S88 goes first (D-24-14 in PLAN-024) | P19-18 |
| P19-20 | S81 | `backend-dev` | Availability and skipped-dates routes; rule sets and the two state lists are read but refused at publish; S81 kit | P19-18, P19-19 |
| P19-21 | S81 | Technical Lead | Handbook, S81 | P19-18 to P19-20 |
| P19-22 | S82 | `backend-dev` | The document accepts rule sets, `finished_states` and `paused_states`; first fill of the counts | — |
| P19-31 | S82 | `core-dev` | Workflow publish accepts both steps and sets the pin, under the lock; real workflows in the report; `actions_changed`, `action_version` and the warnings about actions in `draft:check` and `draft:publish` (ADR-024 D5) | P19-22 |
| P19-32 | S82 | `frontend-dev` | Forms of both steps in the workflow builder, and its message "Actions changed" | P19-31 |
| P19-23 | S82 | `qa` | Whole-path tests, S82 kit | P19-31, P19-32 |
| P19-24 | S82 | Technical Lead | Handbook, S82 | P19-22, P19-23, P19-31, P19-32 |

P19-14 was S79's handbook task. No issue existed for it, so the number is used again.

**The one risk that matters most:** two administrators publish at the same moment, one removing a rule set and the other starting to use it, and neither sees the other. Then a live workflow names rules that are gone. PostgreSQL can't refuse this, because a rule set is a part of a document, not a row. So P19-31 takes A3's lock in a statement of its own before it reads anything it checks, and A3-T3 must fail when that lock is taken away.

```mermaid
flowchart LR
  P1["S77, S78<br/>done"] --> S80["S80<br/>describe and<br/>run actions<br/>done"]
  HOLD["owner lifts<br/>the hold"] --> S80
  S80 --> S88["S88<br/>board, Retry"] --> S81["S81<br/>rule engine"] -->|deployed| S82["S82<br/>rule tables"]
  S82 -.-> S83["S83<br/>links engine<br/>(postponed)"] -.->|deployed| S84["S84<br/>link types<br/>(postponed)"]
  S80 --> AI["S40, S42<br/>AI proposes"]
  GO["owner's<br/>go-ahead"] --> AI
```

```mermaid
gantt
  dateFormat YYYY-MM-DD
  axisFormat day %j
  title Phases 2 and 3, agent-days from the start of S80 (guesses)
  section S80
  P19-11 :a, 2026-01-01, 2d
  P19-12 :b, after a, 3d
  P19-13 :c, after b, 3d
  P19-15 :d, after b, 3d
  P19-16 :e, after d, 2d
  P19-14 :f, after e, 2d
  P19-17 and acceptance :g, after f, 1d
  section S81
  P19-18 :h, after g, 4d
  P19-19 :i, after h, 5d
  P19-20 :j, after i, 2d
  P19-21 and acceptance :k, after j, 1d
  section S82
  P19-22 :l, after k, 3d
  P19-31 :m, after l, 3d
  P19-23 :n, after m, 2d
  P19-24 and acceptance :o, after n, 1d
```

**Estimate:** 34 to 46 agent-days for S80 to S82, counting one review round per task. A guess: the chart adds up to 34 without a surprise, and P19-19 is the widest. Critical path: P19-11, P19-12, P19-15, P19-16, P19-14, then every task of S81 and S82 in a row. Only P19-13 runs beside another task. The chart and the critical path show the plan as approved. In fact P19-12 didn't wait for P19-11.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-19-1** | **Every new step or trigger is two stories** (D14): one that reads it and refuses to publish it, one that publishes it. The second one's PR into `main` waits until the first is deployed. **Exception while no installation exists** (ruling on TICK-1567): D14 protects a rollback, and with no installation there is no older release to go back to and nothing stored, so the second story may merge without the first being deployed. This covers S78 and S81 to S82, and ends when the first installation exists. S81 and S82 stay two stories either way. Until their story, publish of a record type's document refuses rule sets, `finished_states`, `paused_states`, links and any side effect but `start_workflow` with `not_available` (A3-4). |
| **D-19-2** | **P19-01 goes straight into `main`.** It carries the Temporal server's list of allowed workflow types, which must be deployed before S77. No open story touches its files. |
| **D-19-3** | **Phase 1 goes right after S53 and before S63.** S77 and S78 have high priority on the board, S63 has medium. The cost: the stories from S63 on, including outside users (S70), start 15 to 21 days later. vknavaladi can turn this around any time before S53 merges, without a change to this plan. **Phases 2 to 4 have medium priority and follow S75.** **Replaced 2026-12-27** for S80 to S82: [decision of 2026-12-27](decisions/2026-12-27-workflows-ai-connectors-first.md). |
| **D-19-4** | **Tasks of S80 to S84 are written just before each story starts.** Their bodies would be stale by then, and other stories change the same files first (D-19-3). The same goes for the tasks' fresh-reader checks; the stories' own check is done now. Each story already names its tasks, roles and tests. |
| **D-19-5** | **Q3: S38 doesn't wait for actions; S40 and S42 wait for S80.** S38 only reads the names in `apply.actions` and refuses to publish. S40 and S42 run actions, so they need S80. They need neither S81 nor S82. All three stay parked until vknavaladi releases the AI work on TICK-1327. No release accepts `apply.fields`: a test in TICK-1354 and one in TICK-1360 prove it. |
| **D-19-6** | **Q4: the first side effect is `start_workflow`,** and the only one in phase 2. It needs nothing new, and the loop test (CI-12) needs it. Next: notifications, once there is mail. Last: webhooks, which need stored secrets. |
| **D-19-7** | **Phase 1's condition language is small:** `all`, `any`, `not` and one leaf that compares a field (`eq`, `ne`, `in`), with the meaning a `condition` step has today. It has its own package, `internal/condition`. Phase 2 adds leaves to it: `param`, `member_of` and `in_group_param` (A3-8, A3-9). |
| **D-19-8** | **No new columns for the trigger.** Services read field, offset and `when` from the stored definition. Offsets are whole days. |
| **D-19-9** | **A failing record also raises "sweep stuck".** `last_completed_at` moves only when every due record of that definition was settled. The alert then covers what a live chain would hide. |
| **D-19-10** | **No grooming meeting** (precedents D-16-7, D-18-6): the ADR had a critique round, rulings and a re-check. The fresh-reader checks ran on S77, S78, SP-2 and the seven phase 1 tasks that aren't handbook updates. They found three gaps that would have stopped a task and about 50 larger open choices; the bodies now answer them. Minor ones are left to the implementer. |
| **D-19-11** | **Typed links are postponed** (vknavaladi, 2026-12-16, TICK-1583). S83 and S84 are parked, and publish keeps refusing link types and `linked`. Trigger: a customer needs a rule that a field on the record can't handle. Before S83 starts, the links part of ADR-019-A2 must pass its speed test and the owner must accept a total limit on links read. The texts of S83 and S84 are older than A3; whoever restarts them rewrites them, with a small publish route of their own for link types (A3-15). |
| **D-19-12** | **S79 is merged into S80** (TICK-1623). S79 was the shared document, its draft and its templates, and A3 drops all three. What is left, one table and one request per record type, is only useful with an action to run. S80 has six tasks and the handbook. The number S79 isn't used again. |
| **D-19-13** | **In S80 the publish report lists no workflows,** because no workflow can use an action yet. S80 builds the answer's shape, the query over pinned versions, its limit of 200 and its query plan. S82 (P19-31) adds the `action` and `rules` steps and TICK-1360 adds AI steps. A3-T13 runs in S80, and again in S82 and TICK-1360 with real workflows. |
| **D-19-14** | **The first story that publishes a step with a pin builds the pin and the lock.** That is S82 (P19-31), or S40 (TICK-1362) if the AI work is released first. The other one extends it. Both issues say so. |
| **D-19-15** | **`nava_worker` gets `principals.kind` and `principals.enabled` in the first story whose worker code reads them:** S81 (P19-18), or S40 (TICK-1360) if it comes first. S80 doesn't need them, because its actions run in the API as `nava_app`. |
| **D-19-16** | **Tenant removal (S64, ADR-022) and this plan can be built in either order; the second one joins them up.** For `entity_action_versions` (S80, P19-11, or S64, TICK-1606): the rights and policies of `nava_offboard`, A3-T1 for that role, and the entry in `db/tenant-tables.yaml`. For A1's three tables (S81, P19-18, or S64, TICK-1606 and TICK-1610): the same, and the delete job removes the tenant's `assignee_count_types` rows before its `records`, with a test. |
| **D-19-17** | **S81 takes in A2's lists and load** (accepted 2026-12-25, TICK-1592). A1 still settles who can be assigned, and A2 settles what counts as load. P19-18 doesn't change: its tables, trigger and first fill already count every state. A2's links part stays set aside with its speed test (D-19-11). |
| **D-19-18** | **S81 needs one CPU slot,** to time the first fill of the counts once at 400,000 records (A1-3). P19-18 asks the owner for it when the code is ready. A fill over 1 second goes back to `AR-TICK-1583-06` in that same task. |
| **D-19-19** | **How A2's lists are spread over the stories** (TICK-1650). S80 (P19-12, P19-13): the parser knows both lists, and publish refuses a filled one with `not_available`; an absent or empty list is accepted, as for `rule_sets`. The dropped list is refused as an unknown member. S81 (P19-19): `least_open` adds up a person's counts except those in the two lists, and never builds a list of active states. **A missing and an empty `finished_states` both fail the step,** with no retry and nobody assigned; A2-T17 names only the missing one, so the test runs both. S82 (P19-22): publish accepts both lists, with `finished_states_required`, `state_lists_overlap` and `unknown_state`. The suggested lists go into the S82 kit (P19-23) and handbook (P19-24). |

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

S77 and S78 are merged, so only S80 to S83 still count here.

| Files | This plan | Also changed by |
|---|---|---|
| `db/migrations/*`, `db/grants.yaml`, `db/audited-tables.yaml`, `internal/db/**`, `internal/tenancy/isolation/**` | S77, S80, S81, S83 | S53, S63, S64, S67, S69 to S75 |
| `api/**`, `sdk/ts/**`, `internal/server/**` | S77, S78, S80 to S84 | S53, S63, S64, S67, S69 to S75 |
| `internal/workflow/{def,interp}/**`, `internal/workerguard/**`, `cmd/nava-worker/**` | P19-01 (`def` only), S77, S81 | S63, S38 |
| `internal/workflowdefs/**` | P19-01, S78, S82 | S40 |
| `internal/records/pipeline/**`, `internal/records/cascade/**`, `internal/outbox/**` | S77, S80, S81, S83 | S36, S69 |
| `internal/entitytypes/**` | S78 | S69 |
| `internal/entityactions/**` (new) | S80 to S82 | S40 |
| `internal/onboard/**`, `cmd/nava-onboard/**` | S80 | S63, S67, S75 |
| `temporal-server/authz/**` | P19-01 | S38 |
| `cmd/nava-purge/**` | S77 | S37, S70 |

S63 gives each worker activity a "held" or "exempt" mark, checked by a test. Because it now comes after S77, it must mark `date.sweep.Book` and `date.sweep.Sweep` too. Done on approval: S63 (TICK-1480) lists S78 under `Depends on:`, and P16-02 (TICK-1490) marks both exempt.

## Upgrade

1. The Temporal server image from P19-01.
2. S77: migrations, then every service. An older `nava-worker` doesn't know `date.sweep`, but nothing starts one yet.
3. Check that both date metrics are reported and `DateSweepCheckDown` is quiet.
4. S78. Going back to S77 afterwards is safe: it runs published date triggers and only refuses new ones. Going back further is not.
5. S80: migrations, then every service. Then the operator runs `nava-onboard reconcile-default-actions` once for the existing tenants (A3-11).
6. S81, then S82. Once a workflow with one of the new steps is published, never go back below S81.

## The cut

- **No screens.** Publishing workflows, the model and the rules is by API only; the ADR decides no screen. Trigger: vknavaladi asks, or the workflow builder (TICK-1563) starts again. The design in Stitch comes first.
- **No job that erases or purges records exists yet**, so the parts of CI-1, CI-9 and CI-18 about purging and erasing are tested with helpers. Whoever builds it (Epic 30, TICK-33; or S64, TICK-1481) must also erase `date_trigger_fired`, the links from both ends, and the inputs of actions. P19-02's document and the later ones say so.
- **No shared document, drafts or templates** for asset, site and contract (A3). One worked contract example goes into the handbook (P19-17).
- **Other side effects** than `start_workflow`: D-19-6.
- The ADR's own list, "Cut from rev 1", stays cut.

## Where each acceptance test is

| CI | Task |
|---|---|
| 1 | P19-11 (table), P19-13 (document), P19-15 (inputs), P19-22 (rule sets), P19-25 and P19-28 (links) |
| 2 | P19-26 |
| 3 | P19-26 (list, history), P19-28 (`linked`), P19-29 (every pair of types); TICK-1361 (AI tools) |
| 4 | P19-15 |
| 5 | P19-19 (engine), P19-31 (whole path) |
| 6 | P19-19 (with A3's two record types), P19-23 (on the stack) |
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

**The amendments' tests** (A1-T5, T6 and T7b, and A2's other tests, wait with the links):

| Test | Task |
|---|---|
| A3-T1 | P19-11; for `nava_offboard`, D-19-16 |
| A3-T2 | P19-11 (key), P19-19 (step) |
| A3-T3 | P19-31 |
| A3-T4 | P19-13 |
| A3-T5 | P19-12 (which names a condition reads), P19-13 (refused at publish, the warning), P19-15 (running, a hidden category); TICK-1360 (AI, accepter) |
| A3-T6 | P19-13 (refused at publish), P19-15 (running) |
| A3-T7, T8, T9 | TICK-1360 |
| A3-T10 | P19-19 (engine), P19-31 (whole path, who sees the reason) |
| A3-T11 | P19-14 |
| A3-T12 | P19-13, P19-22 (rule sets) |
| A3-T13 | P19-13, P19-31, TICK-1360 (D-19-13) |
| A3-T14 | TICK-1361 (the list), TICK-1354 (what the step does with it) |
| A1-T1, T2, T7a, T8 | P19-19 |
| A1-T3 | P19-18 |
| A1-T4, as A2 changes it | P19-22 |
| A1-T9 | P19-19 (step), P19-22 (publish) |
| A2-T9 (a), A2-T16 | P19-19 |
| A2-T17 | P19-19, with `finished_states` missing and with it empty |
| A2, API scenarios for `PUT` and `GET` | P19-12 and P19-13 (S80), P19-20 (S81), P19-22 (S82) |

## Invariants check (ADR-001)

| # | Where it is enforced |
|---|---|
| I1, I2 tenants apart | Every new table has forced RLS and two-tenant tests in its own task. The sweep takes its tenant only from the worker guard (P19-04). The pin's key includes the tenant (P19-11). Security reviews every PR on the sweep, links, the action route and `decisions` |
| I3 least privilege | P19-02: each grant is listed; `nava-purge` sees two columns of dead chains only. P19-11: only `nava_app` inserts a document version, and nobody updates or deletes one. D-19-15: two more columns for `nava_worker` |
| I4 one write path | P19-15, P19-19: actions and steps write through the one pipeline |
| I5 no leak by reading | P19-16 (inputs), P19-26 and P19-28 (links), P19-12 and P19-15 (criteria; a hidden field refuses) |
| I6 workflows start only from the outbox | P19-04: the sweep and its next run are outbox rows; the server refuses child starts. The Technical Architect reviews P19-01, P19-03, P19-04 and P19-19 |
| I7 nothing twice | P19-04: the fired row and the record lock. P19-08: the race test. P19-19: a retried step returns the way out it stored |
| I8 AI proposes only | TICK-1360 (both versions of an action must agree; a person approves any action that starts a workflow), 1361, 1363 |
| I9 loops stop | P19-03: a save never makes a new origin, with a mutant test. P19-04: only the sweep may |
