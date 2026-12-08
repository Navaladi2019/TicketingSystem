---
type: rfc
id: RFC-029
title: AI in durable workflows - agent steps, external agents (sync, async, A2A), own models, evals and audit
status: Draft rev-1 (widened scope, for round-1 critique)
date: 2026-12-08
issue: TICK-1311
target-adr: ADR-011 (assumed next free number)
supersedes: RFC-029 rev-0 (attached earlier on TICK-1311)
author: Solution Architect
---

# RFC-029 rev-1: AI in durable workflows

> **Invariants.** ADR-001 I1–I9 is the binding list (CTO ruling on TICK-1311, Q5 closed).
> **Numbering.** RFC-029 / ADR-011 assumed (highest in repo: RFC-028, ADR-010).

**What changes:** AI can work anywhere in a workflow. A step can classify, summarize or draft text, or run a full agent that reads the ticket, uses tools, asks a person and acts. The agent can be ours, written in Go and running on the tenant's own model, or an enterprise's own agent system connected over HTTPS or the open Agent2Agent (A2A) standard. That agent can answer at once or report back hours later. Every AI step leaves a full, readable history. Each agent version is tested before it goes live.
**Why:** the founder's requirement of 2026-12-08, widened on TICK-1311: the issue's ten points are a minimum, not a limit.
**What you'll see when it's done:** an incident is created and its workflow starts. An agent suggests category and priority, applies them because it is confident, and adds a comment. It then asks a manager to approve an escalation, waits, and carries on after the approval. A second workflow hands the same incident to an enterprise's own agent over A2A, which answers an hour later. Killing a worker at any point changes nothing: no answer is applied twice and no model is called again on replay. Finally, an admin opens the **AI run view** and sees each step: what the agent read, what it said, what it did, what it cost, and who approved it.
**Codes used below:** I1–I9 = ADR-001 invariants. D9 = Temporal workload allow-list (ADR-001-A1). R1 = histories hold references only. ARP = our Agent Run Protocol. A2A = the open Agent2Agent protocol. MCP = Model Context Protocol. SP-n = spikes, CI-n = acceptance tests, Q-n = open questions.

## 1. Summary

- **Temporal plus our Go interpreter stay the only durable engine.** No framework's persistence, checkpointer or Temporal integration is used. Model calls, tool calls and external-agent calls run only in activities. Histories carry references and enums, never text.
- **No agent framework is required.** The default agent is a **Go-native loop inside the interpreter**: one activity per model turn, one per tool call. Approvals and waits are ordinary `wait_signal` steps. Pydantic AI, LangGraph and Mastra integrate with Temporal by becoming a second workflow engine. We reject that (§3), and the SP-0 bake-off must confirm the choice.
- **One port, `AgentRunner`, four adapters:** `builtin` (Go loop), `arp-http` (our contract), `a2a` (A2A v1.x), each external one in **sync or async** mode. Enterprises register configuration, never code in our process. We expose our tools to external agents over **MCP and REST** with a per-run, tenant-scoped token.
- **One model port, `ModelProvider`**: an OpenAI-compatible adapter first (vLLM, Ollama, gateways, OpenAI), then Azure OpenAI and Bedrock. Each tenant registers its **own** models and maps them to roles. No silent fallback to another provider.
- **Autonomy is per step, set by a tenant admin:** `suggest`, `apply above threshold`, or `act with approved write tools`. Every write, from our agent or theirs, goes through the one write pipeline as source `AI`, with an idempotency key per action, the agent role's ACLs and a schema check.
- **Everything is recorded and tested:** an append-only turn log per run, an AI run view, OpenTelemetry GenAI spans holding references only, per-tenant cost, and versioned agents gated by evals, shadow runs and production feedback.
- **The founder accepts:** bounded autonomy up to `act` (§9). A crash can repeat at most one model or agent call, never a write. External agents' internals are "reported", not verified. Q1–Q6 defaults are in §13.

## 2. Decisions

