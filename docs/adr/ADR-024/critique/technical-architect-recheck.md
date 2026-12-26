<!-- TICK-1563 comment 01a2ad23-cf06-7352-9205-3650806336a5, 2026-12-25T12:18:54Z -->

## Re-check — round 1 → revision 1 (Technical Architect)

**VERDICT: APPROVE.** F1, F2 and F3 are resolved. For Q9, use D6's fallback (the step chain) between walks, and keep (`ScheduledTime`, `Attempt`) only between repeats of the same walk. Under the round's rule, the new points below are recorded as risks, not blockers. I found no tenant-isolation break. I ran nothing new; the evidence is the SDK source at v1.49.0 and the revision's text.

### My blocking items

| Item | Resolved? | Why |
|---|---|---|
| F1 · text code refused by the guard | **Yes** | D7: UUIDv5 codes from one table; an unknown code stores as `other` and never blocks the close. CI-5 asserts the close ran and that a text code is refused |
| F2 · replay test blind to failures | **Yes** | D7 "order of work": `failed-apply.json` and `failed-next.json` are recorded with today's interpreter in their own commit. CI-6 must fail without `GetVersion` |
| F3 · late attempt | **Yes, with Q9 below** | Fence on position and log, `closed_at IS NULL`, the log written only if the position changed. CI-11 is the old spike's pass/fail, and must fail without the fence. ADR-021-E1 carries it over |

### Q9: can a later activity of the same run have an earlier `ScheduledTime`? → **Yes, rarely. Use the fallback.**

- **Known:** `ActivityInfo.ScheduledTime` comes from the poll response's `scheduled_time` (`sdk@v1.49.0/internal/activity.go:329`). The API sends `current_attempt_scheduled_time` as a separate field (`api@v1.63.5 …/request_response.pb.go:2508-2510`). So **every attempt of one walk carries the same `ScheduledTime`**, and only `Attempt` orders them. That part of the fence is exact.
- **Inferred:** between walks, the value is the history host's wall clock. It isn't guaranteed to increase if a shard moves to a host whose clock is behind, or the clock is stepped back. Two walks with no wait between them are only milliseconds apart.
- **Failure if we keep time between walks:** this fails safe, but it is a liveness bug. A real walk N+1 is taken as "late". Its retries carry the same `ScheduledTime`, so all 10 attempts are refused, and **a healthy run fails** with a misleading code.
- **Fallback, which holds by construction:** between walks, accept a walk only if the saved step is the one it came from. Definitions have no loops, so an old walk can't match. Equal `ScheduledTime` plus a higher `Attempt` then decides only between repeats of the same walk; that equality is exact, see above. A continue-as-new also passes, because the new run's first walk starts at the saved step (`continueAsNew(ctx, d.Step, …)`, `workflow.go`). **Put this in D6 as the rule, not the fallback.** CI-11 should also cover "the clock goes backwards between two walks: the run goes on".

### Q10: is stop (D11) safe? → **Yes, with three text fixes (risks R-TA1 to R-TA3).**

- **Lock order (confirmed sound, from the code):** `NextStep` takes the record `FOR SHARE` (`recordVersionSQL`, `cause.go:128`), then the run row. `ApplyStep` takes the record `FOR UPDATE` through the pipeline, then the run row `FOR SHARE`. A stop takes only run rows, by rising id. No path holds a run row and then waits for a record, so there is no cycle. A late `NextStep` waits behind the record lock in the same direction.
- **Not calling Temporal (confirmed sound, with a cost):** when it wakes, `NextStep` gets `run_closed`. The workflow fails in Temporal, D7's close runs, and the first close wins, so the run stays `stopped`. **The cost:** every stopped run counts as *failed* in Temporal's metrics and alerts. Filter on our `outcome`, or count `run_closed` separately (R-TA1).
- **R-TA2, the row is gone:** `ApplyStep` must refuse when the run row is **missing**, not only when `closed_at` is set. Scenario: a run is stopped while its tenant is suspended. The row is purged 30 days after closing. The tenant is reactivated on day 40, and the held `ApplyStep` runs (`AwaitTenantActive` waits with no limit, `hold.go`). With "refuse if `closed_at` is set", there is no row to test, so the write goes through. The rule must be: write only if the row exists and is open.
- **R-TA3, retries:** `run_closed` from `ApplyStep` must be **non-retryable**, as it already is for `NextStep`. Otherwise each stopped write retries 10 times over about six minutes.

