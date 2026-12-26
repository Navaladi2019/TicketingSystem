## 2026-12-26: Up to three stories may be open at once, and eight Delivery tasks
- **Decided by:** the owner (vknavaladi, chat with the Technical Lead), who agreed to the three stories and asked for as many tasks as needed. The Technical Lead set the number eight.
- **Decision:** open stories may share only migrations, permission and registration lists, API definitions and generated files. The story that merges second updates from `main` and reruns the full CI, isolation tests included. Two open stories never change the same hand-written code. Rule: `docs/delivery/branching-strategy.md`, "Story independence".
- **Why:** S72, S36, S37, S80, S85 and S64 all change the database and API files, so they would have run one after another.
- **First use:** S72, S36 and S85 start when S71 is merged. S85 no longer waits for S80 (changes D-23-3).
- **Cost accepted:** more merge conflicts and repeated CI runs.
- **Deferred:** S37, S73, S74, S80 and S64. Trigger: one of the three open stories is done. Owner: the Technical Lead.
- **Dissent:** none.
