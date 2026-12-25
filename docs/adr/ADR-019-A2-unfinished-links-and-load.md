---
type: adr-amendment
id: ADR-019-A2
title: "Amendment A2 to ADR-019 D2 and D8, ADR-019-A1 and ADR-019-A3: finished and paused states, and what a person's load is; skipping links to finished records is set aside"
status: ACCEPTED
accepted: 2026-12-25 (Solution Architect verdict, TICK-1592; lists and load only, the links part is set aside)
date: 2026-12-25
issue: TICK-1592
rfc: RFC-045 rev 2 (docs/adr/ADR-019/A2/rfc/RFC-045-open-links-sleeping-load.md)
supersedes: none
amends: "[[ADR-019-tenant-ontology]] D2 (state lists), D8 (load). [[ADR-019-A1-assignment-fairness-and-link-cap]] A1-2, A1-3 (which states are added up), A1-T4 and its publish scenarios. [[ADR-019-A3-actions-on-the-record-type]] A3-2, A3-4, A3-13, its example document and its `PUT` scenarios. Only if the set-aside links part restarts: D3, D7, D9, A1-5, A1-6, A1-8, A1-T5, AR-TICK-1583-03"
evidence: "The part in force changes no table and no trigger; checked by reading ADR-019-A1, ADR-019-A3 and the record types on main at e70524348, 2026-12-25. The set-aside part: correctness checks on PostgreSQL 16.10 without timing (docs/adr/ADR-019/A2/spikes/)."
---

# ADR-019 amendment A2: finished and paused work, and a person's load (links are set aside)

