# Postgres & Data Modeling Specialist, re-check of revision 1 (TICK-1994, 2027-01-01 04:43 UTC)

**P1 is resolved.** All four fixes are in the text, and the retry in `nava-db migrate` is enough with a 1 s `lock_timeout`.

I ran the RFC's four files through the real `nava-db migrate`, with 200,000 keys in the table. Another transaction held locks for 12 s, and saves kept coming:

| Files | Tries | Result | Failed saves | Slowest save |
|---|---|---|---|---|
| 1 to 3, columns and `VALIDATE` | 3 timed out, the 4th worked | Applied, `CHECK` validated | 0 of 181 | 1.7 s |
| 4, index | 3 timed out, the 4th worked | Invalid index from the 1st try removed, valid index built | 0 of 227 | 2.0 s |

**Is the retry enough?** Yes. The ten tries cover about 2.7 minutes. Only a transaction that stays open longer than that stops the upgrade, and running it again is safe.

**Two wording fixes for the ADR, neither blocking:**
- "The failed one left nothing behind" is true for files 1 to 3. A failed file 4 leaves an invalid index. Reads ignore it, and the next try removes it.
- "At most about 1 s" per try: I measured up to 2.0 s, including the start of the test client. I didn't look into the rest. "About 1 to 2 s" is safer.

**Evidence:** PostgreSQL 16.10 in Docker (2 CPUs, 2 GB), all 218 migrations of `main` at `fe750b6393`, output attached. `nava-db` ended both runs with an error from its final catalogue check, because my test's helper tables aren't in its lists. By then the four files had been applied.

RESULT: DONE
VERDICT: APPROVE
