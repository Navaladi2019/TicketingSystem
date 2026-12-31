## 2026-12-31: AI triage only suggests at first, and AI that acts by itself comes before the freer kind

- **Decided by:** the owner (vknavaladi) that the first AI triage only suggests (TICK-1974). The Technical Lead worked out the split and the order below (TICK-1975), after [ADR-012-A4](../../adr/ADR-012-A4-ai-accuracy-check.md).
- **Decision:** S40 (TICK-1333) ships suggestions only, and opens to customers only after a real AI model has passed an accuracy test (TICK-1976). S45 (TICK-1338) has two parts with a PR to `main` each. Part 1 is `apply`: the AI acts by itself above a tested threshold. S42's `act`, which needs no threshold, waits for part 1. Part 2, shadow runs and feedback, waits for S42.
- **Why two parts:** as one story each, S42 and S45 would wait for each other.
- **Part 1 starts** when S40 is accepted, one customer has 200 decided suggestions or asks for automatic triage, and the owner has agreed to the new test costs. Owner of the trigger: the Technical Lead.
- **Not decided:** the cost, the vendor and the key for the test. The owner is asked on TICK-1976 before the first call.
- **Dissent:** the Solution Architect argued against withholding `apply` from a model that has shown it is good enough. The Technical Lead's reason: that proof would come from made-up tickets only.
- **Details:** [PLAN-013](../plan-adr-012.md), D-13-23 to D-13-25.
