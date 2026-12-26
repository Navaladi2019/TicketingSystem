---
title: "SP-0: Google ADK or our own loop as the agent host"
spike: SP-0 (RFC-030 §10)
issue: TICK-1339 (P13-01)
adr: ADR-012 D1, D1a (RFC-030 D3-ADK, D3, D37)
measured: 2026-12-25
versions: "go.temporal.io/googleadk v1.0.0, google.golang.org/adk/v2 v2.8.0 (previous pin v2.7.1), go.temporal.io/sdk v1.49.0, Temporal CLI dev server, our temporal-server at main 30adf3136, PostgreSQL 16.10"
author: Principal Software Engineer
---

# SP-0: Google ADK or our own loop as the agent host

**What this decides.** An AI step in a workflow needs something that runs the "ask the model, run a tool, ask a person, repeat" loop and survives a crash. We tried two: Google's Agent Development Kit (ADK) through Temporal's Go integration, and a small loop of our own. Both ran the same sample.

**Result: ADK.** ADK passed TA-N9 and criteria (a) to (h), on a Temporal dev server and on our own server with its real authorizer. The Technical Architect ruled on 2026-12-25 that it meets the GA rule (TICK-1339). The fallback also passed every test it was given, so it is a tested way out.

Four things to know before building on it:

1. **We cannot take new ADK versions.** v2.8.0 is the newest ADK that compiles with the GA integration. v2.9.0 does not (`TemporalModel` lacks the new `Capabilities` method). ADK is at v2.11.0 today. The Technical Architect accepts this, with the conditions under F1.
2. **An approval gate can be lost without any error.** Our first version wrapped the write tool and forgot one method. ADK then registered the bare tool, and the run finished without asking anyone. The write activity must check the decision row itself (`TestLostGateWritesNothing`).
3. **ADK turns our panics into ordinary errors.** A payload refusal must be remembered outside ADK (the latch), or one missing blob ends the run for good instead of being retried.
4. **A slow database stops an ADK run unless two settings are right.** ADK's payloads are read from PostgreSQL inside the workflow code, where Temporal allows one second by default (F10). Our loop is not affected.

## Results

The workers are real processes, which some tests kill. PostgreSQL runs with FORCE RLS. Every test ran on a Temporal dev server, and all but the four listed under "The real authorizer" also ran on our own server. "Both" means ADK and our loop.

| # | Criterion | ADK | Loop | Evidence |
|---|---|---|---|---|
| TA-N9, CI-2 | A replay calls no model | pass | pass | `TestSample`: the `model_call` count is the same after the replays |
| TA-N9, CI-3 | A killed worker applies a write once | pass | pass | `TestWorkerKilled`, killed at three points: during the model call, before the write, after the write |
| TA-N9, CI-5 | No write without approval; the timeout takes `on_timeout` | pass | pass | `TestSample`, `TestApprovalTimeout`; `TestLostGateWritesNothing` (ADK). The 403 for a person without the right is API scope (S40), not tested here |
| TA-N9 | Every tool call is visible before it runs | pass | pass | `TestSample` counts the scheduled activities on ADK: one approved write, none for the rejected one, one per model call. In the loop each turn row is stored before its tool activity is scheduled |
| (a) | No ticket or prompt text in any history | pass | pass | `requireNoText` scans the raw bytes of the parent's and child's histories in `TestSample`, `TestWorkerKilled`, `TestContinueAsNewWhilePending` and `TestProviderErrorText` |
| (b) | Tenant guards apply, and our converter is in effect | pass | n/a | `TestGuards`: a missing header fails with `nava.TenantGuard`, a cross-tenant signal is dropped, a cross-tenant child is not started. `TestSample` finds claim-check payloads |
| (c) | Rejection never runs; approval resumes in another process; we inject the decision | pass | pass | `TestWorkerKilled`, `TestSample`. The signal carries only an id. Our activity reads the row, and the workflow passes the decision to ADK in memory. No ADK-named signal is used |
| (d) | Replay after a pin bump passes, or the bump is drained | pass, both ways | n/a | `TestReplayAcrossPins`: a v2.7.1 history replays on v2.8.0 with no error. `TestPinBump` drains |
| (e) | Continue-as-new while a confirmation is pending | pass | pass | `TestContinueAsNewWhilePending`: approved applies once, rejected never. Every run in the chain replays |
| (f) | Minor bump with a run in flight | pass | n/a | `TestPinBump`: the new pin does not touch the old run, and the old pin's worker drains it with the late approval applied once. With no old worker, the operator ends the run: `agent_run = failed` and an alert |
| (g) | No guard denials, no `MutableSideEffect`, missing blob fails closed | pass | n/a | `TestSample`: no ERROR line, no marker event. `TestMissingBlobFailsClosed`: alert, no write, and the run finishes once the blob is back |
| (h) | A replay writes no new `agent_payload` rows | pass | pass (it has none) | `TestSample`; costs below |
| (b), server policy | The real authorizer allows the sample and denies the rest | pass | pass (sample only) | `TestSample`: no server denial while it ran. `TestServerPolicy`: every other start, signal, poll and child tried was refused |
| GA | Docs and release notes mark it GA | pass (Technical Architect ruling, TICK-1339) | n/a | See "GA evidence" |

