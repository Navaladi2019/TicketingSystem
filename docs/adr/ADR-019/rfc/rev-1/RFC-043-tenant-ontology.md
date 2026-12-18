---
type: rfc
id: RFC-043
title: "A tenant ontology: one typed model of objects, links, interfaces, actions, processes and rules that workflows, assignment and AI steps all use"
status: REVISED (round 1 response; for Technical Architect and Security re-check of blocking items)
date: 2026-12-14
author: Solution Architect
issue: TICK-1558
proposes: ADR-019 (assumed next free number; ADR-018 is the highest in docs/adr/)
amends: "[[ADR-012-ai-in-workflows]] D8 (apply.actions becomes ontology actions; apply.fields retired before it ships), [[ADR-010-composable-access-rules]] D11 Q1 (answered: yes, one expression tree)"
checked_against: "main @ 9ecad9d97 (Security) and d2a679918 (TA)"
inspiration: "Palantir Foundry: Ontology (object, link, action types, interfaces, submission criteria, action log), Machinery (process as states on an object), Automate (conditions to effects), Foundry Rules (owner vs rule-author split), AIP Logic (staged proposals), ontology proposals (review before publish). https://www.palantir.com/docs/foundry/"
---

# RFC-043 (revision 1): a tenant ontology for workflows, assignment and AI steps

> **Invariants source.** The project "Ticket Management System" has an **empty description**, so it defines no invariants. This RFC is checked against ADR-001 **I1–I9** instead, and the invariant check is marked **incomplete against the project**.
>
> **Numbering.** RFC-043 → ADR-019 (assumed: RFC-042 is the highest RFC in comments, ADR-018 the highest ADR in the repo).
>
> **What changed in this revision:** see §13 *Response — round 1* and the changelog at the end. In short: the human answered Q1 (tenant-defined object types are in scope); the TA's blocking B1 is fixed by a single `apply` activity; Security's S1–S7 are designed in; and six Foundry ideas are adopted (interfaces, process model on states, automations, action log, rule-author role, draft-and-review publish).

## In plain words

- **What changes:** today a workflow changes a ticket by writing raw field values, tests one field at a time, and has no way to say "this ticket is about that laptop", "this contract covers that site" or "this engineer knows networking". We add one shared, typed description of each customer's business, an **ontology**, made of:
  - **things**, called *object types*: tickets, people, teams, and anything the customer defines, such as contracts, sites, products and assets;
  - **relationships** between them, called *link types*: "incident affects asset", "contract covers site";
  - **shared shapes**, called *interfaces*: for example "anything that can be assigned", so one "Assign to team" works on incidents, requests and contracts alike;
  - **named business actions**, called *action types*: "Assign to team", "Escalate", "Renew contract", each with typed inputs and a check that decides whether it may run;
  - **a process view** of each thing's states, saying which actions move it from one state to another, with a log of when each move happened (so we can measure time spent in each state);
  - **rules** and **automations**: "network incidents from the EU go to EU-Network"; "when a contract is 30 days from expiry, start the renewal workflow".
- **Why:** workflows, assignment and AI steps all need the same three things: a way to describe the business, a way to test conditions, and a safe way to change data. Without the ontology, each grows its own version. With it, an admin defines "Assign to team" once. A workflow runs it, a routing rule picks it, and an AI step can only *propose* it, through the same checks a person's change goes through.
- **What you'll see when it's done:** in the admin console an admin creates a "Contract" type, links it to "Site", defines an action "Renew contract (new end date)", and a routing table. The incident workflow calls the routing table. The AI triage step's only way to change the ticket is to propose one of the actions the admin listed. Every action taken, by a person, a workflow or the AI, shows up in the ticket's decision history with who did it and why.
- **What doesn't change:** records are stored where they are today; every write goes through the one write pipeline; access rules still decide who sees and changes what; no customer code and no AI ever touches the database or the workflow engine directly.
- **Codes used below:** *I1–I9* = the platform's fixed rules (ADR-001 §1). *D1…D18* = this RFC's decisions. *CI-n* = tests. *B/N/C* = Technical Architect findings, *S* = Security findings. *Q-n* = open questions.

## 1. Summary

- **Decision:** a per-tenant, versioned **ontology** (`nava.ontology/v1`) with seven primitives: object types (overlay on entity types, built-in or tenant-defined), link types (one new table `record_links`), interfaces, action types (the only write verb for automation and AI), a process model (actions bound to state edges, plus a state log), rule sets (first-match decision tables) and automations (record conditions that start a workflow or run an action). It is configuration compiled by Go into paths we already have (I8).
- **Scope (Q1, decided by the human 2026-12-14):** any entity type a tenant defines can be an object type: contracts, sites, products, assets. No allow-list by name. Safety comes from mechanism, not from a short list: one link reader that applies each end's own policy (D3, S1), and a cap on object types and link types per tenant (D1).
- **Workflows:** a `rules` or `action` step is resolved by **one** activity in **one** transaction (`apply`, fixes TA B1). History holds only step ids. The ontology version is pinned on the workflow definition version (TA Q2).
- **AI:** an AI step never writes fields. It proposes listed actions on **its own record only** (S4a). Proposals are checked in Go under `Source=ai` and the agent principal (N2). An accepted suggestion re-runs as the accepting user (S4b).
- **Main trade-off:** one more configuration concept for admins, in exchange for one condition language, one write vocabulary, explainable routing, process timings and a closed AI tool surface. Seeded templates (an "ITSM pack": incident, asset, site, contract with their links and actions) offset the learning curve.
- **What the human must accept:** additive changes to the workflow format and a two-release rollout for new step kinds; rule sets are first-match tables, not an inference engine; time-based automations (e.g. "30 days before expiry") wait for the platform's scheduler decision (Q5); AI cannot author the ontology in this ADR.

