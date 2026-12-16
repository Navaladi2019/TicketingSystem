---
type: rfc
id: RFC-045
title: "Conditions that read only open linked records, what a sleeping ticket counts as, and what a person's load is"
status: DRAFT, revision 2 (after critique round 1)
date: 2026-12-16
issue: TICK-1592
becomes: ADR-019-A2 (based on the branch of PR #1315, ADR-019-A1, which is still PROPOSED)
---

# RFC-045: open links, sleeping tickets and load

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001 I1 to I9 instead.
>
> **Number.** RFC-044 is the highest I found in the repo, so I assumed 045.

**What changes:** a condition such as "this organization has no open tickets" goes straight to the open tickets and skips the closed ones. Administrators list which states mean "finished" and which mean "on hold". Work goes to the person with the fewest tickets they can act on now.
**Why:** today's design reads the closed tickets too and gives up after 1,000. An organization with a million closed tickets could never be closed, even with nothing open.
**What you'll see when it's done:** with 1,000,000 closed tickets and none open, "Close account" works. Reopen one ticket and it's refused. Put a ticket on hold and its owner looks less busy, but the account still can't be closed.

**Codes used below:**
- **ADR-019** = one shared description (the **ontology**) of a customer's business. **Dn** = its parts: D3 links, D6 what a condition may reveal, D7 the condition language, D11 starting on a date, D14 shipping in two releases. **ADR-019-A1** = its first amendment; **A1-n** = its rules. **A2-n** = the rules proposed here. **T-n** = tests.
- **Link** = a connection between two records, from a **source** to a **target**: its two **ends**. **`linked`** = a condition on linked records. **`least_open`** = give work to the person with the fewest open records. **Rule set** = a table of "when this, take that action"; its **default** and a rule's **`fallback`** are what happens when nothing, or nobody, fits.
- **Copy** = the new column this RFC adds to a link: which finished state the record at that end is in, or empty. **Candidate** = a link that a condition can't rule out from its copy. **Publish** = make a new version of the ontology live.
- **SP-2** = the speed test (PR #1314). **p95** = 95% of calls are faster than this. **S81 to S84** = the stories that build this. **I1 to I9** = the invariants in ADR-001. **AR-…** = an accepted risk. **Outbox** = the table that queues follow-up work in the same transaction as a change. **`FOR …` locks** = how strongly PostgreSQL holds a row; `SKIP LOCKED` passes over a held row instead of waiting.

## Summary

1. **Each link carries a mark for a finished record at either end.** An index leads straight to the links without one. Only those count towards the limits.
2. **A copy is exact or empty, never out of date. Empty means "read the record".** A missing copy can make a check slower or refuse it, but never wrongly allow it.
3. **A state change touches links only when the record finishes or is reopened.** A record with 10,000 links then updates about 100 per end, plus one per single-link type.
4. **Taking a state off the list touches no link. Adding one starts a background fill,** and conditions stay safe while it runs.
5. **Two lists:** `finished_states`, and an optional `paused_states` for sleeping tickets.
6. **Load in the first version stays a count.** Maximum, several types and shifts can come later without changing S81's tables. A weight needs one extra table.

**Nothing here is correct only if a speed number holds.** What isn't measured is time; the [test](#the-speed-test-to-run-before-s83) is described below and has not been run.

**What changed since revision 1** is listed per review item in [Response, round 1](#response-round-1).

**If the owner picks option B on TICK-1583** (postpone links, S83 and S84), part 1 is shelved as it is. Parts 2 and 3 don't depend on it and go ahead for S81.

---

## Part 1: read only the open links

### Decisions

| # | Rule | What it prevents |
|---|---|---|
| **A2-1 · the copy** | `record_links` gains `source_code` and `target_code` (whole numbers, may be empty). A copy is filled **only while the record at that end is finished**, and holds the number of its record type and state. Two indexes, one per direction, put the far end's copy right after the link type. The same indexes serve the second level. | Reading a million closed tickets to find no open one |
| **A2-2 · exact or empty** | A filled copy always equals the record's type and state at commit. Empty means unknown: the condition reads that record. Unfinished records, servers that don't know the columns, old links and crowded records all leave it empty. | A wrong "nothing open" |
| **A2-3 · how many copies** | Where a record can have **only one** link of a type, its copy isn't counted towards any limit. All other links share **100 per record and end**; a few more are possible when links are added at the same moment. When a record finishes, its empty copies are filled too, within the same limit. | The owner's bug coming back for tickets with many other links, and a busy record paying for thousands of updates |
| **A2-4 · triggers keep it right** | One trigger on adding a link, one on changing a record's state, in the same transaction, at `READ COMMITTED` (PostgreSQL's default, which this relies on). No Go code writes a copy, and a test in `internal/records/arch_test.go` enforces that. A save that keeps the state does no extra work. | An older server, or a bug in our code, leaving a wrong copy |
| **A2-5 · what is read** | Go works out which **type and state** pairs can't match the condition, using the same ontology version as the condition. Links whose copy is one of those are skipped. Every other link is a candidate: empty copies, pairs that can match, and numbers newer than that version knows. Each candidate's **record is then read and the whole condition checked on it**, in the same statement. | Trusting the copy for a "yes", or for another field; one state name that means "finished" for only one type |
| **A2-6 · what the limits count** | A1-6's 1,000 per level and A1-8's total count **candidates**, not all links. The rest of A1-6 to A1-9 stays: past a limit the answer is "too many", even if a match was found. | "No open ticket" refused because of closed ones |
| **A2-7 · never shown** | No API, history entry, audit entry, export, webhook, log, metric label, error or row in `record_links_removed` contains a copy. If the reader may not see the state field of a record type that can be at that end, copies aren't used for them: every link is read, as in A1. **A state the reader can't see counts as unfinished.** | A copy revealing a hidden record or a masked state |
| **A2-11 · no silent miss** | The code that updates copies **raises an error** if row security is active on `record_links` and either the role isn't `nava_app` or `nava_worker`, or `app.tenant_id` isn't the record's tenant. | Row security hiding the links, so that 0 rows change and nobody notices |

```mermaid
flowchart LR
  C["Condition: no unfinished ticket"] --> I["Index: organization, link type, copy"]
  I -->|"ticket closed, ticket resolved"| S["skipped, not read"]
  I -->|"empty, or any other number"| R["candidate: read the record, check the condition"]
  R -->|"over 1,000 candidates"| T["too many: refused, or the rule set's default"]
  R -->|"up to 1,000"| A["exact answer"]
```

### Why a number and not the state's name

A name is ambiguous. `closed` can mean finished for a ticket, but "closed for the season" for a site. So each pair of record type and state gets its own number, in a small table:

`finished_states (tenant_id, entity_definition_id, state, code, listed)`, primary key on the first three, unique `(tenant_id, code)`, foreign key to the record type.

| tenant | type | state | code | listed |
|---|---|---|---|---|
| Acme | ticket | closed | 1 | yes |
| Acme | ticket | resolved | 2 | yes |
| Acme | site | closed | 3 | no |

- **Publishing the ontology writes it**, while it holds the lock on the draft, so two publishes can't give out the same number. A number is never changed, reused or deleted. Taking a state off the list sets `listed` to no. A record's type never changes, so a number stays true for as long as the record is in that state.
- **`listed` decides only whether a trigger fills a copy.** It never decides what a condition skips; the condition's own ontology version does that (A2-5).
- **The index lookups don't grow with the list.** Usually there are two per record looked from: empty copies, and numbers newer than this version knows. There's one more for each number that can match, for example a state taken off the list.

### What each case costs

| Case | Links read, A1 | Links read, this RFC | Answer |
|---|---|---|---|
| 1,000,000 closed, none open | 1,001, then "too many" | 0 | **Allowed** (was refused) |
| The same, and each ticket has 150 other links | 1,001, then "too many" | 0 | **Allowed** |
| 1,000,000 closed, one open | 1,001, then "too many" | 1 | Refused, correctly |
| 990,000 closed, 10,000 open | 1,001, then "too many" | 1,001, then "too many" | Refused, correctly |
| "No ticket over 1 lakh", any state | 1,001, then "too many" | the same | Refused. The copy can't help |
| "No **open** ticket with priority 1", 300 open | 1,001, then "too many" | 300 | Exact |
| "None **awaiting approval**", 1,001 unfinished but none awaiting | 1,001, then "too many" | the same | Refused. Accepted by the CTO for the first version |

In the check with 20,000 closed, none open and row security on, the condition read **8 index pages** and no record.

**Other fields.** The copy helps only when the condition **also** limits the state ("open **and** priority 1"). It doesn't help with "open **or** priority 1", or with amount alone. Those read every link and keep A1's limits.

### What a state change costs

Changing a copy rewrites the link row and adds an entry to 6 to 8 indexes.

| Change | Link rows updated | Time |
|---|---|---|
| Ticket with 3 links moves between unfinished states | 0 | Not measured |
| Ticket with 3 links finishes, or is reopened | 3 | Not measured |
| Record with 10,000 links moves between unfinished states | **0** | Not measured |
| Record with 10,000 links finishes, or is reopened | **About 100 per end**, plus one for each link type it can have only one of | Not measured |
| Any save that keeps the state | 0 | No extra work |

In the check, finishing an organization with 20,001 links updated 100. The Postgres review counted 20,000 rewritten rows for 2,000 tickets through five states, against 50,000 for revision 1's design.

**What the limit of 100 still gives up.** Only link types where a record can have many links. A record with over 1,000 such links to finished records that each have over 100 such links is still refused, as in A1 (`AR-TICK-1592-02`).

### Locks, in order (replaces A1-5's order)

**For an action or a `rules` step:**

1. Look up the idempotency key.
2. Lock the step's own record `FOR NO KEY UPDATE`.
3. Evaluate the rules.
4. **Before any write, in id order:** lock the records to be linked `FOR KEY SHARE`, and those to be unlinked `FOR SHARE`.
5. Lock the matched rule's cursor, and choose.
6. **Write links first: removals, then additions. Then save the record, once.**
7. Triggers on that save: the link rows, locked in id order in one go, then A1-3's count rows.

**Adding a link.** The trigger takes the two records in id order. If a record isn't finished, it takes no lock and leaves the copy empty. If it is finished and the copy should be filled, it locks the record `FOR SHARE SKIP LOCKED`, reads the state again and fills the copy. If someone is changing that record, it doesn't wait: the copy stays empty.

**Two existing lines change (S83).** `internal/outbox/outbox.go:181` and `internal/records/cascade/cascade.go:99` lock the saved record again with `FOR UPDATE`. Both become `FOR NO KEY UPDATE`. The wait in `internal/workerguard/cause.go:128` uses `FOR SHARE`, which still conflicts with that, as it must.

| Two things at once | What happens |
|---|---|
| A finished ticket is reopened while a link to it is added | The reopening waits for the link, then empties its copy |
| A ticket finishes before a link added at the same moment is committed | Neither sees the other. The copy stays empty, which is safe |
| Both ends of one link finish | Each fills its own column. The second waits for the row, then keeps the first one's value |
| Two records joined by several links finish | Both take the links in id order, so neither blocks the other for ever |
| Two actions each link to the other's record | No deadlock now, because steps 2 and 4 don't conflict |
| Two actions each **unlink** from the other's record | Can still deadlock. PostgreSQL stops one, a workflow step retries, and a person gets a retryable error. Nothing is half-written |
| A ticket is reopened while its account is being closed | **Neither waits.** The condition is true when it's read, as A1-5 already accepts (`AR-TICK-1592-01`) |

**This relies on one record written per transaction,** like A1-3. If that changes, the Solution Architect reviews the order first.

### When an administrator changes the list

| Event | Links touched | What conditions answer |
|---|---|---|
| A state is **taken off** the list | None | Right at once, or "too many". Its copies stay, and are now candidates |
| A state is **added**, or a type gets its first list | A background job fills the empty copies | Until it ends: the right answer or "too many". **Never wrongly allowed** |
| A workflow's `action` step is pinned to an older version (D9) | None | It uses that version's list, for both skipping and checking |
| An old server adds a link during the upgrade | The trigger runs in the database | The copy is right or empty |

**The fill job**
- **Start:** the publish transaction writes an outbox row (I6) when a state becomes listed. It runs as a worker job, as the schema backfill (`internal/schemabackfill`) does, so it starts only after the publish is committed.
- **Work:** it finds that type's records in that state through the existing index `records_list_state`. For 200 records at a time it locks them in id order, `FOR SHARE SKIP LOCKED`. It then locks **all** their link rows in id order, fills them and commits.
- **End:** it goes over skipped records again, up to five passes. Running it twice changes nothing (I7). An operator can start it again for one tenant.
- **Rights:** it runs as `nava_worker` inside the tenant's transaction, under row security, through the same checked code as the trigger (A2-11). No `FORCE` is lifted and no table is locked.
- **Old `relates_to` links** are filled the same way when a tenant first publishes a list.

**If a trigger reads the list while a publish is changing it,** it doesn't wait. It sees the list as last committed. At worst it leaves a copy empty, which is safe and which the fill normally finds, or fills one for a state just taken off, which is still exact.

### Change to S83's tables (annex sections 1 and 4)

| Index on `record_links` | Change |
|---|---|
| `record_links_source_type` (unique), `…_relates_to_pair`, `…_single_source`, `…_single_target` | None |
| `record_links_target_type` | Becomes `record_links_from_target (tenant_id, target_record_id, link_type, source_code, source_record_id)` |
| `record_links_from_source (tenant_id, source_record_id, link_type, target_code, target_record_id)` | New |
| `record_links_own_source (tenant_id, source_record_id) WHERE source_code IS NOT NULL` | New: finds the copies to update |
| `record_links_own_target (tenant_id, target_record_id) WHERE target_code IS NOT NULL` | New: the same, other end |

| Table | `nava_app` | `nava_worker` |
|---|---|---|
| `record_links` | adds update on `source_code`, `target_code` only | the same |
| `finished_states` | select, insert, update of `listed` only | select |

- **Policies:** `record_links` needs **select and update** policies for **both** roles. Without the select policy an update changes nothing and reports success, and A2-11 can't see that; only T-12 can. `finished_states` has forced row security and one policy per command.
- **Migration order:** columns and `finished_states` in step 1. The **eight** indexes in step 2. Both triggers, with their grants and policies, in **one** transaction in step 3, after the indexes exist. Until then copies are empty.
- **Audit:** copies and `finished_states` are derived data, exempt like the `px_*` columns. The ontology publish itself is audited.
- **Cleanup:** `autovacuum_vacuum_scale_factor = 0.01` on `record_links`, so dead entries are removed after about 17,000 changed rows instead of 330,000 (calculated by the Postgres review). Cell 5 confirms or changes it.

### Tested, without timing

A throwaway PostgreSQL 16.10 with forced row security, the two roles, A1-3's count trigger and whole-number ids (`open-links-check-r2.md`, attached).

| Check | Result |
|---|---|
| 11 two-session cases in a fixed order, 3 rounds each: the Technical Architect's four, links in both directions, the fill and the publish against a state change | 0 deadlocks, 0 wrong copies |
| The same link added by two actions, with the record saved **before** its links | Deadlock, 3 of 3. This is why step 6 puts links first. With links first: none |
| A link added to a finished ticket while it is reopened, **without** the lock | Wrong copy, 3 of 3. So this works as a fixed CI test |
| 8 clients mixing state changes, links, unlinks, the fill and list changes, 9 runs, organizations with up to 283 to 361 links | 0 wrong copies, 0 deadlocks, at most 100 copies at an organization's end |
| The same without list changes, 3 runs | 0 wrong copies, and no finished ticket's organization link left empty |
| After a full fill, 4 runs | No finished ticket's organization link left empty |

### Options considered

| Option | Verdict |
|---|---|
| **The state at all times** (revision 1) | Rejected, CTO ruling. It rewrote 50,000 link rows where this rewrites 20,000. In its favour: it needs no fill, and it answers "none awaiting approval" exactly past 1,000 unfinished |
| A yes/no "open" mark | Rejected. Changing the list means conditions must be refused until every link is rewritten |
| The state's **name**, skipped only if it's finished for every type at that end (Technical Architect) | Safe, but not chosen. One type without a list, or with a different one, would stop skipping for all. `relates_to` reaches every type, so "no open related record" would go back to A1's limit |
| A count of open tickets on each organization | Rejected. Every ticket of one organization would wait for one row; in SP-2 one shared row allowed about 100 a second at p95 109 to 149 ms. It includes tickets the reader can't see, and can't answer "open with priority 1" |
| A count field the administrator keeps with a workflow | Rejected as the answer: each administrator must build it, and it can drift. It still works for conditions the copy can't help |
| A separate table listing only the open links | Rejected. A missing row would mean "finished", so a missed write would wrongly **allow** the action |
| Lock every linked record `FOR SHARE` first, instead of `SKIP LOCKED` | Rejected. Adding a ticket would wait for anyone editing its organization |
| A higher limit | Rejected. 20,000 already took 114 ms in SP-2, and a million is 50 times more |

### A ticket the person can't see

**Keep today's rule:** for a person or an AI, links to records they can't read are left out. So "no open ticket" passes when the only open one is hidden from them.

**There is no alternative that hides it completely.** If the result depends on the hidden ticket, the person learns about it from the result. What we can do:

- **A2-8 · warn at publish (S84).** If people or an AI can run an action whose condition can pass **because** links are missing, the publish report names the action and says: "People or AI who can't see every linked record may pass this check." That covers "none", "fewer than", "exactly", the same inside "not", and the second level. The warning is worked out **from the ontology alone**: it reads no records and gives no counts or names. It doesn't block.
- The administrator can then limit the action to people who see everything, or let a workflow do it, since a workflow sees every link. **The cost of the workflow:** its result shows the person that a hidden ticket exists.

---

## Part 2: what a sleeping ticket counts as

| # | Rule |
|---|---|
| **A2-9 · two lists (replaces A1-2's `open_states`)** | For each record type the ontology may list **`finished_states`** (the work is over) and **`paused_states`** (nobody can act on it now). Both are subsets of its states, with none in common. Every other state, including one added later, is **unfinished and active**. |

| State | Blocks closing the account? | Counts as load? |
|---|---|---|
| Finished | No | No |
| Paused (asleep) | **Yes** | **No** |
| Anything else | Yes | Yes |

- **Where they're used:** `linked` gets a test `unfinished` in the condition language (D7). `least_open` adds up the states in neither list.
- **S81's tables don't change,** now or later: `assignee_state_count` already counts per state. For `least_open`, a list change takes effect at the next choice, with no recount.
- **Publish refuses** a `least_open` rule or an `unfinished` test on a type without `finished_states`: 422 `finished_states_required`. An **empty** `finished_states` gets the same error: every record would count as load for ever. A state in both lists: 422 `state_lists_overlap`.
- **Suggested lists for our templates,** which an administrator can change: incident `resolved, closed, cancelled`; request `fulfilled, closed`; change `closed`. No paused states, because the templates have none.

**Now or later?**

| Item | When | Changes S81's tables if added later? |
|---|---|---|
| `finished_states` | **Now** | Not applicable |
| `paused_states` | **Now.** Administrators can already add an `on_hold` state to their own types, and adding a list later costs a two-release rollout (D14) | No |
| Wake by hand | **Now**, nothing to build: it's a state change | No |
| Wake on a date | **Now**, nothing to build: a `date.due` workflow on a "wake on" date field changes the state. By day, up to an hour late (D11) | No |
| Wake when someone replies | **Later.** Workflows start only on record changes and dates, not on comments | No |
| A "Sleep until" button, or times by the minute | **Later,** with the response-time design | No |

**When it wakes, the ticket stays with its assignee,** even if they're away or busy, because A1-1 moves nobody's existing work. It counts as load again from that moment. An administrator who wants a fresh choice adds a `rules` step after the state change. "Keep them if available, otherwise choose again" is **later**: a rule option, with no table.

**Rejected:**
- **One list:** it can't say "blocks closing" and "isn't load" together.
- **Listing the open states (A1-2):** a state someone forgets to list would count as finished and allow the action.
- **A "sleeping" yes/no field beside the state:** two places could disagree, and the count would need a new key.

---

## Part 3: what a person's load is

**A2-10 · first version:** load is the number of records of the type being assigned that are neither finished nor paused, among the team's available people. That is A1-1 to A1-4 with the two lists. Nothing else now.

| Item | When | How it would be added | Changes S81's tables? |
|---|---|---|---|
| **Maximum per person** | Later. **First candidate** | A number on the rule: people at or above it aren't chosen. Everyone at it: the rule's `fallback`, as when nobody is available. It can be exceeded by a few in a burst, because choices don't wait for each other (A1-4) | **No** |
| Maximum that differs per person | Later | A column or table next to availability | No change to the count; one addition |
| **Several types added together** | Later | A list of types on the rule. The count is already kept per type | **No** |
| **Working hours or shifts** | Later. Until then a person, an admin or a script sets the availability switch | A shifts table. "Available" becomes "switch on **and** on shift" | No; one new table |
| **Weight, for example by priority** | Later | A new table of weighted totals with its own trigger and one fill. The fill blocks `records` for a short time; the same kind of fill took 0.95 to 1.73 s at 800,000 records | **No change, one new table.** S81's count stays for rules without weights |
| Skills | Not planned | A team per skill, as ADR-019 decided. I found no reason to change it | No |

**Why a maximum isn't in the first version.** Skipping full people is the easy half. The other half is giving out the waiting tickets when someone finishes one. Nothing starts a workflow at that moment, so they would sit with the `fallback` team. It needs that second half designed first.

**Why not a weight now.** Priority is a field each customer defines, and its weights can change at any time. The count would have to be kept per priority for customers who never use it. Adding a spare column today would be a guess.

**Rejected:** a formula or script per customer, which is how Palantir does it. It breaks I8, and an administrator can't see why someone was chosen.

---

## A1 rules this changes

| A1 rule | Change |
|---|---|
| A1-2 | `open_states` becomes `finished_states` and `paused_states` (A2-9). `open_states_required` becomes `finished_states_required` |
| A1-3 | Table and trigger unchanged. `least_open` adds up the states in neither list |
| A1-5 | Replaced by the order in part 1: the step's own lock is `FOR NO KEY UPDATE`, linked records are locked before any write, links are written before the record |
| A1-6 | The 1,000 per level counts candidates |
| A1-8 | The total counts candidates. The number is whatever the owner decides on TICK-1583 (5,000 proposed). Copies aren't used where the state is masked, and a masked state counts as unfinished |
| `amends` line (D2), the I8 row, and the publish scenario "`ontology_reference` for an open state" | Say `finished_states` and `paused_states` |
| A1-T4, A1-T5 | Use the new lists. A1-T5's 10,000 links must be unfinished, or the limit isn't reached |
| A1-1, A1-4, A1-7, A1-9 to A1-11 | Unchanged |

Also changes ADR-019 D3 and D7, and annex sections 1 and 4. `open_states` was never built, so nothing needs migrating. If A1 changes before it's accepted, this follows it.

**Work by story.** The Technical Lead sizes the tasks.
- **S81:** the two lists in the ontology, no table work; the lock on the step's own record.
- **S83:** columns, `finished_states`, triggers, indexes, grants, the fill job, and the two `FOR NO KEY UPDATE` changes.
- **S84:** publish writes `finished_states` and starts the fill. No condition on links can exist before an S84 publish, so nothing needs filling earlier. Also the `unfinished` test, the candidate query and the publish warning.
- **Known gap to record with S81:** the console's queue has its own fixed list of closed states (`CLOSED` in `console/src/workspace/queue/data.ts`), which leaves out `fulfilled`.

## Invariants (ADR-001)

| Inv. | Result |
|---|---|
| I1 | Holds. `finished_states` has forced row security. The triggers and the fill run with the caller's rights under row security. `tenant_id` leads every index, and foreign keys still include it |
| I3 | Holds. Update rights on two columns of `record_links`, and the rights on `finished_states` in part 1 |
| I4 | Holds. Records are written only by the pipeline. The copy is derived, like A1-3's count |
| I5 | Holds. Security accepted A2-7 and the wider `AR-TICK-1583-03`, with its own wording |
| I6 | Holds. The fill starts from an outbox row |
| I7 | Holds. The copy changes with the record or not at all, and the fill can run twice |
| I8 | Holds. Both lists are data |
| I2, I9 | Not touched |

## The speed test to run before S83

**Not run. It needs a CPU slot from the owner.** Label: `Design spike`. It decides whether the finished-only copy is fast enough. It doesn't decide correctness.

**Setup:** SP-2's data and harness (800,000 records), plus one organization with 1,000,000 linked tickets, and the fixtures for cells 4 and 10. As `nava_worker` with row security on, except the reader's cells, which run as `nava_app`. The data is restored before each repeat, and the variants alternate. Three repeats.

| # | Cell | Clients | Pass |
|---|---|---|---|
| 1 | 1,000,000 closed, none open: workflow, and reader | 1 | Allowed; p95 ≤ 50 ms |
| 2 | The same with one open | 1 | Found; p95 ≤ 50 ms |
| 3 | 1,001 unfinished among 1,000,000 | 1 | "Too many"; p95 ≤ 50 ms |
| 4 | Two levels: 1,000 middle records with 1,000 finished links each, with 0, 3 and 10 numbers that can match | 1 | Exact; p95 ≤ 50 ms. The largest that passes caps how many such numbers one condition looks up; past it, the answer is "too many" |
| 5 | Right after closing 10,000 tickets: default cleanup, the proposed one, and with an old transaction left open | 1 | First call reported. Later calls p95 ≤ 50 ms with the proposed cleanup; the open transaction is reported |
| 6 | A ticket's full life, 5 changes, with 3 and with 20 links, all on the large organization, with and without the triggers | 8 | p95 ≤ 50 ms with them, **and** the finishing change scored by itself. Log bytes and rows per change reported |
| 7 | A record with 10,000 links **finishes**, empty copies included, right after a checkpoint. Limits 100 and 50 | 1 | p95 ≤ 50 ms. The limit becomes 100, or 50 if 100 misses |
| 9 | 8 clients run actions that change state **and** add a ticket to one organization, while a ninth edits it | 8 + 1 | p95 ≤ 50 ms. Longest wait, deadlocks and empty copies reported |
| 10 | 1,001 closed tickets with 150 other links each, the organization link added last | 1 | Allowed; p95 ≤ 50 ms |
| 11 | Fill after adding a state that 1,000,000 linked tickets are in, once | 8 saving | Duration, and p95 of ordinary saves meanwhile, reported |

Numbers follow the Postgres review; its cell 8 is dropped.

**Decision rule**
- **Cell 6 passes:** the finished-only copy stays.
- **Its finishing change misses:** the other designs rewrite the same rows then, so this RFC comes back.
- **Cell 7 misses at both limits, or cell 4 misses with 0 numbers:** the same.
- **Cells 1, 2, 3, 5, 9 or 10 miss:** fix the query, the locks or the cleanup setting in the same task and slot.

**Time: ask for 2 hours, 8 cores, laptop on mains.**

| Part | Minutes | Basis |
|---|---|---|
| Timed cells: 15 with one client at 13 s, 5 with eight at 30 s, 3 repeats | 18 | Calculated from SP-2's settings |
| Set up and load | 45 | Guess. SP-2's second run took at most 102 minutes from its start to the committed report, about 53 of them timed cells. This one loads over twice the links |
| Restoring the data, about 12 times | 25 | Guess, 2 minutes each. SP-2 didn't record it |
| Cell 11 | 20 | Guess. **Stop it at 30 minutes** and report how far it got |
| **Total** | **about 110** | |

## Acceptance tests

| # | Proves | Story |
|---|---|---|
| T-1 | 1,000,000 closed, none open: allowed. One open among them: refused. CI runs the same test with 1,500, which is past the limit; the full size runs in the speed test | S84 |
| T-2 | A ticket in a state nobody listed counts as unfinished | S84 |
| T-3 | Taking a state off the list changes the next answer and no link row. Adding one: the answer is right or "too many" during the fill, and right after it | S84 |
| T-4 | (a) After mixed state changes, links, unlinks, fills and publishes by many clients, as `nava_app` and as `nava_worker` under forced row security, on records below and above 100 links, every copy is exact or empty. (b) In a fixed order with two sessions, a link is added to a finished ticket while it's reopened. **Without the lock this must leave a wrong copy; with it, not** | S83 |
| T-5 | Finishing a record with 10,000 links updates at most 100 rows per end, plus one per single-link type, plus links added at the same moment. Moving it between unfinished states updates none | S83 |
| T-6 | With any mix of empty and filled copies, the answer is the same as with none filled, or exact where that was "too many" | S84 |
| T-7 | A reader whose state field is masked gets the same answer as without copies, and a masked state counts as unfinished. No place in A2-7's list contains a copy | S84 |
| T-8 | Tenant A's state change, publish or fill never changes or reads tenant B's links or `finished_states`. `nava_app` can't update any other column of a link. No Go code names the copy columns in a write | S83 |
| T-9 | A paused ticket blocks "no unfinished ticket" and isn't counted by `least_open`. When it wakes it keeps its assignee and counts again | S81, S84 |
| T-10 | The publish warning appears for every form in A2-8, for people and for AI, and not for a workflow-only action. It is the same whether or not hidden records exist | S84 |
| T-11 | Two types share the state name `closed`. Taken off the ticket's list but left on the site's, a closed ticket counts as unfinished and a closed site doesn't | S84 |
| T-12 | A state change by `nava_migrator`, or with the wrong tenant set, fails and changes nothing. With the select policy of either role removed, T-4 fails | S83 |
| T-13 | The Technical Architect's four deadlock cases, plus: two actions link to each other's record; two actions add the same link; the fill against a ticket finishing or reopening. None deadlocks | S83, S84 |
| T-14 | A ticket with 150 other links, its organization link added last, then closed: the organization link's copy is filled | S83 |
| T-15 | A single link left empty because its ticket was being edited is a candidate, and is filled when the ticket next finishes or the fill runs | S83 |

**API scenarios.** No new operation. Every refusal writes nothing.

| Operation | Added to ADR-019's and A1's lists |
|---|---|
| `PUT /api/v1/ontology/draft`, `POST …/draft:publish` | 422 `finished_states_required`, also for an empty list; 422 `state_lists_overlap`; 422 `ontology_reference` for a state the type doesn't have; 200 with the A2-8 warning in the impact report |
| `POST …/actions/{key}` | 200 with over 1,000 finished links and none open; 422 `action_criteria_failed` with one open; the same 422 with over 1,000 open |
| `GET …/{id}/links` | 200 without the copies |

## Risks

| Id | Risk | Rating | Owner | Revisit when |
|---|---|---|---|---|
| `AR-TICK-1592-01` | A ticket reopened at the same moment can slip past a condition that just found none open. Already true in A1 | Low | Solution Architect | An action that can't be undone depends on such a condition |
| `AR-TICK-1592-02` | Still refused: a record with over 1,000 links to finished records whose copies are empty. Either each of those records has over 100 links of types it can have many of, or each link was added at the moment its record was being edited or finished | Low | Technical Lead | A tenant reports it. For the second case an operator runs the fill |
| `AR-TICK-1592-03` | Someone who puts many tickets on hold looks idle and gets more | Low | Technical Lead | A tenant reports it. The maximum per person could count paused tickets too |
| `AR-TICK-1583-03`, widened | A user who can add thousands of links to a record can use refusals past the total limit to work out how many hidden linked records are in the states a condition asks about, and when that changes. It never shows which records, and never reaches another tenant. | Low, accepted by Security | Security & Multi-Tenancy Reviewer | The limit goes below 5,000, or a tenant treats the number of open records as confidential |

## Response, round 1

### Blocking items

| Item | Answer | Where |
|---|---|---|
| **Security 1**, outdated copy with no error | **Accepted.** The shared code raises the error, and select and update policies for both roles are listed. Checked: a migrator's state change now fails | A2-11, T-4, T-12 |
| **Postgres 1**, the limit of 100 brings the bug back | **Accepted.** Single links aren't counted, and finishing fills empty copies. Checked: the 150-link ticket's copy is filled | A2-3, T-14, cell 10 |
| **Postgres 2**, finished-only copy | **Accepted.** I found no case where it wrongly allows an action. One change: it holds a number, not the name, because of B2 | A2-1 |
| **Postgres 3**, speed test | **Accepted,** with one variant left out: the state copy in cell 6. It's ruled out, so no result would use it | Speed test |
| **Technical Architect B1**, deadlocks | **Accepted,** all three changes. I added two: the step's own lock is `FOR NO KEY UPDATE`, and links are written before the record. The second fixes a deadlock I found between two actions adding the same link | Locks, T-13 |
| **Technical Architect B2**, one name, two meanings | **Accepted, fixed differently.** One number per type and state, so nothing is skipped by name. Your wording is safe too, but any type without a list would bring back the owner's bug for `relates_to` | A2-5, T-11 |

### Where the fixes meet

1. **`closed` leaves the ticket's list and stays on another type's.** Old ticket copies say "ticket, closed", which the condition no longer skips, so those tickets are read. "Site, closed" is still skipped. Checked: the closed ticket came back, the closed site didn't.
2. **Finishing now adds link writes.** The trigger and the fill first collect the link rows, lock them all in id order in one go, then write. The fill does that across its whole batch; one record after another in the same transaction would not be safe. The fill also skips records someone holds, so it never waits for a record. Checked in a fixed order both ways round, and in the mixed load: 0 deadlocks, 0 wrong copies.
3. **A single link left empty.** It happens when the ticket is being edited at that moment, or finishes before the link is committed. The copy is filled when the ticket next finishes or the fill runs. **If the ticket is already finished and nobody reopens it, the copy stays empty** until then. It costs one record read. Over 1,000 such links on one record would be refused (`AR-TICK-1592-02`). I added no automatic repair: in 3 mixed runs without list changes, no finished ticket was left this way.
4. **`finished_states` and the fill** use forced row security, the tenant's own transaction and the same role check. If the list is hidden from a trigger, it fills nothing, which is safe. A trigger never waits for a publish; it uses the last committed list. Checked: a ticket closing during an uncommitted publish gets an empty copy, and the fill then fills it.

### Non-blocking items

| Item | Answer |
|---|---|
| Security 2, risk wording | Taken as written |
| Security 3, masked state | Taken: counts as unfinished (A2-7, T-7) |
| Security 4, publish warning | Taken (A2-8, T-10) |
| Security 5, Go code writing a copy | Taken (A2-4, T-8) |
| Security 6, more places | Taken (A2-7) |
| Postgres: start at 100, cleanup at 0.01, triggers after indexes | Taken |
| Technical Architect N1, fixed-order test | Taken (T-4b, T-13). Without the lock it failed 3 of 3 times |
| Technical Architect N2: empty list, A1's other mentions, console list | Taken |
| N2, `gen_a1.sh` filters on "open" | Taken for this test. SP-2's second run has already finished, so its numbers stay as they are |
| `READ COMMITTED` | Taken (A2-4) |
| Cell 9, actions that also change state | Taken |
