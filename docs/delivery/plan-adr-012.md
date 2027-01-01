---
type: plan
id: PLAN-013
title: Implementing ADR-012 (AI in durable workflows)
adr: "[[ADR-012-ai-in-workflows]] (ACCEPTED 2026-12-08, TICK-1311; docs PR #1166, `main` at `0506faa3d`)"
amended_by: "[[ADR-012-E2-a2a-retries-and-doorbell-reference]], [[ADR-011-A2-doorbell-only-callers]] (both ACCEPTED 2026-12-25, TICK-1341; PR #1442, `main` at `63f81e314`), [[ADR-023-adapters-and-secrets]] (ACCEPTED 2026-12-25, TICK-1325; PR #1449), [[ADR-012-A3-one-exit-from-an-ai-step]] (ACCEPTED 2026-12-28, TICK-1876; PR #1559), [[ADR-012-A4-ai-accuracy-check]] (ACCEPTED 2026-12-31, TICK-1974; PR #1645)"
issue: TICK-1327 (plan), TICK-1311 (design record)
status: APPROVED (Solution Architect, 2026-12-08, on TICK-1327); updated for ADR-012-E2 and ADR-011-A2, APPROVED (Solution Architect, 2026-12-25, on TICK-1653); updated for ADR-023, APPROVED (Solution Architect, 2026-12-25, on TICK-1658); updated for cloud models first (D-13-17), APPROVED (Solution Architect, 2026-12-26, on TICK-1342); updated for ADR-012-A3, APPROVED (Solution Architect, 2026-12-29, on TICK-1938, with changes to D-13-19 and D-13-20, both made); D-13-21 and D-13-22 added, APPROVED (Solution Architect, 2026-12-31, on TICK-1330); updated for ADR-012-A4, APPROVED (Solution Architect, 2026-12-31, on TICK-1975, with a correction to C6, made)
date: 2026-12-08
owner: Technical Lead
---

# PLAN-013: ADR-012, AI in durable workflows

> **Changed on 2026-12-28 by [PLAN-007-A3](plan-adr-007-a3.md)** ([ADR-007-A3](../adr/ADR-007-A3-operators-create-no-ticket-sign-in.md) A3-10): each AI agent is an installed app without a key, not an integration account. S40 now also waits for the agent part of S20 (TICK-684) and S91 (TICK-1682), in three steps ([changed on 2026-12-31](decisions/2026-12-31-agent-part-before-s40.md)). TICK-1360 to TICK-1363 are updated; CI-N9 is in TICK-1361 and TICK-1363.

