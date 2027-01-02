---
type: adr
id: ADR-012
title: "AI in durable workflows: a Go-native agent loop driven by NextStep, external agents over A2A (sync and async), tenant-owned models, gated writes, turn log, evals"
status: ACCEPTED
accepted: 2026-12-08 (Solution Architect verdict, TICK-1311)
date: 2026-12-08
issue: TICK-1311
rfc: docs/adr/ADR-012/rfc/RFC-030-ai-in-workflows.md (rev-2; rev-0/ and rev-1/ archived, posted on TICK-1311 as "RFC-029")
supersedes: none
amends: "ADR-001 Annex A.2 (signal target_seq, D11 here); ADR-001 I8 wording (D12 here); Epic 25 non-goal 'autonomous AI agents'"
depends-on: "ADR-011 (inbound caller identity) for doorbells; Epic 17 secrets port"
deciders: "Solution Architect (author); Technical Architect (round 1 CHANGES TA-B1..B3); Security & Multi-Tenancy Reviewer (round 1 CHANGES SEC-B1..B6); CTO (chair)"
---

# ADR-012: AI in durable workflows

**Status: ACCEPTED** on 2026-12-08 by the Solution Architect (TICK-1311), under the merge and close policy set by vknavaladi, after the comprehension Goldfish. Security approved rev-2.2 in full (commit `94a0b19a0`), and the Technical Architect confirmed every item. The founder's defaults stand (CTO ruling). History: Round 1: the Technical Architect and Security returned CHANGES, with 9 blocking items. Round 2: Security APPROVE (SEC-B1 to B6 closed); the Technical Architect closed TA-B1 to B3 and asked for the D11 ordering rules, which are now folded in. After round 2, at the founder's request, D1a (Google ADK as the preferred loop host, decided by SP-0) and its claim-check codec were added (RFC-030 rev-2.1). The narrow checks of that addition returned text fixes (Technical Architect: guards, child target, pins and drain, SP-0; Security: claim-check tenant, storage, fail-closed). They are folded in as rev-2.2, and both reviewers confirmed them. The founder confirms the autonomy rule (D8) and the I8 rewording (D12).

> **Amended by [ADR-032](ADR-032-approvals-on-tickets.md)** (ACCEPTED, 2027-01-01; not built yet). D11: the last approval of a ticket does change the ticket and its version. Approvals of AI suggestions still don't.

> **Invariants source.** [[ADR-001-platform-blueprint]] §1, I1–I9 (CTO ruling on TICK-1311).

> **Amended by [[ADR-024-workflow-builder-and-run-view]] D11:** what S38 must do when a run is stopped: stop its open child runs too, let no child start under a closed run, cancel an external agent's task, and refuse a suggestion of a stopped run.

> **Corrected by [[ADR-012-E2-a2a-retries-and-doorbell-reference]] (ACCEPTED 2026-12-25).** D4 and D5: a retry to an external agent reads its task before it sends, `run_ref` travels in a header, and doorbells are merged instead of deduplicated by task id. Agents on stock A2A software can ring with [[ADR-011-A2-doorbell-only-callers]].

> **Amended by [ADR-007-A3](ADR-007-A3-operators-create-no-ticket-sign-in.md)** (ACCEPTED, 2026-12-27). D9: an agent acts as an installed app with an account of kind `app` and never has an app key, instead of as an integration principal. Masks and cache keys are unchanged. S40 therefore waits for S20 and S91.

> **Amended by [ADR-012-A3](ADR-012-A3-one-exit-from-an-ai-step.md) (ACCEPTED 2026-12-28).** A workflow stays at an AI step until the agent has finished and a person has decided, and leaves once: by `next`, `on_rejected`, `on_timeout` or `on_error`. There is no `on_suggested`. D4: `on_needs_input` is refused at publish until S43 settles it. D10: who sees an AI run follows three levels, and only a reader from whom no mask hides anything sees how it went.

> **Amended by [ADR-012-A4](ADR-012-A4-ai-accuracy-check.md) (ACCEPTED 2026-12-31).** D8: `apply` waits for S45, and the first AI triage only suggests. D10: a real model must pass an accuracy test before AI steps can be published. D7: no decision models for now.

