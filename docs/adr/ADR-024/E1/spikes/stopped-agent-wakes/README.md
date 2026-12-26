# What happens to an agent whose run has ended (ADR-024-E1, E1-6)

2026-12-26, second version, after the Technical Architect's review. The SP-0 sample ([code](../../../../ADR-012/spikes/sp-0), real ADK v2.8.0, googleadk v1.0.0, Temporal SDK v1.49.0, a Temporal dev server and PostgreSQL 16.10) with a small change: [ended-run.patch.txt](ended-run.patch.txt). Test: [ended_test.go.txt](ended_test.go.txt). Output: [output.txt](output.txt).

**Question.** A stopped agent sleeps in Temporal while its text is deleted. When it wakes, Temporal re-runs its code from the start and needs that text. Can the workflow end there, or does it stay stuck, because its history says it once went further? And does it also end if the text is still there?

| Case | Workflow | Failed tasks | Alert | Writes | New model calls |
|---|---|---|---|---|---|
| Ended, all text gone | Completed | 0 | no | 0 | 0 |
| Ended, one text gone | Completed | 0 | no | 0 | 0 |
| Ended, text there, replayed on a new worker | Completed | 0 | no | 0 | 0 |
| Ended, text there, still in the worker's memory | Completed | 0 | no | 0 | 0 |
| The same, and the approval had been given | Completed | 0 | no | 0 | 0 |
| Ended, text gone, after a continue-as-new | **Failed** | 0 | no | 0 | 0 |
| Ended just before ADK's tool call | Completed | 0 | no | 0 | 0 |
| Ended just before ADK's model call | Completed | 0 | no | 0 | 0 |
| **Open** (`waiting`), all text gone | Running, task retried | 1 in 3 s | yes | 0 | 0 |
| **Open** (`starting`), all text gone, a sibling agent has ended | Running, task retried | 1 in 3 s | yes | 0 | 0 |

The sample's own tests for the normal path, continue-as-new, approval timeout and a missing text still pass with the change.

**Why it works.** A live worker skips the comparison with the history once the workflow has completed (`internal/internal_task_handlers.go:1286` in SDK v1.49.0).

**What failed first, and what it asks of the build**
- **The guard rewrote our error type.** An activity's `run_closed` reached the workflow as `nava.Opaque`, with an alert, so nothing recognised it. The type must be on the guard's list (`failureTypeAllowed` in `internal/workerguard/results.go`), with one fixed text.
- **ADK's add-on wrapped it.** The model call came back as `googleadk.ModelError`, was tried three times with alerts, and closed the workflow as failed. So our activity interceptor checks the run **before** the activity starts, and takes the type out of a wrapped error if the run ends meanwhile.
- **A result can't be wrapped.** The SDK's selector refuses a future that isn't its own. The interceptor watches it from a coroutine of its own instead.
- **The input is decoded before our interceptors.** After a continue-as-new it holds the saved conversation. A returned error, not a panic, ends the workflow there at once, as failed.
- **`WorkflowReplayer` always compares,** so a history that ended this way can't be used in the replay gate for a new version.
- **It rests on SDK behaviour that isn't documented.** The test must run again at every SDK upgrade.

**Not covered:** the real interpreter as parent.

To run it: copy `sp-0` to `internal/ai/spike` as its [report](../../../../../quality/ai-loop-host-spike.md) describes, apply the patch from the repository's root, copy the test beside `criteria_test.go`, run `go mod tidy`, then `NAVA_SPIKE_PREV=none go test -run TestStopped -v .` Don't commit the copy or the change to `internal/workerguard`.