> **Status: ACCEPTED** on 2026-12-25, for lists and load. **The links part is set aside and not accepted.** The design was reviewed on 2026-12-16. This text brings it in line with ADR-019-A1 and ADR-019-A3, which were accepted since.
>
> | Part | State |
> |---|---|
> | **Lists and load** (A2-9, A2-10; parts 2 and 3 of the RFC), for S81 and S82 | **Accepted.** Goes ahead |
> | **Links** (A2-1 to A2-8, A2-11; part 1 of the RFC) | **Set aside.** On 2026-12-16 the owner (vknavaladi) postponed links (TICK-1583, option B). The text is kept [below](#links-part-set-aside) and in the [annex](ADR-019/A2/annex-links.md). **Nothing in S81 or S82 depends on it, and nothing in it may be built** |
>
> **Invariants source.** The project description defines no invariants, so that check is **incomplete**; this doesn't block acceptance. Checked against ADR-001 I1–I9 instead.

**What changes:** for each kind of record, administrators list which states mean "finished" and which mean "on hold". New work goes to the person with the fewest tickets they can act on now.
**Why:** nothing of this is built yet. The current design has one list of open states. A ticket on hold doesn't fit it: the work isn't finished, but nobody can do it today. And a state someone forgets to list would silently not count as work.
**What you'll see when it's done:** an administrator fills in both lists and publishes a rule that picks the least busy person. Then put a ticket on hold and its owner looks less busy, so the next ticket can go to them. Take it off hold and it counts again, with the same person.

**Codes used below:**
- [**ADR-019**](ADR-019-tenant-ontology.md) = the design for actions, routing rules and links. **Dn** = its parts: D2 record types, D3 links, D7 the condition language, D8 rule sets, D9 workflow steps, D11 starting on a date. [**A1**](ADR-019-A1-assignment-fairness-and-link-cap.md) = its first amendment: A1-1 to A1-4 say who can be assigned, what counts as open, how open records are counted, and how ties are broken; A1-5 is the order in which rows are locked, A1-8 the limit on linked records read. [**A3**](ADR-019-A3-actions-on-the-record-type.md) = its third, which gives each record type its own document. **A2-n** = the rules here, **A2-Tn** = the tests here (T-n in the RFC). **The RFC** = [RFC-045](ADR-019/A2/rfc/RFC-045-open-links-sleeping-load.md), the proposal this comes from; its [reviews](ADR-019/A2/critique/) and [checks](ADR-019/A2/spikes/) are archived with it.
- **S80 to S84** = the stories that build this: S80 actions, S81 and S82 assignment, S83 and S84 links (postponed). [**PLAN-019**](../delivery/plan-adr-019.md) = their plan, **P19-nn** = its tasks, **D-19-nn** = its decisions. **Kit** = the script and data that show a story works, run before it is accepted. **I1 to I9** = the invariants in [ADR-001](ADR-001-platform-blueprint.md). **AR-…** = an accepted risk.
- **Type** = a kind of record, such as incident. **Document** = one type's actions and rule sets, in the format `nava.actions/v1`. Administrators **publish** a new version of it with `PUT /api/v1/entity-types/{key}/actions`; the newest version is the **current** one. **Rule set** = an ordered table "when this, take that action". **`least_open`** = a rule's way of picking a person: the one with the lowest load. **`assignee_state_count`** = A1-3's table, one row per person, type and state, with a count. It is kept only for a type that is **switched on**, which happens when the type's first `least_open` rule is published. That publish also counts the existing records, the **fill**, or fails with `publish_busy`.
- **`rules` step** = a workflow step that runs a rule set. **`action` step** = one that runs a named action, in the document version fixed when the workflow was published.

## Decision: lists and load (S81, S82)

| # | Rule |
|---|---|
| **A2-9 · two lists (replaces `open_states`)** | A type's document may list **`finished_states`** (the work is over) and **`paused_states`** (nobody can act on it now). Both are top-level parts, in the place A3-13 gave `open_states`, which goes. Both are subsets of the type's states, with none in common. Every other state, including one added to the type later, is **unfinished and active**. |
| **A2-10 · load** | Load is the number of records of the type being assigned that are neither finished nor paused. It is A1-1 to A1-4 with the two lists, and nothing else in the first version. |

| State | Is the work over? | Counts as load? |
|---|---|---|
| Finished | Yes | No |
| Paused | **No** | **No** |
| Anything else | No | Yes |

```json
{
  "format": "nava.actions/v1",
  "finished_states": ["resolved", "closed", "cancelled"],
  "paused_states": [],
  "actions": {},
  "rule_sets": {}
}
```

- **Which version counts:** `least_open` reads both lists from the same version of the document as its rule. A `rules` step always runs the current version (A3-6), so a changed list takes effect at the next choice, also for workflows already running. An `action` step's fixed version doesn't matter here, because it picks nobody.
- **How it is counted:** `least_open` adds up the person's rows in `assignee_state_count` **except** those in the two lists. It doesn't build a list of active states first, because a state just added to the type could then be missed. It reads at most one row per state for each person, finished and paused ones included. A1's speed figures don't cover those extra rows; their cost isn't measured. `AR-TICK-1583-05` says when to look again: `ApplyStep`, the transaction that runs the step, over 100 ms p95 in production.
- **A document without `finished_states`** can only come from a bug or a direct insert, because publish refuses it. If `least_open` meets one, the step fails with an error that isn't retried, as A1-3 does for a type that isn't switched on. It never counts every state as load.
- **A1-3's tables, trigger and first fill don't change,** now or for anything under "Later" below. They already count every state, so a changed list needs no recount. Publishing a list alone switches no type on; only the first `least_open` rule does.
- **Publish refuses,** as 422 `invalid_actions` with one of these rules:

| Rule | When |
|---|---|
| `finished_states_required` | A `least_open` rule in a document without `finished_states`, or with an empty list. Replaces `open_states_required` |
| `state_lists_overlap` | A state is in both lists |
| `unknown_state` | A list names a state the type doesn't have |
| `not_available` | Either list, until S82 |

- **`paused_states` is never required,** and a document with no `least_open` rule needs neither list. If it has them, they change nothing.
- **Suggested lists,** for the handbook and the S82 kit: incident `resolved, closed, cancelled`; request `fulfilled, closed`; change `closed`. No paused states, because these types have none; an administrator can add one, such as `on_hold`. The lists aren't in the ready-made documents of A3-11: those ship with S80, when publish still refuses them.
- **Waking** is a state change: by hand, or by a workflow that starts on a date (D11). The administrator adds a date field for it, such as "wake on". It works by day and can be up to an hour late. The ticket keeps its assignee, even one who is away or busy, and counts as load again from then.

**Later, none of it changing S81's tables:** a maximum per person (first candidate), several types added together, shifts (one new table), weights such as priority (one new table and one fill), waking when someone replies, a "sleep until" button. A maximum needs a second half first: giving out the waiting tickets when someone finishes one.

**What waits with links:** "nothing unfinished may be linked to this record", such as closing an account only when no ticket is unfinished. No condition can ask that until S84. The two lists already give the answer it will need: a paused ticket is unfinished.

## Which rules of A1 and A3 this changes

| Rule | Text today | With A2 |
|---|---|---|
| A1-2 | "lists `open_states`, a subset of the type's states. `least_open` counts a person's records **of the type being assigned** in those states. Publish refuses a `least_open` rule on a type without `open_states`: 422 `open_states_required`." | The document lists `finished_states` and `paused_states`. `least_open` counts records in the states on **neither** list. The refusal is `finished_states_required` |
| A1-3 | "`least_open` adds up the open states, so changing `open_states` needs no recount." | It adds up the states on neither list. Still no recount. Everything else in A1-3 stays: tables, trigger, switch, fill, `publish_busy` |
| A1-T4 | "Changing `open_states` changes the next choice without a recount" | "Changing either list …" |
| A1, publish scenarios | "rule `open_states_required`"; "rule `unknown_state` for an open state the type doesn't have" | `finished_states_required`; `unknown_state` for a state on either list; and `state_lists_overlap` |
| A3-2 | "`actions`, `rule_sets`, `open_states`" | `actions`, `rule_sets`, `finished_states`, `paused_states`. The format stays `nava.actions/v1`, because no document with `open_states` was ever published |
| A3-4 | "Parts not built yet are refused (`not_available`): rule sets and `open_states` until S82" | Rule sets and **the two lists** until S82 |
| A3-13 | "A1-2's list is a top-level part of the document. `least_open` reads it from the same version as the rule." | The same for both lists. A3's open point 4 already says that they "take this same place instead. Never both" |
| A3, the example document | `"open_states": ["new", "in_progress"]` | The example above |
| A3, `PUT` scenarios | `open_states_required` | `finished_states_required`, `state_lists_overlap` |
| A1, invariant check, I8 | "`open_states` and availability are data." | "`finished_states`, `paused_states` and availability are data." |
| A3, API: refusals | "A1's `open_states_required` becomes such a rule." | "A2's `finished_states_required` and `state_lists_overlap` are such rules." |

Every other rule of A1 and A3 stays. **A1-5, the order of locks, is built as A1 says.**

## Work by story

| Story | Work |
|---|---|
| **S80** (P19-12) | The document's parser knows `finished_states` and `paused_states` instead of `open_states`, and publish refuses them with `not_available`. `open_states` is now an unknown part, like any other |
| **S81** (P19-19, P19-20) | Every service that reads the document knows the two lists, and `least_open` counts as above. Publish still refuses them; the kit inserts its document straight into the database, as S81 already plans. Record a known gap: the console's queue has its own fixed list of closed states (`CLOSED` in `console/src/workspace/queue/data.ts`), which leaves out `fulfilled` |
| **S82** (P19-22) | `PUT` accepts both lists, with the refusals above. The suggested lists in the kit and the handbook |

P19-18 (tables, trigger, fill) doesn't change. The Technical Lead updates PLAN-019 (D-19-17 says S81 doesn't wait for A2) and the texts of S80, S81 and S82, which still name `open_states`.