> **Erratum [ADR-012-E5](ADR-012-E5-deadlines-and-retry-spacing.md) (ACCEPTED 2026-12-26).** D1, D3 and D4: a wait ends at a stored moment, retries to an external agent are 35 s apart, a failed poll doesn't end a run, and publishing opens only after a check of the workers.

> **Erratum [ADR-012-E3](ADR-012-E3-run-token-carries-tenant.md) (ACCEPTED 2026-12-25).** D6: the run token carries its tenant id, so the `agent_run_token` lookup policy isn't needed.

> **Erratum [ADR-012-E4](ADR-012-E4-agent-plain-ids-and-adk-ceiling.md) (ACCEPTED 2026-12-26).** D1a: SP-0 chose ADK. The child's start input, signals and result stay plain, the result is the run id only, and a run is addressed as `nava.agent:<agent_run.id>`. R7: the ADK version ceiling.

> **Erratum [ADR-012-E10](ADR-012-E10-hidden-ai-step-no-decider.md) (ACCEPTED 2027-01-01).** Nobody gets or decides an AI suggestion whose AI step or run is hidden from them.

> **Erratum [ADR-012-E9](ADR-012-E9-ai-run-of-a-retried-run.md) (ACCEPTED 2027-01-01).** D10: the AI run view hides the AI step of a retried run from everyone from whom a choice in the workflow is hidden.

> **Erratum [ADR-012-E6](ADR-012-E6-one-key-per-agent-run.md) (ACCEPTED 2026-12-26).** D1a and D10: stored agent text and the turn log are hashed with a secret key, one per run, which is deleted with the text.

> **Erratum [ADR-012-E8](ADR-012-E8-ai-settings-before-every-call.md) (ACCEPTED 2027-01-01).** D7: whether AI is on, and its region, are checked before every model call, not once per run.

## In plain words

- **What changes:** AI can work in any workflow. It can sort a ticket, choose a path, draft a reply, or run an *agent*: a program that reads the ticket, looks things up, asks a person and takes actions. The agent is either our own or an enterprise's own agent system, reached over *A2A*, an open standard for agents talking to each other. Each tenant can use its own AI model.
- **Why:** the founder asked for AI in workflows with no artificial limits (TICK-1311, 2026-12-08).
- **What you'll see when it's done:** an incident's workflow sets category and priority by AI and asks a manager before escalating. If the manager rejects the escalation, the AI is told and does not escalate. Another workflow hands the incident to a customer's own agent, which answers an hour later. A crash never repeats an action. An admin can open a timeline of everything each AI step read, said, did and cost.
- **Codes used below:** I1–I9 = ADR-001 invariants. A.2 = ADR-001's Temporal annex. D27 = ADR-011's rule for callers without a login. RFC D*n* = decision numbers in RFC-030 rev-2, which holds the detail.

## Decision

