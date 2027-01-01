---
type: adr
id: ADR-019
title: "One shared model of a customer's business (records, links, actions, rules) for workflows, assignment and AI steps"
status: ACCEPTED
date: 2026-12-14
issue: TICK-1558
rfc: RFC-043 rev 2 (docs/adr/ADR-019/rfc/RFC-043-tenant-ontology.md)
supersedes: none
amends: "ADR-001-A5 A5-6 (a second constructor, ClaimRootStart, for the date sweep only); ADR-004 (subject type action_run, action run, and masking of action inputs, D12); ADR-010 D11 Q1 (answered: one expression tree); ADR-012 D8 (apply.actions = the actions below; apply.fields is dropped before it ships); D-3-33 (links can be removed, and workflows may write them); ADR-006 D7 (one more side-table reader, internal/datesweep/sweep.go, pageSQL only, the date sweep's platform read of rfv_ts or px_ts_1; only (date, record_id) leaves the query; erratum ADR-019-E1)"
---

# ADR-019: One shared model for workflows, assignment and AI

**Status: ACCEPTED, 2026-12-14.** The owner said we need not follow Palantir's documentation, only what is viable here, and asked for "30 days before a contract expires" on Temporal. This text is therefore smaller than RFC-043 rev 1, with one addition, D11. The Technical Architect, Security and the Postgres specialist re-checked it: D11 and D3 hold, no path between tenants was found, and all their findings were text changes, now included. The CTO accepted D11 in place of the Q5 ruling. All three confirmed their items, and the Solution Architect accepted it after the CTO's go-ahead (TICK-1558, RFC-043 thread).

> **Amended by [[ADR-019-A1-assignment-fairness-and-link-cap]]** (ACCEPTED 2026-12-17, after the SP-2 speed test failed): who can be assigned and what "open" means (D2, D8), a kept count for `least_open`, the order of locks (D9), a list of skipped dates (D11). Where the two differ, A1 wins. **Links (D3, and `linked` in D7) are postponed** by the owner (TICK-1583, 2026-12-16); A1 keeps their rules for later.
>
> **Amended by [[ADR-019-A3-actions-on-the-record-type]]** (ACCEPTED 2026-12-17, TICK-1595): there is no shared document and no `ontology_versions`. Each record type has its own document with its actions and rule sets (D1, D2, D4, D8), and a workflow version pins one version of it (D9). A hidden field in an action's criteria refuses (D5, D6), a new condition checks that a person is in the chosen team (D7), and an AI step is checked against two versions of the action (D13). D3 and D12 change slightly. Where they differ, A3 wins. Below, read "the ontology" as "the record type's document".

> **Amended by [[ADR-019-A2-unfinished-links-and-load]]** (ACCEPTED 2026-12-25, TICK-1592): two lists, finished and paused states, replace the list of open states (D2), and a person's load is what is on neither (D8). Its part on links (D3, D7, D9) is set aside and changes nothing here.

> **Erratum [ADR-019-E2](ADR-019-E2-limits-version-check-switched-off-null.md) (ACCEPTED 2026-12-30).** D5: where the version check goes, and an action still saves when a workflow it starts is switched off. D7: publish refuses `null` in a condition.
>
> **Erratum [ADR-019-E3](ADR-019-E3-refused-action-and-rules-reads.md) (ACCEPTED 2026-12-31).** D9: a step also takes `on_rejected` when the action's inputs are invalid or the record's own rules refuse the change. Without that way out, the run fails. D12: `decisions` leaves out every entry of a workflow for readers from whom any field is hidden.

> **Amended by [ADR-012-A3](ADR-012-A3-one-exit-from-an-ai-step.md) (ACCEPTED 2026-12-28).** D12: `decisions` leaves out every entry of an AI run, also an action that a person accepted, for readers from whom any field is hidden.

