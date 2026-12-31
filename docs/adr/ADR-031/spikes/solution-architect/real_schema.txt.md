# `real_schema.txt`

````text
PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit

-- Stop, and filing for a suspended tenant
Q1   nava_app on its own connection -> UPDATE 1 [('stopped', 'objection', False)]
Q2   one session, group sync closes a row first -> UPDATE 1 then nava_app stops -> UPDATE 1 [('stopped', 'objection', False)]
Q3   the same again -> UPDATE 1 [('stopped', 'objection', False)]
Q4   suspended tenant: file -> 42501 tenant not active or not visible | confirm -> UPDATE 0

-- B1: rights and policies 
R1   file, confirm, seen, agree -> INSERT 0 1 UPDATE 1 UPDATE 1 UPDATE 1
R1   place -> UPDATE 1
R2   staff press Stop -> UPDATE 1 [('stopped', 'objection', False)]
R3   without d_ten on tenants: [('file', '42501 tenant not active or not visible'), ('confirm', '42501 tenant not visible')]
R3   without d_dom on tenant_email_domain: [('file', '42501 foreign domain'), ('confirm', 'UPDATE 1')]
R3   without d_ag on tenant_admin_group: [('file', '42501 administrators group not visible'), ('confirm', '42501 administrators group not visible')]
R3   without d_gm on group_members: [('file', 'INSERT 0 1'), ('confirm', 'UPDATE 1')]
R3   without d_pr on principals: [('file', '42501 a member is not visible'), ('confirm', '42501 a member is not visible')]
R3   without g_ten on tenants: [('seen', '42501 tenant not visible'), ('place', '42501 tenant not visible'), ('admin_since', '42501 tenant not visible')]
R4   no policy on principals, EMPTY administrators group, a colleague exists: confirm -> ('INSERT 0 1', 'UPDATE 1') needs_agreement False
R4   ... placing without an agreement -> 42501 no colleague agreed
R4b  policies of group sync on principals -> ['principals_update', 'principals_groupsync_select', 'principals_insert']
R4b  neither role sees principals, empty group, a colleague exists: placing -> 42501 the candidate is not visible or not enabled
R4c  group sync cannot see group_members (its policy of today), an unlisted administrator exists: placing -> 42501 no colleague agreed | the sync writes a membership -> INSERT 0 1
R5   no policy on group_members, a listed administrator: confirm -> ('INSERT 0 1', 'UPDATE 1') (0, '7 days')
R5   ... placing after 8 days -> 42501 an administrator is there

-- B2: admin_since and not_added
W1   Keycloak 8 days late: X approves -> 42501 admin_restore_wait | admin_since before the membership -> 42501 not an administrator yet
W2   membership and admin_since in one transaction -> ('INSERT 0 1', 'UPDATE 1') [('placed', None, True)]
W2   6 d 23 h later X approves -> 42501 admin_restore_wait
W2   7 d 1 h later -> UPDATE 1
W3   membership committed, admin_since not yet: X approves -> 42501 admin_restore_wait ; next cycle, nothing changed: admin_since -> UPDATE 1
W4   not_added after 6 days -> 42501 may not stop | after 7 -> UPDATE 1 [('stopped', 'not_added', False)]
W4   joins an hour later: approves -> 42501 admin_restore_wait | new restore can be filed -> INSERT 0 1
W4   7 days after the close: approves -> UPDATE 1
W5   not_added while a member -> 42501 may not stop
W6   member, but disabled before admin_since; 22 days later: admin_since -> 42501 not an administrator yet | not_added -> 42501 may not stop | operator stops -> 42501 may not stop | new restore -> 23505 duplicate key value violates unique constraint "admin_restore_one"
W6   account deleted, sync removed the membership: not_added -> UPDATE 1
W7   stuck, then staff remove them from the group and the sync copies it: not_added before -> 42501 may not stop | after -> UPDATE 1 [('stopped', 'not_added', False)] | new restore -> INSERT 0 1