## Options considered

| Option | Verdict |
|---|---|
| **One list of open states** (A1-2) | Rejected: it can't say "not finished" and "isn't load" together, and a state someone forgets to list would silently not count as load |
| **The lists in the type's own state model** | Rejected in A3, open point 4: each change would make a new schema version, and a rule and its list could be out of step |
| Keep `open_states` and add `paused_states` | Rejected: a forgotten state would still not count, and a list of open states beside a list of paused ones leaves unclear what the rest is |
| A "sleeping" field beside the state | Rejected: two places could disagree, and the count would need a new key |
| A formula or script per customer for load | Rejected: it breaks I8, and an administrator can't see why someone was chosen |
| A weight per priority now | Rejected: each customer defines priority and can change its weights, so the count would be kept per priority for customers who never use it |

## Acceptance tests

| # | Proves | Story |
|---|---|---|
| A2-T9 (a) | A paused ticket isn't counted by `least_open`. When it wakes it keeps its assignee, also one who is switched to "not available", and counts again | S81 |
| A2-T16 | A state on neither list counts as load, also one added to the type after the document was published. **If active states are worked out from the type as it was when the document was published, this must fail** | S81 |
| A2-T17 | `least_open` on a document without `finished_states`, written straight into the database, fails the step and assigns nobody | S81 |
| A1-T4, changed | Changing either list changes the next choice without a recount, also in a workflow that is already running | S82 |

