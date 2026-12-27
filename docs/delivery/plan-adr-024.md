---
type: plan
id: PLAN-024
title: Implementing ADR-024 (workflow builder and run view)
adr: "[[ADR-024-workflow-builder-and-run-view]] (ACCEPTED 2026-12-25, TICK-1563; PR #1453), with [[ADR-021-E1-position-fence-and-failed-runs]] (same PR)"
issue: TICK-1660
status: APPROVED (2026-12-25, PLAN VERDICT by the Solution Architect on TICK-1660, four fixes folded in)
date: 2026-12-25
owner: Technical Lead
---

# PLAN-024: workflow builder and run view

> **Order, 2026-12-27** (vknavaladi, [decision of 2026-12-27](decisions/2026-12-27-workflows-ai-connectors-first.md)): S89 starts when S36, S80 and S85 are merged. S81 no longer waits for S89: it starts when S80 is merged. S90, S87 and S88 follow, once S82 and S89 are merged. This replaces D-24-1. An AI step in the builder is a gap, TICK-1871, in `backlog`.

## Summary

**Decided: the run view comes first.** It makes failed runs visible, lets an administrator stop a wrong workflow, and doesn't wait for S81 or S82.

| Order | Story | Issue | What people get | Starts after |
|---|---|---|---|---|
| 1 | S36, grown | TICK-1329 | Nothing on screen. A failed run is stored as failed, with step and reason | S71 merged |
| 2 | **S89** | TICK-1677 | A ticket shows its workflows. An administrator opens a run and stops it | S36, S80, S85; Stitch for the screens |
| 3 | **S90** | TICK-1678 | Draft, check, publish and switch off a workflow, by API | S82, S89 |
| 4 | **S87** | TICK-1679 | Draw a workflow, or build it by keyboard | S90; Stitch |
| 5 | **S88** | TICK-1680 | A board of all runs, and retry | S90 **released**, S87, S81 |

S85 (TICK-1661) and S86 (TICK-1662) belong to PLAN-023, connectors and stored secrets. **SP-3 passed on 2026-12-25** (TICK-1654): storage holds at 800,000 records, with the step in the open-runs index.

**The one risk that matters most:** hiding. A step, a result or a mere count can tell a reader what a hidden field holds. So one function decides it for the ticket, the run page and the board (P24-05). It hides whatever it can't work out. Security reviews every PR that uses it.

**Waiting on others now:**

| What | Who | Holds up |
|---|---|---|
| Erratum ADR-024-E1 (C3 below) | Solution Architect | Only P24-04's second PR |
| 4 Stitch screens (TICK-1655), from 26 December on | UX Design Lead | One for P24-07, three for S87 |
| S71 (TICK-1506) | Delivery squad | S36 |

```mermaid
flowchart LR
  S71["S71"]:::ext --> S36["S36<br/>numbers, outcome,<br/>position"]
  S36 --> S80["S80<br/>rest of it"]:::ext
  S80 --> S85["S85<br/>secret store"]:::ext
  S85 --> S89["S89<br/>run view, stop"]
  ST["Stitch"]:::ext --> S89
  S89 --> S81["S81, S82<br/>rule steps"]:::ext
  S81 --> S90["S90<br/>drafts, publish"]
  S90 --> S87["S87<br/>builder screens"]
  ST --> S87
  S87 --> S88["S88<br/>board, retry"]
  S90 -->|released| S88
  classDef ext fill:#eee,stroke:#999,color:#222,stroke-dasharray: 4 3
```

## Tasks