> **Amended by [ADR-034](ADR-034-one-main-workflow-per-record-type.md)** (ACCEPTED, 2027-01-01; not built yet). D10: a third start event, `record.entered_state`, starts a workflow when a ticket arrives in a state.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001 I1–I9 instead. Touched: I1, I4, I5, I6, I7, I8, I9. None is weakened.

**What changes:** a customer's administrator describes their business once: which kinds of records exist, how they relate, and which named actions may be taken on them. Workflows (automatic steps that run after a change), ticket assignment and AI steps (where an AI model suggests what to do inside a workflow) all use that one description. Workflows can also start on a date, such as 30 days before a contract ends.
**Why:** today a workflow changes a ticket only by overwriting individual fields. It can't say "this contract covers that site", it can't share out tickets among a team, and an AI step would have no safe, limited list of things it may do.
**What you'll see when it's done:** an administrator creates a "Contract" record type, links contracts to sites, and adds an action "Renew contract". Thirty days before a contract's end date its renewal workflow starts. A new network ticket goes to the network team's least busy member, and the ticket shows which rule sent it there. The AI can only suggest the actions the administrator listed.

**Codes used below:**
- **Tenant** = one customer. **Entity type** = a kind of record (incident, contract), built in or created by the tenant. **Mask** = the fields a reader may not see. **RLS** = row-level security: PostgreSQL itself hides other tenants' rows.
- **Ontology** = the tenant's shared description defined here. **Link** = a relationship between two records. **Action** = a named change with typed inputs. **Rule set** = an ordered table of "when this, take that action".
- **Write pipeline** = the one code path that saves a record (`internal/records/pipeline`). **Authorizer** = its access check. **Contract A1** = its rule that workflow writes skip that check. **Outbox** = the table where a change queues its follow-up work; the **relay** is the only process that starts workflows, from outbox rows. **Audit sealer** = an existing recurring job (`audit.seal`) that runs this way: each run first queues its own next run as an outbox row.
- **Interpreter** = our Temporal workflow that runs tenants' workflow definitions; a **Directive** is what it is told to do next. **Temporal Schedules** = Temporal's built-in timetable feature (`worker.enableScheduler` switches it on). **Temporal Authorizer** = our Temporal server's allow-list of workflow types, a different check from the write pipeline's; a **start-only** type may be started from an outbox row but never by another workflow run. **Write port** = the path a workflow uses to save, which skips the access check (contract A1).
- **Definition** = a published workflow. **Cause and depth** = each automatic change records what set it off and how many steps from the start it is. `ClaimStart` queues a workflow start that keeps that count; `ClaimRootStart` queues one that begins a new count. **D-3-33** = the earlier decision that links are never removed.
- **ADR-006 date index** = where a filterable date field is indexed: the side table `rfv_ts`, or the column `px_ts_1` on `records` once the field is **promoted** (moved there for speed). The index's `storage` says which one to read; its state is `ready`, `promoting` or `demoting` while it can be read. **`nava_app`** = the API's database role; the **audit reader** = the narrower role that reads the audit log (ADR-004-A1). **Confidence** and **autonomy** = an AI step's threshold and its "suggest or act" setting from ADR-012; by default a person accepts each suggestion. **CP-xx, X2, M-X2** = entries in ADR-008's list of competitors' pain points, its configuration axis and that axis's metric.
- **I1** tenants apart, **I4** one write pipeline, **I5** one access check, **I6** workflows start only through the outbox, **I7** nothing happens twice, **I8** configuration, not code, **I9** chains of automatic changes are bounded.
- **ADR-001** = platform blueprint, **ADR-004-A1** = who may read the audit log, **ADR-006** = filterable fields, **ADR-008** = Competitive Gate, **ADR-010** = access rules, **ADR-012** = AI in workflows (its stories **S38, S40, S42** are not built), **ADR-013-A1** = time zones. **S1–S11, B1, R2-n, Q-n** = review findings and questions in [critique](ADR-019/critique/). **Annex** = [tables, migrations and grants](ADR-019/annex-tables-and-migrations.md). **SP-n** = spikes, **CI-n** = acceptance tests.