### API test scenarios

No new operation. These replace the `open_states` cases in A1 and A3, which also cover 401, 403, 404, 409, 412 and 428. Every refusal writes nothing.

| Operation | Scenarios | Story |
|---|---|---|
| `PUT /api/v1/entity-types/{key}/actions` | 422 `invalid_actions`, rule `not_available`, for either list | S80, S81 |
| `PUT /api/v1/entity-types/{key}/actions` | 422 `invalid_actions`, bad shape, for a document with `open_states` | S80 |
| The same, and with `?dry_run=true` | 200 with both lists, and with lists but no `least_open` rule. 422 `invalid_actions`, each with a pointer: rule `finished_states_required` for a `least_open` rule without the list and with an empty one; `state_lists_overlap`; `unknown_state` for each list | S82 |
| `GET /api/v1/entity-types/{key}/actions` | 200 with both lists as published | S82 |

## Invariant check (ADR-001)

| Inv. | Result |
|---|---|
| I8 · configuration, not code | Holds. Both lists are data |
| I1 to I7, I9 | Not engaged. No table, right, trigger, lock or write path changes |

## Competitive Gate (ADR-008)

**Result:** N/A. It corrects ADR-019 and moves no product axis.

## Residual risk

| Id | Risk | Rating | Owner | Revisit when |
|---|---|---|---|---|
| `AR-TICK-1592-03` | Someone who puts many tickets on hold looks idle and gets more | Low | Technical Lead | A tenant reports it |

It is in [`docs/security/accepted-risks.md`](../security/accepted-risks.md). The links part's risks wait with it.

---

## Links part: set aside

> **Set aside on 2026-12-16; don't build it.** The owner postponed links, and the speed test was not run. This text is kept as it was reviewed, so the work isn't repeated. **It is older than A3.** It restarts when a customer needs a rule that a field on the record can't handle (PLAN-019, D-19-11). Then the speed test in the [annex](ADR-019/A2/annex-links.md#speed-test) must pass and the owner must accept A1-8's total limit. **S83's tasks wait for both.**
>
> **To settle first at a restart, because A3 dropped the shared document this was written for:**
> - Below, "ontology version" and "publish" mean one shared description with one version. Now each type has its own. A condition on linked records reads the lists of **other** types, so decide which version of their documents it uses. "The highest number given out so far", kept per version (A2-5), depends on that.
> - The numbers in the `finished_states` table are unique per tenant, given out under one lock on the shared draft. Two types can now publish at once, so it needs another lock, or numbers per type.
> - A1-3 now takes a shared lock on the type before the count rows. Place it in the lock order below.
> - Its refusals become rules of 422 `invalid_actions`, and link types get their own publish route (A3-15).

