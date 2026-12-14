---
type: rfc
id: RFC-043
title: "A tenant ontology: one typed model of objects, links and actions that workflows, assignment rules and AI steps all use"
status: DRAFT (round 0, for Technical Architect critique)
date: 2026-12-14
author: Solution Architect
issue: TICK-1558
proposes: ADR-019 (assumed next free number; ADR-018 is the highest in docs/adr/)
amends: "[[ADR-012-ai-in-workflows]] D8 (apply.actions becomes ontology actions), [[ADR-010-composable-access-rules]] D11 Q1 (answered: yes, one expression tree), ADR-001 I8 wording unchanged"
inspiration: https://www.palantir.com/docs/foundry/ontology/why-ontology (Palantir Foundry Ontology: object types, link types, action types, functions, Automate)
---

# RFC-043: a tenant ontology for workflows, assignment and AI steps

> **Invariants source.** The project "Ticket Management System" has an **empty description**, so it defines no invariants. This RFC is checked against ADR-001 **I1–I9** instead, and the invariant check is marked **incomplete against the project**. Please put the invariants (or a link to ADR-001 §1) in the project description.
>
> **Numbering.** RFC-042 is the highest RFC number in issue comments (TICK-1557). ADR-018 is the highest in `docs/adr/`. This RFC assumes **RFC-043 → ADR-019**.

## In plain words

- **What changes:** today a workflow changes a ticket by writing raw field values (`update_record.set`), tests one field at a time (`eq`, `ne`, `in`), and has no way to say "this ticket is about that laptop" or "this engineer knows networking". We add one shared, typed description of the tenant's business, an **ontology**, made of four parts:
  - **things** (tickets, people, teams, assets), called *object types*;
  - **relationships** between them, called *link types*;
  - **named business actions** that change them ("Assign to team", "Escalate", "Link to asset"), each with typed inputs and a check that decides whether it may run, called *action types*;
  - **rules** that pick an action when a condition holds ("network incidents from Region EU go to EU-Network"), called *rule sets*.
- **Why:** the same three things are needed in three places: in workflows, in assignment, and in AI steps. Today each would grow its own condition language and its own way to write data. The ontology gives one vocabulary. An admin defines "Assign to team" once. A workflow step runs it, a routing rule picks it, and an AI step can only *propose* it, through the same checks.
- **What you'll see when it's done:** in the admin console an admin defines a link "Incident affects Asset", an action "Assign to team (team, reason)" and a routing rule table. The incident workflow calls the routing rules. The AI triage step's only way to change the ticket is to propose "Assign to team" with a team it picked, and that proposal is checked exactly like a human's.
- **What doesn't change:** tickets are still stored where they are today (`records`), all writes still go through the one write pipeline, access rules (ADR-010) still decide who may see and change what, and no tenant code or AI ever touches the database or Temporal directly.
- **Codes used below:** *I1–I9* = the platform's fixed rules (ADR-001 §1). *D1…D12* = this RFC's decisions. *CI-n* = tests that prove them. *Q-n* = open questions.

## 1. Summary

- **Decision:** add a per-tenant, versioned **ontology document** (`nava.ontology/v1`) with four primitives: object types (a semantic overlay on the existing entity types, no new storage), link types (one new table `record_links`), action types (named, typed, parameterised writes through the I4 pipeline) and rule sets (ordered decision tables that choose an action). Workflows, assignment and AI all use only these.
- **Main trade-off:** one more configuration layer for admins to learn, in exchange for one condition language, one write vocabulary and a closed, typed AI tool surface. We take the layer; we hide it behind templates (every tenant gets `assign_to_group`, `assign_to_user`, `set_priority`, `transition`, `link`, `unlink` seeded).
- **What it is not:** not a graph database, not RDF/OWL, not a rules engine product, not tenant code. It is configuration (I8) compiled by Go into the paths we already have.
- **AI:** an AI step never writes fields. It returns **action proposals** (`action_key` + parameters + confidence). Go validates them against the action's parameter schema, its submission criteria, the caller's access rules and the step's autonomy (ADR-012 D8). The ontology's descriptions are the model's grounding.
- **Delivery:** four phases. Phase 1 (actions + one expression language + workflow `action` step) unblocks assignment and the ADR-012 output gate. Link types come third. ADR-012's AI stories S38, S40, S42 should wait for phase 1's action contract; S36, S37 and S39 are not affected.
- **What the human must accept:** a schema change to the workflow format (additive, `update_record` stays), the deferral of AI-proposed *new* action types (admins only), and that rule sets are first-match decision tables, not a forward-chaining inference engine.

