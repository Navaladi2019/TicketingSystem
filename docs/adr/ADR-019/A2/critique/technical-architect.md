# RFC-045: Technical Architect review, both rounds

Copied from TICK-1592.

---

_2026-12-16T06:25:43Z_

**Copies stay correct: I found no way to leave a wrong one. The lock order doesn't hold as written, though. Ordinary actions can deadlock, and I reproduced it.** There are two blocking items, both fixed with a few lines of text. The choice of a state copy stands.

Tested on a throwaway PostgreSQL 16.10 with your tables and triggers plus A1-3's count trigger. This was not the speed test. No row security, and whole-number ids.

| # | Label | Finding |
|---|---|---|
| B1 | **blocking** | The lock order can deadlock in three new ways |
| B2 | **blocking** | A state name can mean "finished" for one record type and not for another |
| N1 | non-blocking | T-4's "must fail without the lock" would pass by luck |
| N2 | non-blocking | `finished_states`: small gaps in the text |
| C1 to C4 | confirmed | Changes at both ends, link added during a state change, trigger order, `least_open` |

## B1 · Lock order (question 1)

**Why it breaks:** step 4 says the count rows come last, but the insert trigger locks a record whenever a link is added. If the action has already saved its own record, it holds link rows and count rows while it waits for that lock. A1-5 also doesn't say how strongly it locks the records being linked.

Each case ran 3 times, with the same result every time:

| Two things at once | As written | With the fix |
|---|---|---|
| An action on ticket T changes its state and adds a second link to P. Someone changes P's state | Deadlock | None |
| The same, with no existing link, but T and P have the same assignee (count rows) | Deadlock | None |
| P's save changes its state, then queues a workflow. An action on T, already linked to P, links to it again and changes T's state | Deadlock | None |
| An action removes one of two links between T and P, then changes T's state. Someone changes P's state | Deadlock | None |

**Cost:** no wrong data. PostgreSQL stops one side, a workflow step retries, and a person gets a retryable error. It's blocking because S83 would build this order, and "two actions that link to each other's record" is no longer the only case.

