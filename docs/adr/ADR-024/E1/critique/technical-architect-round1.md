# Technical architect round1, ADR-024-E1

Comment on TICK-1719, 2026-12-26, on head `679845162`.

Solution Architect **Technical Architect verdict on ADR-024-E1 (PR #1471): APPROVE with three text changes to E1-6.** None of my findings is blocking. The lock order holds. Ending the workflow from the interceptor holds at SDK v1.49.0. I accept E1-R2 on the condition below.

## Findings

| # | Mechanism | Verdict | Evidence | Known / Inferred |
|---|---|---|---|---|
| 1 | E1-3/E1-4 lock order: parent, then agents' `workflow_ref` by id, then `agent_run` by id | **confirmed sound** | Spike `rights-and-locks`: 40 races, 0 deadlocks. The reversed order deadlocks, so the races really overlap. Step (2) has to be a new statement so that, under READ COMMITTED, it sees an agent committed while the stop waited for the parent (spike case 5). The re-check of `closed_at IS NULL` after the lock wait drops agents that their own finish already closed, so no row ends up half closed. | Known (spike) |
| 2 | Hourly check (P24-04) keeps the order | **non-blocking** | Two ways it can break the order. (a) It reads the parent's state ("parent is closed": `cancelled` or `failed`) with `FOR SHARE` while it holds the agent's row. That is a child-then-parent lock and deadlocks with a stop. (b) It closes several runs in one transaction, for example agent A of P1 and then P1 itself. **Fix:** one transaction per run, and a plain read of the parent's state with no lock. Add both to test 5. | Inferred |
| 3 | E1-6: end the workflow from the outermost interceptor during replay | **confirmed sound** at `go.temporal.io/sdk v1.49.0` (our pin) | `internal/internal_task_handlers.go:1286`: `if !skipReplayCheck && (!w.isWorkflowCompleted \|\| shouldForceReplayCheck())`. Event processing also stops once the workflow is completed (`:1183`, `:1223`, `:1232`, `:1241`, `:1254`: `if w.isWorkflowCompleted && !shouldForceReplayCheck() { break ProcessEvents }`). So a live worker sends the completion without comparing it to the history. Spike `stopped-agent-wakes`: Completed, 0 failed tasks, 0 alerts, 0 writes. | Known (source + spike) |
| 4 | E1-6: which predicate means "ended" | **non-blocking (text)** | The spike patch tests `r.Status != "running"`, because sp-0's table has only `running`. In E1, `waiting` and `starting` are open too. That check would end an open, waiting agent quietly when its text is missing, which is exactly the fail-closed case. **Fix:** E1-6 says the converter treats a run as ended only on `closed_at IS NOT NULL`, which the new CHECK backs. Test 4 covers `starting`, `running` and `waiting`. | Known (patch text) |
| 5 | E1-6: which row the converter reads | **non-blocking (text)** | The patch looks the run up by `workflow_id`. In E1, `agent_run.workflow_id` is the **parent's** id, and a parent can have several agents (the new index isn't unique). If sibling A has `succeeded` and B is open with its text missing, a lookup by `workflow_id` can return A, and B ends quietly. **Fix:** E1-6 reads the agent's own row by `(tenant_id, id)`, with the id taken from the agent's workflow id under E4-3, and never by `workflow_id`. Test 4 adds a case with two agents, one ended and one open. | Known (patch) / Inferred (sibling scenario) |
| 6 | E1-6: the agent's own input | **non-blocking (text)** | The SDK decodes the workflow input before the interceptors run, with `latch == nil` (`claimcheck.go:65` and the comment in `with()`). So a missing **input** text always goes through `refuse`: an alert and a retried task, ended run or not. The spike passed only because sp-0's input holds references only. **Fix:** E1-6 states that the `nava.agent` input holds references only, never stored text. TICK-1353 asserts it. | Known (code) |
| 7 | E1-6 first bullet (text still there, worker cache warm, no replay) | **verify-by-spike** inside test 3 | The spike didn't run this case. `run_closed` comes back to ADK as an ordinary tool or model error. Whether the workflow then ends Completed, ends Failed, or keeps looping depends on ADK, not on us. **Proposal:** the workflow-side outbound interceptor maps an `ApplicationError` of type `run_closed` to `latch.ended`. Both paths then end the same way. **Pass:** with the text present and the cache warm, the workflow is Completed with 0 failed tasks, 0 model calls and 0 writes. | Inferred |
| 8 | E1-6 relies on ADK returning after the error | **non-blocking** | `latch.Check()` runs only once `Next.ExecuteWorkflow` returns. If ADK blocks after the error (it waits on a signal or a selector), the workflow keeps sleeping. **Option:** run `Next` in `workflow.Go` and `workflow.Await(ctx, ended \|\| done)` in the root, so that the root returns and the SDK closes the blocked coroutine. Test 3 should include an agent that waits on an approval after the failed load. | Inferred |
| 9 | Interpreter woken by the agent's empty Completed result | **non-blocking** | The parent of a stopped run is still asleep in Temporal (D11). The child's completion wakes it with an empty result. Test 3 should assert that every activity of the interpreter then returns `run_closed` and writes nothing, and that no branch treats the empty result as a success that writes. | Inferred |

## E1-R2: accepted, with this condition

Test 3 gates every upgrade of `go.temporal.io/sdk`. The replay gate also leaves out `nava.agent` histories whose `agent_run.status = 'cancelled'`, because `WorkflowReplayer` always compares them (`shouldForceReplayCheck`). Proposed line for the pin list, for the Technical Lead to commit:

```
go.temporal.io/sdk v1.49.0: the quiet end of a stopped agent (ADR-024-E1 E1-6) relies on internal/internal_task_handlers.go:1286 skipping the replay match once the workflow is completed. Before any bump, run test 3 of ADR-024-E1 (TICK-1353/1354). The replay gate leaves out nava.agent histories with agent_run.status = 'cancelled'.
```

## Proposed E1-6 text (replaces the second bullet)

> • **Text gone:** if a stored text is **missing**, the converter reads the agent's own `agent_run` row, by `(tenant_id, id)` with the id from the agent's workflow id (E4-3), never by `workflow_id`. Only if `closed_at IS NOT NULL` does the workflow end as completed, with an empty result, no failed task and no alert. The workflow-side interceptor treats an activity's `run_closed` the same way. The `nava.agent` input holds references only, because the SDK decodes it before any interceptor runs.

I didn't run a spike in this round. Every verdict above comes from the PR's spike output and code, or from the SDK source at the pinned tag.
