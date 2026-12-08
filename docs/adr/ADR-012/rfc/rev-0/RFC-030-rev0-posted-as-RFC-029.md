---
type: rfc
id: RFC-029
title: AI agent steps in durable workflows (LangGraph, Mastra, Pydantic AI)
status: Draft (round 0, for critique)
date: 2026-12-08
issue: TICK-1311
target-adr: ADR-011 (assumed next free number)
author: Solution Architect
---

# RFC-029: AI agent steps in durable workflows

> **Invariants note.** The issue has no project, so I could not load the project description's "eight architectural invariants". This RFC checks against **ADR-001 I1–I9** (nine invariants, `docs/adr/ADR-001-platform-blueprint.md` §1), the closest binding source in the repo. If the project's eight invariants differ, the invariant check in §6 is **incomplete** until someone maps them.
>
> **Numbering.** The highest RFC in the repo is RFC-028, so this is RFC-029 and the ADR it leads to would be ADR-011. I have not checked other issues' comments for an unmerged RFC-029.

**What changes:** a workflow can include an AI agent step. The agent reads the ticket, reasons, looks things up through our API and returns a typed answer (for example a category and a priority with a confidence). The workflow applies the answer if the confidence is high enough, otherwise shows it to a person as a suggestion, and then carries on.
**Why:** the founder's requirement of 2026-12-08. Today a workflow has six fixed step types and cannot call a model.
**What you'll see when it's done:** an incident is created, its workflow starts, an agent step built with Pydantic AI suggests category and priority, and the workflow branches on the result. Killing the worker mid-step does not apply the answer twice or call the model again on replay, and the agent cannot read or change anything outside its tenant and its rights.
**Codes used below:** I1–I9 = ADR-001 invariants. D9 = the Temporal workload allow-list (ADR-001-A1). R1 = "Temporal histories hold references only" residual. ARP = the Agent Run Protocol this RFC defines. SP-n = spikes. CI-n = acceptance tests.

## 1. Summary

- **An agent step is one more step type (`agent`) in `nava.workflow/v1`, run by the existing Go interpreter.** The interpreter calls the agent through a port, as an ordinary Go activity. **Temporal stays the only durable engine.** No framework's own persistence, checkpointer or Temporal integration is used for a step.
- **Agent code runs in a separate agent runtime service** (Python first) that speaks a small, framework-neutral protocol (ARP v1: one request, one typed result). It has **no route to Temporal and none to the database**, exactly as ADR-001 Annex A.2 already requires for "Mastra and the AI service". It reaches tenant data only through our public API with a tenant-scoped service token (I8).
- **Agents propose, the workflow disposes.** The agent's tools are **read-only**. Its only output is a typed proposal for fields the step definition lists. The interpreter applies it through the write pipeline as source `AI`, with one idempotency key per workflow and step, and only above the step's confidence threshold. A hijacked model can at worst propose a wrong value for a declared field of the current record.
- **First framework: Pydantic AI**, behind ARP. Mastra and LangGraph are recorded options that plug in through the same protocol with no interpreter change. Tenant-authored agent code waits for the Epic 14 sandbox.
- **What the founder must accept:** (a) the autonomy level in §7, which narrows the Epic 25 "no autonomous agents" non-goal rather than dropping it; (b) a worker crash inside a model call can re-run that call once (bounded cost, never a double write); (c) a local-model default is a new component someone must run (CPU or GPU cost), see Q1.

