<!-- Archived from TICK-1877 comment 01a2b7f1-5408-7a97-8fef-4b2db80afe92, 2026-12-27T14:39:35Z. Mention links are shown as plain names. -->

**Postgres review of RFC-059, round 1: storing the company on the ticket and reading two branches is right, but one index isn't enough and the spike would test the wrong data.** Five blocking items, all fixable in the text.

I read `main` at `f9db7ace` and the S72 branch at `d41ccf76`. I ran nothing. Times marked "about" are calculated from one measured plan: 144 ms to read and discard 22,950 rows, so about 6.3 µs a row (`docs/data/records-list-indexes.md`, P3-36d: 800,000 tickets, PostgreSQL 16.10, warm cache, i7-1260P laptop with Docker).

## Your two questions

| Question | Answer |
|---|---|
| **2. Is the clear-only trigger enough?** | **No.** I agree with Security's B2, and the cost is small. See B1. |
| **3. Query, index, limits?** | **Query:** right for the default order, not for every sort (B3) or count (B4). **Index:** two are needed (B2). **Limits:** 50 and 150 ms are fine; the 10% and the data need changing (B5). |

## Blocking

**B1 · The database must check the company on create and when the requester changes**
- **Failing case:** code without this feature changes the requester of a stamped ticket. `updateSet` in `store.go` never touches the new column, so the old company's manager keeps access.
- **Fix:** one `BEFORE` trigger on `records`:
  - **Create, only if stamped:** refuse unless the requester has an identity in that company.
  - **Requester changed, only if stamped:** clear the stamp if the new requester isn't in that company.
  - **Any other change to the stamp:** refuse, except to empty.
- **Cost:** one lookup on `external_identity_principal (tenant_id, principal_id)` per stamped create. Other tickets pay only the trigger's `WHEN` test.
- §6's manual check for stale stamps after a rollback can then go.
- The write code must still clear the stamp itself, so the audit entry shows it. The trigger is the safety net.

**B2 · One index fails the RFC's own case 3, so add the state index now**
- **Failing case:** a company with 200,000 tickets and a rule on a state that 1 in 1,000 of them has. A page of 50 reads about 51,000 rows, **about 320 ms** against a limit of 150. The count reads all 200,000, **about 1.3 s**.
- **Fix:** two partial indexes, the same pair staff groups already have:
  - `(tenant_id, entity_definition_id, shared_customer_id, updated_at DESC, id DESC)`
  - `(tenant_id, entity_definition_id, shared_customer_id, state DESC, updated_at DESC, id DESC)`
  - both `WHERE shared_customer_id IS NOT NULL`
- **Why both:** without the first, the default list sorts all 200,000 rows. With both, the worst state share is about 1.6%, at about 20 ms.
- **Cost:** about 95 MB for 500,000 stamped tickets, and two more index entries per write of a stamped ticket. Unstamped tickets add none.

**B3 · Sorting by creation date has no usable index**
- **Failing case:** `sort=created_at`, oldest first. Stamped tickets are always newer than the switch-on date, so the scan first passes every older ticket: 500,000 of them take **about 3 s**. The planner assumes stamped tickets are spread evenly, so it is likely to choose this scan.
- **Fix:** when the company branch is in the list, allow only `updated_at` and `state`, in both directions. Any other sort is a 400. `view=mine` keeps every sort.
- If the product needs creation date here, that is a third index of about 45 MB.

**B4 · The count has no time limit**
- **Failing case:** a rule on an assigned group that few of the company's tickets match. Neither index helps, so the count reads all 200,000 rows, about 1.3 s. Today the 170 ms limit (`CountBudget`) applies only to lists filtered on an indexed custom field (`records_list.go:643`).
- **Fix:** set `BudgetCount` whenever the company branch is present. The total then shows as unknown, which the API already supports. The page itself can still be slow for such a rule; record that as a risk.

**B5 · Change the spike before asking for the CPU slot**
- **Data:** create the 500,000 stamped tickets **after** the unstamped ones. Spread evenly, they hide B3.
- **Planner statistic:** add one on `(entity_definition_id, shared_customer_id)`. `IS NOT NULL AND = K` counts the empty share twice. That made a staff group look 20 times too small in TICK-1292, and the planner chose a slow plan.
- **Case 4 can't be decided as written:** in earlier insert runs, p95 varied from 11 to 38 ms with the same indexes. Measure the write-ahead log (WAL) instead.

| # | Case | Passes if |
|---|---|---|
| 1 | Companies with 200,000, 10,000 and 100 tickets; default order; pages 1 and 20; count | Page and count p95 ≤ 50 ms each. No sort inside a branch for the 200,000 company. Page ≤ 1,000 buffers, count ≤ 2,500. Row estimate within 10 times |
| 2 | 200,000 company: `sort=state` and `sort=updated_at`, both directions; state filter matching 50%, 1.6% and 0.1% | p95 ≤ 50 ms |
| 3 | A state rule matching 1 in 1,000, and a group rule matching 1 in 1,000 | State: page and count ≤ 150 ms. Group: count stops at 170 ms; page time is recorded, not judged |
| 4 | Creating stamped and unstamped tickets, before and after | From `EXPLAIN (ANALYZE, WAL)`, without full-page images: stamped at most 700 bytes more, unstamped at most 2% more. p50 at most 1 ms higher |
| 5 | Case 1 with 20 readers at once | p95 ≤ 150 ms |

The buffer and WAL limits are my proposals. If case 1 fails, the RFC's fallback stands: `view` becomes required.

## Non-blocking

- **Bulk creates** must look up the requesters' companies in one query, not one per ticket.
- **Unsharing a person's old tickets** (Security's B3) can use `records_list_requester`, one ticket type at a time. Do it in batches, because each ticket needs an audit entry.
- **Foreign key on `records`:** add it in the same statement as the column. Checking it later proves nothing here, because row-level security hides the rows from the migration role (`fk-validate-force-rls.md`).
- **Unique key on `external_identity`:** build it online before the manager table refers to it. If Security's one-identity-per-person rule is adopted, the manager key still needs `customer_id` in a unique key.

## Confirmed by reading

- **The two branches never overlap,** and `store.List` already gives each its own order and limit before merging, so page 20 should cost about the same as page 1.
- **Every new index and key starts with `tenant_id`.**
- **Adding the column rewrites nothing,** and the session check needs only one more primary-key lookup.

**What would change my mind:** B2 falls if tenants' rules and customers' filters can't use state. B3 falls if the portal never offers that sort and the API refuses it.

RESULT: DONE
VERDICT: CHANGES
