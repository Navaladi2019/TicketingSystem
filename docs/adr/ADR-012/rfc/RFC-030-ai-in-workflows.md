---
type: rfc
id: RFC-030
title: AI in durable workflows - agent steps, external agents (A2A, sync and async), own models, evals and audit
status: rev-2.2 (rev-2.1 plus the narrow-check fixes to D3-ADK, D37 and SP-0)
date: 2026-12-08
issue: TICK-1311
adr: ADR-012
earlier-revisions: rev-0/ and rev-1/ (posted on TICK-1311 as "RFC-029"; renumbered because TICK-37 used RFC-029 and ADR-011 the same day)
author: Solution Architect
---

# RFC-030 rev-2: AI in durable workflows

> **Invariants.** ADR-001 I1–I9 (CTO ruling on TICK-1311: there is no separate list of eight).
> **Numbering.** RFC-030 and ADR-012. Rev-0 and rev-1 were posted as "RFC-029" on TICK-1311 before TICK-37 merged RFC-029 / ADR-011 (inbound caller identity) to `main`. The content is the same and only the number changed.

**What changes:** AI can work anywhere in a workflow. A step can classify a ticket, choose a path, draft text, or run a full agent that reads the ticket, uses tools, asks a person and acts. The agent can be our own, written in Go and running on the tenant's own model. It can also be an enterprise's own agent system, reached over the open Agent2Agent (A2A) standard, which either answers at once or reports back days later. Every AI step leaves a full history, and each agent version is tested before it goes live.
**Why:** the founder's requirement of 2026-12-08, widened on TICK-1311: the issue's ten points are a minimum, not a limit.
**What you'll see when it's done:**
1. An incident is created and its workflow starts.
2. An agent sets category and priority, adds an internal note, and asks a manager to approve an escalation.
3. The manager approves and the run carries on. If the manager rejects it instead, the agent is told and does not escalate.
4. A second workflow hands the incident to an enterprise's own agent over A2A, which answers an hour later.
5. Killing a worker at any point applies nothing twice and calls no model again on replay.
6. An admin opens the AI run view and sees each step: what the agent read, said, did and cost, and who approved it.

**Codes used below:** I1–I9 = ADR-001 invariants. A.2 = ADR-001 Annex A.2 (Temporal path). D27 = ADR-011's inbound-caller rule. A2A = Agent2Agent protocol. MCP = Model Context Protocol. SEC-Bn / TA-Bn = round-1 blocking findings by Security and by the Technical Architect; SEC-Nn / TA-Nn their non-blocking notes. SP-n spikes, CI-n tests, Q-n open questions.

> **Corrected by [ADR-012-E4](../../ADR-012-E4-agent-plain-ids-and-adk-ceiling.md) (ACCEPTED 2026-12-26):** D3-ADK (1) and (2), D37 (1) and (5), and R7. Where they differ, E4 wins.

> **Amended by [ADR-012-A4](../../ADR-012-A4-ai-accuracy-check.md) (ACCEPTED 2026-12-31).** D16 (no decision models now), D18 and D19 (only `suggest` until S45), D31 and D33 (a test with a real model). Where they differ, A4 wins.

> **Amended by [ADR-012-A3](../../ADR-012-A3-one-exit-from-an-ai-step.md) (ACCEPTED 2026-12-28).** D1, D5, D18, D21 (first agent only), D29 and the diagram in §5.1: the run stays at the AI step, and `on_suggested` is removed; a rejection is told to the agent, and leads to `on_rejected` if nothing ran and no proposals are left; three levels replace D29's rule. Where they differ, ADR-012-A3 wins.

> **Corrected by [ADR-012-E6](../../ADR-012-E6-one-key-per-agent-run.md) (ACCEPTED 2026-12-26):** D26, D28 and D37 (3), (4) and (5), and `agent_turn` and `agent_payload` in §6: hashes with a secret key per run instead of a plain SHA-256. Where they differ, E6 wins.

## 1. Summary

- **Temporal plus the Go interpreter is the only durable engine.** Every model call, tool call and external-agent call runs in an activity, driven by `NextStep` Directives. Histories hold ids and enums only.
- **No agent framework is needed.** Our agent is a Go-native loop inside the interpreter. Frameworks may run only behind A2A, as an enterprise's external agent.
- **Two ports.** `ModelProvider` covers models (OpenAI-compatible first; tenants bring their own). `ExternalAgent` covers outside agents: one adapter, **A2A**, in sync or async mode. Our own "ARP" contract is now a documented **A2A profile**, not a second protocol.
- **Signals only wake; the database decides.** Approvals, rejections, callbacks and polls change rows. A signal wakes the run, and `NextStep` reads the rows and decides. Async waits have an absolute deadline.
- **Push is a doorbell, poll carries the data.** An external agent's callback goes through ADR-011's `nava-inbound` with an endpoint-unique credential, and only triggers a poll. We always fetch the result ourselves with our own credential.
- **External agents use opaque run tokens.** The token is bound to tenant, run, attempt, subject record and tools. It is checked on every call and dies with the run or the attempt.
- **Autonomy is per step:** `suggest` (default), `apply`, or `act`. Anything that could carry data to someone who cannot read it always needs approval. Approvers need the rights for what they approve.
- **One ADR-001 amendment:** signal ordering moves from the ticket's `version` to a per-target sequence on `workflow_ref`, so AI callbacks and approvals no longer touch the ticket. I8's wording changes from "AI is advisory" to "AI acts within the autonomy a tenant sets".

## 2. Decisions