**The real authorizer.** This run used the server production runs, `temporal-server` built from the tree in `main` at `30adf3136` (step 1, PR #1459), with mTLS, one certificate per service, and the real pin queue `nava-agent-gadk1.0.0-adk2.8.0`. Storage was in-memory SQLite. `TestServerPolicy` uses workers without our guard, so only the server can refuse:

| Attempt | Server |
|---|---|
| Interpreter starts an agent child of its own tenant, on the pin's queue | allowed |
| Child of another tenant | refused, `command_cross_tenant` |
| Child on another pin's queue, or on `nava-tq` | refused, `task_queue_not_allowed` |
| Child whose id is not a `nava.agent` id | refused, `workflow_type_not_allowed` |
| `nava-core`, `nava-operator`, `nava-offboard`, `nava-worker` or an unknown identity starts or signals an agent | refused |
| `nava-relay` starts one, or signals with start | refused, `workflow_type_not_allowed` |
| `nava-worker` polls another pin's queue | refused |

Four tests ran only on the dev server:

- `TestReplayAcrossPins` and `TestPinBump` need two pins, and the policy allows one. A real bump first adds the second queue to the policy.
- Two cases of `TestGuards` (a missing header, a cross-tenant child) need starts that the server itself refuses. `TestServerPolicy` covers the server's side.

## Cost of one replay

For the whole sample (4 model calls, 1 tool call, 2 writes proposed):

| | ADK child | Loop |
|---|---|---|
| History events | 101 to 107 | 128 to 131 |
| Blob reads | 11 to 12 | 0 |
| Insert-or-get calls that write nothing | 9 | 0 |
| `agent_payload` rows for the run | 19 to 20 | 0 |

The ranges are over all recorded runs: how often the workflow wakes varies. Each replay on ADK reads and re-offers its blobs inside the workflow task, so the database is on the path of every cache miss (F10). This is a count, not a timing.

## GA evidence

| Source (read 2026-12-25) | What it says |
|---|---|
| Release notes of v1.0.0: tag `go/googleadk/v1.0.0` in `temporalio/ai-integrations`, commit `cd37f54a`, 2026-11-17, not marked pre-release | "`go.temporal.io/googleadk` is now generally available" |
| README in the v1.0.0 module, also on pkg.go.dev | "Release stage: Generally Available." |
| docs.temporal.io, Go › Integrations › Google ADK (updated 2026-12-01) | No stage for the integration. Streaming is "experimental"; we do not use it |
| docs.temporal.io, Go integrations list, integrations page, release stages page | No stage stated |
| OTel GenAI semantic conventions (`open-telemetry/semantic-conventions-genai` v0.1.0, 2026-11-21) | Status: **Development**. Attribute names may change |

**Ruling (Technical Architect, 2026-12-25): pass.** The rule exists to keep out a pre-release or preview integration. The README is Temporal's own documentation inside the exact version we pin, so it counts as "docs", and no Temporal source says otherwise. GA covers the module only: streaming and `tool.WithConfirmation` stay banned. If docs.temporal.io ever labels the Go integration pre-release or preview at our pin, SP-0 must be rerun.

## Findings

**F1. The pin ceiling.** `go build` against v2.9.0 fails: `*googleadk.TemporalModel does not implement model.LLM (missing method Capabilities)`. A security fix in ADK v2.9 or later would not reach us until Temporal releases a new integration. The fix is temporalio/ai-integrations#745, open and unreleased on 2026-12-25. The Technical Architect accepts the ceiling on three conditions:

1. ADK goes in the root `go.mod`, so `govulncheck` covers it.
2. Risk R7 (RFC-030 §9 and ADR-012) gains this text: "The integration caps ADK: `googleadk v1.0.0` builds only with `adk/v2` ≤ v2.8.0. If a security advisory hits an ADK package we import and no compatible integration release exists within the advisory's fix window, we switch to the D3 loop (`loophost` from SP-0)." The trigger is any `govulncheck` finding in `google.golang.org/adk/v2`, or the release that includes #745.
3. Moving to `NewModelWithCapabilities` after that release is a pin bump: new queue, replay gate, drain.

The one ADK advisory after v2.8.0 that the review found, GHSA-v8g9-9ph5-xcxr (fixed in v2.11.0), is in `gcsartifact`, which the sample does not import.

**F2. Panic recovery.** Both pins recover a panic at node level (`workflow/scheduler.go`) and return it as an error. From v2.9.0, by source reading, a panic in a tool call is recovered as well and given to the model as text. Without the latch, a missing blob ended the workflow as `Failed` with no task retry. With it, the task fails, is retried, and recovers.

**F3. The guard's references-only rule accepts UUIDs, not a SHA-256.** The prototype writes the hash as two UUID-shaped halves so the guard can stay unmodified. The parent also cannot receive an outcome word: it gets the run id and must read the outcome from the row.

**F4. The SDK decodes inputs before the guard runs.** The converter cannot use the guard's verified tenant for them. The prototype reads the `nava-tenant` header in its own propagator.

**F5. The guard counts a denial for every provider error.** One failed run gave 10 ERROR lines on ADK and 3 on the loop. An ordinary provider outage would look like a tenancy alert.

**F6. Call ids come from the model.** `ActivityAsTool` passes only the model's arguments, so the workflow has to add the call id used in the idempotency key. A model that repeats an id would hide a second write.

**F7. Replays need the run's own workflow id.** `ReplayWorkflowHistory` uses the id `ReplayId`, which names no tenant, so the guard fails the replay. Use `ReplayWorkflowHistoryWithOptions` with `OriginalExecution`.

**F8. The relay cannot signal the agent id the RFC gives (found in Security's review of PR #1459).** RFC-030 D3-ADK sets `target_key = nava.agent:<parent ref>:<step>`. The relay's `WorkflowID` (`internal/relay/dispatch.go`) sends only to `<kind>:<uuid>`, so an approval would never reach such a run. The sample did not show this: it uses `nava.agent:<run uuid>`, which the relay accepts, and it signals through its own client, not through the relay.

**F9. The server's parent rule refuses known kinds, it does not require the interpreter (same review).** A parent id such as `t:<tenant>:wf:1` or `t:<tenant>:nava.agent.x:1` may start an agent in its own tenant. Tenant isolation does not depend on this rule. Security rates it Low and does not block on it.

**F10. Blob reads run into Temporal's deadlock detector.** The converter reads and writes blobs on the workflow goroutine. The SDK fails a workflow task whose goroutine does not yield for one second (`[TMPRL1101] Potential deadlock detected`), but our store timeout is five seconds. It first showed up when replays failed on a busy machine. `TestSlowBlobStore` makes it repeatable by delaying every blob call by 1.2 seconds. Before the fix the run never got as far as asking for approval. Two changes fix it:

- Wrap the converter in `workflow.DataConverterWithoutDeadlockDetection`. Our interceptor also encodes arguments outside the SDK's own converter calls, so it needs the same wrapper.
- Give the model activity's heartbeat and start-to-close timeouts room for one blob read and one write. Nothing heartbeats during those, and with a two-second heartbeat the activity timed out on all three attempts. RFC-030 D6's 15-second heartbeat is long enough for two store calls of up to five seconds each.

One limit stays: a replay reads all its blobs (11 to 12 here) in one workflow task, and that task has 10 seconds by default. If a blob read takes about a second, a full replay will not fit. We have not tested that case.

## What P13-15 (TICK-1353, converter) must do

- Wrap the converter, and every blob call the interceptor makes, in `DataConverterWithoutDeadlockDetection`, and keep the slow-store test (F10).
- Bound the total blob time of one replay, not only of one call: for example, read a run's blobs in one query, or set a longer workflow task timeout (F10).
- Keep the latch, and test it with `-no-latch` as the negative case (F2).
- Add an explicit claim-check form to the guard. Do not keep the two-UUID form used here: it passes only by accident of a shape check (F3, Technical Architect review).
- Allow plain references-only JSON in a `nava.agent` context. The child's start input, its signals and its result are that. RFC D37 (5) should say so.
- Take the tenant from the header and check it against the workflow id (F4).
- Scope the failure converter by the id's `nava.agent` kind. The SDK gives it no workflow type.
- Map provider errors to a fixed list before they reach the guard, with a test that a provider 5xx gives zero guard-denial metrics (F5).
- Hash the encoding name together with the data, or two encodings of the same bytes collide on `(tenant_id, sha256)`.

## What P13-16 (TICK-1354, loop host) must do

**Whichever host is used:**
- Check the approved decision row in the tool executor, in the same statement as the write, and keep a negative test. The workflow gate is for the person, not for safety, and our own loop could lose it too.
- Use an id the relay can signal (F8): one UUID after the kind, as the sample does, or a wider check in the relay's `WorkflowID`. Security must review a wider check.

**If ADK, before any production code starts an agent (F9, Security review):**
- Require the parent id to start with `t:<tenant>:nava.interpreter:` in `checkChildOnlyParent`, and reserve that prefix for the interpreter type in `checkReservedID` (`temporal-server/authz/commands.go`).
- Add `t:tenantA:wf:1`, `t:tenantA:nava.agent.x:1` and `t:tenantA:` as denied parents to `TestAgentParentIsTheInterpreter`.

**If ADK:**
- Register the wrapper itself in `ProcessRequest`, and keep a test that fails if the bare tool is registered.
- Refuse a turn that repeats a call id (F6).
- Keep the model activity's 15-second heartbeat (RFC-030 D6), and leave room in its start-to-close timeout for one blob read and one write (F10).
- Run one queue and one worker per live pin. A bump is a policy PR that adds the queue, a drain, then a policy PR that removes it.
- Keep recorded histories together with their blobs for the replay gate, and replay with `OriginalExecution` (F7).
- Do not use streaming or `tool.WithConfirmation`. Both are marked experimental.
- Turn off content capture in ADK's telemetry and pin the attribute names we read, because the conventions are in Development.
- Put ADK in the root `go.mod` with rows in `docs/pins.md` for `googleadk`, `adk/v2` and `genai`, so the vulnerability scan covers it. A nested module needs an ADR-001-A7 change and a new entry in `scripts/ci/vulncheck.sh`.

Rows for `docs/pins.md` when ADK lands:

| Module | Pin | Reason / known-broken |
|---|---|---|
| `go.temporal.io/googleadk` | v1.0.0 | GA (TICK-1339 ruling). Needs Go ≥ 1.26.10 and adk/v2 ≥ v2.6.0 |
| `google.golang.org/adk/v2` | v2.8.0 | Highest version that builds with googleadk v1.0.0. v2.9.0 to v2.11.0 break it (`TemporalModel` has no `Capabilities` method; fix in ai-integrations#745, not released) |

**If the fallback:**
- Take `loophost` as the starting point. Its history holds ids only, so it needs no converter, and P13-15 shrinks to nothing or is dropped.
- Remove the `nava.agent` allow-list entry in the same PR.
- It costs us the loop, the model adapters and the session format, which ADK would otherwise supply.

## How to rerun

The code is in `docs/adr/ADR-012/spikes/sp-0/`, not in `internal/ai/spike/` as the issue asked. ADR-001-A7 (V-7) allows no new `go.mod` in the tree, and putting ADK in the root `go.mod` would ship it before it is accepted. Copy it into place to run it, and do not commit the copy:

```sh
cp -r docs/adr/ADR-012/spikes/sp-0 internal/ai/spike
cd internal/ai/spike
mv go.mod.txt go.mod && mv go.sum.txt go.sum
go test -count=1 -p 1 -v .
```

It needs Docker, or `NAVA_SPIKE_PG` set to a superuser URL of a throwaway PostgreSQL.

To run it against our own Temporal server and its authorizer instead of the dev server, build `temporal-server`, make development certificates with its `devcerts` command, and set:

| Variable | Value |
|---|---|
| `NAVA_SPIKE_SERVER` | the server binary |
| `NAVA_SPIKE_SERVER_CONFIG` | `temporal-server/config` |
| `NAVA_SPIKE_CERTS` | the certificate directory |

This adds `TestServerPolicy`: which identities may start, signal and poll `nava.agent`, and which children the server refuses. It skips the four tests listed under "The real authorizer". Port 7233 must be free.
