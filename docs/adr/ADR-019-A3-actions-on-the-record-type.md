---
type: adr-amendment
id: ADR-019-A3
title: "Amendment A3 to ADR-019 D1 to D9, D12 and D13, and to ADR-019-A1: actions and routing rules belong to one record type; no ontology_versions"
status: ACCEPTED
accepted: 2026-12-17 (Solution Architect verdict, TICK-1595)
date: 2026-12-17
issue: TICK-1595
rfc: RFC-046 (docs/adr/ADR-019/A3/rfc/RFC-046-actions-on-the-record-type.md)
supersedes: none
amends: "[[ADR-019-tenant-ontology]] D1 (replaced), D2 (templates, title field), D3 (where link types are published, when they return), D4 (targets), D5 and D6 (hidden fields in criteria), D7 (one new condition), D8 and D9 (where rule sets live, the pin, a removed rule set), D12 (version stored), D13 (which version an AI step uses, a person's approval); annex section 3. [[ADR-019-A1-assignment-fairness-and-link-cap]] A1-2, A1-3 and its publish scenarios (where they are published, not what they do)"
evidence: "Read from main at 7b9b96ac5 and from PR #1315 as it stood on 2026-12-17; checked again on 2026-12-21 against main at 8e9e9bc80 (ADR-019-A1 as merged, ADR-019-E1, S77, S78). The Postgres specialist tested the locks on PostgreSQL 16.10 with simplified tables (docs/adr/ADR-019/A3/critique/postgres-round1.md). No timing: none of this is built."
---

# ADR-019 amendment A3: actions and routing rules on each record type

