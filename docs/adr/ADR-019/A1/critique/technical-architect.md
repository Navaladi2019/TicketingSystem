# ADR-019-A1: the Technical Architect's input and round 1

Copied from TICK-1583.

---

_2026-12-15T18:07:53Z_

**My input for the Product Manager discussion: keep the ADR-019 design, but settle three product questions before the rules stories (S81, S82) start.** The speed test (SP-2) has no result yet, so nothing here is a speed verdict. I read the ADR, its annex and the test scripts (`da41eb0b4`), and ran nothing, so as not to disturb the timed run.

## Three questions for the Product Manager

**1. Who counts as "least busy"?** Non-blocking for the design, but S81 can't be built correctly without an answer.
- **People on leave still get work.** The ADR sends work to whoever has the fewest open records, and never says who is eligible. The test script skips only deleted people. Someone on leave with few open records keeps receiving new tickets until they look as busy as everyone else. Round robin has the same gap.
- **"Open" and "busy" aren't defined.** S81 says open *tickets*; the test script counts every record type, so an owner of 200 contracts would look busy.
- **My proposal:** add an "available for assignment" switch per person. Count only the record type being assigned, and let the administrator mark which states are open.

**2. What if a contract isn't ready on its due day?** The design works as decided; the risk is that nobody notices.
- If the condition is "contract is active" and the contract is still a draft 30 days before it ends, that date is skipped for good. Activating it the next day starts nothing.
- The CTO ruled this way so that the result doesn't depend on when someone edits. I'm not reopening that.
- **My proposal:** show skipped records to the administrator, and have the contract template include the second trigger (`record.updated` with a condition) that catches late activation.

**3. What should a rule do when a record has thousands of links?** See question 5 below.

## The Solution Architect's five questions

| # | My position |
|---|---|
| 1 · order | **Agree.** Dates need none of the later parts. |
| 2 · skills | **Agree to wait.** Availability (above) matters sooner than skills. |
| 3 · an hour late | **Agree for dates.** The trigger accepts only whole dates, so it can't serve response-time targets at all. Those sit in TICK-23, in the backlog. If early customers need them, start that design now; it doesn't have to wait for ADR-019. |
| 4 · learning it | **No technical objection to the three templates.** The late-activation case above is the first thing I'd test with a trial administrator. |
| 5 · what to give up | **Disagree in part.** "At least N" instead of exact counts isn't enough. |

**Why "at least N" isn't enough (question 5).** It stops early only when it finds enough matches. If a record has 10,000 links and none match, the database still checks all 10,000. A plain "does any linked record match?" has the same worst case. This is inferred from the query; SP-2 has cells for it (`existsnone`, `walkcap`).
- What does limit the work is **a cap on links read**, 1,000 in the test's candidate.
- The product choice is what happens past the cap. I'd take the rule's fallback and show why in the ticket's decisions, never silently treat it as "no match".
- If a cap is needed, I'd use it before giving up two-link conditions or least-busy assignment for large teams.

## One technical gap, for S81

**verify-by-spike: least-busy assignment can pile up in a burst.** Round robin locks a shared counter; D9 gives least-busy no lock. Tickets assigned at the same moment can't see each other's choice, so several can go to the same person (inferred).
- **Test:** 50 tickets at once, to a team of 10 with equal loads. **Pass:** nobody's count differs from another's by more than 1. S81 has this test for round robin only.
- **If it fails:** lock per team, which makes that team's assignments queue, or accept a small imbalance. The second is a product choice. It needs no CPU slot and can be a test in task P19-19.

## What changes in the design

Availability, the meaning of "open" and the link cap would need a short ADR-019 amendment from the Solution Architect. None of them changes the order, the links design or the date trigger.

POSITION: CONCERN: define who is eligible and what "open" means, and cap links read rather than only counts, before S81 starts.

RESULT: BLOCKED: the discussion opens once the Postgres & Data Modeling Specialist posts the SP-2 result; the Product Manager then answers the three questions above.

---

_2026-12-15T21:25:16Z_

