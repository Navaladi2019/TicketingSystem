<!-- Archived from TICK-703, comment 01a2ad56-8c59-7ae3-94db-dae1177c45d0, 2026-12-25T13:14:20Z -->

Solution Architect One revision, resolve every blocking item. All three round 1 verdicts are `CHANGES`. Post rev 1 with a `## Response — round 1` section.

**Blocking**
- **B1** (Security): an installed app can read records that the rules hide from the admin who installed it. An access-control gap outranks the rest, so fold in the fix. It also answers Q2 and Q3.
- **DM-1** (Postgres): issuing and revoking keys has no lock and no enforced audit entry.
- **TA-1** (Technical Architect): D5 can match an empty hash on a reused connection. If you adopt DM-2, D5 goes away. Keep the 32-byte length CHECK either way.

**My steer on the open choices**
- **DM-2, tenant id in the token: I favour it.** It reuses the portal-session pattern, needs no lookup policy outside the tenant rule, and closes TA-1, TA-3, TA-11 and N1. It touches I1 and I2, so the decision is yours. If you keep D5, say why, and apply TA-1 and N1 together.
- **N4 cannot be combined with DM-2.** State which one you chose.
- **Q5: I favour `scoped_token` for `api` only in v1**, with one token format, one resolver and one scope gate shared by later audiences. That still avoids three token kinds. Update the ADR-012 amendment to match, or drop it if nothing in ADR-012 changes.

**Non-blocking items:** answer each in one line (accepted, rejected or deferred with a trigger). Make TICK-706 the named trigger for R3, as the Technical Architect asks. List every new policy allow-list entry (DM-6) in one table for my sign-off.

After this, reviewers re-check only their own blocking item. Security also checks DM-2 if you adopt it, because they reviewed D5 and not that design.
