---
type: adr-amendment
id: ADR-019-A1
title: "Amendment A1 to ADR-019 D2, D7, D8, D9, D11 and D12: who can be assigned, a kept count for least busy, and a list of skipped dates; rules for links are postponed"
status: ACCEPTED
date: 2026-12-17
issue: TICK-1583, TICK-1593
rfc: none (from the SP-2 result and the discussion on TICK-1583; see docs/adr/ADR-019/A1/README.md)
supersedes: none
amends: "[[ADR-019-tenant-ontology]] D2 (open states), D7 (where `linked` may be used, and its cap), D8 (who is eligible, ties), D9 (lock order), D12 (entries for steps that ran nothing), D11 (list of skipped records), CI-6; annex sections 2 and 4"
evidence: "SP-2, both runs (docs/adr/ADR-019/spikes/sp2/README.md, PR #1314): FAIL, accepted by the owner on 2026-12-16 (option B). Correctness tests: the Technical Architect's (docs/adr/ADR-019/A1/critique/technical-architect.md) and the count switch (docs/adr/ADR-019/A1/spikes/count-switch/README.md)."
---

# ADR-019 amendment A1: fair assignment (rules for links are postponed)

> **Status: ACCEPTED, 2026-12-17,** by the Solution Architect (TICK-1593), after the Technical Architect, Security and the Postgres & Data Modeling Specialist approved the text ([reviews](ADR-019/A1/critique/reviews-2026-12-17.md)).
>
> **The speed test failed, and the owner accepted that.** The second SP-2 run missed 10 of 34 cells. On 2026-12-16 the owner (vknavaladi) chose option B on TICK-1583: postpone links, build the rest. With that they accepted two known misses of the 50 ms limit for `least_open` under constant load: **about 65 ms p95 for a team of 10** (both tenants), and **54.3 ms for a team of 50** at the large tenant.
>
> **Two parts.** The **assignment part** (A1-1 to A1-5, A1-10, A1-11) is in force. The **links part** (A1-6 to A1-9) is **postponed with S83 and S84**: nothing in it may be built, and its total limit is not decided.
>
> **Amended by [[ADR-019-A2-unfinished-links-and-load]]** (ACCEPTED 2026-12-25, TICK-1592): the lists `finished_states` and `paused_states` replace `open_states` (A1-2, A1-T4), and `least_open` adds up the states on neither list (A1-3). `open_states_required` becomes `finished_states_required`. Its part on links is set aside.
>
> **Amended by [ADR-032](ADR-032-approvals-on-tickets.md)** (PROPOSED, 2027-01-01; not built yet). A1-1: the "available" switch also decides who can be asked for an approval. Whichever of S81 and the approvals story is built first creates `assignment_availability`.
>
> **Invariants source.** The project description defines no invariants, so that check is **incomplete**; this doesn't block acceptance. Checked against ADR-001 I1–I9 instead.

> **Amended by [[ADR-019-A3-actions-on-the-record-type]]** (ACCEPTED 2026-12-17, TICK-1595): `open_states` (A1-2) is a part of the record type's own document, beside the rules that use it, and "publish" in A1-2 and A1-3 is the `PUT` of that document. So one publish switches on and fills at most one type. The rules, limits and errors here don't change, except that an unknown open state is 422 `invalid_actions`, rule `unknown_state`. Below, read "the ontology" as "the record type's document".

**What changes:** this corrects a design that isn't built yet. When rules pick someone from a team, people who are away are left out. "Least busy" compares only work of the same kind, such as tickets with tickets. The running count behind it starts for a kind of record only when an administrator publishes a "least busy" rule for it. Administrators can also list the contracts whose automatic renewal did not start on its day. Rules that look at connected records (a site and its devices, for example) are postponed.
**Why:** a speed test on 800,000 records showed that finding the least busy person is too slow for large customers. Reviewing it also showed that 50 tickets arriving together would all go to one person.
**What you'll see when it's done:** switch someone to "not available" and new tickets go to their teammates. Create 50 tickets at once for a team of ten equally busy people, and nobody gets more than 15. Ask which contracts were skipped on their due day, and get a list.

