---
type: adr-erratum
id: ADR-012-E2
title: "Erratum E2 to ADR-012: a retried message to an external agent looks before it sends; the doorbell reference travels in a header"
status: ACCEPTED
date: 2026-12-25
accepted: 2026-12-25 (Solution Architect verdict, TICK-1341, PR #1442)
issue: TICK-1341
rfc: "none (found by spike SP-6)"
supersedes: none
amends: "[[ADR-012-ai-in-workflows]] D4 and D5; RFC-030 D11, D12, D13, D14"
evidence: "SP-6 report (TICK-1341, docs/quality/a2a-spike.md); docs/adr/ADR-012/E2/spikes/continue-retry/report.md and revised-rule.md; docs/adr/ADR-012/E2/critique/ (both reviews)"
deciders: "Technical Architect (SP-6; round 1 CHANGES, F1 blocking; round 2 APPROVE with one text edit, included); Security & Multi-Tenancy Reviewer (round 1 APPROVE on condition of five edits, included); Technical Lead (rerun of SP-6); Solution Architect (author; verdict); CTO (no tie-break needed)"
---

# ADR-012 erratum E2: retries to an external agent, and how its doorbell names the run

**Status: ACCEPTED, 2026-12-25** by the Solution Architect, after the Technical Architect and Security approved and the comprehension check (see [Response](#response-round-1)).

**What changes:** when our message to a customer's AI agent may or may not have arrived, we first ask the agent's system what it has, and send again only if we can see that the message is missing. The agent's "I'm done" call names the job in a different place than we planned.
**Why:** a second copy of an answer can make the agent work twice, or be taken as the answer to its next question. And the planned place for the job's name doesn't exist in the standard these agents use.
**What you'll see when it's done:** nothing yet, because this part isn't built. Once it is, stopping our service in the middle of a conversation with an agent leaves exactly one proposed comment on the ticket (a person or our checks decide whether it is posted), or the AI step is shown as failed and nothing is applied. It never leaves two comments, or a missing one that nobody notices.

**Codes used below:**
- **A2A** = the open standard for talking to agents. A **task** is its unit of work. **`input-required`** = the agent is waiting for an answer. **`GetTask`** and **`ListTasks`** read tasks. **`contextId`** and **`messageId`** are ids we choose.
- **[ADR-012](ADR-012-ai-in-workflows.md)** = AI in workflows. **RFC D*n*** = its detailed decisions, in [RFC-030](ADR-012/rfc/RFC-030-ai-in-workflows.md). **`ext_start`**, **`ext_continue`**, **`ext_poll`** = our steps that open a task, answer a question and fetch the state.
- **Run** = one AI step of one workflow. **`run_key`** = its fixed name. **Run token** = the pass the agent uses for our tools. **Attempt** = one sending of work with one run token. **Staged action** = a change the agent proposed, not yet applied. **Input round** = 0 for the start, plus one for each question. **Landed** = the agent's system has our message. **`NextStep`** = our function that decides what a workflow does next. **Activity** = one such step's work, run and retried by our workflow engine, Temporal; **`HeartbeatTimeout`** and **`StartToClose`** are its time limits. **Loop host** = the program that will drive our AI steps, still being chosen. **`on_error`** = the path a workflow takes when an AI step fails, set by the tenant's admin. **`external_retry_conflict`** = the new failure reason for the cases below.
- **Doorbell** = the agent's call to us that something changed. We then fetch the result ourselves. **Endpoint** = the receiving address for one registered agent of one tenant, with its own credential. **`poll_due`** = the new time field on `agent_run` that says a poll is wanted. **Wake-up row** = the outbox row that makes our relay signal the waiting workflow. **`run_ref`** = the random reference that says which run it is about. **[ADR-011](ADR-011-inbound-caller-identity.md)** = how outside systems reach us, and **[ADR-011-A2](ADR-011-A2-doorbell-only-callers.md)** = its companion change.
- **SP-6** = the test of A2A. **CI-3**, **CI-12**, **CI-13** = ADR-012's tests for crashes, doorbells and run tokens. **S43** = the story that builds agents that answer later. **R8** = ADR-012's accepted risk that polled agents finish late. **Cluster mode** = the agent's system running on several servers. **I1–I9** = the platform's nine rules in [ADR-001](ADR-001-platform-blueprint.md).

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001's nine instead: I7 (retries have one effect) was not met by RFC D13 and is by E2-1 and E2-2. I1 and I2 are unchanged: `run_ref` never chooses the tenant.

## What was wrong

1. RFC D13 protects a retried *start* only. A retried *answer* runs the agent again with the same token, so it can stage an action twice. If the agent has asked its next question by then, the old answer is accepted as the answer to that one, and nobody ever sees the question (SP-6 test 07, and the Technical Lead's rerun).
2. A new token on every retry, SP-6's cheapest fix, is not enough on its own. If the first send did arrive, its token is now dead, the server refuses the second send, and the task ends `COMPLETED` with the action **lost** (follow-up test B2, B3).
3. RFC D12 puts `run_ref` in the doorbell's body. A2A fixes that body, so there is no place for it.
4. RFC D12 discards repeated doorbells by remote task id. In 19 of 20 runs the doorbell came before we knew that id.

## Decision

| # | Decision |
|---|---|
| **E2-1 · look, then send** (RFC D13) | Every message that hands over work (`ext_start`, `ext_continue`) opens an attempt with a **new run token**, because we store only the token's hash. The attempt row is committed **before** the send, and **opening an attempt revokes every earlier token of the run**. If this input round already has an attempt, the activity is a retry, and it **reads the remote task before it changes anything**. It uses only tasks whose `contextId` equals `run_key`; all others are ignored and never cancelled.<br/>• **The read fails, or the last attempt is less than 30 s old (proposed; measured by the database clock, in the query that reads the attempt):** the activity fails as retryable and sends nothing. In cluster mode, an accepted message can stay invisible for a moment (18 of 100 reads).<br/>• **Landed:** nothing is sent. An answer landed if the state is no longer `input-required`, the question's message id differs from the stored one, or the history holds one of this round's answer ids. E2-2 decides whether the result counts.<br/>• **Not landed, and the read shows history** (it holds our message from the round before; a cut-off history without it counts as none): one transaction opens a new attempt and voids the actions staged **in this input round**. Then it sends. Actions from earlier rounds stay.<br/>• **Not landed, and no history:** nothing is sent again, because "not landed" can't be shown. The run ends as in E2-2.<br/>• **Start:** a task found by `ListTasks(contextId = run_key)` that holds the current attempt's id is kept. One that holds an older attempt's id is cancelled. If no task is kept, a new attempt starts, which is safe because it opens its own task. Without history, a single task after a single attempt is kept; anything else ends as in E2-2.<br/>• **Retries run out** (the activity's normal limit): the run ends as in E2-2. |
| **E2-2 · which attempt landed** | Checked on every read of the task, polls included, and before any result or new question is used. The first rule that fits decides:<br/>1. **The history holds the answer id of a replaced attempt, from any round:** it doesn't count, because the agent worked with a dead token, or one answer was used twice. An attempt is **replaced** when a later attempt was opened **in the same input round** (a retry). The last attempt of each finished round is not replaced, even though the next round's attempt revoked its token.<br/>2. **One attempt in the round:** it counts.<br/>3. **Several attempts:** it counts only if the history holds the **current** attempt's id.<br/>We always ask for the full history (`historyLength` unset). Once a run has a replaced attempt, a history that no longer reaches back to the last of our messages we saw is no proof, and the result doesn't count.<br/>If it doesn't count, the run leaves through `on_error` with reason `external_retry_conflict`, and nothing is applied. We also ask the agent's system to cancel the task. If that fails, nothing depends on it: the run is closed and its tokens are dead. **No error code decides this.** Every failed send is retried, and the retry reads first, so servers may refuse in any way they like. |
| **E2-3 · ids** | `messageId = uuidv5(ns, run_key ‖ input_round ‖ attempt)`, for the start (round 0) and for answers. `ns` is a fixed uuid in our code. Attempts count from 1 over the whole run. We can compute every id a round has used, so a retry recognizes any earlier send and also which one it was. The ids never prevent a second execution. `agent_run_token` and `agent_action` carry `input_round`, and `agent_run` stores the current question's message id. An `input-required` without a status message has no question to answer, so it ends the run through `on_error`. The tables don't exist yet, so nothing is migrated. |
| **E2-4 · where `run_ref` travels** (RFC D12) | In A2A's `PushConfig.token`, which comes back as the header `A2A-Notification-Token`. There is one 128-bit random `run_ref` per start attempt, committed before the send. It is looked up under the tenant's row-level security and filtered by the endpoint. It is **not** the credential: the endpoint's own credential is still checked first. A wrong or changed `run_ref` can only cause an extra poll of another run on the same endpoint. |
| **E2-5 · repeated doorbells** (RFC D12) | Not discarded by a key, but merged. One statement sets `poll_due` **only if it is empty**, and only then a wake-up row is written, in the same transaction. `ext_poll` clears `poll_due` **before** it calls `GetTask`. **`NextStep` never waits past a set `poll_due`**: it polls again, at least 5 s after the last poll (proposed). So a doorbell during the call isn't lost, even if its wake-up is. A key of run and round would be used up by a late copy from the round before, and the real doorbell would be dropped. |
| **E2-6 · which states ring** | `input-required`, `auth-required` and the terminal states. The state in the doorbell is only a hint. `auth-required` ends the run through `on_error`, because we have no way to sign in for the agent. |
| **E2-7 · agents without a usable credential** | They stay poll-only (R8, up to 15 min late). Every agent on the stock Go SDK is in this group until ADR-011-A2 is accepted. S43 ships poll-only first and doesn't wait for it. |
| **E2-8 · what we keep of a task** | The agent's system sends our **run token back to us** in the task's history (measured by Security). So we read only the message ids from the history. The raw task is never stored, logged or put into workflow history. |
| **E2-9 · no overlapping sends** | `ext_start` and `ext_continue` set no `HeartbeatTimeout`, and the call runs under the activity's context, which ends at `StartToClose`. So Temporal starts no retry while an earlier call may still be sending, apart from clock skew. E2-2 catches what is left. |

**Starts only:** an agent without `ListTasks` keeps RFC D13's fallback. A retried start opens a new attempt and so a new task. The old task's token is dead and its result is never read. We cancel it if a doorbell or a late response shows its id.

```mermaid
flowchart TD
  A[ext_continue runs] --> B{Attempt row for this round?}
  B -- no --> N[New attempt and token, commit] --> S[Send answer]
  B -- yes, a retry --> G[GetTask]
  G -- read fails, or too early --> R[Retry later, send nothing]
  G -- landed --> Q{Which attempt?}
  G -- not landed, history shown --> V[New attempt, revoke tokens, void this round] --> S
  G -- not landed, no history --> E[Cancel, on_error]
  S -- accepted --> P[Poll]
  S -- any error --> R
  P --> Q
  Q -- the only or current one --> W[Counts]
  Q -- a replaced one, or no proof --> E
```

## Client library (TICK-1344)

The names below are from the client surface in SP-6's report.

`Snapshot` gains `QuestionID` and `MessageIDs` (ids only, from the history), and drops `UserTurns`: a retry adds a turn, so it can't count rounds. `FindByRunKey` drops tasks with another `contextId`. Which attempt an id belongs to is worked out in the run, not in the library. Errors stay typed for metrics, but none of them means "landed" or "refused" to the caller. The rest of SP-6's client surface stands.

## Tests

| Test | Must show |
|---|---|
| CI-3, answer landed, our worker stopped before it knew | No second send. One staged action |
| CI-3, answer never arrived | A new attempt. One staged action. The old token gets `401` |
| CI-3, the agent already asked question 2 | Answer 1 is not sent again |
| CI-3, first send arrives after the read, with the server in local **and** cluster mode | `external_retry_conflict`. Nothing applied, whatever error the resend got |
| CI-3, the same, and our worker stops before the resend | `external_retry_conflict` |
| CI-3, late first send, question 2 asked, resend accepted as its answer | `external_retry_conflict` |
| CI-3, an agent without history, answer not landed | No second send. `external_retry_conflict` |
| CI-3, a server that ignores the `contextId` filter | The other runs' tasks are not cancelled |
| CI-13, round 0's token in round 1 | `401` |
| A marker run token | In no table, log or workflow history, although the agent's system sends it back |
| CI-3, a normal two-round run with no retries | Both rounds count. No `external_retry_conflict` |
| CI-3, a replaced attempt's send arrives in a later round | `external_retry_conflict` |
| CI-3, actions staged in round 0, retry in round 1 | Round 0's actions stay |
| CI-3, start retried, task found | The task and its token are kept |
| CI-12, doorbell before the task id is stored | One poll, and the result is found |
| CI-12, doorbell during `GetTask`, its wake-up delivered while the activity runs, and once with the wake-up dropped | A second poll runs within seconds |
| CI-12, late copy from the round before | The real doorbell still wakes the run |
| CI-12, tenant A's credential with B's `run_ref` | Nothing changes for B |

## Residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **E2-R1** | When a send arrives late, or an agent returns no history, the step fails visibly instead of finishing. The agent may have done its work | Technical Lead | `external_retry_conflict` above 0.1 % of external runs |
| **E2-R2** | Measured on a2a-go only, local and in-memory cluster mode. An agent whose task shows a wrong state or history can defeat the check. An agent slower than 30 s to show a message causes a visible failure (E2-R1) | Solution Architect | The first agent on another SDK |

In [accepted-risks.md](../security/accepted-risks.md): AR-TICK-1341-01 and AR-TICK-1341-02.

## Rejected options

| Option | Why |
|---|---|
| A new attempt on every retry, without looking | Loses the action when the first send landed (measured) |
| Look first, but keep the old token when sending again | A late first send would then stage the action twice |
| Recognize the same action by its content | Two runs of a model word a comment differently, and two equal actions can be intended |
| Rely on `messageId` | The agent runs again anyway (measured) |
| The same answer id for every attempt | It can't show which attempt landed, so a run with a dead token would be applied as complete (Technical Architect, F1) |
| Decide by the server's error code | a2a-go gives different errors in local and cluster mode (measured by the Technical Architect) |
| Mark the run as failed when a revoked token is used (Security's suggestion) | An agent may use an old token by mistake after a normal question. E2-2 covers the case it was meant for |
| Put `run_ref` in the callback address | Addresses end up in logs, and ADR-011 fixes the route |

## Response, round 1

| Finding | Answer |
|---|---|
| **F1** (blocking), lost action applied as complete; Security's worker-stop case | **Accepted.** The answer id holds the attempt again, E2-2 checks which attempt landed on every read, and no error code decides. Tested in both server modes: [revised-rule.md](ADR-012/E2/spikes/continue-retry/revised-rule.md) |
| **F2**, no history and no question message | **Accepted, stricter.** Without history nothing is sent again. A question without a message ends the run |
| **F3**, a late send from an old worker | **Accepted** as E2-9 |
| **F4**, doorbell during a poll | **Accepted, other fix.** Today's interpreter keeps such a signal for the next wait (`internal/workflow/interp/workflow.go`, `waitSignal`). But the loop host isn't chosen yet, so `NextStep` reads `poll_due` instead of relying on it |
| Security edits 1, 4, 5 | **Accepted** in E2-8 and E2-1. Edits 2 and 3 are in ADR-011-A2 |
| Round 2, R1: "replaced" was not defined, so every normal second round would fail | **Accepted**, with the Technical Architect's text in E2-2. Tested as cases 9 and 10 |
| Round 2, N1 (database clock) and N2 (shortened history) | **Accepted** in E2-1 and E2-2 |

## Competitive Gate (ADR-008)

**Result:** N/A. It corrects a design that isn't built, and moves no product axis.