**More codes, for this part only:**
- **SP-2** = the first speed test. **Link** = a connection between two records; each has two **ends**. **`linked`** = a condition on linked records, at most two **levels** away. **`relates_to`** = the built-in link type that can join any two records. **Single link** = a link of a type where that record can have only one. **Copy** = a number kept on a link that says "the record at this end is finished". **Candidate** = a link whose record must be read.
- **Outbox** = the table that queues follow-up work in the same transaction as a change. **Fill** = the background job that writes missing copies. **Mask** = the fields a reader may not see. **Row security** = PostgreSQL itself hides other tenants' rows. **`nava_app`**, **`nava_worker`**, **`nava_migrator`** = the database roles of the API, the workers and the migrations. **`FOR …` locks** = how strongly PostgreSQL holds a row; `SKIP LOCKED` passes over a held row instead of waiting.
- **Action** = a named change people, AI or workflows can make; its conditions must pass. A rule set's **default** applies when no rule does. **Cursor** = a rule's stored position when people take turns. **The `finished_states` list** = what an administrator writes; **the `finished_states` table** = the number given to each type and state on that list.
- **Write pipeline** = the one code path that saves a record. **Worker guard** = the check that fixes which tenant a background job works for.

### Rules

| # | Rule |
|---|---|
| **A2-1 · the copy** | `record_links` gains `source_code` and `target_code`: whole numbers that may be empty. A copy is filled **only when the record at that end is in a state on the `finished_states` list**. It holds the number of that record's type and state, from the new `finished_states` table. When the record's state changes, the copy changes or is emptied with it. If an administrator takes the state off the list, existing copies stay, because their number is still true. A number is never changed, reused or deleted. |
| **A2-2 · exact or empty** | A filled copy always equals the record's type and state at commit. Empty means unknown, and the condition reads the record. So a missing copy can make a check slower or refuse it, but never wrongly allow it. |
| **A2-3 · how many copies** | A single link's copy isn't counted towards any limit. All other links share **100 copies per record and end**; a few more are possible when links are added at the same moment. When a record finishes, its empty copies are filled too, within that limit. The speed test may lower 100 to 50. |
| **A2-4 · triggers keep it right** | One trigger on adding a link and one on changing a record's state, in the same transaction, at `READ COMMITTED`. The fill calls the same database function as the triggers. No Go code writes a copy; `internal/records/arch_test.go` enforces that. A save that keeps the state does no extra work. |
| **A2-5 · what is read** | Go works out which numbers can't match the condition, using the same ontology version as the condition. Links with one of those are skipped. Every other link is a candidate: empty copies, numbers that can match, and numbers newer than that version knows. **Each published ontology version stores the highest number given out so far,** because the `finished_states` table has only current rows and a workflow pinned to an older version couldn't work it out. Each candidate's record is then read and the whole condition checked on it, in the same statement. Each number that can match costs one index lookup per record looked from, so one condition may use only so many; the speed test sets that cap, at 10 or fewer. **Past the cap, the copies aren't used: every link is read, with A1's limits.** |
| **A2-6 · what the limits count** | A1-6's 1,000 per level and A1-8's total count **candidates**, not all links. Past a limit the answer is still "too many", even if a match was found. |
| **A2-7 · never shown** | No API, history entry, audit entry, export, webhook, log, metric label, error or row in `record_links_removed` contains a copy. If the reader may not see the state of a record type that can be at that end, every link is read, as in A1, and **a state the reader can't see counts as unfinished**. |
| **A2-8 · warning at publish** | Links to records a person or AI can't read are left out (A1-8), so "no unfinished ticket" passes when the only one is hidden from them. If people or an AI can run an action whose condition can pass **because** links are missing, the publish's impact report names it and says: "People or AI who can't see every linked record may pass this check." It is worked out from the ontology alone and doesn't block. |
| **A2-11 · no silent miss** | The code that updates copies **raises an error** if row security is active on `record_links` and either the role isn't `nava_app` or `nava_worker`, or `app.tenant_id` isn't the record's tenant. Otherwise hidden links would stay outdated with no error. |