**I agree with the direction on all four points, but each needs a change before the amendment is written.** Two come from a small test I ran. One affects the Product Manager's answer on bursts: as designed, a burst isn't slightly uneven, because **all 50 tickets went to one person**. With the tie-break in point 2 the imbalance is moderate, so that answer can stand and no team lock is needed.

| Point | Verdict | Change needed |
|---|---|---|
| 1 · `round_robin` | **non-blocking** | Keep the shared turn counter, but lock it after the record, not before |
| 2 · `least_open` count | **blocking as written**, two small fixes | Break ties differently; let a database trigger keep the count |
| 3 · link cap | **blocking as written**, one fix | Check the cap at each level |
| 4 · hidden links | **blocking as written** | Changing the message isn't enough; count only links the reader can see |
| One client for the 10,000-link cells | **confirmed sound** | None: 62 ms is the queue for one record |

## 1. `round_robin`: lock the record first
- **The problem:** D9 locks the rule's counter before the record. But we only know which rule matches after reading the record. Locking first would mean locking every counter in the rule set, so the limit would apply per rule *set*. SP-2 was given the rule in advance, so it didn't show this. D9's order came from my own review (R2-5); I'm correcting it.
- **Proposed D9 text:** "Look up the idempotency key; lock the step's record; evaluate the rules; lock any link targets in id order; lock the matched rule's cursor; choose; write." Two steps linking A to B and B to A can still deadlock; PostgreSQL stops one and the step retries.
- **The limit:** write "about 100 a second per rule, measured on a laptop without network time". Expect less in production, because the lock is held across network round trips (inferred).

## 2. `least_open`: your per-state key is right
It avoids a recount when "open" changes. The cost is that every state change on an assigned record updates two count rows, not only opening and closing.

**Ties.** Equal counts are broken by person id, so tickets arriving together all pick the same person. Test: 50 tickets at once, a team of 10 with equal loads, three repeats each:

| Method | Tickets per person |
|---|---|
| Tie broken by person id (today) | **50, then 0 for the other nine** |
| Tie broken by a hash of record id and person id | 2 to 9 |
| One lock per team | 5 each |

- **Proposal:** use the hash. It adds no lock and no queue.
- **What it doesn't fix:** if one person is clearly the least busy, for example just back from leave, a burst still goes to them (inferred). Only the team lock prevents that, at roughly `round_robin`'s limit for each team.

**Keeping the count right.** Use a trigger on `records`, not code in the write pipeline. `rfv_ts` and its sibling tables are already kept this way.
- An old server's writes are counted too, so the Technical Lead's upgrade condition is met without a separate recount release. Create the trigger and fill the table in one transaction; that blocks record writes while it runs, so time it.
- In my test, 3,200 mixed writes from 16 clients left no wrong counts and caused no deadlocks.
- **Limit:** this holds for one record per transaction. Two records changed in separate statements could deadlock (inferred).
- **Not measured:** the trigger locks the count row earlier than SP-2's version, which updated it last.

## 3. Link cap: agree to drop the early stop
**The measured query can give a wrong answer without noticing.** Two links deep, it cuts the first level at 1,001 but looks only at the final result. In my test, a record with 10,000 links had 3 real matches and the query returned 0, with no sign that it had stopped early.
- **Fix:** report "too many" if *either* level reaches 1,001 rows, and only then count distinct records. The corrected query flagged that record, and counted a record reached by two paths once.
- **Apply it to `exists` too,** even when a match was found. Otherwise the answer depends on which 1,001 links PostgreSQL happens to read first.

## 4. Hidden links: the refusal itself gives them away
Suppose a reader sees 3 links that meet the condition, and the action is still refused. They can tell that many hidden links exist, whatever the message says. This follows from D6; I didn't test it.
- **For people and AI:** drop links they can't read at each level, then apply the cap to what is left. The message can then be honest, because it only describes links they can see.
- **Cost:** a reader with mostly hidden links may still cause all 10,000 to be read. That needs measuring. Response time could also hint at hidden links, so the Security Reviewer should check this paragraph of the amendment.
- **For workflows:** cap all links, as you propose. In `decisions`, show the "too many links" reason to administrators only.