| # | Decision (RFC rows) |
|---|---|
| **D1 · engine** | Temporal plus the Go interpreter is the only durable engine. Four AI step types (`ai_classify`, `ai_decide`, `ai_draft`, `agent`) are added to `nava.workflow/v1`. The agent loop is driven by `NextStep` Directives (`agent_turn`, `agent_tool`, `agent_apply`, `agent_wait`, `ext_start`, `ext_poll`, `ext_continue`, `ext_cancel`). Workflow code never branches on AI content. Histories hold ids and enums only. The rollout takes two releases: new kinds first, publishing second. No framework's persistence or Temporal integration is used. (RFC D1–D3, D6, D7) |
| **D1a · loop host** | **Preferred: Google ADK for Go through Temporal's official Go integration (`go.temporal.io/googleadk`).** An `agent` step starts a child workflow `nava.agent` with its own `workflow_ref`, so the relay signals the child directly, and the child returns only ids and an outcome enum to the parent. Our worker guards wrap it unchanged. The record-data guard checks each value **after claim-check encoding**: references only, no exemption, and an encoding error is a denial. ADK's loop branches only on recorded activity results. Model calls go through `ModelProvider`, and tools are our tool-executor activities. Approvals are read from the database by an activity and injected into ADK inside the workflow. Each ADK and plugin **pin** runs on its own task queue `nava-agent-<pin>` (one D9 entry per live pin). A pin bump is replay-gated in CI. Old-pin workers drain for up to 30 days, after which leftover runs are failed loudly, never moved. **Claim-check:** a context-aware converter, scoped to `nava.agent`, stores payloads content-addressed in `agent_payload`. The tenant comes from the verified header only. Loads check tenant and hash. Every error fails closed, error messages are claim-checked too, and no codec server exists. **SP-0 decides** between ADK and the fallback, our own `NextStep`-driven loop (D1), using fixed criteria including a GA rule (RFC-030 §10). Every decision outside the loop host is the same for both. (RFC D3-ADK, D3, D37) |
| **D2 · keys** | `agent_run` has `UNIQUE (tenant_id, run_key = wf:<id>:<step>)` with insert-or-get. Turns are insert-or-get on `(run_id, turn_no)`. Writes use `wf:<id>:<step>:<call_no>`. A crash can repeat one model or external call and never a write. (D4) |
| **D3 · signals wake, rows decide** | Each AI step has one signal id. Approve, reject, callback and poll change rows. `NextStep` decides from the rows: continue, reject back to the model, wait, or exit. `approval_timeout` takes `on_timeout`. (D5) |
| **D4 · external agents** | The `ExternalAgent` port has one adapter, **A2A v1.x**. Our "ARP" contract is an A2A profile. `agent_registration` is per tenant, versioned and pinned. **Sync** mode is one bounded call. **Async** mode runs a `NextStep` wait loop with `deadline_at` (≤ 30 d) and `next_poll_at` (1 to 15 min backoff). A2A `input-required` maps to `on_needs_input` *(refused at publish until S43 settles it: ADR-012-A3 P14)*, and the deadline sends a cancel. Attempts are tracked: a new attempt voids the old attempt's staged actions and token. (D8–D11, D13) |
| **D5 · doorbell, then poll** | A push notification goes through ADR-011 `nava-inbound`, with an endpoint-unique credential and the tenant taken from the binding. It carries an opaque `run_ref` and only makes a poll due. The result always comes from our own `GetTask` call. Agents with no D27 scheme are poll-only. Only terminal and `input-required` states write an outbox row, deduplicated on `(registration, task, input_round)`. (D12) |
| **D6 · run tokens and tools** | External agents get an **opaque, platform-minted run token**, stored hashed and bound to tenant, run, attempt, subject record and tools. It is checked on every call, has no renewal, and dies with the run or the attempt. Builtin and external agents share one tool executor behind one authorization layer: REST now, MCP later. External write tools only stage actions. (D14, D15) |
| **D7 · models** | The `ModelProvider` port is OpenAI-compatible first, then Azure OpenAI and Bedrock. `ai_model_config` is per tenant and versioned, with roles, and each run pins its resolved version. Every tenant-entered URL goes through the egress guard in public-only mode. Private links are operator-set and owned by one tenant. There is no silent fallback. Opt-in and residency are checked per run *(ADR-012-E8: before every model call)*. (D16, D17) |
| **D8 · writes and autonomy** | Every AI output is checked in Go: schema, `apply.fields`, `apply.actions`, entity schema, confidence. Autonomy is `suggest` (the default), `apply` or `act`, set per step by a tenant admin and audited *(ADR-012-A4: only `suggest` until S45)*. Actions that can carry data to another reader always need approval. Runs carry a subject scope. Approvers need the right themselves. AI can never change access rules, roles, AI settings, registrations, model configs, definitions, evals, feedback or thresholds. All writes go through the pipeline as source `AI` with I9 causation. (D18–D23) |
| **D9 · identity** | Builtin agents act as a tenant-scoped integration principal with a role in the tenant's access rules. Masks apply before any model or agent sees data. Caches are keyed by `(tenant_id, run_id)`. (D24, D25) |
| **D10 · history, audit, evals** | `agent_turn` is an append-only turn log with a hash chain (`SHA-256(prev ‖ JCS(turn))`). Text retention is per tenant: 30 days by default, 0 allowed. Audit entries carry the chain head and pinned versions. The **AI run view** shows full text only to readers whose read set ⊇ the agent's *(ADR-012-A3: only to readers from whom no mask hides anything)*. OTel spans carry no text, and metrics carry no tenant label. Agent versions are immutable. The eval gate (with a mandatory injection set) blocks publish *(ADR-012-A4: triage also needs a passed test with a real model)*. Shadow runs and feedback calibrate thresholds, which may only rise automatically. (D26–D33) |
| **D11 · amends ADR-001 A.2** | `workflow_ref.signal_seq` is the per-target sequence for **every** signal producer, record writes included, so FIFO holds on one sequence. A start takes `target_seq = 0`. The migration seeds `signal_seq = records.version` for open runs. During cut-over, record-write producers take `greatest(signal_seq + 1, records.version)`. Locks go record row first, then `workflow_ref` rows by ascending id. AI callbacks and approvals never touch the ticket row or its `version`. (D35) |
| **D12 · amends ADR-001 I8 wording** | "AI is advisory" becomes: "AI reaches data only through the API or tool surface with a scoped token, and changes data only within the autonomy a tenant admin sets for that step, through the write pipeline, recorded". (D36) |
| **Bounds** | Per step: 50 turns, 100 tool calls, 32k in / 4k out tokens per turn, 120 s per call, 30 d async, `max_cost`. Per tenant: concurrency caps and per-endpoint breakers. At most 10 AI steps per definition. (D34) |

