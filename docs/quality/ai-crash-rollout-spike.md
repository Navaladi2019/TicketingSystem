---
title: "SP-3: crashes, continue-as-new and mixed-version rollout on the ADK loop host"
spike: SP-3 (RFC-030 §10)
issue: TICK-1340 (P13-02)
adr: ADR-012 D1, D1a, D2, D4 (RFC-030 D3-ADK, D4, D6, D7, D11, D13); ADR-012-E2
measured: 2026-12-26
versions: "go.temporal.io/googleadk v1.0.0, google.golang.org/adk/v2 v2.8.0, go.temporal.io/sdk v1.49.0, Temporal CLI dev server (testsuite default), go.temporal.io/server v1.29.7 defaults (our temporal-server pin), PostgreSQL 16.10 in Docker, go1.27.5, Windows 11 developer laptop with Docker Desktop. main at 6afb51b8"
author: Technical Architect
---

# SP-3: crashes, continue-as-new and mixed-version rollout on the ADK host

**What this decides.** SP-0 chose Google ADK as the agent host. SP-3 checks that a crash never applies a write twice, that deadlines survive continue-as-new, that a rolling deploy cannot break a run, and how much history the largest agent step makes. The results set what P13-16 (TICK-1354) must build.

**Result: the host holds. P13-16 needs five changes, listed under "What P13-16 must do".** No invariant breaks. Two defects are in the SP-0 sample's pattern and must not be copied: the approval timer restarts after continue-as-new, and a cold replay of a long step does not fit Temporal's default 10-second workflow task.

## Answers