## 2. Context: what we have today

| Concern | Today | File / decision | Limit |
|---|---|---|---|
| Things | Entity types defined as JSON Schema 2020-12 with `x-nava-*` keywords; records in `records` (fixed columns + JSONB `data`) | `internal/metadata`, `internal/entitytypes`, ADR-014, ADR-015 | No description or meaning a model can use; no relations between records |
| Relationships | Only fixed columns: `assignee_id`, `assignment_group_id`, `requester_id`, `org_unit_id` | ADR-010 D7/D8, ADR-013-A2 | No "incident affects asset", "problem has incidents", "user has skill" |
| Conditions | **Three** languages: workflow `condition`/`branch` (`eq`/`ne`/`in` on one field), ADR-010 access expression tree (`all/any/not/ref/member_of/cmp/shared/under`), form `x-nava-rule` | `internal/workflow/def/schema.json`, `internal/authz`, `internal/metadata/compile.go` | ADR-010 D11 already wants one language; its Q1 is open |
| Writes from workflows | `update_record.set` = raw field map | `schema.json` `update_record_step` | No parameters, no business meaning, no per-action check, an AI can't be scoped to "only assign" |
| Assignment | A tenant publishes a workflow that `update_record`s `assignment_group_id`; no default routing | ADR-013-A2 A2-4, A2-5 | No round-robin, load or skill routing; routing logic hidden inside workflow branches |
| AI | ADR-012 accepted, **not built** (S36–S44 in backlog). Outputs checked against `apply.fields`, `apply.actions` | ADR-012 D8, TICK-1328 | `apply.actions` has no defined contract yet |

**What Palantir's ontology teaches (and what we take):** the ontology "represents the *decisions* in an enterprise, not simply the data": data, logic, action and security governed together. Objects and links are the nouns; actions are the verbs, each one transaction with typed parameters, rules and **submission criteria**; side effects (notifications, webhooks) run after the edit; **Automate** fires effects (submit an action, run a function) on object conditions; AI agents get tools that query objects and take **permitted actions**, inheriting the user's permissions. We take: object/link/action types, submission criteria, actions as the only write verb for automation and AI, conditions → actions as automation. We do **not** take: dataset-backed objects (our records are the source), arbitrary tenant functions in TypeScript/Python (I8: config, not code), or a separate permission model (I5: one authorization layer).

## 3. Domain model

```mermaid
flowchart LR
  OT["Object type<br/>(overlay on entity type)"] -->|has| P["Properties<br/>(schema fields + fixed columns)"]
  LT["Link type<br/>from, to, cardinality"] --> OT
  AT["Action type<br/>params, criteria, edits"] -->|edits| OT
  AT -->|edits| LT
  RS["Rule set<br/>ordered when to action"] -->|chooses| AT
  WF["Workflow step: action / rules"] --> AT
  WF --> RS
  AI["AI step proposal"] -->|proposes| AT
  ST["Strategy<br/>(closed Go registry)"] -->|fills params for| RS
```

