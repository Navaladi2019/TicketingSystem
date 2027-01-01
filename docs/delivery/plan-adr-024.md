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

> **Order, 2026-12-27, second change** (vknavaladi: workflows first; PLAN VERDICT: APPROVED by the Solution Architect on TICK-1678): **S36, then S90, then S87 with S89 beside it.** S81, S82 and S88 follow (changed 2026-12-30, next note). S90 and S87 no longer wait for S80, S81, S82, S85 or S89. This replaces D-24-1 and the order of that morning ([decision](decisions/2026-12-27-workflows-ai-connectors-first.md)). An AI step in the builder is a gap, TICK-1871, in `backlog`.

> **Order, 2026-12-30** ([decision](decisions/2026-12-30-s88-before-s81.md); ORDER VERDICT: APPROVED by the Solution Architect on TICK-1680): **S88 goes before S81.** It starts when S89 and S87 are in `main`. S81 joins the two up (D-24-14).

> **S88 as built, 2027-01-01** ([decision](decisions/2027-01-01-s88-as-built.md)): auditors also get the audit log in the console, and what Retry does at an AI step moves to S38 (TICK-1977).

## Summary

**Decided: the builder comes first** (D-24-12), with the run view beside its screens. The first builder has no `action` and `rules` steps; it can still assign a ticket with `update_record`. **Until S89 is in `main`, nobody but our operators can stop a run, so no customer goes live before that.**

| Order | Story | Issue | What people get | Starts after |
|---|---|---|---|---|
| 1 | S36, grown | TICK-1329 | Nothing on screen. A failed run is stored as failed, with step and reason | S71 merged |
| 2 | **S90** | TICK-1678 | Draft, check, publish and switch off a workflow, by API | S36 |
| 3 | **S87** | TICK-1679 | Draw a workflow, or build it by keyboard | S90; Stitch |
| 3 | **S89** | TICK-1677 | A ticket shows its workflows. An administrator opens a run and stops it | S90; Stitch for the screens |
| 4 | **S88** | TICK-1680 | A board of all runs, and retry | S87 and S89 in `main`. S90 is in `main`, which is enough while no installation exists |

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
  S36 --> S90["S90<br/>drafts, publish"]
  S90 --> S87["S87<br/>builder screens"]
  S90 --> S89["S89<br/>run view, stop"]
  ST["Stitch"]:::ext --> S87
  ST --> S89
  S87 --> S88["S88<br/>board, retry"]
  S89 --> S88
  S88 --> S81["S81, S82<br/>rule steps"]:::ext
  classDef ext fill:#eee,stroke:#999,color:#222,stroke-dasharray: 4 3
