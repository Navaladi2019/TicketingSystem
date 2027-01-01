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

## Versions

A run finishes on the versions it started on. They are in the task queue's name
(`nava-agent-gadk1.0.0-adk2.8.0`) and in `agent_run.loop_pin`.