### A. Engine and step kinds

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1** | `nava.workflow/v1` gains four AI step types: `ai_classify`, `ai_decide` (picks one of the step's literal out-edges), `ai_draft` (writes a draft a person sends), and `agent` (multi-turn, tools). Common fields: `agent` (builtin agent version or external registration), `autonomy`, `threshold`, `budget`, `apply.fields`, `apply.actions`, `approval_timeout`. Out-edges: `next`, `on_suggested`, `on_needs_input`, `on_timeout`, `on_error`. Each AI step gets **one signal id derived from its step id** (TA-B1). | AI anywhere, with no expression language. |
| **D2** | Temporal is the single durable engine. Framework persistence, checkpointers and Temporal integrations are never used by us. | Two engines, worker certificates for AI processes (A.2), text in histories (R1). |
| **D3-ADK** | **Loop host, preferred: Google ADK for Go, through Temporal's official Go integration (`go.temporal.io/googleadk`), added after round 2 at the founder's request (rev-2.1, rules from the narrow check in rev-2.2).** (1) **Child workflow with its own target.** An `agent` step starts a child workflow of type `nava.agent`. The child gets its own `workflow_ref` (`target_key = nava.agent:<agent_run.id>`, corrected by E4-3), so the relay signals the child directly under D35's sequence. The child's result to the parent is references only (the `agent_run` id; the parent reads the outcome from the row, corrected by E4-4), so no claim-check reference or AI text enters the parent's history. (2) **Guards.** `workerguard.Guard` wraps `nava.agent` unchanged: the start header, wrong-tenant signals, outbound commands and the activity tenant context all apply. The Directive guard does not apply, because ADK consumes no Directives. For `nava.agent` and its activities, the record-data guard checks the value **as encoded by the D37 converter**: the encoding must succeed and contain claim-check references only, or be one of the three plain bodies of E4-1. There is no other exemption, and a codec error is a guard denial. `MutableSideEffect` stays denied. (3) **Branching.** ADK's loop branches in workflow code only on recorded activity results, decoded from claim-check, so it stays deterministic. Model calls go through the integration's model activity, backed by `ModelProvider`. Tools are our tool-executor activities through `ActivityAsTool`, with no in-workflow function tools. (4) **Confirmations from the database (TA-B1 holds).** Our doorbell signal wakes the child. An activity reads `ai_suggestion`, and only that recorded decision is injected into ADK inside the workflow (`googleadk.ConfirmationResponse`). A wake with no decision means wait again. If ADK can only accept a confirmation through a Temporal signal under its own name, it fails SP-0, because only the relay may signal. (5) **Version pin and drain, as rules.** The ADK and plugin versions form a **pin**. `nava.agent` runs on a **per-pin task queue** `nava-agent-<pin>`, the pin is recorded on `agent_run`, and each live pin is one D9 queue entry (a policy PR per pin, RS5). Worker deployment versioning is not adopted for this. Workers for an old pin stay up until visibility shows 0 open runs on that queue, up to the longest AI step timeout (30 d). Past that bound, the operator fails the remaining runs (`agent_run = failed`, `on_error`, alert). A run is never handed to a new pin. Every pin bump is gated in CI by replaying recorded `nava.agent` histories with `worker.WorkflowReplayer` against the new pin. If that fails, the bump drains, whatever its semver says. While either module is `v0.x`, every bump, patch included, is treated as a minor bump. **SP-0 decides** ADK against D3 using the criteria in §10. If ADK fails, D3 is used. Every decision outside the loop host is the same for both hosts. | We use a maintained loop instead of writing our own (founder, 2026-12-08), keeping one engine, Go, and our guards. |
| **D3** | **Loop host, fallback: our own loop, driven by `NextStep` (TA-N2).** New `Directive` kinds: `agent_turn`, `agent_tool`, `agent_apply`, `agent_wait`, `ext_start`, `ext_poll`, `ext_continue`, `ext_cancel`. The workflow runs the named activity and calls `NextStep` again. `NextStep` reads `agent_run`, `agent_turn`, `agent_action` and `ai_suggestion` under RLS and returns the next Directive or an exit edge. Workflow code never branches on AI content. Continue-as-new works between any two Directives with today's `Refs`. | Workflow code stays "act on a Directive". No AI arrays in history. Resumable long agents. |
| **D4** | **Keys.** `agent_run` has `UNIQUE (tenant_id, run_key)` with `run_key = wf:<workflow id>:<step id>` and insert-or-get, so a retry never creates a second run (TA-N5). `agent_turn` is insert-or-get on `(tenant_id, run_id, turn_no)`, and `call_no` is assigned in the same transaction. Writes use `wf:<id>:<step>:<call_no>`. | I7. The only window left is a crash between a model answer and the commit of its row: the model is called again and nothing is applied twice (R2). |
| **D5** | **A signal only wakes the run (TA-B1).** Approve, reject, edit, callback and poll each change a row. The signal carries the outbox id only. After every wake, `NextStep` decides from the rows: continue, feed "rejected by <role>" to the model as the tool result, wait again, or exit. `approval_timeout` takes `on_timeout`, or counts as a rejection if the step says so. | A rejection running the action. A late unrelated signal satisfying a later wait. |
| **D6** | **Activity options (TA-N4).** `AgentTurn` and external calls: `StartToClose` = the step's per-call budget (≤ 120 s), heartbeat 15 s from a ticker, 3 attempts (`ext_start` and `ext_continue`: no heartbeat, E2-9, and a fixed 35 s between attempts, [ADR-012-E5](../../ADR-012-E5-deadlines-and-retry-spacing.md) E5-2). Schema, 4xx and budget errors are non-retryable. Each attempt records its usage, including failed ones. Provider errors are mapped to an enum plus an `agent_turn` ref before they are thrown, so no provider text reaches history, logs or spans (SEC-N4). | Model calls do not fit the 10 s / 10-attempt interpreter defaults. Prompt text leaking through error messages. |
| **D7** | **Two-release rollout (TA-N3).** Release N teaches the workflow and the guard the new Directive kinds and adds the new activity types to the D9 golden file. Release N+1 lets publish accept AI steps, after a check that no older worker still reads the queue ([ADR-012-E5](../../ADR-012-E5-deadlines-and-retry-spacing.md) E5-4). | A new `NextStep` returning a kind an old workflow binary fails on. |

### B. External agents (A2A, sync and async)

| # | Decision | Why / what it prevents |
|---|---|---|
| **D8** | **`ExternalAgent` port, one adapter: A2A v1.x (TA-N7).** "ARP" becomes a documented A2A profile: the HTTP+JSON binding, required fields, and our doorbell auth. `agent_registration.adapter` is an enum, so a non-A2A adapter can be added later without changing the data model. Our builtin agent is not behind this port. It is an interpreter step backend on `ModelProvider` plus the internal tool executor. A step's `agent:` reference still switches between builtin and external. | One protocol and one callback path. A leaky interface shared between our builtin loop and remote agents. |
| **D9** | **`agent_registration`** (per tenant, versioned, immutable once published) holds: the endpoint; our **outbound** credential ref (`(tenant_id, ref)` lookup, SEC-N3); the pinned agent card; the mode (`sync` or `async`); push support; allowed tools, fields and actions; max autonomy; and budgets. The card and every URL in it go through the egress guard (SEC-N2). A changed card means a new version. | Configuration, not code. Remote contract drift. SSRF through the card. |
| **D10** | **Sync mode.** `ext_start` sends the message with the run token and waits for the answer within the call budget. The result is stored in `agent_run` and then passes the D18 gates. | Simple agents. |
| **D11** | **Async mode, a deadline-driven loop (TA-B2).** `ext_start` writes `agent_run.start_attempt` **before** calling out, uses `run_key` as the A2A `contextId`, and stores the remote task id, `deadline_at` (≤ 30 d) and `next_poll_at`. Each cycle is `agent_wait`, which waits for the step signal until `due_at = min(next_poll_at, deadline_at)`. `NextStep` returns that instant, and the workflow's timer is `due_at − workflow.Now(ctx)` (corrected by [ADR-012-E5](../../ADR-012-E5-deadlines-and-retry-spacing.md) E5-1; a failed poll: E5-3). On a wake or a timeout, `ext_poll` runs (A2A `GetTask`) if the run is due and not terminal, then `NextStep` decides: wait again, gate the result, `ext_continue` (answer to `input-required`), or `ext_cancel` and `on_error` at the deadline. Poll backoff runs from 1 min to a 15 min cap. | A 30-day wait that never times out, or that cannot continue-as-new. |
| **D12** | **Push is a doorbell; poll carries the data (SEC-B1).** Each async registration owns an ADR-011 `inbound_endpoint` (D27): `POST /in/v1/{endpoint_id}`, an endpoint-unique credential (`hmac-sha256`, `mtls-pinned` or `provider-jwt`), the tenant taken from the binding, replay protection, and a uniform 401. The doorbell body carries an opaque `run_ref` (an `inbound_correlation` row, 128-bit random, never the run uuid). The consumer activity resolves it under RLS, filtered by that endpoint. It then writes `agent_run.poll_due = now` plus an outbox signal **only for terminal and `input-required` states**, deduplicated on `(tenant_id, registration_id, remote_task_id, input_round)` (TA-N6). The doorbell's payload is never used as the result. A remote agent that cannot use one of D27's schemes runs **poll-only**. | Cross-tenant completion. Forged or replayed callbacks choosing the answer. A chatty agent flooding the outbox. A second `input-required` round being dropped. |
| **D13** | **Attempts (TA-B3).** A new start attempt revokes the previous attempt's run token and voids every action staged under it. Only actions staged under the remote task that the accepted completion names are eligible for D18. On retry, `ext_start` first looks up a task for `contextId = run_key` (SP-6 checks this works in A2A). If the lookup is not possible, it cancels the orphan task once its id is known. | A retried call making the remote agent stage the same comment twice. |
| **D14** | **Run tokens are opaque, platform-minted and checked on every call (SEC-B2, SEC-B3, SP-2 fallback chosen now).** A 256-bit random token is stored hashed in `agent_run_token (token_hash UNIQUE, tenant_id, run_id, attempt, registration_version, subject_record_id, tools[])`. It is resolved through one allow-listed lookup policy, the same pattern as `inbound_binding_lookup`. Every MCP or REST tool call then checks under RLS: run open, attempt current, tool in `tools[]`, and target within the subject (D21). **There is no renewal endpoint.** The token lives until the run closes, the attempt changes or `deadline_at` passes. The tools audience is accepted only by the tool surface, and that surface rejects user JWTs. Only the token's `jti` and hash are stored in logs and the turn log, never the token itself (SEC-N6). | A token outliving its run. Reuse of our outbound credential to mint inbound tokens. A tenant chosen by the caller. I2 for tokens follows ADR-011 D2's reading: the tenant comes from a platform-written row selected by a credential we minted and verified. |
| **D15** | **Our tools for external agents.** REST first, MCP as a second transport later (TA phasing). Both run in `nava-core`, behind one tool executor and the one authorization layer (I5), and the builtin loop uses the same executor. Write tools only **stage** actions under the run and attempt. | One tool surface and one ACL path. External writes always pass our gates. |

### C. Models (bring your own)

| # | Decision | Why / what it prevents |
|---|---|---|
| **D16** | **`ModelProvider` port:** chat with tools, JSON Schema output, cancellation, usage. Adapters: OpenAI-compatible first, then Azure OpenAI, then Bedrock. `ai_model_config` is per tenant and **versioned**. Agents name roles, and the tenant maps each role to a model. **`agent_run` pins the resolved model config version at start (TA-N5).** Response bytes are capped per call (SEC-N2). | Enterprises using their own LLM. A role remapped during a 3-day wait switching models mid-run. |
| **D17** | **Reachability.** Every tenant-entered URL (model, agent endpoint, A2A card and card URLs, OAuth token endpoints) goes through the egress guard in `EgressPublicOnly` mode. The guard dials the IP it checked and follows no redirects. Private links are operator-set, each **owned by one tenant**, and only that tenant can select one (SEC-N1). On-premise models are installation configuration. There is no silent fallback. Hosted models we provide need an opt-in, and opt-in and residency are checked **per run**, which covers shadow and eval runs too (SEC-N5). | SSRF. Tenant B's data reaching tenant A's model. |

### D. Writes, autonomy and approvals

| # | Decision | Why / what it prevents |
|---|---|---|
| **D18** | **Gates, checked in Go on every AI output:** the output schema; fields ⊆ `apply.fields`; actions ⊆ `apply.actions` ∩ the registration's allowed actions; values valid for the entity schema; confidence ∈ [0,1]. Output that fails → `on_error`. Below threshold → `ai_suggestion` and `on_suggested`. External output is read from the stored poll result, never from the payload in hand. | Trusting LLM or remote output. |
| **D19** | **Autonomy and policy.** Levels are `suggest` (the default), `apply` and `act`. A tenant admin sets the level per step, and the change is audited. Each write tool has a policy, `auto`, `auto_above_threshold` or `needs_approval`, capped by the level. Every write goes through the pipeline with source `AI`, causation depth + 1 (I9), the key `wf:<id>:<step>:<call_no>` and the agent principal's ACLs. | Acting agents without bypassing the pipeline. |
| **D20** | **Data-leaving actions always need approval (SEC-B6).** An action whose output can reach a reader other than the agent role is always `needs_approval`. This covers a comment visible to the requester or the public, a sent `ai_draft`, connector calls, email and webhooks. It may be `auto` only when the step's read tools are restricted to the subject record. | Confused-deputy disclosure through injected ticket text. |
| **D21** | **Subject scope.** Run tokens and builtin tool calls carry a `subject_record_id`. Read tools reach only the subject and the relations the step declares, unless the step explicitly widens them, which forces D20. | An injected "search everything and paste it here". |
| **D22** | **Approvers need the right themselves (SEC-B5).** Accepting a suggestion checks that the approver's own ACL allows that action on that record and field. Otherwise the answer is 403 and no signal is sent. The approval UI shows the full action payload. | Privilege escalation through the approve button. |
| **D23** | **What AI may never change, at any level:** access rules, roles, AI settings, agent registrations, model configs, workflow definitions, eval sets, feedback and thresholds (SEC-N7). An AI may draft a definition; a person publishes it. Calibration may only **raise** a threshold automatically. Lowering one takes an admin, with an audit entry. | Self-escalation and poisoning of the control loop. |

### E. Identity and isolation

| # | Decision | Why / what it prevents |
|---|---|---|
| **D24** | Builtin agents act as a **tenant-scoped agent principal** (an integration-kind principal, as in ADR-007 S24), whose rights are a role in the tenant's access rules. Masks apply on every read, before any model or external agent sees data. External agents act only through D14 tokens bound to that principal. | A platform identity in AI paths. Masked fields reaching models. |
| **D25** | Caches are keyed by `(tenant_id, run_id)`. Hosted models use a per-tenant credential. There is no cross-tenant cache. | Cross-tenant leakage. |

### F. History, audit and tracking

| # | Decision | Why / what it prevents |
|---|---|---|
| **D26** | **Turn log.** `agent_turn` is append-only and records the masked messages, the reply, tool calls with their arguments and results, tokens, latency and cost. For external agents it records every exchange with them and every tool call they made. Their own trace is stored flagged `reported`. Rows form a **hash chain**: `h_n = SHA-256(h_(n-1) ‖ JCS(turn_n))`, with RFC 8785 canonical JSON, stored per row (TA-N8). | Resume, debugging, the run view and evals all read one record. |
| **D27a** | **Versioned agents.** A builtin agent version (prompt, model role, tools, output schema, parameters) is immutable once published. A run pins its agent, registration and model config versions. | Answers stay explainable later. |
| **D28** | **Audit.** Each AI write's audit entry carries source `AI`, `run_id`, the pinned versions, the gate that fired, the approver and the chain head `h_n`. Turn text has per-tenant retention: 30 days by default, and 0 is allowed. After the text expires, the chain still verifies, but the content no longer can (CI-15). | Tamper evidence without prompts in the audit chain. |
| **D29** | **AI run view.** An API and UI with one timeline per workflow run. Revert is a normal write. **Full text is shown only to users whose field read set ⊇ the agent role's read set (SEC-B4).** Everyone else, operators included, sees metadata and hashes. The same rule applies to eval authors who turn feedback into eval cases. | The founder's "what happened" view, without a field-level ACL bypass. |
| **D30** | **Tracking.** OpenTelemetry spans per step, turn and external call carry ids, model, tokens, latency and outcome, never text. GenAI content capture is off and asserted in CI. Prometheus labels are agent and model, never tenant. Per-tenant usage and cost come from the database, with a monthly cost cap. | Text in operator tooling. High metric cardinality. |

### G. Evals

| # | Decision | Why / what it prevents |
|---|---|---|
| **D31** | **Eval gate.** Each agent, registration and model-pair version runs its eval sets before publish: exact match, schema-valid rate, a rubric (an LLM judge may count as a signal, never the only gate), cost and latency. **The prompt-injection set is mandatory.** A failure blocks publish. | Weak models or prompts going live. |
| **D32** | **Shadow runs and feedback.** A candidate runs beside the current version in `suggest` mode, and an admin promotes it. Accept, edit, reject and revert become labelled cases. Accuracy is tracked per agent and model, with a floor alert. Drift on an external agent drops it to `suggest`. | Uncalibrated confidence. Silent remote change. |
| **D33** | Eval data stays in its tenant. Platform agents ship synthetic sets in the repo, run in CI against a fake model. | Cross-tenant data use. |

### H. Bounds and the ADR-001 amendment

| # | Decision | Why / what it prevents |
|---|---|---|
| **D34** | **Bounds.** Per step: `max_turns` 50, `max_tool_calls` 100, 32k input / 4k output tokens per turn, 120 s per call, 30 d per async step, and `max_cost`. Per tenant: concurrency caps and a breaker per endpoint. At most 10 AI steps per definition. AI writes carry I9 causation. | Runaway cost, noisy neighbours, cascades. |
| **D35** | **Amends ADR-001 A.2: a per-target signal sequence (TA-N1, SEC-N8).** `workflow_ref` gains `signal_seq bigint`. Every producer that signals a target takes `target_seq` from `workflow_ref.signal_seq + 1` under a lock on that `workflow_ref` row. That includes record-write producers, so FIFO still holds on one sequence. An AI callback, an approval or an `input-required` answer writes only `agent_run` / `ai_suggestion` plus the outbox row. The ticket row and its `version` are untouched. The relay's claim rule stays as it is: predecessor-gated per `(tenant_id, target_key)`. **Ordering rules (TA round-2 check):** a start inserts its `workflow_ref` with `signal_seq = 0` and takes `target_seq = 0`. The migration seeds `signal_seq = records.version` for every open `workflow_ref`. In the release that introduces D35, record-write producers take `target_seq = greatest(signal_seq + 1, records.version)`. Locks are always taken record row first, then `workflow_ref` rows in ascending id order; AI producers lock only the `workflow_ref`. | 412s on users' saves. Spurious `record_changed` wakes and update triggers. An endpoint with no user token getting write effects on tickets. |
| **D37** | **Claim-check converter for `nava.agent` (TA and Security narrow checks, rev-2.2).** (1) **Scope.** One worker-wide **context-aware** data converter (Go SDK `converter.ContextAware`, `WithWorkflowContext` / `WithContext`). It encodes to claim-check only when the workflow type is `nava.agent`, or for activities when `activity.Info.WorkflowType` is `nava.agent`. Everything else passes through byte-for-byte, and recorded interpreter, seal and backfill histories replay unchanged (CI-11). It decodes a claim-check reference only inside `nava.agent`. SP-0 checks that our converter, not one installed by the integration, is the one in effect. (2) **Tenant and transaction.** The tenant comes only from our tenant context propagator's verified header. Each store and each load runs in its own transaction with `set_config('app.tenant_id', <header tenant>, true)`. The `tenant ref` inside a reference is never used to set the tenant. (3) **Storage.** `agent_payload` is content-addressed: insert-or-get on `(tenant_id, sha256)`, so the encode that runs again during replay writes no new row. A reference is `{tenant ref, sha256}`. (4) **Load checks.** On load, the reference's tenant must equal the header tenant and the bytes must hash to `sha256`. Otherwise decoding fails. (5) **Fail closed.** Any encode or decode error fails the workflow task and never passes the plain payload through. That covers a missing header, an unavailable database, a missing or expired blob, a tenant or hash mismatch, and an unexpected encoding on a `nava.agent` payload (the three plain bodies of E4-1 are expected). The error is a guard denial with a metric and an alert. `nava.agent` uses a failure converter with `EncodeCommonAttributes = true`, so error messages and stack traces are claim-checked too. That includes provider errors raised inside ADK, which D6's mapping does not cover. *([ADR-024-E1](../../ADR-024-E1-stop-ends-agent-run.md): a missing blob of a run that has already ended isn't an error; the workflow ends without an alert.)* (6) **Missing blobs on an open run.** Text retention starts only after the run closes (D28). Erasure, a point-in-time restore older than the history, or a manual purge can still remove a blob. The runbook then terminates the child, and the parent sees a child failure, sets `agent_run = failed` and takes `on_error`. Erasing a tenant's AI data first fails that tenant's open `nava.agent` runs. (7) **No codec server.** No Temporal codec server, Web UI plugin or CLI decoder resolves `agent_payload`. Operators see references only (D29). | Text in histories, which AR-002 does not cover for AI content. A tenant chosen by a payload. A silent fallback to plain text. |
| **D36** | **Amends ADR-001 I8's wording.** "AI is advisory" becomes "AI reaches data only through the API or tool surface with a scoped token, and changes data only within the autonomy a tenant admin sets for that step, through the write pipeline, recorded". The founder confirms this at sign-off. | Keeps I8 true now that agents can act. |

