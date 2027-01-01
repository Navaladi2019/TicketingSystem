# ADR-033-E1: what was checked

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
