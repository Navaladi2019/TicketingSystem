---
type: adr-erratum
id: ADR-012-E4
title: "Erratum E4 to ADR-012: which agent messages may stay plain, how an agent run is addressed, and what we do when ADK can't be updated"
status: ACCEPTED
date: 2026-12-26
accepted: 2026-12-26 (Solution Architect verdict, TICK-1339, PR #1464)
issue: TICK-1339
rfc: "none (found by spike SP-0)"
supersedes: none
amends: "[[ADR-012-ai-in-workflows]] D1a and R7; RFC-030 D3-ADK (1) and (2), D37 (1) and (5), R7"
evidence: "docs/quality/ai-loop-host-spike.md (SP-0: F1, F3, F6, F8); docs/adr/ADR-012/E4/spikes/plain-shapes/report.md"
deciders: "Solution Architect (author); Technical Architect (round 1 CHANGES, two text fixes, included; round 2 APPROVE); Security & Multi-Tenancy Reviewer (round 1 CHANGES, two text fixes, included as written)"
---

# ADR-012 erratum E4: plain ids, one address per agent run, and the ADK ceiling

**Status: ACCEPTED, 2026-12-26** by the Solution Architect, after the Technical Architect approved, Security's two fixes were taken as written, and the comprehension check.

> **Completed by [ADR-024-E1](ADR-024-E1-stop-ends-agent-run.md) (ACCEPTED 2026-12-26):** a stop ends `agent_run` too; whatever closes a `nava.agent` row ends its `agent_run` row in the same transaction; an agent that wakes after its run has ended, with its text deleted, ends without an alert.

> **Corrected by [ADR-012-E6](ADR-012-E6-one-key-per-agent-run.md) (ACCEPTED 2026-12-26):** in E4-2, the reference is `{tenant, mac}` instead of `{tenant, sha256}`. Besides the three bodies of E4-1, two errors go in plain, each with one fixed text: `nava.RunClosed` and `nava.Opaque`. It also settles Security's finding 3.

**What changes:** three details of how our own AI agent will run. We name the only three messages that may be stored as they are, because they hold ids and no ticket text. Each agent run gets an address that our message sender can reach. And we write down what we do if the agent software we chose has a security flaw that we can't update away.
**Why:** a test built the agent and showed that the plan, as written, would have blocked it. The agent could not have started, and a manager's approval would never have reached it.
**What you'll see when it's done:** nothing yet, because the agent isn't built. Once it is, an approved action happens once and the agent carries on. Ticket text never appears in the workflow engine's records.

**Codes used below:**
- **Run token** = the short-lived key that a customer's own agent uses to call us. **`ai_suggestion`** = the table of changes an agent proposed and a person decides. **Header tenant** = the customer id that travels, verified, with each workflow message.
- **[ADR-012](ADR-012-ai-in-workflows.md)** = AI in workflows. **RFC D*n*** = its detailed decisions, in [RFC-030](ADR-012/rfc/RFC-030-ai-in-workflows.md). **D1a** and **RFC D3-ADK** = what runs the agent's loop. **RFC D37** = the converter. **R7** = the risk about updating ADK.
- **SP-0** = [the test](../quality/ai-loop-host-spike.md) that chose the agent software; **F1** to **F8** are its findings. **ADK** = Google's Agent Development Kit, that software. **`googleadk`** = Temporal's add-on that connects ADK to **Temporal**, our workflow engine. **Pin** = one fixed pair of versions of the two. **Fallback** = our own loop ("the D3 loop", `loophost` in the test's code), which passed the same tests. **`govulncheck`** = the scan that fails our build when our code can reach a known flaw.
- **History** = Temporal's permanent record of a workflow. **Interpreter** = the workflow that runs a tenant's workflow definition. **`nava.agent`** = the child workflow it starts for one agent step. **Converter** = our code that turns values into what the history stores. For `nava.agent` it writes the value to the table `agent_payload` and leaves a **reference** in the history. **Guard** = our check, inside the worker, of everything that goes into a history.
- **`agent_run`** = the table with one row per agent run. **`workflow_ref`** = the table of running workflows that can be signalled. **`outbox`** = the table of messages waiting to be sent. **Relay** = the service that sends them to Temporal. **`run_key`** = the fixed name of an agent run, made from its parent and step. **`target_key`** = the address on such a message. **`outbox.Delivery`** = the body the relay sends. **Parent** = the interpreter run that started the agent.
- **`on_error`** = the path a workflow takes when a step fails. **Continue-as-new** = Temporal's way to restart a long workflow with a short history. **[ADR-024](ADR-024-workflow-builder-and-run-view.md)** = the run view; its hourly check looks for workflows that ended without telling us.
- **I1–I9** = the platform's nine rules in [ADR-001](ADR-001-platform-blueprint.md). **P13-15** and **P13-16** = the tasks that build the converter and the agent loop.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001's nine instead. I1 and I2 (tenants walled off; tenant only from a verified source): unchanged. The tenant still comes from the verified header, and no id in a plain body chooses it. I7 (retries have one effect): kept, see E4-3.

## What was wrong

1. **RFC D37 (5) refuses every plain payload in `nava.agent`.** But the agent's start input, its signals and its result are plain, because they are written or read outside `nava.agent`. The agent could not start.
2. **SP-0's sample rule doesn't fit either.** It keeps a payload plain if every value in it is a UUID. That refuses `outbox.Delivery`, which also has two small numbers and a nested object, so an approval would never wake the agent. SP-0 didn't show this because the sample didn't signal through the relay. The rule also accepts key names a model chose, such as `customer_smith_is_bankrupt`, so text could reach the history ([check](ADR-012/E4/spikes/plain-shapes/report.md)).
3. **RFC D3-ADK (1) returns a run id "plus an outcome enum".** The guard refuses the outcome, because it isn't a UUID (F3).
4. **RFC D3-ADK (1) sets `target_key = nava.agent:<parent ref>:<step>`.** The relay sends only to `<kind>:<uuid>`, so it would refuse every approval (F8).
5. **R7 didn't say that ADK has a ceiling.** `googleadk v1.0.0` doesn't build with an ADK newer than v2.8.0 (F1).

## Decision

| # | Decision |
|---|---|
| **E4-1 · three plain bodies** (RFC D37 (1), (5); D3-ADK (2)) | Inside `nava.agent`, a payload is plain only if it is empty (no value, or `null`) or is one of three fixed Go types:<br/>• **start input:** exactly `{run_id}`<br/>• **signal:** `outbox.Delivery`, whose inner payload is empty (`{}`), because a signal only wakes the agent. Its signal name gets that rule in `kindPayloadKeys`, the list of allowed keys that the relay already checks before it sends<br/>• **result:** exactly `{run_id}`<br/>**The Go type decides, not the look of the JSON**, when the converter writes and when it reads. Reading is strict: an unknown field is refused (`DisallowUnknownFields`; the default decoder drops it silently). A read into a target without a type (`any`, `json.RawMessage`) never accepts a plain body. Every other value goes to `agent_payload`, even if it holds only UUIDs. That includes tool arguments and activity results. On a continue-as-new, `{run_id}` stays plain as the first argument, and the saved conversation goes to `agent_payload` as a second one. A plain body of any other type still fails closed, with the metric and the alert of D37 (5). |
| **E4-2 · what the guard accepts** (D3-ADK (2)) | For `nava.agent` and its activities: the three bodies above, or a reference in its own form, `{tenant, sha256}` under the converter's own encoding name. That form is accepted **only** there. In every other workflow the guard's rule doesn't change: ids only, with fixed exceptions by Go type. So the parent's history may hold `{run_id}`, and a reference is refused there. SP-0's trick of writing the hash as two UUIDs is not used.<br/>**An arriving signal has no Go type yet, so there the name decides.** The guard accepts a plain body only on a signal name registered for `nava.agent`: one fixed list in our code, which P13-16 fills with the wake-up signal's name. The converter then reads it strictly as `outbox.Delivery`. On any other signal name, a plain body is refused. |
| **E4-3 · one address** (D3-ADK (1)) | `target_key = nava.agent:<agent_run.id>`, and the workflow id is `t:<tenant>:nava.agent:<agent_run.id>`. The relay's check stays as it is.<br/>• Before the parent starts the child, one activity inserts-or-gets the `agent_run` row (`run_key` already names the parent and the step) and its `workflow_ref` row, with `outbox_id = agent_run.id` and `kind = nava.agent`, in one transaction. A retry gets the same id, so it can't start a second agent. The activity first reads the parent's row `FOR SHARE` and refuses if the parent isn't open ([ADR-024](ADR-024-workflow-builder-and-run-view.md) D11).<br/>• The row starts as `agent_run.status = 'starting'`, a new value. The child's first activity sets `running`.<br/>• **If the start fails**, the parent sets `failed`, closes the `workflow_ref` row and takes `on_error`. "Already started" is not a failure: the parent takes the outcome from `agent_run` once the run has ended. How it waits for a child that an earlier parent run started is settled by a test in P13-16. The child's id may not be used twice (`WorkflowIDReusePolicy` rejects duplicates).<br/>• **If the parent ends before the start**, nobody is left to do that. ADR-024's hourly check of dead runs then finds the child's open `workflow_ref` row. If Temporal doesn't know the child, the check leaves the row alone while the parent is still open, because the start may yet come. Where that check closes a `nava.agent` row, it also ends the `agent_run` row in the same transaction: `cancelled` if the run was stopped, otherwise `failed`, with an alert.<br/>• **Who is signalled:** the sender never takes the run id from the request. It reads it from the `ai_suggestion` row it is deciding, or from the verified run token, in the caller's tenant transaction and after the permission check. It then finds the open `workflow_ref` row by that id in the same transaction. If there is none, nothing is written. It never looks for "the newest agent on this ticket", because two agent steps can run on one ticket at once.<br/>• The child refuses to start if `run_id` differs from the id in its own workflow id, or if the header tenant differs from the tenant there. |
| **E4-4 · the result is an id** (D3-ADK (1)) | The child returns `{run_id}` only. The parent reads the outcome from `agent_run` in an activity. |
| **E4-5 · SP-0's result** (D1a) | **ADK hosts the loop.** The fallback stays as the way out. |
| **E4-6 · the ceiling** (R7) | R7 gains this text: "The integration caps ADK: `googleadk v1.0.0` builds only with `adk/v2` ≤ v2.8.0. If a security advisory hits an ADK package we import and no compatible integration release exists within the advisory's fix window, we switch to the D3 loop (`loophost` from SP-0)."<br/>• **Trigger:** any `govulncheck` finding in `google.golang.org/adk/v2`. A `googleadk` release that contains temporalio/ai-integrations#745 lifts the ceiling, and moving to it is a normal pin change.<br/>• **Fix window:** 14 days from the first failed scan. By then, new runs use either a fixed pin or the fallback; the Technical Lead decides which, and it ships as a normal release. A longer one needs Security's written agreement.<br/>• **Until it is fixed:** the operator stops that pin's worker at once, unless Security has written on the issue that neither ticket text nor a model's answer can reach the flaw. Each pin's worker has its own off switch, which leaves the interpreter and all other workers running. Its runs then wait and apply nothing. New agent steps wait too. A run still waiting after 30 days is failed, as in D1a.<br/>• **On the switch:** new runs use the fallback. Open runs finish on the old pin, as in any pin change, or the operator fails them visibly if that worker was stopped. |

```mermaid
sequenceDiagram
  participant P as Parent (interpreter)
  participant DB as Database
  participant A as nava.agent
  participant R as Relay
  P->>DB: insert-or-get agent_run and workflow_ref
  DB-->>P: run_id
  P->>A: start, plain run_id
  A->>DB: prompts and answers go to agent_payload
  Note over DB: a manager approves, one outbox row
  R->>A: signal, plain outbox.Delivery
  A->>DB: read the decision
  A-->>P: result, plain run_id
  P->>DB: read the outcome
```

## Tests

| Test | Where | What it catches |
|---|---|---|
| A signal sent by the **real relay** (`outbox.Delivery`) wakes a waiting `nava.agent`, and the approved action is applied once | P13-16 | A body or an address the agent can't receive |
| A tool call with `{"customer_smith_is_bankrupt": "<uuid>"}` leaves no such text in the history | P13-15 | Text in key names |
| Refused with the alert: a plain body of another type, `{"run_id": …, "x": 1}`, a plain body read into `any`, a plain signal under an unregistered name, and a signal whose inner payload isn't empty | P13-15 | Plain text let through |
| A `{tenant, sha256}` reference in an interpreter history is refused by the guard | P13-15 | A reference outside the agent |
| The activity that creates the run is repeated: one `agent_run`, one `workflow_ref`, one child | P13-16 | A second agent after a crash |
| The child's start is refused: `agent_run` is `failed`, `on_error` is taken, and nothing waits forever | P13-16 | A run that never started |
| The parent is ended between creating the run and starting the child: the hourly check closes both rows | P13-16 | A run shown as starting forever |
| A person of tenant A decides on tenant B's suggestion: the same answer as for a missing one, and no `outbox` row. The same for a person of the tenant who can't see the ticket | P13-16 | A run woken by someone without the right |
| A child whose `run_id` or header tenant doesn't match its workflow id fails before it reads anything | P13-16 | A run started under another id |
| With the pin switched off, an interpreter run still finishes, and an approved action is not applied until the pin is back on or the run is failed | P13-16 | A switch that stops too much or too little |
| Two agent steps wait on one ticket, and one is approved: only that one wakes | P13-16 | An approval sent to the wrong run |

No API operation is added or changed. The tables don't exist yet, so nothing is migrated.

## Residual

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| E4-R1 | We can't take ADK updates above v2.8.0. When a flaw is found there, agent steps stand still for up to 14 days, or run with the flaw if Security has confirmed that it can't be reached. Pull requests that need the scan are blocked meanwhile. SP-0 built the fallback as a sample only, so 14 days for making it ready is an estimate, not a measurement | Technical Lead | A `govulncheck` finding in ADK, or a `googleadk` release with #745 |

## Rejected options

| Option | Why |
|---|---|
| Any JSON whose values are all UUIDs stays plain (SP-0's sample) | Refuses the relay's signal, and lets a model write text into key names |
| Store the three bodies in `agent_payload` too | The parent and the relay write or read them outside `nava.agent`, where references are neither written nor read |
| Make the relay accept `<kind>:<uuid>:<step>` | Loosens a check that keeps free text out of every workflow id, to gain a name that `run_key` already holds |
| Let the guard accept an outcome word | A new exception in every history, to save one read |
| Fork `googleadk` to lift the ceiling | We would maintain the add-on, and our build would no longer be the version Temporal calls generally available |

**Dissent:** none so far.

## Response, round 1

| Finding ([Technical Architect](ADR-012/E4/critique/technical-architect-round1.md)) | Answer |
|---|---|
| The guard has no Go type when a signal arrives | **Accepted** in E4-2: the signal name decides there |
| Reads into an untyped target; unknown fields | **Accepted** in E4-1, with tests |
| The inner payload may hold any key name | **Accepted, with the check we have.** The relay calls `ValidateKindPayload`, which already limits a listed signal name to fixed keys. The agent's signal is listed with none |
| A run row whose child never starts | **Accepted, with another check.** The text named an "existing deadline sweep", but there is none. ADR-024's hourly check already covers every `workflow_ref` row. It asks Temporal first, so it doesn't fail a run whose worker is stopped (E4-6) |
| The parent continues as new while an agent is open | Outside E4. Goes into P13-16 as a test |

| Comprehension check, two fresh readers: no blocker | Both read the decision correctly. Their questions on the 14 days, the waiting runs, continue-as-new and undefined names are answered in the text |

| Finding ([Security](ADR-012/E4/critique/security-round1.md)) | Answer |
|---|---|
| 1. E4-3 didn't say where a sender gets the run id | **Accepted**, with Security's text and tests |
| 2. The stop was left to a judgement, with no switch | **Accepted**, with Security's text and test. Stopping is the default |
| 3. A plain SHA-256 of a short text can be guessed (Low, doesn't block) | **Deferred** to a decision before `agent_payload` is created (TICK-1348). A keyed hash fixes it, but where its key lives, and what a changed key does to replays, isn't designed yet |

## Competitive Gate (ADR-008)

**Result:** N/A. Internal mechanics of a feature that isn't built. Parity: I1–I9 unchanged.