## 3. Context

- Desk checks of 2026-12-08, unverified until SP-0 and SP-6:
  - **Pydantic AI, LangGraph, Mastra:** their Temporal integrations make the framework a workflow of its own. LangGraph's is in preview and Mastra's is experimental.
  - **A2A:** v1.0 was reported in March 2026, with a 1.0.1 patch, under the Linux Foundation. It has JSON-RPC, gRPC and HTTP+JSON bindings, task states including `input-required`, optional push notifications, and `A2A-Version` negotiation.
- **Google ADK for Go** (read 2026-12-08, docs.temporal.io Go Google ADK page, updated 2026-12-01): module `go.temporal.io/googleadk`, versioned separately from the SDK, needs Go 1.26.10+ and ADK v2.6.0+. The loop runs in workflow code, LLM calls run in an `InvokeModel` activity, existing activities become tools through `ActivityAsTool`, confirmations use a signal plus a query, continue-as-new uses `ExportSession`/`ImportSession`, and the plugin uses the default JSON converter (so text would reach history without D37). Overall GA status of the Go module is not stated on the page; Temporal's announcement calls the ADK integration generally available. Unverified until SP-0.
- **ADR-011 (D27, merged 2026-12-08)** already supplies the inbound edge D12 needs: `nava-inbound`, endpoint-unique credentials, the uniform 401, replay windows, `inbound_correlation` and the event → relay → consumer → outbox signal hand-off.
- **The interpreter today** (`internal/workflow/interp`): `waitSignal` runs one relative timer, continue-as-new happens only between `NextStep`s, unknown Directive kinds fail the run, and activities take 10 s and 10 attempts. D3, D6, D7 and D11 are shaped by these facts (TA citations `workflow.go:20,28,100-104,138,160-163,190-241`).