| Primitive | What it is | Storage | Who authors |
|---|---|---|---|
| **Object type** | An existing entity type plus semantics: `description`, `title_property`, property `role`s (`assignee`, `team`, `priority`, `category`, `state`) and property descriptions | New section in `ontology_versions.doc`; no new record storage | Tenant admin |
| **Built-in object types** | `principal` (user), `group`, `org_unit` — read-only views over existing tables | None new | Platform |
| **Link type** | `{key, from, to, cardinality: one_to_many \| many_to_many, inverse_key, description}`. Fixed-column links (`assignee`, `assignment_group`, `requester`, `org_unit`) are declared as **virtual** links over the existing columns | New `record_links` table for stored links | Tenant admin; virtual ones platform |
| **Action type** | `{key, object_type, description, params (JSON Schema), criteria (expression), edits[], side_effects[]}`. One invocation = one pipeline transaction | `ontology_versions.doc` | Tenant admin; templates seeded |
| **Rule set** | `{key, object_type, mode: first_match, rules: [{name, when, action, params}], default}` | `ontology_versions.doc` | Tenant admin |
| **Strategy** | A Go function from a **closed registry**: `fixed`, `round_robin`, `least_open`, `skill_match`. Fills one action parameter (e.g. the user within a group) | Code (platform), selected by config | Platform |

