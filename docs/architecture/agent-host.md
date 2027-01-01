# The agent host

An AI step runs as its own durable workflow, `nava.agent`. The code is in
`internal/ai/agent` (rules and rows) and `internal/ai/agent/adkhost` (the
workflow on Google's Agent Development Kit, ADK). The decisions are in ADR-012
(D1a, A3, E4, E5, E6) and ADR-024-E1.

```mermaid
sequenceDiagram
    participant W as nava.agent (ADK)
    participant A as Activities
    participant DB as PostgreSQL
    participant M as Model
    W->>A: Prepare
    A->>DB: status running, offered actions
    loop until an answer or the last allowed proposal
        W->>A: InvokeModel (turn number, tool results)
        A->>DB: read the turns, reserve the cost
        A->>M: chat
        A->>DB: store the turn, extend the hash chain
        A-->>W: call ids and tool names
        alt a tool that reads
            W->>A: Read
        else propose_action
            W->>A: Propose: Gate.Check, then store
            Note over W,DB: a person decides in the database
            DB-->>W: wake signal, or the timer fires
            W->>A: Decisions or Expire
            W->>A: Apply, if accepted
        end
    end
    W->>A: Finish
    A->>DB: exit, applied count, delete the run's key
```

## Who holds what

- **The database holds the truth.** The request to the model is rebuilt from
  `agent_turn` on every turn, and each limit of the step is checked against the
  rows. Continuing as new therefore loses and resets nothing.
- **The workflow holds ids, names and enums.** No text of the model or the
  customer enters its code. What activities return goes through the claim-check
  converter ([claim-check.md](claim-check.md)).
- **A signal or a timer only wakes.** The decision is always read from the
  suggestion's row. Signals that wait together cost one read.
- **A proposal keeps its first stored answer.** The gate may answer differently
  a moment later, so a repeated `Propose` reads the row and doesn't ask again.

## How a run ends

`Finish` is the only way out, also when ADK returns an error or a tool fails.
It refuses while a suggestion is open or an accepted action hasn't run. The host
then waits for the decision or runs that action, and asks again. Only if
`Finish` itself keeps failing does the workflow fail.

## Rules that ADK must keep

`TestA3CI3` and `TestA3CI4` check these against the pinned ADK, with a replay of
every history. Run them again at each upgrade ([pins.md](../pins.md)).

- After the last allowed proposal the model gets no further request.
- The calls of one reply run one after the other, in its order.
- Only the first proposal of a reply is stored. The others are answered
  `one_at_a_time` and don't count.

The tools are activities of our own. The add-on's `ActivityAsTool` isn't used,
because the arguments must come from the stored turn and not from ADK.

## Who starts it

The interpreter does, and then waits:
[workflow-interpreter.md](workflow-interpreter.md#an-ai-step-adr-012-e4-adr-012-a3).
It takes the outcome from `agent_run`, never from the child's result.

## A suspended tenant

Every activity of the agent but `Finish` is refused for a suspended tenant
(ADR-016 D6). The host's interceptor then waits with `await_tenant_active` and
runs the same activity again, so ADK sees neither. A stop still ends the run
meanwhile.

## The worker

`nava-worker` runs the agents of a pin on a worker of their own
(`cmd/nava-worker/agents.go`).

- **The off switch** is `NAVA_AGENT_PINS_OFF`, read when the process starts. The
  runbook is the handbook page "Switch off agents".
- **Only what we use is registered.** The add-on also brings an activity that
  calls MCP servers. It is left out.
- **The release** is in the Temporal identity of every worker,
  `nava-worker/r<release>@<pid>@<host>`. `workerguard.WorkerReleaseOf` reads it.
  Release 1 is the first that knows AI steps.

## Versions

A run finishes on the versions it started on. They are in the task queue's name
(`nava-agent-gadk1.0.0-adk2.8.0`) and in `agent_run.loop_pin`.

The queue's name doesn't cover our own `workflow.go`. A change to which commands
`nava.agent` issues, or to their order, would strand every run in flight, and a
run can wait 30 days. Such a change needs one of these:

- `workflow.GetVersion` around the change. The old order stays for the runs that
  started with it.
- A new queue: a suffix on `Pin`, such as `-h2`. The old queue drains first
  ([agent-versions.md](../operator/agent-versions.md)).

Recorded runs in `internal/ai/agent/adkhost/testdata/histories` guard this.
`TestReplayRecordedRuns` replays them, and fails if a change would strand them.
`TestReplayNoticesOneChangedEvent` shows that one changed event is enough.
Among them are the runs of `TestA3CI3` and `TestA3CI4`, the rules for ADK.
`TestAgentPinIsWhatWeBuild` fails if `go.mod` and the pin name other versions.
Each new path gets a new recording (`make agent-record-histories`). Recordings
that are on `main` are never changed or removed. The histories hold only
references, so each file also has the texts and the run's key, all made up.

## Tests on a real Temporal server

Most tests use a fake server, which hands out the whole history with each task.
These need the real one (`make agent-temporal-test`, `server_test.go` and
`crash_server_test.go`):

- A decision and its wake signal arrive while the run is continuing as new.
- `on_timeout` comes within 1.5 s of `expires_at` after a run continued as new.
- It also comes in time when a wake just before `expires_at` makes the run
  continue as new.
- The interpreter continues as new while its agent is open.
- The pin is off while a decision is made.
- The pollers of both queues show the worker's release.
- **Crashes** (ADR-012 CI-3): a worker dies in each activity, while the run waits,
  before a decision, and with a decision in its hands. Another one goes on. Each change is made once, a void
  action never, and only a model call that was cut off is made again. The worker
  is cut off from the server and never answers again. The server's timeouts for
  activities and workflow tasks are 5 s in these tests, not 20 to 130 s.
- The deadline of a run that continued as new halfway, next to the defect that
  SP-3 found: with a relative timer `on_timeout` comes too late.
- The largest step, 50 turns and 100 tool calls, stays within the sizes in
  [budgets.md](../budgets.md).

The command starts its own servers and removes them. It needs Docker. With
`NAVA_TEST_PG_URL` and `NAVA_TEST_TEMPORAL_ADDR` set it uses those instead. The
server is a `temporalio/auto-setup` of the version in `docs/pins.md`, with:

- a PostgreSQL of its own, because the tests recreate every database of theirs
- the namespace `nava` (`DEFAULT_NAMESPACE=nava`)
- the search attribute `NavaTenantId` of type `Keyword`
- the dynamic setting `limit.historyCount.suggestContinueAsNew: 40`, so that a
  run of the interpreter soon continues as new

The CI job `agent-temporal` runs them when the agent host, the interpreter, the
worker guard, the outbox, `go.mod` or `docs/pins.md` changed. The last one has the
server's version, so an upgrade of the server runs them too.