| # | Question | Answer | Test |
|---|---|---|---|
| 1 | A crash in every activity applies each effect once per key; a repeated model call is the only repeat (R2) | **Yes.** Crash points in 9 places, all pass: one escalation, no comment, two suggestion rows, outcome correct, every history replays. A repeated model call appears only when the crash is in the model call. The poll stub (`ext_poll`) belongs to the interpreter's external-agent path, which isn't built (S43). A crash there repeats a read only (E2-5) | `TestSP3CrashEveryActivity` |
| 2 | After continue-as-new mid-agent and mid-async-wait, the deadline is still honoured | **Yes for the interpreter's wait as written, within one wait period. No for the SP-0 approval timer.** Async wait: on time after continue-as-new. After a worker outage it is late by the outage, at most one wait (≤ 15 min, the poll cap). An absolute deadline with `workflow.Now` removes that. ADK approval wait: the sample's relative timer restarts in the new run and fires 5.3 s late on an 8 s timeout. An absolute deadline is 0.2 s late | `TestSP3AsyncWaitDeadline`, `TestSP3ApprovalDeadlineAcrossCAN` |
| 3 | A release N-1 worker never receives an AI Directive kind | **Only by deploy order, not by code.** If it does receive one, the run fails at once, non-retryable, and nothing is applied: fail-closed, but the run is lost. This holds whether the activity ran on N-1 (the guard refuses) or on N (the workflow's switch refuses) | `TestSP3AIKindOnReleaseNMinus1` (in `internal/workflow/interp`) |
| 4 | A sync external call that crashes after the remote staged an action applies exactly one effect | **Yes, by ADR-012-E2's rule** (SP-6 `TestSP6_06`, E2 rule cases 1 to 3, a2a-go v2.9.0). SP-3 adds the Temporal side: with D6's 3 attempts and the SDK's default backoff, a fast failure uses all 3 attempts inside E2-1's 30 s window. The step then fails with no effect and one send. With `NextRetryDelay` it succeeds with one send. The stub is not an A2A server | `TestSP3RetryWindowVsAttempts` |
| 5 | History of a 50-turn, 100-tool-call step, and the continue-as-new threshold | **776 events, 155 KB, one run.** Far under Temporal's limits. The binding limit is the cold-replay time, not the history size. **Threshold: continue as new at the next wait boundary once the history reaches 2,000 events**, or when the server suggests it, and give `nava.agent` a 60 s workflow task timeout | `TestSP3HistoryLimits` |

## Findings

| # | Mechanism | Verdict | Evidence | Known / Inferred |
|---|---|---|---|---|
| F1 | Idempotent write under crash (D4) | **confirmed sound** | 9 crash points (raw results below). `escalate:after` shows the second apply absorbed by the key (`apply_rows_attempts=2`, one effect row) | Known |
| F2 | ADK's call and confirmation ids are stable across replay | **confirmed sound** | `googleadk@v1.0.0/context.go:149-207`: ids come from a ChaCha8 generator seeded from `workflow.GetRandomStream`, restarted before each model call. Caveat in the same comment: a plugin or `BeforeModelCallbacks` that supplies a response, or two runners sharing one `NewContext`, can move the ids | Known (source) |
| F3 | The write key's `call_no` (D4: `wf:<id>:<step>:<call_no>`) | **non-blocking** | The sample keys on the model's call id (SP-0 F6). D4 needs a number we assign. In ADK the safe source is a counter in workflow code, which is deterministic and carried across continue-as-new. A repeated model call (R2) then gets the same `call_no`, because the lost answer was never applied | Inferred |
| F4 | Approval timeout across continue-as-new (D5, CI-5) | **blocking for P13-16 if it copies the sample** | `relative`: `late_by=5.3s` on an 8 s timeout, after 4 s of waiting and one continue-as-new. `absolute`: `late_by=200ms`. Each continue-as-new restarts the relative timer, so a run that keeps continuing never times out | Known (measured). Unbounded: Inferred |
| F5 | The sample never continues as new during a wait | **non-blocking** | `adkhost.decisions` checks `GetContinueAsNewSuggested` only before the wait. A wake with no decision adds about 7 events (signal, workflow task, `agent.Decisions`), so a long wait with many wakes only grows | Known (code), size Inferred |
| F6 | "`now` from `NextStep`, never workflow code" (RFC D11) | **non-blocking** | `nextstep_now/worker_outage`: `deadline_late_by=6.6s` with a 6 s outage. `workflow_now/worker_outage`: `1.6s`. The baseline is 1.5 to 2 s in every case: the stub's own 1.5 s sleep plus whole-second rounding. A relative wait computed in an activity starts when the next workflow task runs, so a stalled worker delays it. `workflow.Now` is the workflow task's time and replays the same. With a 15 min poll cap the extra lateness is at most one wait | Known |
| F7 | An AI kind on an N-1 interpreter (D7) | **non-blocking for P13-16, a rule for S40** | `guard=true`: `nava.TenantGuard nonRetryable=true`, 1 NextStep attempt. `guard=false` (activity on N): `nava.WorkflowRejected nonRetryable=true`. Fails closed. A rollback from N to N-1 is safe only while no AI step has ever been published | Known |
| F8 | D6's 3 attempts against E2-1's 30 s window | **non-blocking for P13-16, a fix for S41/S43** | Window scaled to 6 s. Default backoff: `retry_window, retryable: true`, `sends=1`, failed after `3.3s`. With `NextRetryDelay = window − age`: `"landed: no second send"`, `sends=1`, `6.4s`. A per-call budget under 30 s hits the same wall after a process crash, because the retry starts at `StartToClose` | Known |
| F9 | Cold replay of a long step (SP-0 F10, "not tested") | **non-blocking, must ship in P13-15 and P13-16** | 50 turns: a replay does 152 blob loads plus 152 no-op insert-or-gets, 304 tenant transactions, in 7.3 s here (24 ms per transaction through Docker Desktop). All of it runs inside one workflow task, which times out after 10 s by default. Each retry replays the whole history again, so a run over the limit never moves (a poison workflow) | Known (counts and time on this machine). Production latency: Inferred |
| F10 | Blob storage per step | **non-blocking, a budget** | 10 turns: 45 blobs, 33 KB. 50 turns: 205 blobs, 561 KB, largest 20.8 KB. Each model request holds the whole conversation, so storage grows with the square of the turns | Known |

## Raw results

```text
SP3-Q1 point=LoadRun:after            escalate=1 comment=0 apply_rows_attempts=1 suggestions=2 model_calls=4 model_scheduled=4 repeated_model_calls=0 retried=agent.LoadRun+1
SP3-Q1 point=read_ticket:after        escalate=1 comment=0 apply_rows_attempts=1 suggestions=2 model_calls=4 model_scheduled=4 repeated_model_calls=0 retried=read_ticket+1
SP3-Q1 point=model                    escalate=1 comment=0 apply_rows_attempts=1 suggestions=2 model_calls=5 model_scheduled=4 repeated_model_calls=1 retried=googleadk.InvokeModel+1
SP3-Q1 point=Stage:after:escalate     escalate=1 comment=0 apply_rows_attempts=1 suggestions=2 model_calls=4 model_scheduled=4 repeated_model_calls=0 retried=agent.Stage+1
SP3-Q1 point=Decisions:after          escalate=1 comment=0 apply_rows_attempts=1 suggestions=2 model_calls=4 model_scheduled=4 repeated_model_calls=0 retried=agent.Decisions+1
SP3-Q1 point=escalate:before          escalate=1 comment=0 apply_rows_attempts=1 suggestions=2 model_calls=4 model_scheduled=4 repeated_model_calls=0 retried=escalate+1
SP3-Q1 point=escalate:after           escalate=1 comment=0 apply_rows_attempts=2 suggestions=2 model_calls=4 model_scheduled=4 repeated_model_calls=0 retried=escalate+1
SP3-Q1 point=Stage:after:public_comment escalate=1 comment=0 apply_rows_attempts=1 suggestions=2 model_calls=4 model_scheduled=4 repeated_model_calls=0 retried=agent.Stage+1
SP3-Q1 point=Finish:after             escalate=1 comment=0 apply_rows_attempts=1 suggestions=2 model_calls=4 model_scheduled=4 repeated_model_calls=0 retried=agent.Finish+1
(all: outcome_ok=true, no guard denial or alert, no canary text in any history, every run of every chain replays)

SP3-Q2a variant=relative outcome="on_timeout" runs=2 elapsed_after_stage=13.4s late_by=5.3s
SP3-Q2a variant=absolute outcome="on_timeout" runs=2 elapsed_after_stage=8.2s  late_by=200ms

SP3-Q2b case=nextstep_now/continue_as_new runs=2 outage=false deadline_late_by=2s
SP3-Q2b case=nextstep_now/worker_outage   runs=1 outage=true  deadline_late_by=6.6s
SP3-Q2b case=workflow_now/worker_outage   runs=1 outage=true  deadline_late_by=1.6s
SP3-Q2b case=workflow_now/continue_as_new runs=2 outage=false deadline_late_by=1.9s

SP3-Q3 kind=agent_turn|agent_wait|ext_start|ext_poll guard=true  NextStep attempts=1 type="nava.TenantGuard"    nonRetryable=true
SP3-Q3 kind=agent_turn|agent_wait|ext_start|ext_poll guard=false NextStep attempts=1 type="nava.WorkflowRejected" nonRetryable=true

SP3-Q4 next_retry_delay=false err=activity error ... (type: retry_window, retryable: true) sends=1 elapsed=3.3s
SP3-Q4 next_retry_delay=true  result="landed: no second send" err=<nil> sends=1 elapsed=6.4s

SP3-Q5 turns=10 tool_calls=20  runs=1 events=176 history_bytes=34264  suggest_can=false wft=25  parent_events=14 model_calls=11 blobs=45  blob_bytes=33443  max_blob=4821  replay_loads=32  replay_saves=32  replay_wall=1.4s
SP3-Q5 turns=50 tool_calls=100 runs=1 events=776 history_bytes=155180 suggest_can=false wft=105 parent_events=14 model_calls=51 blobs=205 blob_bytes=561063 max_blob=20781 replay_loads=152 replay_saves=152 replay_wall=7.3s
```

Server limits at our pin (`go.temporal.io/server@v1.29.7`, `common/dynamicconfig/constants.go:336-392`, not overridden in `temporal-server/config`): continue-as-new is suggested at 4,096 events or 4 MB. A run fails at 51,200 events or 50 MB.

## The continue-as-new threshold

**2,000 events, checked at every wait boundary and on every wake, ORed with `GetContinueAsNewSuggested()`.**

- One step can't continue as new in the middle (ADK runs all its turns in one `Run`), so a run can reach the threshold plus one full step: 2,000 + 776 = about 2,800 events.
- A cold replay costs about 0.39 tenant transactions per event (304 for 776). At 2,800 events that is about 1,100 transactions: 26 s at this machine's 24 ms each, or 13 s once P13-15 stops re-saving on replay.
- So the threshold only works together with a **60 s `WorkflowTaskTimeout` on the `nava.agent` child** (Temporal's maximum is 120 s). That gives at least 2.3× headroom here. The server's own suggestion at 4,096 events would allow about 4,900 events and 46 s, which is too close.
- History size at the threshold is about 0.6 MB, far below 4 MB.

Budget rows for `docs/budgets.md`:

| Budget | Value | Measured | Status |
|---|---|---|---|
| `nava.agent` continue-as-new threshold | 2,000 events, at a wait boundary | SP-3 `TestSP3HistoryLimits`, 2026-12-26, versions above | measured (counts) |
| Largest bounded agent step (50 turns, 100 tool calls) | ≤ 800 events, ≤ 160 KB history, ≤ 600 KB `agent_payload` | same | measured |
| Cold replay of the largest step | ≤ 304 tenant transactions, ≤ 10 s on CI | same, 7.3 s on a laptop through Docker Desktop | **unverified on CI hardware** |
| `nava.agent` workflow task timeout | 60 s | derived from the two rows above | Inferred |

## What P13-16 (TICK-1354) must do

1. **Approval deadlines are instants.** `agent.Stage` writes `ai_suggestion.expires_at = now() + approval_timeout` with the insert-or-get, so a retried Stage keeps the first value. `agent.Decisions` returns it. The workflow sets its timer to `expires_at − workflow.Now(ctx)`, at least 1 ms, in every run of the chain. Test: continue as new halfway through the wait; `on_timeout` fires within 1.5 s of `expires_at` (F4, from `TestSP3ApprovalDeadlineAcrossCAN`).
2. **Continue as new during a wait, too.** Check `GetCurrentHistoryLength() >= 2000 || GetContinueAsNewSuggested()` before each wait and after each wake. Carry the waiting confirmation ids and the session (F5, threshold above).
3. **Set `WorkflowTaskTimeout: 60 * time.Second`** in the child options the interpreter uses to start `nava.agent`. Test: a recorded 50-turn history replays inside the budget row above (F9).
4. **Assign `call_no` in workflow code.** Keep a counter of tool calls, carried across continue-as-new, and pass it in the tool activity's input. The write key is `wf:<child id>:<step>:<call_no>`, never the model's call id (F3).
5. **No ADK plugins or `BeforeModelCallbacks` that return a response, and one runner per `googleadk.NewContext`**, so the ids stay stable (F2).

Tests P13-17 (TICK-1355) turns into CI-2 and CI-3: `TestSP3CrashEveryActivity` (all 9 points), `TestSP3ApprovalDeadlineAcrossCAN` (absolute variant as the gate, relative as the negative case), `TestSP3HistoryLimits` (as the replay-budget gate), and `TestSP3AIKindOnReleaseNMinus1` (fail-closed on an unknown kind).

## For later stories

- **S40, release N+1 (D7, F7):** the switch that lets publish accept AI steps first checks that no worker older than release N still serves `nava-tq`. One way: workers put their release in `client.Options.Identity`, and the switch reads `DescribeTaskQueue`'s pollers. Rolling back from N to N-1 is not allowed once an AI step has been published.
- **S41/S43, external agents (F6, F8):** `ext_start` and `ext_continue` answer "too early" with `temporal.NewApplicationErrorWithOptions(..., ApplicationErrorOptions{NextRetryDelay: 30s − age})` instead of a plain retryable error. The async wait should take its deadline as an instant, `deadline_at − workflow.Now(ctx)`. That is an RFC D11 text change.
- **P13-15 (TICK-1353, F9):** on replay, compute the hash without the insert-or-get (`workflow.IsReplaying`). That halves the transactions. The bulk read of a run's blobs is already in its body.

## How to rerun

The code is next to this report in `docs/adr/ADR-012/spikes/sp-3/`: `sp3-sample-changes.patch` (crash points, the continue-on-wake and absolute-deadline modes, the 50-turn model, three `agent_run` columns), `sp3_test.go` and `sp3_wait_test.go` (spike package), and `sp3_rollout_test.go` (`internal/workflow/interp`). Copy them into place and do not commit the copies:

From the repository root:

```sh
S=docs/adr/ADR-012/spikes/sp-3
cp -r docs/adr/ADR-012/spikes/sp-0 internal/ai/spike
patch -p6 -d internal/ai/spike < $S/sp3-sample-changes.patch
cp $S/sp3_test.go $S/sp3_wait_test.go internal/ai/spike/
cp $S/sp3_rollout_test.go internal/workflow/interp/
(cd internal/ai/spike && mv go.mod.txt go.mod && mv go.sum.txt go.sum && go test -count=1 -p 1 -v -run 'TestSP3' .)
(cd internal/workflow/interp && go test -count=1 -run TestSP3AIKind -v .)
```

The spike package needs Docker, or `NAVA_SPIKE_PG` set to a superuser URL of a throwaway PostgreSQL. The test run takes about 4 minutes. Building the two worker binaries the first time takes longer; set `NAVA_SPIKE_CUR` and `NAVA_SPIKE_PREV` to prebuilt ones to skip it.

These are functional tests with a fake model, one at a time. No CPU slot was needed.
