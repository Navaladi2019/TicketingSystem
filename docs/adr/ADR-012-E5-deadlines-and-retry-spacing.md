---
type: adr-erratum
id: ADR-012-E5
title: "Erratum E5 to ADR-012: waits end at a fixed moment, retries to an external agent are 30 s apart, and a failed poll doesn't end a run"
status: PROPOSED
date: 2026-12-26
issue: TICK-1340
rfc: "none (found by spike SP-3)"
supersedes: none
amends: "[[ADR-012-ai-in-workflows]] D1, D3 and D4; RFC-030 D5, D6, D7, D11; [[ADR-012-E2-a2a-retries-and-doorbell-reference]] E2-1"
evidence: "SP-3 report (TICK-1340, F4, F6, F7, F8); docs/adr/ADR-012/E5/spikes/retry-interval/report.md"
deciders: "Solution Architect (author); Technical Architect (SP-3; review pending)"
---

# ADR-012 erratum E5: fixed end times and spaced retries

**Status: PROPOSED, 2026-12-26.** Waits for the Technical Architect's review.

**What changes:** when an AI step waits for a person or for a customer's agent, we store the moment the wait ends, not how long is left. When a message to a customer's agent fails, we try again after 30 seconds, not after one. And if we can't reach that agent for a while, we keep asking until the deadline.
**Why:** a test showed that a wait could start over and end late, and that all our retries could be used up in about 3 seconds, before we are allowed to check whether the first message arrived.
**What you'll see when it's done:** nothing yet, because this part isn't built. Once it is, an approval that should expire at 15:00 expires at 15:00, even if our service restarted in between. A short network fault while we call a customer's agent no longer fails the step.

**Codes used below:**
- **[ADR-012](ADR-012-ai-in-workflows.md)** = AI in workflows. **RFC D*n*** = its detailed decisions, in [RFC-030](ADR-012/rfc/RFC-030-ai-in-workflows.md). **[E2](ADR-012-E2-a2a-retries-and-doorbell-reference.md)** = its rule for repeated messages: look at the agent's system first, and not before the last attempt is 30 s old.
- **SP-3** = the test this comes from; **F*n*** = its findings. **P13-10**, **P13-16**, **S40**, **S41**, **S43** = the tasks and stories that build this.
- **Activity** = one step's work, run and retried by Temporal, our workflow engine. **`StartToClose`** = its time limit. **History** = Temporal's permanent record of a workflow. **Continue-as-new** = Temporal's way to restart a long workflow with a short history. **`workflow.Now`** = the time Temporal recorded for the current piece of workflow work; it is the same when the history is replayed.
- **`NextStep`** = our activity that reads the database and tells the workflow what to do next, as a **Directive**. **Guard** = our check of what may enter a history. **`agent_wait`** = the Directive that makes an AI step wait. **`wait_signal`** = the existing one for ordinary steps. **`nava.agent`** = the workflow that runs our own agent.
- **`ext_start`**, **`ext_continue`**, **`ext_poll`** = our activities that give work to an external agent, answer its question and fetch its state. **`deadline_at`**, **`next_poll_at`**, **`poll_due`** = fields on `agent_run`: when the run must end, when to ask next, and that the agent called us. **`ai_suggestion`** = the table of changes that wait for a person. **`on_timeout`**, **`on_error`** = the paths a workflow then takes.
- **Release N** teaches our workers the AI steps. **Release N+1** lets tenants publish them. **`nava-tq`** = the queue those workers read. **I1–I9** = the rules in [ADR-001](ADR-001-platform-blueprint.md).

## What was wrong

1. **RFC D11 turns the deadline into a number of seconds inside `NextStep`.** The countdown starts only when a worker reads it. With a 6 s outage in between, the wait ended 6.6 s late (baseline 1.5 to 2 s). For approvals, the design had no stored end time at all: SP-0's sample started its timer again after each continue-as-new and ended 5.3 s late on an 8 s timeout (F4, F6).
2. **RFC D6 and E2-1 don't fit together.** D6 allows 3 attempts and names no interval, so Temporal's default applies: 1 s, then 2 s. E2-1 refuses to look before 30 s have passed. A fast failure therefore uses all 3 attempts in about 3 s (F8).
3. **Nothing said what a failed `ext_poll` does.** With 3 attempts in about 3 s, a short outage of the agent's system could end a run that may last 30 days.
4. **RFC D7 relies on deploy order alone.** A worker older than release N that gets an AI step fails the run (F7).

## Decision

