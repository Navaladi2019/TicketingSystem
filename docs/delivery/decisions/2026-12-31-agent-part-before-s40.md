## 2026-12-31: AI triage waits for a small part of S20 and S91, not for both stories

- **Decided by:** the CTO on TICK-1333, for the order. The Solution Architect proposed the split, and the Postgres & Data Modeling Specialist and the Security & Multi-Tenancy Reviewer checked it. The Technical Lead decided the branches. It replaces the order in ADR-007-A3 ("S20, then S91, before S40"); the erratum ADR-007-E4 records it.
- **Why:** the AI agent has no key, so everything about keys in S20 (TICK-684) and S91 (TICK-1682) protects nothing in S40 (TICK-1333).
- **Decision:** two merges come before S40's TICK-1361.

  | Merge | What | Where |
  |---|---|---|
  | 1 | The tables, and the block on naming an app in an access rule, in the database and in the code. Nothing can be installed | TICK-1684, then part 1 of TICK-1685: two standalone PRs into `main` |
  | 2 | An administrator installs the AI agent; a rule may name it, once a second administrator agrees | Part 1 of TICK-1690, 1686, 1692 and 1694, and all of TICK-1691, on the branch `TICK-1682/ai-agent-access` |

- **Conditions:**
  - The erratum is accepted before merge 1 reaches `main`.
  - Merge 2 ships at least one release after merge 1, and `nava-db` refuses to skip merge 1. Otherwise an old server could store a rule that names the agent without asking a second administrator. After merge 2 nobody rolls back to a version before merge 1.
  - The block is lifted for agents only, by the same test in the database and in the code.
- **Merge 2 starts when** merge 1, S37 (TICK-1330), S72 (TICK-1507) and S88 (TICK-1680) are in `main`. S72 was missing from the first proposal: it rewrites the access planner, `internal/authz/plan.go`, which TICK-1691 changes too. If S72 is late, its finished planner part (TICK-1724) can go into `main` first as a PR of its own.
- **Why merge 1 is standalone:** S72 also changes `explain.go` and `identity.go`, and a standalone PR is what the branching strategy asks for then. S20's branch would already be merged when the rest of S20 starts.
- **Open:** Security refused one point. One administrator alone could change the AI model's address after the second administrator approved, and receive ticket text. The erratum ADR-007-E4 (PR #1652) proposes the rule: while an agent is installed, one administrator can't change the model. TICK-1362 may not open publishing before that rule is in `main`.
- **Cost accepted by the CTO:** webhooks (S34) and customers' own programs wait longer for ticket access. The rest of S20 and S91 stays planned, before S34 and S41.
- **Dissent:** none.
