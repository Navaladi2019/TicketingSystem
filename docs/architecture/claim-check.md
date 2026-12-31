# Claim check for AI texts

TICK-1353 (P13-15). Decisions: RFC-030 D37, [ADR-012-E4](../adr/ADR-012-E4-agent-plain-ids-and-adk-ceiling.md), [ADR-012-E6](../adr/ADR-012-E6-one-key-per-agent-run.md), [ADR-024-E1](../adr/ADR-024-E1-stop-ends-agent-run.md) E1-6. Code: `internal/ai/claimcheck` and the agent rules in `internal/workerguard` (`agent.go`, `agentguard.go`).

An AI agent runs as the Temporal workflow `nava.agent`. Temporal keeps every value of a workflow in its history, in a database without row-level security. So the agent's texts go to our table `agent_payload`, and the history gets a reference: `{"tenant", "mac"}`.

```mermaid
sequenceDiagram
  participant W as nava.agent code
  participant I as TICK-1354 interceptors
  participant C as claimcheck.Converter
  participant P as PostgreSQL (nava_worker, RLS)
  participant G as worker guard
  participant T as Temporal history

  Note over W,T: First execution
  W->>I: ExecuteActivity(prompt)
  I->>C: EncodeInWorkflow
  C->>P: key, then insert-or-get the text
  C-->>I: reference as RawValue
  I->>G: checks: own tenant's reference?
  G->>T: reference
  Note over W,T: Replay
  I->>C: EncodeInWorkflow
  C-->>I: a mark: no read, no write
  T->>C: a recorded result: reference
  C->>P: first read only: key and all texts, one query
  C-->>W: text, after its checksum matches
```

## What is plain in the history

| Value | Why |
|---|---|
| Nothing, or `null` | No content |
| `AgentInput`, `AgentResult`: `{run_id}` | An id. Matched by Go type, decoded strictly, and only for this run |
| `outbox.Delivery` with an empty inner payload | A wake-up signal, under a name in `agentSignals` |
| The errors `nava.RunClosed` and `nava.Opaque` | Fixed text |

Everything else in `nava.agent` is stored. Every other workflow type is encoded as before, byte for byte.

## When something is missing

| Case | In a workflow | In an activity |
|---|---|---|
| Text or key missing, and the run has ended | Ends quietly; `nava.agent.quiet_ends` counts it | `nava.RunClosed`, not retried |
| Missing, and the run is open or has no row | Alert; the workflow task fails and is retried | Alert; `nava.Opaque` |
| Wrong checksum, wrong tenant, not a reference, database down | The same, also if the run has ended | The same |
| Input of a continue-as-new, missing on an ended run | The workflow closes as failed with `nava.RunClosed`, because the SDK decodes the input before any of our code runs | |

The checks run in this order: workflow id against the header's tenant, shape, the reference's tenant, key, row, checksum. So a foreign reference raises the alert also when the run's key is gone.

An alert is the log line of `nava-worker` with `alert=true` and `guard=claim_check`, and one count on `nava.worker.guard.decisions`. The operator's steps are in the handbook, [An AI step can't read its texts](../handbook/src/operations/agent-missing-text.md).

## Logs and spans

Our logs and traces get no error text of an agent either. The SDK logs activity errors and workflow panics, and the tracing interceptor sits outside the guard. So the guard passes both on with only the error's shape: the Go types in its chain and the error type of an `ApplicationError`, for example `panic: *errors.joinError`. A panic's log line keeps its stack. The full text of an error is in `agent_payload`; the text of a panic is nowhere.

## Cold replay

The first read of a replay loads the key and all texts of the run in one query. Later reads come from memory. The holder drops the texts when the replayed task is over, or after a minute, and keeps the key. A replay writes nothing.

`TestColdReplayBudget`, with 1 s added to every store call: about 3,000 events and 1,021 texts take 1 read and 1 write, 2.2 s in all.

## Ways around the converter

The SDK encodes some values without telling the converter whose they are. `isolation_test.go` has a case for each.

| Path | What happens |
|---|---|
| Summary of an activity, local activity, timer, side effect or child, and a child's details | The guard drops it for `nava.agent`, without an alert. It is only a label in Temporal's UI |
| An activity's `ActivityID`, and `Priority.FairnessKey` of an activity or child | The guard refuses the command, with the alert |
| A search attribute other than `NavaTenantId`, upserted or set on a child | The same |
| An activity finished with `Client.CompleteActivity` and a task token, outside the activity's context | A result is refused with the alert (`outcome=no_workflow`); an error gets the text of `nava.Opaque`. The SDK names no workflow, so this holds for every workflow type on this client. No code of ours does it today |

## Limits

- **Error texts can't be read in the workflow.** Agent code sees an error's type and flags, and "Encoded failure" as its text. The SDK gives the failure converter no workflow context there, so each error in a replay would be a query of its own.
- **A failed workflow task has a fixed text for every workflow type** on a worker with this converter: the SDK doesn't say which workflow it was. The worker's log has its shape and stack.
- **Temporal's metadata query is refused** for `nava.agent`, with the alert: its answer is neither a reference nor a plain body.
- **An error type is recorded in plain**, because retry policies name it. One that could be a sentence (a space, or over 200 characters) is replaced by `nava.Opaque`, with the alert.