-- Same moment
M1   agree, then place: ({'first': 'UPDATE 1', 'commit': 'COMMIT', 'second': 'UPDATE 1', 'waited': True}, [('placed', None, False)])
M2   agree rolled back, place: ({'first': 'UPDATE 1', 'rollback': 'ROLLBACK', 'second': '42501 no colleague agreed', 'waited': True}, [('open', None, False)])
M3   stop, then agree: ({'first': 'UPDATE 1', 'commit': 'COMMIT', 'second': 'UPDATE 0', 'waited': True}, [('stopped', 'objection', False)])
M4   stop, then place: ({'first': 'UPDATE 1', 'commit': 'COMMIT', 'second': 'UPDATE 0', 'waited': True}, [('stopped', 'objection', False)])
M5   place, then stop: ({'first': 'UPDATE 1', 'commit': 'COMMIT', 'second': 'UPDATE 0', 'waited': True}, [('placed', None, False)])
M6   join and admin_since held open, X approves: ({'first': ('INSERT 0 1', 'UPDATE 1'), 'second': '42501 admin_restore_wait', 'waited': False, 'commit': 'COMMIT'}, [('placed', None, True)])
M7   not_added held open, X approves: ({'first': 'UPDATE 1', 'second': '42501 admin_restore_wait', 'waited': False, 'commit': 'COMMIT'}, [('stopped', 'not_added', False)])
M8   WITHOUT the sync lock: join and admin_since, then not_added: ({'first': ('INSERT 0 1', 'UPDATE 1'), 'commit': 'COMMIT', 'second': 'UPDATE 0', 'waited': True}, [('placed', None, True)])
M9   WITHOUT the sync lock: not_added, then join and admin_since: ({'first': 'UPDATE 1', 'commit': 'COMMIT', 'second': ('INSERT 0 1', 'UPDATE 0'), 'waited': True}, [('stopped', 'not_added', False)])
M9   X approves -> 42501 admin_restore_wait
M10  not_added, then a new filing: ({'first': 'UPDATE 1', 'commit': 'COMMIT', 'second': 'INSERT 0 1', 'waited': True}, [('stopped', 'not_added', False), ('filed', None, False)])

-- B3 and wider access, on the real access_change_request
T1   switched off before filing -> UPDATE 1 (stored, in effect) (False, False)
T1   notice (False, True)
T1   placed (False, True)
T1   6 d 23 h after admin_since (False, True)
T1   7 d 1 h after (False, False)
T2   switched off during the notice -> UPDATE 1 (False, True)
T3   change request during the notice: new administrator approves -> 42501 admin_restore_wait | listed one -> UPDATE 1

-- B1: both logs with the real commit checks, policies for the subject admin_restore only
G1   file, tenant log only -> ['INSERT 0 1', 'INSERT 0 1', '23514 platform_audit_missing: admin_restore admin_restore written without a platform audit entry in this transaction']
G1   file, both logs -> ['INSERT 0 1', 'INSERT 0 1', 'INSERT 0 1', 'COMMIT']
G2   confirm, both -> ['UPDATE 1', 'INSERT 0 1', 'INSERT 0 1', 'COMMIT']
G3   directory writes a "record" entry -> 42501 new row violates row-level security policy for table "audit_log"
G3   group sync writes a "record" entry -> 42501 new row violates row-level security policy for table "audit_log"
G4   candidate seen, no entry -> ['UPDATE 1', '23514 audit_missing: admin_restore admin_restore d947373a-15e9-43c0-8db8-6e8497ebd3b5 written without an audit entry in this transaction']
G4   with an entry -> ['UPDATE 1', 'INSERT 0 1', 'COMMIT']
G5   agree -> ['UPDATE 1', 'INSERT 0 1', 'COMMIT']
G6   place -> ['UPDATE 1', 'INSERT 0 1', 'COMMIT']
G7   admin_since -> ['UPDATE 1', 'INSERT 0 1', 'COMMIT']
G8   staff press Stop -> ['UPDATE 1', 'INSERT 0 1', 'COMMIT'] [('stopped', 'objection', False)]
````
