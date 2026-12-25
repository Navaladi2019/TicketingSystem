---
type: adr-erratum
id: ADR-012-E2
title: "Erratum E2 to ADR-012: a retried message to an external agent looks before it sends; the doorbell reference travels in a header"
status: PROPOSED
date: 2026-12-25
issue: TICK-1341
rfc: "none (found by spike SP-6)"
supersedes: none
amends: "[[ADR-012-ai-in-workflows]] D4 and D5; RFC-030 D11, D12, D13, D14"
evidence: "SP-6 report (TICK-1341, docs/quality/a2a-spike.md); docs/adr/ADR-012/E2/spikes/continue-retry/report.md"
deciders: "Technical Architect (SP-6, found the gaps); Technical Lead (rerun; the answer's stable messageId); Solution Architect (author). Pending: Technical Architect critique, Security & Multi-Tenancy Reviewer"
---

# ADR-012 erratum E2: retries to an external agent, and how its doorbell names the run

**Status: PROPOSED, 2026-12-25.**

**What changes:** when our message to a customer's AI agent may or may not have arrived, we first ask the agent's system what it has, and send again only if the message is missing. The agent's "I'm done" call names the job in a different place than we planned.
**Why:** a second copy of an answer can make the agent work twice, or be taken as the answer to its next question. And the planned place for the job's name doesn't exist in the standard these agents use.
**What you'll see when it's done:** nothing yet, because this part isn't built. Once it is, stopping our service in the middle of a conversation with an agent leaves one proposed comment on the ticket, not two and not none.

**Codes used below:**
- **A2A** = the open standard for talking to agents. A **task** is its unit of work. **`input-required`** = the agent is waiting for an answer. **`GetTask`** and **`ListTasks`** read tasks. **`contextId`** and **`messageId`** are ids we choose.
- **[ADR-012](ADR-012-ai-in-workflows.md)** = AI in workflows. **RFC D*n*** = its detailed decisions, in [RFC-030](ADR-012/rfc/RFC-030-ai-in-workflows.md). **`ext_start`**, **`ext_continue`**, **`ext_poll`** = our steps that open a task, answer a question and fetch the state.
- **Run** = one AI step of one workflow. **`run_key`** = its fixed name. **Run token** = the pass the agent uses for our tools. **Attempt** = one sending of work with one run token. **Staged action** = a change the agent proposed, not yet applied. **Input round** = 0 for the start, plus one for each question.
- **Doorbell** = the agent's call to us that something changed. We then fetch the result ourselves. **`run_ref`** = the random reference that says which run it is about. **[ADR-011](ADR-011-inbound-caller-identity.md)** = how outside systems reach us, and **[ADR-011-A2](ADR-011-A2-doorbell-only-callers.md)** = its companion change.
- **SP-6** = the test of A2A. **CI-3**, **CI-12** = ADR-012's tests for crashes and doorbells. **I1–I9** = the platform's nine rules in [ADR-001](ADR-001-platform-blueprint.md).

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001: I7 (retries have one effect) was not met by RFC D13 and is by E2-1 and E2-2. I1 and I2 are unchanged: `run_ref` never chooses the tenant.

## What was wrong