```

## Tasks

| Task | Story | Role | What | Depends on |
|---|---|---|---|---|
| TICK-1345 | S36 | `postgres-dev` | Signal numbers (unchanged) | S71 |
| **P24-01** TICK-1676 | S36 | `core-dev` | Two failed histories first; outcome, failed step and code; `ApplyStep` refuses for a closed run | TICK-1345 |
| TICK-1589 | S36 | `core-dev` | Position, "came from" step, fence, `definition_id`, purge rule | P24-01 |
| TICK-1346, 1347 | S36 | `qa`, Technical Lead | Kit, handbook | TICK-1589 |
| P24-02 | S89 | `postgres-dev` | Step log, stop rights, chain of starters | story start |
| P24-03 | S89 | `core-dev` | Write the log | P24-02 |
| P24-04 | S89 | `core-dev` | Temporal policy as a PR of its own, then the hourly check | Policy: none. Check: P24-02 |
| P24-05 | S89 | `backend-dev` | Who sees what, by each step package's declaration; the two read routes; the warning `result_hidden_for_some` | P24-02, P24-03 |
| P24-06 | S89 | `backend-dev` | Stop route | P24-05 |
| P24-07 | S89 | `frontend-dev` | Ticket card, run page | P24-05, P24-06, Stitch |
| P24-08, 09 | S89 | `qa`, Technical Lead | Kit, handbook | P24-04, P24-07 |
| P24-10 TICK-1881 | S90 | `core-dev` | One package per step type, with its form description; read `result`; `on_rejected`, with the `apply` instruction and the stored way out | S36, P24-11 |
| P24-11 TICK-1882 | S90 | `postgres-dev` | Drafts, on/off, `layout` and names, retry columns, way out of a step, open-runs index | S36 |
| P24-12 TICK-1883 | S90 | `backend-dev` | All definition routes | P24-10, P24-11 |
| P24-13 TICK-1884 | S90 | `core-dev` | Relay and workers understand a retry's start row | P24-10, P24-11 |
| P24-14, 15 TICK-1885, 1886 | S90 | `qa`, Technical Lead | Kit, handbook | P24-12, P24-13 |
| P24-16a TICK-1880 | S87 | `frontend-dev` | Drawing area and outline on sample data, in the `drafts` build | — |
| P24-16 | S87 | `frontend-dev` | List, outline, step forms | Stitch |
| P24-17 | S87 | `frontend-dev` | Canvas | P24-16 |
| P24-18 | S87 | `frontend-dev` | Check and publish | P24-16 |
| P24-19, 20 | S87 | `qa`, Technical Lead | Kit, handbook | P24-17, P24-18 |
| P24-21 TICK-1968 | S88 | `core-dev` | `ClaimRetryStart`, retry route, what a retried run shows. Without AI steps: S38 adds them (TICK-1977) | S89, S87 |
| P24-22 TICK-1969 | S88 | `backend-dev` | Board route, its two indexes, failed count in the workflow list | P24-21 |
| P24-23 TICK-1970 | S88 | `frontend-dev` | Board, **Retry**, run diagram, and the audit log for auditors. First a design step for six states that aren't drawn | P24-21, P24-22, Stitch |
| P24-24, 25 TICK-1971, 1972 | S88 | `qa`, Technical Lead | Kit, handbook | P24-23 |

S89 has six tasks (changed 2026-12-31 from eight): TICK-1957 (P24-02), TICK-1946 (P24-03, P24-04), TICK-1958 (P24-05, P24-06), TICK-1947 (P24-07), TICK-1959 (P24-08) and TICK-1960 (P24-09). It needs five roles, and its Temporal policy is a PR of its own.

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
  section S90
  P24-11 :k, after d, 2d
  P24-10 :l, after k, 4d
  P24-13 :l2, after l, 2d
  P24-12 :m, after l, 4d
  Kit, handbook :n, after m, 2d
  section S87
  P24-16 :o, after n, 4d
  P24-17 :p, after o, 3d
  Kit, handbook :q, after p, 2d
  section S89
  P24-02 :e, after n, 2d
  P24-04 :f, after e, 3d
  P24-03 :g, after e, 2d
  P24-05 :h, after g, 4d
  P24-06 :i, after h, 2d
  P24-07 :j, after i, 3d
  Kit, handbook :j2, after j, 2d
  section S88
  P24-21 :r, after j2, 3d
  P24-22 :s, after r, 3d
  P24-23 :t, after s, 2d
  Kit, handbook :u, after t, 2d
```

