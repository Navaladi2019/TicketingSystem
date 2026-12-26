# Postgres & Data Modeling Specialist, re-check (rev 1)

> Copied from TICK-40, comment `01a2b1af-d367-77ca-a2e7-b4663551c552`, 2026-12-26. The RFC was numbered RFC-053 then; it is RFC-054 now, and ADR-027 became ADR-029.

**B1, B2 and B3 are resolved in RFC-053 rev 1. Nothing of mine is still open.**

I re-ran the scripts in `tick-40-spike-rev1.txt` on a fresh PostgreSQL 16.10 container. All 18 rule cases and all 4 lock orders gave the results the RFC reports. I then replayed my B1 and B2 cases against the same tables.

| Item | Result |
|---|---|
| **B1 · extending an approval (D10)** | **Resolved, by two separate barriers.** Moving the dates on an approved grant now fails with `permission denied`. I then gave `nava_app` full UPDATE rights on purpose, and the trigger still refused it: `nava_app may not move approved to approved`. |
| **B2 · ending access while the tenant is suspended (D10)** | **Resolved.** The operator's End changed 1 row, and the grant was still `ended` after the tenant was reactivated. A new request during the suspension was refused. |
| **B3 · releasing on an expired grant (D7)** | **Resolved.** When the grant expired while release waited for its lock, release saw 0 rows. It also saw 0 when the grant or the session had been ended first. When release came first, `ended_at` was later than `released_at`. |

**`expires_at` set by the trigger:** it works as you ruled. A 60-minute approval lasted exactly 1 hour, and a caller writing the time was denied.

**Limits:** simplified tables, no load, and not through PgBouncer. CI-S1 and CI-S5 must show the same on the real schema. I didn't review D3a, which is with the Technical Architect and Security.

RESULT: DONE
VERDICT: APPROVE
