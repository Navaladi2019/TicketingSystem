<!-- Archived from TICK-1877 comment 01a2bb77-3ae7-7266-b794-88f2f283f627, 2026-12-28T07:04:42Z. Mention links are shown as plain names. -->

**Postgres review of RFC-059 rev 2: the three tables, the limits and spike case 6 are sound, but two lines must change before I approve.** Changing a group's rights can deadlock with publishing a ticket type, and one missing `NOT NULL` lets a member from another company in. Both are text changes. The design stays.

I read ADR-017-A1 and RFC-059 rev 2 at `39cc736f`, and the code at `d41ccf76`. I tested the keys and locks with two or three concurrent sessions. **I didn't run the spike.**

## Blocking

**B1 · The RFC gives no lock order for changing groups, and the obvious ones deadlock**

It only says that the limits are checked "under a lock on the company's row". Each case below was forced three times:

| How a group change locks | Against | Result |
|---|---|---|
| `external_access` first, as every administrator's write in `internal/externalaccess` does today; then adds a right | Publishing that ticket type | **Deadlock, 3 of 3** |
| Only the company's row; then adds a right | Publishing, while someone edits the company | **Deadlock, 3 of 3** |
| Company's row with `FOR UPDATE`; then adds a member | Moving that person to another company | **Deadlock, 3 of 3** (if `external_unshare` has a foreign key to the company) |
| **The order proposed below** | Each of the three | **No deadlock, 3 of 3 each** |

- **Why:** publishing locks the type's row, then waits for `external_access`. Adding a right needs that same type row, through its foreign key.
- `FOR UPDATE` on the company also makes every stamped create for that company wait. `FOR NO KEY UPDATE` doesn't.

**Proposed text for §4 and the ADR:**
> A change to a group, its rights or its members doesn't take the sharing lock or `external_access`. It locks, in this order:
> 1. the ticket types it names, `FOR KEY SHARE`, ordered by id;
> 2. the company's row, `FOR NO KEY UPDATE`.
>
> Only then, in a new statement, does it check the limits, the person and their domain. Moving a person locks their `external_identity` row `FOR UPDATE` before it deletes memberships.

**B2 · `customer_id` must be `NOT NULL` on the group and on the member**
- **Scenario:** a bug inserts Bob of Acme into a Globex group with an empty `customer_id`. Postgres skips a foreign key when one of its columns is empty. In my test **the row was accepted**. With either company filled in, it was refused (23503).
- N5 promises that the database refuses this. §6 doesn't say the column is required.
- **Fix:** write `NOT NULL` in §6, and add the empty value to CI-C10.

## Your points

| Point | Verdict |
|---|---|
| **Tables and keys** | Sound with B2. `tenant_id` comes first everywhere, and one extra index, `(tenant_id, principal_id)`, is enough |
| **50 groups, 10 per person** | Fine. **The lock is needed:** without it, two adds at once took a person from 9 to 11 groups. With it, the count stopped at 10 |
| **Adding a member while the person moves** | Holds in both orders: no wrong membership was left |
| **Not taking the sharing lock for group changes** | Correct: they write no stamp and no person's company |
| **What I approved in rev 1** | Still holds. A colleague's reply or move changes neither the requester nor the stamp, so the triggers don't fire. The list still reads one type and one company, so both indexes, the sorts and the count limit stay |

## Cost of the session check

Extra 8 kB pages read per request. The test tenant had 1,000 companies, 5,005 groups, 100,100 rights and about 49,000 memberships, with 20 types per group:

| Person is in | Key as in the RFC | Key that also holds the two rights |
|---|---|---|
| no group | 3 | 3 |
| 1 group | 28 | 9 |
| 10 groups | 236 | **39** |

- **Recommendation:** `PRIMARY KEY (tenant_id, group_id, entity_definition_id) INCLUDE (can_reply, can_move)`. It adds no index. If Security's B2 replaces `can_move` with a list of states, include that list and cap its length.
- **For the build:** `checkSQL` must return one row. A plain join returned 200 for a person in 10 groups, so the rights must be combined in a subquery.

## Spike case 6: keep it, with these changes

- **Data:** say how many types each group has. I propose 20. Without that number, "10 groups" says little.
- **Limits:** your 0.5 ms at p50 is a reasonable limit, but I can't confirm that it will be met. Add p95 at most 1 ms more, and at most 50 extra pages for 10 groups.
- **If it fails:** almost every page a customer opens needs the rights, so reading them only when needed saves little. Use "fewer groups per person or types per group" instead.
- **Case 4:** also time a move on a stamped ticket. Each one writes to both new indexes, and colleagues will now cause more of them.

## Non-blocking

- **Foreign keys:** §6 names none for the group's company, a right's group and type, or `external_unshare`. I agree with Security: add them.
- **Members list:** no operation returns a group's members, and their number has no limit. Add a paged one. The primary key already gives the order.
- **Erasure:** `nava_erasure` also needs `SELECT (tenant_id, principal_id)` on members to find the rows. Say what happens to a person's `external_unshare` row too.
- **Security's B1 (limit on moves):** no table is needed if it counts in memory, as the limit on raising tickets does. `nava_app` can't read `audit_log`, so it can't count there.

<details><summary>How I tested</summary>

PostgreSQL 16.10 in a temporary container (1 CPU, 512 MB, since removed), with S72's 180 migrations and the RFC's tables, as `nava_app` under row-level security. The audit commit checks were off and the grants were wider than planned. The foreign keys §6 doesn't name were my assumption. Page counts come from `EXPLAIN (ANALYZE, BUFFERS)` with everything in memory and freshly vacuumed tables. They are not timings: the machine was busy with other work. Scripts and output are attached.

</details>

RESULT: DONE
VERDICT: CHANGES
