---
type: adr
id: ADR-019
title: "One shared model of a customer's business (records, links, actions, rules) for workflows, assignment and AI steps"
status: PROPOSED
date: 2026-12-14
issue: TICK-1558
rfc: RFC-043 rev 2 (docs/adr/ADR-019/rfc/RFC-043-tenant-ontology.md)
supersedes: none
amends: "ADR-012 D8 (apply.actions = the actions below; apply.fields is dropped before it ships); ADR-010 D11 Q1 (answered: one expression tree)"
---

# ADR-019: One shared model for workflows, assignment and AI

**Status: PROPOSED, 2026-12-14.** Round 2: the Technical Architect has no blocking item; Security found no path between tenants and set two conditions (S8, S9). Since then the owner said we need not follow Palantir's documentation, only what is viable here, and asked for "30 days before a contract expires" on Temporal. This text is therefore **smaller** than RFC-043 rev 1, with **one addition, D11**, which replaces the CTO's Q5 ruling and **needs a re-check** by the Technical Architect, Security and the CTO before the verdict.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001 I1–I9 instead. Touched: I1, I4, I5, I6, I7, I8, I9. None is weakened.

**What changes:** a customer's administrator describes their business once: which kinds of records exist, how they relate, and which named actions may be taken on them. Workflows, ticket assignment and AI steps all use that one description. Workflows can also start on a date, such as 30 days before a contract ends.
**Why:** today a workflow changes a ticket by writing raw field values. It can't say "this contract covers that site", it can't share out tickets among a team, and an AI step would have no safe, limited list of things it may do.
**What you'll see when it's done:** an administrator creates a "Contract" record type, links contracts to sites, and adds an action "Renew contract". Thirty days before a contract's end date its renewal workflow starts. A new network ticket goes to the network team's least busy member, and the ticket shows which rule sent it there. The AI can only suggest the actions the administrator listed.

**Codes used below:**
- **Tenant** = one customer. **Entity type** = a kind of record (incident, contract), built in or created by the tenant. **Mask** = the fields a reader may not see. **RLS** = row-level security: PostgreSQL itself hides other tenants' rows.
- **Ontology** = the tenant's shared description defined here. **Link** = a relationship between two records. **Action** = a named change with typed inputs. **Rule set** = an ordered table of "when this, take that action".
- **Write pipeline** = the one code path that saves a record (`internal/records/pipeline`). **Authorizer** = its access check. **Contract A1** = its rule that workflow writes skip that check. **Outbox** = the table where a change queues its follow-up work; the **relay** is the only process that starts workflows, from outbox rows. **Audit sealer** = an existing recurring job (`audit.seal`) that runs this way.
- **Interpreter** = our Temporal workflow that runs tenants' workflow definitions; a **Directive** is what it is told to do next. **Temporal Schedules** = Temporal's built-in timetable feature.
- **I1** tenants apart, **I4** one write pipeline, **I5** one access check, **I6** workflows start only through the outbox, **I7** nothing happens twice, **I8** configuration, not code, **I9** chains of automatic changes are bounded.
- **ADR-001** = platform blueprint, **ADR-004-A1** = who may read the audit log, **ADR-006** = filterable fields, **ADR-008** = Competitive Gate, **ADR-010** = access rules, **ADR-012** = AI in workflows (its stories **S38, S40, S42** are not built), **ADR-013-A1** = time zones. **S1–S11, B1, R2-n, Q-n** = review findings and questions in [critique](ADR-019/critique/). **SP-n** = spikes, **CI-n** = acceptance tests.

## Decision