**Codes used below:**
- **A1-n** = this amendment's rules. **ADR-019** = the design this corrects: one description of a customer's business, shared by workflows, assignment and AI. **D2** = its record types, **D7** = its condition language, **D8** = its rule sets, **D9** = its workflow steps, **D11** = starting on a date, **D12** = its record of why something happened, kept as `action_run` entries in the audit log. **CI-6** = its test that 50 simultaneous `round_robin` assignments leave no two people more than one ticket apart. **SP-2** = the speed test. **S77 to S84** = the stories that build ADR-019: S81 and S82 assignment, S83 and S84 links. **A2** = the second amendment, [ADR-019-A2](https://github.com/Navaladi2019/TicketingSystem/pull/1324). **P19-nn** = their tasks. A story's **kit** = the script that shows on a fresh system that the story works. A **cell** = one measured case. **AR-…** = an accepted risk.
- **Ontology** = that description; tenant admins edit a draft and **publish** it. **Link** = a relationship between two records. Conditions can look one or two **levels** away: the linked records, or the records linked to those. **Date sweep** = the hourly job that starts workflows on a date; it notes each record it handled in `date_trigger_fired`, with the date (`due_value`) and the outcome: `started`, `skipped` (the condition was false) or `refused` (it would have been a loop).
- **Tenant** = one customer. **Principal** = a person or other account. **Rule set** = the ordered table "when this, take that action"; its **default** applies when no rule matches, and a rule's **fallback** when nobody can be assigned.
- **`round_robin`** = each person in turn, from a stored position, the **cursor**. **`least_open`** = the person with the fewest open records of the type being assigned. **`fixed`** = a named person or team.
- **`ApplyStep`** = the one database transaction that runs a workflow step; a **`rules`** step uses a rule set, a **`condition`** step branches, and **`on_rejected`** is where a workflow goes when an action is refused, **`on_no_match`** where it goes when no rule gave it anything to do. **`linked`** = a condition on linked records: `exists` (is there one?) or `count` (how many?). **Criteria** = the conditions an action needs. **`when`** = the condition on a workflow's trigger. **`decisions`** = the API that shows why something happened.
- **Advisory lock** = a PostgreSQL lock on a number we choose, not on a row. Many can hold it **shared** at once; **exclusive** waits for all of them and keeps others out.
- **Write pipeline** = the one code path that saves a record. **RLS** = row-level security: PostgreSQL itself hides other tenants' rows. It is **forced** when it also binds the table's owner, `nava_migrator`, the role that runs migrations. **`nava_app`**, **`nava_worker`** = the API's and the workers' database roles.
- **I1** tenants apart, **I3** least privilege, **I4** one write pipeline, **I5** one access check, **I7** nothing happens twice, **I8** configuration, not code (ADR-001).

## What SP-2 found, first run

| Part of ADR-019 | p95 at 800,000 records (limit 50 ms unless stated) | Consequence |
|---|---|---|
| Link tables and indexes; `linked` on ordinary records | 22 to 33 ms | No change |
| Date sweep, 10,000 due records | 68 and 82 s (limit 50 minutes) | No change |
| `round_robin`, one shared cursor | 109 and 149 ms; 24 ms with a rule per client | A1-5 states the limit |
| `least_open`, large tenant | 66 to 84 ms; 28 to 47 ms with a first version of a kept count | A1-3 |
| `linked` from a record with 10,000 links | 81 to 699 ms | A1-6, A1-7 (postponed) |

## Decision, assignment part (S81, S82)

| # | Rule |
|---|---|
| **A1-1 · who can be assigned** | `round_robin` and `least_open` choose only among members of the rule's team who are people (`principals.kind = 'user'`), enabled, not removed, and **available**. Availability is a switch per person, on by default, set by that person or a tenant admin. With nobody left, the rule's `fallback` applies (D8). `fixed` ignores only the switch, because the administrator named that person; if the person is disabled or removed, the rule's `fallback` applies. Switching someone off moves none of their existing records. |
| **A1-2 · what "open" means** | The record type's document ([A3-13](ADR-019-A3-actions-on-the-record-type.md#decision)) lists `open_states`, a subset of the type's states. `least_open` counts a person's records **of the type being assigned** in those states. Publish refuses a `least_open` rule on a type without `open_states`: 422 `open_states_required`. |
| **A1-3 · kept count, only where it is used** | New table `assignee_state_count`: how many records each person has, per type and state. `least_open` adds up the open states, so changing `open_states` needs no recount. A trigger on `records` keeps it in the record's own transaction; no Go code writes it. **It counts only the record types switched on in `assignee_count_types`.** Publishing a `least_open` rule for a type switches it on and fills its counts, in the publish transaction. Types that are already switched on aren't filled again. It is never switched off automatically. If `least_open` meets a type that isn't switched on, the step fails with an error that isn't retried, and the workflow run fails; it never reads the missing counts as zero. Publish prevents this, so it would be a bug of ours. |
| **A1-4 · ties** | Equal counts are ordered by `md5(principal_id \|\| record_id)`, not by person id. Tickets arriving together can't see each other's choice, so some unevenness in a burst is accepted: at most 15 of 50 tickets for one of ten equally busy people (A1-T2). There is no lock per team. |
| **A1-5 · order of locks (replaces D9's)** | Look up the idempotency key; lock the step's record; evaluate the rules; lock the matched rule's cursor; choose; write. The trigger's locks come with the record's write: first A1-3's shared lock on the type, then the count rows. The rest of the save follows: the idempotency key, the audit entry and any workflow start. One `round_robin` rule handles about 100 assignments a second, measured on a laptop without network time; expect less in production. Where linked records are locked is decided with the links part. |
| **A1-10 · skipped dates** | Tenant admins can list the records for which a date trigger did not start, with the due date and the outcome (`skipped` or `refused`). As D11 says, the condition is checked once, when the date comes; if it is false then, that date never starts the workflow. The contract template does **not** include a second workflow on `record.updated`: it would start on every edit while its condition is true. |
| **A1-11 · what is recorded when nothing ran** | A rule set's default may be "do nothing"; the workflow then takes `on_no_match`. That case, and every workflow action whose criteria fail, writes an `action_run` entry with outcome `not_run`, in the transaction that stores the step's idempotency key, so once per step even if it is retried. Non-admins see `not_run` without a reason, whatever the cause. A person's or AI's refused action (422) stores nothing, so no reason either. *([ADR-019-E3](ADR-019-E3-refused-action-and-rules-reads.md): also for invalid inputs and a refused change; no entry for readers from whom any field is hidden; none is written if the step has no `on_rejected`.)* |

**Until S84, publish refuses `linked` everywhere,** and every link type: 422 `not_available`, as for any part of ADR-019 that isn't built.

```mermaid
flowchart TD
  R["Rules step: lock the record"] --> Q{"Rule's condition"}
  Q -->|"no match"| N["next rule, or the rule set's default after the last"]
  Q -->|"match"| E{"Anyone available in the team?"}
  E -->|"no"| F["rule's fallback"]
  E -->|"yes"| C["least_open: lowest count, ties by hash<br/>round_robin: next in turn"]
```

## Links part: postponed with S83 and S84

**Nothing here may be built yet.** It is kept so the work isn't repeated. It restarts when a customer needs a rule that a field on the record can't handle. Before S83 starts, the owner must accept a total limit for A1-8, and the links part of A2, which changes A1-6 and A1-8, must pass its own speed test.

| # | Rule, as it stands |
|---|---|
| **A1-6 · cap on links** | `linked` reads at most 1,000 links at each level. **Only links of the type the condition names count,** here and in A1-8; SP-2 measured it that way. If either level has more, the answer is "too many", also when a match was already found; otherwise it would depend on which links PostgreSQL reads first. Under the cap, `count` counts distinct records. |
| **A1-7 · past the cap** | **`rules` step:** stop evaluating, take the rule set's default. **An action's criteria:** they fail, so a workflow takes `on_rejected`, and a person or an AI gets the ordinary 422 `action_criteria_failed`. The reason `too_many_links` is stored in the `not_run` entry (A1-11), or in the default's own entry if the default ran an action, and shown in `decisions` to tenant admins only. For anyone else, a capped rule set looks exactly like one where no rule matched, and `decisions` never gives them the counts or who was unavailable. |
| **A1-8 · hidden links** | For a person or an AI, links they can't read are left out at each level **before** the cap applies. One condition also reads at most a fixed **total** number of links, hidden ones included. **That number is not decided.** Past it, they get the same 422 `action_criteria_failed`, with no reason given, even if a match was already found. Below it, hidden links never cause a refusal. Past it a refusal can hint at them, as response time can: see `AR-TICK-1583-03`. For a workflow, the cap applies to all links. |
| **A1-9 · where `linked` may be used** | Only in rule conditions and action criteria. Publish refuses it in a trigger's `when` and in a `condition` step (422 `linked_not_allowed`): neither has a defined way out past the cap, and a trigger's `when` would add its cost to every save. |

**Know this before using it:** links hidden from a person are left out, so "no open ticket" **passes** when the only open ticket is one they can't see. A2 adds a warning at publish (A2-8).

**Measured in the second SP-2 run,** one client, large tenant, limit 50 ms:

| Links read in total by a person or an AI | p95 of reading exactly that many | Result |
|---|---|---|
| 5,000 | 39.7 ms (51.6 in one of three repeats) | PASS |
| 10,000 | 59.9 ms | **FAIL** |
| 20,000 | 114.0 ms | **FAIL** |

**Not measured:** a record with 10,000 mostly hidden links, with a total limit of 5,000. With a limit of 20,000, five of eight such cells failed (52.0 to 65.1 ms). Such a reader would be refused at 5,000, so A1-T6 must then be rewritten: it promises them an answer.

## Tables

| Table | Definition | Rights |
|---|---|---|
| `assignment_availability` | `(tenant_id, principal_id, principal_kind, available, updated_at)`, key on the first two; foreign key with the kind to `principals`, as `principal_preferences` has. No row means available. Audited, with new subject type `assignment_availability`. Not a column of `principal_preferences`: that table is exempt from audit because only its owner writes it. | `nava_app`: select, insert, update of `available` and `updated_at` only. `nava_worker`: select |
| `assignee_count_types` | `(tenant_id, entity_definition_id)`, key on both, and a foreign key on both to `entity_definitions`: the types whose counts are kept. Audit-exempt: the audited publish decides what is in it. | `nava_app`: select, insert. `nava_worker`: select |
| `assignee_state_count` | `(tenant_id, principal_id, entity_definition_id, state, n)`, key on the first four. Audit-exempt: derived from `records`. | `nava_app`, `nava_worker`: select, insert, update of `n` only |

**Functions:** `EXECUTE` on `assignee_count_fill` for `nava_app` only, and on any helper the trigger calls for `nava_app` and `nava_worker`. `00001_global_revokes.sql` takes it away from everyone else.

All three have forced RLS, one policy per command, `tenant_id` first. `nava_worker` also gains select on `principals.kind` and `principals.enabled`, which A1-1 needs, and no other column. The comment in `db/grants.yaml` that says it never reads `enabled` changes in the same PR.

**The trigger.** `AFTER INSERT`, `UPDATE` and `DELETE` on `records`, per statement, `SECURITY INVOKER`.
1. It adds up the changes per key. If no assignee, state or type changed, it stops: no lock, no read. Otherwise it raises an error unless the transaction runs at `READ COMMITTED`.
2. For each type left, in id order, it takes a **shared** advisory lock on tenant and type, held to the end of the transaction.
3. **In a new statement,** it reads `assignee_count_types`. If none of the types is switched on, it stops before any statement that writes, because PostgreSQL checks write rights even when no row is written. Otherwise it applies the changes of the types that are switched on, in key order, so two opposite reassignments don't deadlock.

This holds because each transaction writes one record; today an action edits only its own record. If that ever changes, the Solution Architect reviews the order first. `n` has no `>= 0` check: a wrong count must not stop a ticket being saved. A1-T3 guards the trigger.

**First fill and repair: one database function,** `assignee_count_fill(entity_definition_ids)`, `SECURITY INVOKER`, called as `nava_app` with the tenant set. It raises an error if `app.tenant_id` isn't set, or unless it runs at `READ COMMITTED`. It tries to take the **exclusive** lock on tenant and type for every type in the list, in id order, with `pg_try_advisory_xact_lock`. If one isn't free it fails at once (SQLSTATE 55P03). With all of them, it switches the types on and corrects every count row that differs from a fresh count.
- **Why the lock:** it's free only when no save that changed a count is still open, and the saves after it see the switch. Without it, saves made during the fill are lost: 23 to 26 wrong counts in three runs, 0 with it ([test](ADR-019/A1/spikes/count-switch/README.md)).
- **Why both check the level:** above `READ COMMITTED` the fill counts from an old snapshot (2 wrong counts in the [Postgres review](ADR-019/A1/critique/reviews-2026-12-17.md)). ADR-006-E1's check doesn't cover this: the fill never writes `records`, and that check skips deletes and updates of only the state or assignee.
- **Publish polls; it never waits in the queue.** It calls the function inside a savepoint. On 55P03 it rolls back to the savepoint, which releases the locks it did get, and tries again after 50 ms. So while publish is still trying, a save waits at most for one such try, however many types publish needs.
- **Two limits, each for the whole publish, not per type:** 5 seconds of polling, and 5 seconds for the fill itself, by `statement_timeout`. Past either, publish fails with 503 `publish_busy` and changes nothing: no version, no switch, no counts.
- **Locks held before the fill:** publish must not hold a `FOR UPDATE` lock on a row that a save refers to, such as `entity_definitions` or `workflow_definitions`. `FOR NO KEY UPDATE` and `FOR SHARE` are safe. A save's audit entry needs a key-share lock on its type's row, so otherwise the save waits for publish while publish waits for the save. The fill is the last work before the commit.
- **Who waits:** during the fill, saves in that tenant, of those types, that change an assignee or a state. No other tenant or type waits for the lock. **But waiting saves hold shared connections, so during a fill other tenants can wait too:** Security measured over 2 seconds when 30 saves waited for 4 seconds, with our 20 connections. The limit on the fill bounds this (`AR-TICK-1583-06`). In SP-2 recounting one whole tenant took 0.25 to 0.67 s at 400,000 records; this function wasn't timed. P19-18 times it once and records the result.
- **A type under constant saves may never be free.** In a test with 8 connections saving without a pause, publish got its locks only when they stopped. The administrator then gets 503 and tries again at a quieter time.
- **Who calls it:** publish (S82), the S81 kit, and an operator script that compares one tenant's counts with its records and repairs them (P19-18), with the same polling and limits. Nothing runs it on a schedule: an operator runs it when a tenant reports odd choices, or after records were changed outside the write pipeline. Nothing else notices a wrong count.

**Rollout.** One migration transaction, with `lock_timeout` at 5 seconds, creates the tables, their grants, the function and the trigger. **It fills nothing,** because no type is switched on yet. So it never lifts `FORCE` on `records` and never blocks reads; creating the trigger stops writes only for that moment.
- The grants, also those on functions, must be in the migration itself. Otherwise every save that changes an assignee or a state fails until the migrate run applies `db/grants.yaml`. Both must list exactly the same rights and columns, or the migrator fails on a fresh database. This is the first `GRANT` in a migration, so P19-18 also corrects `docs/data/roles-and-grants.md` and the header of `db/grants.yaml`, which rule it out.
- Older servers' writes are counted too, because the trigger runs in the database.
- Every role that writes `records` needs rights and policies on both count tables. Today those are `nava_app` and `nava_worker`. A later purge or erasure job needs them too, or its deletes fail. **One exception:** the job that deletes a whole tenant, `nava_offboard` ([ADR-022](ADR-022-tenant-offboarding.md) D9, D14, accepted after this text), may not insert or update rows in these tables. It deletes the tenant's `assignee_count_types` rows before its `records`, so no type is switched on and step 3 writes nothing. It then needs only the select and delete that ADR-022 already gives it, and `EXECUTE` on any helper the trigger calls. Whichever of P19-18 and ADR-022's delete job is built second adds that order, and a test of it, and the entries for these three tables in `db/tenant-tables.yaml`.

**Index for A1-10:** `date_trigger_fired (tenant_id, definition_id, due_value DESC, record_id) WHERE outcome <> 'started'`.

## Second SP-2 run: FAIL, 10 of 34 cells, accepted by the owner

p95 is the time that 95% of calls stay under; the limit is 50 ms. "Large" is the test's tenant with 400,000 records, "small" the one with 44,444. [Full report](https://github.com/Navaladi2019/TicketingSystem/pull/1314).

| Cell | p95 | Result |
|---|---|---|
| `least_open`, team of 10, 8 clients | 64.6 ms large, 65.9 ms small | **FAIL**, both. Accepted |
| `least_open`, team of 50, 8 clients | 54.3 ms large, 48.4 ms small | **FAIL** large (accepted), PASS small |
| `least_open`, team of 200, 8 clients | 35.5 ms large, 47.2 ms small | PASS |
| `round_robin`, one rule per client | 36.7 ms large, 23.9 ms small | PASS |
| Links, a workflow: "too many" at 10,000; exact at 1,000 | 10.7 to 13.9 ms; 16.2 to 21.9 ms | PASS, all 12 |
| Links, a person: 10,000 mostly hidden, total limit 20,000 | 47.6 to 65.1 ms | **FAIL**, 5 of 8. Postponed |
| Links, a person: reading exactly 5,000, 10,000, 20,000 | 39.7, 59.9, 114.0 ms | PASS, **FAIL**, **FAIL**. Postponed |
| Links, a person: refused past each of those limits | 15.5 to 19.7 ms | PASS, all 3 |

**Why small teams are slower:** they queue. All 8 clients want the least busy person, whose count row stays locked until the commit. Choosing itself takes 1.1 ms for a team of 10. This is inferred; lock waits weren't recorded.

**What the trigger costs an ordinary save** (reported, not scored). All figures in this section, also the two accepted misses, were measured before the lock and the lookup in `assignee_count_types` were added; their cost isn't included. Reassigning went from 18.2 to 46.7 ms large and 18.9 to 22.3 ms small; changing state from 21.1 to 25.5 ms and 15.5 to 31.8 ms. The repeats vary by up to 2.6 times, so this is a direction, not a figure. It is the reason for the switch in A1-3: a type without a `least_open` rule pays one shared lock and one key lookup instead. That cost **wasn't measured** either; it writes nothing and waits for nobody except a fill of that same type.

## Acceptance tests

The tests marked S84 wait with the links part.

| # | Proves | Story |
|---|---|---|
| A1-T1 | Unavailable, disabled and removed people, outside users and service accounts are never chosen from a team. With nobody left, the fallback applies. `fixed` assigns an unavailable person, but takes the fallback for a disabled or removed one | S81 |
| A1-T2 (with CI-6) | `least_open`: 50 tickets at once, ten equally busy people, nobody gets more than 15. `round_robin` keeps CI-6's limit of 1 | S81 |
| A1-T3 | After mixed creates, reassignments, state changes and deletes by many clients, the kept counts equal a fresh count, **also when the type is switched on, and when a repair runs, during those writes**. In a fixed order with two sessions, a save is open while the type is switched on: the fill is refused until the save ends, and then the count is right. **Without the lock this must leave a wrong count.** In the other order, a save starts while the fill is open: it waits, and the count is right. **With the lock and the count in one statement, this must leave a wrong count.** The fill, and a save or delete that changes a count, are refused at `REPEATABLE READ`. A type that isn't switched on gets no rows. No tenant's write or fill changes another tenant's counts. Creates and updates run as both roles, fills as `nava_app`, deletes as the test's superuser. | S81 |
| A1-T4 | Changing `open_states` changes the next choice without a recount | S82 |
| A1-T5 | 10,000 links of which 3 match at the second level: "too many", never 0. One record reached by two paths counts once | S84 |
| A1-T6 | A reader with 3 visible and 10,000 hidden links gets the same answer as a reader of a record with only those 3; the same with the hidden links at the second level. Past A1-8's total limit, they get `action_criteria_failed` with no reason | S84 |
| A1-T7a | A workflow action whose criteria fail, and a rule set whose default does nothing, each leave one `not_run` entry, also after a retry. A non-admin sees no reason | S81 |
| A1-T7b | Past the cap, a rule set takes its default. Only an admin's `decisions` gives the reason; anyone else's is identical to that of a rule set where no rule matched. The same for a workflow action whose criteria fail | S84 |
| A1-T8 | A step retried after it saved changes nothing; retried before that, it assigns once | S81 |
| A1-T9 | `least_open` on a type that isn't switched on fails the step and assigns nobody. Publishing a `least_open` rule switches the type on, and its first choice uses right counts. A publish past either limit changes nothing: no version, no switch, no counts. With two types, while a save of the second is open, a save of the first doesn't wait. With a save open and more saves than the pool has connections, another tenant's read isn't held up while publish polls. A publish during an open save of that type ends without a deadlock. A type that is already on isn't filled again | S81 (step), S82 (publish) |

### API test scenarios

Every row also tests 401, and that another tenant's id is 404, unless the row says otherwise. Refusals write nothing.

| Operation | Scenarios |
|---|---|
| `GET`, `PUT /api/v1/principals/{id}/assignment-availability` | 200 for the person and for a tenant admin, `PUT` audited; repeating a `PUT` changes nothing and adds no audit entry; anyone who is neither gets the same 403 for every id: real, unknown or another tenant's; for a tenant admin, 404 for an unknown id, another tenant's id, or not a person; 422 bad body |
| `GET /api/v1/workflow-definitions/{key}/date-skips` | 200 for a tenant admin, paged, newest due date first, only records they can read; 400 `masked_field` if the due date's field is masked (hidden by an access rule) for them, with no page and no cursor; 400 bad cursor; 403 not an admin; 404 unknown workflow |
| Publish of a record type's document ([A3](ADR-019-A3-actions-on-the-record-type.md#api-test-scenarios)) | 422 `invalid_actions`, rule `open_states_required`; rule `not_available` for `linked` or a link type, anywhere; 503 `publish_busy`, then 200 with the same key; rule `unknown_state` for an open state the type doesn't have |

## Options considered

| Option | Verdict |
|---|---|
| Count open records live, with an index | Rejected: 66 to 84 ms, and slower as the backlog grows |
| One count per person, across all types | Rejected: owning 200 contracts would make someone look too busy for a ticket, and changing "open" needs a recount |
| Keep the count in the write pipeline's Go code | Rejected: an older server still running would miss writes |
| Count every record type, filled in the migration (this text until 2026-12-17) | Rejected: every save of every tenant pays for it, also where nobody uses `least_open`, and the first fill blocks all use of `records` (0.95 to 1.73 s at 800,000 records) |
| Switch a type on without a lock, or lock the `records` table | Rejected: the first loses saves made during the fill; the second lets one tenant's publish stop every tenant's saves |
| Let publish wait in the queue for the lock (this text's first version) | Rejected: every later save queues behind it. One open save made another wait 5 seconds, and the waiting saves used up the shared connections |
| Switch a type off again when its last `least_open` rule goes | Not now: the saving is small. Switching it on again would already be safe, because the fill replaces every count |
| Lock per team for `least_open` | Rejected for now: exactly even (5 each in the test), but every assignment to the team queues. Reconsider if a tenant reports uneven bursts |
| Claim the `round_robin` position in its own transaction | Rejected: still 48 and 52 ms, and it adds a table |
| **Links part:** native graph queries (SQL/PGQ) | Rejected: PostgreSQL [reverted them](https://git.postgresql.org/gitweb/?p=postgresql.git;a=commit;h=b1f106c80cbeb18d3a0219994d98a51a6eca8ede) before 19.0, and we run 16. They become ordinary joins, so the same links would still be read |
| **Schedules:** `pg_durable` | Rejected: its README calls it a preview, and its background worker must be a superuser that bypasses row security (breaks I3) |
| **Links part:** stop counting links at the number compared with | Rejected: two levels deep it counts paths, not records, and it doesn't help when nothing matches |
| **Links part:** past the cap, treat as "no match" | Rejected: the next rule could send the ticket to the wrong team |
| **Links part:** past the cap, use the rule's `fallback` (Technical Architect, Technical Lead) | Rejected: we don't know that this rule applies. The rule set's default makes no such claim. The Product Manager agreed |
| "When it becomes true" triggers | Cut from the first release. Add when trial admins miss late activations or ask for "once on entry" |

## Invariant check (ADR-001)

| Inv. | Result |
|---|---|
| I1 | Holds. All three tables have forced RLS, and the fill runs as `nava_app` inside one tenant; A1-T3 tests it. |
| I3 | Holds. `nava_worker` reads two more columns of `principals`; Security confirmed it. |
| I4 | Holds. Records are still written only by the pipeline; the trigger writes a derived count, as the field-index triggers do. |
| I5 | Holds for the assignment part. For the links part, Security reviewed A1-7 and A1-8; the remaining hint is `AR-TICK-1583-03`. |
| I7 | Holds. The idempotency key is checked first, and the count changes with the record or not at all. |
| I8 | Holds. `open_states` and availability are data. |
| I2, I6, I9 | Not engaged. |

## Competitive Gate (ADR-008)

**Result:** N/A. It corrects ADR-019 and moves no product axis.

## Residual risks

| Id | Risk | Rating | Owner | Revisit when |
|---|---|---|---|---|
| `AR-TICK-1583-01` | A burst of tickets still goes mostly to one person if they are clearly the least busy, for example just back from leave. | Low | Technical Lead | A tenant reports it |
| `AR-TICK-1583-02` | Saves that change the same person's counts wait for each other until commit. | Low | Postgres & Data Modeling Specialist | Lock waits on `assignee_state_count` in production |
| `AR-TICK-1583-03` | **Only with the links part.** Response time, or a refusal past A1-8's total limit, can hint that a record the reader may already read and act on has many hidden links. It never shows which records, and never reaches another tenant. | Low, accepted by Security | Security & Multi-Tenancy Reviewer | Links restart, and the owner sets the limit |
| `AR-TICK-1583-04` | One `round_robin` rule handles about 100 assignments a second; beyond that they queue. | Low | Technical Lead | A tenant needs more on one rule |
| `AR-TICK-1583-05` | `least_open` misses 50 ms under constant load: about 65 ms p95 for a team of 10, 54.3 ms for a team of 50 at the large tenant. Measured before the lock and the lookup of A1-3 were added; their cost isn't included. | Low. The owner accepted the miss, 2026-12-16 | Postgres & Data Modeling Specialist | p95 of `ApplyStep` over 100 ms in production, or a tenant reports slow assignment |
| `AR-TICK-1583-06` | While publish fills the counts for a type's first `least_open` rule, that tenant's saves that change an assignee or a state of that type wait. They hold connections all tenants share, so **other tenants can wait too**. Limited to 5 seconds for each publish. The fill wasn't timed. Same cause as `AR-S10-01`. | Low, accepted by Security | Postgres & Data Modeling Specialist | P19-18 times a fill at over 1 second, or publishes fail with `publish_busy` |

They are in `docs/security/accepted-risks.md`, except `AR-TICK-1583-03`, which waits for the links part.
