# What happens when the agent of a stopped run wakes up (ADR-024-E1)

2026-12-26. The SP-0 sample ([code](../../../../ADR-012/spikes/sp-0), real ADK v2.8.0, googleadk v1.0.0, Temporal SDK v1.49.0, a Temporal dev server and PostgreSQL 16.10) with a small change to its converter: [ended-run.patch.txt](ended-run.patch.txt). Test: [ended_test.go.txt](ended_test.go.txt). Output: [output.txt](output.txt).

**Question.** A stopped agent sleeps in Temporal while its text is deleted. When it wakes, Temporal re-runs its code from the start and needs that text. Can the workflow end there, or does it stay stuck, because its history says it once went further?

**Test.** An agent waits for an approval. Its worker is killed, so nothing is cached. The run is ended in the database, its text is deleted, and only then is the agent woken on a new worker.

| Case | Workflow | Failed tasks | Alert | Writes | New model calls |
|---|---|---|---|---|---|
| Run ended, all text gone | Completed | 0 | no | 0 | 0 |
| Run ended, one text gone | Completed | 0 | no | 0 | 0 |
| Run still open, all text gone | Running, task retried | 1 in 3 s | yes | 0 | 0 |

**Why it works.** A live worker skips the comparison with the history once the workflow has completed (`internal/internal_task_handlers.go:1286` in SDK v1.49.0: `!w.isWorkflowCompleted || shouldForceReplayCheck()`).

**What this asks of the build**
- **The end must be decided outside ADK.** ADK turns a panic into an ordinary error and carries on. The converter sets a flag, and the outermost interceptor of ours ends the workflow when it sees the flag.
- **`WorkflowReplayer` always compares** (`shouldForceReplayCheck`), so a history that ended this way can't be used in the replay gate for a new pin.
- **It rests on SDK behaviour that isn't documented.** The test must run again at every SDK upgrade.

To run it: copy `sp-0` into place as its [report](../../../../../quality/ai-loop-host-spike.md) describes, apply the patch in `claimcheck/`, copy the test beside `criteria_test.go`, run `go mod tidy`, then `NAVA_SPIKE_PREV=none go test -run TestStoppedRunWakes -v .`
