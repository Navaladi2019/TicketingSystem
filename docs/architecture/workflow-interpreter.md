# Workflow interpreter (`nava.interpreter`)

Package `internal/workflow/interp` (P3-22a, TICK-349; PLAN-003 D-3-11, D-3-12, D-3-13, D-3-15, D-3-23). One Temporal workflow type, on `nava-tq`, runs any published v1 definition (`internal/workflow/def`, see `workflow-definition.md`). Worker registration and the relay start are P3-22b (TICK-367); see [Worker registration](#worker-registration-p3-22b).

## Reference-only

Workflow code holds the definition version id, the record id, the current step id and the `workerguard.Directive` the `NextStep` activity returns. It never holds the definition or a record value, so neither reaches a history (ADR-001 R1, CI-7).

| Value in history | Shape | Guard rule |
|---|---|---|
| Start input | `outbox.Delivery`, payload `{definition_version_id, record_id}` | `deliveryOK` |
| `NextStep` / `ApplyStep` argument | one `StepRef{definition_version_id, record_id, step, signal?}` (`signal` omitted, never null; `step` nil = start) | generic: UUID-only object |
| `NextStep` result | `workerguard.Directive` | `directiveOK`, only for the regular activity `workerguard.DirectiveActivity` (= `NextStep`) called from workflow type `workerguard.DirectiveWorkflow` (= `nava.interpreter`) |
| Signal | `outbox.Delivery` on `nava.interpreter.signal`, payload `{signal}` | `deliveryOK` |
| Continue-as-new input | `RunInput`: `Seen`, `Refs{step, pending_outbox[], pending_signal[]}` | `runInputOK` |
| Failure | `nava.WorkflowRejected` with a fixed `Rejection` text, `tenant_suspended` with its one fixed text, else `nava.Opaque` | `recordable` |

Only `NextStep` builds a `Directive`, and the guard enforces it: `directiveAllowed` accepts a `Directive` result only from a regular (never local) activity of type `workerguard.DirectiveActivity`, which `interp.NextStepActivity` is defined as. The calling workflow must also be of type `workerguard.DirectiveWorkflow`, which `interp.WorkflowType` is defined as, so a worker binary that registers its own activity under the `NextStep` name cannot record one (TICK-386). Any other activity that returns one, even a valid one, and a `NextStep` called from any other workflow type, has it withheld with a deny alert (D-P10 regression guard, TICK-367). Every value comes from the published definition and its step-id map. `WaitSeconds` is `def.Step.WaitSeconds()`, never a record field.

## Loop

```mermaid
flowchart TD
  S([start: Delivery]) --> N[NextStep activity<br/>loads version + record in the header tenant,<br/>resolves condition / branch]
  N --> C{ContinueAsNewSuggested?}
  C -- yes --> CAN([continue as new<br/>Refs.step = Directive.Step, Seen, pending])
  C -- no --> K{Directive.Kind}
  K -- timer --> T[NewTimer WaitSeconds] --> N
  K -- wait_signal --> W[one timer for the wait +<br/>signal channel, dedupe on outbox id] -- signal --> N
  W -- timeout --> N
  K -- update_record --> A[ApplyStep activity<br/>RecordWriter.Write, key wf:id:step] --> N
  K -- end --> E[CloseWorkflowRef] --> R([return])
  K -- other --> F([fail: RejectDirective])
```

- **Continue-as-new happens only between steps.** The check runs after `NextStep` returns and before the Directive's wait starts, never during a wait: `Refs` carries only the step, so a new run would restart the wait. A run continues at `Directive.Step`, which the next run's `NextStep` returns again. Deliveries still buffered on the channel are carried in `Refs.pending_*` and checked first by the next wait.
- **Signals.** A delivery is applied only when its `signal` is the one the wait awaits and its outbox id is new (`AppliedSignals.TryApply`, I7). Any other delivery is dropped. One timer covers the whole wait.
- **Retries.** `NextStep` and `ApplyStep` run with an explicit `RetryPolicy` (`interp.ActivityRetryPolicy`: 1 s initial, x2, 1 min maximum interval, `ActivityMaxAttempts` = 10), never the SDK default that retries forever, so a persistent retryable adapter fault fails the run as `nava.Opaque` (TICK-384 review).
- **Failures.** A business rejection from `RecordWriter` (`ErrValidation`, `ErrIllegalTransition`, `ErrForbidden`) and a missing version, record or step (`ErrNotFound`) are non-retryable `workerguard.Rejected` errors with fixed text. Anything else is retried (the policy above, 10 s per attempt), and the guard withholds its text as `nava.Opaque`. The guard keeps a `nava.WorkflowRejected` message only if it is one `Rejected` writes. AR-044's `guarderrtype` reports the type anywhere else.
- **Tenancy.** The activities take the tenant only from the context the activity guard set from the `nava-tenant` header, and pass it to the ports. The real adapters read in `workerguard.InTenantTx` (P3-22b, P3-43).

## Ports

```go
type DefinitionStore interface { Load(ctx, tenantID, versionID uuid.UUID) (*Version, error) } // Version{Definition, StepIDs}
type RecordReader    interface { Read(ctx, tenantID, recordID uuid.UUID) (map[string]any, error) }
type RecordWriter    interface { Write(ctx, tenantID, recordID, stepID uuid.UUID, idempotencyKey string, set map[string]any) error }
```

## Fixture seams (P3-24 uses these)

`internal/workflow/interp/interptest`, file-backed under one root so a test can drive a worker in another process through a mounted volume:

- `FixtureStore`: `<root>/<tenant>/definitions/<version>.json` + `.ids.json`, read on every `Load`. Use P3-20's fixtures and their committed id maps.
- `FileRecords`: `<root>/<tenant>/records/<record>.json`.
- `FileWriter`: one JSON line per call in `<root>/writes/calls.jsonl` (key, attempt, step, set), and one effect per key (`writes/applied/<sha256>.json`, created `O_EXCL`). `Applications(key)` is 0 or 1.
- Pause after commit: in an `interptest` build, `NAVA_INTERPTEST_PAUSE_DIR=<dir>` makes `ApplyStep` write `PauseMarker(dir, key)` after the write returns, then block until `ReleaseFile(dir, key)` exists.

depguard (`interp-fixtures`) refuses `interptest` outside `_test.go` files. P3-22b adds its build-tagged stack worker file there.

## Determinism lint (D-3-23)

`make lint` / `task lint` runs `scripts/ci/workflowcheck.sh` on `internal/workflow/...`, using the checker pinned in `tools/workflowcheck` (its own module; row in `docs/pins.md`). The reviewed overrides are in `tools/workflowcheck/workflowcheck.config.yaml`. `lint-fixture.sh` expects exactly the planted map range in `internal/platform/lintfixture/workflowmaprange.go`. As a second layer, `forbidigo` bans `time.Now` and `math/rand` in `internal/workflow/interp`.

## Worker registration (P3-22b)

`cmd/nava-worker` registers `nava.interpreter`, `NextStep`, `ApplyStep` and `await_tenant_active` on `nava-tq` behind the existing guard (`registerInterpreter`), with the ports `interpreterActivities` returns. Which ports depends on the build tag:

```mermaid
flowchart LR
  M[cmd/nava-worker main.go<br/>newWorker] --> P{build tag}
  P -- none: production image --> D[interp_default.go<br/>nil: nothing registered,<br/>activity poller only]
  P -- interptest: stack test worker --> T[interp_interptest.go<br/>interptest fakes over<br/>NAVA_INTERPTEST_FIXTURE_DIR,<br/>pause hook on NAVA_INTERPTEST_PAUSE_DIR]
  T --> R[registerInterpreter<br/>+ workflow poller on]
```

- The production image (`deploy/compose/nava-worker/Dockerfile`) builds the untagged binary. `TestProductionBuildLinksNoFakes` fails if that build links `interptest` or compiles `pause_interptest.go`, or if the Dockerfile builds with `-tags`.
- Production registers the interpreter with the database ports: `workflowdefs.Reader` (P3-41) and `recordports.Reader` / `recordports.Writer` (P3-43). The writer goes through the records pipeline as `source=workflow`, with causation from `workerguard.ResolveCause` only; its `TxRunner` runs on a pool of its own (`docs/budgets.md`, "Worker pipeline pool").
- `cichanged`'s `stackRoots()` and its package `-tags` include `interptest`, so a change to the fakes runs the stack stage.
- **Stack worker.** `nava-worker-interptest` (`deploy/compose/compose.test.yaml`, profile `interptest`) is the same Dockerfile built with `NAVA_BUILD_TAGS=interptest`. Its fixtures are a read-only bind mount (`NAVA_INTERPTEST_FIXTURES` on the host, `NAVA_INTERPTEST_FIXTURE_DIR` inside), and the fake writer writes to a tmpfs (`NAVA_INTERPTEST_WRITES_DIR`). It publishes no port. The always-on `nava-worker` stays the production image, activity-only, with no build args.
- **Stack cases** (`internal/workerstack/interp_test.go`, in the serial `worker` case): each test starts `nava-worker-interptest`, writes a `nava.interpreter` start row (`target_key nava.interpreter:<outbox id>`, decision 2026-11-01) its claimed `cascade_start` key and its `workflow_ref` as `cascade.ClaimStart` and `outbox.EnqueueStart` would (ADR-001 A5-6, TICK-416), on a record that carries a causation origin, and reads the result as `nava-core`. One case runs to the end step and checks that `workflow_ref` is closed. The other checks that tenant B's version or record is not found for tenant A. `t.Cleanup` removes the container and waits until compose lists none.
- **Queue sharing.** The rule (TICK-453): every worker that polls a task queue registers the same workflow types. The always-on `nava-worker` registers `audit.seal` on `nava-tq`, so every case that brings its own workflow worker there takes it out first. The `temporalstack` package (`sdk` and `demo_outbox`, whose test bodies are registered as `nava.interpreter` since TICK-374) swaps it in its `TestMain` for `nava-worker-activities` (`compose.test.yaml`, profile `activityonly`): the same image with `NAVA_WORKER_WORKFLOWS=off`, which still runs the service activities the bodies schedule (`nava.workflow_ref.Close`) and polls no workflow task. The interpreter cases stop it in `startInterpWorker`, since `nava-worker-interptest` runs those activities itself. `TestTemporalstackKeepsTheServiceActivities` (`tools/ci/stackcases`) fails if the swap is lost. Those cases are all serial, so none overlaps another. `TestWorkerServiceSealsThroughTheGuard` (`worker` case) is the one that keeps `nava-worker` up: it starts no worker of its own, and the relay starts `audit.seal`. This covers CI and `make stack-tests`. It does not cover `make stack-test-worker` run by hand beside another suite. Two checks assert it (TICK-374): `TestInterpreterQueueOrdering` (`tools/ci/stackcases`, in `task test`) fails if a case header makes a `temporalstack` or `workerstack` case parallel. The test-body workers (`startPlatformWorker` in `temporalstack`) fail a test that would start a body while `nava-worker-interptest` is running. A hand-run `make stack-test-sdk` after an interpreter case has started is therefore caught; one started first is not. The always-on `nava-worker` polls activity tasks on `nava-tq` and does not register `NextStep`/`ApplyStep`. An attempt it took would fail as `ActivityNotRegisteredError` (retryable), spend one of the 10 attempts and add up to a minute of backoff. So each interpreter case stops it before `nava-worker-interptest` starts. Its `t.Cleanup` (registered before the stop, run on failure too) starts it again with `up --no-deps --wait`, so it is healthy before the next test and `demo_outbox`. While the case runs, `nava-worker-interptest` is the only `nava-tq` poller.

## Suspended tenants: hold and resume (ADR-016 D6, TICK-1490)

A suspended tenant's workflow stops at its next step and goes on after reactivation. Code: `internal/workflow/interp/hold.go`. Nothing can suspend a tenant yet; the operator's route ships only after every worker runs this version, because an older worker neither holds a run nor replays one that was held.

```mermaid
sequenceDiagram
  participant W as nava.interpreter
  participant S as NextStep or ApplyStep
  participant T as await_tenant_active
  participant D as tenants.state (own tenant, RLS)
  W->>S: step, input X
  S->>D: read state
  D-->>S: suspended
  S-->>W: tenant_suspended, non-retryable; nothing written
  W->>T: no input
  loop 1 s, 2 s, 4 s ... then every 5 min
    T->>D: read state
    D-->>T: suspended
    T-->>T: tenant_suspended, retryable
  end
  D-->>T: active
  T-->>W: ok
  W->>S: the same step, input X
```

- **The check comes first.** `NextStep` and `ApplyStep` read the state (`TenantStates`; the real port is `workerguard.TenantStates`) before they read or write anything else. A failed read is an ordinary retryable error. With no port set, every step fails.
- **A step that already passed the check finishes.** Suspension is not a barrier against a write in flight.
- **No limit.** `await_tenant_active` has no schedule-to-close timeout and 2^30 attempts. A run suspended again is held again. Cancelling the workflow ends the wait.
- **Timers and signals keep arriving** while a run is held. A signal waits on the channel and each is acted on once, after reactivation. A timeout that passed while the tenant was suspended counts as passed.
- **The guard must know the type.** `workerguard.ErrTypeTenantSuspended` is in `failureTypeAllowed`. Withheld as `nava.Opaque`, the interpreter could not recognise it and the run would fail for good.
- **No `workflow.GetVersion`.** No history recorded before the hold can contain the failure that leads to the new branch, so every older history replays unchanged. `held.json` is a held run recorded on a real server.
- **Held or exempt.** `interp.ActivityHolds` declares every activity `nava-worker` registers. `TestEveryActivityIsHeldOrExempt` (`cmd/nava-worker`) fails on one that is missing. Held: `NextStep`, `ApplyStep`. Exempt: `await_tenant_active`, `CloseWorkflowRef`, the date sweep, audit sealing, and the field-index and schema-backfill jobs.

## Re-walks inside one attempt (TICK-784)

Two races used to fail a step, or use up `ActivityMaxAttempts`, when a retry within the same attempt is enough:

- **Stale cause.** A newer `workflow_cause` row reached the run while `ApplyStep` ran under the older `StepRef.Cause`. `recordports.Writer` still refuses it (`interp.ErrStaleCause`, an `ErrForbidden`), unless the key already committed (a replay, TICK-712). `ApplyStep` then asks `Causes` (`workerguard.CauseTracker`) for the run's newest row and writes again with that id, up to `MaxStaleCauseRetries` times. The id is a reference only: the writer resolves it again with `ResolveCause`, so the write takes the newest row's origin and depth + 1. The lookup reads only the calling run's rows (the ref comes from the workflow id) of the guard's tenant, under RLS. With no row of its own, or no row newer than the one refused, the refusal stands, and the depth never falls back to 0. The workflow's own `ref.Cause` is unchanged, so later steps repeat the lookup.
- **Record moved.** `WaitTracker` refuses a wait when the record left the version the walk read (`workerguard.ErrRecordMoved`). `NextStep` walks again against the new version up to `MaxRecordMovedRewalks` times, and only then fails the attempt, retryably.

```mermaid
sequenceDiagram
  participant A as ApplyStep
  participant W as recordports.Writer
  participant C as CauseTracker
  A->>W: Write(cause = StepRef.Cause)
  W-->>A: ErrStaleCause (key not committed)
  A->>C: NewestCause (run from workflow id, tenant from guard)
  C-->>A: newest outbox id
  A->>W: Write(cause = newest)
  W->>W: ResolveCause: own run, newest row, depth + 1
  W-->>A: ok
```

## Version pinning and crash tests (P3-24)

- **Pinning** (`internal/workflow/interp/pinning_test.go`, `testsuite`): `testdata/pinned-v1` and `pinned-v2` differ only in the `update_record` value after a 5 s timer, with one step-id map. v2 is published into the fixture store while the v1 run waits on the timer: the v1 run writes v1's value, also when it continues as new at that point, and a new run on v2 writes v2's.
- **Crash** (`internal/workerstack/interp_crash_test.go`, tag `workerstack,interpcrash`; stack case `interpreter`, `make stack-test-interpreter`): the run starts on `testdata/applyonce`. The test sets `NAVA_INTERPTEST_WRITES_DIR` and `NAVA_INTERPTEST_PAUSE_DIR` to a per-run directory in the `interptest-state` volume (`compose.test.yaml`), waits for the pause marker, kills `nava-worker-interptest` with SIGKILL (exit 137), creates the release file and starts the same container again. A fresh one-shot container then reads `calls.jsonl` and the applied files: at least 2 calls, an attempt above 1, the one key `wf:<workflow id>:<step id>`, and exactly 1 applied effect. Without these variables the writer stays on the tmpfs and the hook stays off.
- The retry of the killed attempt waits for `ApplyStep`'s `StartToCloseTimeout` (10 s, `interp.activityStartToClose`; P3-24 contract, TICK-387), so the case runs well under its 90 s budget (it took about 70 s with the old 1 min). The kill has to land within those 10 s of the attempt's start, or the live worker retries the attempt itself; marker polling plus the kill take a few seconds.
- The same crash case against the real `pipeline.Write` is P3-43/P3-44.
