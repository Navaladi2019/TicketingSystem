# Spikes behind ADR-031

All were functional, on 2026-12-31 and 2027-01-01, in throwaway containers. No load was involved. Scripts and outputs are kept inside Markdown files; copy the block to run one.

| File | Question | Answer |
|---|---|---|
| [`solution-architect/adr031_rules.sql`](solution-architect/adr031_rules.sql.md), [output](solution-architect/adr031_rules.txt.md) | **The rules as decided.** Do they hold, with one connection per role? | Yes: 28 cases (P1 to P28), PostgreSQL 16.10, simplified tables, shifted clock. Refusals named in a case's title show as `ERROR` |
| [`real_schema.py`](solution-architect/real_schema.py.md) with [`cases.py`](solution-architect/real_schema_cases.py.md), [output](solution-architect/real_schema.txt.md) | Do the same rules hold on our real tables? The Postgres specialist's scripts, run again on the corrected rules, with three cases added (R4b, R4c, W7) | Yes, on every migration of `main` at `8d52bad05c1`, PostgreSQL 16.10. `support_grant` is a stand-in table, and `nava_directory` a role made for the test |
| [`sp064_sessions.py`](solution-architect/sp064_sessions.py.md), [`sp064_roles.py`](solution-architect/sp064_roles.py.md), [output](solution-architect/sp064_sessions.txt.md) | Can `nava-groupsync` see in Keycloak that a person is working, with the rights it has? | Yes, Keycloak 26.8.1. The right `view-users` is enough. A session disappears at sign-out, and one made with `offline_access` isn't listed |
| [`postgres/rfc064_rev1_pg.txt`](postgres/rfc064_rev1_pg.txt.md) | Does rev 1 hold on the real schema? | Yes, except that staff couldn't stop a restore (Q1). Corrected in `adr031_rules.sql` |
| [`security/rfc064_security_rev1.sql`](security/rfc064_security_rev1.sql.md), [output](security/rfc064_security_rev1.txt.md) | Do the two attacks still work on rev 1? | No (T1 to T4). T5 found the stuck restore, T7 the check that didn't fail closed. The final rules answer both (P25, P28) |
| [`postgres/rfc064_pg.py`](postgres/rfc064_pg.py.md), [output](postgres/rfc064_pg.txt.md); [`rfc064_pg_fixes.py`](postgres/rfc064_pg_fixes.py.md), [output](postgres/rfc064_pg_fixes.txt.md); [`security/rfc064_security.sql`](security/rfc064_security.sql.md), [output](security/rfc064_security.txt.md) | Does the first draft (rev 0) hold? | No. Five blocking points, all settled in rev 1 |