| # | Decision |
|---|---|
| **D1 · one document** | `ontology_versions (tenant_id, version, doc, state draft\|published, …)`, format `nava.ontology/v1`, RLS forced. Admins edit a draft. Publish checks that every type, field, state, group and person it names is this tenant's, shows which workflows and rule sets the change affects, and audits. Caps per tenant: 200 types described, 400 link types, 500 actions, 100 rule sets of 200 rules. Caches are keyed `(tenant_id, version)`. |
| **D2 · record types** | Any entity type can take part, including ones the tenant created (contract, site, product). The ontology adds only a description and a title field; records stay where they are. We ship `asset`, `site` and `contract` as editable templates. A type, field or state in use here can't be removed (422 `ontology_reference`). |
| **D3 · links** | One table, `record_links`, keyed `(tenant_id, link_type, from_id, to_id)`, with tenant-composite foreign keys to `records`, RLS policies for select, insert and delete, and purge from both ends. "Only one parent" uses two fixed partial unique indexes on flag columns `single_from` and `single_to`: no index per tenant (SP-1). A link type's cardinality can't change while links of it exist. **One function in `internal/records` reads the table.** It applies the read rule and masks of **each end's own entity type**; a type with no access rules is denied. If you can't read the other end, the link doesn't exist for you. |
| **D4 · actions** | `{key, targets: [entity types], description, params, criteria, edits, side_effects}`. `params` is JSON Schema. Edits are a closed list: set a field, change state, link, unlink. Side effects are outbox rows only. One action can target several types: every record already has assignee and team columns, so "Assign to team" works on all of them. |
| **D5 · running one** | `POST /api/v1/records/{entity}/{id}/actions/{key}`, with `If-Match` and `Idempotency-Key`. One action = one pass of the write pipeline, in one transaction. Go checks that ids in `params` are this tenant's and readable by the caller. **A person** needs write access to the record and to every field edited. **An AI** is checked the same way as its own agent identity (`Source=ai`), never through the workflow's write port. **A workflow** skips the authorizer (contract A1), so `criteria` are its only gate, and an action that mentions the caller can't be used in one. A hidden and a missing link target give the same 422 `link_target_not_found`. |
| **D6 · criteria leak nothing** | Publish refuses criteria that compare an input with a stored field. For people and AI, criteria see only what the caller may see. Messages are fixed text. An input filled from the record's own data may be a choice, state, team or person, **never a record id**: otherwise a requester could steer a workflow to a record by typing its id. |
| **D7 · one condition language** | ADR-010's expression tree, plus `field`, `param` and `linked` (exists or count, at most two links deep). Workflow conditions accept it as `when`; the old `{field, op, value}` form still works. Access rules can't use the new parts. |
| **D8 · rule sets** | Ordered rules, first match wins, with a required default. Strategies are our Go code: `fixed`, `round_robin`, `least_open`. Nobody eligible: the rule's `fallback`, never a retry loop. Only tenant admins edit rule sets. |
| **D9 · workflow steps** | New steps `action` and `rules`. One activity, `ApplyStep`, does each in one transaction: look up the idempotency key `wf:<workflow>:<step>` and stop if already done; lock the round-robin cursor, then records in id order; choose; write. It returns only the next step's id, through a new `apply` Directive: `next`, `on_rejected` (criteria failed) or `on_no_match`. An `action` step uses the ontology version fixed when the workflow was published. A `rules` step uses the **current** one, so a routing change takes effect at once (CTO ruling, R2-3). `update_record` still works. |
| **D10 · when a workflow starts** | Triggers `record.created` and `record.updated` gain an optional `when`. There is no separate "automation" object: a workflow with one `action` step does that job. |
| **D11 · start on a date** | New trigger `{on: "date.due", entity, field, offset}`, for example `end_date` and `-P30D`, also with `when`. It runs on Temporal, without Temporal Schedules. See below. |
| **D12 · why did this happen?** | Each action's audit row records the action, version, source, actor, inputs, links changed and which rule matched. `GET /api/v1/records/{entity}/{id}/decisions` shows them to anyone who can read the record. It reads **only** through the existing audit reader and its masking (ADR-004-A1); `nava_app` gets no new grant. Every record id the reader can't read is removed, and non-admins see only pass or fail per rule (S9). |
| **D13 · AI proposes** | An AI step lists up to 20 actions and gets one `propose_<action>` tool for each. The target is always the step's own record, set by Go; the tool has no field for it. Go checks inputs, criteria, confidence and the step's autonomy setting. Accepting a suggestion runs the action as **the person accepting**, with their rights. AI can't edit the ontology. |
| **D14 · rollout** | Two releases for every new step and trigger: the first teaches all services to read them, the second lets admins publish them. |