**Size:** about 10 agent-days for S36, 15 for S89, 12 for S90, 9 for S87 and 10 for S88, along each story's longest path, with one review round per task. All are guesses based on earlier stories. P24-05 is the least certain. **Critical path to the first visible result, the builder:** S36, P24-11, P24-10, P24-12, S90's kit, P24-16, P24-18.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-24-1** | **After S80: the secret store (S85), then S89, then S81.** All three change the same database and API files, so they can't be open together. S85 goes first: it has high priority on the board, S89 and S81 have medium, and webhooks (S34) wait for it. S89 goes before S81 because it helps with workflows people already have. **Cost:** the run view waits for S85, and S81 and S82 start about 15 agent-days later than without S89. S86 has medium priority too and also needs S38; it takes its turn when S38 is merged. The owner can turn the order around before a story starts, without a change to the tasks. **Replaced 2026-12-27** by D-24-12. |
| **D-24-2** | **TICK-1589 is split in two.** With ADR-024 it had grown to the interpreter, the fence, outcomes, the write check and purge, which is more than one agent can do in one PR. The outcome and the write check are now P24-01, and go first, because the failed histories must be recorded before the interpreter changes. Both are in S36, so they ship in one release, as the ADR asks. ADR-021-E1 and the ADR say "TICK-1589 builds this"; read that as both. |
| **D-24-3** | **Tasks of S87 to S90 are written just before each story starts** (as D-19-4). S80 to S82 change the same files first. Each story names its tasks, roles, tests and dependencies now. S36's two tasks are written in full. |
| **D-24-4** | **`result` is read in S89 and published in S90.** S89 can then show "Finished: Approved", and an older release never meets a definition it can't read. S89's kit inserts such a definition by SQL, as S81's kit does. The empty columns `name`, `labels` and `result_labels` come with S89; without a label the key is shown. **Replaced 2026-12-27** by D-24-12: all of it is in S90. |
| **D-24-5** | **Where two stories meet, the second one joins them up.** For S89 and S81: the hiding rules for `action` and `rules` steps, and the chain of starters. For S89 and S38: stopping AI child runs. S38 and S81 say so. Until then S89 hides every step type it doesn't know. **D8-a and D8-b (ADR-012-A3):** S89 builds the rules; S81, S88, S39 and S40 test them with their real steps. For `on_rejected`, P24-10 declares what the step reads and P24-05 hides by it (changed 2026-12-27). |
| **D-24-6** | **The engine's half of retry ships in S90,** so the route in S88 opens one release later, as the ADR requires. While no installation exists, S90 in `main` is enough (Solution Architect, 2026-12-30). |
| **D-24-7** | **"Needs attention" is set at 5 failed tries** of the same workflow task (`PendingWorkflowTask.Attempt`). The ADR leaves the number to the plan. Only runs that are an hour late are checked, so a short outage doesn't set it. A guess; it is one constant. |
| **D-24-8** | **A run cancelled in Temporal closes itself as `stopped`,** as the hourly check would. The closing activity also gets the definition version's id, so that "no step" can become the start step's id. All its inputs stay UUIDs. |
| **D-24-9** | **A failed final close isn't a failed run.** If every step succeeded and only the close failed, the row stays open. The hourly check closes it as `completed`: see C3 below. |
| **D-24-10** | **No CPU slot beyond SP-3.** The counts for a reader with limited access have little room: 345 of 350 ms. P24-22 compares its query plans with SP-3's. A difference is fixed in that task. |
| **D-24-12** | **S90 goes right after S36, then S87 with S89 beside it** (2026-12-27; approved by the Solution Architect on TICK-1678). Most of the old waits existed only because the stories change the same files. **What moves:** see the next table. **Cost:** S38 (the first AI step) and S81 start later, because neither can be open beside S90 or S89. **Dissent:** none. |
| **D-24-13** | **Switching a date workflow on again starts nothing that came due while it was off,** as for a new date trigger. Two exceptions leave the sweep state as it was: the workflow was switched off earlier the same day (in the tenant's time zone), or a publish with "include already due" hasn't been swept yet (`swept_through` is empty). Otherwise a switch-off by mistake would lose starts that ADR-019 D11 promises. P24-11 stores when it was switched off. A switched-off workflow still protects its date field, because otherwise it could not be switched on again. ADR-024 doesn't settle either; the Solution Architect confirmed both on TICK-1678, and P24-12 builds them. |
| **D-24-11** | **No grooming meeting** (precedents D-16-7, D-18-6): the ADR had a critique round, a re-check and rulings. Fresh readers checked the four stories and S36's two code tasks. They found no blocker; the larger gaps are answered in the texts. |
| **D-24-14** | **S88 goes before S81** (2026-12-30; approved by the Solution Architect on TICK-1680). It needs nothing from S81, and administrators get Retry sooner. By D-24-5, S81 (P19-19) then builds and tests retry, the board and the run page for `action` and `rules` steps. **Cost:** S81 and S82 start about 10 agent-days later, a guess. **Dissent:** none on the order. |

### What moved on 2026-12-27

| Part | From | To |
|---|---|---|
| Reading `result`; `name`, `labels`, `result_labels` | S89 | P24-10, P24-11 |
| Open-runs index, because `draft:check` counts open runs | P24-02 | P24-11 |
| `apply` instruction and the stored way out of a step, because `on_rejected` needs them | S81 (P19-18, P19-19) | P24-10, P24-11 |
| Hiding a step with `on_rejected` | P24-10 | P24-10 declares what it reads; P24-05 hides by it, with its CI-8 case |
| Warning `result_hidden_for_some` | S90 | P24-05 |
| `actions_changed`, `action_version`, warnings about actions, that half of CI-4 | S90 | S82 (P19-31) |
| Editors for `action` and `rules` in the builder | S87 | S82 (P19-32, new) |
| Failed-run count in the workflow list | S87 | S88 (P24-22) |
| Test of the on/off state for `start_workflow` | — | Whichever of P19-15 and P24-12 merges second |

## Confirmed by the Solution Architect

| # | Question | Answer |
|---|---|---|
| **C1** | What does `GET /workflow-runs/{id}` answer staff who are neither tenant admin nor auditor? The ADR names only the requester (404) | The same 404 for every id, decided from the verified role before the run is read. A 403 only for outside users. A requester who is a tenant admin or auditor still gets an answer |
| **C2** | And `:stop` and `:retry`? | 403 before anything is read. An administrator account that isn't a person gets the same |
| **C3** | A run whose steps all succeeded but whose close failed: may the hourly check write `failed`? | No. If Temporal says failed or timed out **and** the saved step is an `end` step of the run's own definition version, it closes as `completed`. If that version can't be read, or for any other status, the ADR's table stands. Erratum ADR-024-E1 records this |

## Contracts between the tasks

**1 · Columns on `workflow_ref`.** P24-01: `outcome`, `failed_step_id`, `failure_code`. TICK-1589: the position, `walk_step_id`, `walk_scheduled_at`, `walk_attempt`, `definition_id`. P24-02: `needs_attention_at`, and the columns for the chain of starters, which TICK-1946 (P24-03) writes. P24-11: `retry_of`, `write_key_run_id`, `start_step_id`.

**1a · Form description of a step type:** in TICK-1881, "Contract: the form description". P24-12 serves it and P24-16 draws from it. **Start row of a retry:** in TICK-1884. P24-21 writes it.

**2 · `StepRef`** (TICK-1589 sends, P24-03 stores): `from_step_id` and `from_exit`, both UUIDs. `from_exit` comes from one fixed table in `internal/workerguard`; the API returns the word.

**3 · Run in the API** (TICK-1958 built it, TICK-1947 uses it): the contract is in the description of TICK-1947 and, as built, in `api/paths/workflow-runs.yaml` and `api/paths/records.yaml`. The table that stood here is replaced by it.

**4 · Who may see what** (P24-05 builds it; P24-06, P24-21 and P24-22 use it): one function from a definition version, the reader's mask and the run's chain of starters to "run hidden", the hidden steps, the hidden choices, and "has a hidden choice". No other code decides this. **Since [ADR-012-A3](../adr/ADR-012-A3-one-exit-from-an-ai-step.md) (2026-12-28):** a run started by a hidden choice is hidden (D8-a), and leaving a hidden choice doesn't show (D8-b). A step is a hidden choice however many ways out it has. S39 uses the function too, for AI runs, with the copy on `agent_run` (D-13-20 in PLAN-013). **A refused change:** `on_rejected` stays visible even if the cause was a unique value on a record the reader can't see. The run page shows only the way out, never a reason, and the failure code stays `validation` (Solution Architect, 2026-12-29, TICK-1938; AR-TICK-1881-01). What each story builds: [PLAN-013](plan-adr-012.md#what-adr-012-a3-changes).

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

Two stories open at once share only what "Story independence" in [branching-strategy.md](branching-strategy.md) allows. S90 and S89 are never open together, nor beside S38 or S81. S87 and S89 are open together: they share the console's admin routes and menu, and such a change goes into `main` first as a small PR. **P24-04's policy PR is the exception:** it goes straight into `main` as soon as no open story touches `temporal-server/authz`.

## Upgrade

1. **S36:** migrations, stop **all** old workers, start the new services. An old worker sends no "came from" step, and the fence would refuse its walks.
2. **Release gate: no customer installation goes live before S89 is in `main`.** Until then nobody but our operators can stop a run. If one exists when S90 ships, publish refuses `result` and `on_rejected` with `not_available` for one release.
3. **The Temporal policy** from P24-04, before S89's workers.
4. **S89:** the stop route is safe because S36's workers already refuse writes for a closed run.
5. **S90, then S88:** S90 must be running everywhere before S88's retry route opens. Check when S88 merges whether an installation exists. On 2027-01-01 there was none on record.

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
| 3, 4 | P24-12, P24-18; changed actions: P19-31, P19-32 |
| 5 | P24-01; the unlisted field: P24-10 |
| 6 | P24-01 |
| 7 | P24-13 (engine), P24-21 (route; for AI steps also ADR-012-A3 CI-14, if the AI tables are in `main`) |
| 8 | P24-05; retried runs: P24-21; board: P24-22; a refused `update_record`: P24-05; `action` and `rules` steps: D-24-5; D8-a and D8-b: P24-05, on the board P24-22 |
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
