# Postgres & Data Modeling Specialist, round 1

> Copied from TICK-478, comment `01a2b197-71ec-7792-bf62-130d41eee363`, 2026-12-26. The RFC was numbered RFC-053 then; it is RFC-055 now, and ADR-027 became ADR-030.

## Critique, round 1: Postgres & Data Modeling

**PostgreSQL as the scheduler, one row per delivery and a partial index on the due time are the right design. Three points must change before the first release (R1).**

**Your question: could a bad digest speed result change R1's tables? No, but two related things could:**

| What | Can it change R1? | When to settle it |
|---|---|---|
| Digest **speed** | No. The batch table is new in R2 | Any time before R2 |
| Digest **shape**: what one digest mail is in the delivery table | **Yes** (B1) | Now, on paper |
| Speed of **claiming due mail** | **Yes**: the index, perhaps one more table, and D3 itself if it fails badly | **Before R1's scheduler is built** |

So the test does have to run before R1, because of claiming. The digest part can share the same CPU slot.

I checked the points below on PostgreSQL 16.10 for correctness and pages read, with no timings. Scripts and output are attached.

### Blocking

**B1 · A digest mail has no place in R1's delivery table.**
- **Problem:** D8 and P4 define a delivery as one event, one person, one channel. A digest mail covers many events. If R1 uses event, person and channel as the row's identity, R2 must either change the primary key in every buyer's database or build a second sending path with its own leases and "sending once" states.
- **Fix:** give a delivery its own id. Leases, logs and `Message-ID` use that id. "One per notification and channel" becomes a separate unique rule. R2 then adds a digest as another kind of delivery, plus a table of its items, without rebuilding anything. Reword P4 to allow for digests.

**B2 · The lease must outlast the 10-minute wait for the mail server.**
- **Problem:** section 5 allows 10 minutes for the last reply but gives no lease length. With a 30 s lease, as in `internal/relay`, a reply after 2 minutes comes too late: the row is already `unknown`. For a topic set to `resend`, a second worker has already sent the mail again.
- **Fix:** use a short lease while `claimed`. Saving `committing` extends it past the 10 minutes, and only succeeds if the worker still holds an unexpired lease. If it changes 0 rows, the worker must not end the message. When a lease runs out, `claimed` goes back to `waiting` and `committing` becomes `unknown`.

**B3 · The scheduler role can't do what section 5 asks of it.**
- **Problem:** D4 lets it see only ids, times and states. The diagram has it skip muted or already read messages straight from `waiting`, which needs preferences and the read mark.
- **Fix:** the scheduler role only claims, expires and handles lapsed leases. The worker then sets application and tenant from the claimed row, and checks, sends and finishes under the normal tenant policy. `skipped` therefore follows `claimed`.
- **For whoever writes the policies:** if the scheduler role may read only unfinished rows, PostgreSQL refuses its update that finishes one (`new row violates row-level security policy`). `expired` and `unknown` need a policy that allows for this. Finishing as the tenant role worked.

### Q5: the due index

**Yes to one row per delivery with a partial index, but the index must start with application and tenant:** `(app_id, tenant_id, due_at, id) WHERE finished_at IS NULL`.

| Check | Result |
|---|---|
| Index on due time only; one tenant has 10,000 due mails, another has 1 | The first 100 rows all belong to the large tenant. CI-N9 would fail |
| Index by tenant, 2 rows per tenant per round | Both tenants get their turn |
| **Its cost:** 2,000 more tenants with one mail each, due tomorrow | **8,032 pages per poll, against 21 without them,** for the same 3 rows |
| Condition on `finished_at` instead of a list of states | 250 of 250 state-only updates left the indexes alone, against 0 of 250. An update that also moves `due_at` (claim, B2's extension) still writes to them |

The third row is the risk. Each poll costs about 4 pages for every tenant with *anything* waiting, even if nothing is due. That is harmless for an install with few tenants, but not for a host with thousands. "Email only if still unread" creates this in R1, before any digest exists. The fallback is a small table with each tenant's next due time.

### Q5: the batch row

**Almost insert only: write it once to open and once to close.** Adding an event should take a shared lock (`SELECT … FOR SHARE`) instead of the update in section 4.

| Second event for the same person while the first is still being saved | Result |
|---|---|
| Section 4's update | Waits (hit the 500 ms lock limit) |
| Shared lock | Doesn't wait. Closing still waits for both, and reads both |

This removes section 4's "weak spot" without a new table shape. An add that finds no open batch opens a new one. Not verified: whether a steady stream of adds can hold up closing.

### Non-blocking

| # | Point |
|---|---|
| N1 | **Sort the people in a handover by id before inserting.** The same event sent twice at once, with people in opposite order, gave `deadlock detected`. Sorted, both succeeded. Add it to CI-N5; R2's adds need the same rule |
| N2 | **Put the text in its own table with an expiry time.** Expiry is then a delete, and the 90-day rows stay small. Emptying a column leaves old row versions behind until vacuum |
| N3 | **Growth:** 544 bytes per notification with one channel and 799 with two, indexes included, text and inbox index not. At 100,000 notifications a day for 90 days, that is about 4.9 GB or 7.2 GB |
| N4 | **Don't partition in R1.** A partitioned table can only enforce D8's unique rule if the key includes the partition column. Delete in small batches. Look again if the spike shows deletes can't keep up |
| N5 | **Security's B2 (`app_id` in every row) is fine for indexes** if internal ids are numbers and the host's ids are stored once as text. Three UUIDs would add 24 bytes to each entry of a three-id key |
| N6 | **A missing tenant should raise an error, not return 0 rows.** Both attached checks use `current_setting(…, true)`, which hides the mistake. Token lookup is the exception |
| N7 | D2 says PostgreSQL 16 or later, so CI must run on 16 and on the newest supported version |

**Smallest R1 index set:**

| Table | Indexes |
|---|---|
| Delivery | Primary key; unique (notification, channel); due index |
| Notification | Primary key; unique (event, person); (person, newest first) for the inbox and for erasing a person; (subject) for recall; a small time index for the 90-day delete |
| Text | Primary key; expiry time |

All except the two purge indexes start with application and tenant.

### `verify-by-spike`: one CPU slot, before R1's scheduler is built

Label: `Design spike`. **Request: 4 cores, at most 2 hours,** with the final policies from Security's B2 and B3.

| Part | Data | Measures | Could change |
|---|---|---|---|
| **1. Claiming (R1)** | 9 million finished deliveries and 1 million waiting; 10, 1,000 and 10,000 tenants, one of them with half the rows; 1, 4 and 8 workers | Poll time and pages, mails claimed per second, index growth over 30 minutes; tenant index against next-due table | R1's index or tables; D3 |
| **2. Inbox and deletes (R1)** | Same data | Inbox page, unread count, erasing one person, 90-day delete while sending | R1's indexes; N4 |
| **3. Digest (R2)** | 100,000 open batches; 1 to 50 events per second for one person | Lock wait for update against shared lock; delay in closing | R2 only |

**The RFC sets no target, so the spike can't fail yet.** I propose these for the revision:
- A poll takes at most 50 ms (95th percentile) with 10,000 tenants waiting.
- 100 mails per second are claimed and finished, without the mail server.
- An inbox page takes at most 50 ms (95th percentile).

### Confirmed

- Claiming across tenants under forced RLS works with a policy for one role. No `BYPASSRLS` or definer function is needed, and the plan uses the index.
- The lease counter is the right protection against a worker that lost its claim.
- Closing a digest in two statements is correct, also with the shared lock.

VERDICT: CHANGES (B1 to B3)

RESULT: DONE