**The new test `unfinished`** (D7, built in S84): true for a record in a state not on its type's `finished_states` list. Publish refuses it on a type without that list, or with an empty one: 422 `finished_states_required`.

```mermaid
flowchart LR
  C["Condition: no unfinished ticket"] --> I["Index: organization, link type, copy"]
  I -->|"finished: ticket closed, ticket resolved"| S["skipped, not read"]
  I -->|"empty, or any other number"| R["candidate: read the record, check the condition"]
  R -->|"over 1,000 candidates"| T["too many: refused, or the rule set's default"]
  R -->|"up to 1,000"| A["exact answer"]
```

| Case | Links read: A1 | Links read: A2 | Answer |
|---|---|---|---|
| 1,000,000 finished, none unfinished | 1,001, then "too many" | 0 | **Allowed** (was refused) |
| 1,000,000 finished, one unfinished | 1,001, then "too many" | 1 | Refused, correctly |
| "No **unfinished** ticket with priority 1", 300 unfinished | 1,001, then "too many" | 300 | Exact |
| "No ticket over 1 lakh", in any state | 1,001, then "too many" | the same | Refused. The copy can't help |
| "None **awaiting approval**", 1,001 unfinished | 1,001, then "too many" | the same | Refused. Accepted by the CTO for the first version |

#### Lock order (replaces A1-5's when S83 ships)

1. Look up the idempotency key.
2. Lock the step's own record `FOR NO KEY UPDATE`.
3. Evaluate the rules.
4. **Before any write, in id order:** lock the records to be linked `FOR KEY SHARE`, and those to be unlinked `FOR SHARE`.
5. Lock the matched rule's cursor, and choose.
6. **Write links first: removals, then additions. Then save the record, once.**
7. Triggers on that save: the link rows, locked in id order in one go, then A1-3's count rows.

- An action that creates a record locks the records to be linked first, then creates, then links. No action can create a record today.
- **The trigger on adding a link** never waits for a record: it locks a finished one `FOR SHARE SKIP LOCKED` and leaves the copy empty if someone holds it.
- **The trigger on a state change always waits** for the link rows it must update. If it skipped one, that copy could stay wrong.
- **The fill never waits** for a record or a link row. It takes both with `SKIP LOCKED`, and updates only the link rows it got. A skipped link stays empty, which is safe.
- **This relies on one record written per transaction,** as A1-3 does. If that changes, the Solution Architect reviews the order first.

Tables, rights, migration order, the fill job and the cases behind this order are in the [annex](ADR-019/A2/annex-links.md).

### What it would change in A1

| A1 rule | Change |
|---|---|
| A1-5 | S83 replaces it with the order above |
| A1-6, A1-8 | The limits count candidates. A1-8's number is not decided |
| A1-T5 | Its 10,000 links must be unfinished, or the limit isn't reached |

### Work by story

| Story | Work |
|---|---|
| **S83** (waits for the restart above) | Columns, the `finished_states` table, the highest number on each ontology version, triggers, indexes, grants, the fill job, and the command an operator uses to start the fill again for one tenant. The new lock order, and `FOR UPDATE` becoming `FOR NO KEY UPDATE` in `internal/outbox/outbox.go:181` and `internal/records/cascade/cascade.go:99`. **S83 doesn't ship unless A2-T4 passes, run as both `nava_app` and `nava_worker`.** It is the only test that notices a missing select policy on `record_links` |
| **S84** | Publish writes the `finished_states` table and the highest number, and starts the fill. The `unfinished` test, the candidate query and the publish warning. **From Security:** the fill is a new outbox kind, so list its payload keys in `kindPayloadKeys` (`internal/outbox/outbox.go:733`), because an unlisted kind gets a weaker check. Take the tenant from the worker guard, never from the payload, also when an operator restarts the fill |