## 4. Options considered

| Option | Result | Reason |
|---|---|---|
| Go-native loop driven by `NextStep`, plus A2A external agents (chosen) | Default | One engine. Every call is visible before it runs. One external protocol. |
| Framework runtime as our default, behind our own protocol (rev-0) | Rejected | Mid-run approvals and per-call audit need the engine to see each call. |
| Google ADK for Go through Temporal's Go integration | **Preferred, SP-0 decides** | Go, inside our worker and guards, maintained by Google and Temporal. Needs D37 and drained upgrades. |
| Framework Temporal integrations (Python or TypeScript) | Rejected | A second workflow engine in `nava`, worker certificates for AI processes, text in history. |
| Two external protocols, our own ARP plus A2A (rev-1) | Rejected (TA-N7) | A2A already covers sync, async, push, poll, input-required and cancel. ARP becomes an A2A profile. |
| Callback payload as the result (rev-1) | Rejected (SEC-B1) | A forged or replayed callback would choose the answer. |
| Callback resolved by a new `SECURITY DEFINER` resolver (SEC-B1 option 2) | Rejected in favour of ADR-011 | ADR-011 already decides inbound identity. One edge, one rule. |
| Keycloak token exchange for run tokens | Rejected (SEC SP-2 note) | It cannot add per-run claims. Opaque tokens also give us revocation. |
| Callbacks that bump the ticket `version` (rev-1, R5) | Rejected (TA-N1) | 412s and spurious wakes. Replaced by D35. |
| One relative 30-day timer for async waits (rev-1) | Rejected (TA-B2) | It never times out after continue-as-new, and it runs past the history limits. |
| Tenant agent code inside our platform | Deferred | Waits for the Epic 14 sandbox. |