1. RFC D13 protects a retried *start* only. A retried *answer* runs the agent again with the same token, so it can stage an action twice. If the agent has asked its next question by then, the old answer is accepted as the answer to that one, and nobody ever sees the question (SP-6 test 07, and the Technical Lead's rerun).
2. A new token on every retry, SP-6's cheapest fix, is not enough alone. If the first send did arrive, its token is now dead, the server refuses the second send, and the task ends `COMPLETED` with the action **lost** (follow-up test B2, B3).
3. RFC D12 puts `run_ref` in the doorbell's body. A2A fixes that body, so there is no place for it.
4. RFC D12 discards repeated doorbells by remote task id. In 19 of 20 runs the doorbell came before we knew that id.

## Decision

| # | Decision |
|---|---|
| **E2-1 · look, then send** (RFC D13) | Every message that hands over work (`ext_start`, `ext_continue`) opens an attempt with a **new run token**, because we store only the token's hash and can't send the old one again. The attempt row is committed **before** the send. If a row for this input round already exists, this is a retry, and it **reads the remote task before it changes anything**:<br/>• **Start:** `ListTasks(contextId = run_key)`. A task whose history holds the attempt's `messageId` is ours: keep it, its attempt and its token. Cancel any other task found.<br/>• **Answer:** `GetTask`. The answer **landed** if the state is no longer `input-required`, or the question's message id differs from the one stored for this round, or the history holds this round's `messageId`. Any one of the three is enough, so an agent that returns no history still works. Then nothing is sent, and the token and staged actions stay.<br/>• **Not landed:** one transaction opens a new attempt, revokes the old token and voids the actions staged **in this input round**. Then it sends. Actions from earlier rounds stay, because the agent won't repeat them.<br/>• **The read fails:** the activity fails as retryable. It never sends blind. |
| **E2-2 · refused after a new attempt** | If the first send arrives between the read and the resend, the server refuses the resend (`ErrUnsupportedOperation`: already running, or finished). The first execution's token is then dead, so its result may lack actions. The run is cancelled and leaves through `on_error`, with reason `external_retry_conflict`. It is never applied as if complete. |
| **E2-3 · ids** | **Start:** `messageId = uuidv5(ns, run_key ‖ attempt ‖ 0)`, so that two tasks from two attempts can be told apart. **Answer:** `uuidv5(ns, run_key ‖ input_round)`, without the attempt, so that a retry recognizes any earlier send of the same answer. The id serves to recognize our message in the history, never to prevent a second execution. `agent_run_token` and `agent_action` carry `input_round`, and `agent_run` stores the current question's message id. The tables don't exist yet, so nothing is migrated. |
| **E2-4 · where `run_ref` travels** (RFC D12) | In A2A's `PushConfig.token`, which comes back as the header `A2A-Notification-Token`. There is one 128-bit random `run_ref` per start attempt, committed before the send. It is looked up under the tenant's row-level security and filtered by the endpoint. It is **not** the credential: the endpoint's own credential is still checked first. A wrong or changed `run_ref` can only cause an extra poll of another run on the same endpoint. |
| **E2-5 · repeated doorbells** (RFC D12) | Not discarded by a key, but merged. A doorbell sets `poll_due` and writes a wake-up row **only if `poll_due` is empty**. `ext_poll` clears `poll_due` **before** it calls `GetTask`, so a doorbell during the call isn't lost. Doorbell polls of one run are at least 5 s apart (proposed). A key of run and round would be used up by a late copy from the round before, and the real doorbell would be dropped. |
| **E2-6 · which states ring** | `input-required`, `auth-required` and the terminal states. The state in the doorbell is only a hint. `auth-required` ends the run through `on_error`, because we have no way to sign in for the agent. |
| **E2-7 · agents without a usable credential** | They stay poll-only (R8, up to 15 min late). Every agent on the stock Go SDK is in this group until ADR-011-A2 is accepted. S43 ships poll-only first and doesn't wait for it. |

An agent without `ListTasks` keeps RFC D13's fallback: a new attempt, and the orphan task is cancelled once its id is known.

```mermaid
flowchart TD
  A[ext_continue runs] --> B{Attempt row for this round?}
  B -- no --> N[New attempt and token, commit] --> S[Send answer]
  B -- yes, a retry --> G[GetTask]
  G -- read fails --> R[Retry later, send nothing]
  G -- landed --> W[Keep token, wait]
  G -- not landed --> V[New attempt, revoke token, void this round] --> S
  S -- accepted --> W
  S -- refused --> E[Cancel, on_error]
```

## Client library (TICK-1344)

`Snapshot` gains `QuestionID` and `MessageIDs` (our messages in the history), and drops `UserTurns`: a retry adds a turn, so it can't count rounds. `ErrUnsupportedOperation` becomes the typed error `ErrNotAccepted`. The rest of SP-6's client surface stands.

## Tests

| Test | Must show |
|---|---|
| CI-3, answer landed, our worker stopped before it knew | No second send. One staged action |
| CI-3, answer never arrived | A new attempt. One staged action. The old token gets `401` |
| CI-3, the agent already asked question 2 | Answer 1 is not sent again |
| CI-3, first send arrives after the read | `external_retry_conflict`. Nothing applied |
| CI-3, actions staged in round 0, retry in round 1 | Round 0's actions stay |
| CI-3, start retried, task found | The task and its token are kept |
| CI-12, doorbell before the task id is stored | One poll, and the result is found |
| CI-12, doorbell during `GetTask` | A second poll runs |
| CI-12, late copy from the round before | The real doorbell still wakes the run |
| CI-12, tenant A's credential with B's `run_ref` | Nothing changes for B |

## Residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **E2-R1** | A send that arrives late makes the step fail visibly instead of finishing (E2-2). If the agent has also asked its next question in that moment, the resend is taken as the answer to it | Technical Lead | `external_retry_conflict` above 0.1 % of external runs |
| **E2-R2** | Look-then-send is measured on a2a-go only. An agent that omits the question's id or the history can look "not landed", and then E2-2 or the dead token applies: work may be lost, never doubled | Solution Architect | The first agent on another SDK |

Both become rows in `docs/security/accepted-risks.md` on acceptance.

## Rejected options

| Option | Why |
|---|---|
| A new attempt on every retry, without looking | Loses the action when the first send landed (measured) |
| Look first, but keep the old token when sending again | A late first send would then stage the action twice |
| Recognize the same action by its content | Two runs of a model word a comment differently, and two equal actions can be intended |
| Rely on `messageId` | The agent runs again anyway (measured) |
| Put `run_ref` in the callback address | Addresses end up in logs, and ADR-011 fixes the route |

## Competitive Gate (ADR-008)

**Result:** N/A. It corrects a design that isn't built, and moves no product axis.