| Task | Story | Role | What | Depends on |
|---|---|---|---|---|
| TICK-1345 | S36 | `postgres-dev` | Signal numbers (unchanged) | S71 |
| **P24-01** TICK-1676 | S36 | `core-dev` | Two failed histories first; outcome, failed step and code; `ApplyStep` refuses for a closed run | TICK-1345 |
| TICK-1589 | S36 | `core-dev` | Position, "came from" step, fence, `definition_id`, purge rule | P24-01 |
| TICK-1346, 1347 | S36 | `qa`, Technical Lead | Kit, handbook | TICK-1589 |
| P24-02 | S89 | `postgres-dev` | Step log, open-runs index, stop rights, chain of starters | story start |
| P24-03 | S89 | `core-dev` | Write the log; read `result` | P24-02 |
| P24-04 | S89 | `core-dev` | Temporal policy as a PR of its own, then the hourly check | Policy: none. Check: P24-02 |
| P24-05 | S89 | `backend-dev` | Who sees what; the two read routes | P24-02, P24-03 |
| P24-06 | S89 | `backend-dev` | Stop route | P24-05 |
| P24-07 | S89 | `frontend-dev` | Ticket card, run page | P24-05, P24-06, Stitch |
| P24-08, 09 | S89 | `qa`, Technical Lead | Kit, handbook | P24-04, P24-07 |
| P24-10 | S90 | `core-dev` | One package per step type; `on_rejected`, with its hiding rule | — |
| P24-11 | S90 | `postgres-dev` | Drafts, on/off, `layout`, retry columns | — |
| P24-12 | S90 | `backend-dev` | All definition routes | P24-10, P24-11 |
| P24-13 | S90 | `core-dev` | Relay and workers understand a retry's start row | P24-10, P24-11 |
| P24-14, 15 | S90 | `qa`, Technical Lead | Kit, handbook | P24-12, P24-13 |
| P24-16 | S87 | `frontend-dev` | List, outline, step forms | Stitch |
| P24-17 | S87 | `frontend-dev` | Canvas | P24-16 |
| P24-18 | S87 | `frontend-dev` | Check and publish | P24-16 |
| P24-19, 20 | S87 | `qa`, Technical Lead | Kit, handbook | P24-17, P24-18 |
| P24-21 | S88 | `core-dev` | `ClaimRetryStart`, retry route | — |
| P24-22 | S88 | `backend-dev` | Board route, failed-runs index | P24-21 |
| P24-23 | S88 | `frontend-dev` | Board, **Retry** | P24-21, P24-22, Stitch |
| P24-24, 25 | S88 | `qa`, Technical Lead | Kit, handbook | P24-23 |

S89 has eight tasks, because it needs five roles and its Temporal policy needs a review of its own.

```mermaid
gantt
  dateFormat YYYY-MM-DD
  axisFormat day %j
  title Agent-days of work per story, without the stories between them (guesses)
  section S36
  TICK-1345 :a, 2026-01-01, 2d
  P24-01 :b, after a, 3d
  TICK-1589 :c, after b, 3d
  Kit, handbook :d, after c, 2d
  section S89
  P24-02 :e, after d, 2d
  P24-04 :f, after e, 3d
  P24-03 :g, after e, 2d
  P24-05 :h, after g, 4d
  P24-06 :i, after h, 2d
  P24-07 :j, after i, 3d
  Kit, handbook :k, after j, 2d
  section S90
  P24-10 :l, after k, 4d
  P24-12 :m, after l, 4d
  Kit, handbook :n, after m, 2d
  section S87
  P24-16 :o, after n, 4d
  P24-17 :p, after o, 3d
  Kit, handbook :q, after p, 2d
  section S88
  P24-21 :r, after q, 3d
  P24-22 :s, after r, 3d
  P24-23 :t, after s, 2d
  Kit, handbook :u, after t, 2d
```