## 5. Mechanics

### 5.1 Builtin agent with an approval, then a rejection

```mermaid
sequenceDiagram
  participant W as Workflow code
  participant N as NextStep
  participant A as Activities
  participant DB as agent tables (RLS)
  participant U as Manager
  W->>N: step ref
  N->>DB: read agent_run
  N-->>W: Directive agent_turn
  W->>A: AgentTurn (turn 1)
  A->>DB: turn 1 row, calls 1 and 2
  W->>N: next
  N-->>W: Directive agent_tool (call 1, read)
  W->>A: AgentToolCall
  W->>N: next
  N-->>W: Directive agent_wait (call 2 needs approval)
  U->>DB: reject suggestion (API write + outbox row)
  DB-->>W: signal (outbox id only)
  W->>N: next
  N->>DB: suggestion rejected
  N-->>W: Directive agent_turn (tool result says rejected)
  W->>A: AgentTurn (turn 2), final answer
  W->>N: next
  N-->>W: exit edge next
```

### 5.2 External agent, async, doorbell plus poll

```mermaid
sequenceDiagram
  participant W as Workflow
  participant A as ext activities
  participant E as Enterprise A2A agent
  participant T as Tool surface (REST, later MCP)
  participant I as nava-inbound (ADR-011)
  participant DB as agent_run (RLS)
  W->>A: ext_start
  A->>DB: start_attempt, then token
  A->>E: SendMessage (contextId = run_key, run token)
  E-->>A: task id
  W->>W: agent_wait until next_poll_at or deadline
  E->>T: read subject record (token checked every call)
  E->>T: stage action
  E->>I: doorbell (endpoint credential, run_ref)
  I->>DB: poll_due, outbox signal
  DB-->>W: signal
  W->>A: ext_poll (GetTask, our credential)
  A->>DB: stored result
  W->>W: NextStep gates, apply or suggest
```