### Starting on a date (D11)

```mermaid
sequenceDiagram
  participant S as date.sweep workflow (Temporal)
  participant D as PostgreSQL
  participant R as Relay
  participant W as Renewal workflow (Temporal)
  S->>D: book my next run, one hour later, as an outbox row
  S->>D: find contracts whose end date is now 30 days away
  S->>D: per contract, in one transaction, mark as fired and queue a start
  R->>W: start the workflow from the outbox row
```

- **The job.** `date.sweep` is a new workflow type with one chain of runs per tenant that has a date trigger. It copies the audit sealer: each run first books the next through the outbox (`available_at`), so a failed run still has a successor. Publishing a first date trigger starts the chain.
- **Finding due records.** The field must be `format: date` and marked filterable, so ADR-006's date index finds them: the side table `rfv_ts`, or column `px_ts_1` if the field was promoted. The trigger waits until that index is `ready`. "Today" is taken in the tenant's time zone, in an activity (ADR-013-A1). Up to an hour late is accepted.
- **Once per date.** `date_trigger_fired (tenant_id, definition_id, record_id, due_value)` is written with the start row. Renew the contract to a new end date and it fires again for that date.
- **Nothing missed.** Each definition keeps `swept_through`. A run covers every day since then plus two days of overlap, which catches downtime and a save that straddles midnight (SP-4).
- **Already due when saved,** such as a contract entered 10 days before it ends: the save itself queues the start, under the same once-only key.
- **Already due when the trigger is published:** skipped unless the admin ticks "include". The impact report shows how many.
- **Cause (I9).** Each start is a **new** origin at depth 0 (`cascade.ClaimRootStart`). Today's `ClaimStart` would reuse the cause of the record's last edit.
- **Not for minute-level deadlines.** Response-time targets with business hours need their own design.

## Consequences

- **S8 no longer arises:** there is no separate rule-author role. If one is added later, S8 (a)–(d) are its conditions. S10 and S11 go with the features they concern.
- **Temporal server:** the Authorizer's allow-list gains `date.sweep`, so that image ships first. `worker.enableScheduler` stays `false`.
- **Suggested order:** (1) D11 and `when`, which need no ontology; (2) D1, D2, D4–D7, D12; (3) D8, D9; (4) D3; (5) D13 with S38, S40 and S42. The Technical Lead decides, including whether those stories wait (Q3) and which side effects come first (Q4).
- **Backlog to update in the plan:** TICK-1354, TICK-1360, TICK-1361, TICK-1333.

## Acceptance tests

| CI | Proves |
|---|---|
| 1 | Another tenant's group, state, type or record is refused in the ontology, links and inputs; purge removes links from both ends |
| 2 | Only `internal/records` writes or reads `record_links` |
| 3 | A hidden link end looks exactly like a missing one, in every reader, for every pair of types, including a type with no access rules |
| 4 | Same idempotency key: one write, one audit row; different body: 409 |
| 5 | Publishing mid-run: `action` keeps its version, `rules` uses the new one and records it |
| 6 | 50 concurrent round-robin assignments differ by at most 1; a retry after commit moves the cursor once |
| 7 | An AI step can't run an unlisted action, name another record, or edit a field its identity can't; accepting without write access is 403 |
| 8 | Criteria can't be used to guess a masked field or hidden link |
| 9 | `decisions` never shows a hidden record's id or a masked value |
| 10 | Date trigger: fires once; again after renewal; after 5 days of downtime; across midnight in the tenant's zone; not for another tenant |
| 11 | A renewal workflow that edits the same date doesn't start itself again |
| 12 | A loop of actions starting workflows stops at the I9 limit |

## API test scenarios

Every row also tests 401 and that another tenant's id is 404. Refusals write nothing.