**Size:** about 10 agent-days for S36, 15 for S89, 10 for S90, 9 for S87 and 10 for S88, along each story's longest path, with one review round per task. All are guesses based on earlier stories. P24-05 is the least certain. **Critical path to the first visible result:** S71, S36, S80, S85, P24-02, P24-03, P24-05, P24-06, P24-07.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-24-1** | **After S80: the secret store (S85), then S89, then S81.** All three change the same database and API files, so they can't be open together. S85 goes first: it has high priority on the board, S89 and S81 have medium, and webhooks (S34) wait for it. S89 goes before S81 because it helps with workflows people already have. **Cost:** the run view waits for S85, and S81 and S82 start about 15 agent-days later than without S89. S86 has medium priority too and also needs S38; it takes its turn when S38 is merged. The owner can turn the order around before a story starts, without a change to the tasks. **Replaced 2026-12-27:** [decision of 2026-12-27](decisions/2026-12-27-workflows-ai-connectors-first.md). |
| **D-24-2** | **TICK-1589 is split in two.** With ADR-024 it had grown to the interpreter, the fence, outcomes, the write check and purge, which is more than one agent can do in one PR. The outcome and the write check are now P24-01, and go first, because the failed histories must be recorded before the interpreter changes. Both are in S36, so they ship in one release, as the ADR asks. ADR-021-E1 and the ADR say "TICK-1589 builds this"; read that as both. |
| **D-24-3** | **Tasks of S87 to S90 are written just before each story starts** (as D-19-4). S80 to S82 change the same files first. Each story names its tasks, roles, tests and dependencies now. S36's two tasks are written in full. |
| **D-24-4** | **`result` is read in S89 and published in S90.** S89 can then show "Finished: Approved", and an older release never meets a definition it can't read. S89's kit inserts such a definition by SQL, as S81's kit does. The empty columns `name`, `labels` and `result_labels` come with S89; without a label the key is shown. |
| **D-24-5** | **Where two stories meet, the second one joins them up.** For S89 and S81: the hiding rules for `action` and `rules` steps, and the chain of starters. For S89 and S38: stopping AI child runs. S38 and S81 say so. Until then S89 hides every step type it doesn't know. It does know `update_record`, so the rule for `on_rejected` is in P24-10, before publish accepts it. |
| **D-24-6** | **The engine's half of retry ships in S90,** so the route in S88 opens one release later, as the ADR requires. |
| **D-24-7** | **"Needs attention" is set at 5 failed tries** of the same workflow task (`PendingWorkflowTask.Attempt`). The ADR leaves the number to the plan. Only runs that are an hour late are checked, so a short outage doesn't set it. A guess; it is one constant. |
| **D-24-8** | **A run cancelled in Temporal closes itself as `stopped`,** as the hourly check would. The closing activity also gets the definition version's id, so that "no step" can become the start step's id. All its inputs stay UUIDs. |
| **D-24-9** | **A failed final close isn't a failed run.** If every step succeeded and only the close failed, the row stays open. The hourly check closes it as `completed`: see C3 below. |
| **D-24-10** | **No CPU slot beyond SP-3.** The counts for a reader with limited access have little room: 345 of 350 ms. P24-22 compares its query plans with SP-3's. A difference is fixed in that task. |
| **D-24-11** | **No grooming meeting** (precedents D-16-7, D-18-6): the ADR had a critique round, a re-check and rulings. Fresh readers checked the four stories and S36's two code tasks. They found no blocker; the larger gaps are answered in the texts. |

## Confirmed by the Solution Architect

| # | Question | Answer |
|---|---|---|
| **C1** | What does `GET /workflow-runs/{id}` answer staff who are neither tenant admin nor auditor? The ADR names only the requester (404) | The same 404 for every id, decided from the verified role before the run is read. A 403 only for outside users. A requester who is a tenant admin or auditor still gets an answer |
| **C2** | And `:stop` and `:retry`? | 403 before anything is read. An administrator account that isn't a person gets the same |
| **C3** | A run whose steps all succeeded but whose close failed: may the hourly check write `failed`? | No. If Temporal says failed or timed out **and** the saved step is an `end` step of the run's own definition version, it closes as `completed`. If that version can't be read, or for any other status, the ADR's table stands. Erratum ADR-024-E1 records this |

## Contracts between the tasks

**1 · Columns on `workflow_ref`.** P24-01: `outcome`, `failed_step_id`, `failure_code`. TICK-1589: the position, `walk_step_id`, `walk_scheduled_at`, `walk_attempt`, `definition_id`. P24-02: `needs_attention_at`, chain of starters. P24-11: `retry_of`, `write_key_run_id`.

**2 · `StepRef`** (TICK-1589 sends, P24-03 stores): `from_step_id` and `from_exit`, both UUIDs. `from_exit` comes from one fixed table in `internal/workerguard`; the API returns the word.

**3 · Run in the API** (P24-05 and P24-06 build it, P24-07 uses it; both agree on `openapi.yaml` before P24-07 starts):

| Field | On the ticket's list | On one run |
|---|---|---|
| `id`, `workflow {key, name}`, `state`, `result {key, label}` | Yes; `result` is left out if there is none **or** it is hidden | Yes |
| `can_view` | Yes: shows **View run** | — |
| `can_stop`, `needs_attention`, `steps`, `further_steps_hidden`, `earlier_steps_not_recorded`, `failure {step, code}`, times | — | Yes, as D8 allows |

`state` is `running`, `waiting`, `finished`, `failed`, `stopped`, `not_recorded` or `unknown`.