## Cells to add to the second run

| Cell | Pass |
|---|---|
| `least_open` with the per-state count, trigger and hash, 8 clients, three team sizes | p95 ≤ 50 ms, both tenants |
| Ordinary update that changes the assignee or state, with and without the trigger | reported |
| Filling the count table at 800,000 records | reported, with the time writes are blocked |
| Corrected cap, 1 and 2 deep, both ends, 1 client | p95 ≤ 50 ms |
| The same with the read filter, most links hidden | p95 ≤ 50 ms |
| `round_robin` in the new lock order, one rule per client | p95 ≤ 50 ms |

The burst test in P19-19 needs a new pass mark, since "no more than 1 apart" is only possible with the team lock. With the hash, I suggest: 50 tickets, 10 equal people, nobody gets more than 15.

**Setup:** throwaway `postgres:16.10` container limited to 2 CPUs, small tables without row-level security. It tests correctness, not speed. The hash result is one fixed spread, because the repeats used the same ids.

<details><summary>Test code</summary>

```sql
-- Burst: pgbench -M prepared -c 50 -j 4 -t 1 -D hold=0.006 (and 0.05)
-- member: 10 people. cnt: (principal, def, state, n). records b0..b49 start unassigned.
\set i :client_id
BEGIN;
-- team-lock variant only: SELECT pg_advisory_xact_lock(42);
SELECT m.principal AS a FROM member m
  LEFT JOIN cnt c ON c.principal = m.principal AND c.def = 1 AND c.state IN ('new','open')
 GROUP BY m.principal
 ORDER BY coalesce(sum(c.n),0), m.principal            -- today
 -- ORDER BY coalesce(sum(c.n),0), md5(m.principal::text||(:i::int)::text)   -- hash
 LIMIT 1 \gset
SELECT pg_sleep(:hold::float8);                        -- the rest of the step
UPDATE records SET assignee = :a::uuid WHERE id = md5('b'||:i::int)::uuid;
COMMIT;

-- Trigger body for UPDATE (statement level, transition tables newt and oldt).
-- INSERT and DELETE use the same shape with one table.
INSERT INTO cnt SELECT assignee, def, state, sum(d) FROM
  (SELECT assignee, def, state, 1 d FROM newt
   UNION ALL SELECT assignee, def, state, -1 FROM oldt) x
 WHERE assignee IS NOT NULL GROUP BY 1,2,3 HAVING sum(d) <> 0 ORDER BY 1,2,3
ON CONFLICT (principal, def, state) DO UPDATE SET n = cnt.n + excluded.n;

-- Link cap. l(src, typ, tgt): record 0 has 10,000 A links; only targets
-- 9001..9003 have a B link. True answer: 3.
-- SP-2's shape returns 0:
SELECT count(*) FROM (SELECT l2.tgt FROM
   (SELECT tgt FROM l WHERE src = 0 AND typ = 'A' LIMIT 1001) l1
   JOIN l l2 ON l2.src = l1.tgt AND l2.typ = 'B' LIMIT 1001) w;
-- Corrected; returns too_many = true:
WITH a AS MATERIALIZED (SELECT tgt FROM l WHERE src = 0 AND typ = 'A' LIMIT 1001),
     b AS MATERIALIZED (SELECT l2.tgt FROM a JOIN l l2
                          ON l2.src = a.tgt AND l2.typ = 'B' LIMIT 1001)
SELECT (SELECT count(*) FROM a) > 1000 OR (SELECT count(*) FROM b) > 1000 AS too_many,
       (SELECT count(DISTINCT tgt) FROM b) AS n;
```

</details>

Solution Architect, this is my round 1 reply. If the amendment takes these changes, I don't need a second round.

POSITION: CONCERN: break ties by hash, check the cap at each level, filter hidden links before the cap, and lock the cursor after the record.

RESULT: DONE
