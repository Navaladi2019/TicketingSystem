---
type: plan
id: PLAN-021
title: Implementing ADR-021 (customer pods), only the work before the first customer
adr: "[[ADR-021-customer-pods]] (ACCEPTED 2026-12-16, TICK-1585; PR #1319)"
issue: TICK-1588
status: APPROVED (2026-12-16, PLAN VERDICT by the Solution Architect on TICK-1588, four edits folded in; D-21-3 agreed by the CTO)
date: 2026-12-16
owner: Technical Lead
---

# PLAN-021: groundwork for customer pods

## Summary

**What ships:** running workflows number their signals and save their position (story S36), the address rule is written into ADR-011, and a load test says how many customers fit in one copy of the platform. **Building pods and moves is not planned here.** It waits for vknavaladi's answer on TICK-1585.

| Item | Issue | Owner | Can start |
|---|---|---|---|
| Signal numbers, with ADR-021's unique index | TICK-1345 (in S36, TICK-1329) | Postgres & Data Modeling Specialist | **vknavaladi's go-ahead for S36** |
| Workflow positions, the purge rule, and closing failed runs (R10) | **TICK-1589**, new in S36 | Principal Software Engineer | TICK-1345 merged |
| Acceptance kit and handbook for S36 | TICK-1346, TICK-1347 | Quality, Testing & CI Advisor; Technical Lead | After the two above |
| Address rule: ADR-011-A1 | **TICK-1591**, new | Solution Architect | Plan approval |
| Load test, `Design spike` | **TICK-1590**, new | Technical Architect | Harness: TICK-1587 merged. Run: a CPU slot |

**Can TICK-1345 move up without the rest of its story?** Technically yes: it needs no other task. But S36 is on hold. vknavaladi parked the whole AI plan (PLAN-013 D-13-14), S36 included, until an explicit go-ahead. Moving it up for pods is a good reason to ask, not permission. So S36 stays in `backlog` until vknavaladi says yes.

**The one risk that matters most:** the purge rule. If purge deletes a signal its workflow hasn't taken, an approval is lost without a trace. So purge keeps every signal unless it can see that the workflow took it or ended, and TICK-1589 tests the cases where it can't see.

## Task graph

```mermaid
flowchart LR
  OK["vknavaladi: go-ahead for S36"]:::ext --> T1
  subgraph S36["S36 (TICK-1329)"]
    T1["TICK-1345<br/>signal numbers"] --> T2["TICK-1589<br/>positions, purge,<br/>failed runs"]
    T2 --> T3["TICK-1346<br/>kit"] --> T4["TICK-1347<br/>handbook"]
  end
  P20["TICK-1587<br/>512 shards"]:::ext --> H["TICK-1590<br/>harness"] --> SLOT["CPU slot"]:::ext --> R["TICK-1590<br/>run"]
  AP["Plan approved"]:::ext --> A["TICK-1591<br/>ADR-011-A1"] --> S34["S34 webhooks"]:::ext
  S36 --> C["First production customer"]:::ext
  R --> C
  classDef ext fill:#eee,stroke:#999,color:#222,stroke-dasharray: 4 3
```

```mermaid
gantt
  dateFormat YYYY-MM-DD
  axisFormat day %j
  title Working days from each item's own start (guesses)
  section S36, from the go-ahead
  TICK-1345 :a, 2026-01-01, 2d
  TICK-1589 :b, after a, 3d
  TICK-1346 :c, after b, 1d
  TICK-1347 and acceptance :d, after c, 1d
  section Address rule, from approval
  TICK-1591 :e, 2026-01-01, 2d
  section Load test, from TICK-1587
  Harness :f, 2026-01-01, 3d
  Run, in one CPU slot :g, after f, 1d
```

**Critical path:** go-ahead, TICK-1345, TICK-1589, kit, handbook.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-21-1** | **S36 is released only on vknavaladi's go-ahead,** for S36 alone. The rest of PLAN-013 stays on hold. |
| **D-21-2** | **Positions join S36 instead of getting their own story.** They need TICK-1345, change the same tables, and share its kit and handbook task. That adds one task instead of three. PLAN-013 D-13-3 still holds: S36 ships before any AI story. |
| **D-21-3** | **S36 may run beside S53: an exception to "no two open stories change the same file", agreed by the CTO on TICK-1588.** S53 changes nothing in the outbox, the workflows or purge. **It covers four files only:** `db/grants.yaml`, `internal/tenancy/isolation/registry.go`, `internal/tenancy/isolation/testdata/seed.sql` and `docs/handbook/src/database/migration-history.json` (regenerated, never merged by hand). Any other shared file needs a new decision. **Conditions:** (1) S36 changes only the `outbox` and `workflow_ref` entries and adds its own tests and seed rows; new database tests go in new files. (2) The second story to reach `main` merges `main` first, gives its unmerged migrations new timestamps if they sort before `main`'s newest, and reruns full CI, isolation suite included, before its verdict. |
| **D-21-4** | **S77 (date starts) keeps its place.** It changes the same workflow, outbox and purge code. **S36 doesn't start late** (CTO): if TICK-1422 has merged before S36 starts, S53 is nearly finished, so S77 and S78 go first and S36 follows, before S63. If S36 started earlier and is still open when S53 merges, S77 waits for it. vknavaladi gave dates high priority, and no customer date exists. |
| **D-21-5** | **The fix for R10 is in TICK-1589.** A failing workflow closes its own row before it ends. It is the same code and the same replay test. |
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
| TICK-1591 | S34, S35 | The new address form. PLAN-012 and their tasks are updated before S34 leaves `backlog` |

## Files

| Item | Files |
|---|---|
| S36 | `db/migrations/*`, `db/grants.yaml`, `internal/outbox`, `internal/records/pipeline/eventsink`, `internal/relay` (tests), `internal/workflow/interp`, `internal/workerguard`, `internal/purge`, `internal/db/catalog/policy.go`, `internal/tenancy/isolation`, `docs/acceptance/S36`, handbook pages with `migration-history.json` |
| TICK-1590 | `bench/pod-capacity/`, `docs/adr/ADR-021/spikes/`, `docs/budgets.md`, handbook benchmark page |
| TICK-1591 | `docs/adr/ADR-011-A1*`, its handbook page |

TICK-1490 (holding a suspended tenant's workflows, S63) changes the same interpreter loop and comes later. It starts from S36's code.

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
| D1 to D3, D7, all other tests | Deferred |

## The cut

| Left out | Why | Trigger to revisit | Owner |
|---|---|---|---|
| **Pods without moves** (6 to 7 tasks) | vknavaladi hasn't chosen when (TICK-1585) | vknavaladi asks; a pod reaches 70% of its tested size; or a contract requires separation | Technical Lead |
| **Moves** (12 to 14 tasks, plus TICK-38 and TICK-1490), with spikes SP-M2 to SP-M5 | As above. They come with or after pods, once the spikes pass | Pods are planned | Technical Lead |
| **List of tenant tables** | D-21-7 | TICK-38 starts, or pods are planned | Technical Lead |
| **Rows of workflows that were terminated by hand in Temporal,** or whose close failed | Nothing inside the workflow can close them. They keep ids only, and a move asks Temporal about every open run first | Any row open for over 31 days (R10) | Technical Lead |

No isolation, ordering or exactly-once work is cut.

## Size

S36 is about 7 working days, the address rule 2, and the harness 3 plus one CPU slot. All are guesses. The least certain is TICK-1589, because it changes the interpreter, the database and purge in one PR. It isn't split: the purge rule is only right together with the saved number.
