# Workflow interpreter (`nava.interpreter`)

Package `internal/workflow/interp` (P3-22a, TICK-349; PLAN-003 D-3-11, D-3-12, D-3-13, D-3-15, D-3-23). One Temporal workflow type, on `nava-tq`, runs any published v1 definition (`internal/workflow/def`, see `workflow-definition.md`). Worker registration and the relay start are P3-22b (TICK-367); see [Worker registration](#worker-registration-p3-22b).

## Reference-only

Workflow code holds the definition version id, the record id, the current step id and the `workerguard.Directive` the `NextStep` activity returns. It never holds the definition or a record value, so neither reaches a history (ADR-001 R1, CI-7).

| Value in history | Shape | Guard rule |
|---|---|---|
| Start input | `outbox.Delivery`, payload `{definition_version_id, record_id}`. Of a retried run: `RunInput` with the same payload and `Refs{step}` ([The start of a retried run](#the-start-of-a-retried-run-adr-024-d9-tick-1884)) | `deliveryOK`, `runInputOK` |
| `NextStep` / `ApplyStep` argument | one `StepRef{definition_version_id, record_id, step, signal?, cause, taken?, from_step_id?, from_exit?}` (an unset field is omitted, never null; `step` nil = start). The last three are for `NextStep` only ([The saved position](#the-saved-position-adr-021-tick-1589)) | generic: UUID-only object |
| `NextStep` result | `workerguard.Directive` | `directiveOK`, only for the regular activity `workerguard.DirectiveActivity` (= `NextStep`) called from workflow type `workerguard.DirectiveWorkflow` (= `nava.interpreter`) |
| `ApplyStep` result | none for `update_record`; `ApplyResult{next, exit}`, two UUIDs, for `apply` | generic: UUID-only object, or none |
| `StartAgent` / `AgentOutcome` / `EndAgent` | the same `StepRef`; the results are UUIDs: `{agent}` or `{next, exit}`, `ApplyResult` or none, `ApplyResult` | generic: UUID-only object, or none |
| Signal | `outbox.Delivery` on `nava.interpreter.signal`, payload `{signal}` | `deliveryOK` |
| Continue-as-new input | `RunInput`: `Seen`, `Refs{step, pending_outbox[], pending_signal[]}` | `runInputOK` |
| Close input, only for a run that failed or was cancelled | `workerguard.CloseInput{step, code, version}`, three UUIDs; `code` stands for a fixed word | generic: UUID-only object |
| Marker and search attribute of `workflow.GetVersion`, only when a run fails | the constants `interp-close-on-failure` and `1` | none: written by the SDK; `TestHistoriesHoldReferencesOnly` accepts only these values |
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
  K -- apply --> AP[ApplyStep activity<br/>RecordWriter.Apply, key wf:id:step] -- "{next, exit}" --> N
  K -- agent --> G["StartAgent, child nava.agent,<br/>EndAgent or AgentOutcome"] -- "{next, exit}" --> N
  K -- end --> E[CloseWorkflowRef, no input] --> R([return])
  K -- other --> F[any error, or cancelled:<br/>CloseWorkflowRef step, code, version]
  N -- error --> F
  A -- error --> F
  AP -- error --> F
  G -- error --> F
  F --> X([fail with the run's own error])
```

- **Continue-as-new happens only between steps,** and while the run waits for an agent ([An AI step](#an-ai-step-adr-012-e4-adr-012-a3)). The check runs after `NextStep` returns and before the Directive's wait starts, never during a wait: `Refs` carries only the step, so a new run would restart the wait. A run continues at `Directive.Step`, which the next run's `NextStep` returns again. Deliveries still buffered on the channel are carried in `Refs.pending_*` and checked first by the next wait.
- **Signals.** A delivery is applied only when its `signal` is the one the wait awaits and its outbox id is new (`AppliedSignals.TryApply`, I7). Any other delivery is dropped. One timer covers the whole wait.
- **Retries.** `NextStep` and `ApplyStep` run with an explicit `RetryPolicy` (`interp.ActivityRetryPolicy`: 1 s initial, x2, 1 min maximum interval, `ActivityMaxAttempts` = 10), never the SDK default that retries forever, so a persistent retryable adapter fault fails the run as `nava.Opaque` (TICK-384 review).
- **Failures.** A business rejection from `RecordWriter` (`ErrValidation`, `ErrIllegalTransition`, `ErrForbidden`, `ErrLoopLimit`, `ErrRunClosed`) and a missing version, record or step (`ErrNotFound`) are non-retryable `workerguard.Rejected` errors with fixed text. Anything else is retried (the policy above, 10 s per attempt), and the guard withholds its text as `nava.Opaque`. The guard keeps a `nava.WorkflowRejected` message only if it is one `Rejected` writes. AR-044's `guarderrtype` reports the type anywhere else.
- **Tenancy.** The activities take the tenant only from the context the activity guard set from the `nava-tenant` header, and pass it to the ports. The real adapters read in `workerguard.InTenantTx` (P3-22b, P3-43).

- **Step types.** `NextStep` finds a step's type through `steptype/registry` and has no switch over the types: see [Step types](workflow-definition.md#step-types-adr-024-d13-tick-1881).

## An AI step (ADR-012-E4, ADR-012-A3)

`agent` names the step alone, like `apply`. The interpreter then does this (`agentstep.go`):

1. **`StartAgent`** creates the agent's rows, or finds them, and returns the agent's id. If no agent can run, it returns the step at `on_error` instead. If the agent has ended already, it returns the step that the agent's own way out leads to.
2. **The child workflow** `nava.agent` starts under that id, on the queue of its pin. Its parent close policy is `ABANDON`, and a second start is refused.
3. **The wait.** The run that started the child waits for it. It keeps every signal that arrives meanwhile for a later `wait_signal` step. If the server suggests it, the run continues as new and the agent keeps running.
4. **A later run of the interpreter** can't wait for a child that isn't its own. Its start is answered with "already started", and it then calls **`AgentOutcome`** after 10 s, doubling up to 5 minutes.
5. **`EndAgent`** reads the way out once the child has ended, or couldn't start. An agent that is still open then ends as `failed` with `on_error`. The child's own result is never used.

`agent_wait` is for external agents and no step sends it yet. It waits for a signal or for `due_at`, and then calls `NextStep` for the same step again.

[agent-host.md](agent-host.md) says what the agent does.

## A refused change that goes on (ADR-024 D14, TICK-1881)

An `update_record` step with `on_rejected` gets the instruction `apply`: the step alone, with no `next` and no wait. `ApplyStep` answers where the run goes on, and the workflow sends that way out as `from_exit`. A step without `on_rejected` keeps `update_record`, and its `ApplyStep` answers nothing, so running workflows and recorded histories do not change and there is no `workflow.GetVersion`. `refused-goes-on.json` is a recorded run that went on this way.

**Which refusals go on** (`refusedChange`, `recordports`). It names each one, so an error added later does not go on by accident:

| What happened | With `on_rejected` |
|---|---|
| Validation, a field that can't change, a unique value taken, a removed assignment group, an illegal state change | goes on at `on_rejected` |
| Loop limit, a refused right, run closed, record not found, an invalid command, the key names another record | the run fails, as without it |
| Everything else | retried, as without it |

**The way out is stored with the write key,** in the same transaction, so every attempt of a step answers the same:

| Row in `record_write_keys` | Answer to a repeat |
|---|---|
| `update`, `way_out` `next` or empty | `next` |
| `no_write`, `way_out` `on_rejected` | `on_rejected`; it is never taken for a saved change |

```mermaid
sequenceDiagram
  participant A as ApplyStep
  participant K as record_write_keys
  participant P as records pipeline
  participant W as workflow_ref row
  A->>K: the row of this key?
  alt there is one
    K-->>A: its way out; nothing is evaluated
  else none
    A->>P: write, inside a savepoint
    alt saved
      P->>K: update, next
    else refused by the record's rules
      A->>A: roll back to the savepoint
      A->>W: still open? FOR SHARE (else run_closed)
      A->>K: no_write, on_rejected
    end
  end
```

- **The lookup comes first,** before the stale-cause check, for both instructions.
- **Two attempts at once:** the unique key lets one in. The other rolls back, reads the stored row in a new transaction and answers the same. It also looks there after a version conflict, because the other attempt may have finished before the record moved. It is an error only if the row belongs to another record.
- **Lock order** stays the record, then the run's row. For a `no_write` row the record's lock is `FOR KEY SHARE`, the one the foreign key takes anyway, so it never waits for a write to the record.
- **The refused version:** a `no_write` row is stored only while the record is still at the version that was refused. If a user's change was committed in between, nothing is stored: the attempt ends with a version conflict and the next one judges the new version.
- **Before a rollback to an older worker:** an older worker fails a run whose instruction is `apply`. No version can have `on_rejected` while publish refuses it.

## The start of a retried run (ADR-024 D9, TICK-1884)

A retry of a failed run is a new run on the same record and version. It begins at the failed step, and that step's write uses the write key of the first run that tried it. So a change that run did save is not saved twice. `POST /workflow-runs/{id}:retry` books it, see [EnqueueRetryStart](outbox-producer.md#enqueueretrystart-tick-1968).

| Where | Value |
|---|---|
| `outbox` row | a `nava.interpreter` start with a third payload key: `{definition_version_id, record_id, start_step}` |
| `workflow_ref` row | `retry_of`, `write_key_run_id` and `start_step_id`, all set; `start_step_id` equals `start_step` |

```mermaid
sequenceDiagram
  participant O as outbox row
  participant L as relay
  participant I as interpreter
  participant A as ApplyStep transaction
  participant W as workflow_ref row
  O->>L: payload with start_step
  L->>I: RunInput: payload of two keys, Refs{step: start_step}
  I->>I: NextStep from that step, saves its position
  I->>A: the step, if it is an update_record
  A->>W: write_key_run_id, if this step is start_step_id
  alt it is
    A->>A: key wf:t:tenant:nava.interpreter:write_key_run_id:step
  else any later step, or no retry
    A->>A: the run's own key
  end
  A->>A: look the key up, then write as always
```

- **The tenant in a borrowed key** is the one the guard verified, never a stored one. A `write_key_run_id` that names another tenant's run finds nothing of that tenant. Code: `workerguard.BorrowedKeyWorkflow`, called by `recordports.Writer`.
- **Read from `workflow_ref`, in the write's transaction, without a lock:** the three columns never change. The outbox row may be purged by then, for example after a long suspension.
- **What the first run left:** a saved change or a `no_write` row means the retry writes nothing and follows the stored way out. A saved change without a way out means `next`.
- **Retry of a retry:** `write_key_run_id` is still the first run that tried the step, not the direct predecessor.
- **A late attempt of the failed run** finds its run closed (`run_closed`), or, if the retry has saved already, answers what the retry stored. The unique key and the record's lock leave one write.
- **A run without a row** is refused as `run_closed` before the key lookup, also when it repeats a saved step.
- **A `start_step` that is no step of the version** fails the run with `not_found`.

**Upgrade: no such row may exist until every relay and every worker runs this release.** An old relay marks the row dead. An old worker writes the first step under the new run's own key, so a change that was saved already is saved again. So S90 must run everywhere before the API with the retry route (S88) does; while no installation exists, S90 in `main` is enough (D-24-6). **Rollback:** before an older relay or worker starts, no retried run may be open and no start row with `start_step` may be waiting.

## How a run ends (ADR-024 D7, TICK-1676)

Every run closes its `workflow_ref` row, and the row says how the run ended. Code: `closeFailed` (`internal/workflow/interp/workflow.go`), `internal/workerguard/runclose.go` and `workflowref.go`.

| How the run ended | Input of `CloseWorkflowRef` | `outcome` | `failed_step_id`, `failure_code` |
|---|---|---|---|
| Reached its end step | none | `completed` | empty |
| Failed | step, code, version | `failed` | the step, and the word of the code |
| Cancelled | step, code `canceled`, version | `stopped` | empty |
| Closed before TICK-1676 | none | empty: "result not recorded" | empty |

- **The step** is the one a `NextStep` call began at while it runs, then the one it returned. A run that failed before it had a step sends the empty UUID, and the activity reads the start step of the version. With no such version the step stays empty.
- **The code** is a UUID in the history, because an activity argument may hold nothing else. The words are one list, `closeCodes`: `not_found`, `bad_input`, `step_invalid`, `directive_invalid`, `validation`, `illegal_transition`, `forbidden`, `loop_limit`, `run_closed`, `position_refused`, `timeout`, `canceled`, `other`. A word is only ever added, because its UUID is in histories. No error text is stored.
- **The first close wins**, for all four columns. A later close changes nothing and succeeds.
- **The run fails with its own error**, also when the close fails. That row then stays open.
- **The end step's own close** is not repeated when it fails: every step succeeded, so the run is not marked `failed`.
- **The close of a cancelled run** runs on a disconnected context. So does the end step's own close: a run cancelled while it closes has done all its steps, and still completes.
- **Continue-as-new** closes nothing.
- **Replay.** The close is behind `workflow.GetVersion("interp-close-on-failure")`, asked only when a run fails. `failed-apply.json` and `failed-next.json` are runs that failed before it; `failed-closed.json` is one that failed with it.

### A closed run writes nothing

`ApplyStep` checks inside its write transaction that its run is still open. `recordports.Writer` sets `pipeline.Command.AfterLock` to `workerguard.LockOpenRun`:

```mermaid
sequenceDiagram
  participant A as ApplyStep transaction
  participant R as records row
  participant W as workflow_ref row
  participant C as a close or a stop
  A->>R: lock
  A->>W: SELECT ... closed_at IS NULL FOR SHARE
  alt open
    C-->>W: waits
    A->>A: write the record, commit
    C->>W: close
  else closed or purged
    A-->>A: run_closed, not retried, nothing written
  end
```

- The tenant is the one the guard verified and the run comes from the workflow id, never from the activity's input.
- **Lock order:** the record, then the run's row. Taking a signal number (TICK-1345) and `SavePosition` use the same order.
- A step that was saved before the run closed still answers success when it is retried: the saved key is checked first. If the row is gone, the answer is `run_closed`.

### Upgrade and rollback

- **Upgrade:** migrate, then stop **all** old workers before the first new one starts. An old worker fails a run without closing its row. It also ignores the close input, so it closes a failed run without an outcome.
- **Rollback:** stop all new workers, then start the old ones; the columns can stay. The saved positions go stale, so clear them before you upgrade again: see [Upgrade and rollback of the position](#upgrade-and-rollback-of-the-position). Old workers cannot replay a run that failed under the new code. Most such runs are closed already, so only a query or a reset would notice. A run that was still running its failure close when the new workers stopped is not closed: an old worker finishes the close (without an outcome) and then cannot replay the run, so the run stays open with a failing workflow task. Before starting old workers, check that `temporal workflow list --query 'WorkflowType="nava.interpreter" AND ExecutionStatus="Running" AND TemporalChangeVersion="interp-close-on-failure-1"'` is empty. Terminate any such run found later once its `workflow_ref` row is closed.

## The saved position (ADR-021, TICK-1589)

Every `NextStep` call saves where its run is on the run's `workflow_ref` row, before it returns. Code: `internal/workerguard/position.go` (`WaitTracker.SavePosition`).

| Column | What it holds |
|---|---|
| `step_id`, `cause` | the step of the Directive returned (the end step for `end`), `StepRef.Cause`. Only `step_id` tells whether a position was saved |
| `definition_version_id` | the version the run follows. The start writes it from its own payload (TICK-1946), and each save writes the same one. Null for a run that an older producer started and that has not saved yet |
| `wait_until` | the database's clock plus the wait, set when the step changes. A retry, or the first call after a continue-as-new, keeps it. Null for `update_record`, `apply` and `end` |
| `record_changed_signal_id` | the `record_changed` signal the run waits on, or null (D-3-29) |
| `signal_taken_seq` | the number of the last signal the run took; it never goes down |
| `walk_step_id`, `walk_scheduled_at`, `walk_attempt` | the `NextStep` call that saved: the step it began at, its scheduled time and its attempt |
| `definition_id`, `position_tracked` | set when the run starts. A run that was open before the upgrade gets `definition_id` from its next call and keeps `position_tracked = false` |

It is one `UPDATE`. A second one on this row in the same transaction could deadlock with a write that numbers a signal.

**What the workflow tells `NextStep`:**

- `taken` is the outbox id of the last delivery a wait received since the call before, used or dropped, also when the wait then timed out. A delivery that a continue-as-new only carries counts once a wait takes it. The number is read from the outbox row, and only if that row is addressed to this run; any other id changes nothing.
- `from_step_id` is the step the run just left, and `from_exit` stands for the way out (`next`, `on_timeout` or `on_rejected`, `workerguard.ExitID`). The first call of a run, and of a run that continued as new, sends neither.

### A late attempt

An attempt can stall, be given up by Temporal and still commit after a later one did. The `UPDATE` carries a fence against it (ADR-021-E1). It saves only if the run is open and one of these holds:

1. there is no saved position;
2. the run stands where this walk came from (`from_step_id`, or the step it began at), and no later attempt of this walk has saved;
3. this walk is the one that saved last, and this attempt is not older than the one that saved.

```mermaid
sequenceDiagram
  participant A1 as NextStep, attempt 1
  participant A2 as NextStep, attempt 2
  participant W as workflow_ref row
  A1->>A1: walks, then stalls
  A2->>W: saves step R (walk Q, attempt 2)
  A1->>W: saves step R (walk Q, attempt 1)
  W-->>A1: 0 rows: ErrLateAttempt, nothing changed
```

When no row changes, the same transaction reads why: a closed run is `RejectRunClosed` (not retried), an open one is `ErrLateAttempt` (type `nava.PositionRefused`, which Temporal retries), and no row is `nava.WorkflowRefNotFound`.

**Known exception (ADR-024-E2, E2-2).** A late attempt is accepted if its walk began at the step that is saved now and also saves that step:

| Case | Accepted by |
|---|---|
| The first walk of a run was scheduled again after a suspension and has saved; then its old attempt arrives | rule 2 |
| A walk without `from_step_id` saved S, and a continue-as-new at S has saved; then the old attempt arrives | rule 2 |
| A walk from P that began at S saved S, and a continue-as-new at S, with its clock set back, has saved; then the old attempt arrives | rule 3 |

Only `walk_scheduled_at` and `walk_attempt` change, back or forward, and the run's next walk is accepted as usual. So nothing may show these two columns or use them to find the newest attempt.

**If every save is refused,** the run fails after its last attempt and closes with the code `position_refused`. That can happen to a healthy run only if a Temporal host's clock goes back by more than a suspension lasted (AR-TICK-1891-01).

CI-11 (`internal/records/pipeline/position_integration_test.go`) covers all of this.

### Upgrade and rollback of the position

- **Upgrade:** run the migrations, stop **all** old workers, then start any new service. The outbox holds the work meanwhile. An old worker sends no `from_step_id`, so the fence would refuse a walk it scheduled. It also does not save positions or taken signals, so a run it handled would look as if it still waited for a signal it already took.
- **Rollback:** stop all new workers, then start the old ones; the columns stay. Old workers neither save positions nor check the fence, so the saved position of every run they move goes stale, and `signal_taken_seq` stops growing (purge then keeps those signals longer; nothing is lost).
- **Upgrading again after a rollback:** with the old workers stopped and before any new worker starts, clear the stale positions as `nava_migrator`. Otherwise the fence refuses every walk of a run that moved under the old workers, and the run fails with `position_refused`:

  ```sql
  BEGIN;
  SET LOCAL lock_timeout = '5s';
  ALTER TABLE workflow_ref NO FORCE ROW LEVEL SECURITY;
  UPDATE workflow_ref
     SET step_id = NULL, walk_step_id = NULL, walk_scheduled_at = NULL, walk_attempt = NULL,
         position_tracked = false
   WHERE closed_at IS NULL AND (step_id IS NOT NULL OR position_tracked);
  ALTER TABLE workflow_ref FORCE ROW LEVEL SECURITY;
  COMMIT;
  ```

  - **`NO FORCE`** is needed because the table forces row security on its owner too: without it the `UPDATE` changes 0 rows and gives no error. Nobody else sees more meanwhile, because the transaction holds the table's lock until row security is forced again.
  - **`position_tracked`** goes to `false` because old workers take signals without recording them.
  - The fence's first rule then accepts each run's next walk, which saves the position again. A run that waits at that moment gets a new `wait_until` from that walk; nothing reads it until moves exist. No late attempt can use the cleared row, because every new worker was stopped before the rollback.

  `TestPosition_ClearedAfterARollback` (`internal/workerguard`) runs this block as it stands here.

## Ports

```go
type DefinitionStore interface { Load(ctx, tenantID, versionID uuid.UUID) (*Version, error) } // Version{Definition, StepIDs}
type RecordReader    interface { Read(ctx, tenantID, recordID uuid.UUID) (map[string]any, error) }
type RecordWriter    interface {
  Write(ctx, tenantID, recordID, stepID, cause uuid.UUID, idempotencyKey string, set map[string]any) error
  Apply(ctx, tenantID, recordID, stepID, cause uuid.UUID, idempotencyKey string, set map[string]any) (workerguard.Exit, error) // a step with on_rejected
}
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
- **Held or exempt.** `interp.ActivityHolds` declares every activity `nava-worker` registers. `TestEveryActivityIsHeldOrExempt` (`cmd/nava-worker`) fails on one that is missing. Held: `NextStep`, `ApplyStep`, `StartAgent`. Exempt: `await_tenant_active`, `CloseWorkflowRef`, `AgentOutcome`, `EndAgent`, the date sweep, the hourly run check, audit sealing, and the field-index and schema-backfill jobs.

## The step log and the starters of a run (TICK-1946)

**Step log (ADR-024 D6).** Every `NextStep` walk adds one row to `workflow_walk_log`, in the transaction that saves the position: a refused save logs nothing. Code: `logWalk` in `internal/workerguard/position.go`.

- `steps` is every step the walk passed, in order; the last one is where the run stands. `from_step_id` and `from_exit` are the step it left and the way out it took. Both are NULL on a run's first walk.
- The key is the run and the step the walk began at. A repeat of a walk corrects `steps` and keeps its time.
- A run that continues as new repeats the walk to the step it stands on. That walk is logged already, so nothing is added.

**Starters (ADR-024 D11, E1).** A start writes the chain of runs above it, topmost first, to `starter_version_ids` and `starter_step_ids` on its `workflow_ref` row. Code: `insertRefSQL` in `internal/outbox/outbox.go`.

| The start comes from | The chain |
|---|---|
| a save that a run made, also through a date that is already due | that run's chain, then its own version and saved step, read from its row in the same transaction |
| a save by a person or a system at depth 0, or the date sweep | empty |
| anything else, or a run whose own chain, version or step is NULL | NULL: not known, so the API hides the run |

**Dead runs** are found by the hourly check: see `docs/operator/run-check.md`.

## Re-walks inside one attempt (TICK-784)

Two races used to fail a step, or use up `ActivityMaxAttempts`, when a retry within the same attempt is enough:

- **Stale cause.** A newer `workflow_cause` row reached the run while `ApplyStep` ran under the older `StepRef.Cause`. `recordports.Writer` still refuses it (`interp.ErrStaleCause`, an `ErrForbidden`), unless the key already committed (a replay, TICK-712). `ApplyStep` then asks `Causes` (`workerguard.CauseTracker`) for the run's newest row and writes again with that id, up to `MaxStaleCauseRetries` times. The id is a reference only: the writer resolves it again with `ResolveCause`, so the write takes the newest row's origin and depth + 1. The lookup reads only the calling run's rows (the ref comes from the workflow id) of the guard's tenant, under RLS. With no row of its own, or no row newer than the one refused, the refusal stands, and the depth never falls back to 0. The workflow's own `ref.Cause` is unchanged, so later steps repeat the lookup.
- **Record moved.** `WaitTracker` refuses a wait when the record left the version the walk read (`workerguard.ErrRecordMoved`). `NextStep` walks again against the new version up to `MaxRecordMovedRewalks` times, and only then fails the attempt, retryably.

**What this means for a `record_changed` wait:** only a save made after the run began to wait wakes it. An earlier save is in the record that the run reads when it starts to wait, because `ErrRecordMoved` makes it read again. A workflow that waits for a value must therefore check that value first, then wait. Without the check it waits for the next save or its timeout.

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
