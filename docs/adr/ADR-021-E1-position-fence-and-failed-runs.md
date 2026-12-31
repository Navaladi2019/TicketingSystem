---
type: adr-erratum
id: ADR-021-E1
title: "Erratum E1 to ADR-021: a late attempt can't move a run's saved position backwards, and a failed run closes its row"
status: ACCEPTED
date: 2026-12-25
issue: TICK-1563
rfc: RFC-050 rev 1, section 15 (docs/adr/ADR-024/rfc/RFC-050-workflow-builder-and-run-view.md), changed by the CTO's ruling of 2026-12-25
supersedes: none
amends: "[[ADR-021-customer-pods]] 'Saving workflow positions' (rows Position and Last signal taken) and R10. No change to moves or their order."
---

# ADR-021 erratum E1: the saved position never goes backwards

**Status: ACCEPTED, 2026-12-25** by the Solution Architect, in the same PR as [ADR-024](ADR-024-workflow-builder-and-run-view.md), which decides the rule. The Technical Architect found the gap, and the CTO ruled on the wording. The Postgres reviewer found the first text correct; the ruling changed it afterwards.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001 I1–I9: I7 (nothing happens twice) is touched and gets stronger. Nothing else is touched.

> **Erratum [ADR-024-E2](ADR-024-E2-late-attempts-the-fence-accepts.md) (ACCEPTED 2026-12-28):** the rule stays, but a late attempt can be accepted if it only saves the same step again. The places are marked below.

**What changes:** when a workflow saves which step it is on, an older, delayed save can no longer overwrite a newer one. A workflow that fails is recorded as failed.
**Why:** ADR-021 says that the step is saved, but not what happens if a delayed save arrives late. The saved step could then go backwards, and a customer moved to another copy of the platform would continue at the wrong step.
**What you'll see when it's done:** nothing on screen. Tests hold one save back, let the next ones pass, and show that the old one doesn't move the position.

**Codes used below:**
- **Run** = one execution of a workflow. **Position** = the step it is on, saved in **`workflow_ref`**, our table with one row per run. **`NextStep`** = the activity that decides the next step and saves the position. **Walk** = one `NextStep` call. **Attempt** = one try of it; Temporal, our workflow engine, starts another if no answer arrives in time.
- **Continue-as-new** = a long run starting again under the same id. **Pod** = one copy of the platform; a **move** takes a customer to another. **Restart row** = what starts a run again in the new pod. **`signal_taken_seq`** = the number of the last message the run used or dropped.

## Decision

| # | Decision |
|---|---|
| **E1-1** | **Position, added.** Each position write also stores where its walk began (`walk_step_id`) and the activity's scheduled time and attempt (`walk_scheduled_at`, `walk_attempt`). It changes the row only if the run is open **and** one of these holds: (a) there is no saved position, or the saved step is the one this walk starts from; (b) it is the same walk, and (scheduled time, attempt) isn't older than the stored pair. Under (a), a lower attempt of the very same scheduled activity is still refused. *(ADR-024-E2: a late attempt whose walk started at the saved step and saves that step can still be accepted. It changes only `walk_scheduled_at` and `walk_attempt`.)* |
| **E1-2** | **A refused write changes nothing,** `signal_taken_seq` included. The attempt fails and never reports success. |
| **E1-3** | **Moves.** A move copies the three columns. The restarted run begins at the saved step, so (a) accepts its first write whatever the clock of the new pod says. |
| **E1-4** | **R10, replaced.** A failed run closes its row, with the outcome `failed`. A run that ended without telling us is closed by ADR-024's hourly check. What is left: a run ended from outside during a long wait stays open until that wait ends, at most 30 days. |

**Why the step decides and not the clock:** between two walks the scheduled time comes from the clock of a Temporal host, which can be set back. A rule on time alone would refuse the real next walk, ten times over, and fail a healthy run. Workflow definitions have no loops, so an old walk never starts from the step that is saved now, unless the run is still at that step. Then the old walk can only save the same position again *(ADR-024-E2, with one rare exception, E2-R1)*. Scheduled times are compared only within one walk. After a suspension the same walk can get a new, later time, so an equal time isn't required.

## Consequences

- **TICK-1589 builds this,** with the saved position itself, in one release.
- **Proof:** ADR-024's CI-11. It covers a late attempt, a clock that goes backwards, a suspension and a continue-as-new, and must fail without the rule. The conditions were checked as SQL on eleven cases ([script and output](ADR-024/spikes/solution-architect/adr/rights-and-fence-check.md)); the real late commit isn't tested yet.
- `AR-TICK-1585-12` in the accepted-risks register is narrowed to match E1-4.

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| E1-R1 | A run ended from outside keeps its untaken messages, ids only, until its wait ends | Technical Lead | Any `workflow_ref` row open for over 31 days |

## Rejected options

| Option | Why |
|---|---|
| Compare only time and attempt (RFC-050 rev 1) | A clock set back between walks would fail a healthy run |
| Require an equal scheduled time within a walk | After a suspension the same walk is scheduled again with a new time |
| Leave it to TICK-1589 | ADR-021 is the text a later move relies on |

**Dissent:** none.

## Competitive Gate (ADR-008)

**Result:** N/A. It makes the saving of an internal value safe and changes no axis, limit, API, configuration surface or upgrade path that a customer compares. Parity: I1–I9 unchanged.