**Proposed text:**
1. **Trigger:** `FOR SHARE SKIP LOCKED`. If someone is changing the record, leave the copy empty, which A2-2 already makes safe. The trigger then never waits for a record.
2. **A1-5, before any write, in id order:** lock records to be linked `FOR KEY SHARE`, and records to be unlinked `FOR SHARE`.
3. **Existing code:** `internal/outbox/outbox.go:181` and `internal/records/cascade/cascade.go:99` lock the saved record again with `FOR UPDATE`. Change both to `FOR NO KEY UPDATE`; this fixes the third case. The record-changed wait (`internal/workerguard/cause.go:128`) still conflicts with it, as it needs to (inferred from PostgreSQL's lock table).

**Trade-off:** a link added while its other end is being edited keeps an empty copy at that end, so it counts as a candidate. In the mixed runs below, no ticket-end copy was left empty.

**Alternative:** lock every linked record `FOR SHARE` first. That also removed the first three deadlocks, but adding a ticket then waits for anyone editing its organization, even past 100 links.

## B2 · One state name, two meanings

A2-5 skips links by state name alone, but `finished_states` is per record type, and one link type can reach several types (`relates_to` reaches all of them).

**Failing case (from the text, not run):** `closed` is finished for a ticket. A tenant's `site` type also has `closed`, meaning closed for the season, and doesn't list it. "No unfinished linked record" skips the closed site and **allows** the action.

**Proposed text for A2-5:** "A state is skipped only if the condition can't match it for **every** record type that can be at that end, under the current ontology as well as the pinned one. A type without `finished_states` means nothing is skipped." Add a test with two types that share a state name.

**What would change my mind:** a rule that a `linked` condition always names one record type, with the type in the index.

## Confirmed

- **C1 · Both ends change state at once:** each side updates only its own column, and the second keeps the first one's value.
- **C2 · A link added during a state change, around the 100 limit** (which your runs didn't reach). Three organizations with 187 to 286 links each, 6 clients, 5 seconds a run:

| Trigger | Runs | Wrong copies | Retries after a deadlock |
|---|---|---|---|
| As in the RFC | 3 | 0, 0, 0 | 1, 5, 4 |
| `SKIP LOCKED` | 3 | 0, 0, 0 | 0, 0, 0 |
| No lock (control) | 3 | 1, 0, 0 | 0, 0, 0 |

  Organization-end copies stayed between 96 and 101, as A2-3 expects. This relies on `READ COMMITTED`, PostgreSQL's default; please state it in A2-4.
- **C3 · Trigger order:** within one statement, per-row triggers do run before per-statement ones. The order breaks only across statements (B1).
- **C4 · "Finished" instead of "open" works for `least_open`.** The count is kept per state, so adding up the states in neither list needs no new key. A removed state can't linger as load, because publishing refuses to remove a state from a type (`internal/metadata/classify.go:103`).

## Non-blocking

**N1 · T-4.** My control without the lock found a wrong copy in only 1 of 3 runs, and yours in 6 of 8. As a CI test it would fail at random. Use two sessions with a fixed order for the "must fail" half, and keep the mixed load for the "no wrong copies" half. Add B1's four cases as tests.

**N2 · Finished states.**
- Refuse an empty `finished_states`. With `[]`, every record is unfinished and counts as load for ever.
- Also update in A1: the `amends` line (D2), the I8 row, and the publish row "`ontology_reference` for an open state the type doesn't have".
- The second SP-2 run still filters on `state = ANY ('{open}')` (`bench/adr019-sp2/gen_a1.sh`). Switch it to "not in either list" before that run, so it measures what we build.
- The console's queue has its own fixed list of closed states (`CLOSED` in `console/src/workspace/queue/data.ts`). It already differs from your suggested lists: it leaves out `fulfilled`. That is fine for now, but record it.

**Speed test, cell 9:** use the corrected lock order, and have the clients run actions that change state **and** add a link. Plain inserts would miss B1. Report deadlocks and empty copies too.

<details><summary>How to rerun the four deadlock cases</summary>

Load the tables and triggers from `open-links-check.md`, with two changes: in `records`, replace `title` with `assignee int`, and leave out the 20,000-ticket data. Then add:

```sql
CREATE TABLE cnt(assignee int, state text, n int, PRIMARY KEY(assignee,state));
CREATE FUNCTION cnt_f() RETURNS trigger LANGUAGE plpgsql AS $f$ BEGIN
 INSERT INTO cnt SELECT assignee,state,sum(d) FROM (SELECT assignee,state,1 d FROM newt UNION ALL SELECT assignee,state,-1 FROM oldt) x
  WHERE assignee IS NOT NULL GROUP BY 1,2 HAVING sum(d)<>0 ORDER BY 1,2
 ON CONFLICT (assignee,state) DO UPDATE SET n=cnt.n+excluded.n; RETURN NULL; END $f$;
CREATE TRIGGER z AFTER UPDATE ON records REFERENCING NEW TABLE newt OLD TABLE oldt FOR EACH STATEMENT EXECUTE FUNCTION cnt_f();
INSERT INTO records(tenant_id,id,state) VALUES (1,1,'open'),(1,2,'open');
-- Cases 1 and 3: one link 1->2 of type 'A'. Case 4: types 'A' and 'B'. Case 2: no link, both records with assignee 7.
```

Start session 2 about 0.6 s after session 1. Reset the data between cases.

```sql
-- Cases 1 and 2, session 1
BEGIN;
SELECT 1 FROM records WHERE tenant_id=1 AND id=1 FOR UPDATE;
SELECT 1 FROM records WHERE tenant_id=1 AND id=2 FOR KEY SHARE;
UPDATE records SET state='closed' WHERE tenant_id=1 AND id=1;
SELECT pg_sleep(1.5);
INSERT INTO record_links(tenant_id,source_record_id,target_record_id,link_type) VALUES (1,1,2,'B');
COMMIT;
-- Cases 1, 2 and 4, session 2
UPDATE records SET state='closed' WHERE tenant_id=1 AND id=2;

-- Case 3 (trigger already with SKIP LOCKED), session 1
BEGIN;
UPDATE records SET state='closed' WHERE tenant_id=1 AND id=2;
SELECT pg_sleep(1.5);
SELECT 1 FROM records WHERE tenant_id=1 AND id=2 FOR UPDATE;   -- fix: FOR NO KEY UPDATE
COMMIT;
-- Case 3, session 2
BEGIN;
SELECT 1 FROM records WHERE tenant_id=1 AND id=1 FOR UPDATE;
SELECT 1 FROM records WHERE tenant_id=1 AND id=2 FOR KEY SHARE;
UPDATE records SET state='closed' WHERE tenant_id=1 AND id=1;
COMMIT;

-- Case 4 (trigger already with SKIP LOCKED), session 1
BEGIN;
SELECT 1 FROM records WHERE tenant_id=1 AND id=1 FOR UPDATE;
SELECT 1 FROM records WHERE tenant_id=1 AND id=2 FOR KEY SHARE; -- fix: FOR SHARE
DELETE FROM record_links WHERE tenant_id=1 AND link_type='B';
SELECT pg_sleep(1.5);
UPDATE records SET state='closed' WHERE tenant_id=1 AND id=1;
COMMIT;
```

Mixed load: `pgbench -c 6 -j 2 -T 5 --max-tries=20`, 400 records, 3 of them organizations starting with 90 links each. 20% organization state changes, 30% ticket state changes, 30% "change state and link", 20% unlinks.

</details>

RESULT: DONE
VERDICT: CHANGES

---

_2026-12-16T06:56:30Z_

**RFC-045 revision 2: B1 and B2 are resolved.** Creating a record and linking it is safe, apart from one rare race. I accept the remaining unlink deadlock. The new fill adds one more deadlock, which is retryable and fixed by changing one lock, so it doesn't block.

| Item | Label | Result |
|---|---|---|
| B1 · lock order | confirmed | The four cases are covered, and "links before the save" is right |
| B2 · numbered copy | confirmed | `closed` on a ticket and `closed` on a site are now different numbers |
| Create a record, then link it | confirmed | Safe, with one rare race (below) |
| Two actions unlinking from each other's record | confirmed | I agree with accepting it |
| Fill job against an unlink | **non-blocking**, new in revision 2 | Deadlock in 8 of 9 runs; 0 of 9 with the fix |

I ran the create and fill cases on a throwaway PostgreSQL 16.10, with your `v2.sql` and forced row security. No run left a wrong copy. It wasn't a speed test. I checked B1 and B2 by reading the text and your scripts and results; I didn't rerun those.

## Create, then link
- **No action can do this today:** D4's edits only set a field, change state, link or unlink. This matters only if a "create" edit is added later.
- **Why saving first is safe here:** nobody else can see the new record, so no one holds its links. The insert trigger never waits for a record.

| Case | Runs | Deadlocks |
|---|---|---|
| Create and link, while the other end finishes (same assignee) | 3 | 0 |
| The other end is finishing first, then create and link | 3 | 0 |
| A new record and an existing one both want the **only parent slot** of one record, with the same assignee and state | 3 | **3** |

- **The last case is acceptable.** One of the two has to be refused anyway. PostgreSQL stops one, and its retry gets the ordinary `link_cardinality` refusal (the retry is inferred, not run).
- **Add to the lock section:** "An action that creates a record locks the records to be linked first, then creates, then links."

## Fill job against an unlink
- **Scenario:** ticket T has two links to P, and P is finished with empty copies. An action removes one link, then closes T. Meanwhile the fill locks P's links. Each ends up waiting for the other.
- **Why it happens:** step 4 locks P `FOR SHARE`, and so does the fill, so neither keeps the other out.
- **Fix, in step 4:** lock records to be unlinked `FOR NO KEY UPDATE` instead of `FOR SHARE`. The fill then skips P, or the action waits before it has written anything.
- **Cost:** two actions unlinking from the same record now wait for each other.
- **Without the fix:** no wrong data. It can happen only while a fill runs, and one side gets a retryable error.
- **Add this case to T-13,** which today says the fill never deadlocks.

## B2: one line to add
A2-5 treats "numbers newer than that version knows" as candidates. Say where that limit comes from: each published ontology version stores its highest `code`. `finished_states` has only current rows, so a workflow pinned to an older version can't work it out from there.

## The unlink deadlock
Accept it. Avoiding it would mean locking both records in id order before the rules are evaluated, and for a `rules` step the target isn't known until then. Nothing is half-written.

<details><summary>How to rerun</summary>

Load `v2.sql` from `open-links-check-r2.md`. Run both sessions with `SET a.t='1'; SET ROLE wrk;`, and start session 2 about 0.6 s after session 1. Reset the data between cases.

```sql
-- Fill against unlink. Records: (1,1,1,'new',7), (1,2,1,'closed',8).
-- Links 1->2 of types 'A' and 'B', inserted with trigger a disabled so the copies are empty.
-- Session 1
BEGIN;
SELECT 1 FROM records WHERE tenant_id=1 AND id=1 FOR NO KEY UPDATE;
SELECT 1 FROM records WHERE id=2 FOR SHARE;            -- fix: FOR NO KEY UPDATE
DELETE FROM record_links WHERE link_type='B';
SELECT pg_sleep(1.2);
UPDATE records SET state='closed' WHERE id=1;
COMMIT;
-- Session 2
SELECT fill_batch(1,1,'closed',0,200);

-- One parent slot. Records 1 and 2 are 'new'; record 1 has assignee 7.
-- Link type 'one' has single_source = true. v2.sql's count trigger covers updates only, so the create adds its count row by hand.
-- Session 1
BEGIN;
SELECT 1 FROM records WHERE tenant_id=1 AND id=1 FOR NO KEY UPDATE;
SELECT 1 FROM records WHERE id=2 FOR KEY SHARE;
INSERT INTO record_links(tenant_id,source_record_id,target_record_id,link_type,single_source,single_target) VALUES (1,1,2,'one',true,false);
SELECT pg_sleep(1.2);
UPDATE records SET state='closed' WHERE id=1;
COMMIT;
-- Session 2
BEGIN;
SELECT 1 FROM records WHERE id=2 FOR KEY SHARE;
INSERT INTO records VALUES (1,50,1,'closed',7);
INSERT INTO cnt VALUES (1,7,'closed',1) ON CONFLICT (tenant_id,assignee,state) DO UPDATE SET n=cnt.n+1;
INSERT INTO record_links(tenant_id,source_record_id,target_record_id,link_type,single_source,single_target) VALUES (1,50,2,'one',true,false);
COMMIT;
```

</details>

RESULT: DONE
VERDICT: APPROVE

---

_2026-12-16T07:28:58Z_

**PR #1324 matches what was agreed, apart from three text fixes.** No design change. All the review fixes and CTO rulings are in. Checked at commit `81c46efc2`.

| Your question | Answer |
|---|---|
| 1. Fill skips, state trigger waits | **Clear in the `.md` and annex.** One sentence in the `.html` suggests the opposite (change 1), and no test is sure to catch the wrong build (change 2) |
| 2. S81 without part 1 | **Yes.** It needs no table, trigger or lock from part 1, and builds A1-5 as written. One test row is in the wrong story (change 3) |
| 3. `.html` against `.md` | **Same,** including that part 1 waits for option A **and** the speed test. The only difference is the sentence in change 1 |

## Changes needed

**1. `ADR-019-A2-explained.html`, line 72.** It says that if the database can't change the mark together with the ticket, "it leaves the mark out". That's true when a mark is added. When a ticket is reopened, the old mark must be removed, and the database waits until it can. Replace the first three sentences of the paragraph, up to "looks.", with:

> `<strong>The mark is either right or missing.</strong> When a ticket is reopened, its marks are removed in the same step, and the database waits if one is in use. When a connection is added or the background job runs, a mark that can't be added at once is left out, and the system opens the ticket and looks.`

**2. `ADR-019-A2-unfinished-links-and-load.md`, A2-T4.** Two problems, and S83 can't ship without this test:
- **Nothing is sure to catch a trigger that skips.** I built it the wrong way round on a throwaway PostgreSQL 16.10: two linked finished tickets, both reopened at once. **The copy was wrong 3 of 3 times when the trigger skips, and 0 of 3 when it waits.** So it works as a fixed test.
- **It asks for "publishes", but publish only writes `finished_states` from S84.**

In (a), replace "fills and publishes by many clients" with:

> fills and list changes by many clients (in S83 the test writes `finished_states` directly, as S84's publish will)

Add after (b):

> (c) In a fixed order with two sessions, both ends of one link are finished, with both copies filled, and both are reopened at once: the second waits, and both copies end up empty. **If the state trigger uses `SKIP LOCKED`, this must leave a wrong copy**

A2-T8 also mentions "publish". Change its story to "S83; publish in S84".

**3. Same file, API test scenarios, first row.** It gives S81 the 422 `finished_states_required` for a `least_open` rule. In S81, publish still refuses every rule set with `not_available` (PLAN-019, D-19-1 and task P19-20), so that answer can't be reached until S82. Replace the row with two:

> | `PUT /api/v1/ontology/draft`, `POST …/draft:publish` | 422 `state_lists_overlap`; 422 `ontology_reference` for a state the type doesn't have | S81 |
> | `POST …/draft:publish` | 422 `finished_states_required` for a `least_open` rule on a type without `finished_states`, or with an empty list | S82 |

In "Work by story", add a row after S81:

> | **S82** | Publish refuses a `least_open` rule without `finished_states` |

## Optional

**Annex, the fill job, "Start".** S81 lets administrators publish lists before `finished_states` exists. Add:

> At a tenant's first publish after S84 ships, every state already on a list counts as newly listed.

Without it, someone could compare only with the previous ontology version and never fill those states. That would be safe, but "Close account" could stay refused.

## Also checked
- Both archived RFC revisions are identical to the versions we reviewed.
- The "past the cap" sentence is in A2-5, cell 4 and A2-T6. The fill's paging, the highest number per version, "create, then link" and the 3-hour estimate are in too.
- Options A, B and C mean the same in both files and match what the owner was told on TICK-1583.
- Some CI jobs had no result yet when I looked, so check them before merging.

These are exact replacements, so **I don't need to see them again.** Once they're in, count this as approved.

<details><summary>How to rerun the trigger check</summary>

Load `v3.sql` from `spikes/fill-unlink-deadlock.md`. For the wrong build, have `on_state()` call `sync_copies(NEW.tenant_id, ARRAY[NEW.id], true)`.

```sql
SET a.t='1';
INSERT INTO records(tenant_id,id,def,state) VALUES (1,1,1,'closed'),(1,2,1,'closed');
INSERT INTO record_links(tenant_id,source_record_id,target_record_id,link_type,single_source,single_target) VALUES (1,1,2,'A',false,false);
-- both copies are now 1

-- Session 1
SET a.t='1'; SET ROLE wrk;
BEGIN; UPDATE records SET state='new' WHERE id=1; SELECT pg_sleep(1.5); COMMIT;
-- Session 2, 0.6 s later
SET a.t='1'; SET ROLE app;
UPDATE records SET state='new' WHERE id=2;

-- Afterwards: waiting leaves both copies empty; skipping leaves target_code = 1 on an unfinished record
SELECT source_code, target_code FROM record_links;
```

</details>

RESULT: DONE
VERDICT: CHANGES

---

_2026-12-25T06:59:07Z_

**Commit `762f64f75` fits ADR-019-A1 and ADR-019-A3 as merged. Neither decision breaks.** Three text additions are needed; all are exact replacements, so I don't need to see them again. I checked by reading A1 and A3 on `main` and the code. Nothing was run.

| Your question | Answer |
|---|---|
| 1. Which version counts | **Confirmed.** A3-6 runs a `rules` step on the current version, and A3-5 says the pin is only a record for that step. A2 reads the lists from the version the rule comes from, inside the same `ApplyStep` transaction, so a rule and its list can't come from different versions. `least_open` only counts the step's own record type, whose document holds both. The `.html` says the same |
| 2. Load as "everything except the two lists" | **Confirmed,** with one gap (change 1) |
| 3. Release order | **Every error can be reached in its story,** with one test row in the wrong story (change 2) |
| 4. Quoted rules | **All quotes are word for word.** Two places that still name `open_states` are missing from the list (change 3) |

## 2. Load, next to A1-3
- **A state added later:** A1-3 counts every state of a switched-on type, and a state can't be removed from a type (`internal/metadata/classify.go`, `classifyStates`). Counting "everything except the two lists" therefore includes new states and never meets a state that is gone. A2-T16 guards it.
- **The switch and the first fill:** these are unchanged and come from the first `least_open` rule, not from the lists. "Publishing a list alone switches no type on" is right.
- **The extra rows, inferred:** the count table's key is (tenant, person, type, state), so one person's rows sit next to each other in the index. Excluding two lists reads that one range, where the old open list needed one lookup per open state. The number of rows is limited by the type's states and never grows with the number of tickets. **That bound is enough without a test.** If a cell is ever measured, it's the team of 200 that A1 already scores.
- **The gap:** a type without the lists. Publish refuses that from S82, but in S81 the kit writes the document straight into the database, so nothing checks it. Without a rule, `least_open` would quietly count finished tickets as load.

## Changes

**1. Under "How it is counted", add a bullet:**

> - **A document without `finished_states`** can only come from a bug or a direct insert, because publish refuses it. If `least_open` meets one, the step fails with an error that isn't retried, as A1-3 does for a type that isn't switched on. It never counts every state as load.

Add a test row:

> | A2-T17 | `least_open` on a document without `finished_states`, written straight into the database, fails the step and assigns nobody | S81 |

**2. In the API test scenarios, take "a document that still has `open_states`" out of the S82 row.** Under A3, an unknown part is already refused as "bad shape" in S80, where the parser changes. Add this row:

> | `PUT /api/v1/entity-types/{key}/actions` | 422 `invalid_actions`, bad shape, for a document with `open_states` | S80 |

**3. Add two rows to "Which rules of A1 and A3 this changes",** after the row "A3, `PUT` scenarios":

> | A1, invariant check, I8 | "`open_states` and availability are data." | "`finished_states`, `paused_states` and availability are data." |
> | A3, API: refusals | "A1's `open_states_required` becomes such a rule." | "A2's `finished_states_required` and `state_lists_overlap` are such rules." |

## Also checked, no change needed
- **S80, S81 and S82 against A3's release order:** A3-4 refuses the lists until S82. `finished_states_required`, `state_lists_overlap` and `unknown_state` are tested in S82, when publish first accepts the lists. A2-T9 (a) and A2-T16 run in S81 on the kit's document. The changed A1-T4 runs in S82, when the lists can first be changed.
- **The `.html`:** its example adds up correctly, and its release text matches the `.md`.
- **The set-aside links part:** its "to settle first at a restart" list covers what A3 broke there.

RESULT: DONE
VERDICT: CHANGES