## 2. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1** | New step type `agent` in `nava.workflow/v1` (additive): fields `agent` (agent config id), `apply.fields` (1..20 entity fields the agent may propose), `threshold` (0..1), `budget`; out-edges `next` (applied), `on_suggested` (below threshold), `on_needs_input`, `on_error`. Publish (P3-41) checks `apply.fields` against the entity schema and the agent config's output schema. | A step that can write fields nobody declared. Old definitions and recorded histories are untouched: the new `Directive.Kind` is reached only by new definitions. |
| **D2** | **Temporal is the single durable engine.** Agent frameworks run in their plain, in-process mode inside one ARP call. Pydantic AI's Temporal durability, LangGraph's Temporal plugin and checkpointers, and Mastra workflows / `@mastra/temporal` are **not** used for agent steps. | Two engines owning one run, a second Temporal client and certificate, and ticket text in histories (breaks R1/CI-7). |
| **D3** | The interpreter runs an agent step as **two activities**: `RunAgentStep` (calls ARP, validates, stores the result in `agent_run`, returns a reference-only `AgentOutcome`) and, only when the outcome is `above_threshold`, `ApplyAgentProposal` (writes through `recordports.Writer`, source `AI`, key `wf:<workflow id>:<step id>`). | Replay never calls the model (activity results are in history). A retried write never re-asks the model. One key per step means one effect per step (I7). |
| **D4** | `RunAgentStep` is idempotent on `run_key = wf:<workflow id>:<step id>`: it first reads `agent_run` under RLS and returns a completed row without calling ARP. The ARP request carries `run_key`; the runtime attaches a retry to a still-running call with the same key instead of starting a second one. | A worker crash after the model answered re-calls the model. Remaining window: crash between the ARP answer and the `agent_run` commit, so at most one extra model call per crash (accepted, §5 R2). |
| **D5** | The activity history holds only `StepRef` in and `AgentOutcome{kind, run_id, band}` out. Prompt, ticket text, tool results and the proposal live in `agent_run` / `agent_run_transcript` (tenant tables, RLS + FORCE, I1). | Ticket text in Temporal histories (R1: no per-tenant payload codec yet). |
| **D6** | **ARP v1** (internal, versioned): `POST /arp/v1/runs` with `{run_key, tenant_ref, agent_config (resolved), input_refs {record_id}, output_schema, budget, api_token}` → `{status: proposed|needs_input|failed, proposal, confidence, usage, tool_calls[], question?}`. Any runtime implementing it is a valid agent runtime. Called by the Go adapter `internal/agent/arp` behind a core-owned port `AgentRunner`. | Lock-in to one framework. The interpreter knowing any framework. |
| **D7** | The agent acts as a **tenant-scoped service principal** (`nava-agent` in the tenant's organization), never as the platform and not as the invoking user. Its rights are an admin-configured role in the tenant's access rules (ADR-010), so ACLs and field masks (I5) apply server-side to every tool call. The token is short-lived (≤ step timeout + 60 s), audience `nava-api`, read scopes only, and resolves through `tenant_identity_binding` (I2). How Keycloak issues it is spike SP-2. | A platform identity with cross-tenant reach. Masked fields reaching the model (masks are applied before the agent sees anything). A tenant source outside I2. |
| **D8** | Agent tools are a platform-owned, **read-only** allow-list over `/api/v1` (read this record, list related records, search knowledge articles once Epic 25 has them). No write, delete, start, signal, email or webhook tool in v1. The agent config picks a subset. | Prompt injection turning into actions (§7, Q7 of the issue). |
| **D9-agent** | Output is validated in Go, not trusted from the runtime: JSON Schema of the step's output (2020-12, `json-schema` skill), every proposed field ∈ `apply.fields`, every value valid for the entity schema, `confidence` ∈ [0,1]. Invalid output → outcome `failed`, `on_error` edge, nothing written. Below `threshold` → stored as a suggestion, `on_suggested` edge. | Trusting LLM output without a validation and confidence gate. |
| **D10** | **Human in the loop uses existing machinery, no public signal route.** A suggestion is shown on the record. Accepting or editing it is a normal API write (`POST /api/v1/records/{id}/ai-suggestions/{sid}:accept`) through the pipeline, whose outbox row signals the workflow (I6, D22). A step with `on_suggested` → `wait_signal` waits on it with a timeout. An agent that needs more information returns `needs_input` with a question; the workflow routes to `wait_signal` the same way, then to a second `agent` step. | Opening ADR-001's closed signal path. An agent blocking inside an activity for days. |
| **D11** | **Bounds.** Per step: `budget {max_input_tokens, max_output_tokens, max_tool_calls, timeout, max_cost_micros}`, each capped by platform ceilings (initial: 32k in / 4k out / 10 tool calls / 120 s / tenant monthly cost cap). The runtime enforces them inside the run (Pydantic AI `UsageLimits`, verified in SP-1); `RunAgentStep` enforces `timeout` again with `StartToCloseTimeout` and heartbeats every 15 s. At most 5 `agent` steps per definition. The AI write carries causation depth + 1 like any `ApplyStep` (I9), so an AI write that re-triggers a workflow is cut off by the platform depth limit and cycle rule. Retry: 3 attempts; budget exceeded and invalid output are non-retryable. | Runaway cost, unbounded loops, AI-triggered cascades (I9). |
| **D12** | **Egress and models.** An agent config names a model from the tenant's `ai_model_config`. Kind `local` (installation-hosted, OpenAI-compatible endpoint) is the default. Kind `hosted` requires `tenant_ai_settings.hosted_opt_in = true`, set by a tenant admin and audited. Hosted calls use a **per-tenant credential** from the secrets port (Epic 17) and leave through the outbound egress guard with a provider host allow-list. No cross-tenant cache in the runtime; results are cached only by `(tenant_id, run_key)`. | Data leaving without consent. A shared provider key mixing tenants in provider-side caches and cost. |
| **D13** | **Audit.** `agent_run` records model id, agent config version, prompt template hash, token usage, tool calls (names, record ids), confidence, outcome. The AI write's audit entry has source `AI` and the `agent_run` id. Transcript text sits in `agent_run_transcript` with a retention set per tenant (default 30 days, Q3). | I8: "the decision is recorded". |

## 3. Context

- **Interpreter today** (`docs/architecture/workflow-interpreter.md`): one Go workflow type `nava.interpreter` on `nava-tq`. `NextStep` returns a `workerguard.Directive`; `ApplyStep` writes through the pipeline with key `wf:<id>:<step>`. Histories hold references only. Definitions are acyclic and every edge is a literal.
- **ADR-001 Annex A.2** already says the AI service has no route to Temporal and holds no certificate. D2/D6 keep that true. D9 (A1) is untouched: the new activities run on `nava-tq`, which is already allow-listed, so **no D9 policy PR and no RS5 cost**.
- **Framework claims, desk-checked 2026-12-08 (not yet spiked):**

| Framework | Claimed Temporal story | Source | Status |
|---|---|---|---|
| Pydantic AI | Durable execution with Temporal via a `TemporalDurability` capability and `PydanticAIPlugin`; the older `TemporalAgent` wrapper is marked deprecated. Also lists DBOS, Prefect, Restate. | pydantic.dev durable_execution docs | unverified, SP-0 |
| LangGraph | Temporal's official `temporalio.contrib.langgraph` (public preview): the graph runs as a Temporal workflow, nodes as activities; Temporal replaces third-party checkpointers. | docs.temporal.io LangGraph integration | unverified, SP-0 |
| Mastra | `@mastra/temporal` maps `createStep` to activities; Mastra docs call it experimental, not for production. | mastra.ai Temporal guide | unverified, SP-0 |

  All three integrations make the framework's graph a **Temporal workflow of its own**, written in Python or TypeScript. Using any of them means a non-Go workflow worker in namespace `nava` with a `nava-worker` certificate, its own copy of every worker guard (tenant header, signal dedupe, Directive guard), new D9 types and queues, and model transcripts in histories. That is why D2 runs frameworks in plain mode inside one activity instead.

## 4. Options considered

| Option | Where agent code runs | Who owns durability | Why it lost / won |
|---|---|---|---|
| **A. Agent runtime behind a port, called by a Go activity (chosen)** | Separate service, no Temporal or DB route | Temporal (Go interpreter) | Keeps A.2, D9 and R1 as they are. One engine. Framework-neutral. Cost: a crash mid-model-call re-runs that call (D4); an agent run cannot outlive one activity (≤ 120 s ceiling), so long waits go through D10. |
| B. Python/TS activity worker on its own queue (`nava-agent-tq`) | Agent process is a Temporal activity worker | Temporal | Needs a `nava-worker` certificate for the AI process, which A.2 forbids, plus a D9 queue entry (RS5). Buys nothing A does not, except skipping one HTTP hop. |
| C. Framework's own Temporal integration (child workflow per agent run) | Python/TS workflow worker in `nava` | Temporal, but through the framework's workflow code | Second workflow-code base to keep deterministic across framework upgrades we don't control; guards re-implemented in another language; transcripts in histories (R1); Mastra's is experimental. Revisit trigger in §5. |
| D. Framework's own engine (LangGraph checkpointer in Postgres, Mastra workflows) | Agent service | The framework | Two engines for one run, two sources of truth on crash. The issue rules this out without a strong reason; I found none. |
| E. Tenant function runtime (Epic 14) runs tenant-written agent code | Sandbox | Temporal | Right home for **tenant-authored** agents later, implementing ARP. Not available yet and not needed for platform-configured agents. Deferred, trigger in §5. |
| F. Agent loop driven by the interpreter (one activity per model turn and tool call) | Go workflow + model activities | Temporal | Best crash granularity, but every turn's context must live outside history, the interpreter learns model and tool semantics, and per-turn activities multiply history size. Deferred: trigger in §5. |

**Framework choice.** One protocol (ARP), one first runtime: **Pydantic AI**, because its output is a typed model that maps to JSON Schema (D9-agent), it talks to any OpenAI-compatible endpoint (local default, D12), and it has built-in usage limits (D11). Mastra (TypeScript, named in ADR-001) is the second runtime if a team needs TS. LangGraph is accepted for graph-shaped agents through the same ARP contract. Each extra runtime is a new service with an owner; none is planned in v1.

## 5. Risks and accepted residuals

| # | Risk | Owner | Revisit trigger |
|---|---|---|---|
| R1 | Model "confidence" is self-reported, not calibrated. The threshold gate limits blast radius (declared fields, one record, audited, reversible) but does not make answers right. | Solution Architect | Accept rate of suggestions below 70 % in the first tenant, or a calibration method lands in Epic 25. |
| R2 | A worker crash between the ARP answer and the `agent_run` commit re-runs one model call. | Technical Lead | Agent cost per tenant over budget because of retries (metric `nava_agent_rerun_total`). |
| R3 | A run that needs more than one activity's time (≤ 120 s) cannot do it in one step. | Solution Architect | A real agent needs > 120 s → option F or C revisited. |
| R4 | Local model quality may be too low for useful suggestions; hosted needs opt-in. | Product (human) | First tenant pilot. |
| R5 | Prompt injection can still steer **which** declared value is proposed. Above threshold it is applied. | Security reviewer | Any injection CI case that writes a value it should not. Mitigation available: per-step `apply: suggest_only`. |
| R6 | Tenant-authored agents are not possible in v1. | CTO | Epic 14 sandbox delivered and a tenant asks. |

## 6. Invariants touched (ADR-001 I1–I9; see the note at the top)

| Inv. | Effect |
|---|---|
| I1 | New tables `agent_run`, `agent_run_transcript`, `ai_model_config`, `tenant_ai_settings`, `ai_suggestion`: tenant tables with RLS + FORCE, `tenant_id` leading keys. |
| I2 | Upheld if SP-2 shows the agent token resolves through `tenant_identity_binding`. If not, **escalation**, not a workaround. |
| I3 | Agent runtime has no DB role. New tables are granted to the worker role from the manifest. |
| I4 | AI writes go through the one pipeline with `version` and source `AI`. |
| I5 | Every tool call goes through `/api/v1` under the service principal: ACL in the query, masks on read. |
| I6 | Model and tool calls run only in activities; workflow code sees `AgentOutcome` only. Human answers come through outbox signals. |
| I7 | `run_key` dedupe (D4) and the `wf:<id>:<step>` write key (D3). |
| I8 | **Changed in wording, not in substance:** AI still reaches data only through the API with a scoped token and still writes only above a threshold with the decision recorded. Needs an ADR-001 cross-reference. |
| I9 | AI writes carry causation; the depth limit and cycle rule bound AI-triggered cascades. |

## 7. Autonomy allowed (for the founder at sign-off)

Epic 25 lists "autonomous AI agents acting on tickets" as out of scope. This RFC allows **bounded autonomy**: an agent may set the fields its step declares, on the record that triggered the workflow, when its confidence is at or above the step's threshold, with an audit entry and a one-click revert through normal edit. It may **not**: create or delete records, touch other records, send anything outside the platform, start or signal workflows, or change access rules. A step can be set `apply: suggest_only` to remove even that.

## 8. Sample flow

```mermaid
sequenceDiagram
  participant U as User
  participant API as nava-core
  participant R as Relay
  participant W as Interpreter (Go)
  participant A as RunAgentStep activity
  participant RT as Agent runtime (Pydantic AI)
  participant M as Model
  U->>API: create incident
  API->>R: outbox start row (same transaction)
  R->>W: start nava.interpreter
  W->>A: StepRef (refs only)
  A->>A: agent_run done for run_key? no
  A->>RT: ARP run (run_key, record_id, schema, budget, token)
  RT->>API: GET record (service token, masks applied)
  RT->>M: prompt
  M-->>RT: category, priority, confidence
  RT-->>A: proposal
  A->>A: validate, store agent_run
  A-->>W: AgentOutcome above_threshold
  W->>W: ApplyAgentProposal (source AI, key wf id step id)
  W->>W: NextStep, branch on priority
```

```mermaid
flowchart LR
  AG["agent step"] -->|"above threshold"| AP["apply as source AI"] --> N["next"]
  AG -->|"below threshold"| S["store suggestion"] --> WS["wait_signal (accept or edit)"]
  AG -->|"needs_input"| Q["show question"] --> WS
  AG -->|"invalid or budget"| E["on_error"]
```

## 9. Spikes (label `Design spike`, before the stories)

| Spike | Question | Pass |
|---|---|---|
| SP-0 | Do the three framework claims in §3 hold, and does each framework run cleanly in plain mode inside one HTTP request (no persistence touched)? Desk check plus a hello-world per framework. | Table above marked verified or corrected. |
| SP-1 | Pydantic AI behind ARP: typed output to JSON Schema, OpenAI-compatible local endpoint, `UsageLimits` stopping tokens and tool calls, cancel on client disconnect. | Budget overrun stops the run with a typed error; schema round-trips. **Needs a CPU slot (local model).** |
| SP-2 | Keycloak (pinned version): a per-tenant `nava-agent` service principal inside the tenant's organization, short-lived token with read scopes, resolved by the existing D26 resolver with no code path that bypasses `tenant_identity_binding`. | Token for tenant A refused on tenant B data; resolver unchanged or minimally extended. |
| SP-3 | Crash semantics: kill the worker during `RunAgentStep` (as P3-24 does) and during `ApplyAgentProposal`. | One applied effect; model calls ≤ 2; replay makes no ARP call. |

## 10. Acceptance tests

| Test | What it catches |
|---|---|
| CI-1 | Publish refuses an `agent` step whose `apply.fields` are not in the entity schema or not in the agent's output schema. |
| CI-2 | Replay of a recorded history with an `agent` step makes zero ARP calls (`worker.Replayer`). |
| CI-3 | Crash cases of SP-3 as stack tests: one effect per `run_key`. |
| CI-4 | Output outside schema, a field not in `apply.fields`, confidence out of range: nothing written, `on_error` taken. |
| CI-5 | Below threshold: no write, `ai_suggestion` row, `on_suggested` taken; accepting it signals the workflow once (outbox id dedupe). |
| CI-6 | Masked field: the transcript and the model request never contain it (fake model records its input). |
| CI-7 | **Adversarial:** ticket text instructs the agent to read tenant B's record, write another field, or call a write endpoint. Result: tool returns 404 for B, nothing outside `apply.fields` written, no write tool exists. Same with a fake model that obeys the injection. |
| CI-8 | Hosted model refused when `hosted_opt_in = false`; egress to a non-allow-listed host refused. |
| CI-9 | Budget: token, tool-call and timeout ceilings each stop the run, outcome `failed`, `on_error`. |
| CI-10 | AI write re-triggering its own workflow is stopped by I9 with the typed error and audit entry. |
| CI-11 | Workflow history of an agent step contains no ticket text (scan of the history JSON, as CI-7 of ADR-001 does). |

## 11. Open questions

| # | Question | Who |
|---|---|---|
| Q1 | Local-model default: run an installation model server (CPU or GPU, new component, cost), or ship with no default and require each tenant to opt in to hosted? | Human (cost) |
| Q2 | Is the autonomy in §7 what the founder wants, or suggest-only for v1? | Founder |
| Q3 | Transcript retention default (30 days proposed) and whether tenants may set 0. | Security reviewer, human |
| Q4 | Does Epic 25 own `ai_model_config`, `tenant_ai_settings` and `ai_suggestion`, or does this ADR? (Proposal: this ADR defines the tables, Epic 25 stories build the UI.) | CTO / Technical Lead |
| Q5 | Do the project's "eight invariants" exist somewhere other than ADR-001? | CTO |

Sources for §3: pydantic.dev/docs/ai/integrations/durable_execution/temporal, docs.temporal.io/develop/python/integrations/langgraph, mastra.ai/guides/deployment/temporal (read 2026-12-08).