## 4. Decisions (proposed)

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1** | **One ontology document per tenant, versioned.** Table `ontology_versions (tenant_id, version, doc jsonb, published_at, published_by)`, FORCE RLS, PK `(tenant_id, version)`. Publish = optimistic version + audit in one transaction (as `acl_versions`, ADR-010 D2). Format `nava.ontology/v1`, additive within the major (ADR-008 D12). Validated by a Go JSON Schema plus semantic checks (every key resolves, every referenced entity type, state and group is the tenant's). | Ontology spread across entity types, workflows and AI configs. Cross-tenant references (I1, I2). Breaking a tenant's config on upgrade (CP-SN-03). |
| **D2** | **Object types are an overlay, not storage.** An object type key equals an entity type key. It adds descriptions and property roles only. Removing an entity type that an ontology references is refused at publish (422 `ontology_reference`). | A second copy of the data model; migration of records. |
| **D3** | **Link types.** Stored links live in `record_links (tenant_id, link_type, from_id, to_id, created_at, created_by, causation_id)`, PK `(tenant_id, link_type, from_id, to_id)`, index `(tenant_id, link_type, to_id)`, FKs to `records` with `tenant_id`, FORCE RLS. A link is readable only if **both** ends are readable under ADR-010 (checked in the same query). `one_to_many` is enforced by a partial unique index per link type on `(tenant_id, link_type, to_id)` only when declared — **unverified** whether one generic table can enforce per-type cardinality without DDL; SP-1 decides (else cardinality is checked in the pipeline under the record row lock). Virtual links map to existing columns and are never written to `record_links`. | Relations stored as free-text JSON ids (no integrity, no tenant check). Leaking a hidden record through a link to a visible one (I5). Tenant DDL (I8). |
| **D4** | **Action types are the only write verb for automation and AI.** An action has: `params` (JSON Schema 2020-12, closed: `additionalProperties: false`); `criteria` (the D6 expression over `object`, `params`, `caller`; failing → 422 `action_criteria_failed` with the rule's message); `edits` — an ordered list from a closed set: `set` (property ← param \| static \| `caller.id` \| `now`), `transition` (to a state; honours ADR-010-A6), `link` / `unlink` (link type, other end ← param); `side_effects` — outbox rows only (`notify`, `start_workflow`, `webhook` via ADR-011 egress), written in the same transaction. | Raw field maps with no meaning or per-action check. Side effects outside the outbox (I6). Non-idempotent notifications (I7). |
| **D5** | **Running an action = one pass of the I4 pipeline.** `POST /api/v1/records/{entity}/{id}/actions/{action_key}` with `If-Match` and `Idempotency-Key`, and the same Go function from workflow and AI activities. Order: authorization (caller needs `write`, or `transition` per A6, on the before-row **and** on every edited property per field masks) → params schema → criteria → edits → defaults/computed → entity JSON Schema → declarative checks → commit + audit (`action_key`, `ontology_version`, params) + outbox, one transaction. Idempotency key from workflows/AI: `wf:<id>:<step>:<call_no>` (ADR-012 D2). Every invocation carries I9 causation. | A second write path (I4). Lost updates. A retry applying twice (I7). Unbounded cascades through `start_workflow` side effects (I9). |
| **D6** | **One expression language.** The ADR-010 tree is the base (answers ADR-010 D11 Q1: **yes**). We add three leaf kinds, all marked **not** `sql_safe` so access rules cannot use them until a separate amendment: `field` (JSON `data` property, schema-typed, ops `eq ne in lt le gt ge exists contains`), `param` (an action parameter), `linked` (`exists` / `count op n` over a link type, with an optional nested expression on the other end, depth ≤ 2). Workflow `condition`/`branch` steps accept either the old `{field, op, value}` form (kept, converted on read) or `when: <expression>`. Evaluation is in Go, in an activity, against a snapshot read at the activity's start. | Three condition languages drifting apart. A condition in workflow code reading live data during replay (I6). |
| **D7** | **Rule sets for assignment and routing.** A rule set is an ordered list of `{name, when, action, params}`, **first match wins**, plus a mandatory `default` (an action, or `none`). `params` may be literals, `object.<property>` paths, or `strategy: {kind, group_param, …}` from the closed registry. Evaluated in one activity that returns `(rule_name, action_key, params)` — ids and enums only into history — then the workflow runs the action as a separate activity. The evaluation result is audited with the rule set version, so "why did this go to EU-Network?" has an answer (explainer, as ADR-010 D10). | Routing logic buried in workflow branches. A tie or ambiguity (first-match is total; no precedence puzzles). Non-deterministic replay (the choice is an activity result). |
| **D8** | **Strategies are Go, not tenant code.** `fixed`, `round_robin` (counter in `assignment_cursor (tenant_id, rule_set, rule_name, group_id, position)`, updated in the action's transaction), `least_open` (count of open records per member, one indexed query, ties by principal id), `skill_match` (needs link type `principal —has_skill→ skill` from D3; phase 3). New strategies are platform releases. A strategy that finds no eligible member yields the rule's `fallback` (an action or `leave_unassigned`) — never an error loop (ADR-013-A2 A2-5 style: validation failure, not retry). | Arbitrary tenant code (I8, sandbox risk). Round-robin double-assignment under concurrency (counter under row lock). Retrying forever on an empty group. |
| **D9** | **Workflow format `nava.workflow/v1` gains two step types** (additive): `action` `{action, params, next, on_rejected}` and `rules` `{rule_set, next, on_no_match}`. `update_record` stays valid and is not deprecated in v1; the console's builder offers only `action` for new workflows. A workflow pins the `ontology_version` it was published against; in-flight runs keep it (I6). An action or rule set missing from the pinned version fails the step with a typed, non-retryable error and an audit entry. **Open (Q2):** pin vs. "resolve current" like ADR-010 D9 — I recommend pinning for definitions and current-version for *access*, which stays per ADR-010 D9. | Silent behaviour change of a running workflow when an admin edits an action. Retry storms on a deleted action. |
| **D10** | **AI steps propose actions; they never write fields.** In ADR-012 terms: `apply.fields` is retired before it ships (nothing built), `apply.actions` = a list of action keys from the ontology. The tool executor exposes to the model: (a) read tools over object sets the agent principal may read (masked, ADR-012 D9), including traversing link types; (b) one `propose_<action_key>` tool per listed action, with the action's `params` schema as the tool schema and its `description` as the tool description. A proposal = `{action_key, params, confidence, rationale_ref}`. Go then runs the same D5 path with the agent principal, after the ADR-012 D8 gate: params schema → criteria → confidence ≥ the step's threshold → autonomy (`suggest` records a suggestion, `apply`/`act` executes). `ai_classify` outputs are an enum that a rule set or a `branch` reads; workflow code never branches on free text (ADR-012 D1). | An LLM writing arbitrary fields. A second validation path for AI. Trusting model output without a gate (Boundaries: never ship that). Prompt injection widening the write surface — the tool list is fixed by the admin's config. |
| **D11** | **AI may not author the ontology.** Ontology documents join the ADR-012 D8 list of things AI can never change. AI-*drafted* ontology changes (like ADR-012-A1 access drafts, two-person approval) are a later amendment, not this ADR. | A model granting itself new verbs. |
| **D12** | **Explain and audit.** Every action run and rule evaluation writes an audit row with `ontology_version`, `action_key` or `rule_set@rule_name`, the params (masked per the caller's read mask) and the source (`user`, `workflow`, `AI`). `GET …/records/{id}/explain-routing` returns the trace (each rule tested, its value). | "Why was this assigned to X?" being unanswerable (a top service-desk complaint; see Competitive Gate). |

### Example (assignment)

```json
{
  "format": "nava.ontology/v1",
  "object_types": {
    "incident": { "description": "Something is broken for a user.", "title_property": "summary",
      "roles": { "category": "category", "priority": "priority" } }
  },
  "link_types": {
    "affects": { "from": "incident", "to": "asset", "cardinality": "many_to_many", "inverse_key": "affected_by",
      "description": "The incident is about this asset." }
  },
  "action_types": {
    "assign_to_group": { "object_type": "incident", "description": "Give the incident to a team, optionally to one person in it.",
      "params": { "type": "object", "additionalProperties": false, "required": ["group"],
        "properties": { "group": { "type": "string", "format": "nava-group" }, "user": { "type": "string", "format": "nava-principal" },
                        "reason": { "type": "string", "maxLength": 500 } } },
      "criteria": { "all": [ { "cmp": { "column": "state", "op": "in", "value": ["new", "in_progress"] } },
                             { "member_of_param": { "user": "user", "group": "group" } } ] },
      "edits": [ { "set": { "assignment_group_id": { "param": "group" } } },
                 { "set": { "assignee_id": { "param": "user" } } } ] }
  },
  "rule_sets": {
    "incident_routing": { "object_type": "incident", "mode": "first_match", "rules": [
      { "name": "eu_network", "when": { "all": [ { "field": { "path": "category", "op": "eq", "value": "network" } },
                                                 { "under": { "org_unit": "eu" } } ] },
        "action": "assign_to_group", "params": { "group": "g-eu-network", "user": { "strategy": { "kind": "least_open", "group_param": "group" } } } },
      { "name": "laptop_asset", "when": { "linked": { "link": "affects", "exists": true, "where": { "field": { "path": "asset_class", "op": "eq", "value": "laptop" } } } },
        "action": "assign_to_group", "params": { "group": "g-desktop" } } ],
      "default": { "action": "assign_to_group", "params": { "group": "g-service-desk" } } }
  }
}
```

(`member_of_param` is illustrative; the exact leaf for "param user is in param group" is part of D6's leaf list in the ADR.)

### Execution path

```mermaid
sequenceDiagram
  participant R as Relay (outbox)
  participant W as Workflow (interpreter)
  participant A as Activity: evaluate rules
  participant X as Activity: run action
  participant P as Write pipeline
  R->>W: start, record id and ontology version
  W->>A: rules step, rule set key
  A->>A: read snapshot, evaluate first match, strategy
  A-->>W: rule name, action key, params (ids only)
  W->>X: action step, idempotency key wf id step call
  X->>P: authorize, params schema, criteria, edits, entity schema
  P-->>X: committed with audit and outbox rows
  X-->>W: ok or rejected enum
```

```mermaid
sequenceDiagram
  participant W as Workflow AI step
  participant M as Model (via ModelProvider)
  participant T as Tool executor
  participant G as Go output gate
  participant P as Write pipeline
  W->>T: tools = object reads + propose tools for listed actions
  M->>T: read incident, traverse affects link
  M->>T: propose assign_to_group with group, confidence 0.82
  T->>G: params schema, criteria, confidence threshold, autonomy
  G-->>W: suggest mode records a suggestion
  G->>P: apply mode runs the action as the agent principal
```

## 5. Options considered

| Option | What | Why it lost |
|---|---|---|
| **A. Ontology layer as configuration (recommended)** | D1–D12 | — |
| **B. Actions and one expression language only, no link types, no rule sets** | Phase 1 alone | Covers "AI may only assign"; does not give routing explainability or skill/asset-based routing. Kept as **phase 1** of A, so the cost of B is not lost if we stop there. |
| **C. External ontology or rules engine** (graph DB such as Neo4j, RDF/OWL triple store, Drools/OPA/Zen as rules engine) | Store semantics and run rules outside Postgres | A new vendor and component with no owner (escalation item). Data would leave the I4 pipeline and the ADR-010 query-level authz (I5) — a second authorization surface. OPA/Rego is tenant-authored code in effect (I8). Graph reasoning cost is unbounded per request (CP-SF-02-style limits would follow). |
| **D. Tenant scripts (Goja) for routing and actions** | Admins write JS functions | Config over code (I8, priority 3). Scripts are opaque to the AI (it cannot read what a script does), hard to explain, and need a sandbox story. Goja is not even a dependency yet. Strategies stay a closed Go registry (D8). |
| **E. Extend `update_record` with conditions and let AI call it** | Smallest change | The AI could write any field in `set`; no business vocabulary; no per-action criteria. Fails the "AI changes data only within admin-set autonomy" wording in its spirit. |
| **F. Forward-chaining inference (rules fire rules)** | Rule sets trigger actions that trigger rule sets | Non-terminating risk and hard to explain. Chaining is already possible through workflows and bounded by I9; rule sets stay single-pass first-match. |

## 6. Invariants touched

| Inv. | How this design holds it | Check |
|---|---|---|
| I1 | `ontology_versions`, `record_links`, `assignment_cursor` have `tenant_id`, FORCE RLS, tenant-leading keys and FKs | CI-1 |
| I2 | Ontology ids (groups, principals, states) validated as the tenant's at publish; tenant never from params | CI-1, CI-7 |
| I3 | New tables get grants only through the manifest; no new role | manifest test |
| I4 | Actions run inside the one pipeline (D5); no other write path | CI-2 |
| I5 | Links readable only if both ends are (D3); action auth = existing `write`/`transition` + masks | CI-3 |
| I6 | Rule evaluation and actions are activities; ontology version pinned per run; histories hold ids and enums | CI-5 (replay) |
| I7 | Idempotency keys on every invocation; side effects via outbox | CI-4 |
| I8 | Config only; strategies are platform code; AI proposes only listed actions; AI cannot author ontology | CI-6 |
| I9 | Action side effects carry causation; `start_workflow` side effect counts depth | CI-8 |

## 7. Risks and accepted residuals

| # | Risk | Owner | Revisit trigger |
|---|---|---|---|
| R1 | `linked` conditions with nested `where` on large link fan-out are slow inside the routing activity | Postgres & Data Modeling Specialist | SP-2 shows p95 > 50 ms at 10k links per record |
| R2 | Admin learning curve (CP-SN-04, CP-SN-05) | Product / TL (console) | Onboarding timing (X1a) regresses |
| R3 | Pinning ontology versions keeps old actions alive in long runs | SA | A run older than 30 days on an unpublished version |
| R4 | `least_open` reads counts under concurrency; two rules can pick the same person in the same second | SA | Accepted: load balance is approximate; round-robin is exact (row lock) |
| R5 | Model picks a valid but wrong team with high confidence | AI owner (ADR-012) | Shadow-run disagreement > threshold; thresholds only rise (ADR-012 D10) |

## 8. Test / acceptance spec

| CI | Test | Catches |
|---|---|---|
| CI-1 | Cross-tenant: publish an ontology naming tenant B's group/state/entity → 422; `record_links` insert across tenants → FK/RLS refusal | I1, I2 |
| CI-2 | Arch test: no package outside `internal/records` writes `records` or `record_links` | I4 bypass |
| CI-3 | A link from a readable record to an unreadable one is invisible; same response as missing | I5 leak via links |
| CI-4 | Replay an action with the same idempotency key → one write, one audit, one outbox row | I7 |
| CI-5 | Replay test: publish ontology v2 mid-run; the run keeps v1 behaviour | I6 |
| CI-6 | AI step listing only `assign_to_group` cannot set `priority` (tool absent, direct call refused) | I8, D10 |
| CI-7 | Action params naming another tenant's group → 422 even with valid schema | I2 |
| CI-8 | `start_workflow` side effect loop hits the I9 depth limit with a typed error | I9 |
| CI-9 | Go/SQL agreement fuzz unchanged for `sql_safe` kinds; new leaves rejected by access-rule publish | ADR-010 D11 |
| CI-10 | Round-robin under 50 concurrent creates: each member's count differs by ≤ 1 | D8 |

API test scenarios for `POST …/actions/{action_key}` (testing-ci rule): every documented status (200, 400 params, 403, 404/unreadable same, 409 idempotency mismatch, 412 version, 422 criteria); invalid input writes nothing; idempotent replay writes once; cross-tenant refused.

## 9. Spikes

| Spike | Question | Kind |
|---|---|---|
| SP-1 | Can one `record_links` table enforce per-link-type `one_to_many` without tenant-driven DDL? (partial unique index per type is DDL → probably no; fallback: pipeline check under row lock) | Design spike, small, no CPU slot |
| SP-2 | `linked` + `least_open` evaluation cost at 800k records, 10k links/record | **Design spike, needs a CPU slot** |
| SP-3 | Tool-schema size: does exposing N actions as N tools fit model context limits (N ≤ 20)? | Small, with ADR-012 SP-1 |

## 10. Phases (for the Technical Lead to plan; not a task graph)

1. **Actions + one expression language** (D1, D2, D4, D5, D6, D9 `action` step, D12): seeded templates, REST action route, console editor. Unblocks assignment by action and ADR-012's output gate.
2. **Rule sets + strategies** `fixed`, `round_robin`, `least_open` (D7, D8, D9 `rules` step), explain-routing.
3. **Link types** (D3), `linked` leaf, `skill_match`.
4. **AI binding** (D10, D11) folded into ADR-012 stories S38/S40/S42.

**Impact on existing backlog (to be applied by the plan, after acceptance, not now):** TICK-1360 (P13-22 output gates) and TICK-1361 (P13-23 tools) change to D10's action proposals; TICK-1354 (P13-16 AI step kinds) gains `apply.actions` = ontology keys; S40 (TICK-1333) triage routes through a rule set. S36 (TICK-1329), S37 (TICK-1330), S39 (TICK-1332) are unaffected and can proceed.

## 11. Competitive Gate (ADR-008)

- **Axis moved:** X2a (steps to add routing): target "one publish, zero code" for a new routing rule (today: edit and republish a workflow's branches). Method M-X2 (planned). X1a: seeded action templates and a default rule set shorten first-routed-record (target, planned measurement).
- **Pain points avoided:** CP-FW-04 (skill-based routing and approval locked to the top tier — here a platform strategy at every tier); CP-FW-02 (shallow workflow depth); CP-SN-03 (upgrade rework — ontology is additive-only, D1).
- **Pain points at risk:** CP-SN-04/05 (needs specialist admins) — mitigated by templates and console; accepted as R2.
- **Result:** `PASS with accepted risk CP-SN-05: one more config concept; owner TL (console); revisit if X1a regresses.`

## 12. Open questions

| Q | Question | Who answers |
|---|---|---|
| Q1 | Scope check: is "ontology" meant to cover only tickets/people/teams/assets, or also tenant-defined non-ticket objects (contracts, sites, products) as first-class object types? This RFC allows any entity type, which assumes non-ticket entity types are allowed by ADR-014/015. | Human (product) |
| Q2 | Pin ontology version per workflow run (recommended) or resolve current like access rules? | Technical Architect critique |
| Q3 | Should phase 4 hold ADR-012 S38/S40/S42 until phase 1 ships (recommended: yes, ~1 story of delay), or ship them with `apply.fields` and migrate? | Technical Lead (delivery), human if timeline vs. correctness |
| Q4 | Are `notify` and `webhook` side effects in scope for phase 1, or only `start_workflow`? | Technical Lead |

## Assumptions not verified

- That ADR-014/015 allow tenant-defined entity types beyond `incident`/`request`/`change` (Q1).
- That a generic `record_links` can carry per-type cardinality without DDL (SP-1).
- That tool counts in D10 fit model limits (SP-3).
- Palantir semantics were read from public docs (why-ontology, core concepts, action types, submission criteria, rules, side effects, interfaces, functions, Automate, object permissioning, AIP overview) on 2026-12-14; the AIP tool-exposure mechanism page was not read, so "AI gets only permitted actions" is our design choice, not a claim about Palantir.
