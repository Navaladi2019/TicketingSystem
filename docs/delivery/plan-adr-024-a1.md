---
type: plan
id: PLAN-024-A1
title: Implementing ADR-024-A1 (a workflow step that calls an installed app, waits for it, and never repeats a call that may have gone out)
adr: "[[ADR-024-A1-workflow-step-calls-an-app]] (ACCEPTED 2026-12-26, TICK-1738; PR #1499, `main` at `fef32d546`); RFC-056 rev 1 §3, §4 and §9 are normative with it"
issue: TICK-1837
status: APPROVED (2026-12-26, PLAN VERDICT by the Solution Architect on TICK-1837, three corrections folded in)
date: 2026-12-27
owner: Technical Lead
---

# PLAN-024-A1: a workflow step that calls an app

> **Updated 2026-12-28 for [ADR-024-E3](../adr/ADR-024-E3-a-repeated-walk-keeps-its-first-answer.md) (TICK-1902).** A workflow step that is repeated keeps the choice that it saved first. TICK-1843 and TICK-1844 have new text; see [Changes for ADR-024-E3](#changes-for-adr-024-e3). No new task, and the order stays. **Changed 2027-01-02 ([PLAN-032](plan-adr-032.md), D-32-2):** S128 (TICK-2053, task P32-03) builds E3-1, E3-2 and E3-4, because the approvals come before S116. TICK-1843 keeps E3-3. TICK-1843 also follows [ADR-024-E2](../adr/ADR-024-E2-late-attempts-the-fence-accepts.md).

## Summary

**Decided: two stories, both after the apps platform. The first teaches our workers the step, with all safety rules. The second, one release later, lets administrators publish it and brings the screens.**

| Order | Story | Issue | What people get | Starts after |
|---|---|---|---|---|
| 1 | **S116** (release N) | TICK-1838 | A prepared workflow runs an app, as a form or as code. Lost answers, stop and Retry are safe. Publishing is refused | S94, S88 |
| 2 | **S117** (release N+1) | TICK-1839 | The step in the builder, on the run page and in the app pages | S116 released, S99, Stitch |

**The one risk that matters most: a second call to an outside system, or a run and its app that don't end together.** The lock order has never been run. Its first proof is CI-W4 in P24A1-05, which must fail when the order is reversed.

**Priority is low.** Nothing here can start now, and no higher-priority story waits for it.

```mermaid
flowchart LR
  S97["S97 app code<br/>reacts to tickets"]:::ext --> S94["S94 calls to<br/>outside systems"]:::ext
  S87["S87 builder"]:::ext --> S88["S88 Retry"]:::ext
  S94 --> A2
  S88 --> A2
  subgraph S116["S116 workers learn the step (release N)"]
    A2["02 tables"] --> A3["03 app functions<br/>form or code"] --> A4["04 the step"] --> A5["05 stop, retry,<br/>all endings"] --> A6["06 who sees<br/>the result"] --> A7["07, 08<br/>kit, handbook"]
  end
  A7 --> B9
  S99["S99 app screens"]:::ext --> B9
  ST["01 Stitch"] --> B10
  ST --> B11
  subgraph S117["S117 administrators use it (release N+1)"]
    B9["09 check, publish,<br/>upgrade, switch"] --> B10["10 builder"]
    B9 --> B11["11 run page,<br/>app pages"]
    B10 --> B12["12, 13<br/>kit, handbook"]
    B11 --> B12
  end
  classDef ext fill:#eee,stroke:#999,color:#222,stroke-dasharray: 4 3
```

## Tasks

All are in `backlog`. Issue numbers run without a gap from TICK-1840 (P24A1-01) to TICK-1852 (P24A1-13).

| Task | Issue | Story | Role | What | Depends on |
|---|---|---|---|---|---|
| P24A1-01 | TICK-1840 | — | UX Design Lead | Stitch: eight screens for S117 | TICK-1755; released when S116 starts |
| P24A1-02 | TICK-1841 | S116 | `postgres-dev` | Kind `workflow`, two indexes, `workflow_app_use`, the stop policy | story start |
| P24A1-03 | TICK-1842 | S116 | `core-dev` | `on.workflow`, form apps, pool `form`, `acted` | 02 |
| P24A1-04 | TICK-1843 | S116 | `core-dev` | Booking, waiting, ways out, fence, a repeated walk's answer from the stored call (E3-3), the app as a reader of the path, loops | 03 |
| P24A1-05 | TICK-1844 | S116 | `core-dev` | Stop, retry and where it starts (E3-5), the path check again when the app starts (E3-R4), every close, the lock order | 04 |
| P24A1-06 | TICK-1845 | S116 | `backend-dev` | Run page data and the app's list; hidden results | 05 |
| P24A1-07, 08 | TICK-1846, 1847 | S116 | `qa`, Technical Lead | Kit; handbook | 06; all |
| P24A1-09 | TICK-1848 | S117 | `backend-dev` | Step types, check, publish, safe upgrades, the operator's switch | story start |
| P24A1-10 | TICK-1849 | S117 | `frontend-dev` | Builder, workflow list | 09, 01 |
| P24A1-11 | TICK-1850 | S117 | `frontend-dev` | Run page, stop dialog, app dialogs, approver's view | 09, 01 |
| P24A1-12, 13 | TICK-1851, 1852 | S117 | `qa`, Technical Lead | Kit; handbook | 10, 11; all |

**Critical path:** S94 and S88, then 02 to 08, a release, 09, 10 or 11, 12, 13. **Size, a guess from tasks of similar shape:** 1 to 3 agent runs per task, 15 to 30 in all, plus reviews. P24A1-04 and 05 are the least certain. No dates and no gantt: the start depends on the queue in front of S94 and S88.

**Reviewers:** the Security & Multi-Tenancy Reviewer on every story task but the handbook; the Postgres & Data Modeling Specialist on 02, 03, 04, 05 and 09; the Technical Architect on 04, 05 and 09; the UX Design Lead on 10 and 11.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-24A1-1** | **The step doesn't come before the engine.** There is no cheap split. A form app needs no engine, but it needs nearly all the rest: tables, queue and attempts, publishing and the second admin (S96), the check on every request, masks and ticket writes (S97), and all of S94. Coming first would save only the engine itself (P26-04, SP-2) and mean cutting S96, S97 and S94 in two. |
| **D-24A1-2** | **Form apps and code ship in one story.** The ADR has them as slices 1 and 2, because code would wait for the engine. With D-24A1-1 the engine is there first. What is left for code is small: hand over the inputs, take the result (P24A1-03). |
| **D-24A1-3** | **The two stories are the two releases.** S116 refuses to publish the step with `not_available_yet`. Its kit puts prepared workflows into the test database, as S90 does for retries. Stop, Retry and hidden results are all in S116, so no release has the step without them. |
| **D-24A1-4** | **The check of the workers reads two queues.** ADR-012-E5 checks `nava-tq`. App executions run on `nava-app-tq`, and an older worker there doesn't know form apps. |
| **D-24A1-5** | **Two prerequisites that the ADR doesn't name.** S88, because the retry route is there and P24A1-05 changes it (it brings S89, which has the stop). S99, because the upgrade dialog and the version page are there. |
| **D-24A1-6** | **`unanswered` is kept from S94 on, for every kind of execution,** in the transactions that claim a call or store its result (TICK-1715). So its order of locks is tested with the code that needs it. **`acted` comes with S116 and only for executions that a workflow started,** because nothing else reads it. |
| **D-24A1-7** | **One function starts an attempt and one closes an execution** (TICK-1752). S116 adds the run's lock there, in one place, instead of in each of ADR-026's closes. |
| **D-24A1-8** | **The approver needs no new screen in S116.** S96's page shows the whole manifest as text, so every input value is on it. S117 adds the readable form. |
| **D-24A1-9** | **No grooming meeting** (as D-26-12): three reviewers checked the design twice. Fresh readers checked both stories: no blocker, two mistakes in the texts corrected. Tasks get that check just before their story is released, against what S88, S94, S96 and S97 built by then. |
| **D-24A1-10** | **Replaced 2027-01-02 by PLAN-032, D-32-2:** the rule goes first, in S128. Before: **TICK-1843 carries E3-1 to E3-4 in its one PR** (2026-12-28). The rule changes `NextStep`, which that task rewrites anyway, and the prototype is a small patch. A split would add a review and a CI round, and CI-W10 (f) to (k) need the real booking. Inside the PR, the rule's commits come first. **If the task turns out too big for one PR, the rule goes first as its own PR;** the booking never merges without it. |

## Changes for ADR-024-E3

| Decision or risk | Where |
|---|---|
| E3-1, E3-2, E3-4: a repeat returns the saved step; two looks, both compare the tenant | S128 (TICK-2053), P32-03 |
| E3-3: `app_wait` from the stored execution only; row gone: `app_result_expired` | TICK-1843 |
| E3-5: Retry starts at the step that the failed walk saved, or else at the failed step | TICK-1844 |
| E3-R4: the A1-10b check again when an attempt starts | TICK-1844; its PR closes AR-TICK-1892-04 |
| E2-R1 goes away | S128 (TICK-2053), P32-03; its PR closes AR-TICK-1891-01 |
| A run restarted at its saved step isn't taken for a repeat | Moves have no task yet: noted in [PLAN-021](plan-adr-021.md#what-moves-must-cover-for-workflow-positions) |

**For [ADR-012-A3](../adr/ADR-012-A3-one-exit-from-an-ai-step.md) (2026-12-29):** TICK-1843 counts an AI step on a path before the app as a choice that looks at every field. TICK-1844 keeps Retry's two refusals for AI steps in front of its table, and tests them (its CI-14).

TICK-1589 doesn't change. TICK-1843 no longer waits for TICK-1892, which is done; TICK-1842 holds it back, and since 2027-01-02 also S128 (TICK-2053).

## Confirmed by the Solution Architect

PLAN VERDICT: APPROVED on 2026-12-26 (TICK-1837). None of the answers needs an erratum.

| # | Question | Answer |
|---|---|---|
| **C1** | Keep the order, and merge the slices (D-24A1-1, D-24A1-2)? | Yes to both |
| **C2** | When is `may_have_sent` true? | False while the execution is open. Once it is closed: if `unanswered` is true, or if `acted` is true and it didn't end normally (stopped, timed out, failed). **Accepted:** it is also true if the app only changed the ticket. My proposal was wrong: it would have been true after every success, and it needed a fact that no column stores |
| **C3** | `unanswered` for every kind, `acted` only for `workflow` (D-24A1-6)? | Yes |
| **C4** | Does a version with only form handlers need a `check` run? | No. It is `ready` only if every manifest rule passed in the same request |
| **C5** | How many results may a form handler have? | Exactly one |
| **C6** | Who creates the 5 `form` rows? | The tenant's first publish of a form handler, in its transaction. Two at once still leave exactly 5 |

**Two more corrections, both in the tasks:**
- **Retry after a loop stop** (P24A1-05): refused with 409 `not_retryable` before the Retry table is read. Such an execution has `acted` = false, so the table alone would have booked a new one.
- **Lock order in P24A1-04:** each close there writes the signal's number into the run's row, so it locks the run before the execution. The other closes and the proof (CI-W4) stay in P24A1-05.

## Changes to issues that existed already

| Issue | Change |
|---|---|
| TICK-1748 (SP-1) | Measures the final row: `acted`, `unanswered`, `pool`, and PLAN-026's `app_id` and `engine_losses` |
| TICK-1750 (P26-03) | The three columns from the first migration on, with rights and the trigger on `acted`; tests |
| TICK-1752 (P26-05) | D-24A1-7; the slot claim names `pool = 'engine'` |
| TICK-1753 (P26-06) | `runtime: request` and `on.workflow` are `not_available_yet` until S116 |
| TICK-1759 (P26-12) | Closes through the one function; ticket, then execution |
| TICK-1715 (P23A1-09, S94) | `unanswered`, with its order and tests |
| TICK-1766 (P26-19, S98) | A `kv` write sets `acted`; whichever of S98 and S116 is second does it |

**Checked, nothing to change:** TICK-1758 only inserts executions, and the defaults fill the new columns; P24A1-04 changes its hourly count. TICK-1714 makes no `once` call. TICK-1763's test call takes no slot, may only read, and closes through the one function.

**PLAN-026, D-26-11, is replaced by this plan.** It says that RFC-056 isn't accepted and that its columns come later. The three columns above are in P26-03 now; the rest is P24A1-02.

## Contracts between the tasks

1. **`app_execution` of kind `workflow`** (02 builds; 03 to 06 use): the CHECK in RFC-056 §4. One row per run and step.
2. **`workflow_app_use`** (02 builds; 04 reads; 09 writes): from a step to an installation and a handler. Until 09, only tests and the kit write it.
3. **`app_execution.result`** (03 writes; 04 reads): a key from the manifest, or empty.
4. **`acted`, `unanswered`** (03 and TICK-1715 write; 04, 05 and 06 read): nothing reads the call rows once an execution is closed.
5. **`AppCalls`** (04 builds; 05 extends the close): the interpreter's only way to an execution.
6. **Codes:** `app_off`, `app_removed`, `handler_changed`, `choice_hidden_from_app`, `app_timeout`, `loop_limit`, `app_result_expired`, `app_may_have_acted` (04 and 05 write; 06 returns; 11 has a sentence for each).
7. **`GET /workflow-step-types`, `used_by_workflows`** (09 builds; 10 and 11 use).

## Files, and who else changes them

| Files | This plan | Also |
|---|---|---|
| `db/migrations`, `db/grants.yaml`, `internal/tenancy/isolation` | S116; S117 for the switch | nearly every story with a table |
| `internal/workflow`, `internal/workerguard` | S116 | S36, S40, S81, S82, S88, S89, S90 |
| `internal/apphost`, `internal/connection` | S116 | S94, S96, S97, S98 |
| `internal/requestapp` (new) | S116 | none |
| `api`, `internal/server`, `internal/appinstall`, `sdk/ts` | S116, S117 | nearly every story |
| `console/src/admin` | S117 | S87, S88, S92, S96, S99 |

Two open stories never change the same hand-written code. So S116 isn't open together with S40, S98 or a story of PLAN-024, and S117 waits for S99.

## Upgrade

1. **S116:** migrations, both `nava-worker` deployments, then `nava-core`. Nobody can publish the step, so an old `nava-core` never meets a run that uses it.
2. **S117:** `nava-core`. Then an operator turns the switch on. It stays off while a worker from before S116 reads either queue.
3. **After the first publish,** nobody goes back below S116. That is a rule in the release runbook; no code enforces it.
4. **Workers must show their release in their Temporal identity by S116** (TICK-1354 builds that for S40). If it isn't on `main` when S116 starts, P24A1-04 gets it, because S117 can't check workers that don't show it.

## The cut

| Left out | Trigger to revisit | Owner |
|---|---|---|
| Steps that name a connection directly | None: rejected by the ADR | Solution Architect |
| Free-text inputs | A real need; then with a second admin at publish | Solution Architect |
| Step outputs | A workflow needs an answer that belongs on no record | Solution Architect |
| Retry with a warning | Second complaint about a refused Retry (R1) | Solution Architect |
| A load test of the 5 `form` places | `app_timeout` above 1% of app steps (R5). It needs a CPU slot from the owner | Technical Lead |

No isolation, exactly-once or visibility work is cut.

## Where each acceptance test is

| Test | Task |
|---|---|
| CI-W1 | 04; 07 and 12 on the whole stack |
| CI-W2 | 04; 07 on the whole stack |
| CI-W3 | 04 |
| CI-W4 | 05 |
| CI-W5 | 05 |
| CI-W6 | 03 (inputs, templates), 04 (path, `records:read` removed), 06 (reader); 07 on the whole stack |
| CI-W7 | 04 (runs), 09 (publish, upgrade, switch on); 12 on the whole stack |
| CI-W8 | 04 |
| CI-W9 | 02 (database), 04 (booking), 09 (publish); 07 on the whole stack |
| CI-W10, (a) to (k) | 04 |
| CI-11, the changes of ADR-024-E3; its rows on order and tenant, early wake, statement count, clean CI run, no loops | 04 |
| Retry (E3-5); a field hidden between booking and start (E3-R4) | 05 |
| CI-W11 | 03; 07 on the whole stack |
| API scenarios of RFC-056 §4 | 03 (versions), 05 (stop, retry), 06 (runs, executions), 09 (the rest) |

| Not verified yet | Task |
|---|---|
| The lock order | 05 (CI-W4) |
| The `form` pool and its limit of 5 | 03 (CI-W11) shows that it works. The number stays marked unverified in `docs/budgets.md` |
| The path check on a real definition | 04 (CI-W6) |
| What the columns add to a ticket save | TICK-1748 (SP-1) |

## Invariants check (ADR-001)

| # | Where it is enforced |
|---|---|
| I1 to I3 | 02: forced row security, one narrow right for `nava_app`; 04: tenant from the run's verified header |
| I4, I5 | 03: the app writes through the pipeline as its own account; 04: the app as a reader of the path; 05: the same check again when the app starts; 06: hidden results |
| I6 | 04: the relay starts the execution and delivers the signal; only ids, a word and `due_at` in history |
| I7 | 04 (booked once, a repeat keeps its first choice, `on_unknown`), 05 (retry, where it starts, one end), TICK-1715 (`once`). Limit: an operation wrongly declared `keyed` or `repeatable` can act twice |
| I8 | 03: a form isn't code; code runs only in the engine |
| I9 | 04: depth, and 20 an hour for events and workflows together |