**4 · Who may see what** (P24-05 builds it; P24-06, P24-21 and P24-22 use it): one function from a definition version, the reader's mask and the run's chain of starters to "run hidden", the hidden steps, and "has a hidden choice". No other code decides this.

## Files, and who else changes them

| Files | This plan | Also |
|---|---|---|
| `db/migrations`, `db/grants.yaml`, `internal/tenancy/isolation`, `internal/db` | S36, S89, S90, S88 | S72, S73, S37, S80, S81, S64, **S85, S86** |
| `internal/workflow/{def,interp}`, `internal/workerguard`, `cmd/nava-worker` | S36, S89, S90 | S81, S38, **S86** (`cmd/nava-worker`) |
| `internal/records/pipeline` | S36 (one hook) | S80, S81 |
| `internal/outbox`, `internal/relay`, `internal/purge`, `internal/records/cascade` | S36, S90, S88 | S81, S64 |
| `internal/workflowdefs`, `internal/datesweep`, `internal/records/pipeline/eventsink` | S90 | S82, S40 |
| `api`, `internal/server`, `sdk/ts` | S89, S90, S88 | S72 to S74, S80 to S82, S64, **S85, S86** |
| `console/src/admin`, `console/src/workspace` | S89, S87, S88 | S74 |
| `temporal-server/authz` | P24-04 | S38, S64 |

No two open stories change the same file, so these stories run one after another. **P24-04's policy PR is the exception:** it goes straight into `main` as soon as no open story touches `temporal-server/authz`.

## Upgrade

1. **S36:** migrations, stop **all** old workers, start the new services. An old worker sends no "came from" step, and the fence would refuse its walks.
2. **The Temporal policy** from P24-04, before S89's workers.
3. **S89:** the stop route is safe because S36's workers already refuse writes for a closed run.
4. **S90, then S88:** S90 must be running everywhere before S88's retry route opens.

## The cut

| Left out | Trigger to revisit | Owner |
|---|---|---|
| AI drafts a workflow (D10) | Its own amendment is accepted | Solution Architect |
| Runs counted per result | A tenant asks | Technical Lead |
| Builder on phones | Dropped by the owner (TICK-1655, 2026-12-25) | — |
| An answer for the person who raised the request | The owner asks | Solution Architect |

No isolation, replay or exactly-once work is cut.

## Where each acceptance test is

| CI | Task |
|---|---|
| 1 | P24-12 (API), P24-16, P24-17 (screen) |
| 2 | P24-16, P24-19 |
| 3, 4 | P24-12, P24-18 |
| 5 | P24-01; the unlisted field: P24-10 |
| 6 | P24-01 |
| 7 | P24-13 (engine), P24-21 (route) |
| 8 | P24-05; retried runs: P24-21; board: P24-22; a refused `update_record`: P24-10; `action` and `rules` steps: D-24-5 |
| 9 | P24-05, P24-06, P24-12, P24-21, P24-22 |
| 10 | P24-17, P24-19 |
| 11, 12 | TICK-1589 (position), P24-03 (log) |
| 13 | P24-01 (the write), P24-06 (the route) |
| 14 | P24-04 |
| 15, 16 | P24-10 |
| Isolation suite | P24-01, TICK-1589, P24-02, P24-11, P24-21 |

## Invariants check (ADR-001)

| # | Where it is enforced |
|---|---|
| I1, I2 tenants apart | P24-02 (forced row security, stop policy); P24-04 (the port builds the id from the verified tenant) |
| I3 least privilege | P24-02: `nava_app` updates only two columns, on open runs, and only to `stopped` |
| I4 one write path, with audit | P24-01 (hook inside the pipeline); P24-06 and P24-21 (audit entry in the same transaction) |
| I5 no leak by reading | P24-05, P24-22 |
| I6 replay, ids only in history | P24-01 (failed histories first, `GetVersion`); TICK-1589; P24-10 |
| I7 nothing twice | TICK-1589 (fence); P24-13 and P24-21 (first run's write key, unique `retry_of`) |
| I8 contracts; configuration, not code | P24-10 (the interpreter's three ports); P24-12 (workflows change through the API only) |
| I9 loops stop | P24-01 (`loop_limit` code); P24-21 (never after a loop stop) |