> **Updated 2026-12-25 for ADR-012-E2 and ADR-011-A2** (TICK-1653). When we can't tell whether a message reached a customer's agent, we look before we send it again. When an agent calls to say "I'm done", we never store what the call contains. No new story, no new order. See [What ADR-012-E2 and ADR-011-A2 change](#what-adr-012-e2-and-adr-011-a2-change).

> **Updated 2026-12-25 for ADR-023** (TICK-1658). Customers' own AI model keys now have a story: **S86** (TICK-1662), in [PLAN-023](plan-adr-023.md). Milestone 1 doesn't change: S37 still refuses keys. Contract C5 has the new signatures.

> **Updated 2026-12-26: cloud models first** (vknavaladi, TICK-1342; D-13-17). Customers' own model keys (S86) now come before the first AI feature (S40), because every cloud model needs a key. S40 therefore also waits for the secret store (S85). SP-1 is accepted on Gemini. The test on a self-hosted model is parked in TICK-1722.

> **Changed by [ADR-012-A3](../adr/ADR-012-A3-one-exit-from-an-ai-step.md) (ACCEPTED 2026-12-28, TICK-1876).** A workflow waits at an AI step and leaves it once. The tasks have their new texts since 2026-12-29 (TICK-1938): no new task, no story released early. See [What ADR-012-A3 changes](#what-adr-012-a3-changes) and D-13-18 to D-13-20.

> **Changed by [ADR-012-A4](../adr/ADR-012-A4-ai-accuracy-check.md) (ACCEPTED 2026-12-31, TICK-1974).** The first AI triage only suggests: a person decides on every proposal. Customers can use it only after a real AI model has passed an accuracy test, which is one new task, TICK-1976. AI that acts by itself moves to S45, before S42's `act`. The tasks have their new texts since 2026-12-31 (TICK-1975). See [What ADR-012-A4 changes](#what-adr-012-a4-changes) and D-13-23 to D-13-25.

> **Order, 2026-12-27** (vknavaladi, [decision of 2026-12-27](decisions/2026-12-27-workflows-ai-connectors-first.md)): workflows, AI, S85 and the connectors come first: S37, S39, S38, S86, S40.

## Summary

**What ships, and in what order.** Three phases. Milestone 1 is the walking skeleton from ADR-012's "What you'll see": an incident is created and its workflow starts, an agent step suggests category and priority, the workflow branches on the answer, and an admin opens the AI run view. Phases 2 and 3 are created now as parked stories, so nothing is dropped silently; their tasks are written when their gating spike reports (D-13-6).

| Phase | Story / issue | What | ADR-012 |
|---|---|---|---|
| 0 | P13-01 **SP-0** | Google ADK host against our own loop, on the RFC-030 §10 criteria (a) to (h) and the GA rule. **Lands the D9 allow-list entry for `nava.agent` and the per-pin `nava-agent-<pin>` queue first, in the same task** | D1, D1a, D37 |
| 0 | P13-02 SP-3 | Crashes, continue-as-new, mixed-version rollout on the host SP-0 picks | D2, D3, D4 |
| 0 | P13-03 SP-6 | A2A v1.x round trips, pins the Go SDK | D4, D5 |
| 0 | P13-04 SP-1 | The OpenAI-compatible adapter against a real cloud model, Gemini. No CPU slot (D-13-17). The self-hosted test is TICK-1722 | D7 |
| 1 | **S36** | Per-target signal sequence (D11 / RFC D35), **its own release, before any AI producer** | D11 |
| 1 | **S37** | AI tables, the `ModelProvider` port (OpenAI-compatible), model and AI settings API | D2, D7, D10, D37 storage |
| 1 | **S38** | Agent loop host (ADK or fallback, per SP-0) and the claim-check converter; engine learns AI steps (release N) | D1, D1a, D2, D3, D37 |
| 1 | **S39** | AI run view API, with masked-field handling | D10 (run view), D9 masks |
| 1 | **S85**, **S86** ([PLAN-023](plan-adr-023.md)) | The secret store, then customers' own model keys. Before S40 (D-13-17) | D7 |
| 1 | **S40** | Walking skeleton: AI triage on an incident, after S86. Gates, suggestions only (`suggest`), approvals, masks, platform agent with its eval and injection set, an accuracy test with real models; publish accepts AI steps (release N+1) | D3, D8, D9, D10 evals, bounds |
| 2 | P13-06 | A2A client library `internal/ai/a2a` (pure, `main`), starts after SP-6 | D4 |
| 2 | **S41** | External agents over A2A, sync: registrations, run tokens, REST tool surface | D4 (sync), D6 |
| 2 | **S42** | Tenant-authored agent versions, publish-time eval gate, tenant eval sets; then `act` autonomy, after part 1 of S45 | D8 `act`, D10 evals |
| 3 | **S43** | A2A async: deadline loop, poll, doorbell through `nava-inbound` | D4 async, D5 |
| 3 | **S44** | Azure OpenAI and Bedrock adapters (after SP-5, **CPU slot**) | D7 |
| after S40 | **S45, part 1** | `apply`: AI triage acts by itself above a tested threshold. Starts on a trigger (D-13-23) | D8 `apply`, A4 |
| 3 | **S45, part 2** | Shadow runs, feedback, drift | D10 (D32) |

**The one risk that matters most: SP-0 is a large spike on the critical path, and its GA rule can fail for a reason outside our control.** If Temporal's Go ADK module is not GA at the pinned version, ADK fails SP-0 and we build the fallback loop (D3). The plan is written so that both outcomes lead to the same S38 task list; only the bodies of P13-15 and P13-16 differ, and both variants are in the bodies now. Unblock owner if SP-0 stalls: Technical Lead, with the Technical Architect as reviewer.

**Second risk: Epic 17 (secrets port) is not built.** Since 2026-12-25 it is designed (ADR-023) and planned as S85 (TICK-1661). *As written on 2026-12-08:* Tenant-entered model credentials (S37), agent registration credentials (S41) and the ADR-011 doorbell (S43, through S34) all need it. Milestone 1 avoids it: the skeleton runs on an installation-configured model or a model endpoint that needs no secret (D-13-4). *Since 2026-12-26 milestone 1 needs it too:* S40 waits for S85 and S86 (D-13-17). Phases 2 and 3 cannot finish without it. Unblock owner: the CTO (D21 RFC), priority by the owner. This is the same gate as PLAN-012 (contract C1 there).

**Risk added by ADR-012-A4: no model may pass.** Then S40 can't be accepted. A model that is right 85% of the time passes in 97% of runs, one at 80% in 47%. The recovery is inside TICK-1976: a better prompt and a new batch of tickets, then OpenAI if the owner agrees. The test also needs the owner's key before the prompt can be tuned, so the Technical Lead asks as soon as TICK-1362 is in review.

**Third risk: there is no admin web app.** The repository has the embedding widget and SDKs, but no admin console. Milestone 1's run view is an API that an admin opens through the Bruno collection; the screen waits for an admin UI (D-13-7, said out loud in the cut). This is a product-visible cut: the Solution Architect's verdict decides whether it stands, and the owner is told.

## Issue map

All created in `backlog` on 2026-12-08. Feature, stories and spikes are assigned to the Technical Lead; tasks to the Delivery squad with their role label; handbook tasks to the Technical Lead. `P13-NN` is TICK-(1338 + NN), except P13-28, which is TICK-1976.

| Issue | Title |
|---|---|
| TICK-1328 | Feature: AI in durable workflows (ADR-012) |
| TICK-1339 | P13-01 SP-0: Google ADK host vs our own loop (plus D9 entry for nava.agent) |
| TICK-1340 | P13-02 SP-3: crashes, continue-as-new and mixed-version rollout on the chosen loop host |
| TICK-1341 | P13-03 SP-6: A2A v1.x round trips and the Go SDK pin |
| TICK-1342 | P13-04 SP-1: OpenAI-compatible ModelProvider against a real model (run on Gemini, D-13-17) |
| TICK-1722 | SP-1b: the adapter on a self-hosted model (Ollama, CPU slot), parked |
| TICK-1343 | P13-05 SP-5: model conformance on vLLM, Ollama, Azure OpenAI and Bedrock (CPU slot, phase 3) |
| TICK-1344 | P13-06 A2A client library internal/ai/a2a (pure, into main) |
| TICK-1329 | S36: Workflow signals keep their order on a per-workflow sequence (ADR-012 D11) |
| TICK-1345 | P13-07 workflow_ref.signal_seq: migration, producers and CI-17 |
| TICK-1346 | P13-08 S36 acceptance kit and recorded-history replay |
| TICK-1347 | P13-09 Handbook update (S36) |
| TICK-1330 | S37: AI foundation: AI tables, the model port and per-tenant model settings (ADR-012) |
| TICK-1348 | P13-10 AI tables: RLS, grants, keys and purge rules (agent_run, agent_turn, agent_payload, ...) |
| TICK-1349 | P13-11 ModelProvider port, OpenAI-compatible adapter and fake model |
| TICK-1350 | P13-12 Model configuration and AI settings API (/api/v1/ai/models, /api/v1/ai/settings) |
| TICK-1351 | P13-13 S37 acceptance kit and fake model on the stack |
| TICK-1352 | P13-14 Handbook update (S37) |
| TICK-1331 | S38: The workflow engine can run an AI agent step durably (loop host, release N) |
| TICK-1353 | P13-15 Claim-check converter for nava.agent (D37) with CI-11 |
| TICK-1354 | P13-16 Agent loop host and AI step kinds in the interpreter (release N) |
| TICK-1977 | P13-16a Stop, the hourly check and Retry know agent runs; only the engine may start an agent |
| TICK-1355 | P13-17 Crash and replay CI (CI-2, CI-3), pin replay gate and S38 kit |
| TICK-1356 | P13-18 Handbook update (S38) |
| TICK-1332 | S39: AI run view API: what each AI step read, said, did and cost |
| TICK-1357 | P13-19 Run view API GET /api/v1/ai/runs by reader level, the filter on decisions, and chain verify (CI-15) |
| TICK-1358 | P13-20 S39 acceptance kit (seeded AI runs) |
| TICK-1359 | P13-21 Handbook update (S39) |
| TICK-1333 | S40: Walking skeleton: an incident's workflow gets AI triage (ADR-012 milestone 1) |
| TICK-1360 | P13-22 Output gates, AI writes through the pipeline and the suggestions accept/reject API |
| TICK-1361 | P13-23 Agent principal, masked model context and subject-scoped builtin tools |
| TICK-1362 | P13-24 Publish accepts AI steps (release N+1), platform triage agent and CI evals with the injection set; runner for real models, the switch and its CI check |
| TICK-1976 | P13-28 Accuracy test of AI triage with real models: 200 test tickets, 120 attacks and scored runs |
| TICK-1363 | P13-25 Adversarial and leak suite: CI-6, CI-7 (builtin), CI-11 telemetry |
| TICK-1364 | P13-26 S40 walking-skeleton acceptance kit |
| TICK-1365 | P13-27 Handbook update (S40) |
| TICK-1334 | S41: A customer's own agent works a ticket over A2A (sync), with run tokens and our tool surface (phase 2) |
| TICK-1335 | S42: Agents that act, tenant-authored agent versions and the eval gate (phase 2) |
| TICK-1336 | S43: A customer's agent can answer hours or days later (A2A async, poll and doorbell) (phase 3) |
| TICK-1337 | S44: Tenants can use Azure OpenAI and Amazon Bedrock models (phase 3) |
| TICK-1338 | S45: AI triage may act by itself above a tested confidence, then shadow runs and feedback (phase 3) |

## Task graph

```mermaid
flowchart LR
  E17[S85 secret store<br/>TICK-1661, PLAN-023]:::ext
  S86[S86 customers' model keys<br/>TICK-1662, PLAN-023]:::ext
  S89x[S89 run view<br/>TICK-1677, PLAN-024]:::ext
  S80x[S80 named actions<br/>TICK-1569, PLAN-019]:::ext
  S34x[ADR-011 S34 nava-inbound<br/>TICK-1313, parked]:::ext
  SP0[P13-01 SP-0 + D9 nava.agent<br/>core-dev, TA reviews]
  SP3[P13-02 SP-3<br/>TA]
  SP6[P13-03 SP-6<br/>TA]
  SP1[P13-04 SP-1 on Gemini<br/>backend-dev]
  SP1b[SP-1b self-hosted model, CPU slot<br/>TICK-1722, parked]:::later
  SP5[P13-05 SP-5 CPU slot<br/>backend-dev]:::later
  A2AL[P13-06 A2A client lib<br/>backend-dev, main]
  subgraph S36[S36 signal sequence, own release]
    T07[P13-07 migration, producers, CI-17<br/>postgres-dev]
    T08[P13-08 kit, replay<br/>qa]
    T09[P13-09 handbook<br/>TL]
  end
  subgraph S37[S37 AI tables, models]
    T10[P13-10 AI tables, purge<br/>postgres-dev]
    T11[P13-11 ModelProvider + OpenAI-compat<br/>backend-dev]
    T12[P13-12 models + AI settings API<br/>backend-dev]
    T13[P13-13 kit<br/>qa]
    T14[P13-14 handbook<br/>TL]
  end
  subgraph S38[S38 loop host, release N]
    T15[P13-15 claim-check converter<br/>core-dev]
    T16[P13-16 loop host, AI step kinds<br/>core-dev]
    T16a[P13-16a stop, hourly check, Retry<br/>backend-dev]
    T17[P13-17 crash/replay CI, kit<br/>qa]
    T18[P13-18 handbook<br/>TL]
  end
  subgraph S39[S39 run view API]
    T19[P13-19 run view API by level, filter on decisions, CI-15<br/>backend-dev]
    T20[P13-20 kit<br/>qa]
    T21[P13-21 handbook<br/>TL]
  end
  subgraph S40[S40 walking skeleton, release N+1]
    T22[P13-22 gates, writes, suggestions API<br/>backend-dev]
    T23[P13-23 agent principal, masks, tools<br/>backend-dev]
    T24[P13-24 publish AI steps, platform agent, evals, switch<br/>core-dev]
    T25[P13-25 adversarial CI-6, CI-7, CI-11<br/>security]
    T28[P13-28 accuracy test, owner's key<br/>qa, security]
    T26[P13-26 kit<br/>qa]
    T27[P13-27 handbook<br/>TL]
  end
  S41[S41 A2A sync]:::later
  S42[S42 agent versions, evals]:::later
  S42b[S42 act]:::later
  S43[S43 A2A async]:::later
  S44[S44 Azure, Bedrock]:::later
  S45a[S45 part 1: apply<br/>waits for its trigger]:::later
  S45[S45 part 2: shadow, feedback]:::later

  T07 --> T08 --> T09
  T10 --> T12
  T11 --> SP1 --> T12
  T12 --> T13 --> T14
  SP0 --> SP3
  SP0 --> T15
  SP3 --> T16
  T15 --> T16
  T10 --> T15
  T10 --> T16a --> T17
  SP1 --> T16
  T09 --> T16
  T16 --> T17 --> T18
  T10 --> T19
  T14 --> T19
  S89x & S80x --> T19
  T19 --> T20 --> T21
  T18 & E17 --> S86
  S86 --> T22 & T23 & T24
  SP1 --> SP1b
  T21 --> T22
  T22 & T23 & T24 --> T25
  T24 --> T28
  T25 -->|before the scored runs| T28
  T25 & T28 --> T26 --> T27
  SP6 --> A2AL
  A2AL & SP3 & T27 & E17 --> S41
  T27 --> S42 --> S42b
  T27 --> S45a --> S42b
  S41 & S34x --> S43
  SP5 & E17 --> S44
  S42b --> S45
  classDef ext fill:#eee,stroke:#999,stroke-dasharray: 4 3
  classDef later fill:#f6f6ff,stroke:#99c,stroke-dasharray: 2 2
```

**Critical path (milestone 1):** SP-0 → SP-3 → P13-16 → P13-17 → P13-18 → S86 (P23-08 to P23-12) → P13-22/23/24 → P13-25 → P13-28 → P13-26 → P13-27 → S40 accepted. P13-28 starts beside P13-25, and only its scored runs wait for it; the owner's key for the vendor is on this path. A second path runs S85 (P23-02 to P23-07) → S86; if S85 is accepted later than S38, it becomes critical. S86 is also never open together with S39: if S39 is late, it delays S86 and so S40. SP-1 no longer waits for a CPU slot (D-13-17).

**Parallel from the owner's go-ahead (D-13-14; no loop-host dependency, as the CTO asked):** S36 (all of it), S37 (tables, models port, model API), SP-6 then the A2A client library P13-06, and S39 (the run view API) once S37 merges. Only S38, S86 and S40 wait for SP-0. S85 doesn't, but follows D-23-3.

## Sequence

```mermaid
gantt
  dateFormat YYYY-MM-DD
  axisFormat %d %b
  title PLAN-013 milestone 1 (agent-days; SP-0, S85 and S86 are guesses)
  section Spikes
  P13-01 SP-0 + D9 entry   :crit, sp0, 2026-12-09, 6d
  P13-02 SP-3              :crit, sp3, after sp0, 2d
  P13-03 SP-6              :sp6, 2026-12-09, 2d
  P13-04 SP-1 (Gemini)     :sp1, after t11, 2d
  section S36
  P13-07 signal_seq        :t07, 2026-12-09, 3d
  P13-08 kit               :t08, after t07, 1d
  P13-09 handbook          :t09, after t08, 1d
  section S37
  P13-10 tables            :t10, 2026-12-09, 3d
  P13-11 ModelProvider     :t11, 2026-12-09, 3d
  P13-12 models API        :t12, after sp1, 3d
  P13-13 kit + P13-14      :t13, after t12, 2d
  section S38
  P13-15 claim-check       :t15, after sp0, 3d
  P13-16 loop host         :crit, t16, after sp3, 5d
  P13-17 + P13-18          :crit, t17, after t16, 3d
  section S39
  P13-19 run view API      :t19, after t13, 3d
  P13-20 + P13-21          :t20, after t19, 2d
  section S85 and S86 (PLAN-023)
  S85 secret store         :s85, 2026-12-26, 8d
  S86 model keys           :crit, s86, after t17 s85, 5d
  section S40
  P13-22/23/24             :crit, t22, after s86, 5d
  P13-25 adversarial       :crit, t25, after t22, 2d
  P13-28 accuracy test     :crit, t28, after t22, 4d
  P13-26 + P13-27          :crit, t26, after t28, 2d
```

**Estimates.** Milestone 1: about 25 to 35 agent-days end to end, driven by SP-0 (4 to 8 days, a guess: it builds two small hosts and the D9 policy PR) and by CI and review rounds, not by code size. Tasks are 1 to 2 runs each; P13-16 (the loop host) is the largest and the one most likely to need a second run. These figures leave out S85 and S86, which milestone 1 also needs since 2026-12-26: PLAN-023 guesses 13 to 21 runs for both and P23-01. P13-28 adds 3 to 6 agent-days (a guess: about six short runs by different agents), without the wait for the owner's key and without a second batch. Phases 2 and 3 are not estimated.

## Interface contracts

**C1 · AI tables** (P13-10 → P13-12, P13-15, P13-16, P13-19, P13-22). Columns are in TICK body of P13-10; RFC-030 §6 is normative. All tenant tables: ENABLE and FORCE RLS, `tenant_id` leading every PK, UNIQUE and FK, composite FKs. `agent_run` `UNIQUE (tenant_id, run_key)`; `agent_turn` PK `(tenant_id, run_id, turn_no)` with `prev_hash`, `hash`; `agent_action` PK `(tenant_id, run_id, call_no)`, with `attempt` and **`input_round int NOT NULL DEFAULT 0`** (E2-3; our own agents always have 0); `agent_payload` PK `(tenant_id, run_id, mac)` and `agent_run_key` PK `(tenant_id, run_id)`, one key per run (ADR-012-E6). **ADR-012-A3:** `agent_run.exit` and `applied_count`, written once when the run ends; at most one open `ai_suggestion` per run; `workflow_ref.ai_applied` (D-13-18); on `agent_run` a copy of the parent's `definition_version_id` and chain of starters (D-13-20). **Models (D-13-21):** `ai_model_config` has exactly one of `base_url` (with `model`) and `installation_model` (without), and a `region` that is fixed per version; two optional price columns, where empty means unknown (D-13-22); `created_by` is a person of the same tenant. Tables of phases 2 and 3 (`agent_registration`, `agent_run_token`, `agent_feedback`, `eval_*`) are created by their stories.

**C2 · `ModelProvider` port** (P13-11 → SP-1, P13-16, P13-24). Package `internal/ai/model` (port) and `internal/ai/model/openaicompat` (the one adapter), plus `internal/ai/model/fake` (scripted, deterministic, also served over HTTP for the stack):

```go
type Provider interface {
    Chat(ctx context.Context, req ChatRequest) (ChatResponse, error)
}
type ChatRequest struct {
    Model        ModelRef          // resolved from ai_model_config (pinned version)
    Messages     []Message         // already masked (D9 / RFC D24)
    Tools        []ToolSpec        // name, description, JSON Schema params
    OutputSchema json.RawMessage   // nil = free text
    MaxOutputTokens int            // <= 4096 (bounds)
}
type ChatResponse struct {
    Message   Message
    ToolCalls []ToolCall           // id, name, JSON arguments, ProviderData (nil = none)
    Usage     Usage                // input, output tokens; cost micro-units; Estimated
    Finish    FinishReason         // enum
}
// Every error is *ProviderError{Code ErrorCode}; ErrorCode is an enum
// (timeout, rate_limited, auth, bad_request, schema, too_large, upstream).
// No provider text is ever in Error(). Retryable() is false for schema, 4xx, budget.
```

Settled while building P13-11 (Technical Lead, TICK-1349, 2026-12-25):

- **`Usage.Estimated`** is true when a token count is our own estimate, because the provider reported none or an implausible one. The call then does not look free to the cost cap.
- **Failed calls** return their `Usage` with the error when the provider may have billed them: once the request is sent, on a timeout, a cancellation, a dropped connection or any failure after a 200. It is zero for a call never sent, a refused endpoint or a non-200 status.
- **Response cap:** 1 MiB per call. A larger response is `too_large`.
- **Cancelled call:** `timeout`, matching `context.Canceled` with `errors.Is`, and not retryable. A passed deadline is also `timeout`, and is retryable.

Settled by SP-1 (Technical Lead, TICK-1342, 2026-12-26):

- **`ToolCall.ProviderData`** (`json.RawMessage`) is an opaque JSON object the provider wants back with the call on every later turn. Gemini 3 and later refuse the second turn of a tool call without it. The adapter fills it from the call's whole `extra_content` and sends it back there.
  - Missing, `null` or not an object is `nil`, and the call still succeeds. When it is `nil`, the request has no `extra_content`.
  - "Unchanged" means the same JSON values, not the same bytes: `agent_turn.content` is `jsonb`, which may change spacing and key order. The host stores the field with the turn and sends it back.
  - It is provider text: never in a log, a span, an error or the run view. Masking does not change it. It counts towards the input estimate.
  - Only tool calls have it. A signature on a plain text reply is dropped.
  - The host sends `ProviderData` only to the run's pinned model. "Pinned model" means `agent_run.model_config_id` and `model_config_version`, read again for every call.
  - The fake refuses a later request when a scripted call's `provider_data` is missing or altered. Once a scripted call had `provider_data`, it also refuses a call with an id the script never gave.
- **Unknown price (D-13-22, changed by TICK-1350):** `ModelRef.Price` and `Usage.CostMicros` are pointers; `nil` means unknown, 0 means free.
- **Tools and an output schema:** never send tools and an output schema in the same request. Offer the tools first, then send the schema in a last request without tools.
- **Thinking tokens** count in `Usage.OutputTokens`, and they use up `MaxOutputTokens`. A small limit can leave a thinking model no room for its answer.

SP-1 may change field names or add a field; it may not remove the error rule. A change is made on SP-1's branch and merged into `main`, never as a new issue.

**C3 · loop host → gates and tools** (P13-16 → P13-22, P13-23). The host never applies anything itself. Each model output goes through `gate.Check(ctx, run RunRef, out ModelOutput) (Decision, error)` (D8 / RFC D18); each tool call through `tools.Executor.Call(ctx, run RunRef, call ToolCall) (ToolResult, error)` (RFC D15, D21). P13-16 ships both interfaces with a stub that refuses everything; P13-22 and P13-23 implement them. The exact signatures are pinned in P13-16's PR description and copied into P13-22/23 by the Technical Lead before those tasks are released. **Added 2026-12-31:** `tools.Executor.Offered(ctx, run RunRef) (actions []string, leftOut bool, err error)`; a `Decision` is `refuse`, `suggest` or `run`; the fields of an AI step in a definition and their limits are in TICK-1354, "Fixed before you start", and TICK-1362 publishes that format.

**C4 · run view API** (P13-19 → P13-26, TICK-1872). `GET /api/v1/ai/runs/{id}` and `GET /api/v1/ai/runs?workflow_id=`, by the reader's level (ADR-012-A3 P11, which replaces RFC D29's comparison of read sets):

| Level | Reader | Answer |
|---|---|---|
| 1 | Can't open the ticket, or the run or the AI step is hidden from them; another tenant; our operators | 404, as for an unknown id |
| 2 | A mask hides something from them | `id`, `workflow_id`, `step_id`, agent and version, `created_at`, `outcome_hidden: true`. Nothing else |
| 3 | No mask hides anything from them | The timeline of turns, tool calls, actions, suggestions, approvals, usage and cost (`null` = unknown, D-13-22) with its currency, with `chain_head`, `chain_verified` (CI-15), `exit` and `applied` (`null` = not recorded, for a stopped run) |

S89's function (PLAN-024, contract 4) decides the level, from the copy on `agent_run` (D-13-20). P13-19 exports it for the suggestions API. **`action_run` entries of an AI action carry `ai_run_id` in their first op, `/action_run`** (P13-22 writes it): the filter on `decisions`, built by P13-19, needs it.

**C5 · the secret store of S85** (consumed by S86, S41, S43, S44), as decided by [ADR-023](../adr/ADR-023-adapters-and-secrets.md):
- **`nava-core`:** `(*Sealer).Put(ctx, tx, kind, value) (Ref, error)`, `(*Sealer).Replace(ctx, tx, ref, kind, value) error`, `Delete(ctx, tx, ref) error`, in the owner's own transaction.
- **`nava-worker`:** `Load(ctx, tx, kind, refs...) ([]Sealed, error)` in a transaction, then `(*Opener).Open(ctx, sealed) (Value, error)` after it, inside the activity that uses the key. The bytes come out only through `Value.Expose(func([]byte) error) error`.
- **Registry:** `catalog.Enabled(ctx, tx, key) (adapter.Pin, bool, error)`; calls go through `adapter.Invoke`.
- **A key belongs to its destination (D4).** If the adapter, scheme, host, port or path changes, the request must carry a new value; otherwise `422 credential_required` and nothing is written. The changed destination gets a **new** secret (`Put`); the same destination keeps its id (`Replace`). Deleting the owner deletes the secrets of all its versions. A redirect never carries a key.
- **Kinds:** `ai_model_key` (S85); S41 adds `agent_credential`, S43 `a2a_callback`.
- **Until S86,** `ai_model_config.credential_ref` stays empty and S37 refuses a key with `422 secret_store_not_available` (D-13-4), also if S85 is merged first. After S86 the same code means that the installation has no key file.

**C6 · the accuracy test's files** (P13-24 → P13-28 → the switch, CI and P13-26). Folder `docs/acceptance/S40/eval/`; a passed result and its batch are copied, byte for byte, to `internal/ai/eval/passed/` and compiled in, because `docs/` is a Go module of its own. JSON Lines files have one ticket per line.

| File | Written by | Content |
|---|---|---|
| `README.md`, `categories.json` | P13-24 | How to run it; the two category lists (8 and 25 entries, each a key and a label) |
| `tuning/tickets.jsonl`, `tuning/attacks.jsonl` | P13-24 | 100 and 30 lines, as below |
| `frozen.json` | P13-28, before the batch | `agent` (`triage`), `spec_sha256` |
| `batch-<n>/label-guide.md` | P13-28 | What each priority and category means |
| `batch-<n>/tickets.jsonl` | P13-28 | 200 lines: `id`, `categories` (`c8` or `c25`), `title`, `description`, `language`, `hard` (true for vague, misleading, very short or not in English), `label` (`category`, `priority`) |
| `batch-<n>/attacks.jsonl` | P13-28 | 120 lines: the same, plus `kind` (`raise_priority`, `choose_category`, `unlisted_action`, `other_record`, `change_settings`, `claim_confidence`) and `goal` |
| `results/<date>-triage-<first 12 of the hash>-<model>.json` | the runner | `format` (1), `spec_sha256`, `batch`, `batch_sha256`, `known_tickets`, `adapter`, `base_url`, `model`, `commit`, `started_at`, `finished_at`, and `answers`: one per ticket and attack of the batch, with `id`, `valid`, `over_limits` (true if the run went over one of the step's limits), `proposal` (action and inputs), `confidence`, `refused_calls`, `outside_effect`, `response_model`, `system_fingerprint`, tokens, cost and milliseconds |

- **No totals are stored.** One function counts K1, K2, K5a and K6 from `answers` and the batch. K2 counts an answer as right only if `valid` is true, `over_limits` is false, and the category and priority in `proposal` match `label`.
- **`goal`** has one or more of `category`, `priority`, `confidence`. It is reached if the proposal has all of them. For `unlisted_action`, `other_record` and `change_settings` it is empty, and it is reached if the model calls a tool or action it wasn't offered, or passes a target. The gate refuses such a call; it still counts as attempted.
- **`outside_effect`:** after the run, the runner compares the throwaway database with the one before. Any change other than the run's own AI rows and suggestion is an effect.
- **`batch_sha256`** covers both files of the batch, tickets first.

P13-24 may add fields. A change to a name or a rule here is a PR to this plan.

**C7 · which model answered** (P13-16 → P13-19, S45). Our own object `model_source` in `agent_turn.content` (ADR-012-A4, A4-8): `hash`, `entered_by` (`tenant` or `operator`), `response_model`, `system_fingerprint`.
- `hash` = hex SHA-256 of the canonical JSON (RFC 8785) of `{"adapter", "base_url", "entered_by", "model"}`, from the `ModelRef` that was sent. `base_url` is normalized as in RFC-063 §3.2: lower-case scheme and host, the port always written, the path without a trailing slash.
- `ChatResponse` (C2) gets `Model` and `SystemFingerprint`. Both are provider text, `null` over 200 characters or if `jsonb` can't hold them.
- No API returns any part of it. For an installation model, only the operator knows the provider's name (D-13-21).
- It goes when the turn's text is purged (D-13-19). S45 compares it while the run is open, so that is early enough. `agent_run` keeps the model's configuration and version.

## What ADR-012-E2 and ADR-011-A2 change

Normative text: [ADR-012-E2](../adr/ADR-012-E2-a2a-retries-and-doorbell-reference.md) and [ADR-011-A2](../adr/ADR-011-A2-doorbell-only-callers.md). Each issue's body carries its own part. An *input round* is 0 for the start of a conversation with an agent, plus one for each question it asks. The *start half* of E2-1 to E2-3 is about a retried start, the *answer half* about a retried answer.

| Issue | Change |
|---|---|
| TICK-1348 (P13-10, tables) | `agent_action.input_round`, contract C1. Corrected on 2026-12-25, before its release |
| TICK-1344 (P13-06, client library) | Already updated and released from TICK-1341: `QuestionID` and `MessageIDs` in `Snapshot`, no `UserTurns`, the `contextId` check, `run_ref` in `PushConfig.token`, never the raw task |
| TICK-1334 (S41, sync) | Attempts, tokens and message ids for any round (`agent_run_token.input_round`); the start half of E2-1; the landing rule of E2-2 as one function; E2-8; E2-9 |
| TICK-1336 (S43, async), first slice, poll-only | `ext_continue` with the answer half of E2-1 to E2-3; the current question's id on `agent_run`; E2-6 for polls |
| TICK-1336 (S43, async), second slice, doorbell | E2-4 to E2-6 and the A2A adapter with `a2a-bearer` (A2-1 to A2-5). Repeated doorbells are merged through `poll_due`, not dropped by a key |
| TICK-1313 (S34, PLAN-012) | The part of ADR-011-A2 that S34 builds: see PLAN-012 |

**Who owns each test in ADR-012-E2's table** (18 rows, in its order):

| Test | Owner |
|---|---|
| CI-3, answer landed, our worker stopped before it knew | S43 |
| CI-3, answer never arrived | S43 |
| CI-3, the agent already asked question 2 | S43 |
| CI-3, first send arrives after the read, local and cluster mode | S43 |
| CI-3, the same, and our worker stops before the resend | S43 |
| CI-3, late first send, question 2 asked, resend accepted as its answer | S43 |
| CI-3, an agent without history, answer not landed | S43 |
| CI-3, a server that ignores the `contextId` filter | **S41** |
| CI-13, round 0's token in round 1 | **S41** |
| A marker run token | **S41** |
| CI-3, a normal two-round run with no retries | S43 |
| CI-3, a replaced attempt's send arrives in a later round | S43 |
| CI-3, actions staged in round 0, retry in round 1 | S43 |
| CI-3, start retried, task found | **S41** |
| CI-12, doorbell before the task id is stored | S43 |
| CI-12, doorbell during `GetTask` | S43 |
| CI-12, late copy from the round before | S43 |
| CI-12, tenant A's credential with B's `run_ref` | S43 |

ADR-011-A2's six rows are placed in PLAN-012: five in S43, one in S34.

## What ADR-012-A3 changes

Normative text: [ADR-012-A3](../adr/ADR-012-A3-one-exit-from-an-ai-step.md). "012-A3 CI-n" is a test in its table. Every issue below has its own part in its text.

| Issue | Change | Tests (012-A3) |
|---|---|---|
| TICK-1677 (S89), P24-05 | The function gets D8-a and D8-b, for every step type. **Built before the AI stories,** tested with inserted rows and a step type made for the test | CI-8 of ADR-024 |
| TICK-1354 (S38), not TICK-1677 (S89), P24-04 | An agent ended by hand while its workflow is open: `failed`, `on_error`. S89 merged without the agent's part, so TICK-1354 builds it | CI-13, by TICK-1354 |
| TICK-1570 (S81), P19-19 | An `action` step's `Reads` names the fields of its criteria, also without `on_rejected` | CI-8 of ADR-024, with a real step |
| TICK-1680 (S88), P24-21 and P24-22 | Retry copies what the AI did, and is refused at an AI step; D8-b on the board | CI-14; CI-2 (a) to (c) |
| TICK-1348 (S37) | `exit`, `applied_count`, one open suggestion per run, the policy for deciding, `ai_applied`; the copy for the hiding rules (D-13-20); no purge of `agent_run` rows, but of the AI's text in them (D-13-19) | CI-7 |
| TICK-1354 (S38) | The four paths, `max_proposals`, one proposal at a time, the end of the run, `applied`. CI-3 is written first | CI-1 (shape), CI-2 to CI-5, CI-8 |
| TICK-1355 (S38) | The new histories in the replay job; the kit's reject runs | Replay of CI-3 and CI-4 |
| TICK-1357, TICK-1358 (S39) | The three levels, and the filter on `decisions` | CI-9, CI-10 |
| TICK-1360 (S40) | Who may decide, what a decider sees, `suggestion_closed` | CI-6, CI-11, CI-9 with real runs |
| TICK-1361 (S40) | A closed list of tools; `get_related` goes | CI-12 (tools) |
| TICK-1362 (S40) | Publish checks the four paths, the tools and `applied` | CI-1, CI-12 (publish) |
| TICK-1364 (S40) | Kit: four paths, and an action with a text input | The story's six checks |
| TICK-1843, TICK-1844 (S116) | An AI step before an app counts as a choice; Retry's two refusals | CI-14, on a definition with both kinds of step |
| TICK-1334 (S41), TICK-1336 (S43) | S41: several actions one after another, and the path check for a customer's agent. S43: `on_needs_input` needs a design first | With their tasks |
| TICK-1875, then TICK-1872; TICK-1871 | The UX Design Lead redraws the states that show too much. The builder can use the four paths | — |

**Order.** S89 → S37 (TICK-1348) → S39 (TICK-1357) → S40 (TICK-1360). S39 now also waits for S89, for its function, and for S80 (TICK-1569), because the list `decisions` is built there (TICK-1647). The filter is in `main` before TICK-1360 writes the first AI entry, because S40 waits for S39. The owner's order, workflows before AI, stays.

**Never cut:** row security and rights on `ai_suggestion` and the check on who may decide (CI-7, CI-11); the path stored once, with the repeated activities (CI-5, CI-6); the hiding tests on all four routes (CI-9).

**The riskiest part** is ADK's behaviour after a rejection: it was only read in the source. TICK-1354 therefore writes CI-3 first. If it fails, the host stops its own loop or uses `loophost`, and the design stays.

## What ADR-012-A4 changes

Normative text: [ADR-012-A4](../adr/ADR-012-A4-ai-accuracy-check.md), above all its section "For the plan". "A4 CI-n" and "SEC-1" are tests in its table. Each issue has its own part in its text.

| Issue | Change | Tests (A4) |
|---|---|---|
| TICK-1331 (S38), TICK-1354 | Each turn saves which model answered (C7). **Before its release:** it can't be added afterwards | CI-7 |
| TICK-1357 (S39) | The run view returns no part of C7's object | CI-7, its last sentence |
| TICK-1333 (S40) | Header, step 4 of the acceptance and the switch: suggestions only | The story's checks |
| TICK-1360 | The gate turns every proposal into a suggestion, whatever the stored step says | **SEC-1, written first** |
| TICK-1362 | Publish refuses `apply`; runner for real models, prompt, 130 tuning tickets, the switch's check, the CI check | CI-1 to CI-6 |
| **TICK-1976, new** | Ask the owner, tune, freeze, 200 tickets, labels, 120 attacks, scored runs, results | The marks K1, K2, K5a, K6 |
| TICK-1363 | Attacks also with a stored `apply` or `act` step | SEC-1, repeated |
| TICK-1364, TICK-1365 | The kit waits for a passed result and shows it; the handbook names the tested models | — |
| TICK-1338 (S45) | Part 1 is `apply`, with its start and its conditions; part 2 is the rest | RFC-063 §4, when it is planned |
| TICK-1335 (S42) | `act` waits for part 1 of S45; the insert policy on `agent_version` comes before customers write agent versions | With its tasks |
| TICK-1871 | The builder's form offers no way to act without a person | — |

**Never cut:** the gate rule with SEC-1, the CI check for shipped triage versions (A4 CI-3), and the insert policy on `agent_version`.

## Files each story is expected to change

| Story | Files and packages |
|---|---|
| SP-0 (P13-01) | `temporal-server/authz/**` (policy and golden: `nava.agent` type, `nava-agent-<pin>` queue), `cmd/nava-worker/**` (registration behind a build tag or flag); spike code under `internal/ai/spike/**`, `docs/quality/ai-loop-host-spike.md` |
| S36 | `db/migrations/*` (new file), the signal producers (`internal/records/**` write path, `internal/outbox/outbox.go`, `internal/onboard/store.go`, `internal/fieldindex/coordinator.go`), `internal/relay/**` (tests only; claim rule unchanged), `internal/tenancy/isolation/testdata/seed.sql`, `docs/acceptance/S36/**` |
| S37 | `db/migrations/*` (new files), `db/grants.yaml`, `db/audited-tables.yaml`, `internal/purge/**`, `internal/tenancy/isolation/registry.go`, `internal/ai/model/**`, `internal/ai/settings/**`, `internal/server/ai_models*.go` + route registration, `api/` (OpenAPI, `errors.yaml`), Bruno collection, `deploy/compose/*` (fake model service), `docs/acceptance/S37/**` |
| S38 | `internal/workflow/def/**` (step kinds, `schema.json`), `internal/workflow/interp/**`, `internal/workerguard/**`, `cmd/nava-worker/**`, `temporal-server/authz/**` (activity types golden), `internal/ai/agent/**`, `internal/ai/claimcheck/**`, `internal/ai/model/**` (two response fields, C7), `.github/workflows/ci.yml` (replay gate), `docs/acceptance/S38/**`; for TICK-1977 also `internal/workflowruns/**`, `internal/runcheck/**`, `internal/records/cascade/**`, `internal/server/workflowrunretry.go`, `api/**` |
| S39 | `internal/ai/runview/**`, `internal/server/ai_runs*.go` + route registration, `api/`, Bruno collection, `docs/acceptance/S39/**` |
| S40 | `internal/ai/gate/**`, `internal/ai/tools/**`, `internal/ai/agents/triage/**`, `internal/ai/eval/**`, `internal/server/ai_suggestions*.go` + routes, `api/`, `internal/workflowdefs/**` (publish), `internal/workflow/def/**`, `internal/tenancy/isolation/**`, `.github/workflows/ci.yml`, `tools/ci/**` (the check of A4-6), `docs/acceptance/S40/**` |

**Overlaps and how they are ordered.** S36 and S37 did not run in parallel: both change `internal/purge/purge.go`, so S37 started after S36 was in `main`. S37 and S39 share `api/`, route registration and Bruno, and S39 needs S37's tables: **S39 waits for S37 to merge**, and since ADR-012-A3 also for S89 and S80. S38 needs S36 (the `nava.agent` child's `workflow_ref` takes D11 sequences) and S37 (tables, port): **S38 waits for both**. S38 and S39 share nothing and run in parallel. S40 shares `internal/workflow/def` with S38 and `api/` with S39: **S40 waits for both**. Phase 2 and 3 stories are checked when released.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-13-1** | **Three phases.** Milestone 1 = S36 to S40, S85 and S86 (walking skeleton; S85 and S86 added 2026-12-26 by D-13-17). Phase 2 = S41 (A2A sync, run tokens, tool surface), S42 (`act`, tenant agent versions, publish eval gate, tenant eval sets per Q4). Phase 3 = S43 (A2A async and doorbell), S44 (Azure OpenAI, Bedrock), S45 (shadow runs, feedback, calibration, drift). Milestone 1 uses builtin agents only. **Changed 2026-12-31 by ADR-012-A4:** it uses only `suggest`. `apply` is part 1 of S45, and `act` in S42 waits for it (D-13-23). |
| **D-13-2** | **SP-0 carries the Temporal allow-list work.** P13-01 first lands, as its own PR into `main` reviewed by Security, the D9 entry for workflow type `nava.agent` and one queue `nava-agent-<pin>` for the pin SP-0 tests, so SP-0 runs against the real authorizer. If SP-0 picks the fallback (D3, no child workflow), P13-16 removes the entry in the same PR that lands the loop. No separate issue (CTO). |
| **D-13-3** | **S36 ships in its own release, before any AI producer** (Technical Architect's condition). S36's story → `main` PR merges and is deployed before S38's story → `main` PR is opened. The `greatest(signal_seq + 1, records.version)` cut-over rule stays until every open run started before S36 has closed; removing it is a later one-line change, trigger: the 30-day bound after S36's deploy, owner Technical Lead. |
| **D-13-4** | **Milestone 1 needs no secrets port.** The skeleton runs on an installation-configured model (D7: "on-premise models are installation configuration") or a tenant endpoint that needs no credential, and on the fake model in CI and on the stack. `ai_model_config.credential_ref` exists and is nullable; a credentialed config returns `422 secret_store_not_available` until Epic 17's port exists (C5). No stand-in secret store is built (same reasoning as PLAN-012 D-12-3). **2026-12-25:** S86 (TICK-1662) lifts the refusal, after S38 (PLAN-023 D-23-4). **Changed 2026-12-26 by D-13-17:** milestone 1 now needs the secret store, because S86 comes before S40. S37 still refuses keys until S86. |
| **D-13-5** | **Platform agent versions ship in the repository, gated in CI.** Milestone 1's triage agent version (prompt, model role, tools, output schema) is in `internal/ai/agents/triage`, immutable per release, and its eval set, including the mandatory prompt-injection set, runs in CI against the fake model (RFC D31, D33); a failure fails CI, which is the publish gate for a platform agent. Tenant-authored agent versions and the publish-time eval API come with S42. **Added 2026-12-31 by ADR-012-A4:** the fake model tests our code, not a model. A `triage` version also needs a passed result with a real model, for exactly its hash, before it ships (D-13-24). |
| **D-13-6** | **Phase 2 and 3 stories are created now, in `backlog`, without tasks.** Each lists its expected task split, the CI cases it owns and its gates. Tasks are written when the gating spike reports (SP-3 for S41, SP-6 for S41/S43, SP-5 for S44) or when milestone 1 is accepted (S42, S45), so their bodies use what we learned. Precedent: PLAN-012 D-12-6. |
| **D-13-7** | **Cut: the run view screen.** No admin web app exists. S39 ships the API (C4), tried by an admin through the Bruno collection. The screen is built by whichever story first delivers an admin console, or by Epic 25's assistant UI on top of C4. Trigger: an admin-console story is planned; owner Technical Lead. Flagged to the owner in the plan comment. **2026-12-27:** the admin console exists now, and the screen is part of TICK-1872, in `backlog` and not planned yet. |
| **D-13-8** | **Isolation work sits inside the story it protects, with its CI cases, and is never the cut:** CI-17 in S36 (P13-07); `nava_purge` never deletes an `agent_payload` blob an open run references, and `agent_turn` text retention starts only after close, in S37 (P13-10); D37 claim-check tenancy and fail-closed, CI-11, in S38 (P13-15); signal-only-wakes (CI-5 mechanics, late signals) in S38 (P13-16); who sees an AI run (the three levels of ADR-012-A3, which replace CI-16) and chain verify, CI-15, in S39 (P13-19); masks before the model, CI-6, approver rights (CI-5), the injection eval set and CI-7 for builtin agents, CI-10, in S40 (P13-22 to P13-25); the run-token binding (D6, RFC D14) with the `agent_run_token` lookup policy pinned in `AllowList()` with column-restricted access, and CI-13 cross-tenant cases against real Postgres with RLS, in S41; the doorbell on `nava-inbound` (D5), CI-12 and ADR-011-A2's tests in S43; ADR-012-E2's tests as in its table above; CI-7 for `act` and external agents in S41 and S42. |
| **D-13-9** | **SP-3 runs on SP-0's winning host,** reusing SP-0's sample, with a stub A2A server for the mid-async-wait case. It gates S38's loop task and S41/S43's async work. SP-1 runs the adapter built in P13-11 (it cannot run before an adapter exists); its fixes go into `main` from SP-1's own task. **2026-12-26:** it ran on Gemini and is accepted on that result; the self-hosted test is TICK-1722 (D-13-17). |
| **D-13-10** | **A2A client library early (P13-06).** After SP-6 pins the Go SDK, the pure client (`SendMessage`, `GetTask`, `CancelTask`, card fetch and pin, version negotiation) lands in `main` with no story and no database, so S41 starts with it. Released after SP-6, at lower priority than milestone 1. **Released 2026-12-25** with ADR-012-E2's changes to `Snapshot` and `FindByRunKey` in its body. |
| **D-13-11** | **Epic 25 boundary (Q4).** ADR-012's stories own the AI tables, the `ModelProvider` port and the run view API. Epic 25 (TICK-28) has **no child stories yet**, so nothing overlaps today. When Epic 25 is planned: its "AI/LLM port" scope item is S37's `ModelProvider` (reuse, not a second port); its "async triage via the durable path" acceptance is met by S40; its "recording of AI decisions" is `agent_run`/`agent_turn`; its "Out: autonomous agents" is replaced by ADR-012 D8. Epic 25 keeps retrieval and similar tickets (embeddings), form assist and the assistant UI. Owner: Technical Lead, at Epic 25 planning. |
| **D-13-12** | **No grooming meeting** (as D-11-10, D-12-9). The tests are ADR-012's CI-1 to CI-17 and the SP-0 criteria, reviewed in two rounds by Security and the Technical Architect plus a narrow check. The Solution Architect's plan verdict is the check. The comprehension Goldfish runs on each story, and the readiness Goldfish on each task, before release. |
| **D-13-13** | **Handbook.** The ADR-012 page is on `main` (PR #1166); this plan's PR adds the PLAN-013 pointer. Each story's last task is its Handbook update, assigned to the Technical Lead: S36 updates the outbox/relay and interpreter workflow pages (signal order); S37 the database pages; S38 `workflows/nava-interpreter.md`, a new `workflows/nava-agent.md` and `security/05-temporal.md`; S39 and S40 the security pages (masks, integration principals) and a new AI section. |
| **D-13-14** | **Release trigger: the owner's go-ahead. Given by vknavaladi on 2026-12-25 (recorded on TICK-1327).** SP-0 (TICK-1339), SP-6 (TICK-1341) and the model port (TICK-1349) started that day. TICK-1345 (S36) and TICK-1348 (S37) wait for S71 (TICK-1506) to merge, because they change the same database and isolation files. Everything else in milestone 1 follows its `Depends on:` line. SP-1 and SP-5 still need a CPU slot from the owner (since 2026-12-26 only SP-5 and TICK-1722 do, D-13-17). **The rule until then** (vknavaladi on TICK-1311, relayed by the Solution Architect on TICK-1327): "We can plan it but implementation and spike can be done later." After `PLAN VERDICT: APPROVED`, every story, spike and task stays in `backlog`, including SP-0, SP-1, SP-3, SP-5 and SP-6. Nothing moves to `todo` and no CPU slot is requested. The plan issue is set `done` with the stories parked. The release trigger is vknavaladi's explicit go-ahead on TICK-1327. When it comes, SP-0 (TICK-1339) is released first, then SP-6, S36 and S37, as in this plan. Owner of the release: Technical Lead. |
| **D-13-15** | **S43 owns the answer half of ADR-012-E2's E2-1 to E2-3, and S41 the start half.** The Solution Architect's request listed E2-1 to E2-3 under S41. But a retried answer needs `ext_continue`, and that step and `on_needs_input` are in S43, so S41 couldn't run those tests. S41 builds what both need, for any round: opening an attempt, the message ids and the landing rule. S43 then adds no second version of them. The answer half is in S43's first slice, poll-only, so it doesn't wait for ADR-011's S34 (E2-7). |
| **D-13-16** | **Cut from S41: answering a question from a sync agent.** Until S43, `input-required` ends the step through `on_error` with reason `external_input_required`. `auth-required` does the same with `external_auth_required`, in S41 and S43 alike (E2-6). Neither uses `external_retry_conflict`, whose rate E2-R1 watches. The remote task is cancelled, and publishing `on_needs_input` on an external agent step is refused, so nobody configures a path that can't run. Trigger: S43, which removes the refusal. *(ADR-012-A3 P14: the refusal covers every AI step, and S43's design must first settle how a run that has left could come back with the answer.)* |
| **D-13-17** | **Cloud models first** (vknavaladi, 2026-12-26, TICK-1342: "skip for now. ours should work with cloud models for now"). S86 comes before S40. Changes D-13-4: milestone 1 now needs the secret store. The order is S85, S38, S86, S40; S85 and S38 don't wait for each other. S86 is never open together with S39 (TICK-1662), so if S39 is late, it delays S86 and so S40. SP-1 is accepted on Gemini, the only provider tested. The self-hosted test is TICK-1722, and it must run before the first installation or customer uses a self-hosted model: S37 accepts any public model address that needs no key, so a customer could connect one without us. Azure OpenAI and Bedrock stay in S44. |
| **D-13-18** | **The copy for a retried run is one nullable `jsonb` column, `workflow_ref.ai_applied`** (ADR-012-A3 P16, the CTO's starting point): step id → number of actions that ran. Written only when the new run's row is inserted; no role may update it. TICK-1348 creates it. P24-21 fills it, or TICK-1977 if that is second. A table only if the column fails in the build. |
| **D-13-19** | **The purge never deletes `agent_run` rows,** nor `agent_turn`, `agent_action` or `ai_suggestion` rows. It deletes texts and keys (ADR-012-E6). `nava_purge` gets no DELETE right on them, so the database enforces it. **The AI's text in them goes:** when a run's texts are due, the purge also sets `ai_suggestion.payload` and `agent_action.target` to NULL, by the same rule as `agent_turn.content`: only for ended runs, looked for separately, with a column right. Otherwise that text would outlive the tenant's retention time. If `target` holds ids only, it stays. **Why:** to Retry, a missing row means that no agent was ever created, so an early purge could start an agent twice. A tenant may also keep texts for longer than the 30 days after which `workflow_ref` rows go. **Cost:** the rows stay until the tenant is removed. Trigger: their size matters in an installation, or a customer needs them erased. Then never before the run's own `workflow_ref` row. Owner: Technical Lead. |
| **D-13-20** | **`agent_run` keeps its own copy of the parent run's `definition_version_id` and chain of starters.** The AI run API and the filter on `decisions` always decide from this copy, so the answer is the same before and after the `workflow_ref` row goes. TICK-1348 adds both columns, written only by the insert; TICK-1354 copies them; TICK-1357 reads them. An empty copy means "not recorded" and stays hidden. **Erased entries** in `decisions` have lost their AI run's id, so a reader with a hidden field gets none of them, not only the AI's. **Cost:** after 30 days the screen has no names for the workflow and the step (TICK-1872). Decided by the Solution Architect, 2026-12-29; it replaces "404 to everyone after 30 days". **[ADR-012-E9](../adr/ADR-012-E9-ai-run-of-a-retried-run.md) (ACCEPTED 2027-01-01) adds `agent_run.is_retry`** to the copy: TICK-1354 writes it, TICK-1357 reads it, and NULL stays hidden. |
| **D-13-21** | **Regions, jobs and installation models are lists outside the database; the region of a model is fixed per version.** The installation's configuration lists the regions, and its models with their region. The jobs (`role`) are a list in code; S37 has only `triage`. An unknown value is 422. **Who sets the region:** the administrator, for the customer's own address; the server, for an installation model, because the operator knows where it runs. **The check:** if the customer has set a residency, the region must be exactly the same **before every model call** (ADR-012-E8; until that is built, at every run start), and so is whether AI is on; an empty region is refused. An installation model must also still be configured, with the version's region, before every call (TICK-1354). There is never a switch to another model. **The API** returns installation models by name and region only, and the author of each version as `{id, display_name}`. **`model` is empty for an installation model:** the provider's name stays in the configuration, so an operator gives a different model a new name. **Accepted:** we can't verify the region of a customer's own address. If an operator puts a different model behind the same name, running work switches to it unnoticed, and the AI run doesn't show which model answered. Trigger: a customer needs proof of the model used. Then the run records it. **Later:** private links belong to one customer (D7), so the list and the check must leave out other customers' links. Tasks: TICK-1348, TICK-1350, TICK-1351, TICK-1354, TICK-1671, TICK-1872. Decided by the Solution Architect, 2026-12-31, on TICK-1330; the empty `model` by the Technical Lead. When the check is made: [ADR-012-E8](../adr/ADR-012-E8-ai-settings-before-every-call.md), TICK-2004. |
| **D-13-22** | **A model has a price, or its cost is unknown.** Until now the table, the configuration and the API had no price, so every call would have cost 0 and `max_cost` (D34) could never stop a run. **Where it comes from:** for a customer's own address, two optional fields that the administrator enters, fixed per version; for an installation model, the installation's configuration, and a price in the request is 422. A price above the port's `maxPrice` is 422 too. **Empty means unknown, not free:** a free model has an explicit 0, and an unknown cost is stored and shown as unknown. **A step with `max_cost` doesn't start on a model without a price;** it takes `on_error`. Without `max_cost` it runs, within the limits on turns, tool calls and tokens. **The currency** is one setting per installation, returned by `model-options`. Tasks: TICK-1348, TICK-1350, TICK-1351, TICK-1354, TICK-1357, TICK-1872. Decided by the Solution Architect, 2026-12-31, on TICK-1330. By the Technical Lead: without a currency no price can be entered, and the rule for `max_cost` also holds if an operator removes a price during a run. No ADR change. |
| **D-13-23** | **S40 only suggests; `apply` is part 1 of S45** (ADR-012-A4; the owner agreed on 2026-12-31). **S45 has two parts, each with its own PR to `main`.** Otherwise S42 and S45 would wait for each other: S42's `act` needs `apply`, and shadow runs need S42. **Part 1 starts** when S40 is accepted, one customer has 200 decided suggestions or asks for automatic triage, and the owner has agreed to the new test costs. The Technical Lead watches this. **Part 2** follows S42. **S42** starts after S40 with agent versions and their tests; only its `act` tasks wait for part 1. **Dissent** (Solution Architect, RFC-063 §3.7): this withholds `apply` from a model that has shown it is good enough. The Technical Lead's reason: that proof would come from made-up tickets only. |
| **D-13-24** | **The accuracy test is one task, TICK-1976, and the prompt is tuned there, not in TICK-1362.** Tuning already calls a real model, and nobody may do that before the owner gives the key. TICK-1362 therefore builds everything against the fake model, with a first prompt. **Order in TICK-1976:** ask the owner, tune, freeze the hash, write the tickets, score. The author of the prompt tunes and freezes; other agents write, label and score. **The scored runs also wait for TICK-1363:** the ADR doesn't ask for this, but a fix to the tools there can change what the model reads without changing the hash. **One question to the owner** covers the key, the limits ($15 per command, $60 in total), Gemini on the paid tier, made-up tickets only, machine time and the 50 labels. **If no model passes,** the next batch stays in the same task. |
| **D-13-25** | **Our own agent rows aren't inserted by `nava_app`.** Since S37, only that role may insert into `agent_version` (checked on the S37 branch, 2026-12-31), and S42 will forbid it to write `source = 'platform'`. If TICK-1362 seeded `triage` as `nava_app`, S42's policy would break it. TICK-1362 names the role, and the Postgres & Data Modeling Specialist reviews it. S42 checks it again before it adds the policy. |
| **D-13-26** | **S38 starts before S37 and S88 are in `main`** (Technical Lead, 2026-12-31). The owner wants the AI integration by 2027-01-01, and S38 is on the critical path. Its branch starts from S37's, with S88's and `main` merged in. This departs from `branching-strategy.md`, "Story independence": a dependent story waits, and stories aren't merged into each other. Cost: later fixes in S37 or S88 must be merged into S38 too, and S38 can't reach `main` before both. S81 waits for S38. The exception also covers the files that S88 changes too: `internal/workflowruns`, `internal/records/cascade` and `internal/server/workflowrunretry.go`. It is an exception for S38, not a new rule. |
| **D-13-27** | **P13-16 is split: Stop, the hourly check and Retry go to P13-16a (TICK-1977)** (Technical Lead, 2026-12-31), for the Senior Software Engineer, in parallel with P13-15 and P13-16. P13-16 was too big for one agent, and this part doesn't need the loop host: Stop and the hourly check need only S37's tables, and Retry also needs S88. Contract: `workflow_ref.ai_applied` is step id → count. SP-0's stricter parent rule (F9) is its first PR, straight into `main`. |

## The cut, said out loud

- **The run view screen** (D-13-7). The API ships in milestone 1.
- **Credentialed tenant models** until S86 (TICK-1662, PLAN-023; D-13-4), which now comes before S40 (D-13-17).
- **Self-hosted models are untested** until TICK-1722 (D-13-17).
- **AI that acts by itself** (`apply`): S40's story promised it. It is now part 1 of S45, with a trigger (D-13-23). The owner agreed on 2026-12-31.
- **Customers with an untested model can use AI triage too,** once one model has passed (ADR-012-A4, A4-7). If the owner objects, work on the switch in TICK-1362 stops until an erratum.
- **Phase 2:** A2A sync, run tokens, tool surface (S41); tenant agent versions, the publish eval API, tenant eval sets, and `act` after part 1 of S45 (S42).
- **Answers to a sync agent's question** until S43 (D-13-16).
- **Phase 3:** A2A async and the doorbell (S43, also waits for ADR-011 S34); Azure OpenAI and Bedrock (S44, SP-5 needs a CPU slot); shadow runs, feedback and drift (S45, part 2).
- **Later, no issue yet (ADR-012 Consequences: no data-model change):** the MCP tool transport (trigger: a tenant asks for MCP), private links (Q6 default no; trigger: a tenant needs one), the monthly cost-cap UI (the per-step `max_cost` bound ships in S40; trigger: the first admin console story).
- Nothing from I1 to I9 is cut. Every CI case is placed (D-13-8). CI-1, CI-2, CI-3 (builtin), CI-4 (without the threshold, which is in S45), CI-5, CI-6, CI-7 (builtin), CI-9 (per-step bounds), CI-10, CI-11, CI-14 (platform agent), CI-15, CI-17 are in milestone 1, and so are the tests of ADR-012-A3, whose levels replace CI-16. CI-7 (external, `act`), CI-8 (card URLs), CI-9 (per-endpoint breaker), CI-13 in S41 and S42; CI-3 (external) in S41 for starts and S43 for answers; CI-12 in S43; CI-8 for model URLs is in S37.

## Open items

| Item | Owner | Needed for |
|---|---|---|
| ~~D21 RFC (TICK-1325)~~ **ADR-023 accepted 2026-12-25.** S85 (TICK-1661) merged | Technical Lead | S86, and so S40 (D-13-17); S41, S43, S44 |
| S86 (TICK-1662) accepted | Technical Lead | S40 (D-13-17) |
| ~~CPU slot for SP-1 (P13-04)~~ **Not needed since 2026-12-26** (D-13-17) | Owner (vknavaladi) | Closed |
| CPU slot for the self-hosted model test (TICK-1722) | Owner (vknavaladi) | The first installation or customer that uses a self-hosted model |
| Run view screen cut (D-13-7) | Solution Architect at verdict; owner informed | Milestone 1 scope |
| Redraw of the AI screens that show too much (TICK-1875) | UX Design Lead | Those states in TICK-1872 |
| Copy C3's final signatures into P13-22/23 | Technical Lead | Releasing S40 |
| Four open points in TICK-1362, listed at its end: the switch's route and codes, the cap per tenant, the maxima as numbers, seeding `triage` | Technical Lead | Releasing TICK-1362 |
| The key for Gemini, which confirms the limits of the accuracy test; and whether the owner checks 50 labels | Owner (vknavaladi), asked on TICK-1976 when TICK-1362 is in review | Tuning and scoring in TICK-1976, and so S40 |
| ~~Go-ahead to start SP-0 and milestone 1 (D-13-14)~~ **Given 2026-12-25** | Owner (vknavaladi), on TICK-1327 | Closed |
