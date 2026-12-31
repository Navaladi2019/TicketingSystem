---
type: adr-erratum
id: ADR-007-E4
title: "Erratum E4 to ADR-007 (corrects amendment A3): AI agents can be installed before apps get keys, and a second administrator also approves where their ticket text goes"
status: PROPOSED
date: 2026-12-31
issue: TICK-1333
rfc: "none (corrects ADR-007-A3; the proposal is in docs/adr/ADR-007/E4/proposal/)"
supersedes: none
amends: "[[ADR-007-A3-operators-create-no-ticket-sign-in]] \"Order of work\" and CTO decision 1; [[ADR-012-A2-app-keys-need-second-admin]] A2-8, A2-9; [[ADR-025-app-principal-and-scoped-tokens]] D2, D3, with RFC-048 §6 (tables); docs/delivery/plan-adr-007-a3.md, D-7A3-2; docs/delivery/plan-adr-025.md, D-25-2"
source: "CTO ruling, Security review and Postgres review on TICK-1333, 2026-12-31"
evidence: "docs/adr/ADR-007/E4/critique/: Postgres specialist's test on PostgreSQL 17.11; code read on `main` 88dade1e0f and on S37's branch, not run"
---

# ADR-007 erratum E4: AI agents before app keys

**Status: PROPOSED, 2026-12-31.** The CTO agreed to the new order (E4-1, E4-2). The Postgres & Data Modeling Specialist tested the tables of E4-3, except where marked **open**. Security confirmed five of its six points and refused the sixth; E4-5 to E4-7 are the answer to that, and **Security hasn't checked them yet**. The Technical Architect hasn't reviewed this text yet.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1 to I9; see "Invariants".

**What changes:** our own AI agent, a program that reads a ticket and suggests what to do with it, can be installed before other companies' programs can sign in with a key. And while an agent is installed, one administrator alone can no longer change which AI service receives the ticket text.
**Why:** the agent runs inside our platform and never has a key, so waiting for everything about keys protects nobody. The second change closes a gap. An administrator who may not see certain tickets could have the agent approved, and then alone point it at an AI service of their own, which would receive the text of those tickets.
**What you'll see when it's done:** an administrator installs the agent, and it sees no ticket. They add a rule that lets it read incidents. A second administrator sees that the rule is about an AI agent, who installed it, and the address of the AI service, and approves. If someone then tries to change that address alone, they are refused.

**Codes used below:**
- **Tenant** = one customer. **Two-person rule** = the tenant setting, on by default, under which wider access needs a second administrator. **Access rule** = an administrator's rule about who sees which tickets. **Naming** an app = listing its account in such a rule. **Mask** = a rule that hides single fields.
- **App** = a program that a tenant's administrator installs. **Installation** = one app installed for one tenant (table `app_installation`). **App key** = the secret an outside app signs in with (table `scoped_token`). **Scope** = one permission of an app; **`records:*`** = the ones for tickets. **Agent** = an AI program that works on one ticket in a workflow step; **agent run** = one such piece of work (table `agent_run`). **Agent version** = a published version of an agent (table `agent_version`); its `source` is `platform` for ours and `tenant` for a customer's.
- **AI model** = the tenant's setting that says which AI service gets the text (table `ai_model_config`): the customer's own address, or an **installation model**, one that our operator has set up. **Model key** = the password for that service.
- **Block** = code and a database check that refuse to name an app in an access rule. **Planner** = the code that turns access rules into a database filter. **Classifier** = the code that decides whether a changed rule gives more access. **Host application** = another company's page or program through which our API is called.
- **`nava-core`** = our API, **`nava_app`** = its database role. **`nava_worker`** = the role of the service that runs workflows and agents. **`nava-db`** = the tool that upgrades the database.
- **S20** (TICK-684) = app accounts and keys. **S91** (TICK-1682) = apps reach tickets. **S34** = webhooks. **S37** = AI settings. **S38** = the first AI step in a workflow. **S40** (TICK-1333) = AI triage. **S41** = customers' own agents. **S86** (TICK-1662) = model keys.
- **[ADR-025](ADR-025-app-principal-and-scoped-tokens.md)** = the design of apps and their keys; its D13 = an app sees only what a rule naming it gives, D14 = naming an app counts as more access, D16 = a second administrator for keys that reach tickets. **[ADR-012-A2](ADR-012-A2-app-keys-need-second-admin.md)** = the mechanism for D14 and D16. **CI-…, E4-T…** = tests. **AR-…** = a row in the [accepted risks register](../security/accepted-risks.md).

