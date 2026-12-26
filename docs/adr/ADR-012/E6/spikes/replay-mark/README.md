# Check: can a replay mark reach a history? (ADR-012-E6, E6-7 (a))

Written and run by the Security & Multi-Tenancy Reviewer on 2026-12-26 (TICK-1348): Temporal's dev server, SDK v1.49.0, worker's cache off, so every step was a full replay. A stand-in converter wrote the mark whenever `IsReplaying` was true.

| Workflow | Encodes during a replay | Events with a mark |
|---|---|---|
| Activities, side effects, timers, a child, continue-as-new returned at once | 20 | 0 of 50 |
| Continue-as-new built, then a wait, then returned | 1 | **1 of 10** |

**Result:** yes, in one case. `NewContinueAsNewError` encodes its input at once, but the SDK sends it only when the workflow returns. If the workflow waits in between, the input can be built during a replay and sent after it. E6-7 (a) therefore forbids the wait, and the guard checks the input again at the return.

`replay_mark_test.go.txt` is the test. The details are in [the review](../../critique/security-round2.md). Not covered: ADK, the real converter and guard.