> **Status: ACCEPTED, 2026-12-17,** by the Solution Architect (TICK-1595). The owner (vknavaladi) approved the direction the same day. The Technical Architect, the Security & Multi-Tenancy Reviewer and the Postgres & Data Modeling Specialist approve the revised text, and the CTO settled the one disagreement ([reviews and answers](ADR-019/A3/critique/)). ADR-019-A1, which it also amends, merged first (PR #1315, 2026-12-21).
>
> **Amended by [[ADR-019-A2-unfinished-links-and-load]]** (ACCEPTED 2026-12-25, TICK-1592): `finished_states` and `paused_states` take the place of `open_states` in the document (A3-2, A3-4, A3-13), as open point 4 below foresees.
>
> **Amended by [ADR-012-A3](ADR-012-A3-one-exit-from-an-ai-step.md) (ACCEPTED 2026-12-28).** A3-10: when the gate stores a suggestion, the workflow stays at the AI step and waits for a person. `on_suggested` is removed.
>
> **Erratum [ADR-019-E2](ADR-019-E2-limits-version-check-switched-off-null.md) (ACCEPTED 2026-12-30).** A3-14: more limits, with the full list in [`docs/architecture/entity-actions.md`](../architecture/entity-actions.md). "Order of checks": for a person, 428 and 412 come between steps 1 and 2. A3-4: publish refuses `null` in a condition.

> **Amended by [ADR-032](ADR-032-approvals-on-tickets.md)** (ACCEPTED, 2027-01-01; not built yet). The actions document gets a part `approvals`: which states need approval, and by which teams. Changing it through a host application is refused.

> **Amended by [ADR-034](ADR-034-one-main-workflow-per-record-type.md)** (ACCEPTED, 2027-01-01; not built yet). A3-2, A3-4: the actions document gets a part `moves`: who may make a move, or that it is closed. A `closed` rule may name a move that the type does not have yet. Changing `moves` through a host application is refused.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001 I1–I9 instead.

**What changes:** an administrator opens one kind of record, such as "incident", and edits two things there: its named actions, such as "assign to team", and its routing rules, which decide which team or person gets a new record. The plan for one shared document about the whole business is dropped. Three gaps in that plan are closed too: an action could pass a condition on a field the person can't see, nothing checked that a chosen person is in the chosen team, and an AI could start a chain of automatic steps without a person's approval.
**Why:** connections between records, such as a contract and its sites, were the main reason for a shared document, and they are postponed. What is left belongs to one kind of record, and one bad edit shouldn't block all the others. Nothing is built yet, so the change costs little now.
**What you'll see when it's done:** change a routing rule on "incident" and only "incident" is checked and changed. Tighten what an action requires, and a change that an AI suggested earlier, and that still waits for a person's approval, must meet the new requirement too.

**Codes used below:**
- [**ADR-019**](ADR-019-tenant-ontology.md) = the accepted design for actions, rules and date starts. Its parts: **D1** one document for the tenant, the "**ontology**", stored in `ontology_versions`; **D2** record types; **D3** links; **D4** actions; **D5** running one; **D6** criteria; **D7** the condition language; **D8** rule sets; **D9** workflow steps; **D10** when a workflow starts; **D11** starting on a date; **D12** why a record changed; **D13** what AI may propose; **D14** every new step ships in two releases. **CI-n** = its acceptance tests, not build jobs.
- **[A1](ADR-019-A1-assignment-fairness-and-link-cap.md)** = its first amendment. **A1-1** who can be assigned; **A1-2** which states count as open; **A1-3** a kept count of each person's records, which the first `least_open` rule of a type fills (the **fill**), or publish fails with `publish_busy`; **A1-11** what is recorded when nothing ran. **A2** = its second, still proposed ([PR #1324](https://github.com/Navaladi2019/TicketingSystem/pull/1324)). **A3-n** = the rules here; **Pn** = the RFC's numbers for them. **ADR-010** = access rules, **ADR-012** = AI in workflows, **ADR-001** = the platform's ground rules, **I1 to I9**.
- **S79 to S84** = the stories that build ADR-019: S79 and S80 actions, S81 and S82 routing, S83 and S84 links. **S40** = the first AI step. **TICK-1360** = the task that checks and runs what an AI proposes. **AR-…** = an accepted risk.
- **Type** = a record type (entity type), such as incident. **Tenant** = one customer. **Action** = a named change with typed **inputs**, **criteria** (conditions that must hold), **edits** and **side effects**; the only side effect so far is `start_workflow`. **Rule set** = an ordered table "when this, take that action". **Strategy** = how a rule picks a person: `fixed`, `round_robin`, `least_open` (fewest open records).
- **Document** = one type's actions and rule sets, new here. **Current** = its newest version. **Pin** = the document version a workflow version was published against.
- **`ApplyStep`** = the one database transaction that runs a workflow's `action` or `rules` step. **`on_rejected`**, **`on_no_match`**, **`on_error`** = where a workflow goes next when criteria fail (at an AI step: when a person rejected its proposal), when no rule gave it anything to do, and when an AI step can't go on. *(`on_suggested` was here; ADR-012-A3 removed it.)*
- **Autonomy** = an AI step's setting: `suggest` (a person decides) or act by itself. **Suggestion** = a stored proposal waiting for a person, the **accepter**. **Agent** = the account an AI step acts as. **Gate** = the checks in Go on everything an AI proposes.
- **Mask** = the fields a reader may not see. **Hidden category** = a record's category the reader may not see; every field that belongs to the category is then masked too. **`x-nava-ref`** = a mark on an input that says it names a person or a team, so that Go checks it exists in this tenant. **Signal** = the message, sent through the **outbox** (the table of follow-up work), that wakes a waiting workflow. **Row security** = PostgreSQL itself hides other tenants' rows. **`nava_app`**, **`nava_worker`** = the database roles of the API and of the workers. **`decisions`** = the API that shows why a record changed; **`action_run`** = the audit entry behind it.

## Decision

| # | Rule |
|---|---|
| **A3-1 · one document per type** (P1; replaces D1) | New table `entity_action_versions`, one row per type and version. Rows never change. `PUT` with `If-Match` publishes the next version, as access rules do today (`acl_versions`). There is no draft, no tenant-wide document and no `ontology_versions`. **Only tenant admins publish.** Two exceptions (A3-11), both our own code writing version 1 only: onboarding, and the operator command `reconcile-default-actions`. AI never publishes: the document joins ADR-012 D8's list of things AI can't change. |
| **A3-2 · what is in it** (P2) | Format `nava.actions/v1`: `actions`, `rule_sets`, `open_states`. They are checked and switched together, so a rule can't name an action that is gone. |
| **A3-3 · an action belongs to its type** (P3, P11; changes D4) | `targets` is gone. Keys are unique per type. The same action on five types is written five times; the owner accepted that. |
| **A3-4 · publish checks** (P4) | Every field, state, team, person and workflow named must be this tenant's. An unknown id and another tenant's id get the same answer. D6 stands: no criterion compares an input with a stored field. A rule uses only actions in the same document. `start_workflow` names only a workflow of the same type. Parts not built yet are refused (`not_available`): rule sets and `open_states` until S82, links and any side effect but `start_workflow` until their own story. *(`null` in a condition is refused too: [ADR-019-E2](ADR-019-E2-limits-version-check-switched-off-null.md), E2-4.)* |
| **A3-5 · the pin** (P5; replaces D9's) | `workflow_definition_versions` gains `action_version`, which may be empty. Publishing a workflow sets it to the current version if the workflow has an `action` step, a `rules` step or an AI step that lists actions. For a `rules` step it is only a record, so that the publish report finds the workflow; the step still runs the current version. A foreign key makes PostgreSQL refuse a version of another type or tenant. |
| **A3-6 · which version runs** | `action` step: the pin. `rules` step: the current one. A person: the current one. **An AI step: both, and both must agree** (A3-7). [Details](#which-version-runs). |
| **A3-7 · AI: the pin is the most it may do, and the current version can only take away** | Five checks, all of which must hold: (1) the action is in the pin **and** in the current version; (2) its edits and side effects are equal in both; (3) the proposed input values are valid against **both** versions' inputs; (4) the **pinned** criteria pass; (5) the **current** criteria pass. The pinned edits are the ones that run. [What counts as a change](#what-counts-as-a-change-a3-7). |
| **A3-8 · a hidden field refuses** (P8; tightens D5, D6) | If the criteria name a field that the caller's **effective** mask hides, anywhere in the tree, the action is refused before any criterion is evaluated, with the ordinary 422 `action_criteria_failed`. The effective mask includes the masks computed for a hidden category (`internal/authz/category.go`), not only the stored ones. Criteria may use only `all`, `any`, `not`, `field`, `param`, `member_of` and `in_group_param`, so every record field they read is named as a mask names it. Publish refuses the rest. This applies to people, to the agent and to the accepter. Workflows have no mask, so it doesn't apply to them. |
| **A3-9 · "is in the chosen team"** (P9; adds to D7) | New condition `in_group_param: {principal: <input>, group: <input>}`. True only if the person has a row in `group_members` for that team, the team still exists, and the person is neither removed nor disabled. Both must be **required** inputs of that action, so the condition never meets a missing one. Allowed in action criteria only; refused everywhere else. |
| **A3-10 · a person always approves an AI action that starts a workflow** (P10) | If the action has a `start_workflow` side effect, the gate stores a suggestion, and the step waits for a person *(ADR-012-A3; until then: "and takes `on_suggested`")*, whatever the autonomy or confidence. The gate enforces it at run time, so no setting switches it off. **The accepter must be a person:** `principals.kind = 'user'`, read in the transaction, both when accepting and when the step runs. Otherwise 403 and no signal. This applies to **every** suggestion, not only these. |
| **A3-11 · two ready-made actions** | `assign_to_team` and `assign_to_person`, for incident, request and change. New tenants get them at onboarding, existing tenants through an operator command, and only for a type that has no document yet. [Details](#ready-made-actions-a3-11). |
| **A3-12 · a removed rule set** (P6) | Publish refuses to remove a rule set that the current version of any workflow names: rule `rule_set_in_use`. If an older workflow version still reaches the missing rule set, the step changes nothing and takes `on_no_match`, which publish now requires on every `rules` step. Its `action_run` entry says `not_run`; admins see the reason `rule_set_removed`, others see no reason (A1-11). |
| **A3-13 · `open_states`** | A1-2's list is a top-level part of the document. `least_open` reads it from the same version as the rule. |
| **A3-14 · limits per type** | 50 actions, 10 rule sets, 200 rules in a rule set, 256 KiB for the document. Per action: 20 inputs, 20 edits, 5 side effects. They replace D1's limits per tenant. *(More limits, and where the full list is: [ADR-019-E2](ADR-019-E2-limits-version-check-switched-off-null.md), E2-1.)* |
| **A3-15 · links, if they return** (P7) | Link types get their own small publish route for `record_link_types`. The shared document doesn't come back for them. |
| **A3-16 · one `round_robin` cursor per type** | Rule sets are now unique per type, so the cursor's key is `(tenant_id, entity_definition_id, rule_set, rule_name, group_id)`. Its foreign keys are `(tenant_id, entity_definition_id)` → `entity_definitions` and `(tenant_id, group_id)` → `groups`. Two types with the same rule and team don't share turns or a lock. |

### The table

| `entity_action_versions` | |
|---|---|
| Columns | `tenant_id`, `entity_definition_id`, `version` (from 1), `doc json`, `doc_sha256`, `published_by`, `published_at`. All `NOT NULL` except `published_by`, which is empty only for a version written by onboarding or the operator command |
| Keys | Primary key `(tenant_id, entity_definition_id, version)`. Foreign keys `(tenant_id, entity_definition_id)` → `entity_definitions` and `(tenant_id, published_by)` → `principals` |
| Checks | `doc_sha256` is the hash of the stored bytes, as on `workflow_definition_versions`. The document is an object of at most 262,144 bytes |
| Row security | Forced. One select policy for both roles and one insert policy for `nava_app`, each with the usual tenant test. No update or delete policy |
| Rights | `nava_app`: select, insert. `nava_worker`: select. Nobody else |
| Audit | Audited, written only by `nava_app`. New subject type `entity_actions`; `subject_id` is the type's id. It joins `audit_log`'s check in the migration that adds `action_run` |

**The pin.** One `ALTER TABLE workflow_definition_versions` adds `action_version integer` and the foreign key `(tenant_id, trigger_entity_definition_id, action_version)` → `entity_action_versions`.
- Existing rows have an empty pin, so the key has nothing to check there. `fk_validate_force_rls` allows this form.
- The trigger's type is the right one to point at, because a workflow works only on records of that type. The type is fixed for a workflow's life (`RuleEntityChange` in `internal/workflowdefs`), and A3-4 covers `start_workflow`.
- PostgreSQL can't see that a pin is **missing**. A step that needs one and finds none fails without a retry and writes nothing.

**Locks, so that two publishes can't miss each other:**
- **Both publishes run at `READ COMMITTED` and take the lock in a statement of its own. Everything they compare or check is read in later statements: the document's current version, the type's schema and states, and the current workflows. Nothing read before the lock is used for a check or for the pin.** Publishing a document never changes the locked row, so PostgreSQL gives no error when an earlier read is out of date. `Store.Publish` in `internal/workflowdefs` takes this lock first only for a `date.due` trigger today (S78); for any other trigger it reads the type before its first lock, so that order must change.
- Publishing a document locks the type's row in `entity_definitions` `FOR NO KEY UPDATE`, then compares `If-Match`, checks, and inserts. **Don't copy `FOR UPDATE` from `internal/authz/publish.go`:** A1-3 forbids it here, because a save's audit entry needs that row while publish waits for the save.
- Publishing a workflow with an `action` or `rules` step, or an AI step that lists actions, locks the same row `FOR SHARE`, before it creates or locks its own definition. So a workflow can't start naming a rule set while another admin removes it. Neither lock blocks a save.
- A1-3's fill stays the last work before the commit. The fill now covers at most one type per publish.
- Onboarding and the operator command use one transaction per type. Locking several types in one could deadlock with another run that takes them in a different order (the Postgres review reproduced it).

**Cache.** Document versions may be cached by `(tenant_id, entity_definition_id, version)`, because they never change. **Which version is current is never cached:** it is read in the transaction that runs the action. Read the version number first, and fetch `doc` only if that version isn't cached. The cache is limited by bytes, 64 MiB per process by default (chosen, not measured), and drops the least recently used first; nothing else would ever expire.

### The document

```json
{
  "format": "nava.actions/v1",
  "open_states": ["new", "in_progress"],
  "actions": {
    "assign_to_person": {
      "description": "Give the record to one person in a team.",
      "params": {
        "type": "object", "additionalProperties": false, "required": ["team", "person"],
        "properties": {
          "team":   { "type": "string", "format": "uuid", "x-nava-ref": "group" },
          "person": { "type": "string", "format": "uuid", "x-nava-ref": "principal" } } },
      "criteria": { "in_group_param": { "principal": "person", "group": "team" } },
      "edits": [ { "set": { "field": "assignment_group", "param": "team" } },
                 { "set": { "field": "assignee", "param": "person" } } ],
      "side_effects": []
    }
  },
  "rule_sets": {}
}
```

## Order of checks

For a person, an AI and an accepter, in this order, in one transaction:
1. The record is readable, otherwise 404. *(Then, for a person only, `If-Match`: 428 or 412. [ADR-019-E2](ADR-019-E2-limits-version-check-switched-off-null.md), E2-2.)*
2. They may write the record and every field the action edits, otherwise 403. **Before any criterion,** so that someone who can only read a ticket can't use `in_group_param` to test who is in a team.
3. The input values are valid, otherwise 422; for an accepter, 409 `action_changed`, because values that fitted the pin can only have stopped fitting the current version.
4. No criterion names a hidden field (A3-8), then the criteria pass, otherwise 422 `action_criteria_failed`.

An AI step and an accepter also pass A3-7. Its comparison comes after step 2.

## Which version runs

```mermaid
flowchart LR
  R["Running workflow<br/>its own version is fixed"] -->|"action step"| P["Pinned document<br/>version 3"]
  R -->|"rules step"| C["Current document<br/>version 5"]
  H["Person runs an action"] --> C
  A["AI step, or a person accepting<br/>its suggestion"] -->|"must pass both"| P
  A -->|"must pass both"| C
```

| Event | What happens |
|---|---|
| An action changes while a workflow runs | Its `action` steps keep the pin, criteria included. To adopt the change, republish the workflow; runs already started keep the old pin |
| A routing rule changes while a workflow runs | The next `rules` step uses it, with the actions of that same version |
| A `rules` or `action` step is retried after it was saved | It is not evaluated again. The way out it took (`next`, `on_rejected` or `on_no_match`) is stored with the step's idempotency key, in the same transaction, and returned. `record_write_keys` has no column for it today, so S81 adds one |
| A workflow is started by `start_workflow` | It uses that workflow's current version, and that version's pin |

The start payload and Temporal's history don't change. `ApplyStep` looks the versions up inside its transaction and returns only the next step's id (I6). `action_run` stores the document version that ran, where annex section 3 says "ontology version".

### What counts as a change (A3-7)

- **Edits and side effects** are equal as parsed JSON: key order and spacing don't matter, list order does.
- **Inputs are not compared.** The proposed values must be valid against both versions' input schemas.
- **Both versions are checked with the same input values, and the pinned edits use those values too. Publish refuses `default` on an action's input, so no version can fill in a value of its own. "Valid" includes each version's `x-nava-ref` checks, not only its JSON Schema.** The refusal covers a `default` at any depth of an input's schema. Otherwise the current criteria could pass on one version's default while the pinned edit writes the other's.
- **If a criterion in the current version names an input that the pinned version doesn't have, the action is refused with 409 `action_changed`.** The AI can't supply an input it was never shown, and "not equal" is true for a missing value.
- **When the step starts,** an action that fails check 1 or 2, or the rule above, is not offered to the model. The step takes `on_error` only if none is left. The offered list is worked out once, in an activity, and stored on `agent_run`. If any action was left out, the step runs as `suggest`, because with fewer choices a model acting by itself could settle for a worse one.
- **Each proposal, accept and run** makes all the checks again.

| Edit to the action | AI steps that list it |
|---|---|
| Title, description, or the text of an input | Keep running |
| Optional input added that no criterion names | Keep running |
| Input's allowed values narrowed, or `x-nava-ref` added to it | Keep running; refused only if the proposed value is no longer allowed |
| Criteria tightened | Keep running; both versions' criteria must pass |
| Criterion added on a new input | That action is refused |
| Required input added, or an input renamed | That action is refused, because the values don't fit. This is noticed only after a call to the model, so the publish report marks it, using the same Go function as the gate |
| Edit or side effect changed, or the action removed | That action is refused |

**Why this is safe:** the pinned edits run, with inputs the pin allows, under both versions' criteria. So the current version can only refuse.

**Dissent.** The Security & Multi-Tenancy Reviewer asked that every input count as a change. The CTO ruled for this text, proposed by the Technical Architect, with the rule on new inputs added: otherwise correcting a description would stop every workflow that lists the action. On the re-check Security dropped that condition and found one remaining case, an input's `default`; its fix is the rule above. No disagreement is left.

### An administrator tightens an action while a suggestion waits

```mermaid
sequenceDiagram
  participant AI as AI step
  participant DB as PostgreSQL
  participant AD as Administrator
  participant P as Accepter
  AI->>DB: propose, pin 3 and current 3 both pass, store suggestion
  AD->>DB: publish version 5 with stricter criteria
  P->>DB: accept, checked against pin 3 and current 5 as this person
  Note over P,DB: if either fails, 422, no signal, suggestion stays open
  DB-->>AI: accepted, signal through the outbox
  AI->>DB: run, the same checks again in the writing transaction
  Note over AI,DB: if either fails now, nothing written, on_error
```

1. **Publishing** version 5 doesn't change stored suggestions.
2. **Accepting** checks that the accepter is a person (A3-10), then their rights, then A3-7 with their mask (A3-8). If the criteria fail: 422 `action_criteria_failed`, with the same fixed text as always. If the action was removed, its edits or side effects changed, the values no longer fit, or a criterion names a new input: 409 `action_changed`. Either way nothing is written and no signal is sent. The suggestion stays open: the person can reject it, accept it later if the record then meets the criteria, or let the step time out.
3. **Running** checks everything again in the transaction that writes, as the accepter. So a change published between the accept and the run counts too. On failure nothing is written, the step takes `on_error`, and `agent_action.gate` records which check failed.
4. **At the same instant:** an action that read the current version just before the new one was committed counts as run before it. No lock is added for this.

An AI step that acts by itself passes the same checks, as the agent, in the transaction that writes. The model's tools are built from the pin.

## The five open points

| Point | Decision | Reason | Rejected |
|---|---|---|---|
| **1. Version an AI step checks** | Both (A3-7), comparing edits and side effects but not inputs | An administrator's change can take power from the AI at once, and can never add any until someone republishes the workflow | **Pin only** (the RFC): by accepting, a person could do what they would be refused if they ran the action themselves, because that uses the current criteria. **Current only** (TICK-1360 today): an edit added to an action would widen what the AI does in every workflow that lists it, without a review there; and the accepter could approve one change and get another. **Both, with every input compared** (this text's first version): correcting the description of an input would stop every AI step that lists the action |
| **2. Removed rule set** | Refuse while a current workflow names it; otherwise `on_no_match` (A3-12) | The workflow always has a way on, and the record shows why | **Fail the run:** it can't be repaired, because its version never changes. **Use the last version that had it:** that routes work by a rule an administrator deleted, against ADR-019's ruling that rules are always current. **Refuse while any run still uses it:** `workflow_ref` doesn't store which version a run uses, and a single wait can last 30 days |
| **3. Ready-made action** | Yes, two small ones (A3-11) | Assignment is the action every service desk needs. They also show administrators the format, now that the asset, site and contract templates are gone | **Handbook example only:** each administrator retypes it. **A migration for existing tenants:** it runs as the tables' owner, so it would go around the publish code, its checks and its audit entry. **One action with an optional person:** it needs a rule for a missing input, and a missing value is what went wrong in A3-8 |
| **4. Where the state list goes** | In the document (A3-13). If A2's S81 part is accepted, its `finished_states` and `paused_states` take this same place instead. Never both | Publish checks a `least_open` rule and its list in one row, and they switch together | **In the type's own state model:** the natural home for states, but each change would make a new schema version, the number every record stores, and a rule and its list could be out of step |
| **5. Limits** | Per type (A3-14) | Each run loads one type's document, so its size is what costs time. The byte limit is the one that binds: 10 rule sets of 200 rules won't fit in it | **Keep D1's limits per tenant:** counting across types needs a lock on all of them, which brings back the conflicts this removes. **The 32 KiB of access rules:** one rule set of 200 rules wouldn't fit |

**The limits are chosen, not measured.** They are platform constants; raising one is compatible, lowering one isn't. The number of types isn't limited here, because nothing loads all documents at once.

## Ready-made actions (A3-11)

| Action | Inputs | Criterion | Edits |
|---|---|---|---|
| `assign_to_team` | team | none | Sets `assignment_group` and clears `assignee`. In an edit, a literal `null` clears a field, as in `PATCH` |
| `assign_to_person` | team, person | A3-9 | Sets both |

- **They give nobody new rights.** A person needs write access to both fields (D5), and an AI may use one only if an administrator lists it in a workflow.
- **New tenants:** onboarding writes version 1 for each built-in type, as `nava_app`, as it does for the default access rules, with an audit entry from `onboarding`.
- **Existing tenants:** `nava-onboard reconcile-default-actions TENANT_ID…`, modelled on `reconcile-default-acl`. For each type, in a transaction of its own, it takes the lock a `PUT` takes, runs A3-4's checks, and writes version 1 only if the type has no document. So it can run again safely. One failing tenant doesn't stop the others. Its audit entry names the command as the actor, not `onboarding`.
- **The fields** are the ones the type's `fixed_columns` map to `assignment_group_id` and `assignee_id`, whatever their names. A type that doesn't map both is skipped with a warning.
- **When:** the operator runs the command once, after the release that ships S80.
- **Removing them:** the administrator publishes a version without them. The command never puts them back, because a version exists.
- **Types a tenant created** get nothing. Their first publish sends `If-Match: W/"0"`.

## Publishing, and what it reports

- **`PUT`** takes the whole document, with `If-Match` and `Idempotency-Key`. **`PUT …?dry_run=true`** runs every check, writes nothing (no version, audit entry, idempotency record or A1-3 count) and returns the same report.
- **The report lists** each workflow that uses a changed or removed action, or a changed rule set: key, version, whether it is the current one, its pin, and the steps. It lists at most 200, current versions first, and gives the total. **Older versions are included, because their runs keep the old criteria.** Versions without a pin are skipped without reading their body. Old versions are never deleted, so the list to read grows; the task that builds the report shows its query plan. The report can't say which of them still have runs, because `workflow_ref` doesn't store the version.
- **AI steps that can no longer use an action** are marked, with the reason from the [table above](#what-counts-as-a-change-a3-7).
- **Publishing a workflow** reports each action the workflow uses whose content differs between its previous pin and the new one. Republishing to change a timer also adopts every other change to those actions, and this is where the administrator sees them.
- **Warning `ai_edit_may_start_workflow`,** when a workflow is published and its type has both an AI step that acts by itself and a workflow with one of the triggers in `AR-TICK-1595-02`.
- **Warning `criterion_field_masked`:** a criterion names a field that the type's current access rules hide from someone. It uses the same check as A3-8, computed masks included. Those people will always be refused (A3-8), and the refusal won't say why.
- **A refused document** is 422 `invalid_actions`, with a pointer and a rule for each problem. A criterion on a field marked secret (`x-nava-secret`) is one of them. So are a `default` in an input, a duplicate key and the character `\u0000`, which the `json` column would accept and the audit step would fail on. A1's `open_states_required` becomes such a rule.
- **D1's error `ontology_reference` is gone.** Publishing a type already refuses to remove a field, state or transition (`Breaking`, `internal/metadata/classify.go`), and no route deletes a type. The test stays and expects that refusal.
- **Audit.** A diff holds at most 64 KiB; above that the entry stores `[]`, marked as truncated. The version's row and its hash are then the full record.

## Why a hidden field must refuse (A3-8)

Today a missing field makes "not equal" true (`Field.Holds`, `internal/condition/compare.go`), and D6 hides masked fields by leaving them out. Together, "legal hold is not true" **passes** for a person who can't see the legal-hold field.

- The check compares the **names** in the criteria with the caller's mask, before any value is read. So it gives the same answer whatever the hidden value is. A path inside a masked field counts as masked.
- **Why some conditions are refused at publish.** ADR-010's `cmp` names the database column (`assignment_group_id`) where a mask names the field (`assignment_group`), and `ref` points to a condition kept elsewhere. The comparison would miss both. `under` (a region) and `shared` read the record without naming a field, so they go too. `member_of` stays: it reads only the caller's teams. `field` covers the same columns under their field names.
- **What this gives up:** a criterion can't say "the caller is this record's requester". Access rules are the place for that. Resolve these conditions instead if an action needs a limit that access rules can't express. Rule conditions and `when` aren't affected, because no mask applies there.
- It refuses even if another branch of an `any` would pass. This keeps the rule short: one hidden field, one answer.
- A field the caller **can** see but that is empty keeps today's meaning: "not equal" is true.

## What changes elsewhere

| Text | Change |
|---|---|
| ADR-019 D2 | The asset, site and contract templates and the title field go. One worked contract example goes into the handbook. A type's JSON Schema already holds descriptions of its fields |
| ADR-019 D3, annex 1 | "Written when an ontology is published" becomes A3-15. Still postponed |
| ADR-019 API table | The three `ontology` rows are replaced by the table below |
| A1-2, A1-3 | "The ontology" and "publish" mean the type's document and its `PUT`. Publishing `least_open` switches on that one type. The rules, limits and `publish_busy` don't change |
| A1's scenario `ontology_reference`, for an open state the type doesn't have | Becomes 422 `invalid_actions`, rule `unknown_state` |
| A2, if accepted | Its `ontology` draft and publish rows move to the same `PUT` |
| TICK-1360 | "In the tenant's current ontology version" becomes A3-7, and the accepter must be a person (A3-10). TICK-1354 and TICK-1361 build the tools from the pin |
| CI-6 | Adds: incident and request each have a rule set `routing` with a rule `network` for the same team of ten, and tickets arrive alternately. Within each type, nobody is more than 1 apart |
| A1's grants | `nava_worker` needs A1's select on `principals.kind` and `principals.enabled` for A3-9 and A3-10 too. The first story to need them adds them |

Unchanged: D10, D11, D14, the route that runs an action, A1's three tables and trigger. S77 and S78 use none of this. The Technical Lead updates PLAN-019 and the stories after acceptance.

**Rollout.** The table, the empty pin column and its key ship before any service writes them. Older services insert workflow versions without a pin. That is valid, because they refuse the steps that need one. Both new steps still take two releases (D14): S81 teaches every service to run them while publish refuses them, and S82 lets administrators publish them.

## Acceptance tests

[ADR-019's tests](ADR-019-tenant-ontology.md#acceptance-tests) stand. CI-1, CI-5, CI-7 and CI-8 read "the type's document" for "the ontology".

| # | Proves | Story |
|---|---|---|
| A3-T1 | Tenant A can't read or insert tenant B's rows, as `nava_app` and as `nava_worker`. Neither role can update or delete a version. `nava_worker` can't insert | S80 |
| A3-T2 | PostgreSQL refuses a pin to another type's version, another tenant's version, or one that doesn't exist. An `action` step whose workflow version has no pin fails without a retry and writes nothing | S80 (key), S81 (step) |
| A3-T3 | In a fixed order with two sessions, one removes a rule set while the other publishes a workflow that names it: the second to commit is refused, in both orders. **Without the `FOR SHARE` lock this must leave a current workflow naming a missing rule set.** The same when the workflow publish has already read the document before it waits for the lock. **With the lock and the read in one statement, this test must fail.** A save of that type during either publish doesn't wait and doesn't deadlock | S82 |
| A3-T4 | Two admins publish different types at once: both succeed. The same type: the second gets 412 | S80 |
| A3-T5 | Legal hold is true and hidden from the caller, and the criterion is "legal hold is not true": refused, with the same body as an ordinary failed criterion. The same with the field false, missing, inside `not`, and in an `any` whose other branch passes. The same for an agent, for an accepter whose mask differs from the agent's, and for a field hidden only because its category is hidden. A criterion `not {cmp: assignment_group_id …}`, a `ref`, an `under` and a `shared` are each refused at publish. The warning `criterion_field_masked` appears in the same cases. **With today's evaluation the first case must pass, which is the bug** | S80; S40 for AI |
| A3-T6 | `in_group_param`: a member passes. A non-member, a removed or disabled person, a deleted team, and another tenant's person or team are refused. Publish refuses it on an optional input, in a rule's condition and in a trigger's `when`. A reader without write access gets 403 for a member and for a non-member alike | S80 |
| A3-T7 | AI suggests, then the administrator tightens the criteria: accepting is 422 with no signal, and the suggestion is still open. The same change made between accept and run: nothing written, `on_error`. **With pinned criteria only, both must wrongly run** | S40 |
| A3-T8 | Each row of the [table of changes](#what-counts-as-a-change-a3-7), between suggestion and accept. Runs: new text on an input, an unused optional input added, narrowed values that still allow the proposed one. 409 `action_changed`: narrowed values that don't, `x-nava-ref` added to an input whose proposed value doesn't pass it, a required input added, an input renamed, a "not equal" criterion on a new optional input, an edit or side effect changed, the action removed. Reordered keys: no change. Reordered edits: a change. With the criteria loosened, the pinned criteria still refuse | S40 |
| A3-T14 | An AI step lists two actions and one was changed before it starts: the model is offered the other, and the step only suggests, even if set to act by itself. With both changed: `on_error` and no call to the model. Retrying the activity gives the same list | S40 |
| A3-T9 | An AI step set to act by itself, with confidence 1, proposes an action with `start_workflow`: a suggestion, no write and no start. Accepted by a person: one start. Accepted by an integration account or by the agent: 403, no signal and no start. If the accepter is no longer a person's account when the step runs: nothing written, no start, `on_error` | S40 |
| A3-T10 | A rule set is removed while an older workflow version waits before its `rules` step: the step takes `on_no_match`, changes nothing and leaves one `not_run` entry, also after a retry. The same if the rule set is put back after the save and before the retry: the retry still takes `on_no_match`. An admin sees `rule_set_removed`; anyone else sees no reason | S82 |
| A3-T11 | Onboarding and the command each write version 1 once per built-in type, also when run twice or at the same moment, with the types in opposite order, without a deadlock. The audit entry tells the two apart. A type that has a document is left alone, also one whose administrator removed the actions | S80 |
| A3-T12 | One over each limit of A3-14 is refused; the limit itself is accepted | S80; S82 for rule sets |
| A3-T13 | `dry_run` changes no row in any table, and reports the same workflows as the publish that follows it | S80 |

### API test scenarios

Every row also tests 401, and that another tenant's type or record gets the same 404 as an unknown one. Every refusal writes nothing.

| Operation | Scenarios |
|---|---|
| `GET /api/v1/entity-types/{key}/actions` | 200 with `ETag`; 403 not an admin; 404 unknown type, or no document yet (same body) |
| `PUT /api/v1/entity-types/{key}/actions` | 200 with the report, one version and one audit entry; 200 replay with the same `Idempotency-Key`, writes once; 400 not a JSON object, or no `Idempotency-Key`; 403; 404; 409 key reused with another body; 412 stale; 428 no `If-Match`; 422 `invalid_actions` for each of: bad shape; unknown field, state or workflow; a team or person that is unknown or another tenant's; an input compared with a stored field; a secret field; a condition criteria may not use; an input with a `default`, at its top level or nested; a duplicate key; `\u0000`; `rule_set_in_use`; `open_states_required`; `not_available`; over a limit. 503 `publish_busy` (A1-3), then 200 with the same key |
| `PUT …/actions?dry_run=true` | 200 with the report and nothing written; 403, 404, 412, 422 and 428 as above. The same key then works for the real publish |
| `GET /api/v1/entity-types/{key}/actions/versions/{n}` | 200; 403; 404 unknown type or version |
| `POST /api/v1/records/{entity}/{id}/actions/{key}` (changed) | ADR-019's list, plus: 422 `action_criteria_failed` for a hidden field, identical to an ordinary failure; the same 422 for a person outside the chosen team; 403 before any criterion for a caller who can't write; 404 for an action of another type |
| `POST /api/v1/ai/suggestions/{id}:accept` (changed) | TICK-1360's list, plus: 422 when the current criteria fail, or name a field hidden from the accepter; 409 `action_changed`; 403 if the accepter isn't a person. Each with no signal and the suggestion still open |
| Workflow publish (existing route, changed) | Success sets the pin for `action`, `rules` and AI steps that list actions, leaves it empty otherwise, and lists the actions that changed since the previous pin; 422 for an action or rule set that type doesn't have, or a `rules` step without `on_no_match` |
| `GET /api/v1/records/{entity}/{id}/decisions` (changed) | 200 with the document version; `rule_set_removed` for admins only |

## Rejected options

The five open points list theirs above. The others:

| Option | Why |
|---|---|
| Keep one shared document | Still better if links, or actions shared by many types, were expected soon. The owner expects neither |
| Put actions inside the type's own versions | Saves a table. But each routing edit would make a new schema version, and people editing fields and people editing rules would block each other (412) |
| Separate tables for actions and rule sets | Two versions to keep in step; A3-2's guarantee is lost |
| No pin: always the current action | An edit could break a running workflow's step, because its inputs no longer fit |
| A person approves **every** AI action | Safer, but ADR-012 lets an administrator decide that per step |

## Invariant check (ADR-001)

| Inv. | Result |
|---|---|
| I1 · tenants apart | Holds. Forced row security; `tenant_id` is in every key, also the pin's. A3-T1, A3-T2 |
| I3 · least privilege | Holds. Only `nava_app` inserts. `nava_worker` gains select on the new table. A3-9 and A3-10 also use two columns A1 already gives it, `principals.kind` and `enabled` |
| I4 · one write pipeline | Holds. Actions run as D5 says |
| I5 · one access check | **Tightened** by A3-7 and A3-8. `action` steps still rely on their criteria alone (`AR-TICK-1558-01`) |
| I6 · deterministic, outbox only | Holds. Versions are read in activities; history gets ids only |
| I7 · nothing twice | Holds. The idempotency key is checked first, as before |
| I8 · configuration, not code; AI advisory | Holds. A3-7 and A3-10 limit AI further |
| I2, I9 | Not engaged. `start_workflow` still uses `ClaimStart`, which keeps the loop count |

## Competitive Gate (ADR-008)

**Result:** PASS with accepted risk CP-SN-05, as ADR-019. That risk, "hard to learn", was accepted partly because templates ship filled in. They go here. In their place come one concept fewer, two ready-made actions and a handbook example. The axis (X2, configuration) and its measure (M-X2) stay. So does the trigger for looking at this risk again, which is a trial administrator who can't add a routing rule unaided.

## Residual risks

Security accepted `-01` and `-02` at Medium and `-04` at Low; the others are our proposals. The rows are in `docs/security/accepted-risks.md`.

| Id | Risk | Rating | Owner | Revisit when |
|---|---|---|---|---|
| `AR-TICK-1595-01` | Tightening an action's criteria doesn't reach `action` steps of workflow versions published before, and criteria are their only gate. The report names those versions. **Removing** the action doesn't reach them either. Republishing covers new runs only. No API route stops a run, so an old one can act until it ends. Already so in D9 | Medium, accepted by Security | Security & Multi-Tenancy Reviewer | A tenant needs a tightened rule to stop a run in progress |
| `AR-TICK-1595-02` | A3-10 covers only a workflow that the action itself starts. An AI edit can still set off another workflow in three ways: the trigger `record.updated`; a date trigger, by setting a date that is already due; and a running workflow that waits for a change to the record. That workflow's writes skip the access check too. An administrator set up both sides, and the loop limit (I9) bounds the chain. Already so in D10, D13 and ADR-012 D8. **Control:** the warning `ai_edit_may_start_workflow` | Medium, accepted by Security | Security & Multi-Tenancy Reviewer | A tenant needs the AI's limits to hold along the whole chain |
| `AR-TICK-1595-03` | After a change that counts (A3-7), AI steps can't use that action until their workflow is republished. Runs already started can't use it at all: their suggestions answer 409 until they time out or an administrator restores the old content. The report warns | Low | Technical Lead | Tenants report AI steps that stopped after an edit |
| `AR-TICK-1595-04` | Someone who may write a record can find out whether a person is in a team by trying `assign_to_person`. Someone who can only read it can't (see Order of checks). Never across tenants | Low, accepted by Security | Security & Multi-Tenancy Reviewer | A tenant treats team membership as confidential |
| `AR-TICK-1595-05` | Copies of one action drift apart between types | Low | Technical Lead | A tenant keeps one action on 5 or more types; `targets` can then return |
| `AR-TICK-1595-06` | No draft saved on the server for a future screen | Low | Technical Lead | The workflow builder (TICK-1563) needs one |