| # | Decision |
|---|---|
| **E5-1 · a wait ends at a stored moment** (RFC D5, D11) | `agent_wait` carries `due_at`, a point in time in Unix milliseconds, and `wait_seconds = 0`. The workflow sets its timer to `due_at − workflow.Now(ctx)`, kept between 1 s and 30 days. This replaces "`now` comes from `NextStep`, never from workflow code".<br/>• **External agent:** `due_at` is the earlier of `next_poll_at` and `deadline_at`. If `poll_due` is set, it is 5 s after the last poll at the latest (E2-5).<br/>• **Approval:** `due_at` is the new column `ai_suggestion.expires_at`. It is written once, as database time plus `approval_timeout`, in the insert-or-get that creates the suggestion. A step without `approval_timeout` gets 30 days. `nava.agent` uses the same column for its own timer.<br/>• **The timer only wakes. The database decides**, by its own clock. Accepting needs `status = 'pending'` and `expires_at > now()`. Expiring needs `pending` and `expires_at <= now()`. Both are one conditional update of the same row, so exactly one wins. A timer that fires early finds nothing due and waits again.<br/>• **`due_at` ships in release N, with `agent_wait`.** The guard requires it for that kind and refuses it for every other. Added later, it would need a two-release rollout of its own. `timer` and `wait_signal` don't change. |
| **E5-2 · retries are 30 s apart** (RFC D6, E2-1) | `ext_start` and `ext_continue` run with `InitialInterval` 30 s, `BackoffCoefficient` 1 and 3 attempts. The attempt row is written before the send, so a retry always comes at least 30 s after it, also when the worker died. E2-1's "too early" check stays as a safeguard. If it ever fires, it sets `NextRetryDelay` to the time that is left. No `ScheduleToClose` limit is set below 3 × `StartToClose` + 60 s. Model calls keep D6 as it is. |
| **E5-3 · a failed poll is not a failed run** (RFC D11) | If `ext_poll` can't read the task (no connection, timeout, 5xx), the activity succeeds, sets `next_poll_at` to 1 min from now and restarts the backoff from there. The run goes on until `deadline_at`, then takes the deadline path. 4xx errors stay as in D6. |
| **E5-4 · a check before publishing opens** (RFC D7) | The switch that lets tenants publish AI steps first checks that no worker older than release N reads `nava-tq`. Workers put their release into their Temporal identity, and the check reads it from the queue's list of pollers. If a poller has no release or an older one, the switch stays off. Once an AI step has been published, going back below release N is not allowed; we fix forward. |

```mermaid
sequenceDiagram
  participant W as Workflow
  participant DB as Database
  participant P as Manager
  W->>DB: create suggestion, expires_at is 15.00
  DB-->>W: due_at 15.00
  Note over W: restarts at 14.00, reads due_at again
  Note over W: timer is due_at minus workflow.Now
  alt manager is in time
    P->>DB: accept, still pending and before 15.00
    DB-->>W: wake-up, decision is accepted
  else nobody decides
    W->>DB: 15.00, expire if still pending
    DB-->>W: timed out, take on_timeout
  end
```

**What E5-2 costs.** Every failed call to an external agent waits 30 s, also when it failed before anything was sent. At the longest call limit (120 s), three failed attempts take at most 7 min instead of about 6.

## Why 30 s intervals and not `NextRetryDelay` alone

SP-3 proposed that only the "too early" answer sets `NextRetryDelay`. That works, but the "too early" answer itself uses one of the 3 attempts. Measured with the window scaled from 30 s to 6 s ([report](ADR-012/E5/spikes/retry-interval/report.md)):

| Case | Default backoff | `NextRetryDelay` only | 30 s interval (chosen) |
|---|---|---|---|
| Reply lost | failed | succeeded | succeeded |
| Worker died during the call | failed | succeeded | succeeded |
| Reply lost, then one failed read | not run | **failed** | succeeded |

Every case sent the message once.

## Tests

| Test | Where | What it catches |
|---|---|---|
| Continue-as-new halfway through an approval wait: `on_timeout` within 1.5 s of `expires_at` | P13-16 | A timer that starts again |
| The step that creates the suggestion is repeated: `expires_at` keeps its first value | P13-16 | A retry that extends the approval |
| Accept and expire at the same moment: exactly one wins. Accept after `expires_at` but before the timer: refused, nothing applied | P13-16, S40 | An expired approval that still acts |
| The guard refuses `agent_wait` without `due_at`, and `due_at` on any other kind | P13-16 | A wait with no end; a change to existing kinds |
| Existing interpreter histories still replay | P13-16 | A change to `wait_signal` or `timer` |
| Worker down for 6 s during an async wait: the deadline is at most 2 s late | S43 | A countdown that starts late |
| Lost reply, then one failed read, then success: one send, step succeeds | S41 | Attempts used up inside the window |
| The agent's system is down for 10 min, then answers: the run finishes | S43 | An outage that ends the run |
| One poller with an older release, or with none: the switch stays off | S40 | Publishing before the rollout is complete |

No API operation is added. S40's operation for accepting a suggestion gets one more reason to refuse: expired, answered like a suggestion that is already decided.
Migration: none. The table `ai_suggestion` doesn't exist yet, so P13-10 creates `expires_at timestamptz NOT NULL`.

## Residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **E5-R1** | While our workers are down, nothing fires. An overdue wait ends when they are back | Technical Lead | An approval more than 15 min late |
| **E5-R2** | The queue's list shows only workers that asked for work recently. An old worker that is stopped during the check and started later is missed. The run then fails with nothing applied (measured in SP-3) | Technical Lead | Any `nava.WorkflowRejected` on an AI step |

## Rejected options

| Option | Why |
|---|---|
| Carry the time left across continue-as-new | Still counts from when a worker reads it, so an outage is added |
| Let the timer decide that an approval has expired | A person's decision and the timer could then both count |
| More attempts with the default backoff | 5 attempts still end after about 15 s, inside the window |
| Shorten the 30 s window | E2 set it because an accepted message can stay invisible for a moment. The window isn't the fault |
| Let old workers wait on an unknown Directive | Code already deployed can't be changed, and a run that waits forever is worse than one that visibly fails |

## Invariants

The project description lists none, so I checked ADR-001's I1–I9. **I7** (a retry has one effect) is kept: E5-2 changes when we retry, not what a retry may do. Tenant rules (I1, I2) are untouched: every read and write runs under the tenant's row-level security as before.

## Competitive Gate (ADR-008)

**Result:** N/A. It corrects a design that isn't built.