### A. Engine and step kinds

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1** | `nava.workflow/v1` gains, additively, four AI step types that share one runtime path: `ai_classify` (label/extract into declared fields), `ai_decide` (picks one of the step's literal out-edges), `ai_draft` (drafts a comment, reply or summary into a draft slot a person sends) and `agent` (tool-using, multi-turn). Common fields: `agent` (agent version or registration ref), `autonomy`, `threshold`, `budget`, `apply.fields` / `apply.actions`. Out-edges: `next`, `on_suggested`, `on_needs_input`, `on_error`; `ai_decide` uses `cases[].next` + `default`. | AI anywhere in a workflow without a new expression language. Old definitions and histories are untouched: new `Directive.Kind`s are reached only by new definitions. |
| **D2** | **Temporal is the single durable engine.** Frameworks may run only in plain, in-process mode behind ARP, never their Temporal or persistence integrations. | Two engines owning one run. A second language for deterministic code. Worker certificates for AI processes (ADR-001 A.2). Text in histories (R1). |
| **D3** | **Builtin agent loop lives in the interpreter** (rev-0 option F, now the default). Per turn: `AgentTurn` activity (load turn log, call `ModelProvider`, append `agent_turn` row, return `TurnOutcome{kind, run_id, turn_no, calls[]{call_no, tool, policy}}`; tool names and policy enums only, arguments stay in the DB). Then per call: read tools run in `AgentToolCall`; write tools follow D14. Continue-as-new happens only between turns, carrying `{run_id, turn_no}`. | Durable, resumable long agents. Approvals mid-run. Each call is visible to audit. Replay never calls the model. |
| **D4** | Every AI activity is idempotent on its key: `AgentTurn` on `(run_id, turn_no)`, `AgentToolCall` and `ApplyAgentAction` on `wf:<id>:<step>:<call_no>`, external start on `run_key = wf:<id>:<step>`. A completed row is returned without calling out. | I7. The window left is a crash between the external answer and the row commit: at most one repeated call per crash (R2). |

### B. External agents

| # | Decision | Why / what it prevents |
|---|---|---|
| **D5** | `AgentRunner` is a core-owned port with adapters `builtin`, `arp-http`, `a2a` (packages `internal/agent/builtin`, `internal/agent/arp`, `internal/agent/a2a`). A step names an agent version (builtin) or an `agent_registration` version (external). A tenant admin can switch a step between them. | Lock-in to one framework or protocol. Enterprises using their own orchestration. |
| **D6** | **`agent_registration`** (per tenant, versioned, immutable once published): adapter, endpoint, auth credential reference (secrets port: API key, OAuth client credentials or mTLS), agent card (input/output schema, skills), mode `sync` or `async`, allowed tools, allowed `apply.fields` / `apply.actions`, max autonomy, budgets. For A2A the agent card is fetched and pinned at registration; a changed card means a new version. | Configuration, not code (I8). A silent change to the remote agent's contract. |
| **D7** | **Sync mode:** one `ExternalAgentCall` activity, `StartToCloseTimeout` ≤ the registration's call timeout (platform ceiling 120 s), heartbeat every 15 s. The result is stored in `agent_run`, then it passes the D13 gates. | Simple agents answer within one call. |
| **D8** | **Async mode:** `ExternalAgentStart` (A2A `SendMessage` creating a task, or ARP `POST /runs`; stores the remote task id) → the interpreter waits in `wait_signal` on `agent:<run_id>` with the step timeout (≤ 30 d, the existing ceiling). Completion arrives by **push** or by **poll**: | Long external runs without blocking a worker. |
| | • **Push:** the remote calls `POST /api/v1/agent-callbacks/{registration_id}`, authenticated per registration (A2A push-notification auth, or HMAC or mTLS for ARP). The handler **never signals Temporal**. It writes the completion through the pipeline (`agent_run` row + outbox signal row, D22's normal producer path), deduplicated on `(registration_id, remote task id, state)`. | ADR-001 I6: the outbox stays the only way into a workflow. Forged or replayed callbacks. |
| | • **Poll:** for agents without push, or as the fallback when a callback is lost, the interpreter runs `ExternalAgentPoll` (A2A `GetTask`) on a durable timer with backoff (1 min → 15 min cap) until a terminal state or the step timeout. | A lost callback stalling a run forever. |
| | • **Cancel:** on step timeout or workflow cancel, `ExternalAgentCancel` (A2A `CancelTask`), best effort, recorded. | Orphaned remote work. |
| | • **Input required:** an A2A task in `input-required` state maps to `on_needs_input`. A person's answer (an API write) is sent back with `ExternalAgentContinue` on the same task. | Human-in-the-loop for external agents. |
| **D9a** | **We expose our tools to external agents** over an **MCP server** and REST, both in `nava-core`, behind the same authorization layer (I5). Tools are the platform allow-list (read record, list related, search knowledge, propose action). Write tools only **stage** actions under the run (D14); they never write directly. | Their orchestrator using our data without custom glue, while writes stay gated. |
| **D10** | **Per-run token for external agents:** a short-lived access token (TTL ≤ 15 min), audience `nava-agent-tools`, bound to tenant, agent principal, run id and the registration's allowed tools. While the run is open, the external agent renews it at `POST /api/v1/agent-runs/{id}/token` with its registration credential; renewal is refused after the run closes. | A leaked token being useful for long. Async runs outliving a token. How Keycloak issues and downscopes this is SP-2. |

### C. Models (bring your own)

| # | Decision | Why / what it prevents |
|---|---|---|
| **D11** | `ModelProvider` port: chat with tools, JSON Schema output, cancellation, usage. Adapters: **OpenAI-compatible first**, then Azure OpenAI and AWS Bedrock; Anthropic and Vertex as needed. `ai_model_config` (per tenant): adapter, endpoint, model, credential ref, declared capabilities, rate limit, timeout, cost rates, residency label. Agents name **roles** (`default`, `fast`, `drafting`); the tenant maps roles to models. | Enterprises using their own LLM. Platform agents running unchanged on each tenant's model. |
| **D12** | **Reachability:** a tenant-entered endpoint (model or external agent) goes through the egress guard in `EgressPublicOnly` mode, with no redirects and DNS checked per connection. A private endpoint (private link, VPN) is set by operators in installation configuration, never by a tenant. On-premise installations configure models as installation settings. No silent fallback: an unreachable model sends the step to `on_error` or, if configured, drops it to `suggest`. A tenant may list an explicit fallback model; using it is audited. Hosted models we provide need `tenant_ai_settings.hosted_opt_in`; a tenant-owned endpoint is the tenant's own choice. | SSRF through a tenant URL. Data going to a provider the tenant did not choose. |

### D. Writes and autonomy

| # | Decision | Why / what it prevents |
|---|---|---|
| **D13** | **Gates on every AI output (builtin or external), checked in Go:** JSON Schema of the step output; proposed fields ⊆ `apply.fields`; actions ⊆ `apply.actions` ∩ registration-allowed actions; values valid for the entity schema; confidence ∈ [0,1]. If the output fails → `on_error`, nothing written. Below `threshold` → `ai_suggestion` row, `on_suggested`. | Trusting LLM or remote output without validation and a confidence gate. |
| **D14** | **Write tools and actions** (update fields, comment, create or link a related record, request approval, start a sub-workflow through a record write, call a tenant connector): each has a policy, `auto`, `auto_above_threshold` or `needs_approval`, capped by the step's `autonomy`. `auto` → `ApplyAgentAction` at once (the agent sees the result). `needs_approval` → `ai_suggestion` row, then `wait_signal`; accepting it is an API write whose outbox row signals the run. Every write: pipeline, source `AI`, causation depth + 1 (I9), key `wf:<id>:<step>:<call_no>`, under the agent principal's ACLs. | Agents acting, not just suggesting, without bypassing the pipeline, ACLs, idempotency or I9. |
| **D15** | **Autonomy levels** per step, set by a tenant admin and audited: `suggest` (nothing applied), `apply` (declared fields applied above threshold), `act` (approved write tools per D14). The default for a new step is `suggest` (Q2, assumed). Platform ceiling: no AI action may change access rules, roles, AI settings, agent registrations or workflow definitions. An AI may draft a definition; only a person publishes. | Self-escalation by an agent. |

### E. Identity and isolation

| # | Decision | Why / what it prevents |
|---|---|---|
| **D16** | Every agent, builtin or external, acts as a **tenant-scoped agent principal** whose rights are a role in the tenant's access rules (ADR-010). Masks apply on every read before any model or external agent sees data. Tenant comes only through `tenant_identity_binding` (I2). | Platform identity in AI paths. Masked fields reaching a model. |
| **D17** | Builtin model context and caches are keyed by `(tenant_id, run_id)`. No cross-run or cross-tenant prompt cache. Hosted models use a per-tenant credential. | Cross-tenant leakage through caches. |

### F. State history, audit and tracking

| # | Decision | Why / what it prevents |
|---|---|---|
| **D18** | **Turn log:** `agent_turn(tenant_id, run_id, turn_no, ...)` is append-only and holds the masked messages sent, the reply, tool calls with arguments and results, tokens, latency and cost. For external agents: every request and response we exchanged, and every call they made to our tools. Their own trace, if sent, is stored flagged `reported`. | Resume, debugging, the AI run view and evals all read one record. |
| **D19** | **Versioned agents:** a builtin agent version (prompt template, model role, tools, output schema, parameters) is immutable once published, like a definition version. A run pins its agent and registration version. | "Why did it say that?" answerable later. In-flight runs unaffected by edits. |
| **D20** | **Audit:** each AI write's audit entry has source `AI`, `run_id`, agent or registration version, gate fired, approver (if any) and the **hash of the turn log up to that point**. Turn text has per-tenant retention (default 30 d, Q3). Hashes and metadata stay for the audit retention, so the chain still verifies after the text expires. | Tamper evidence without copying prompts into the audit chain. |
| **D21** | **AI run view** (API + UI): per workflow run, a timeline of every AI step showing inputs (masked), turns, tool calls, actions, gates, confidence, cost, approvals, and the outcome (applied, suggested, accepted, edited, rejected, reverted). It links to the record's audit history. Revert is a normal pipeline write, source `user`, referencing the AI action. Readers: tenant admins and users with the `ai.runs.read` permission; operators see metadata only (no text). | The founder's "what happened" view. |
| **D22** | **Tracking:** OpenTelemetry spans per AI step, turn and external call, following the GenAI semantic conventions where they fit (that spec is still experimental, SP-0 verifies it). Spans carry ids, model, tokens, latency and outcome, never text. Prometheus metrics are labelled by agent and model, not by tenant; per-tenant usage comes from the DB. Per-tenant monthly cost cap. No external LLM-ops product in v1 (Langfuse self-hosted is possible later, as a business call). | Prompt text leaking into operator tooling. Metric cardinality blow-up. |

### G. Evals

| # | Decision | Why / what it prevents |
|---|---|---|
| **D23** | **Eval gate:** each agent version and each external registration version runs its eval set (`eval_set`, `eval_case`, `eval_run`, `eval_result`) before publish, scored by exact match, schema-valid rate, a rubric (an LLM judge may be a signal, never the only gate), cost and latency. **The prompt-injection suite is a mandatory eval set.** Failing blocks publishing (Q5, assumed). The pair (agent version, model) is qualified once, so a tenant's own model must pass too. | Weak models or prompt regressions going live quietly. |
| **D24** | **Shadow runs:** a candidate version runs beside the current one in `suggest` mode on live traffic; an admin promotes it after comparing. **Production feedback:** each accept, edit, reject or revert is a labelled case (`agent_feedback`). Accuracy per agent and model is tracked, with an alert below its floor. The confidence threshold is calibrated from real accept rates. Drift on an external agent drops it to `suggest` automatically. | Uncalibrated confidence (rev-0 R1). Remote agents changing without notice. |
| **D25** | Eval data stays inside its tenant. Platform agents ship synthetic eval sets in the repo, which CI runs against a fake model. Tenants can author their own sets (Q4, assumed yes). | Cross-tenant data use. |

### H. Bounds

| # | Decision | Why / what it prevents |
|---|---|---|
| **D26** | Per step: `max_turns`, `max_tool_calls`, `max_input_tokens`, `max_output_tokens`, `timeout`, `max_cost`, each under platform ceilings (initial: 50 turns, 100 tool calls, 32k in / 4k out per turn, 120 s per call, 30 d per async step). Per tenant: concurrency cap on model and external calls, and a circuit breaker per endpoint. Per definition: at most 10 AI steps. AI writes carry causation (I9), so AI-triggered cascades stop at the platform depth limit. | Runaway cost, one slow tenant endpoint starving others, cascades. |

## 3. Context: frameworks and protocols (desk-checked 2026-12-08, unverified until SP-0 / SP-6)

| Thing | Claim | Fit |
|---|---|---|
| Pydantic AI | Temporal durability: the agent becomes a Temporal workflow and each model or tool call an activity; the `TemporalAgent` wrapper is deprecated in favour of a durability capability. | Rejected as the engine (D2). Usable in plain mode behind ARP by an enterprise. |
| LangGraph | Temporal's official `temporalio.contrib.langgraph` (public preview): the graph becomes a workflow, nodes become activities. | Same. |
| Mastra | `@mastra/temporal`: steps become activities. Its docs call it experimental. | Same. |
| A2A | v1.0 (reported March 2026, 1.0.1 patch), hosted by the Linux Foundation. Bindings: JSON-RPC 2.0, gRPC, HTTP+JSON. Tasks have states (incl. `input-required`). Push notifications are optional. Version negotiation through the `A2A-Version` header. | Adopted as an adapter (D5, D8). Exact version pinned after SP-6. |
| MCP | The standard way to give an agent tools. | Adopted for our tool surface (D9a). Spec version pinned after SP-6. |

What every framework adds over our engine is the tool loop and provider plumbing. Durability, waits, tenancy and audit are ours either way. Hence D3.

## 4. Options considered

| Option | Result | Reason |
|---|---|---|
| **Go-native loop in the interpreter + external agents through the `AgentRunner` port (chosen)** | Default | One engine. Every call is visible to audit and approval. No new language in the durable path. Cost: we maintain the loop (estimate: a few hundred lines, SP-0 measures it). |
| Framework runtime service behind ARP as the default (rev-0) | Demoted to "an enterprise may do this" | Approvals mid-run and per-call audit need the engine to see each call. A black-box runtime hides them. |
| Framework Temporal integrations (Pydantic AI, LangGraph, Mastra) | Rejected | Second workflow engine in `nava`. Worker certificates for AI processes (A.2). Guards re-implemented in Python or TypeScript. Text in histories (R1). Preview or experimental status. |
| Framework's own persistence (LangGraph checkpointer, Mastra workflows) | Rejected | Two sources of truth on a crash. |
| External agent signals our workflow directly | Rejected | Breaks I6. The callback goes through the pipeline and outbox instead (D8). |
| External agent writes through our API directly | Rejected | Bypasses D13 gates and autonomy. Write tools stage actions only (D9a). |
| Tenant agent code inside our platform | Deferred to Epic 14 sandbox | No sandbox yet. Trigger: Epic 14 delivered and a tenant asks. |

## 5. Mechanics

### 5.1 Builtin agent with an approval mid-run

```mermaid
sequenceDiagram
  participant W as Interpreter (workflow code)
  participant T as AgentTurn activity
  participant M as Tenant model (ModelProvider)
  participant C as AgentToolCall / ApplyAgentAction
  participant P as Write pipeline + outbox
  participant H as Manager
  W->>T: run_id, turn 1
  T->>M: masked context + tools
  M-->>T: call read_record, set_priority
  T-->>W: TurnOutcome tool_calls (names, policies)
  W->>C: read_record (call 1)
  W->>C: set_priority (call 2, policy auto)
  C->>P: write source AI, key wf id step 2
  W->>T: turn 2
  T->>M: results so far
  M-->>T: call escalate (policy needs_approval)
  T-->>W: TurnOutcome needs_approval
  W->>P: ai_suggestion row (via activity)
  W->>W: wait_signal approval
  H->>P: accept suggestion (API write)
  P-->>W: outbox signal
  W->>C: escalate (call 3)
  W->>T: turn 3
  T-->>W: final, confidence 0.91
  W->>W: next step
```

### 5.2 External agent, async over A2A

```mermaid
sequenceDiagram
  participant W as Interpreter
  participant S as ExternalAgentStart
  participant E as Enterprise agent (A2A)
  participant MCP as Our MCP and REST tools
  participant CB as Callback endpoint
  participant P as Pipeline + outbox
  W->>S: run_key
  S->>E: SendMessage (run token, record ref)
  E-->>S: task id, state working
  S-->>W: started
  W->>W: wait_signal agent run, timer for poll
  E->>MCP: read record (run token, masks applied)
  E->>MCP: stage action set_category
  E->>CB: push notification, task completed
  CB->>P: agent_run completion + outbox signal
  P-->>W: signal
  W->>W: D13 gates, apply or suggest
```

## 6. Data model (all tenant tables: RLS + FORCE, `tenant_id` leading keys, I1)

| Table | Holds |
|---|---|
| `ai_model_config`, `tenant_ai_settings` | Tenant models, roles, opt-ins, cost caps |
| `agent_version` | Builtin agent configs, immutable once published |
| `agent_registration` | External agents, versioned |
| `agent_run` | One per AI step execution: pins, status, remote task id, outcome, usage, cost, turn-log hash |
| `agent_turn` | Append-only turn log (text has retention, hashes stay) |
| `agent_action` | Staged and applied actions, policy, gate, key |
| `ai_suggestion` | Pending suggestions and approvals |
| `agent_feedback` | Accept, edit, reject, revert |
| `eval_set`, `eval_case`, `eval_run`, `eval_result` | Evals per version and model |

## 7. Risks and accepted residuals

| # | Risk | Owner | Revisit trigger |
|---|---|---|---|
| R1 | Confidence starts uncalibrated until feedback accrues | Solution Architect | Accept rate below 70 % after 200 cases on any agent |
| R2 | A crash can repeat one model or external call (never a write) | Technical Lead | Rerun metric above 1 % of calls |
| R3 | External agents' internals are unverifiable; we audit only what crosses the boundary | Security reviewer | A tenant needs a certified trace |
| R4 | Prompt injection can steer an `act`-level agent within its allowed tools | Security reviewer | Any CI-7 failure; mitigation is a lower autonomy level or `needs_approval` |
| R5 | An async callback signal bumps the record `version` (A.2 producer rule), so a concurrent user edit may get 412 | Technical Architect | Measured 412 rate on AI-heavy records; alternative is a run-scoped signal target (needs an ADR-001 amendment) |
| R6 | A2A and MCP specs move; adapters pin versions | Technical Lead | Next A2A or MCP major release |
| R7 | We maintain our own agent loop | Technical Lead | SP-0 shows a framework saves real work without D2 violations |

## 8. Invariants (ADR-001)

| Inv. | Effect |
|---|---|
| I1 | All new tables are tenant tables, RLS + FORCE. |
| I2 | Agent principal and run tokens resolve through `tenant_identity_binding`. If SP-2 fails, this is an isolation gap and goes to the human; no workaround. |
| I3 | No new DB role for agents or remote parties. New tables granted from the manifest. |
| I4 | All AI writes go through the pipeline with `version`. |
| I5 | Every tool read, MCP included, goes through the one authorization layer; masks apply. |
| I6 | Model, tool and external calls only in activities. Callbacks enter through the outbox. Workflow code sees enums and ids only. |
| I7 | D4 keys. Callback dedupe. |
| I8 | AI and external agents reach data only through the API or MCP with a scoped token. Writes are gated and recorded. **Wording update needed:** "AI is advisory" becomes "AI acts only within a tenant-set autonomy level, through the pipeline, recorded". Founder confirms at sign-off. |
| I9 | AI writes carry causation; depth limit and cycle rule apply. |

## 9. Autonomy for founder sign-off

Epic 25's "no autonomous agents" non-goal is replaced by: **an agent may act up to the level a tenant admin sets for that step.** The default is `suggest`. Every action goes through ACLs, schema checks, idempotency and audit, and can be reverted. Never allowed, at any level: changing access rules, roles, AI settings, agent registrations or workflow definitions (an AI may draft a definition; a person publishes it); reaching another tenant; touching Temporal or the database directly.

## 10. Spikes (`Design spike`, before the stories)

| Spike | Question | CPU slot |
|---|---|---|
| SP-0 | Bake-off: the same sample (classify, one `needs_approval` write, worker kill) built Go-native and with Pydantic AI, LangGraph and Mastra in plain mode behind ARP. Measures glue code, guards needed, replay calls, mid-run approval, audit coverage. Also verifies the §3 claims and the OTel GenAI status. | No (fake model) |
| SP-1 | `ModelProvider` OpenAI-compatible adapter against a real local model: tools, JSON Schema output, cancellation, usage. | Yes, short |
| SP-2 | Keycloak: per-tenant agent principal and downscoped per-run token (TTL, audience, renewal), resolved through `tenant_identity_binding`. | No |
| SP-3 | Crash: kill during `AgentTurn`, `AgentToolCall`, `ApplyAgentAction` and `ExternalAgentStart`. One effect per key, replay makes no outbound call. | No |
| SP-5 | Model conformance: vLLM, Ollama, Azure OpenAI, Bedrock (tool calls, schema output, cancel). | Yes, short |
| SP-6 | A2A v1.x round trip against a reference agent: sync, async with push, async with poll, `input-required`, cancel. Plus an MCP tool call with the run token, and a forged or replayed callback refused. | No (fake model) |

## 11. Acceptance tests

| Test | What it catches |
|---|---|
| CI-1 | Publish refuses AI steps whose `apply.fields` / `apply.actions` exceed the entity schema, the agent's output schema or the registration's allowed set. |
| CI-2 | Replay of histories with each AI step type and both external modes makes zero outbound calls. |
| CI-3 | Crash cases (SP-3) as stack tests: one effect per key. |
| CI-4 | Invalid output, a field or action out of scope, confidence out of range: nothing written, `on_error`. |
| CI-5 | Below threshold and `needs_approval`: no write until accepted; acceptance signals once (outbox dedupe). |
| CI-6 | A masked field never appears in `agent_turn`, model requests, MCP responses or A2A messages. |
| CI-7 | **Adversarial (builtin and external):** ticket text tells the agent to read tenant B, use a tool it lacks, write outside `apply.*`, raise its own autonomy, or edit access rules. A fake model that obeys still achieves none of it. |
| CI-8 | Hosted model refused without opt-in. Tenant URL to a private or metadata address refused. Redirect refused. |
| CI-9 | Each budget ceiling stops the run with `failed` → `on_error`. One tenant's slow endpoint does not delay another tenant's AI step beyond its own cap. |
| CI-10 | An AI write re-triggering its workflow is stopped by I9. |
| CI-11 | No ticket or prompt text in any Temporal history or OTel span. |
| CI-12 | Async: lost callback → poll completes the run. Duplicate and forged callbacks are refused or deduplicated. Step timeout → cancel sent, `on_error`. |
| CI-13 | Run token: expired, wrong run, wrong tenant, after run close, renewal after close: all refused. |
| CI-14 | Eval gate: a version failing the injection set or scoring below current cannot be published. |
| CI-15 | Turn-log hash in the audit entry verifies, and still verifies after text retention expires. |

## 12. Delivery shape (for the Technical Lead; the plan comes after ADR acceptance)

1. Spikes SP-0, SP-2, SP-3, SP-6 (no slot); SP-1, SP-5 (slot).
2. Walking skeleton: D1 step types, D3 loop, `ModelProvider` with the OpenAI-compatible adapter, `agent_run` / `agent_turn`, fake model.
3. Identity, secrets, egress: agent principal, run tokens, `ai_model_config`, egress rules (D10–D12, D16).
4. Writes and autonomy: D13–D15, `agent_action`, `ai_suggestion`, injection suite.
5. External agents: `arp-http` and `a2a` adapters, sync and async, callbacks, poll, MCP server (D5–D9a).
6. Versions, evals, feedback, shadow (D19, D23–D25).
7. AI run view and audit, API and UI (D18, D20–D22).
8. Azure OpenAI and Bedrock adapters.

## 13. Open questions (defaults assumed so work is not blocked; the founder confirms or changes them)

| # | Question | Assumed default |
|---|---|---|
| Q1 | Bundle a local model server? | No. Tenants register their own endpoints (CTO recommendation). |
| Q2 | Default autonomy for a new AI step | `suggest` |
| Q3 | Turn-text retention | 30 days; a tenant may set 0 (metadata and hashes only) |
| Q4 | Tenant-authored eval sets in v1 | Yes |
| Q5 | Failed eval blocks publish | Yes |
| Q6 | Private-network model and agent endpoints in v1 | No. Public HTTPS + on-premise first; private link per customer later (operator effort). |
| Q7 | Provider order after OpenAI-compatible | Azure OpenAI, then Bedrock |

## Changelog from rev-0

- The default agent moves from a framework runtime behind ARP to a Go-native loop in the interpreter (D3). Frameworks are optional, behind ARP.
- Read-only tools replaced by write tools with policies and autonomy levels (D13–D15).
- The 120 s cap becomes a per-call ceiling. Long agents are multi-turn and resumable.
- New: step kinds (D1), external agents in sync and async mode over ARP and A2A, callbacks through the outbox, polling, cancel, `input-required` (D5–D10), MCP tool surface (D9a), bring-your-own models (D11–D12), turn log, versions, AI run view, tracking (D18–D22), evals (D23–D25), bounds (D26).
- Q4 and Q5 of rev-0 closed by the CTO. Spikes SP-5 and SP-6 added.

Sources (read 2026-12-08): pydantic.dev durable_execution/temporal; docs.temporal.io LangGraph integration; mastra.ai Temporal guide; linuxfoundation.org A2A one-year press release; aaif.io A2A v1.0 builder's guide.
