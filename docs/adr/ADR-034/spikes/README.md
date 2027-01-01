# Checks behind ADR-034

All were functional, on 2027-01-01. No timings, no load.

| Folder | Question | Answer |
|---|---|---|
| [`arrow-guard/`](arrow-guard/) | Does the database refuse a move that skipped the check, without disturbing other saves? | Yes, in all 11 cases: limited, closed and approval-free arrows, saves that keep the state, and the wrong tenant. Simplified tables. **It uses the table from rev 0;** the table in RFC-070 rev 1 replaces it |
| [`postgres/`](postgres/) | Do the column, table and trigger work on the real schema (222 migrations, 20,000 tickets), also with two sessions at once? | Yes. The column rewrites nothing, and a closed arrow holds at once. It found that a proof could be used twice, which D4 fixes, and that a save may finish under the old rule (R9). ADR-032's check wasn't in that trigger |
| [`ux-layout/`](ux-layout/) | Can the workflow builder's layout code draw a loop? | Boxes don't overlap, but all 6 lines that go back ran through boxes (`sample-loop-today.png`, `ten-states-today.png`). With a rough fix 5 of 6 were clean (`ten-states-other-route.png`) |

**To run**

- `arrow-guard`: start `postgres:16.10` and load `arrow-guard.sql` as `postgres`.
- `postgres`: start `postgres:16.10` as a container named `rfc070-pg`, apply all migrations of `main` `7147b40e` to the database `nava`, load `checks.sql`, then run `races.sh` on the host. Its author ran it; I didn't repeat it. The output is summarised in [the review](../critique/postgres-round1.md).
- `ux-layout`: pictures only. The method is in [the review](../critique/ux-round1.md).

**Not checked:** the order of publishing in D13, the real pipeline, Temporal, and the time added to a state change.