## Decision

| # | Decision |
|---|---|
| **D1 · one document** | `ontology_versions (tenant_id, version, doc, state draft\|published, …)`, format `nava.ontology/v1`, RLS forced. Admins edit a draft. Publish checks that every type, field, state, group and person it names is this tenant's, shows which workflows and rule sets the change affects, and audits. Caps per tenant: 200 types described, 400 link types, 500 actions, 100 rule sets of 200 rules. Caches are keyed `(tenant_id, version)`. |
| **D2 · record types** | Any entity type can take part, including ones the tenant created (contract, site, product). The ontology adds only a description and a title field; records stay where they are. We ship `asset`, `site` and `contract` as editable templates. A type, field or state in use here can't be removed (422 `ontology_reference`). |
| **D3 · links** | Extends the live table `record_links`; no second table of links. `relates_to` stays built in, undirected and reserved; types a tenant defines are directed. Publishing the ontology writes each type to `record_link_types (tenant_id, key, single_source, single_target)`. Each tenant-defined link copies its type's two flags, and a foreign key on type and flags makes PostgreSQL refuse a wrong flag, an unknown type, or a change to a type in use. "Only one parent" uses two fixed partial unique indexes, so no index per tenant (SP-1). A workflow's link has no `created_by`; `created_by_system` says `workflow`. Actions can remove links, each removal has its own audit entry, and **removed links stay in the record's history**. **One function in `internal/records` reads links**, live and removed, and replaces `readableLinks`. It applies the read rule and masks of **each end's own entity type**; a type with no access rules is denied. If you can't read the other end, the link doesn't exist for you, and neither do its history entries. Details: [annex 1](ADR-019/annex-tables-and-migrations.md#1-links-d3). |
| **D4 · actions** | `{key, targets: [entity types], description, params, criteria, edits, side_effects}`. `params` is JSON Schema. Edits are a closed list: set a field, change state, link, unlink. Side effects are outbox rows only. One action can target several types: every record already has assignee and team columns, so "Assign to team" works on all of them. |
| **D5 · running one** | `POST /api/v1/records/{entity}/{id}/actions/{key}`, with `If-Match` and `Idempotency-Key`. One action = one pass of the write pipeline, in one transaction. Go checks that every input whose schema type is a record reference names a record of this tenant that the caller can read. **A person** needs write access to the record and to every field edited. **An AI** is checked the same way as its own agent identity (`Source=ai`), never through the workflow's write port. **A workflow** skips the authorizer (contract A1), so `criteria` are its only gate, and an action whose criteria refer to the current user can't be used in one. A hidden and a missing link target give the same 422 `link_target_not_found`. |
| **D6 · criteria leak nothing** | Publish refuses criteria that compare an input with a stored field. For people and AI, criteria see only what the caller may see. Messages are fixed text. An input filled from the record's own data may be a choice, state, team or person, **never a record id**: otherwise a requester could steer a workflow to a record by typing its id. |
| **D7 · one condition language** | ADR-010's expression tree, plus `field`, `param` and `linked` (exists or count, at most two links deep). Workflow conditions accept it as `when`; the old `{field, op, value}` form still works. Access rules can't use the new parts. |
| **D8 · rule sets** | Ordered rules, first match wins, with a required default. Strategies are our Go code: `fixed`, `round_robin`, `least_open`. Nobody eligible: the rule's `fallback`, never a retry loop. Only tenant admins edit rule sets. |
| **D9 · workflow steps** | New steps `action` and `rules`. One activity, `ApplyStep`, does each in one transaction: look up the idempotency key `wf:<workflow>:<step>` and stop if already done; lock the round-robin cursor, then records in id order; choose; write. It returns only the next step's id, through a new `apply` Directive: `next`, `on_rejected` (criteria failed) or `on_no_match`. An `action` step uses the ontology version fixed when the workflow was published. A `rules` step uses the **current** one, so a routing change takes effect at once (CTO ruling, R2-3). `update_record` still works. |
| **D10 · when a workflow starts** | Triggers `record.created` and `record.updated` gain an optional `when`. There is no separate "automation" object: a workflow with one `action` step does that job. |
| **D11 · start on a date** | New trigger `{on: "date.due", entity, field, offset}`, for example `end_date` and `-P30D`, also with `when`. It runs on Temporal, without Temporal Schedules. See below. |
| **D12 · why did this happen?** | Each action writes its own audit entry, `action_run`, beside the record's normal one: action, version, source, actor, inputs, links changed and which rule matched. `GET /api/v1/records/{entity}/{id}/decisions` shows them to anyone who can read the record *(entries of an AI run: only to readers from whom no mask hides anything, ADR-012-A3)*. Rules below. |
| **D13 · AI proposes** | An AI step lists up to 20 actions and gets one `propose_<action>` tool for each. The target is always the step's own record, set by Go; the tool has no field for it. Go checks inputs, criteria, confidence and the step's autonomy setting. Accepting a suggestion runs the action as **the person accepting**, with their rights. AI can't edit the ontology. |
| **D14 · rollout** | Two releases for every new step and trigger: the first teaches every service to read and run them while publish still refuses them; the second lets admins publish them. A rollback to the first release then never meets a definition it can't read. |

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

- **One chain per tenant.** `date.sweep` is a new workflow type. Each run first books the next one through the outbox, as the audit sealer does. A row per tenant, `date_sweep_head`, names the only valid next run. A run locks it and books only if it names that run's own outbox row, so a retry, an old run or a second publish books nothing. Publishing the first date trigger starts the chain. It ends at the first run that finds no date trigger left.
- **A stopped chain is noticed.** Booking retries without limit. One alert fires when the next run is over 10 minutes late, another when a trigger has had no completed sweep for 3 hours. An admin route restarts a dead chain.
- **Finding due records.** The field must be `format: date` and filterable, so ADR-006's date index finds them: `rfv_ts`, or `px_ts_1` if the field was promoted. The sweep runs only while that index is `ready`, `promoting` or `demoting`. A field that a published date trigger uses can't be removed or made unfilterable. "Today" is taken in the tenant's time zone (ADR-013-A1). Up to an hour late is accepted.
- **Once per date.** Each record fires in its own transaction: lock it, re-read its date, the current workflow version and `when`, write `date_trigger_fired (tenant_id, record_id, definition_id, due_value)`, queue the start. If the date has changed, do nothing. A renewed contract fires again for its new date.
- **A false `when` is decided once.** The row is written as skipped, and that date is not checked again. Otherwise the result would depend on when someone edits the record. For "once it becomes active", use `record.updated` with `when`.
- **Nothing missed.** A run covers every day since `swept_through`, plus two days of overlap for a save that straddles midnight (SP-4). `swept_through` moves only when every due record up to the run's "today" is fired, skipped or no longer due, and the field's index was readable, with the same `storage` value, for the whole run. One failing record is logged, doesn't stop the others, and holds `swept_through` where it is.
- **Already due when saved,** such as a contract entered 10 days before it ends: the save itself queues the start, but only for a new record or when this write changed the date.
- **Already due when published:** skipped, unless the admin ticks "include"; the impact report shows how many. `sweep_from` holds the publish day, and no sweep looks at due dates on or before it. Republishing keeps `sweep_from` and `swept_through` unless the field or offset changed.
- **Cause (I9).** Only the sweep uses `ClaimRootStart`, which begins a new count at depth 0. A start queued by a save uses today's `ClaimStart`, so a workflow or AI that sets a due date can't reset the loop limit. If that start is refused as a loop, it is audited and the fired row stays, so the sweep doesn't start it later. A workflow that keeps moving its own date forward starts at most once a day per record.
- **Tables, query rules, alerts and Authorizer:** [annex 2](ADR-019/annex-tables-and-migrations.md#2-starting-on-a-date-d11).
- **Not for minute-level deadlines.** Response-time targets with business hours need their own design.

### Who sees an action's inputs (D12)

1. **Where it lives.** In the `diff` of the `action_run` entry, so the audit log's existing grants, hash and erasure cover it ([annex 3](ADR-019/annex-tables-and-migrations.md#3-audit-entries-for-actions-d12)).
2. **`decisions` masks per reader, admins included.** An input is masked if it sets, or is compared with, a field that reader can't see. The entry lists, for each input, the fields it sets or is compared with ([annex 3](ADR-019/annex-tables-and-migrations.md#3-audit-entries-for-actions-d12)); an input with no listed field is hidden.
3. **No other route shows it.** The audit list and the export keep the entry but replace its whole `diff` with `{"redacted":"diff"}`, so the export can still be verified. Record history leaves the entry out; the field changes are already there.
4. **Record ids are checked on `nava_app`** before the response, because the audit reader can't read `records`. Ids the reader can't read are removed. Non-admins see only pass or fail per rule (S9).
5. **Erasing a record** also erases its `action_run` entries.

## Consequences

- **S8 no longer arises:** there is no separate rule-author role. If one is added later, S8 (a)–(d) are its conditions. S10 and S11 go with the features they concern.
- **Temporal server:** the Temporal Authorizer allows `date.sweep` as a start-only type, so the new Temporal server image ships before any date trigger can be published. `worker.enableScheduler` stays `false`.
- **Suggested order:** (1) D11 and `when`, which need no ontology; (2) D1, D2, D4–D7, D12; (3) D8, D9; (4) D3; (5) D13 with S38, S40 and S42. The Technical Lead decides, including whether those stories wait (Q3) and which side effects come first (Q4).
- **Parent records:** ADR-001-A5 (A5-6), ADR-004 (R2), D-3-33 and ADR-006 D7 (added by [erratum E1](ADR-019-E1-d11-sweep-reads-adr-006-date-index.md)) each carry an "Amended by ADR-019" line.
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
| 9 | A masked value copied into an input, or a hidden record's id, never shows in `decisions`, history, the audit list or the export, for admins too. After erasure, none of them returns the inputs |
| 10 | Date trigger: fires once; again after renewal; after 5 days of downtime; across midnight in the tenant's zone. Tenant B's records due the same day are not seen, and a direct insert naming B's record or definition is refused |
| 11 | A renewal workflow that edits the same date doesn't start itself again. Runs that each set a different, already-due date stop at or before the I9 limit |
| 12 | A loop of actions starting workflows stops at the I9 limit |
| 13 | One chain: a booking retried after commit, two publishes at once, and a duplicate start each leave exactly one pending `date.sweep` row. Removing the last date trigger ends the chain. A publish racing that end leaves one chain |
| 14 | A dead start row raises "chain dead", and a restart resumes with nothing missed. With the sweep failing but booking working, "sweep stuck" fires. Restarting a live chain is 409 |
| 15 | Three records due, one fails for 3 days: the other two fire once and `swept_through` stays. Once fixed, the third fires once |
| 16 | A date-started workflow that sets its date to another already-due date: one start and one `cascade_cycle` row. The next sweep starts nothing |
| 17 | With "include" off, a record due yesterday doesn't fire at the first sweep, or when its title is edited |
| 18 | A removed link shows in history as linked, then unlinked, to a reader of both ends. A reader who can't read the other end sees neither entry, and nothing hints at them. Same once the other end is purged |
| 19 | `when` is false on the due day: no start, then or after the record is edited to make it true. A new date is checked again |
| 20 | While the date index is not readable, `swept_through` stays and nothing is lost |
| 21 | PostgreSQL refuses a wrong link flag, an unknown type and a change to a type in use, also while another session adds a link. B→A after A→B is refused for `relates_to` and accepted for a directed type |

## API test scenarios

Every row also tests 401 and that another tenant's id is 404. Refusals write nothing.

| Operation | Scenarios |
|---|---|
| `GET`, `PUT /api/v1/ontology/draft` (replaced by [A3](ADR-019-A3-actions-on-the-record-type.md#api-test-scenarios), as are the next two rows) | 200; 403 not an admin; 412 stale; 422 bad shape, unknown reference, over a cap |
| `POST /api/v1/ontology/draft:publish` | 200 with impact report; 403; 412; 422; repeat with the same key publishes once |
| `GET /api/v1/ontology/versions/{n}` | 200; 403; 404 |
| `POST …/actions/{key}` | 200; 200 replay, writes once; 403; 404 unknown action or unreadable record; 409 key reused with another body; 412; 422 inputs, `action_criteria_failed`, `link_target_not_found`, `link_cardinality` |
| `GET …/{id}/links`, `GET …/{id}/decisions` | 200, hidden ends removed; 404 unreadable record |
| `POST /api/v1/workflows/date-sweep:restart` | 200, audited, one chain; replay with the same key restarts once; 403 not an admin; 409 the chain isn't dead, or there is none |
| Workflow publish (existing) | 422 `date.due` on a field that isn't a filterable date, offset beyond ±3650 days, or unknown action or rule set |
| Entity type publish (existing) | 422 `trigger_reference` when it removes, or makes unfilterable, a field a published date trigger uses |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| R1 (`AR-TICK-1558-01`) | Workflows skip the authorizer, so an action's criteria are their only gate. Same as today's `update_record`. | Security & Multi-Tenancy Reviewer | An action can edit a record other than its own, or a workflow can take a link target from record data |
| R2 (`AR-TICK-1558-02`) | `linked` and `least_open` may be slow at scale: **not measured**. SP-2 (a Design spike, needs a CPU slot) runs before phases 3 and 4; [its scope](ADR-019/annex-tables-and-migrations.md#5-added-to-sp-2-speed-needs-a-cpu-slot). | Postgres & Data Modeling Specialist | p95 of `ApplyStep` over 50 ms at 800k records |
| R3 (`AR-TICK-1558-03`) | A model can choose a permitted but wrong action. | Technical Lead | Wrong choices above the step's threshold in trial runs |
| R4 (`AR-TICK-1558-04`) | Many records due on one day start many workflows. The relay shares capacity between tenants, but that tenant waits. | Technical Lead | A tenant queues over 10,000 starts in a day |

## Rejected options

| Option | Why |
|---|---|
| Follow Palantir's model fully | Built for large data teams. See the cut list below. |
| A graph database or external rules engine | New vendor; data and access checks outside our pipeline. |
| Tenant scripts | Breaks I8, and the AI can't read what a script does. |
| Let the AI use `update_record` | It could write any field. |
| **Temporal Schedules** for dates (the CTO's first Q5 ruling) | They start workflows directly, which breaks I6. Our server is built to refuse to start with them on. They need their own ADR and a spike (RFC-001). One per record is needed, or a sweep anyway. |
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

**Dissent:** one point. The Postgres specialist would re-check a false `when` every hour for two days, so a record corrected in that time still starts. The CTO ruled against it, because the result would depend on when someone edits the record. The CTO's first answer on dates (Q5, Temporal Schedules) was withdrawn in favour of D11.

## Competitive Gate (ADR-008)

**Result:** PASS with accepted risk CP-SN-05
1. **Axis moved:** X2 configuration: from editing workflow branches per routing change to one rule-set publish with no code. Not yet measured.
2. **Pain points:** avoids CP-FW-04 (routing by team and workload is core, not an add-on; skill matching is cut, see above), CP-FW-05 (one model links tickets, contracts and sites), CP-FW-02 (workflow depth). Risks repeating CP-SN-05 (learning curve): accepted because templates ship filled in and several concepts were cut; owner Technical Lead; revisit if a trial admin can't add a routing rule unaided.
3. **Measured by:** M-X2 (planned).
4. **Parity:** I1–I9 unchanged.
