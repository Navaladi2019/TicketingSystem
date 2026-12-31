# `rfc064_pg_fixes.txt`

````text
PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit

== PROPOSED FIXES
F1    no policy on tenants: place -> 42501 tenant was suspended
F1    with it -> UPDATE 1
F2    no policy on principals: confirm -> 42501 a member is not visible
F2    with it -> UPDATE 1
F3    admins group gone: place -> 42501 administrators group not visible
F4    Keycloak change 7 days late: X approves -> 42501 admin_restore_wait | second restore beside it -> 23505 duplicate key value violates unique constraint "admin_restore_one"
F4    6 d 23 h after written_at -> 42501 admin_restore_wait
F4    7 d 1 h after -> UPDATE 1
F5    sync overlapping the confirm: X approves -> 42501 admin_restore_wait
F5    listed administrator approves during the notice -> UPDATE 1
F6    repeat: second restore opened 1 day after the first was placed ('INSERT 0 1', 'UPDATE 1') ; X (listed in the second, new in the first) approves -> 42501 admin_restore_wait
F7    two-person rule in effect, switched off before filing: before False | during the notice True
F8    filing first closes an expired row, same transaction -> UPDATE 1 INSERT 0 1 [('stopped',), ('filed',)]
````
