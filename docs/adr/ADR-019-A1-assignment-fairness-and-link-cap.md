---
type: adr-amendment
id: ADR-019-A1
title: "Amendment A1 to ADR-019 D7, D8, D9 and D11: who can be assigned, a kept count for least busy, a cap on links read, and a list of skipped dates"
status: PROPOSED
date: 2026-12-16
issue: TICK-1583
rfc: none (from the SP-2 result and the discussion on TICK-1583; see docs/adr/ADR-019/A1/README.md)
supersedes: none
amends: "[[ADR-019-tenant-ontology]] D2 (open states), D7 (where `linked` may be used, and its cap), D8 (who is eligible, ties), D9 (lock order), D12 (entries for steps that ran nothing), D11 (list of skipped records), CI-6; annex sections 2 and 4"
evidence: "SP-2 (docs/adr/ADR-019/spikes/sp2/README.md, PR #1314): FAIL. Correctness test by the Technical Architect (docs/adr/ADR-019/A1/critique/technical-architect.md)."
---

# ADR-019 amendment A1: fair assignment, and a limit on links read

> **Status: PROPOSED.** It becomes ACCEPTED when the Technical Architect and the Security & Multi-Tenancy Reviewer approve this text **and** the second SP-2 run passes the cells below.
>
> **Amendment proposed: [[ADR-019-A2-unfinished-links-and-load]]** (TICK-1592): two lists replace `open_states` (A1-2), and, only if links are built, a new lock order (A1-5) and limits that count only links that must be read (A1-6, A1-8).
>
> **Invariants source.** The project description defines no invariants, so that check is **incomplete**; this doesn't block acceptance. Checked against ADR-001 I1–I9 instead.

**What changes:** this corrects a design that isn't built yet. When rules pick someone from a team, people who are away are left out. "Least busy" compares only work of the same kind, such as tickets with tickets. A rule that would have to look through more than 1,000 connected records (a site and its devices, for example) stops, and the choice the administrator set for "no rule fits" is used. Administrators can also list the contracts whose automatic renewal did not start on its day.
**Why:** a speed test on 800,000 records showed that finding the least busy person, and checking a record with 10,000 links, are too slow for large customers. Reviewing it also showed that 50 tickets arriving together would all go to one person.
**What you'll see when it's done:** switch someone to "not available" and new tickets go to their teammates. Create 50 tickets at once for a team of ten equally busy people, and nobody gets more than 15. Ask which contracts were skipped on their due day, and get a list.

**Codes used below:**
- **A1-n** = this amendment's rules. **ADR-019** = the design this corrects: one description of a customer's business, shared by workflows, assignment and AI. **D2** = its record types, **D7** = its condition language, **D8** = its rule sets, **D9** = its workflow steps, **D11** = starting on a date, **D12** = its record of why something happened, kept as `action_run` entries in the audit log. **CI-6** = its test that 50 simultaneous `round_robin` assignments leave no two people more than one ticket apart. **SP-2** = the speed test. **S77 to S84** = the stories that build ADR-019. **P19-nn** = their tasks.
- **Ontology** = that description; tenant admins edit a draft and **publish** it. **Link** = a relationship between two records. Conditions can look one or two **levels** away: the linked records, or the records linked to those. **Date sweep** = the hourly job that starts workflows on a date; it notes each record it handled in `date_trigger_fired`, with the date (`due_value`) and the outcome: `started`, `skipped` (the condition was false) or `refused` (it would have been a loop).
- **Tenant** = one customer. **Principal** = a person or other account. **Rule set** = the ordered table "when this, take that action"; its **default** applies when no rule matches, and a rule's **fallback** when nobody can be assigned.
- **`round_robin`** = each person in turn, from a stored position, the **cursor**. **`least_open`** = the person with the fewest open records of the type being assigned. **`fixed`** = a named person or team.
- **`ApplyStep`** = the one database transaction that runs a workflow step; a **`rules`** step uses a rule set, a **`condition`** step branches, and **`on_rejected`** is where a workflow goes when an action is refused, **`on_no_match`** where it goes when no rule gave it anything to do. **`linked`** = a condition on linked records: `exists` (is there one?) or `count` (how many?). **Criteria** = the conditions an action needs. **`when`** = the condition on a workflow's trigger. **`decisions`** = the API that shows why something happened.
- **Write pipeline** = the one code path that saves a record. **RLS** = row-level security: PostgreSQL itself hides other tenants' rows. It is **forced** when it also binds the table's owner, `nava_migrator`, the role that runs migrations. **`nava_app`**, **`nava_worker`** = the API's and the workers' database roles.
- **I1** tenants apart, **I3** least privilege, **I4** one write pipeline, **I5** one access check, **I7** nothing happens twice, **I8** configuration, not code (ADR-001).