| Operation | Scenarios |
|---|---|
| `GET`, `PUT /api/v1/ontology/draft` | 200; 403 not an admin; 412 stale; 422 bad shape, unknown reference, over a cap |
| `POST /api/v1/ontology/draft:publish` | 200 with impact report; 403; 412; 422; repeat with the same key publishes once |
| `GET /api/v1/ontology/versions/{n}` | 200; 403; 404 |
| `POST …/actions/{key}` | 200; 200 replay, writes once; 403; 404 unknown action or unreadable record; 409 key reused with another body; 412; 422 inputs, `action_criteria_failed`, `link_target_not_found`, `link_cardinality` |
| `GET …/{id}/links`, `GET …/{id}/decisions` | 200, hidden ends removed; 404 unreadable record |
| Workflow publish (existing) | 422 `date.due` on a field that isn't a filterable date, offset beyond ±3650 days, or unknown action or rule set |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| R1 (`AR-TICK-1558-01`) | Workflows skip the authorizer, so an action's criteria are their only gate. Same as today's `update_record`. | Security & Multi-Tenancy Reviewer | An action can edit a record other than its own |
| R2 (`AR-TICK-1558-02`) | `linked` and `least_open` may be slow at scale: **not measured**. SP-2 (a Design spike, needs a CPU slot) runs before phases 3 and 4. | Postgres & Data Modeling Specialist | p95 of `ApplyStep` over 50 ms at 800k records |
| R3 (`AR-TICK-1558-03`) | A model can choose a permitted but wrong action. | Technical Lead | Wrong choices above the step's threshold in trial runs |
| R4 (`AR-TICK-1558-04`) | Many records due on one day start many workflows. The relay shares capacity between tenants, but that tenant waits. | Technical Lead | A tenant queues over 10,000 starts in a day |

## Rejected options

| Option | Why |
|---|---|
| Follow Palantir's model fully | Built for large data teams. See the cut list below. |
| A graph database or external rules engine | New vendor; data and access checks outside our pipeline. |
| Tenant scripts | Breaks I8, and the AI can't read what a script does. |
| Let the AI use `update_record` | It could write any field. |
| **Temporal Schedules** for dates (the CTO's Q5 ruling) | They start workflows directly, which breaks I6. Our server is built to refuse to start with them on. They need their own ADR and a spike (RFC-001). One per record is needed, or a sweep anyway. |
| **One sleeping workflow per contract** | Every edit of the date must wake it, every contract keeps a run open for months, and our timers stop at 30 days. |

**Cut from rev 1, with the trigger to add it back**

| Cut | Why | Add when |
|---|---|---|
| Interfaces (shared shapes) | An action can list several types (D4) | Three types need one action on differently named fields |
| Rule-author role, second approver | An admin had to approve anyway (S8) | A tenant asks to delegate routing |
| "Edit only through actions", states tied to actions | Switching it on would fail running workflows (R2-4) | A tenant must enforce it for audit |
| State-change log | The audit log already has each change | The response-time design needs reports |
| Skill matching | Links join records, and a person is not a record, so rev 1's design could not work. A team per skill covers it today | A tenant needs more skills than teams can express |
| Automations as their own object | Workflow triggers do it (D10) | Admins can't manage with one-step workflows |

**Dissent:** none yet on this text. D11 departs from the CTO's Q5 ruling; the CTO's answer goes here.

## Competitive Gate (ADR-008)

**Result:** PASS with accepted risk CP-SN-05
1. **Axis moved:** X2 configuration: from editing workflow branches per routing change to one rule-set publish with no code. Not yet measured.
2. **Pain points:** avoids CP-FW-04 (routing by team and workload is core, not an add-on; skill matching is cut, see above), CP-FW-05 (one model links tickets, contracts and sites), CP-FW-02 (workflow depth). Risks repeating CP-SN-05 (learning curve): accepted because templates ship filled in and several concepts were cut; owner Technical Lead; revisit if a trial admin can't add a routing rule unaided.
3. **Measured by:** M-X2 (planned).
4. **Parity:** I1–I9 unchanged.