## What was wrong

1. **The order.** ADR-007-A3 makes S40 wait for all of S20 and S91. An agent uses about half of them: it has no key.
2. **The mark.** ADR-007-A3 left open how an installation is marked as an agent.
3. **The gap.** ADR-025 D16 stops an administrator from getting the tickets of an approved app alone, with a new key. For an agent, the same way leads through the AI model: change its address or its key, and the next run sends the ticket text there. No accepted rule stops that. It stays inside one tenant. **It can't be used today,** because no agent can be installed. Security rates it **High** from the moment S40 opens.

## Decision

| # | Decision |
|---|---|
| **E4-1 · order** | S40 starts after **the agent part** of S20 and S91, not after both whole stories. The rest of both stays planned, before S34 and S41. D16 still ships with the first ticket scope for an ordinary app. |
| **E4-2 · two merges, two releases** | **Merge 1:** the tables, account kind `app`, and the block, in the database and in the code. **Merge 2:** the planner and classifier rules (D13, D14), the block lifted for agents only, installing agents, and what the approver sees. Merge 2 ships at least one release after merge 1. Details: "The two releases". |
| **E4-3 · the mark** | `app_installation.kind` is `app` or `agent`. An agent's row has `agent_key` instead of `app_key`. **The database refuses an app key for an agent.** Details: "Tables". |
| **E4-4 · installing an agent** | A route of its own, `/api/v1/agent-installations`, takes only `agent_key`. The server sets the name and the scopes `entity_type:read` and `records:read`; no route changes them. One administrator is enough, because no rule names the agent yet, so it reads nothing. **Only agents with a version whose `source` is `platform`** can be installed; customers' own agents need a rule for changed instructions first (S41). The job that the agent does must have an AI model. |
| **E4-5 · what the approver sees** | For a rule that names an agent, the request shows: the label "AI agent", taken from `kind`; `agent_key`; the name; who installed it; and **the AI model** as it is now: its address and model name, or the name of the installation model, its region, whether a model key is set and since when, and **everyone who saved a version of this model with that same address or installation model**. If a required field is missing, or there is no model, **Approve** stays disabled. |
| **E4-6 · the model is locked** | While the two-person rule is on and the tenant has an agent that isn't uninstalled, **switched off ones included**, one administrator can't create an AI model or change where the text goes: `409 agent_installed`, nothing written, no request sent to the new address. Details: "The lock on the AI model". |
| **E4-7 · a run belongs to one installation** | An agent run stores the id of its installation when it is created. Before every ticket read **and before every call to the AI model**, the worker checks that this installation is `enabled`. If not: no read, no call, and the step takes its `on_error` path. |

### The two releases

- **Why not one:** today's `nava-core` accepts any account in a rule, and its classifier can call naming an app "less access". If both merges arrive in one upgrade, such a server still answers while the block is already lifted. It could then store a rule that names an agent, and no second administrator would be asked.
- **Merge 1 opens nothing.** The block is in the same set of migrations that allows account kind `app`, and the planner gives that kind nothing. No route installs anything.
- **Merge 1 runs on every server before merge 2's migration.** `nava-db` refuses to run merge 2's migration on a database that has tenants and didn't have merge 1's migration before this upgrade. A new, empty installation may run both.
- **No rollback to a version before merge 1** once merge 2 is installed: such a server would skip the second administrator. The release notes and the runbook say so.
- **The block is lifted for agents only.** The database (`acl2_tenant_ids()`, the count and the `NOT EXISTS`) and the code (`usersInTenantSQL`) use one test: an account of kind `app` passes only if its installation has `kind = 'agent'` and isn't uninstalled. Ordinary apps stay blocked until the rest of S91. **Open:** the Postgres specialist hasn't tested this version of the function.

### Tables