## What SP-2 found

| Part of ADR-019 | p95 at 800,000 records (limit 50 ms unless stated) | Consequence |
|---|---|---|
| Link tables and indexes; `linked` on ordinary records | 22 to 33 ms | No change |
| Date sweep, 10,000 due records | 68 and 82 s (limit 50 minutes) | No change |
| `round_robin`, one shared cursor | 109 and 149 ms; 24 ms with a rule per client | A1-5 states the limit |
| `least_open`, large tenant | 66 to 84 ms; 28 to 47 ms with a first version of a kept count | A1-3 |
| `linked` from a record with 10,000 links | 81 to 699 ms | A1-6, A1-7 |

## Decision

| # | Rule |
|---|---|
| **A1-1 · who can be assigned** | `round_robin` and `least_open` choose only among members of the rule's team who are people (`principals.kind = 'user'`), enabled, not removed, and **available**. Availability is a switch per person, on by default, set by that person or a tenant admin. With nobody left, the rule's `fallback` applies (D8). `fixed` ignores only the switch, because the administrator named that person; if the person is disabled or removed, the rule's `fallback` applies. Switching someone off moves none of their existing records. |
| **A1-2 · what "open" means** | The ontology lists `open_states` for a record type, a subset of its states. `least_open` counts a person's records **of the type being assigned** in those states. Publish refuses a `least_open` rule on a type without `open_states`: 422 `open_states_required`. |
| **A1-3 · kept count** | New table `assignee_state_count`: how many records each person has, per type and state. `least_open` adds up the open states, so changing `open_states` needs no recount. A trigger on `records` keeps it in the record's own transaction; no Go code writes it. |
| **A1-4 · ties** | Equal counts are ordered by `md5(principal_id \|\| record_id)`, not by person id. Tickets arriving together can't see each other's choice, so some unevenness in a burst is accepted: at most 15 of 50 tickets for one of ten equally busy people (A1-T2). There is no lock per team. |
| **A1-5 · order of locks (replaces D9's)** | Look up the idempotency key; lock the step's record; evaluate the rules; lock, in id order, the records the action will link to or unlink from (not the ones a condition only reads); lock the matched rule's cursor; choose; write. The trigger's count rows come last, with the write. One `round_robin` rule handles about 100 assignments a second, measured on a laptop without network time; expect less in production. |
| **A1-6 · cap on links** | `linked` reads at most 1,000 links at each level. If either level has more, the answer is "too many", also when a match was already found; otherwise it would depend on which links PostgreSQL reads first. Under the cap, `count` counts distinct records. |
| **A1-7 · past the cap** | **`rules` step:** stop evaluating, take the rule set's default. **An action's criteria:** they fail, so a workflow takes `on_rejected`, and a person or an AI gets the ordinary 422 `action_criteria_failed`. The reason `too_many_links` is stored as A1-11 says and shown in `decisions` to tenant admins only. For anyone else, a capped rule set looks exactly like one where no rule matched, and `decisions` never gives them the counts or who was unavailable. |
| **A1-8 · hidden links** | For a person or an AI, links they can't read are left out at each level **before** the cap applies. **For a person or an AI, one condition also reads at most 20,000 links in total, hidden ones included. Past that, they get the same 422 `action_criteria_failed`, with no reason given.** Below that limit, hidden links never cause a refusal. Past it a refusal can hint at them, as response time can: see `AR-TICK-1583-03`. The second SP-2 run measures 5,000, 10,000 and 20,000; the limit becomes the largest that passes. As in A1-6, going past it refuses even if a match was already found. For a workflow, the cap applies to all links. |
| **A1-9 · where `linked` may be used** | Only in rule conditions and action criteria. Publish refuses it in a trigger's `when` and in a `condition` step (422 `linked_not_allowed`): neither has a defined way out past the cap, and a trigger's `when` would add its cost to every save. |
| **A1-10 · skipped dates** | Tenant admins can list the records for which a date trigger did not start, with the due date and the outcome (`skipped` or `refused`). As D11 says, the condition is checked once, when the date comes; if it is false then, that date never starts the workflow. The contract template does **not** include a second workflow on `record.updated`: it would start on every edit while its condition is true. |
| **A1-11 · what is recorded when nothing ran** | A rule set's default may be "do nothing"; the workflow then takes `on_no_match`. That case, and every workflow action whose criteria fail, writes an `action_run` entry with outcome `not_run`, in the transaction that stores the step's idempotency key, so once per step even if it is retried. `too_many_links` goes in that entry, or in the default's own entry if the default ran an action. Non-admins see `not_run` without a reason, whatever the cause. A person's or AI's refused action (422) stores nothing, so no reason either. |

```mermaid
flowchart TD
  R["Rules step: lock the record"] --> Q{"Rule's condition"}
  Q -->|"no match"| N["next rule"]
  Q -->|"more than 1,000 links"| D["rule set's default, reason kept for admins"]
  Q -->|"match"| E{"Anyone available in the team?"}
  E -->|"no"| F["rule's fallback"]
  E -->|"yes"| C["least_open: lowest count, ties by hash<br/>round_robin: next in turn"]
```

## Tables

| Table | Definition | Rights |
|---|---|---|
| `assignment_availability` | `(tenant_id, principal_id, principal_kind, available, updated_at)`, key on the first two; foreign key with the kind to `principals`, as `principal_preferences` has. No row means available. Audited, with new subject type `assignment_availability`. Not a column of `principal_preferences`: that table is exempt from audit because only its owner writes it. | `nava_app`: select, insert, update of `available` and `updated_at` only. `nava_worker`: select |
| `assignee_state_count` | `(tenant_id, principal_id, entity_definition_id, state, n)`, key on the first four. Audit-exempt: derived from `records`. | `nava_app`, `nava_worker`: select, insert, update of `n` only |

Both have forced RLS, one policy per command, `tenant_id` first. `nava_worker` also gains select on `principals.kind` and `principals.enabled`, which A1-1 needs, and no other column. The comment in `db/grants.yaml` that says it never reads `enabled` changes in the same PR.

**The trigger.** `AFTER INSERT`, `UPDATE` and `DELETE` on `records`, per statement, `SECURITY INVOKER`. It adds up the changes per key and applies them in key order, so two opposite reassignments don't deadlock. This holds because each transaction writes one record; today an action edits only its own record. If that ever changes, the Solution Architect reviews the order first. `n` has no `>= 0` check: a wrong count must not stop a ticket being saved. A1-T3 guards the trigger. The same task (P19-18) documents an operator script that compares one tenant's counts with its records and repairs them, under the rule for fills below. It blocks `records` for every tenant while it runs; nothing runs it on a schedule.

**Rollout.** One migration transaction, with `lock_timeout` at 5 seconds, creates the table, its grants and the trigger, and fills the counts.
- **Every fill or repair runs as `nava_migrator`.** For each tenant, one transaction at `READ COMMITTED` lifts `FORCE` on `records`, which locks out all other use, **before** it counts. It then replaces that tenant's counts, setting keys that no longer have records to 0, and restores `FORCE` before commit. Without that lock, saves made during the count are lost from it (tested: 8 and 10 wrong counts). The first fill does the same for all tenants in the migration's own transaction.
- The grants must be in the migration itself. Otherwise every save fails until the migrate run applies `db/grants.yaml`. Both must list exactly the same rights and columns, or the migrator fails on a fresh database. This is the first `GRANT` in a migration, so P19-18 also corrects `docs/data/roles-and-grants.md` and the header of `db/grants.yaml`, which rule it out.
- Forced RLS hides `records` from `nava_migrator`, which is why a fill lifts `FORCE`; an error restores it. The count table gets its own `FORCE` after the fill. `20261202091000_field_index_slots.sql` does this only in its rollback and on a small table, so it says nothing about the time `records` is blocked. That blocks **reads and writes** of `records` while it fills. The second SP-2 run reports for how long. Over 10 seconds at 800,000 records, the fill must be split into one transaction per tenant, as above, before S81 ships. `FORCE` is then never off between transactions. Not as `nava_worker`: that role can't take the lock.
- Older servers' writes are counted too, because the trigger runs in the database. No separate recount release is needed.
- Every role that writes `records` needs rights and policies on the count table, even for a write that changes no count. Today those are `nava_app` and `nava_worker`. A later purge or erasure job needs them too, or its deletes fail.

**Index for A1-10:** `date_trigger_fired (tenant_id, definition_id, due_value DESC, record_id) WHERE outcome <> 'started'`.

## Second SP-2 run: what must pass

p95 is the time that 95% of calls stay under. "Both tenants" are the test's large one (400,000 records) and a small one (44,444). The first run's FAIL rows stay in the report.

| Cell | Pass |
|---|---|
| `least_open` with A1-1, A1-3 and A1-4; 8 clients; teams of 10, 50 and 200; both tenants | p95 ≤ 50 ms |
| `round_robin` in A1-5's order, one rule per client; both tenants | p95 ≤ 50 ms |
| A1-6, `exists` and `count`, 1 and 2 levels, both ends, from the record with 10,000 links, 1 client | Answers "too many"; p95 ≤ 50 ms |
| The same for a reader (A1-8), with most of the 10,000 links hidden | p95 ≤ 50 ms |
| A reader with 1,000 visible links, whose own links are mostly hidden and exceed the total limit, 1 client; with the limit at 5,000, 10,000 and 20,000 | Refused; no more links read than the limit; p95 ≤ 50 ms for at least one, and the largest that passes becomes A1-8's limit |
| A1-6 from a record with exactly 1,000 links, none matching, 1 client | Exact answer; p95 ≤ 50 ms |
| An ordinary save that changes assignee or state, with and without the trigger | Reported |
| Filling `assignee_state_count` at 800,000 records | Reported, with the time `records` is blocked |
| `round_robin` on one shared cursor, 8 clients | Reported |

**Why one client for the 10,000-link cells:** eight clients changing one ordinary record already take 62 ms, so eight would measure the queue for that record.

## Acceptance tests

| # | Proves | Story |
|---|---|---|
| A1-T1 | Unavailable, disabled and removed people, outside users and service accounts are never chosen from a team. With nobody left, the fallback applies. `fixed` assigns an unavailable person, but takes the fallback for a disabled or removed one | S81 |
| A1-T2 (with CI-6) | `least_open`: 50 tickets at once, ten equally busy people, nobody gets more than 15. `round_robin` keeps CI-6's limit of 1 | S81 |
| A1-T3 | After mixed creates, reassignments, state changes and deletes by many clients, the kept counts equal a fresh count, also when a repair runs during those writes, and no tenant's write changes another tenant's counts | S81 |
| A1-T4 | Changing `open_states` changes the next choice without a recount | S82 |
| A1-T5 | 10,000 links of which 3 match at the second level: "too many", never 0. One record reached by two paths counts once | S84 |
| A1-T6 | A reader with 3 visible and 10,000 hidden links gets the same answer as a reader of a record with only those 3; the same with the hidden links at the second level. Past A1-8's total limit, they get `action_criteria_failed` with no reason | S84 |
| A1-T7 | Past the cap, a rule set takes its default. Only an admin's `decisions` gives the reason; anyone else's is identical to that of a rule set where no rule matched. The same for a workflow action whose criteria fail: one `not_run` entry, also after a retry | S84 |
| A1-T8 | A step retried after it saved changes nothing; retried before that, it assigns once | S81 |

### API test scenarios

Every row also tests 401, and that another tenant's id is 404, unless the row says otherwise. Refusals write nothing.

| Operation | Scenarios |
|---|---|
| `GET`, `PUT /api/v1/principals/{id}/assignment-availability` | 200 for the person and for a tenant admin, `PUT` audited; repeating a `PUT` changes nothing and adds no audit entry; anyone who is neither gets the same 403 for every id: real, unknown or another tenant's; for a tenant admin, 404 for an unknown id, another tenant's id, or not a person; 422 bad body |
| `GET /api/v1/workflow-definitions/{key}/date-skips` | 200 for a tenant admin, paged, newest due date first, only records they can read; 400 `masked_field` if the due date's field is masked for them, with no page and no cursor; 400 bad cursor; 403 not an admin; 404 unknown workflow |
| Ontology publish (ADR-019) | 422 `open_states_required`; 422 `linked_not_allowed`; 422 `ontology_reference` for an open state the type doesn't have |

## Options considered

| Option | Verdict |
|---|---|
| Count open records live, with an index | Rejected: 66 to 84 ms, and slower as the backlog grows |
| One count per person, across all types | Rejected: owning 200 contracts would make someone look too busy for a ticket, and changing "open" needs a recount |
| Keep the count in the write pipeline's Go code | Rejected: an older server still running would miss writes |
| Lock per team for `least_open` | Rejected for now: exactly even (5 each in the test), but every assignment to the team queues. Reconsider if a tenant reports uneven bursts |
| Claim the `round_robin` position in its own transaction | Rejected: still 48 and 52 ms, and it adds a table |
| Stop counting links at the number compared with | Rejected: two levels deep it counts paths, not records, and it doesn't help when nothing matches |
| Past the cap, treat as "no match" | Rejected: the next rule could send the ticket to the wrong team |
| Past the cap, use the rule's `fallback` (Technical Architect, Technical Lead) | Rejected: we don't know that this rule applies. The rule set's default makes no such claim. The Product Manager agreed |
| "When it becomes true" triggers | Cut from the first release. Add when trial admins miss late activations or ask for "once on entry" |

## Invariant check (ADR-001)

| Inv. | Result |
|---|---|
| I1 | Holds. Both tables have forced RLS; A1-T3 tests it. |
| I3 | Holds. `nava_worker` reads two more columns of `principals`; Security confirmed it. |
| I4 | Holds. Records are still written only by the pipeline; the trigger writes a derived count, as the field-index triggers do. |
| I5 | Holds by A1-7 and A1-8, which Security reviewed. The remaining hint is `AR-TICK-1583-03`. |
| I7 | Holds. The idempotency key is checked first, and the count changes with the record or not at all. |
| I8 | Holds. `open_states` and availability are data. |
| I2, I6, I9 | Not engaged. |

## Competitive Gate (ADR-008)

**Result:** N/A. It corrects ADR-019 and moves no product axis.

## Residual risks

| Id | Risk | Rating | Owner | Revisit when |
|---|---|---|---|---|
| `AR-TICK-1583-01` | A burst of tickets still goes mostly to one person if they are clearly the least busy, for example just back from leave. | Low | Technical Lead | A tenant reports it |
| `AR-TICK-1583-02` | Saves that change the same person's counts wait for each other until commit. | Low | Postgres & Data Modeling Specialist | The second SP-2 run, or lock waits on `assignee_state_count` in production |
| `AR-TICK-1583-03` | Response time, or a refusal past A1-8's total limit, can hint that a record the reader may already read and act on has many hidden links. It never shows which records, and never reaches another tenant. | Low, accepted by Security | Security & Multi-Tenancy Reviewer | The limit changes, or the second SP-2 run misses its cell |
| `AR-TICK-1583-04` | One `round_robin` rule handles about 100 assignments a second; beyond that they queue. | Low | Technical Lead | A tenant needs more on one rule |

They go into `docs/security/accepted-risks.md` when this is accepted.