## Context it rests on

- Desk checks (unverified until SP-0 and SP-6): Pydantic AI, LangGraph and Mastra integrate with Temporal by becoming a second workflow engine. A2A v1.0 (Linux Foundation) has sync calls, tasks, `input-required`, optional push and version negotiation.
- ADR-011 already provides the inbound edge, endpoint-unique credentials and the correlation hand-off that D5 uses.
- Interpreter facts (`internal/workflow/interp/workflow.go`): one relative timer per `wait_signal`, continue-as-new only between `NextStep`s, unknown kinds fail the run, and activities run 10 s with 10 attempts. These shaped D1, D3 and D4.

## Consequences

- New tenant tables, all with RLS and FORCE and tenant-leading keys: `ai_model_config`, `tenant_ai_settings`, `agent_version`, `agent_registration`, `agent_run`, `agent_run_token`, `agent_turn`, `agent_action`, `ai_suggestion`, `agent_feedback`, `agent_payload` (content-addressed, PK `(tenant_id, sha256)`), and `eval_set` / `eval_case` / `eval_run` / `eval_result`. `workflow_ref` gains `signal_seq`. One new allow-listed lookup policy (`agent_run_token`), and no new role.
- New activity types go into the D9 allow-list golden file. Task queues are unchanged (`nava-tq`), so RS5 costs nothing.
- Spikes (`Design spike`): SP-0 (ADK host against our own loop; criteria in RFC-030 §10), SP-3 (crash, continue-as-new, rollout) and SP-6 (A2A) need no slot. SP-1 and SP-5 (real models) need a CPU slot.
- `act` does not ship before CI-7 and the eval gate. The MCP transport, shadow runs, tenant eval sets, Azure and Bedrock, private links and the cost-cap UI ship later without changing the data model.
- **Handbook:** the Technical Lead adds an ADR-012 page and updates the workflow, interpreter and security pages.

## API test scenarios