| Where | Rule |
|---|---|
| `app_installation.kind` | `text NOT NULL DEFAULT 'app'`, `app` or `agent`. `nava_app` may set it on INSERT, never on UPDATE |
| `app_installation.agent_key` | Same format as `agent_version.agent_key`. Unique index on `(tenant_id, agent_key)` where `state <> 'uninstalled'`. INSERT only |
| `app_installation.app_key` | Becomes nullable. One CHECK: an app has only `app_key`, an agent only `agent_key` |
| `app_installation.scopes` | CHECK by kind. `agent`: only `entity_type:read`, `records:read`. `app`: only the two number-format scopes, until S91's D16 task |
| `app_installation.records_ever` | Ships here instead of in S91, because it must come with the first ticket scope. Its trigger and CHECK are unchanged. No INSERT or UPDATE right |
| `scoped_token.installation_kind` | Always `'app'`, by CHECK, and the last column of the foreign key `(tenant_id, installation_id, principal_id, installation_kind)` to `app_installation (tenant_id, id, principal_id, kind)`, which replaces the unique key without `kind`. So no key can point to an agent |
| `nava_worker` | SELECT on `tenant_id, id, principal_id, kind, agent_key, scopes, state` of `app_installation`, under the usual tenant policy. Nothing on `scoped_token` |
| `agent_run.installation_id` | **Open: not yet reviewed by the Postgres specialist.** `uuid`, foreign key with `tenant_id` to `app_installation`, set on INSERT, never changed. Nullable, because S38 creates runs before agents can be installed; S40's code refuses a run without one. The migration belongs to TICK-1361 |

- `agent_version` has one row per version, so no foreign key can check `agent_key`. The install route checks it.
- The purge of expired keys moves to the first task that issues keys, with its two policies. Until then the table is empty (CTO).
- **The worker's check** runs in the same transaction as the ticket read. A read already under way finishes; the next one is refused.

### The lock on the AI model

| Action, with an agent installed and the two-person rule on | One administrator |
|---|---|
| Create a model, for any job | **Refused** |
| Change its job, connector type, address, model name, installation model or region | **Refused** |
| Enter or replace a model key | **Refused** |
| Change only the price | Allowed |
| Remove the model key, delete the model, switch AI off | Allowed: this only stops text from leaving |

- **To change the model:** uninstall the agent, change the model, install the agent again. The new installation has a new account that no rule names. So a second administrator approves the rule again, and sees the new address.
- **Why E4-7 belongs to it:** after the uninstall, the model key may be replaced. A run that was waiting would otherwise go on, with the ticket text it had read before, and send it with the new key. Storing the installation's id also stops a run from continuing under the newly installed agent.
- **Race:** installing an agent and every write to a model first take the same per-tenant advisory lock, the one that ADR-025 D15 uses for installing. Only then do they read the setting, the agents and the model.
- **Two-person rule off:** no lock, as for app keys. Switching it off needs two administrators itself.
- **Order of checks** on `PUT /ai/models/{id}`: as in S37, with the new one directly after `If-Match` and before the address is looked up.
- **Whichever of S86 and merge 2 comes second** adds the rows about model keys.

## API test scenarios

Every operation also has 401, 403 for a non-admin, a host backend, an app and an AI account, and 404 for another tenant's id, the same bytes as for an unknown one. Invalid input writes nothing. A replay with the same `Idempotency-Key` writes once.

| Operation | Scenarios |
|---|---|
| `POST /api/v1/agent-installations` | 201, without any key; no `scoped_token` row. 422 `unknown_agent` for an `agent_key` without a version, and for one whose source is `tenant`. 409 `agent_already_installed`; 409 `app_limit_reached` (50, apps and agents together); 409 `ai_model_missing`. 403 through a host application. One audit entry |
| `GET /`, `GET /{id}` | 200, agents only |
| `PUT /{id}` | Only `state`: `enabled` or `disabled`. 200, 412, 428, 422; 409 `app_uninstalled`. Switching on through a host application: 403. Switching off: allowed |
| `DELETE /{id}` | 204. Again: 204, nothing changes |
| `POST /api/v1/app-installations` (rest of S20) | A body with `kind` or `agent_key`: refused as an unknown field |
| `POST /ai/models`, `PUT /ai/models/{id}` | Each row of the lock table, with the agent enabled and disabled: 409 `agent_installed`, or success. After uninstalling: success. With the two-person rule off: success |
| `DELETE /ai/models/{id}` (S86) | 204 with an agent installed |
| `GET /access-change-requests/{id}` | For a rule that names an agent: every field of E4-5. For an ordinary rule: `apps` is `[]` |

## Tests

