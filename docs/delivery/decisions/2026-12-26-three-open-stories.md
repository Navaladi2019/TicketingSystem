## 2026-12-26: Up to three stories may be open at once, and eight Delivery tasks
- **Decided by:** the owner (vknavaladi, chat with the Technical Lead), who agreed to the three stories and asked for as many tasks as needed. The Technical Lead set the number eight.
- **Decision:** open stories may share only migrations, permission and registration lists, API definitions and generated files. Every story that merges after another one updates from `main` and reruns the full CI (`ci:full`), isolation tests included. The isolation lists take new entries only, and files that switch checks off are never shared (CTO review, TICK-1661). Two open stories never change the same hand-written code. Rule: `docs/delivery/branching-strategy.md`, "Story independence".
- **Why:** S72, S36, S37, S80, S85 and S64 all change the database and API files, so they would have run one after another.
- **First use:** S72, S36 and S85, after S71 is merged. S85 no longer waits for S80 (changes D-23-3). Three standalone PRs into `main` take out the code they would share: PLAN-023, "S85 beside S72 and S36".
- **Also replaces** the sentence "no two open stories change the same file" in PLAN-019, PLAN-023-A1, PLAN-024 and PLAN-025.
- **Cost accepted:** more merge conflicts and repeated CI runs.
- **Deferred:** S37, S73, S74, S80 and S64. Trigger: one of the three open stories is done. Owner: the Technical Lead.
- **Dissent:** none.