## 2. Context: what we have today

| Concern | Today | File / decision | Limit |
|---|---|---|---|
| Things | Tenant admins create entity types (`POST /api/v1/entity-types`), JSON Schema 2020-12 + `x-nava-*`, each with a state model (states, transitions); records in `records` | `internal/metadata`, `internal/entitytypes`, ADR-014/015 | No descriptions a model can use; no relations between records; no shared shapes across types |
| Relationships | Fixed columns only: `assignee_id`, `assignment_group_id`, `requester_id`, `org_unit_id`; `record_shares` | ADR-010 D7/D8, ADR-013-A2 | No "incident affects asset", "contract covers site", "user has skill" |
| Conditions | Three languages: workflow `condition`/`branch` (`eq`/`ne`/`in` on one field), ADR-010 access expression tree, form `x-nava-rule` | `internal/workflow/def/schema.json`, `internal/authz`, `internal/metadata/compile.go` | ADR-010 D11 wants one; its Q1 is open |
| Writes from workflows | `update_record.set` = raw field map; `Source=workflow` skips the authorizer and mask check (contract A1) | `schema.json`, `internal/records/pipeline/pipeline.go:131-141`, `recordports.go:179` | No business meaning, no per-action check; an AI can't be scoped to "only assign" |
| Workflow execution | Condition and branch steps resolved inside `NextStep` against a record read per call; activity results must be references only, except `Directive` | `interp/activities.go:200-256`, `workerguard/results.go:49-69` | Any new step must return ids only |
| Assignment | Tenant workflow `update_record`s `assignment_group_id`; no default routing | ADR-013-A2 A2-4, A2-5 | No round robin, load or skill routing; routing hidden in branches; no "why" |
| AI | ADR-012 accepted, not built (S36–S44 backlog) | ADR-012 D8, TICK-1328 | `apply.actions` has no contract yet |

### What we take from Palantir Foundry, and what we leave

| Foundry feature | What it does there | Taken? | Our form |
|---|---|---|---|
| Object types, properties | Schema of a real-world entity | Yes | Overlay on entity types (D2) |
| Link types | Typed relationships | Yes | `record_links` + virtual links over fixed columns (D3) |
| Interfaces | Shared shape implemented by many object types; links and actions can target an interface | Yes, limited | Property-role contracts; actions, rule sets, link ends may target an interface (D4) |
| Action types, submission criteria, rules, side effects | One-transaction typed edits, gated by criteria; notifications/webhooks after | Yes | D5–D7 |
| "Only allow edits via actions" | Object type edit mode | Yes | `edit_mode` per object type (D8) |
| Machinery | Process = graph of states on a state property; actions cause transitions; a Log object per tracked property gives durations and paths | Yes, without mining UI | Actions bound to state-model edges; `record_state_log` (D9) |
| Automate | Object conditions (added, modified, removed, threshold, time) → effects (action, logic, function, notification); at-least-once, retries, fallback | Yes, event conditions now; time and threshold later | Automations start a workflow or run an action through the outbox (D12) |
| Foundry Rules | Rules authored by business users; workflow owner configures inputs and outputs | Yes, the role split | `rule_author` permission edits rule sets only (D11) |
| AIP Logic / Agents | Tools: query objects, call functions, apply actions; staged proposals a human accepts | Yes | Propose-only tools, suggestions re-run as the acceptor (D14) |
| Action log | One log object per successful action: action version, user, edited objects, notifications, revert flag | Yes | Audit row is the action log, readable as a built-in object type (D15) |
| Ontology proposals and branches | Branch, review, merge before publish | Partly | Draft, impact report, optional second approver (D16) |
| Scenarios, derived properties, value types, Marketplace | What-if forks, computed props, reusable constrained types, packaged products | **Not now** | Non-goals (§12); revisit triggers listed |
| Functions (TypeScript/Python) | Tenant code | **No** | Closed Go strategy registry (D13); I8 |
| Datasets as object backing | Objects come from data pipelines | **No** | Records are the source |

## 3. Domain model

```mermaid
flowchart LR
  OT["Object type<br/>(entity type overlay)"] -->|implements| IF["Interface<br/>(property roles)"]
  LT["Link type<br/>(from, to, cardinality)"] --> OT
  LT --> IF
  AT["Action type<br/>(params, criteria, edits)"] -->|targets| OT
  AT -->|targets| IF
  PM["Process model<br/>(state edges to actions)"] --> AT
  RS["Rule set<br/>(first match to action)"] --> AT
  AU["Automation<br/>(condition to effect)"] --> AT
  WF["Workflow steps<br/>(action, rules)"] --> AT
  WF --> RS
  AI["AI step<br/>(propose only)"] --> AT
```