| # | Test | Built in |
|---|---|---|
| **E4-T1** | Merge 1: kind `app` gets nothing from the planner, for every operation. A rule that names an app is refused by the code and, as `nava_app`, by the database | Merge 1 |
| **E4-T2** | An app key for an agent is refused by the database, whatever `installation_kind` says | Merge 1 |
| **E4-T3** | `nava_worker` on `app_installation`: 0 rows of tenant B, 0 rows with no tenant set, `42501` on every other column and on every write. `42501` on `scoped_token` | Merge 1 |
| **E4-T4** | An ordinary app's account in `rules` and in `masks`: refused by the code and by the database. An agent's: accepted. An uninstalled agent's: refused | Merge 2 |
| **E4-T5** | A rule open to everyone gives an agent nothing. Naming it gives `409 second_approval_required` | Merge 2 |
| **E4-T6** | `nava-db` stops on a database with a tenant and without merge 1. On an empty one it runs both | Merge 2 |
| **E4-T7** | **Security's attack.** With an agent installed, and again with it switched off, one administrator changes the address, then the key: 409 each time, nothing written, and the fake model at the new address gets no request | Merge 2; the key half with S86, if that comes later |
| **E4-T8** | Install and a model change at the same moment: never both an agent and a changed model, unless the change came first and is what the approver sees | Merge 2 |
| **E4-T9** | A run waits for a person. The agent is uninstalled, the model key replaced, the agent installed again. The old run then reads no ticket and calls no model | TICK-1361 |
| **E4-T10** | Each required field of E4-5 is removed in turn: **Approve** is disabled every time. Two people saved the same address: both are listed | Merge 2 |

Security also reviews, in TICK-1361's pull request, the list of places in the code that the agent's read passes. TICK-1361 sets the audit source `ai` itself.

## Consequences

- **S34 and customers' own programs wait longer** for access to tickets. The CTO accepts that: no production installation and no customer is recorded that needs it.
- **Changing the AI model interrupts triage.** From uninstalling until the second approval, AI steps take `on_error`.
- **Which tasks belong to which merge** is in the table of the [proposal](ADR-007/E4/proposal/solution-architect-proposal.md). The Technical Lead updates the task texts, PLAN-007-A3 and PLAN-025. TICK-1690 and TICK-1691 lift the block for all apps today; both texts change.
- **Merge order with S37:** S37 and TICK-1684 both replace the list of allowed subject types on `audit_log`. Whichever merges second lists the values of both.

## Invariants

| Invariant (ADR-001) | Effect |
|---|---|
| I1 tenant wall | Unchanged. New keys and foreign keys start with `tenant_id`; E4-T3 tests the new read right |
| I3 least rights | One new read right, for `nava_worker`, on seven columns. An agent can never have a key |
| I4 a write commits with its audit entry | Holds for installing, switching and uninstalling |
| I5 one authorization layer | The agent reads through the same planner and masks as people |
| I7 no double writes | The new routes take an `Idempotency-Key` |
| I2, I6, I8, I9 | Not touched. E4-7's check runs in activities, not in workflow code |

## Risks

Security confirms or changes the ratings.

| # | Risk | Proposed | Owner | Look again when |
|---|---|---|---|---|
| **E4-R1** | Replacing a leaked model key needs a new installation and a second administrator. The leak itself can be stopped alone: remove the key here, or revoke it at the AI service. Triage stops meanwhile | Low | Technical Lead | A customer replaces keys regularly, or triage was down because of it |
| **E4-R2** | The approver sees the address and who saved it, but not whose account at the AI service the key belongs to. An administrator can enter a key of their own account **before** the approval, and later read the text there | Medium | Security & Multi-Tenancy Reviewer | A customer reports it, or an AI service offers a way to check the account |
| **E4-R3** | An operator can change the address behind an installation model's name, and the customer isn't told | Low | Security & Multi-Tenancy Reviewer | A customer's contract limits where its text may go |

**Unchanged, as for people:** a ticket type's first access version needs no second administrator, even if it names an agent.

## Rejected options

| Option | Why |
|---|---|
| A new kind of approval for changing the model (runner-up) | The agent would keep running, but it needs a new request type, its own binding and its own screen before S40. Take it when E4-R1's trigger is met |
| Only show the model to the approver | It can be changed a minute after the approval |
| Lock only the model of the agent's own job | One job exists today. A wider rule is easier to check |
| Let a run find its agent by `agent_key` each time | After a reinstall it would find the new installation, and continue with the old ticket text |
| Both merges in one release | See "The two releases" |
| Mark an agent by a pattern in `app_key` | Nothing enforces it |

**Dissent:** none so far.

## Competitive Gate (ADR-008)

[ADR-008](ADR-008-competitive-gate.md) asks of every decision whether it makes us measurably better than our competitors.

**Result:** N/A. It changes the order of planned work and adds a check before wider access. No limit or feature that a customer is sold changes.