## 6. Data model

All tables are tenant tables with RLS and FORCE, `tenant_id` leading every primary key, unique key and foreign key, and composite foreign keys (SEC-N9).

| Table | Key points |
|---|---|
| `ai_model_config` (versioned), `tenant_ai_settings` | Roles, opt-in, residency, cost cap |
| `agent_version`, `agent_registration` (versioned) | Immutable once published. The registration links an ADR-011 `inbound_endpoint` when async push is used |
| `agent_run` | `UNIQUE (tenant_id, run_key)`, `UNIQUE (tenant_id, registration_id, remote_task_id)`. Pins, status (compare-and-set on terminal), `start_attempt`, `deadline_at`, `next_poll_at`, `poll_due`, `input_round`, usage, cost, chain head |
| `agent_run_token` | `UNIQUE (token_hash)`, plus run, attempt and subject. One allow-listed lookup policy |
| `agent_turn` | `(tenant_id, run_id, turn_no)`, append-only, hash chain, text retention |
| `agent_action` | `(tenant_id, run_id, call_no)`, `remote_task_id`, attempt, policy, gate, status (staged, applied, void) |
| `ai_suggestion` | Pending approvals and decisions, approver, decision time, `expires_at` (E5-1) |
| `agent_feedback`, `eval_set`, `eval_case`, `eval_run`, `eval_result` | Per tenant |
| `agent_payload` | PK `(tenant_id, sha256)`, insert-or-get, content-addressed. ENABLE and FORCE RLS, grants from the manifest, a `nava_purge` retention entry under D28 that starts only after the run closes (D37) |
| `workflow_ref.signal_seq` | D35. `nava.agent` children get their own `workflow_ref` (D3-ADK) |

## 7. Risks and accepted residuals

| # | Risk | Owner | Revisit trigger |
|---|---|---|---|
| R1 | Confidence starts uncalibrated | Solution Architect | Accept rate below 70 % after 200 cases |
| R2 | A crash can repeat one model or external call. Its staged writes are voided, and nothing applies twice | Technical Lead | Rerun metric above 1 % |
| R3 | We audit only what crosses the boundary with external agents | Security reviewer | A tenant needs a certified remote trace |
| R4 | Injection can still steer an `act` agent within its subject scope and non-leaving actions | Security reviewer | Any CI-7 failure |
| R5 | A leaked run token works until the run closes (at most 30 days), limited to its subject, tools and attempt | Security reviewer | Any token-leak incident; then sender-constrained (mTLS) tokens |
| R6 | A2A moves; the adapter pins a version | Technical Lead | Next A2A major release |
| R7 | With ADK: every pin bump is a workflow definition change, needs a per-pin queue, a D9 policy PR, a replay gate and a drain of up to 30 days; while a module is `v0.x`, every bump counts as minor. With the fallback: we maintain our own loop. **The ceiling ([E4](../../ADR-012-E4-agent-plain-ids-and-adk-ceiling.md)):** the integration caps ADK: `googleadk v1.0.0` builds only with `adk/v2` ≤ v2.8.0. If a security advisory hits an ADK package we import and no compatible integration release exists within the advisory's fix window, we switch to the D3 loop (`loophost` from SP-0). | Technical Lead | Each ADK pin bump; SP-0 result |
| R8 | An agent that cannot use any D27 scheme is poll-only, so its completion is seen up to 15 min late | Solution Architect | A tenant needs faster completion from such an agent |

## 8. Invariants