### Options considered

| Option | Verdict |
|---|---|
| **Copy the state at all times** (RFC revision 1) | Rejected: 50,000 link rows rewritten in the [Postgres review's check](ADR-019/A2/critique/postgres.md), against 20,000 here. In its favour: no fill, and "none awaiting approval" is exact past 1,000 |
| A yes/no "unfinished" mark | Rejected: after a list change, conditions must be refused until every link is rewritten |
| The state's name instead of a number | Safe, but `closed` can mean finished for a ticket and "closed for the season" for a site. One type without a list would stop the skipping for all |
| A count of unfinished tickets per organization | Rejected: every ticket of one organization would wait for one row; it includes tickets the reader can't see, and can't answer "with priority 1" |
| A count field the administrator keeps with a workflow | Rejected as the answer: each must build it, and it can drift. It still works for what the copy can't help |
| A table listing only the unfinished links | Rejected: a missing row would mean "finished", so a missed write would wrongly **allow** the action |
| A higher limit | Rejected: 20,000 links already took 114 ms in SP-2 |
| **For the fill against an unlink: lock the other record `FOR NO KEY UPDATE` in step 4** | Not needed. It also had 0 deadlocks (9 runs), but two people unlinking from the same organization would wait for each other |

### Acceptance tests

| # | Proves | Story |
|---|---|---|
| A2-T1 | 1,000,000 finished, none unfinished: allowed. One unfinished among them: refused. CI runs it with 1,500, which is past the limit; the speed test runs the full size | S84 |
| A2-T2 | A ticket in a state nobody listed counts as unfinished | S84 |
| A2-T3 | Taking a state off the list changes the next answer and no link row. Adding one: the answer is right or "too many" during the fill, and right after it | S84 |
| A2-T4 | (a) After mixed state changes, links, unlinks, fills and list changes by many clients (in S83 the test writes `finished_states` directly, as S84's publish will), **as `nava_app` and as `nava_worker`** under forced row security, on records below and above 100 links, every copy is exact or empty. (b) In a fixed order with two sessions, a link is added to a finished ticket while it's reopened. **Without the lock this must leave a wrong copy; with it, not.** (c) In a fixed order with two sessions, both ends of one link are finished, with both copies filled, and both are reopened at once: the second waits, and both copies end up empty. **If the state trigger uses `SKIP LOCKED`, this must leave a wrong copy** | S83, **a condition for shipping** |
| A2-T5 | Finishing a record with 10,000 links updates at most 100 rows per end, plus one per single-link type, plus links added at the same moment. Moving it between unfinished states updates none | S83 |
| A2-T6 | With any mix of empty and filled copies, the answer is the same as with none filled, or exact where that was "too many". **Including past the cap:** "at least one finished related record" over `relates_to`, with five types of three finished states each (15 numbers) and a cap of 10, on a record with 3 links gives the exact answer | S84 |
| A2-T7 | A reader whose state field is masked gets the same answer as without copies, and a masked state counts as unfinished. No place in A2-7's list contains a copy | S84 |
| A2-T8 | Tenant A's state change, publish or fill never changes or reads tenant B's links or `finished_states`. `nava_app` can't update any other column of a link. No Go code names the copy columns in a write | S83; publish in S84 |
| A2-T9 (b) | A paused ticket blocks "no unfinished ticket" | S84 |
| A2-T10 | The publish warning appears for "none", "fewer than", "exactly", the same inside "not", and at the second level, for people and for AI, and not for a workflow-only action. It is the same whether or not hidden records exist | S84 |
| A2-T11 | Two types share the state name `closed`. Taken off the ticket's list but left on the site's, a closed ticket counts as unfinished and a closed site doesn't | S84 |
| A2-T12 | A state change by `nava_migrator`, or with the wrong tenant set, fails and changes nothing. With the select policy on `record_links` of either role removed, A2-T4 fails | S83 |
| A2-T13 | None of these deadlocks: the four cases in the [Technical Architect's first review](ADR-019/A2/critique/technical-architect.md); two actions link to each other's record; two actions add the same link; the fill against a ticket finishing or reopening; **an action removes one of two links between two records, then finishes its own record, while the fill works on the other link (both reviewers' case, removing either link, either side first)**. Afterwards no copy is wrong | S83, S84 |
| A2-T14 | A ticket with 150 other links, its organization link added last, then finished: the organization link's copy is filled | S83 |
| A2-T15 | A single link left empty because its ticket was being edited, or because the fill skipped it, is a candidate, and is filled when the ticket next finishes or the fill runs | S83 |

#### API test scenarios

No new operation. Each row adds to the lists of ADR-019 and A1, which cover 401, 403 and another tenant's id. Every refusal writes nothing.

| Operation | Added scenarios | Story |
|---|---|---|
| Publish | 422 `finished_states_required` for the `unfinished` test; 200 with the A2-8 warning in the impact report | S84 |
| `POST …/actions/{key}` | 200 with over 1,000 finished links and none unfinished; 422 `action_criteria_failed` with one unfinished; the same 422 with over 1,000 unfinished | S84 |
| `GET …/{id}/links` | 200 without the copies | S83 |

### Invariant check (ADR-001)

| Inv. | Result |
|---|---|
| I1 · tenants apart | Holds. `finished_states` has forced row security; triggers and the fill run with the caller's rights. `tenant_id` leads every index. A2-T8 and A2-T12 test it. Security found no path between tenants |
| I3 · least privilege | Holds. Two more columns of `record_links` to update, and the rights on `finished_states` in the annex |
| I4 · one write pipeline | Holds. Only the pipeline writes records. The copy is derived, like A1-3's count |
| I5 · one access check | Holds. Security accepted A2-7 and the wider `AR-TICK-1583-03` |
| I6 · follow-up work goes through the outbox | Holds. The fill starts from an outbox row |
| I7 · nothing happens twice | Holds. The copy changes with the record or not at all, and the fill can run twice |
| I8 · configuration, not code | Holds. Both lists are data |
| I2, I9 | Not engaged |

### Residual risks

| Id | Risk | Rating | Owner | Revisit when |
|---|---|---|---|---|
| `AR-TICK-1592-01` | A ticket reopened at the same moment can slip past a condition that just found none unfinished. Already true in A1 | Low | Solution Architect | An action that can't be undone depends on such a condition |
| `AR-TICK-1592-02` | Still refused: a record with over 1,000 links to finished records whose copies are empty. Either each of those has over 100 links that aren't single, or someone held its record or the link when the copy would have been written | Low | Technical Lead | A tenant reports it. For the second case an operator starts the fill again |
| `AR-TICK-1592-04` | Two actions that each **unlink** from the other's record at the same moment can deadlock. PostgreSQL stops one: a workflow step retries, a person gets an error and can retry. No data is wrong. Avoiding it would mean locking both records before the rules are evaluated, when the second isn't known yet | Low, accepted by the CTO | Solution Architect | It shows up in production logs |
| `AR-TICK-1583-03`, widened | A user who can add thousands of links to a record can use refusals past the total limit to work out how many hidden linked records are in the states a condition asks about, and when that changes. It never shows which records, and never reaches another tenant. | Low, accepted by Security | Security & Multi-Tenancy Reviewer | The limit goes below 5,000, or a tenant treats the number of open records as confidential |

They go into `docs/security/accepted-risks.md` if this part is accepted after a restart.
