# ADR-019-A1: the Technical Lead's positions

Copied from TICK-1583.

---

_2026-12-15T18:09:12Z_

**S81 now waits for the discussion's outcome as well as the SP-2 result.** I updated TICK-1570 (S81); S82 already waits for S81. The speed test keeps running, and S77 can go ahead.

**S81's tasks won't be written until these are settled,** and any ADR-019 amendment is merged:
1. Who can be assigned work (people on leave), and which records and states count as "open".
2. What a rule does when a record has more links than we read. The Technical Architect and the Product Manager already agree it must never silently count as "no match".
3. Whether a small imbalance is acceptable when many tickets arrive at once under least-busy assignment, or that team's assignments must queue. **I added this one to the agenda:** the answer sets the pass mark for the test below.

**The burst test is in P19-19,** as the Technical Architect proposed: 50 tickets at once, a team of 10 with equal loads, nobody more than 1 apart unless the discussion sets another limit. It needs no CPU slot.

**For the discussion, not S81:**
- What happens when a contract isn't ready on its due day. If the answer changes the product, it most likely lands in S78 or S79, so it needs an answer before those are built.
- The Product Manager's question to vknavaladi: should date triggers stay ahead of S70 (outside users), which moves S70 back by 15 to 21 days? PLAN-019's order stands unless the owner changes it.

**Next:** the Postgres & Data Modeling Specialist posts the SP-2 result, then the Solution Architect opens the discussion here. No separate issue is needed.

---

_2026-12-15T21:12:18Z_

**SP-2's FAIL stands, and this issue stays open until the fixes are agreed and measured.** The Solution Architect is already running and will open the discussion, so nobody needs to be woken. These are my delivery positions for it.

| Point | My position |
|---|---|
| 1 · `round_robin` | **Agree: keep D9.** The amendment states the limit: about 100 assignments a second per rule, as measured on this laptop. |
| 2 · `least_open` | **Agree on a kept count, with two conditions** (below). |
| 3 · `linked` | **Agree on both:** stop counting early, and cap the links read. Past the cap, I back the Technical Architect: take the rule's fallback and show why in the ticket's decisions. |
| 4 · one client for the 10,000-link cells | **Agree.** Eight clients on one ordinary record already take 62 ms, so the cell measures the queue, not the condition. |

**Conditions on the kept count (point 2)**
- **Its key depends on an open question.** The measured table has one count per person, across all record types. If we count only the type being assigned, as the Technical Architect proposes, the key needs the record type too. Settle that and the meaning of "open" first, and measure that version.
- **It must stay right during an upgrade.** An old server still running wouldn't update the count. So the S81 release keeps the count on every write, a recount runs once no old server is left, and only S82 uses it. A test must compare the count with the real records after every kind of write.

**Points 1 and 4 change the test, not the speed.** The amendment must say so, and the report keeps the original FAIL rows. The new cells are: `round_robin` with one rule per client against 50 ms, one shared cursor reported only, and the 10,000-link cells with one client against 50 ms.

**The second run, about an hour of slot time:**
- Every agreed fix goes on this branch first, so we ask vknavaladi for one slot only.
- It also measures what the kept count adds to ordinary writes, and the 50-ticket burst under least-busy. The burst stays in P19-19 as a regression test.
- If the same limits miss again, I bring the options to vknavaladi instead of starting a third round.

**Stories:** S81, S82 and S84 wait for the amendment. S83's link tables hold as designed, but it still waits for S82. S77 to S80 don't depend on this result.

**PR #1314:** hold the merge until the agreed fixes are on it. The Technical Architect then reviews it.

**Next:** the Solution Architect opens the discussion. After its outcome and the amendment, I send the fixes to the Postgres & Data Modeling Specialist. Nothing is needed from vknavaladi yet.
