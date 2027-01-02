# ADR-033-E1: what was checked

## First version (2027-01-01)

[`purge_read_policy.sql`](purge_read_policy.sql.md) was run with `psql` as superuser on a throwaway PostgreSQL 16.10 (image `postgres:16.10`, local connections trusted, which case 10 needs) on 2027-01-01; [output](purge_read_policy.txt.md). The tables are simplified. Correctness only; no speed was measured, and no file store took part.

| Case | Question | Result |
|---|---|---|
| 1 | Can purge see every file row, and only three columns of every tenant? | Yes. Any other column is an error |
| 2 | Does a delete without any filter touch a held or closing tenant? | No: only the open tenant's `doomed` row goes |
| 3 | 1,001 `doomed` rows of a held tenant, and a batch of 1,000 that doesn't leave them out | 0 rows deleted. The other tenant's file waits |
| 4 | The same with the tenant rule in the query | The other tenant's file is cleaned |
| 5 | The policy on `tenants` is missing | The rule "the tenant is allowed" finds 0 candidates. "The tenant isn't on hold" finds all 1,003, the held tenant's too |
| 6, 7 | The read policy on `file_objects` is missing | 0 rows and no error. `nava_purge` can see in `pg_policies` that it is gone |
| 8 | The read policy exists but shows only open tenants without a hold | The held and the closing tenant look empty. **That the policy exists isn't enough; its condition must be `true`** |
| 9 | The right is missing | An error |
| 10 | Can the policy change while a transaction that has read the table is open? | No: the change waits |

## After the reviews (2027-01-02)

[`review_rules.sql`](review_rules.sql.md), same set-up, on a container limited to 1 CPU; [output](review_rules.txt.md). Cases B, C, D and E repeat what the Postgres & Data Modeling Specialist and the Security & Multi-Tenancy Reviewer found, now with the revised rule. Their own scripts are attached to their reviews on TICK-2040.

| Case | Question | Result |
|---|---|---|
| A | Does the revised check let `reconcile` go on when all is as designed? | Yes |
| B1 | The policy is narrowed after the transaction's first query, `READ COMMITTED` | A tenant is missing, and the check stops |
| B2 | The same under `REPEATABLE READ` | A tenant is missing and `pg_policies` still says `true`. Only the isolation level stops it |
| C | The rows are read with `FOR SHARE` | The held tenant is missing, although the read policy is `true` |
| D | A restrictive policy for `nava_purge`, for a role it belongs to, or for `PUBLIC`; the read policy dropped | The check stops each time |
| E | An upload of 23:59 fails at 00:10, with and without the old day's other rows | No new id both times, and the next `PUT` is a 404 |
| E | 20 failures on the same day, for a file of 1 byte and an empty one | 9 new ids each, so 10 attempts |
| F | 100,000 `doomed` rows of a held tenant and one of another | By age, all 100,001 are read (723 pages). By tenant with the new index, only the one (2,005 pages for 1,000 tenants) |

Case E runs the rule as a database function with the times passed in; the real code isn't written. Case F counts rows and pages, not time.
