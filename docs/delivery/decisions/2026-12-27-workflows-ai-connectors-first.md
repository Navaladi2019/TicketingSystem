## 2026-12-27: Workflows, AI, S85 and the connectors come first; everything else waits

> **Changed later that day:** the workflow builder goes first. See [the newer decision](2026-12-27-workflow-builder-first.md); it wins where the two differ.

- **Decided by:** the owner (vknavaladi, chat with the Technical Lead). The Technical Lead worked out the steps below.
- **Decision:** only the stories in this table start, in this order. It replaces the queue in PLAN-019 (D-19-3), PLAN-023 (D-23-3) and PLAN-024 (D-24-1) where they differ.

  | Step | Stories | Starts when |
  |---|---|---|
  | 1 | S36 (TICK-1329), S85 (TICK-1661), S80 (TICK-1569) in S72's place | S36 and S85 are open; S80 started on 2026-12-27 |
  | 2 | S37 (TICK-1330), then S39 (TICK-1332) | S36 is merged |
  | 2 | S89 (TICK-1677) | S36, S80 and S85 are merged |
  | 3 | S38 (TICK-1331), then S86 (TICK-1662) | S36 is released and S37 is merged; S86 also needs S85 |
  | 3 | S81 (TICK-1570), then S82 (TICK-1571) | S80 is merged |
  | 4 | S40 (TICK-1333) | S38, S39, S80 and S86 are merged |
  | 4 | S90 (TICK-1678), S87 (TICK-1679), S88 (TICK-1680), one after another | S82 and S89 are merged |

- **Limits:** at most three of these stories are open at once. S38 and S81 both change the workflow engine, so they are never open together. The rule in `docs/delivery/branching-strategy.md`, "Story independence", stays.
- **Paused:**
  - S72 (TICK-1507, guest tickets). TICK-1724, TICK-1725 and the first PR of TICK-1726 will still be finished and merged; nothing new starts. Its story branch stays.
  - S104 (TICK-1802, encrypted database connections). TICK-1806 is merged; nothing new starts.
  - Every other story that isn't in the table, S34 and S35 (webhooks and email, PLAN-012) included.
- **Still finished:** S103 (TICK-1801), open PRs that only need CI or a merge, CI fixes, and the security work on TICK-1835, TICK-1836 and TICK-1869.
- **S80 beside S36 and S85** (compared on 2026-12-27): they share the list files of "Story independence", and the expected lists in database tests that repeat them. **CTO ruling, 2026-12-27:** those test lists may be shared. Each story adds its own entries, and a merge conflict keeps every side's. Removing or changing another story's entry, or loosening a check, needs a CTO ruling. Test logic isn't covered. The rule is now in the "Story independence" table. S80 calls the outbox and the workflow start code that S36 changes, but doesn't edit it.
- **S80 and S85 both replace the whole list in `audit_log_subject_type_check`.** Git shows no conflict. The story that merges second writes the union of both lists into its migration.
- **Cost accepted:** guest tickets, encrypted database connections, webhooks and inbound email come later. S72's branch falls behind `main`: when it resumes, it first takes `main`, and its migration `20261227030000` needs a new number, because S85 uses the same one.
- **New gaps** wait in `backlog` until they are planned: TICK-1871 (AI step in the workflow builder), TICK-1872 (admin screens for AI models, connectors and AI runs), TICK-1873 (fields locked by status).
- **Deferred:** the paused stories. Trigger: the stories in the table are done. Owner: the Technical Lead.
- **Dissent:** none.
