---
type: plan
id: PLAN-021
title: Implementing ADR-021 (customer pods), only the work before the first customer
adr: "[[ADR-021-customer-pods]] (ACCEPTED 2026-12-16, TICK-1585; PR #1319)"
issue: TICK-1588
status: APPROVED (2026-12-16, PLAN VERDICT by the Solution Architect on TICK-1588, four edits folded in; D-21-3 agreed by the CTO; triggers set 2026-12-17 from vknavaladi's decision on TICK-1585)
date: 2026-12-16
owner: Technical Lead
---

# PLAN-021: groundwork for customer pods

> **Updated 2026-12-25 by [PLAN-024](plan-adr-024.md) (TICK-1660).** S36 is no longer parked: it starts when S71 is merged (vknavaladi, 2026-12-25, TICK-1563). Closing failed runs (R10) moved from TICK-1589 to a new task in S36, TICK-1676. TICK-1589 gained the rule against late attempts from ADR-021-E1. The load test's trigger is unchanged.

## Summary

**What ships:** running workflows number their signals and save their position (story S36), the address rule is written into ADR-011, and a load test says how many customers fit in one copy of the platform. **Building pods and moves is not planned here.**

**DECISION (vknavaladi, 2026-12-17, TICK-1585): stay on PostgreSQL, launch on one copy, scale later.** The CTO reads this as covering S36 and the load test too. Only the address rule goes ahead now. The rest is parked:

| Parked | Starts when | Must be finished |
|---|---|---|
| Load test (TICK-1590), harness included | A first customer or pilot has a date | Before they go live |
| Workflow positions (TICK-1589, S36) | The same | Before they go live |
| Signal numbers (TICK-1345, S36) | The AI steps or the workflow positions need them, whichever is first | Before what needs them |
| Pods and moves | A trigger under "The cut" fires | |

No CPU slot is requested until the load test's trigger fires. **A go-live date needs at least about 7 working days for S36** (a guess). The load test can run beside it: 3 days of harness and one CPU slot.

| Item | Issue | Owner | Can start |
|---|---|---|---|
| Signal numbers, with ADR-021's unique index | TICK-1345 (in S36, TICK-1329) | Postgres & Data Modeling Specialist | **Parked:** the AI steps or TICK-1589 need it |
| Workflow positions, the purge rule, and closing failed runs (R10) | **TICK-1589**, new in S36 | Principal Software Engineer | **Parked:** a first customer or pilot has a date. Then after TICK-1345 |
| Acceptance kit and handbook for S36 | TICK-1346, TICK-1347 | Quality, Testing & CI Advisor; Technical Lead | After the two above |
| Address rule: ADR-011-A1 | **TICK-1591**, new | Solution Architect | Now: this plan is approved |
| Load test, `Design spike` | **TICK-1590**, new | Technical Architect | **Parked:** a first customer or pilot has a date. The run also needs a CPU slot |

**Can TICK-1345 move up without the rest of its story?** Technically yes: it needs no other task. But nothing needs it yet, so it stays parked with S36.

**The one risk that matters most:** the purge rule. If purge deletes a signal its workflow hasn't taken, an approval is lost without a trace. So purge keeps every signal unless it can see that the workflow took it or ended, and TICK-1589 tests the cases where it can't see.

## Task graph

```mermaid
flowchart LR
  OK["First customer or pilot<br/>has a date"]:::ext --> T1
  AI["AI steps released"]:::ext --> T1
  subgraph S36["S36 (TICK-1329)"]
    T1["TICK-1345<br/>signal numbers"] --> T2["TICK-1589<br/>positions, purge,<br/>failed runs"]
    T2 --> T3["TICK-1346<br/>kit"] --> T4["TICK-1347<br/>handbook"]
  end
  OK --> H["TICK-1590<br/>harness"] --> SLOT["CPU slot"]:::ext --> R["TICK-1590<br/>run"]
  AP["Plan approved"]:::ext --> A["TICK-1591<br/>ADR-011-A1"] --> S34["S34 webhooks"]:::ext
  S36 --> C["First customer goes live"]:::ext
  R --> C
  classDef ext fill:#eee,stroke:#999,color:#222,stroke-dasharray: 4 3
```

```mermaid
gantt
  dateFormat YYYY-MM-DD
  axisFormat day %j
  title Working days from each item's own start (guesses)
  section S36, from its trigger
  TICK-1345 :a, 2026-01-01, 2d
  TICK-1589 :b, after a, 3d
  TICK-1346 :c, after b, 1d
  TICK-1347 and acceptance :d, after c, 1d
  section Address rule, from approval
  TICK-1591 :e, 2026-01-01, 2d
  section Load test, from its trigger
  Harness :f, 2026-01-01, 3d
  Run, in one CPU slot :g, after f, 1d
```

**Critical path, once a customer has a date:** TICK-1345, TICK-1589, kit, handbook.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-21-1** | **S36 is released when a first customer or pilot has a date,** for S36 alone; the rest of PLAN-013 stays on hold (D-13-14). If the AI steps are released first, TICK-1345 starts then; TICK-1589 keeps its own trigger and leaves S36 if that hasn't fired. Replaces "on vknavaladi's go-ahead" (decision of 2026-12-17). |
| **D-21-2** | **Positions join S36 instead of getting their own story.** They need TICK-1345, change the same tables, and share its kit and handbook task. That adds one task instead of three. PLAN-013 D-13-3 still holds: S36 ships before any AI story. |
| **D-21-3** | **S36 may run beside S53: an exception to "no two open stories change the same file", agreed by the CTO on TICK-1588.** S53 changes nothing in the outbox, the workflows or purge. **It covers four files only:** `db/grants.yaml`, `internal/tenancy/isolation/registry.go`, `internal/tenancy/isolation/testdata/seed.sql` and `docs/handbook/src/database/migration-history.json` (regenerated, never merged by hand). Any other shared file needs a new decision. **Conditions:** (1) S36 changes only the `outbox` and `workflow_ref` entries and adds its own tests and seed rows; new database tests go in new files. (2) The second story to reach `main` merges `main` first, gives its unmerged migrations new timestamps if they sort before `main`'s newest, and reruns full CI, isolation suite included, before its verdict. |
| **D-21-4** | **S77 (date starts) keeps its place.** It changes the same workflow, outbox and purge code. **S36 doesn't start late** (CTO): if TICK-1422 has merged before S36 starts, S53 is nearly finished, so S77 and S78 go first. **Corrected 2026-12-20:** this said S36 follows before S63. S36 is parked, so S63 goes first, and S36 follows when its trigger fires (D-21-1). If S36 started earlier and is still open when S53 merges, S77 waits for it. vknavaladi gave dates high priority. **If a customer date makes this order too slow, the Technical Lead asks the CTO.** |
| **D-21-5** | **The fix for R10 is in TICK-1589.** A failing workflow closes its own row before it ends. It is the same code and the same replay test. **Changed 2026-12-25:** now in TICK-1676, also in S36 (PLAN-024, D-24-2). |
| **D-21-6** | **`signal_taken_seq` survives a continue-as-new in the row, not in the workflow's input.** RFC-044 says the run carries it. A run continues only right after `NextStep` has saved the number, and the update never lowers it, so the result is the same. It also avoids a field that an older worker would refuse. |
| **D-21-7** | **The list of tenant tables waits for TICK-38.** It is optional in ADR-021, and its categories depend on how TICK-38 exports and deletes. Writing it now would probably mean writing it twice. Waiting costs the same work for a few more tables. |
| **D-21-8** | **The load test's cells are set in TICK-1590,** because RFC-044 leaves the baselines, the request mix and the order open. They add up to about 6 hours, or 7 with 5,000 tenants, plus setup. The RFC said about 4. |
| **D-21-9** | **The harness doesn't wait for S36.** It carries a prototype of the new columns, as RFC-044 §6 says, or uses S36's if that has merged. |
| **D-21-10** | **No grooming meeting** (precedents D-16-7, D-18-6, D-19-10). ADR-021 had its reviews. Fresh readers checked S36 and the four tasks with open choices; their blockers are answered in the bodies. |

## Contracts between the tasks

| From | To | Contract |
|---|---|---|
| TICK-1345 | TICK-1589 | `workflow_ref.signal_seq`; a run's signals arrive in number order; a start has 0; `outbox_interpreter_target_seq` makes numbers unique per run |
| TICK-1589 | Moves (later) | The six position columns, with the meanings in its body. Only rows with `position_tracked` can be moved |
| TICK-1591 | S34, S35 | The new address form (ADR-011-A1, accepted 2026-12-17). PLAN-012 and their tasks are updated |
| ADR-011-A1 | Moves (later) | What moves must add for addresses: see "What moves must cover for addresses" |

## Files

| Item | Files |
|---|---|
| S36 | `db/migrations/*`, `db/grants.yaml`, `internal/outbox`, `internal/records/pipeline/eventsink`, `internal/relay` (tests), `internal/workflow/interp`, `internal/workerguard`, `internal/purge`, `internal/db/catalog/policy.go`, `internal/tenancy/isolation`, `docs/acceptance/S36`, handbook pages with `migration-history.json` |
| TICK-1590 | `bench/pod-capacity/`, `docs/adr/ADR-021/spikes/`, `docs/budgets.md`, handbook benchmark page |
| TICK-1591 | `docs/adr/ADR-011-A1*`, its handbook page |

TICK-1490 (holding a suspended tenant's workflows, S63) changed the same interpreter loop first, because S36 is parked. **S36 starts from TICK-1490's code** (corrected 2026-12-20; this said the reverse).

## Upgrade

S36, in this order: run the migrations, stop **all** old workers, then start the new services. The outbox holds the work meanwhile. An old worker would take a signal without recording it, for a run that a new service already marked `position_tracked`, and a later move could then use the same approval twice. For the signal numbers alone, old and new services may overlap; TICK-1345 says why no number repeats. Workflows already running get no `position_tracked` mark. No customer exists, so none will hold up a move.

## Coverage

| ADR-021 | Where |
|---|---|
| Position, definition version, last signal taken | TICK-1589 |
| Own number per signal, unique index; CI-16 | TICK-1345 |
| Purge allow list; CI-13, the part about purge | TICK-1589 |
| Restart row; the rest of CI-13 | Deferred with moves |
| D5 | TICK-1590 |
| D6 | TICK-1591; built in S34 and S35 |
| R10 | TICK-1589 |
| D1 to D3, D7, all other tests | Deferred. D7 as amended by [ADR-022-A1](../adr/ADR-022-A1-fence-background-jobs-only.md) A1-5; P5's 5% speed gate is dropped (A1-6) |

## The cut

| Left out | Why | Trigger to revisit | Owner |
|---|---|---|---|
| **Pods without moves** (6 to 7 tasks) | One copy is enough at launch (decision of 2026-12-17) | vknavaladi asks; a pod reaches 70% of its tested size; or a contract requires separation | Technical Lead |
| **Moves** (12 to 14 tasks, plus TICK-38 and TICK-1490), with spikes SP-M2 to SP-M5 | As above. They come with or after pods, once the spikes pass | Pods are planned | Technical Lead |
| **List of tenant tables** | D-21-7 | TICK-38 starts, or pods are planned | Technical Lead |
| **Rows of workflows that were terminated by hand in Temporal,** or whose close failed | Nothing inside the workflow can close them. They keep ids only, and a move asks Temporal about every open run first | Any row open for over 31 days (R10) | Technical Lead |
| **One shared Temporal instead of one per pod** | With one copy, both designs look the same. Compared on TICK-1585 (source below); ADR-021 stands | **Before a second copy opens, compare ADR-021 with one shared Temporal again** | Solution Architect |

The comparison is the Solution Architect's comment of 2026-12-17 on [TICK-1585](mention://issue/01a27cc7-7e5a-74ed-9b48-dc34fedc8824) (comment `01a281b0-8b5c-7b7c-b304-8ea54b8716b6`).

No isolation, ordering or exactly-once work is cut. S36 and the load test are parked, not cut: both must be finished before the first customer goes live.

## What moves must cover for addresses

Moves have no issue yet. Whoever plans them takes these points from [ADR-011-A1](../adr/ADR-011-A1-customer-labels-in-addresses.md):

| Point | Source |
|---|---|
| While a customer is paused or has moved, a message to a complete, active address gets `503` with `Retry-After`. Everything else keeps the same `401`. **CI-D17** tests it. For mail, the sender sees no difference between an existing and an unknown mailbox | A1-5, A1-10 |
| `nava_inbound` may read `id` and `move_phase` of its own tenant, because the fence runs as the calling role. CI-D3 changes with it | A1-5 |
| `nava_onboard` may insert `tenants.address_label`, only for a move, and only the label that the directory holds for that same tenant. CI-D3 changes with it | A1-2 |
| A tenant that moves back to a copy it was on before: update the `tenants` row that was kept there, with its label and bindings. A second insert would fail | A1-2 |
| Onboarding also reserves each label in the directory, and those rows are never deleted | A1-2 |

TICK-38 (deleting a customer) must keep the `tenants` row, its label and its bindings once the customer has had an address, so nobody else can ever get that address.

## What moves must cover for the fence

[ADR-022-A1](../adr/ADR-022-A1-fence-background-jobs-only.md) (2026-12-20) changes how a move pauses a customer. S64 builds the fence for background jobs. Whoever plans moves takes these points:

| Point | Source |
|---|---|
| **Settle first:** a frozen `nava-core` process could write to the old copy after the pause, and that write would be lost. The Solution Architect decides how to prevent it before any move task is written | A1-R4, AR-TICK-1617-02 |
| The resolver also reads `move_phase`. Only the moving customer's requests take the fence; CI-A1-5 tests it on all four `nava-core` pools | A1-5 |
| A move may pause a customer only 17 minutes after copying started, and after the older transactions have ended | A1-5, A1-R3 |
| No speed test of the fence: P5's 5% gate is dropped | A1-6 |

## What moves must cover for workflow positions

[ADR-024-E3](../adr/ADR-024-E3-a-repeated-walk-keeps-its-first-answer.md) (2026-12-28): a workflow step that is repeated returns the step it saved first. A move restarts a run at its saved step, which must not look like a repeat.

| Point | Source |
|---|---|
| Test: a run restarted at its saved step isn't taken for a repeat. By reading it is like a continue-as-new; nobody has run it | E3, "Tests", row "Move" |

## Size

S36 is about 7 working days, the address rule 2, and the harness 3 plus one CPU slot. All are guesses. The least certain is TICK-1589, because it changes the interpreter, the database and purge in one PR. It isn't split: the purge rule is only right together with the saved number.