| Operation | Scenarios |
|---|---|
| `POST/PUT /api/v1/ai/models`, `/agents`, `/agent-registrations` (versioned) | 201 or 200. 400/422 for an invalid schema, a private or metadata URL, or `apply.*` out of scope. 412 on a stale `If-Match`. An idempotent replay writes once. Invalid input writes nothing. Another tenant's id gets 404. An AI principal gets 403 (D8 never-list). |
| `POST /api/v1/ai/suggestions/{id}:accept` / `:reject` | 200 and one outbox signal. 403 when the approver lacks the right, with no signal. 409 if already decided. A replay writes once. Cross-tenant gets 404. |
| Tool surface `/api/v1/agent-tools/*` (run token) | 200 within scope. 401 for an unknown, closed, old-attempt or wrong-tenant token. 403 for a tool not granted or a target outside the subject. A user JWT gets 401. A run token on `/api/v1/records` gets 401. A staged write is idempotent on its key. |
| `POST /in/v1/{endpoint_id}` doorbell | As in ADR-011 (202, 200 duplicate, uniform 401, 413, 429), plus CI-12: a foreign `run_ref` applies nothing, and a payload that differs from `GetTask` is ignored. |
| `GET /api/v1/ai/runs/{id}` (run view) | *(Replaced by ADR-012-A3 P11.)* 200 with everything for a reader from whom no mask hides anything; 200 with `outcome_hidden: true` and no outcome, hashes or counts for one who can only see that the step was reached; otherwise 404. Cross-tenant gets 404. |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| R1 | Confidence uncalibrated at start *(ADR-012-A4: nothing acts on it before S45)* | Solution Architect | Accept rate < 70 % after 200 cases |
| R2 | A crash repeats one model or external call; staged writes voided | Technical Lead | Rerun metric > 1 % |
| R3 | External agents' internals unverifiable | Security reviewer | A tenant needs a certified remote trace |
| R4 | Injection can steer an `act` agent within its subject and non-leaving actions | Security reviewer | Any CI-7 failure |
| R5 | A leaked run token works until its run closes (≤ 30 d), limited to subject, tools and attempt | Security reviewer | Any token leak; then sender-constrained tokens |
| R6 | A2A spec drift | Technical Lead | Next A2A major |
| R7 | ADK pin bumps are workflow definition changes: a per-pin queue, a D9 policy PR, a replay gate and a drain of up to 30 days (every bump counts as minor while a module is `v0.x`). With the fallback, we maintain our own loop. **The ceiling ([E4](ADR-012-E4-agent-plain-ids-and-adk-ceiling.md)):** the integration caps ADK: `googleadk v1.0.0` builds only with `adk/v2` ≤ v2.8.0. If a security advisory hits an ADK package we import and no compatible integration release exists within the advisory's fix window, we switch to the D3 loop (`loophost` from SP-0). | Technical Lead | Each ADK pin bump; SP-0 result |
| R8 | Poll-only agents complete up to 15 min late | Solution Architect | A tenant needs faster completion |

## Rejected options

| Option | Why |
|---|---|
| Framework Temporal integrations in Python or TypeScript (Pydantic AI, LangGraph, Mastra) | A second workflow engine in `nava`, worker certificates for AI processes, text in history |
| Framework runtime as our default agent | Mid-run approvals and per-call audit need the engine to see each call |
| Our own protocol beside A2A | A2A covers sync, async, push, poll, input and cancel |
| Callback payload as the result; a new definer resolver for callbacks | A forged callback would pick the answer; ADR-011 already decides inbound identity |
| Keycloak token exchange for run tokens | No per-run claims and no revocation |
| Callbacks that bump the ticket `version` | 412s on users' saves and spurious wakes (replaced by D11) |
| Tenant agent code in our platform | Deferred to the Epic 14 sandbox |

**Dissent:** none recorded. Every blocking item was accepted, with no counter-argument.

## Competitive Gate (ADR-008)

**Result:** PASS
1. **Axis moved:** X2 (change cost). Adding AI to a workflow, swapping the model, or plugging in a customer's own agent becomes tenant configuration: one step in the definition plus one registration, with zero code and zero DDL. Today it is not possible at all.
2. **Pain points:**
   - Avoids CP-SF-04 and CP-SN-01 (AI sold as a per-seat add-on tier): tenants bring their own model and pay their own provider.
   - Avoids CP-FW-04 (audit and approvals locked to higher tiers): the turn log, the approvals and the run view are part of the step itself.
   - Avoids CP-SF-06 (permissions broadened across tenants): run tokens, doorbells and masks are tenant-bound (D5, D6, D9), proven by CI-6, CI-12, CI-13 and CI-16.
   - Risks repeating none: the bounds are published, the same at every tier, and refused with typed errors.
3. **Measured by:** CI-1 to CI-17 (planned), spikes SP-0, SP-1, SP-3, SP-5 and SP-6 (planned).
4. **Parity:** I1–I7 and I9 are unchanged. I8 is reworded by D12 and must be confirmed by the founder. A.2 is amended by D11, which strengthens it: no write without a user token can touch a ticket's version.