### D13 and D14 (new)

| Part | Verdict | Note |
|---|---|---|
| D13 · one package per step type | **Confirmed sound**, one risk | "The part that workflow code imports holds no database or clock call" is right. **R-TA4:** that part must never range over a Go map. Map order is random and would break replay. Expose a switch or a sorted slice, and add a lint rule or test for it. A new Directive kind still needs the guard's `directiveOK` changed: name that in the package's checklist |
| D14 · `on_rejected` for `update_record` | **Confirmed sound** | Today a rejection is a non-retryable error that fails the run (`ApplyStep`, `activities.go`). Taking a way out needs S81's result-bearing `apply` Directive, so "after S81, no further workflow change" holds. A rejection writes nothing, so a repeated attempt re-checking the record is correct (CI-16). Any loop-stop code must stay an error, never a way out, and D14 says so |
| `from_step_id` and `from_exit` in `StepRef` | **Confirmed replay-safe** | This **is** a second workflow-code change beside D7: workflow code fills these fields. Replay compares only an activity's id and type, not its input (`sdk@v1.49.0/internal/internal_task_handlers.go:1660`), so no `GetVersion` is needed. Say so in D6 instead of "one change to workflow code". A walk scheduled by an old worker arrives without `from_*`, so a run open at the upgrade gets a log that starts in the middle. The "status unknown" text covers that |

### F9: which ended runs the by-id sweep would now miss

The sweep takes "open rows with no saved position, or whose wait ended over an hour ago". These are not caught, or are caught wrongly:

1. **Ended during a long wait:** a run terminated on day 2 of a 30-day timer stays "waiting" until its wait ends, up to 30 days late.
2. **Saved position with no wait:** `wait_until` is null for `update_record` and `end`. A run that dies at one of those steps, for example terminated during `ApplyStep`, matches neither condition and **is never swept.** Add "`wait_until IS NULL` and the position is more than 1 h old".
3. **History gone by retention:** `DescribeWorkflowExecution` returns NotFound for runs that closed before the namespace's retention window. That includes most runs that failed before the upgrade, which is Q3's backfill. A rule is needed: NotFound plus a start older than retention → close as `failed`, code `history_expired`.
4. **Wrongly closed: a start not sent yet.** NotFound also means the relay is behind or the start row is dead. Without a check, the sweep closes a run that starts later, finds itself closed, and ends. **NotFound must count only if the start row was dispatched, or is dead.**
5. **Stuck while waiting:** a run whose workflow task keeps failing during a long wait is flagged only after its wait ends.

**For Security, not mine to rule (Inferred):** Temporal's default authorizer checks the namespace and the API name, not a workflow id. "Limited to the tenant's own workflow ids" therefore holds only because the sweep reads the ids under row security, unless a custom `Authorizer` inspects the request. The worker can already call anything in the namespace.

### Risks to record in the ADR

| # | Risk | Owner |
|---|---|---|
| R-TA1 | Stopped runs show as failed in Temporal's metrics | Technical Lead |
| R-TA2 | `ApplyStep` must refuse a missing run row, not only a closed one | Solution Architect, in D11 |
| R-TA3 | `run_closed` from `ApplyStep` is non-retryable | Solution Architect, in D11 |
| R-TA4 | D13's part used by workflow code never ranges over a map | Technical Lead |
| R-TA5 | Sweep gaps 1 to 5 above | Solution Architect |

VERDICT: APPROVE