| Primitive | Storage | Authored by |
|---|---|---|
| Object type | Section of `ontology_versions.doc`; no new record storage | Tenant admin |
| Built-in object types `principal`, `group`, `org_unit`, `action_log` | Read-only views over existing tables | Platform |
| Link type | `record_links` (stored) or virtual over a fixed column | Tenant admin (virtual: platform) |
| Interface | `ontology_versions.doc` | Tenant admin; platform seeds `assignable`, `located`, `has_owner` |
| Action type | `ontology_versions.doc` | Tenant admin; templates seeded |
| Process model | `ontology_versions.doc` (edge → action map) + `record_state_log` | Tenant admin |
| Rule set | `ontology_versions.doc` | Tenant admin or `rule_author` |
| Automation | `ontology_versions.doc` | Tenant admin |
| Strategy | Go code, closed registry | Platform |

## 4. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1** | **One ontology document per tenant, versioned.** `ontology_versions (tenant_id, version, doc jsonb, state draft\|published, published_at, published_by, approved_by)`, FORCE RLS, PK `(tenant_id, version)`. Publish = optimistic version + audit in one transaction. Format `nava.ontology/v1`, additive within the major (ADR-008 D12). Validated by JSON Schema plus **Go semantic checks in the tenant transaction**: every key resolves, every referenced entity type, state, group and principal is the tenant's (RLS returns not-found otherwise). Caps (platform config, sized by SP-2): 200 object types, 400 link types, 500 action types, 100 rule sets × 200 rules, 100 automations, 50 interfaces per tenant. The compiled-ontology cache is keyed `(tenant_id, version)`. | Ontology spread across types, workflows and AI configs. Cross-tenant references (I1, I2). Unbounded config. Cache bleed across tenants (S7). |
| **D2** | **Object types are an overlay on any entity type, built-in or tenant-defined** (Q1, human). An object type's key equals the entity type key. It adds `description`, `title_property`, property descriptions, `implements: [interface]`, and `edit_mode` (D8). Deleting an entity type, or removing a property or state an ontology references, is refused at entity-type publish (422 `ontology_reference`, listing the referencing keys). A seeded "ITSM pack" adds tenant-editable `asset`, `site`, `contract` entity types and their ontology (TA Q1 gap: no `asset` on `main`). | A second copy of the data model. Silent breakage when a type changes. |
| **D3** | **Link types and the one link reader.** Stored links: `record_links (tenant_id, link_type, from_id, to_id, created_at, created_by, causation_id)`, PK `(tenant_id, link_type, from_id, to_id)`, index `(tenant_id, link_type, to_id)`, composite FKs `(tenant_id, from_id)` and `(tenant_id, to_id)` → `records (tenant_id, id)`, FORCE RLS with SELECT, INSERT (`WITH CHECK`) and DELETE policies, in `grants.yaml`, purge in both directions, in the FK/FORCE-RLS test (S7). **Reads go through one function in `internal/records`** that joins both ends and applies **each end's own entity-type read policy and masks**; an arch test fails any `SELECT` on `record_links` outside it (S1). A link whose other end is unreadable does not exist for that caller: same response as missing. Cardinality `one_to_many` is checked in the pipeline under the "to" record's row lock unless SP-1 finds a DDL-free index (owner: Postgres specialist; pending). Virtual links (`assignee`, `assignment_group`, `requester`, `org_unit`) map to existing columns and are never stored. A link end may be an interface (D4). | Leaking a hidden record or its title through a link (S1, I5). Cross-tenant links (I1). Purge blocked by dangling links. Tenant DDL (I8). |
| **D4** | **Interfaces.** An interface is a named set of property roles with types, e.g. `assignable = {team: group ref, assignee: principal ref, priority: integer}`. An object type implements it by mapping each role to one of its properties or fixed columns, checked at publish (types must match). Action types, rule sets, automations and link ends may target an interface; at run time they resolve the role to the concrete property of the record's type. No interface inheritance in v1. Platform seeds `assignable`, `located` (→ `site`), `has_owner`. | Writing "Assign to team" once per type when tenants define many types (needed because of Q1). |
| **D5** | **Action types.** `{key ^[a-z][a-z0-9_]{0,47}$ (N5), target (object type or interface), description, params, criteria, edits[], side_effects[]}`. **params:** JSON Schema 2020-12, `additionalProperties: false`, no record-id param naming the action's own target (the target is always the record the action runs on, set by Go, S4a); record references use `format: uuid` and are checked by a **Go semantic step** after schema validation and before criteria: the id is the tenant's, of the declared type, and **readable by the actor** (N4, S2, S5); `enum` ≤ 25 values (SP-3). **criteria:** D10 expression over `object`, `params` and, for user and AI sources, `caller`; failure → 422 `action_criteria_failed` with a **static** message (S3). **edits** (closed set): `set` (property ← param \| static \| `caller.id` \| `now`), `transition` (to a state; D9), `link` / `unlink` (link type, other end ← param). **side_effects:** outbox rows only (`notify`, `start_workflow`, `webhook` via ADR-011 egress) in the same transaction. | Raw field maps. Acting on another record through a prompt-injected id (S4a). A format validator with no tenant context (N4). Side effects outside the outbox (I6, I7). |
| **D6** | **Running an action = one pass of the I4 pipeline, with the source's own authorization.** REST: `POST /api/v1/records/{entity}/{id}/actions/{action_key}` with `If-Match` and `Idempotency-Key` (scoped to tenant + actor, bound to `action_key` + params hash; different body → 409, S7). Order: read the before-row under the actor's read predicate → **authorization by source** → params schema → Go semantic check → criteria → edits → defaults/computed → entity JSON Schema → declarative checks → commit + action log (D15) + outbox, one transaction. **Authorization by source:** `user` and `ai` need `write` (or ADR-010-A6 `transition` for a transition-only action) on the before-row and write mask on every edited property; `ai` runs as the ADR-012 D9 agent principal through a dedicated AI write port, **never** `recordports.Writer` (N2). `workflow` and `automation` keep contract A1: the authorizer is skipped, **criteria are the only gate**, and `caller` is undefined — an action that uses `caller.*` is refused at publish if any workflow, rule set or automation references it (N1). **Error parity (S2):** an unreadable or missing link target → `422 link_target_not_found`; a duplicate link is an idempotent success; a cardinality conflict → generic `422 link_cardinality`; unlinking a hidden or missing link → the same success. Every invocation carries I9 causation. | A second write path (I4). AI writes silently skipping the authorizer (N2). Existence oracles (S2). Duplicate writes (I7). Unbounded cascades (I9). |
| **D7** | **Criteria and parameter-source safety.** (a) Publish refuses criteria that compare a `param` with a `field` or `linked` value (S3). (b) For `user` and `ai` sources, `field` and `linked` leaves are evaluated **under the caller's read filter and mask**: a masked field is absent, links to unreadable records are not counted (S3). (c) A param sourced from `object.<property>` (in rule sets, automations or workflow steps) may feed only enum, state, group or principal params that pass the D1 tenant check; a record-reference param from object data is refused unless the action declares `allow_object_reference: true`, and then the pipeline requires the record's **requester** to be able to read the target (S5). | A user binary-searching a hidden value (S3). A requester steering a privileged workflow write by typing an id into their ticket (S5, confused deputy). |
| **D8** | **Edit mode per object type** (Foundry's "only allow edits via actions"). `edit_mode: open` (default for existing and seeded types; `PATCH` works as today) or `actions_only` (`PATCH` refuses every field except those listed in `free_fields`, 403 `edit_via_action`). Admin-only, audited. | Admins who want every change to have a named business reason having no way to enforce it. |
| **D9** | **Process model on the state machine** (Machinery). The existing entity-type state model stays the source of states and edges. The ontology may bind an edge to one or more action types (`process: {edges: [{from, to, actions: [..]}]}`); a `transition` edit must name a published edge. When an object type sets `transitions_via_actions: true`, a state change outside a bound action (PATCH, `update_record`, the A6 transitions route) is refused 422 `transition_requires_action`. Every state change writes `record_state_log (tenant_id, record_id, from_state, to_state, at, action_key, source, causation_id)` in the same transaction, FORCE RLS, read through the record's read predicate. Time-in-state and path reports read this log. Process mining (discovering unmodelled paths) is a non-goal. | No measurable time-in-state (SLA, reporting). State changes with no business reason. |
| **D10** | **One expression language.** The ADR-010 tree is the base (answers ADR-010 D11 Q1: **yes**). New leaves, all **not** `sql_safe` (access rules cannot use them until a separate amendment): `field` (JSON `data` property, schema-typed; ops `eq ne in lt le gt ge exists contains`), `param`, `linked` (`exists` or `count op n` over a link type, optional nested `where`, depth ≤ 2), `role` (an interface role on the record), `in_group_param` (a principal param is a member of a group param). Workflow `condition`/`branch` accept the old `{field, op, value}` (converted on read) or `when: <expression>`. Evaluated in Go inside an activity, against the record read in that activity (TA C1). | Three languages drifting apart. Replay reading live data (I6). |
| **D11** | **Rule sets** (assignment and routing). Ordered `{name, when, action, params}`, **first match wins**, mandatory `default` (an action or `none`). `params` are literals, `object.<property>` or `role.<name>` paths (subject to D7c), or `strategy: {kind, group_param, fallback}`. **Rule-author role (Foundry Rules split):** a tenant permission `ontology.rule_author` lets a user edit the `rules` of rule sets (`when`, `params`, order) through a draft and publish, but not action types, interfaces, link types, automations or rule sets' `action` allow-list (`allowed_actions` set by the admin). | Routing buried in workflow branches. Business users needing full admin rights to change a routing table. |
| **D12** | **Automations** (Foundry Automate, event conditions only). `{key, target, on: created \| updated \| state_entered \| linked \| unlinked, when, effect}` where effect = `start_workflow {definition}` or `run_action {action, params}`. The pipeline evaluates `on`+`when` in the committing transaction and writes **an outbox row**; the relay starts the workflow or a system workflow that runs the action (I6: nothing starts a workflow except the relay). Delivery is at-least-once and idempotent by `(outbox id)`. Automations count I9 depth. Threshold and time conditions ("30 days before `end_date`") are **deferred** to the scheduler decision (ADR-001 D22 has no Schedules in M1; Q5). The existing workflow trigger (`record.created`/`record.updated` + entity) gains an optional `when` and becomes a special case of an automation. | Every reaction needing a whole workflow definition. Starts outside the outbox (I6). |
| **D13** | **Strategies are Go, not tenant code.** `fixed`, `round_robin` (cursor `assignment_cursor (tenant_id, rule_set, rule_name, group_id, position)`, FK `(tenant_id, group_id)` → groups, read `FOR UPDATE` in the apply transaction), `least_open` (open-record count per member, one indexed query, ties by principal id), `skill_match` (link type `principal —has_skill→ skill`). No eligible member → the rule's `fallback` (an action or `leave_unassigned`), a validation outcome, never a retry loop (ADR-013-A2 A2-5). | Tenant code (I8). Double assignment (cursor under lock, TA B1). Retry storms on an empty group. |
| **D14** | **Workflow steps and the single `apply` activity** (TA B1). `nava.workflow/v1` gains `action {action, params, next, on_rejected}` and `rules {rule_set, next, on_rejected, on_no_match}`. Each is resolved by **one** activity, `ApplyStep`, in **one** pipeline transaction: read the record, evaluate the rule set, run the strategy (cursor `FOR UPDATE`), apply the edits, write the action log and outbox rows. It returns only a step UUID from the version's step-id map; a new Directive kind `apply {step, next, on_rejected, on_no_match}` carries the targets. Rule names, action keys and params never enter history. Idempotency key stays `wf:<workflow id>:<step id>` (TA C2). **Pinning (TA Q2):** `ontology_version` is a column on the workflow definition-version row with an FK to `ontology_versions (tenant_id, version)`; workflow publish checks every key resolves and step params type-check; not in the start payload (`DisallowUnknownFields`). Authorization and masks stay current (ADR-010 D9). Ontology publish lists workflows that reference changed keys and the console offers a re-pin. **Rollout (N3):** release N ships workers that understand `apply`; release N+1 allows publishing definitions that use it (ADR-012 D1 rule). `update_record` stays valid. | Guard rejection of non-reference results (B1). TOCTOU between evaluation and edit. Pinned versions purged from under runs (R3). Old workers failing new runs (N3). |
| **D15** | **Action log (decision capture).** The audit row of every action run is the action log: `action_key`, `ontology_version`, action source (`user`, `workflow`, `automation`, `ai`), actor, raw params, edited record ids and properties, link changes, outbox ids, rule-set trace (`rule_set@rule_name` + each rule's pass/fail), and a `reverted_by` link when a later action reverses it. Exposed read-only as the built-in object type `action_log` (linked to the records it edited) for the console, reports and AI read tools. **Masked when read, per reader** (S6): params and trace values a reader cannot read are redacted; for non-admins the trace shows pass/fail per rule only, and `linked` steps never show counts. `GET …/records/{id}/decisions` lists them under the record's read predicate. | "Why was this assigned to X?" being unanswerable. Leaking masked values to later readers (S6). |
| **D16** | **Draft, impact report, publish** (Foundry proposals, simplified). Ontology edits are made on a draft version. Publish shows an **impact report**: workflows, rule sets, automations and AI steps that reference changed or removed keys, and records whose `edit_mode` or `transitions_via_actions` would change behaviour. A tenant setting `ontology.require_second_approver` (default off) requires a different admin to approve before publish. Branch-and-merge is a non-goal. | Publishing a change without seeing what it breaks. |
| **D17** | **AI steps propose actions; they never write fields.** ADR-012 `apply.fields` is retired before it ships; `apply.actions` = up to **20** action keys (SP-3). Tools given to the model: (a) read tools over object sets the agent principal may read, masked (ADR-012 D9), including link traversal through the D3 reader and the `action_log` type; (b) one `propose_<action_key>` tool per listed action, whose schema is a **projection** of the action's params (`type`, `required`, `description`, `format: uuid`), with **no record-id field** for the target (S4a). Go is the authoritative check: params schema, semantic check, criteria, confidence ≥ the step's threshold, autonomy (ADR-012 D8). `suggest` stores a suggestion; **accepting re-runs D6 as the accepting user** (`Source=user`, `If-Match` on the current version, criteria again; S4b). Suggestions are read only under the record's read predicate, params masked per reader (S4c). `apply`/`act` run with `Source=ai` as the agent principal (N2). `ai_classify` outputs an enum that a rule set or branch reads. | An LLM writing arbitrary fields or acting on another record. A human approving through the agent's rights. Trusting model output without a gate. |
| **D18** | **AI may not author the ontology** in this ADR. Ontology documents join ADR-012 D8's list of things AI can never change. AI-drafted ontology changes are a later amendment (like ADR-012-A1). | A model granting itself new verbs. |

### Example (ITSM pack excerpt)

```json
{
  "format": "nava.ontology/v1",
  "interfaces": {
    "assignable": { "roles": { "team": { "type": "group_ref" }, "assignee": { "type": "principal_ref" } } }
  },
  "object_types": {
    "incident": { "description": "Something is broken for a user.", "title_property": "summary",
      "implements": { "assignable": { "team": "assignment_group_id", "assignee": "assignee_id" } },
      "edit_mode": "open", "transitions_via_actions": false },
    "contract": { "description": "A support contract with a customer.", "title_property": "name",
      "implements": { "assignable": { "team": "owner_group", "assignee": "account_manager" } } },
    "site": { "description": "A physical location.", "title_property": "name" }
  },
  "link_types": {
    "affects": { "from": "incident", "to": "asset", "cardinality": "many_to_many", "inverse_key": "affected_by" },
    "covers": { "from": "contract", "to": "site", "cardinality": "many_to_many", "inverse_key": "covered_by" }
  },
  "action_types": {
    "assign_to_group": { "target": "assignable",
      "description": "Give the item to a team, optionally to one person in it.",
      "params": { "type": "object", "additionalProperties": false, "required": ["group"],
        "properties": { "group": { "type": "string", "format": "uuid", "x-nava-ref": "group" },
                        "user": { "type": "string", "format": "uuid", "x-nava-ref": "principal" },
                        "reason": { "type": "string", "maxLength": 500 } } },
      "criteria": { "any": [ { "not": { "param": { "name": "user", "op": "exists" } } },
                             { "in_group_param": { "principal": "user", "group": "group" } } ] },
      "edits": [ { "set": { "role.team": { "param": "group" } } },
                 { "set": { "role.assignee": { "param": "user" } } } ] }
  },
  "rule_sets": {
    "incident_routing": { "target": "incident", "allowed_actions": ["assign_to_group"], "rules": [
      { "name": "eu_network", "when": { "all": [ { "field": { "path": "category", "op": "eq", "value": "network" } },
                                                 { "under": { "org_unit": "eu" } } ] },
        "action": "assign_to_group",
        "params": { "group": "g-eu-network", "user": { "strategy": { "kind": "least_open", "group_param": "group", "fallback": "leave_unassigned" } } } },
      { "name": "covered_site", "when": { "linked": { "link": "affects", "exists": true,
          "where": { "linked": { "link": "located_at", "exists": true } } } },
        "action": "assign_to_group", "params": { "group": "g-field-service" } } ],
      "default": { "action": "assign_to_group", "params": { "group": "g-service-desk" } } }
  },
  "automations": {
    "route_new_incident": { "target": "incident", "on": "created", "effect": { "start_workflow": { "definition": "incident_triage" } } }
  }
}
```

### Execution: a `rules` step

```mermaid
sequenceDiagram
  participant R as Relay
  participant W as Workflow interpreter
  participant A as Activity ApplyStep
  participant P as Write pipeline
  R->>W: start from outbox row, definition version pins ontology version
  W->>A: rules step id
  A->>P: one transaction
  P->>P: read record, first-match rule, strategy with cursor FOR UPDATE
  P->>P: criteria, edits, action log, state log, outbox rows
  P-->>A: committed
  A-->>W: next step id only
```

### Execution: an AI step

```mermaid
sequenceDiagram
  participant W as Workflow AI step
  participant M as Model
  participant T as Tool executor
  participant G as Go output gate
  participant P as Write pipeline
  W->>T: read tools plus propose tools for listed actions, target fixed by Go
  M->>T: read incident, follow affects link through the link reader
  M->>T: propose assign_to_group with group and confidence 0.82
  T->>G: params schema, semantic check, criteria, threshold, autonomy
  G-->>W: suggest mode stores a suggestion
  G->>P: apply mode runs as agent principal, Source ai
```

Accepting a stored suggestion later is a fresh `POST …/actions/{key}` by the accepting user.

## 5. Options considered

| Option | Why it lost |
|---|---|
| **A. Ontology as configuration (recommended)** | — |
| **B. Actions + one expression language only** | No links, no routing explainability, no process timing. Kept as phase 1 of A. |
| **C. External graph DB / RDF-OWL / rules engine (Neo4j, Drools, OPA)** | New vendor with no owner; data leaves the I4 pipeline; a second authorization surface (I5); Rego is tenant code in effect (I8). |
| **D. Tenant scripts (Goja, or Foundry-style TS/Python functions)** | I8; opaque to the AI and to explainers; needs a sandbox; Goja is not a dependency. |
| **E. Extend `update_record` and let AI call it** | AI could write any field; no business vocabulary or per-action check. |
| **F. Forward-chaining inference** | Non-termination risk; chaining already exists through workflows, bounded by I9. |
| **G. Two activities: evaluate rules, then run the action** (rev 0) | Guard refuses non-reference results; cursor race (TA B1). |
| **H. Allow-list Milestone 1 to tickets, people, teams, assets** (CTO default, Security preference) | Overruled by the human's Q1 answer. The risk it guarded against (more ACL pairs per link) is handled by the one link reader (D3) and caps (D1). |
| **I. Full Foundry-style branches and merge for the ontology** | Heavy for tenant admins; draft + impact report + optional second approver covers the need (D16). |

## 6. Invariants touched

| Inv. | How it holds | Check |
|---|---|---|
| I1 | New tables `ontology_versions`, `record_links`, `record_state_log`, `assignment_cursor` have `tenant_id`, FORCE RLS, composite FKs, tenant-leading keys; cache keyed `(tenant_id, version)` | CI-1 |
| I2 | IDs in the ontology and in params checked as the tenant's in the tenant transaction; tenant never from params | CI-1, CI-7 |
| I3 | Grants via `grants.yaml`; no new role | manifest test |
| I4 | Actions, rules and automations write only through the pipeline; arch tests for writes and `record_links` reads | CI-2 |
| I5 | One link reader applying each end's policy; criteria under the caller's filter; masks on read for action log and explain | CI-3a/b, CI-12, CI-14 |
| I6 | `ApplyStep` returns ids only; automations start via outbox; version pinned on the definition (stability, not replay — evaluation is already in activities, TA C1); two-release rollout | CI-5 |
| I7 | Idempotency keys; outbox side effects; automation dedup by outbox id | CI-4 |
| I8 | Config only; strategies are platform code; AI proposes only listed actions on its own record; AI cannot author ontology | CI-6, CI-13 |
| I9 | Action side effects and automations carry causation and depth | CI-8 |

## 7. Risks and accepted residuals

| # | Risk | Owner | Revisit trigger |
|---|---|---|---|
| R1 | `linked` conditions and `least_open` slow on large fan-out | Postgres & Data Modeling Specialist | SP-2 p95 > 50 ms for `ApplyStep` at 800k records, 10k links/record |
| R2 | Admin learning curve (CP-SN-04, CP-SN-05) | Technical Lead (console) | X1a regresses |
| R3 | Pinned ontology versions live long | SA | A run older than 30 days on a non-current version; FK prevents purge |
| R4 | `least_open` counts are approximate under concurrency (round robin is exact) | SA | Accepted |
| R5 | Model picks a valid but wrong action with high confidence | ADR-012 owner | Shadow-run disagreement above threshold |
| R6 | Workflow and automation sources skip the authorizer (contract A1); criteria are the only gate | SA + Security | Any action used by workflows that reaches a field outside the record's own type |
| R7 | Tenant-defined types multiply ACL pairs per link | Security | A tenant above 50 link types; CI-3a covers every type pair in the fixture |

## 8. Test / acceptance spec

| CI | Test | Catches |
|---|---|---|
| CI-1 | Cross-tenant: ontology naming tenant B's group/state/type → 422; cross-tenant link insert, unlink, delete refused; purging a record with incoming links succeeds and removes them | I1, I2, S7 |
| CI-2 | Arch: only `internal/records` writes `records`/`record_links`/`record_state_log` or SELECTs `record_links` | I4, S1 |
| CI-3a | Link list, `linked` leaf, AI read tool, explain: other end hidden → no row, same as missing; both directions; every type pair in the fixture | S1, I5 |
| CI-3b | `link` to unreadable, missing, and hidden-duplicate targets → identical status and body | S2 |
| CI-4 | Same idempotency key → one write, one action log, one outbox row; different body → 409 | I7, S7 |
| CI-5 | Publish ontology v2 mid-run: the run keeps v1 behaviour; old worker never receives an `apply` directive before release N+1 | I6, N3 |
| CI-6 | AI step listing only `assign_to_group` cannot set `priority` | I8 |
| CI-7 | Params naming another tenant's group → 422 even with a valid schema | I2, N4 |
| CI-8 | `start_workflow` side effect or automation loop hits the I9 depth limit with a typed error | I9 |
| CI-9 | Go/SQL agreement fuzz unchanged for `sql_safe` kinds; new leaves refused in access rules | ADR-010 D11 |
| CI-10 | 50 concurrent `rules` steps with round robin: per-member counts differ by ≤ 1 | D13, B1 |
| CI-11 | AI `apply` of an action whose edited field is outside the agent role's write mask → 403 | N2 |
| CI-12 | Criteria oracle on a masked field or hidden link → refused at publish or evaluated as absent | S3 |
| CI-13 | Proposal naming another record id fails schema; accepted suggestion runs as the acceptor; acceptor without `write` → 403 | S4 |
| CI-14 | Non-admin explain and action-log reads never return masked values | S6 |
| CI-15 | `transitions_via_actions: true` refuses PATCH state changes; every state change writes one `record_state_log` row | D9 |
| CI-16 | Rule author can edit rules and order, cannot change actions, `allowed_actions`, links or automations | D11 |
| CI-17 | Object param from requester-typed data into a `link` edit refused unless declared, then requires requester read | S5 |

**API test scenarios** (testing-ci rule) for `POST …/actions/{key}`, `GET …/records/{id}/decisions`, `GET/POST /api/v1/ontology/versions`, `POST /api/v1/ontology/versions/{n}:publish`: every documented status; invalid input writes nothing; idempotent replay writes once; cross-tenant refused.

## 9. Spikes

| Spike | Question | Status |
|---|---|---|
| SP-1 | Per-link-type `one_to_many` without tenant DDL | Postgres specialist, pending; fallback in D3 |
| SP-2 | `ApplyStep` with `linked` + `least_open` at 800k records, 10k links/record | Design spike, **needs a CPU slot** |
| SP-3 | Tool count vs. context | **Settled analytically by TA:** fits at N ≤ 20 with enum ≤ 25; tool-selection accuracy (wrong-tool ≤ 2 % at N = 20) folds into ADR-012 SP-1 |

## 10. Phases (for the Technical Lead; not a task graph)

1. **Ontology core + actions:** D1, D2, D4, D5–D8, D10, D15, D16; REST action route; console editor; ITSM pack. Release N for the `apply` directive.
2. **Process and rules:** D9, D11, D13, D14 (publish in release N+1); explain via the action log.
3. **Links and automations:** D3, D12, `linked` leaf, `skill_match`.
4. **AI binding:** D17, D18, folded into ADR-012 S38/S40/S42.

**Backlog impact (applied by the plan after acceptance):** TICK-1360 (P13-22) and TICK-1361 (P13-23) change to D17; TICK-1354 (P13-16) gains `apply.actions` = ontology keys and the `apply` directive; S40 (TICK-1333) routes through a rule set. S36 (TICK-1329), S37 (TICK-1330), S39 (TICK-1332) are unaffected.

## 11. Competitive Gate (ADR-008)

- **Axis moved:** X2a — a new routing rule or business action is one publish, zero code (today: edit workflow branches). Method M-X2 (planned). X1a — the ITSM pack seeds a routed flow (target, planned).
- **Avoids:** CP-FW-04 (skill-based routing, approvals and custom objects locked to top tiers — here at every tier); CP-FW-02 (shallow workflow depth); CP-SN-03 (upgrade rework — additive ontology); CP-FW-05 (data silos — one model links tickets, contracts, sites, assets).
- **At risk:** CP-SN-04/05 (specialist admins) — mitigated by the pack, rule-author role and console; R2.
- **Result:** `PASS with accepted risk CP-SN-05: one more config concept; owner TL (console); revisit if X1a regresses.`

## 12. Non-goals (with revisit triggers)

| Non-goal | Revisit when |
|---|---|
| Time and threshold automations | The scheduler decision (Q5) lands |
| Process mining (discovering unmodelled paths) | Three tenants ask, or `record_state_log` exceeds 6 months of data |
| Derived properties (computed through links) | A report needs a link-traversing column at list speed |
| Value types | Two tenants need the same constrained type on many entity types |
| Scenarios (what-if forks) | Capacity or planning use cases enter the roadmap |
| Branch-and-merge for the ontology | Tenants with more than one admin team report publish conflicts |
| AI-drafted ontology changes | After ADR-012-A1 ships and its two-person flow is proven |

## 13. Response — round 1

| Item | Resolution |
|---|---|
| **TA B1** (blocking) | **Accepted.** Single `ApplyStep` activity, one transaction, step-id result, new `apply` directive (D14). Cursor read `FOR UPDATE` in that transaction (D13). Option G records the rejected split. |
| TA N1 | Accepted: D6 states `workflow`/`automation` skip the authorizer (contract A1), criteria are the only gate, `caller.*` refused at publish for referenced actions. R6 records the residual. |
| TA N2 | Accepted: D6/D17 require `Source=ai` + agent principal through a dedicated port; CI-11. |
| TA N3 | Accepted: two-release rollout in D14; CI-5 extended. |
| TA N4 | Accepted: `format: uuid` + `x-nava-ref`; Go semantic step (D5). |
| TA N5 | Accepted: key regex (D5); 20-tool cap and 25-value enum cap (D17, D5). |
| TA Q2 | Accepted as proposed: pin on the definition version with an FK; not in the start payload (D14). §6 now says pinning is for stability, not replay. |
| TA Q1 gap (no `asset`) | Seeded ITSM pack (D2). |
| Security S1 | Accepted: one link reader in `internal/records`, per-end policy and masks, read arch test, CI-3a (D3). |
| Security S2 | Accepted: read on the other end; identical errors (D6); CI-3b. |
| Security S3 | Accepted: publish refusal of param-vs-field comparisons; caller-filtered evaluation; static messages (D7); CI-12. |
| Security S4 | Accepted: target fixed by Go, no id field; acceptance re-runs as the acceptor; suggestions under read predicate (D17); CI-13. |
| Security S5 | Accepted: object-sourced params limited; record refs need declaration + requester read (D7c); CI-17. |
| Security S6 | Accepted: mask on read per reader; pass/fail-only trace for non-admins (D15); CI-14. |
| Security S7 | Accepted: DDL in D3/D13/D1; idempotency scoping (D6). |
| **Q1** | **Decided by the human** (2026-12-14): tenant-defined object types (contracts, sites, products) are in scope. This overrides the Milestone 1 default. Security's narrow-list concern is met by mechanism (D3 one reader, CI-3a over every type pair) and caps (D1); R7 records it. |
| New in this revision (human direction: "refer to Foundry, take what suits") | D4 interfaces, D8 edit mode, D9 process model + state log, D11 rule-author role, D12 automations, D15 action log, D16 draft + impact report. These are new scope, **not** responses to blocking items; reviewers may object to them in the re-check only where they touch isolation or the B1 mechanism. |

## 14. Open questions

| Q | Question | Who |
|---|---|---|
| Q3 | Hold ADR-012 S38/S40/S42 for phase 1's action contract (recommended)? | Technical Lead; human only if timeline vs. correctness |
| Q4 | Which side effects ship in phase 1 (`start_workflow` only is recommended; `notify` with S73; `webhook` after ADR-011 egress)? | Technical Lead |
| Q5 | Time-based automations need a scheduler; ADR-001 D22 has no Temporal Schedules in M1. Separate RFC, or a durable timer workflow per record? | CTO routes; separate RFC recommended |
| Q6 | Default `edit_mode` for **new** tenant-defined types: `open` (proposed, matches today) or `actions_only` (Foundry's default)? | Technical Architect / human preference |

## Assumptions not verified

- SP-1 (link cardinality without DDL) is pending from the Postgres specialist.
- Foundry behaviour was read from public docs on 2026-12-14 (ontology core concepts, action types, submission criteria, action log, interfaces, Machinery, Foundry Rules, Automate, AIP Logic, Agent Builder core concepts, ontology proposals, scenarios, value types, structs, derived properties, Marketplace). We copy concepts, not behaviour; nothing here depends on Foundry being right.

## Changelog

- **rev 1 (2026-12-14):** Q1 answered by the human (tenant-defined types in scope). TA B1 fixed (`ApplyStep`), N1–N5 and Q2 folded in. Security S1–S7 folded in, with CI-3a/b and CI-11 to CI-17. Foundry adoptions: interfaces (D4), edit mode (D8), process model and state log (D9), rule-author role (D11), automations (D12), action log (D15), draft and impact report (D16). Decisions renumbered D1–D18. SP-3 closed.
- **rev 0 (2026-12-14):** first draft.