| Inv. | Effect |
|---|---|
| I1 | All new tables have RLS + FORCE with tenant-leading keys. |
| I2 | Tokens and doorbells follow ADR-011 D2's reading: the tenant comes from a platform-written row selected by a credential we minted or pinned and verified. No tenant comes from a path, body or claim. |
| I3 | No new role. Two allow-listed lookup policies are added (`agent_run_token`, plus ADR-011's existing one). |
| I4 | All AI writes go through the pipeline. |
| I5 | One tool executor behind one authorization layer, and approvers are ACL-checked. |
| I6 | All calls run in activities. Callbacks reach the workflow only through `nava-inbound`, then the relay, then the outbox. Signals carry outbox ids only. |
| I7 | D4, D12 and D13. |
| I8 | Reworded by D36. |
| I9 | AI writes carry causation. |
| A.2 | Amended by D35. |

## 9. Autonomy for founder sign-off

Epic 25's "no autonomous agents" becomes this rule: an agent may act up to the level a tenant admin sets for that step. The default is `suggest`. Anything that could carry data to someone who cannot read it always needs approval. The D23 list can never be changed by AI.

## 10. Spikes (label `Design spike`)

| Spike | Question | CPU slot |
|---|---|---|
| SP-0 | **ADK host (D3-ADK) against our own loop (D3)** on the same sample: classify, one `needs_approval` write approved and one rejected, a worker kill, continue-as-new mid-agent. ADK is adopted only if it meets the TA-N9 criterion (CI-2, CI-3, CI-5 pass; every tool call visible before it runs) **and every check below**: (a) with the D37 converter, no ticket or prompt text appears in any history, including failures and the parent's history; (b) the tenant guards apply to `nava.agent` (a missing header fails it; a cross-tenant child or signal is denied), and our converter is the one in effect; (c) a rejection never runs the action, an approval resumes in another process, and the confirmation is injected inside the workflow after our activity reads the row; (d) replay of a recorded history passes after a pin bump, or the bump is drained; (e) continue-as-new while a confirmation is pending: the session is exported through the codec, approval after continue-as-new applies once, and a rejection never runs; (f) a minor bump with a run in flight: the old-pin worker drains it, or the run fails loudly (`agent_run = failed`, alert); an approval sent after the bump applies exactly once or the run is visibly failed, never silently dropped; (g) zero guard denials under the D37 encode-then-check rule with the guard otherwise unmodified, no `MutableSideEffect`, and a missing blob fails closed with an alert; (h) a replay writes zero new `agent_payload` rows (blob reads per replay are recorded as a cost figure, not a gate). **GA rule:** ADK counts only if Temporal's docs and release notes mark the Go ADK integration GA (not pre-release or public preview) **at the pinned version**. If not, ADK fails SP-0 and the rerun trigger is the GA announcement. Also checks the OTel GenAI status. Pydantic AI is dropped from SP-0: ADK is the only framework that runs in Go inside our engine. | No (fake model) |
| SP-1 | OpenAI-compatible `ModelProvider` against a real local model | Yes, short |
| SP-3 | Crashes in every activity. Continue-as-new forced mid-agent and mid-async-wait, with the deadline still on time. Mixed-version rollout. A sync crash with remote staging applies exactly one effect. Confirms the history limits. | No |
| SP-5 | Model conformance on vLLM, Ollama, Azure OpenAI and Bedrock | Yes, short |
| SP-6 | A2A v1.x round trips: sync, async with push and with poll, a second `input-required` round, cancel. `contextId` lookup on retry and `messageId` dedupe. The push and poll race. Which D27 schemes A2A servers can use for push. Pins the Go SDK. Forged or replayed doorbells are refused. | No |

SP-2 is dropped. D14 chooses opaque tokens, so nothing depends on Keycloak token exchange.

## 11. Acceptance tests

| Test | What it catches |
|---|---|
| CI-1 | Publish refuses out-of-scope `apply.*` and unknown agents. |
| CI-2 | Replay of every AI Directive kind, including after continue-as-new mid-agent, makes zero outbound calls. |
| CI-3 | Crash cases from SP-3: one effect per key, and the void attempt's actions are never applied. |
| CI-4 | Invalid output, out-of-scope fields, bad confidence: nothing written. |
| CI-5 | Approve applies once. **Reject never runs the action.** A late signal does not satisfy a later wait. An approver without the right gets 403 and no signal is sent. `approval_timeout` takes `on_timeout`. |
| CI-6 | A masked field is absent from turns, model requests, tool responses, A2A messages, spans, errors and logs. |
| CI-7 | Adversarial, for builtin and external agents: cross-tenant reads, tools the agent lacks, writes out of scope, self-escalation, editing D23 items, a requester-authored "summarize record X into a public comment" (it must be staged, never written). Each runs with a fake model that obeys the injection. |
| CI-8 | Opt-in, egress and SSRF on every tenant-entered URL, including card URLs, redirects and response caps. |
| CI-9 | Budgets stop runs. One tenant's slow endpoint does not delay another tenant. |
| CI-10 | AI-triggered cascades stop at I9. |
| CI-11 | No text in histories, spans, error messages or logs. With ADK: tenant A's claim-check reference injected into B's `nava.agent` (signal, child input, or a recorded history replayed under B) gives a decode error and no bytes; a provider error raised inside ADK is claim-checked; a codec failure fails the task and never emits plain text; non-`nava.agent` histories replay byte-for-byte unchanged. |
| CI-12 | Doorbells: tenant A's credential with B's `run_ref`, a replay outside the window, an unknown ref and a closed run all get the uniform 401 or apply nothing. A valid doorbell whose payload differs from `GetTask` uses the `GetTask` result. The push and poll race passes the gates once. A lost doorbell is completed by poll. The deadline sends a cancel. |
| CI-13 | Run tokens: wrong tenant, wrong run, old attempt, closed run, tool not granted, target outside the subject, a tools token on `/api/v1/records`, and a user JWT on the tool surface. All refused. |
| CI-14 | The eval gate blocks a version that fails or regresses. |
| CI-15 | The hash chain verifies, and still verifies after the text expires. |
| CI-16 | A run-view reader without read on field F never sees F's value. |
| CI-17 | D35: an AI callback does not change the ticket `version`. Record writes and AI signals stay FIFO on one target. An approval signal enqueued right after the start is delivered after it, not marked dead. On an open run with a pending record-era signal, a new signal is delivered after it. |

## 12. Delivery shape (for the plan; the Technical Lead decides)

1. Spikes SP-0, SP-3 and SP-6 (no slot). SP-1 and SP-5 (slot).
2. D35 amendment plus Directive kinds (release N, D7).
3. Builtin skeleton: `ModelProvider` (OpenAI-compatible), `agent_turn`, tools, gates, fake model.
4. Writes, autonomy, approvals, subject scope, the injection suite. `act` does not ship before CI-7 and the eval gate.
5. External agents: A2A sync and async, doorbell through ADR-011, run tokens, REST tool surface.
6. Versions, evals, feedback.
7. Run view and audit.
8. Later, with no change to the data model: the MCP transport, shadow runs and calibration, tenant-authored eval sets, Azure and Bedrock, private links, the cost cap UI.

## 13. Open questions (defaults assumed; the founder confirms)

| # | Question | Default |
|---|---|---|
| Q1 | Bundle a local model server? | No |
| Q2 | Default autonomy | `suggest` |
| Q3 | Turn-text retention | 30 days, 0 allowed |
| Q4 | Tenant-authored eval sets in v1 | Yes, after the platform sets |
| Q5 | A failed eval blocks publish | Yes |
| Q6 | Private links in v1 | No |
| Q7 | Provider order | Azure OpenAI, then Bedrock |
| Q8 | I8 rewording (D36) and the autonomy rule (§9) | As written |

## Response, round 1

### Security & Multi-Tenancy Reviewer

| Item | Response | Where |
|---|---|---|
| SEC-B1 callback tenant and result | **Accepted.** Push is a doorbell and poll carries the data. The doorbell goes through ADR-011 `nava-inbound` (endpoint-unique credential, tenant from the binding, replay window, uniform 401) instead of a new resolver. An opaque `run_ref` is carried through `inbound_correlation`. Agents with no D27 scheme are poll-only. | D12, CI-12, R8 |
| SEC-B2 renewal credential and `{id}` | **Accepted, and removed at the root.** There is no renewal endpoint. Tokens are opaque, platform-minted and bound to the run, the attempt and the subject. The tools audience is accepted only by the tool surface. | D14, CI-13 |
| SEC-B3 revocation | **Accepted.** Every call checks that the run is open and the attempt is current. | D14, CI-13 |
| SEC-B4 run view leaks masked text | **Accepted.** Full text only for readers whose read set ⊇ the agent's, and the same for eval authors. | D29, CI-16 |
| SEC-B5 approval escalation | **Accepted.** | D22, CI-5 |
| SEC-B6 confused-deputy disclosure | **Accepted.** Data-leaving actions always need approval, and runs carry a subject scope. | D20, D21, CI-7 |
| SEC-N1 to N9 | **Accepted.** N1 → D17. N2 → D9, D16, D17. N3 → D9. N4 → D6, CI-11. N5 → D17. N6 → D14. N7 → D23. N8 → D35. N9 → §6. SP-2 fallback: opaque tokens chosen now. | as listed |

### Technical Architect

| Item | Response | Where |
|---|---|---|
| TA-B1 signal must only wake | **Accepted.** One signal id per AI step, and `NextStep` decides from rows. Rejection and approval-timeout paths added. | D1, D5, CI-5 |
| TA-B2 absolute deadline | **Accepted.** `deadline_at` and `next_poll_at`, with a `NextStep`-driven wait loop. SP-3 forces continue-as-new mid-wait. | D11, SP-3 |
| TA-B3 retried external calls | **Accepted.** Actions and tokens are bound to the attempt. The previous attempt is voided. `contextId = run_key` lookup, with cancel as the fallback. R2 restated. | D13, R2, CI-3 |
| TA-N1 callback carrier | **Accepted as the default.** ADR-001 A.2 amended with a per-target `signal_seq`. | D35, CI-17 |
| TA-N2 Directive-driven loop | **Accepted.** | D3 |
| TA-N3 two releases | **Accepted.** | D7 |
| TA-N4 activity options | **Accepted.** | D6 |
| TA-N5 run key, model pin | **Accepted.** | D4, D16 |
| TA-N6 dedupe key | **Accepted.** | D12 |
| TA-N7 ports, ARP + A2A | **Accepted.** `ExternalAgent` is the external-only port, A2A the only adapter, ARP an A2A profile. | D8 |
| TA-N8 hash encoding | **Accepted.** | D26, CI-15 |
| TA-N9 SP-0 criterion | **Accepted.** One framework (Pydantic AI) in the bake-off. Running all three is the Technical Lead's cost call. | SP-0 |
| CTO scope note | Shape-changing items are settled in this revision. The later items are listed in §12 step 8. | §12 |

## Changelog from rev-2.1 (rev-2.2, narrow checks)

- D3-ADK: the child's own `workflow_ref`, the encode-then-check guard rule, "branches only on recorded results", confirmation injected from the database, and per-pin queues with a drain rule and a replay gate (Technical Architect).
- D37: context-aware converter scoped to `nava.agent`, header tenant with its own transaction, content-addressed storage, tenant and hash checks on load, fail closed with the failure converter, an operator path for missing blobs, no codec server (Technical Architect and Security).
- §6: `agent_payload` row. SP-0: checks (e) to (h) and the GA rule. CI-11: cross-tenant reference and failure cases. R7 restated.

## Changelog from rev-2 (rev-2.1, after round 2)

- D3-ADK: Google ADK for Go through Temporal's Go integration is the preferred loop host (founder's question on TICK-1311). Our own loop (D3) is the fallback. SP-0 decides between them.
- D37: claim-check codec for `nava.agent` payloads.
- D35: the Technical Architect's round-2 ordering rules (start at 0, cut-over seed, lock order), and the CI-17 additions.

## Changelog from rev-1

- All 9 blocking items resolved, as listed above.
- The port split is `ModelProvider` plus `ExternalAgent` (A2A only). ARP becomes an A2A profile.
- The ADR-001 A.2 amendment (D35) and the I8 rewording (D36) are added.
- Run tokens are opaque, with no renewal. SP-2 is dropped.
- Renumbered from RFC-029 / ADR-011 to RFC-030 / ADR-012.
