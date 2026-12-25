---
type: rfc
id: RFC-045
title: "Conditions that read only open linked records, what a sleeping ticket counts as, and what a person's load is"
status: DRAFT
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
- **State copy** = the new column this RFC adds. **Candidate** = a link that a condition can't rule out from its state copy. **Publish** = make a new version of the ontology live.
- **SP-2** = the speed test (PR #1314). **p95** = 95% of calls are faster than this. **S81 to S84** = the stories that build this. **I1 to I9** = the invariants in ADR-001. **AR-…** = an accepted risk.

## Summary

1. **Each link carries a copy of the state of the record at each end.** An index leads straight to the links whose record may be unfinished. Only those count towards the limits.
2. **A copy is exact or empty, never out of date. Empty means "read the record".** A missing copy can make a check slower or refuse it, but never wrongly allow it.
3. **A record with 10,000 links updates at most about 200 of them when its state changes**, because at most 100 links per end carry its state.
4. **Changing which states are open needs no refill.** The copy holds the state itself, not "open or closed".
5. **Two lists:** `finished_states`, and an optional `paused_states` for sleeping tickets. Both are lists in the ontology, not tables.
6. **Load in the first version stays a count.** Maximum, several types and shifts can come later without changing S81's tables. A weight needs one extra table.

**Nothing here is correct only if a speed number holds.** What isn't measured is time, and the [test](#the-speed-test-to-run-before-s83) is described below. I checked the index path and the lock rule on a small throwaway PostgreSQL 16.10 (`open-links-check.md`, attached).

**If the owner picks option B on TICK-1583** (postpone links, S83 and S84), part 1 is shelved as it is. Parts 2 and 3 don't depend on it and go ahead for S81.

---

## Part 1: read only the open links

### Decisions

| # | Rule | What it prevents |
|---|---|---|
| **A2-1 · the copy** | `record_links` gains `source_state` and `target_state` (`text COLLATE "C"`, may be empty): the state of the record at that end. Two indexes, one per direction, put the far end's state right after the link type. The same indexes serve the second level. | Reading a million closed tickets to find no open one |
| **A2-2 · exact or empty** | A filled copy always equals the record's state at commit. Empty means unknown: the condition reads that record. Servers that don't know the columns, old links and crowded records all leave it empty. | A wrong "nothing open" |
| **A2-3 · at most 100 copies per record and end** | A new link copies a record's state only if fewer than 100 links already carry it at that end. Links added at the same moment can exceed this by a few; that costs time, not correctness. | A busy record paying for thousands of link updates each time its own state changes |
| **A2-4 · triggers keep it right** | One trigger on inserting a link and one on changing a record's state, in the same transaction. No Go code writes the copy. A save that doesn't change the state does no extra work. | An older server missing a write (the reason for A1-3's trigger) |
| **A2-5 · what is read** | Go works out from the condition which states can't match. Candidates are the links with any other state, or an empty copy. Each candidate's **record is then read and the whole condition checked on it**, in the same statement. | Trusting the copy for a "yes", or for another field |
| **A2-6 · what the limits count** | A1-6's 1,000 per level and A1-8's total count **candidates**, not all links. The rest of A1-6 to A1-9 stays: past a limit the answer is "too many", even if a match was found. | "No open ticket" refused because of closed ones |
| **A2-7 · never shown** | No API, history entry, audit entry, export or error contains a copy. If the reader may not see the state field of a record type that can be at that end, the copy isn't used for them: every link is read, as in A1. | The copy revealing a hidden record or a masked state |

```mermaid
flowchart LR
  C["Condition: no unfinished ticket"] --> I["Index: organization, link type, ticket state"]
  I -->|"closed, cancelled, resolved"| S["skipped, not read"]
  I -->|"any other state, or empty"| R["candidate: read the record, check the condition"]
  R -->|"over 1,000 candidates"| T["too many: refused, or the rule set's default"]
  R -->|"up to 1,000"| A["exact answer"]
```

**Why "any other state" and not "the open states".** The query looks for states between and around the finished ones, so a state nobody listed counts as unfinished. An administrator who adds `on_hold` to tickets and forgets the list gets a refusal, not a wrongly closed account. In the check, one `on_hold` ticket among 20,000 closed ones was found this way. This needs the list turned round; see A2-9.

### What each case costs

| Case | Links read, A1 | Links read, this RFC | Answer |
|---|---|---|---|
| 1,000,000 closed, none open | 1,001, then "too many" | 0 | **Allowed** (was refused) |
| 1,000,000 closed, one open | 1,001, then "too many" | 1 | Refused, correctly |
| 990,000 closed, 10,000 open | 1,001, then "too many" | 1,001, then "too many" | Refused, correctly |
| "No ticket over 1 lakh", any state | 1,001, then "too many" | the same | Refused. The copy can't help |
| "No **open** ticket with priority 1", 300 open | 1,001, then "too many" | 300 | Exact |

In the check with 20,000 closed and none open, the condition read **10 index pages** and no record.

**Other fields.** The copy helps only when the condition **also** limits the state ("open **and** priority 1"). It doesn't help with "open **or** priority 1", or with amount alone. Those read every link and keep A1's limits.

### What a state change costs

Changing a copy rewrites the link row and adds an entry to 6 to 8 indexes. PostgreSQL can't use its cheaper in-place update, because the column is indexed.

| Record changing state | Link rows updated | Index entries added | Time |
|---|---|---|---|
| Ticket with 3 links | 3 | 18 to 24 | Not measured |
| Record with 10,000 links, **this RFC** | **at most about 200** (100 per end) | at most about 1,600 | Not measured |
| Record with 10,000 links, every link marked | 10,000 | 60,000 to 80,000 | Not measured. Only **reading** 10,000 links already took 35 to 45 ms in SP-2 |
| Any save that keeps the state | 0 | 0 | No extra work |

In the check, changing the state of an organization with 20,000 links updated exactly 100.

**What the 100 limit gives up.** The links past the first 100 on a busy record have an empty copy at that record's end. From a ticket to its organization that costs one record read. It matters only for a record with over 1,000 links to finished records that each have over 100 links themselves. That condition is then refused, as in A1 (`AR-TICK-1592-02`).

### Locks, in order (adds to A1-5)

1. The records, as in A1-5.
2. The record is written.
3. **New:** the links carrying this record's state, in link id order.
4. A1-3's count rows, last. PostgreSQL runs per-row triggers before per-statement ones, so this order is fixed.

**Adding a link.** The insert trigger takes the two records in id order. At each end with room for a copy, it locks the record with `FOR SHARE`, then reads its state. At a full end it takes no extra lock and leaves the copy empty.

| Two things at once | What happens |
|---|---|
| A ticket closes while a link to it is added | One waits for the other. Whichever is second sees the first one's result |
| Both ends of one link change state | Each changes its own column. The second waits for the row, then keeps the first one's value |
| Two records joined by several links change state | Both take the links in id order, so neither blocks the other for ever |
| Many tickets are added to one organization | After its first 100 links they don't wait for each other, or for someone editing it, beyond today's foreign-key check |
| A ticket is reopened while its account is being closed | **Neither waits.** The condition is true when it's read. A1-5 already accepts this: it doesn't lock records that a condition only reads (`AR-TICK-1592-01`) |

**Tested.** Eight clients mixed state changes, new links and removed links for 8 seconds a run. With the lock: **0** wrong copies in 8 runs. With the lock taken out: **1 to 8** wrong copies in 6 of 8 runs, so the test does catch the mistake. No run had a deadlock. The runs didn't reach the 100 limit; T-4 must.

**This relies on one record written per transaction,** like A1-3. If that changes, the Solution Architect reviews the order first.

### What a condition answers during a refill

**There is no refill.**

| Event | What conditions answer |
|---|---|
| An administrator changes `finished_states` | Rule sets and people's actions use the new list at once. A workflow's `action` step keeps the version it was published with (D9). No link is touched |
| S83 is deployed | Existing `relates_to` links have empty copies, so each is read, with A1's limits. They are **not** filled: correct, only slower |
| An old server adds a link during the upgrade | The trigger runs in the database, so the copy is right. Before the trigger exists, it's empty |
| A later job fills old links, if one is ever needed | Any mix of filled and empty gives the same answer |

A half-filled table therefore can't allow an action. That's the main reason to copy the state and not a yes/no mark.

### Change to S83's tables (annex section 1)

| Index on `record_links` | Change |
|---|---|
| `record_links_source_type` (unique), `…_relates_to_pair`, `…_single_source`, `…_single_target` | None |
| `record_links_target_type` | Becomes `record_links_from_target (tenant_id, target_record_id, link_type, source_state, source_record_id)` |
| `record_links_from_source (tenant_id, source_record_id, link_type, target_state, target_record_id)` | New |
| `record_links_own_source (tenant_id, source_record_id) WHERE source_state IS NOT NULL` | New: finds the copies to update |
| `record_links_own_target (tenant_id, target_record_id) WHERE target_state IS NOT NULL` | New: the same, other end |

- **Columns and triggers** go in migration step 1. Adding empty columns doesn't rewrite the table. Indexes go in step 2, now **eight** instead of five.
- **Grants:** `nava_app` and `nava_worker` gain update on `source_state` and `target_state` **only**, with one update policy per tenant. They go in the migration as well as `db/grants.yaml`, as in A1's rollout; otherwise state changes fail until the grants step runs.
- **Audit:** the copy is derived data, like the `px_*` columns. The audit trigger on `record_links` fires on insert and delete only, so updating a copy needs no entry.
- **Vacuum:** each closed ticket leaves dead index entries among the open ones until cleanup. A condition that runs right after a mass closing steps over them. In the check, 5,000 of them cost 67 index pages once, then 27. I propose cleaning this table more often than the default; the Postgres specialist sets the number.

### Options considered

| Option | Verdict |
|---|---|
| A yes/no "open" mark on each link (the issue's starting proposal) | Rejected, but close. A ticket's links would change once or twice in its life, not at every state. But changing the list means rewriting up to every link, and conditions must be refused until that ends. It also helps only with "is open", not "is awaiting approval". **Fall back to it if the test shows ordinary state changes are too slow.** |
| A count of open tickets on each organization | Rejected. Every ticket of one organization would wait for one row; in SP-2 one shared row allowed about 100 a second at p95 109 to 149 ms. It includes tickets the reader can't see, and can't answer "open with priority 1" |
| A count field the administrator keeps with a workflow | Rejected as the answer: each administrator must build it, and it can drift. It still works for conditions the copy can't help |
| A separate table listing only the open links | Rejected. A missing row would mean "finished", so a missed write would wrongly **allow** the action. With the copy, a missed write leaves it empty, which is safe |
| Update all links later, in the background | Rejected. Until it's done, a reopened ticket still looks closed |
| A higher limit | Rejected. 20,000 already took 114 ms in SP-2, and a million is 50 times more |

### A ticket the person can't see

**Keep today's rule:** for a person or an AI, links to records they can't read are left out. So "no open ticket" passes when the only open one is hidden from them.

**There is no alternative that hides it completely.** If the result depends on the hidden ticket, the person learns about it from the result. This also applies if a workflow decides and the person sees the account stay open. What we can do:

- **A2-8 · warn at publish (S84).** If an action that people or AI can run requires no linked record, or at most some number, the publish report says: "People who can't see every linked record may pass this check." It names the action. It doesn't block.
- The administrator can then limit the action to people who see everything, or let a workflow do it, since a workflow sees every link.

**For Security:** a refusal past A1-8's total now hints at many hidden links that **may be unfinished**, not just many hidden links. That's slightly more than `AR-TICK-1583-03` accepted. I propose widening that risk, still Low: it needs thousands of them, and never shows which records.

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
- **S81's tables don't change,** now or later: `assignee_state_count` already counts per state. A list change takes effect at the next choice, with no recount.
- **Publish refuses** a `least_open` rule or an `unfinished` test on a type without `finished_states`: 422 `finished_states_required`. A state in both lists: 422 `state_lists_overlap`.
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
| A1-5 | Adds step 3, the link rows, before the count rows, and the insert trigger's share locks |
| A1-6 | The 1,000 per level counts candidates |
| A1-8 | The total counts candidates. The number is whatever the owner decides on TICK-1583 (5,000 proposed). The copy isn't used where the state is masked |
| A1-T4, A1-T5 | Use the new lists. A1-T5's 10,000 links must be unfinished, or the limit isn't reached |
| A1-1, A1-4, A1-7, A1-9 to A1-11 | Unchanged |

Also changes ADR-019 D3 and D7, and annex sections 1 and 4. `open_states` was never built, so nothing needs migrating. If A1 changes before it's accepted, this follows it.

**Work by story:** S81 gets the two lists (no table work). S83 gets columns, triggers, indexes and grants. S84 gets the `unfinished` test, the candidate query and the publish warning. The Technical Lead sizes the tasks.

## Invariants (ADR-001)

| Inv. | Result |
|---|---|
| I1 | Holds. The triggers run with the caller's rights under row security. `tenant_id` leads every index, and foreign keys still include it |
| I3 | Holds. Two columns of update rights, nothing else |
| I4 | Holds. Records are written only by the pipeline. The copy is derived, like A1-3's count |
| I5 | Holds if Security accepts A2-7 and the wider `AR-TICK-1583-03` |
| I7 | Holds. The copy changes with the record or not at all |
| I8 | Holds. Both lists are data |
| I2, I6, I9 | Not touched |

## The speed test to run before S83

**Not run. It needs a CPU slot from the owner.** It decides times, and whether A2-1 stays as a state copy or becomes the yes/no mark. It doesn't decide correctness. Label: `Design spike`.

**Setup:** SP-2's data and harness (800,000 records), plus one organization with 1,000,000 linked tickets. 8 clients unless stated, one client for single-record conditions, as in SP-2. Three repeats each. **Estimate:** 8 cores for about an hour. The timed part is about 20 minutes; the rest is a guess for loading the data.

| # | Cell | Pass |
|---|---|---|
| 1 | 1,000,000 closed, none open: workflow and reader | Allowed; p95 ≤ 50 ms |
| 2 | The same with one open | Found; p95 ≤ 50 ms |
| 3 | 1,001 unfinished among 1,000,000 | "Too many"; p95 ≤ 50 ms |
| 4 | Two levels: 1,000 middle records with 1,000 finished links each | Exact; p95 ≤ 50 ms |
| 5 | Right after closing 10,000 of the tickets, with no cleanup: first and later calls | Reported; later calls p95 ≤ 50 ms |
| 6 | Ordinary state change, 3 links, with and without the triggers | p95 ≤ 50 ms with them |
| 7 | State change on a record with 10,000 links, with a limit of 50, 100 and 500 copies, 1 client | p95 ≤ 50 ms. The limit becomes 100, or 50 if 100 misses |
| 8 | The same with all 10,000 marked | Reported, to show what the limit saves |
| 9 | 8 clients adding tickets to one organization while a ninth edits it | p95 ≤ 50 ms, longest wait reported |

**If 6 misses:** use the yes/no mark. **If 4 misses:** lower the limit for the second level. **If 7 misses at 50:** come back to this RFC.

## Acceptance tests

| # | Proves | Story |
|---|---|---|
| T-1 | 1,000,000 closed, none open: allowed. One open among them: refused. CI runs the same test with 1,500, which is past the limit; the full size runs in the speed test | S84 |
| T-2 | A ticket in a state nobody listed counts as unfinished | S84 |
| T-3 | Changing `finished_states` changes the next answer, and no link row changes | S84 |
| T-4 | After mixed state changes, new links and removed links by many clients, on records below and above 100 links, every copy equals its record's state or is empty. **The same test without the share lock must fail** | S83 |
| T-5 | A state change on a record with 10,000 links updates at most 200 rows, plus links added at the same moment | S83 |
| T-6 | With any mix of empty and filled copies, the answer is the same as with none filled, or "too many" in its place; never a different yes or no | S84 |
| T-7 | A reader whose state field is masked gets the same answer as without copies. No response, history, audit entry or export contains a copy | S84 |
| T-8 | Tenant A's state change never changes tenant B's links. `nava_app` can't update any other column of a link | S83 |
| T-9 | A paused ticket blocks "no unfinished ticket" and isn't counted by `least_open`. When it wakes it keeps its assignee and counts again | S81, S84 |
| T-10 | The publish warning appears for "no linked record" on an action people can run, and not for a workflow-only one | S84 |

**API scenarios.** No new operation. Every refusal writes nothing.

| Operation | Added to ADR-019's and A1's lists |
|---|---|
| `PUT /api/v1/ontology/draft`, `POST …/draft:publish` | 422 `finished_states_required`; 422 `state_lists_overlap`; 422 `ontology_reference` for a state the type doesn't have; 200 with the A2-8 warning in the impact report |
| `POST …/actions/{key}` | 200 with over 1,000 finished links and none open; 422 `action_criteria_failed` with one open; the same 422 with over 1,000 open |
| `GET …/{id}/links` | 200 without the copies |

## Risks

| Id | Risk | Rating | Owner | Revisit when |
|---|---|---|---|---|
| `AR-TICK-1592-01` | A ticket reopened at the same moment can slip past a condition that just found none open. Already true in A1 | Low | Solution Architect | An action that can't be undone depends on such a condition |
| `AR-TICK-1592-02` | A record with over 1,000 links to finished records that each have over 100 links is still refused | Low | Technical Lead | A tenant reports it |
| `AR-TICK-1592-03` | Someone who puts many tickets on hold looks idle and gets more | Low | Technical Lead | A tenant reports it. The maximum per person could count paused tickets too |
| `AR-TICK-1583-03`, widened | A refusal past the total limit hints at many hidden links that may be unfinished | Low, **Security to confirm** | Security & Multi-Tenancy Reviewer | The limit changes |

## Questions for reviewers

1. **Technical Architect:** does the lock rule hold, including the insert trigger's `FOR SHARE` in id order next to A1-5's "the step's record first"? Two actions that link to each other's record can already deadlock under A1-5; PostgreSQL stops one, and the pipeline reports it as retryable. Is that enough?
2. **Postgres specialist:** state copy or yes/no mark, given 6 to 8 index entries per link at **every** state change? Is 100 a good starting limit? Which cleanup setting?
3. **Security:** is A2-7 enough for a masked state, and do you accept the wider `AR-TICK-1583-03`?
