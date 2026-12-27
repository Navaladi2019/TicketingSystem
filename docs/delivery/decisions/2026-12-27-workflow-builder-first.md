## 2026-12-27: The workflow builder goes first, ahead of AI and connectors

- **Decided by:** the owner (vknavaladi, chat with the Technical Lead: "lets focus on building workflow fast"). The Technical Lead proposed the order; the Solution Architect approved it on TICK-1678 (PLAN VERDICT: APPROVED). Where the [decision of that morning](2026-12-27-workflows-ai-connectors-first.md) differs, this wins.

  | Step | Stories | Starts when |
  |---|---|---|
  | 1 | S36 (TICK-1329); S85 (TICK-1661) goes on beside it | Both are open |
  | 1 | TICK-1880, the builder's drawing area on sample data | Started |
  | 2 | S90 (TICK-1678) | S36 is merged |
  | 3 | S87 (TICK-1679) and S89 (TICK-1677), beside each other | S90 is merged |
  | 4 | S81 (TICK-1570), S82 (TICK-1571), then S88 (TICK-1680) | S80 and S89 are merged; S82 also needs S87; S88 needs S81, S87 and S89 |
  | — | S80 (TICK-1569) pauses after TICK-1644 | Resumes when S36 is merged |
  | — | S37 (TICK-1330) and the other AI stories | S87 and S89 have both started |

- **All of S90 waits for S36, its database part (TICK-1882) too.** Only a part of that task could start earlier. It wouldn't bring the builder forward, because the engine task (TICK-1881) waits for S36 anyway.
- **Cost accepted:** S38 (the first AI step) and S81 start later than that decision planned. Both change the workflow engine, so neither can be open beside S90 or S89. The first builder has no `action` and `rules` steps.
- **Release gate:** no customer installation goes live before S89 is in `main`, because until then nobody but our operators can stop a run.
- **Moved between stories:** the table in [PLAN-024](../plan-adr-024.md), "What moved on 2026-12-27".
- **Dissent:** none.
