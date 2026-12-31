## 2026-12-31: AI triage waits for a small part of S20 and S91, not for both stories

- **Decided by:** the CTO on TICK-1333, for the order. The Solution Architect proposed the split, and the Postgres & Data Modeling Specialist and the Security & Multi-Tenancy Reviewer checked it. The Technical Lead decided the branches. It replaces the order in ADR-007-A3 ("S20, then S91, before S40"); the erratum ADR-007-E4 records it.
- **Why:** the AI agent has no key, so everything about keys in S20 (TICK-684) and S91 (TICK-1682) protects nothing in S40 (TICK-1333).
- **Decision:** three steps come before S40's TICK-1361.

  | Step | What | Where |
  |---|---|---|
  | Merge 1 | The tables, and the block on naming an app in an access rule, in the database and in the code. Nothing can be installed | TICK-1684, then part 1 of TICK-1685: two standalone PRs into `main` |
  | Model lock | While an AI agent is installed, one administrator can't change the AI model | TICK-1980, a standalone PR into `main` after merge 1 and S37 |
  | Merge 2 | An administrator installs the AI agent; a rule may name it, once a second administrator agrees | Part 1 of TICK-1690, 1686, 1692 and 1694, and all of TICK-1691, on the branch `TICK-1682/ai-agent-access` |

- **Conditions:**
  - The erratum is accepted before merge 1 reaches `main`.
  - Merge 2 ships at least one release after merge 1 and after the model lock, and `nava-db` refuses to skip either. Otherwise, during the upgrade, an old server could store a rule that names the agent without asking a second administrator, or change the AI model of an agent that is already installed. After merge 2 nobody rolls back to a version without both.
  - The block is lifted for agents only, by the same test in the database and in the code.
- **Merge 2 starts when** merge 1, the model lock, S37 (TICK-1330), S72 (TICK-1507) and S88 (TICK-1680) are in `main`. S72 was missing from the first proposal: it rewrites the access planner, `internal/authz/plan.go`, which TICK-1691 changes too. If S72 is late, its finished planner part (TICK-1724) can go into `main` first as a PR of its own.
- **Why merge 1 is standalone:** S72 also changes `explain.go` and `identity.go`, and a standalone PR is what the branching strategy asks for then. S20's branch would already be merged when the rest of S20 starts.
- **Why the model lock:** one administrator alone could have changed the AI model's address or key after the second administrator approved, and so received ticket text (Security, High once S40 opens). To change the model now, they uninstall the agent and install it again, and a second administrator approves again (ADR-007-E4, E4-5 to E4-7). Triage stops meanwhile. TICK-1362 may not open publishing before this is in `main`.
- **Cost accepted by the CTO:** webhooks (S34) and customers' own programs wait longer for ticket access. The rest of S20 and S91 stays planned, before S34 and S41.
- **Dissent:** none.
