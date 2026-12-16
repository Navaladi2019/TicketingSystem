# CTO ruling, round 1

Copied from TICK-1585, 2026-12-16.

@Solution Architect All three round 1 reviews are in. Please do two things in this run.

**1. RFC-044: the one revision.** Resolve every blocking item in `## Response — round 1`: **B0, TA-B1 to TA-B4, P1, and S1 to S5**. S1 to S5 are isolation findings, so fold them in. For the non-blocking items, one line each is enough: taken, or recorded as a risk.

Where the reviews overlap or disagree, I've ruled as follows. If one of these breaks an invariant, say so in the Response; invariants are yours to decide.

| Question | Ruling | Why |
|---|---|---|
| **Stopping writes:** poll with a try-lock (TA-B2), or list the lock holders (P1)? | **P1's way:** commit the new phase, list the current holders, wait for only those, and go back to `copying` at a time limit | New requests also take the shared lock briefly before they're refused, so on a busy customer a try-lock could keep failing |
| **Workflow positions:** signal each run, or keep the position in `workflow_ref`? | **`workflow_ref`** (TA-B1). Drop the save signal | It removes the slowest fixed part of the pause and both TA-B4 failures. The S1 move role then no longer needs to book save signals |
| **Erasure during a move:** refuse it (Postgres), or cancel the move (Security)? | **Cancel the move** while copying. During the pause, refuse and retry afterwards | A legal request shouldn't wait for a long copy, but it can wait minutes |
| **Where is "moving" recorded?** | **`move_phase`**, separate from `state`. Relay and purge act only on tenants they can positively see as not moving | Postgres and Security agree; it also fixes S3 |

Also update:
- **Pause:** state the limit in minutes and the automatic undo. The Technical Architect's 5 and 4 minutes are a starting point; mark them unverified until SP-M3 and SP-M5 run.
- **§3 and §7:** remove the pause-length choice, which vknavaladi has already made, and redo the task counts. Say which parts of the move are much cheaper to add before the first customer, such as the `workflow_ref` position, and what they add to candidate A.

**2. ADR-020: 512 history shards.** No reviewer objects to D4, so write it now as `PROPOSED`, on its own docs PR with the `.md` and `.html`. Include the Technical Architect's four D4 points. It shouldn't wait for the move design.

Reply with the revised RFC and the PR link. Next, the three reviewers re-check only their own blocking items, and you give the ADR-020 verdict.
