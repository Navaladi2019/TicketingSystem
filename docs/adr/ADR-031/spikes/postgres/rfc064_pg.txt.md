# `rfc064_pg.txt`

````text
PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit

-- Missing row policy: what the trigger does when it cannot see a row
P1    groupsync has the column grant on tenants but no policy; tenant is ('suspended', 2) place -> UPDATE 1
P2    same with the policy: place -> 42501 tenant was suspended
P3    directory without a policy on principals, one ENABLED admin: confirm -> UPDATE 1 [([], '7 days')]
P4    with it -> UPDATE 1 [(1, '14 days')]

-- Rights as listed in section 3
N0    columns of tenants nava_app may read: display_name,id,access_two_person,state,time_zone
N1    staff press Stop -> 42501 permission denied for table tenants [('open',)]
N2    guard reads tenants only for nava_directory and nava_groupsync: Stop -> UPDATE 1 [('stopped',)]

-- Same row: stop, complete, repeat
C1    stop first, place waits: {'1': 'UPDATE 1', '1 commit': 'COMMIT', '2': 'UPDATE 0', '2 waited s': 0.6} [('stopped',)]
C2    place first, stop waits: {'1': 'UPDATE 1', '1 commit': 'COMMIT', '2': 'UPDATE 0', '2 waited s': 0.6} [('placed',)]
C3    two places: {'1': 'UPDATE 1', '1 commit': 'COMMIT', '2': 'UPDATE 0', '2 waited s': 0.8} [('placed',)]
C4    two filings: {'1': 'INSERT 0 1', '1 commit': 'COMMIT', '2': '23505 duplicate key value violates unique constraint "admin_restore_one"', '2 waited s': 0.6} [('filed',)]
C5    two confirms: {'1': 'UPDATE 1', '1 commit': 'COMMIT', '2': 'UPDATE 0', '2 waited s': 0.6} [('open',)]
C6    repeat a stop by id -> 42501 nava_app may not move stopped to stopped
C7    stop, then file again -> INSERT 0 1 [('stopped',), ('filed',)]

-- Against an approval
A1    place in progress, X (joined after the notice) approves: {'1': 'UPDATE 1', '2': '42501 admin_restore_wait', '2 waited s': 0.0, '1 commit': 'COMMIT'}
A2    stop in progress, X approves: {'1': 'UPDATE 1', '2': '42501 admin_restore_wait', '2 waited s': 0.0, '1 commit': 'COMMIT'} ; after the stop X approves -> UPDATE 1
A3    confirm in progress, X (joined before the notice) approves: {'1': 'UPDATE 1', '2': 'UPDATE 1', '2 waited s': 0.0, '1 commit': 'COMMIT'}

-- The wait counts from placed_at, not from the group change
W1    place at day 8 -> UPDATE 1
W1    Keycloak change only succeeds at day 15 (written_at still null: True ); X approves in the same minute -> UPDATE 1
W2    that row can be stopped by an operator -> 42501 nava_directory may not move placed to stopped | a second restore can be filed beside it -> INSERT 0 1 [('placed',), ('filed',)]

-- added_at is the start of the sync transaction
S1    sync began before the confirm, wrote X after it: True = counts as older; X approves during the notice -> UPDATE 1

-- Against suspension and the two-person switch (different rows)
X1    suspend in progress, place: {'1': 'suspended', '2': 'UPDATE 1', '2 waited s': 0.0, '1 commit': 'COMMIT'} [('placed',)] ('suspended',)
X2    switch the two-person rule off BEFORE filing -> UPDATE 1 ; file, confirm -> INSERT 0 1 UPDATE 1 ; setting during the notice: False
X3    during the notice -> 42501 two-person rule stays on during a restore

-- Left-over rows
L1    filed, never confirmed, 80 h later: confirm -> 42501 cannot confirm | file again -> 23505 duplicate key value violates unique constraint "admin_restore_one"
L2    open and lapsed: file again -> 23505 duplicate key value violates unique constraint "admin_restore_one"
L3    admins group deleted during the notice: place -> UPDATE 1

-- Who may stop
Q1    nava_app stops with an id that is no person of the tenant -> UPDATE 1

-- Commit checks
K1    platform commit check on the whole table: staff press Stop -> 42501 permission denied for table platform_audit_log [('open',)]
K2    tenant commit check, groupsync has no right to read audit_log: place -> 42501 permission denied for table audit_log [('open',)]

-- Plans, 2,000 tenants with 5 restores each, as nava_app under RLS
rows 10174 heap ('3392 kB', '608 kB', '16 kB')
Result  (cost=4.34..29.35 rows=1 width=39) (actual time=0.054..0.091 rows=1 loops=1)
  One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '72f559e4-f3b5-4a42-9ed6-74c09563bc38'::uuid)
  Buffers: shared hit=10
  ->  Bitmap Heap Scan on admin_restore r  (cost=4.34..29.35 rows=1 width=39) (actual time=0.046..0.083 rows=1 loops=1)
        Recheck Cond: (tenant_id = '72f559e4-f3b5-4a42-9ed6-74c09563bc38'::uuid)
        Filter: (((state = 'open'::text) AND (lapses_at > clk())) OR ((state = 'placed'::text) AND (placed_at > (clk() - '7 days'::interval))))
        Rows Removed by Filter: 5
        Heap Blocks: exact=6
        Buffers: shared hit=10
        ->  Bitmap Index Scan on admin_restore_pkey  (cost=0.00..4.33 rows=6 width=0) (actual time=0.014..0.014 rows=6 loops=1)
              Index Cond: (tenant_id = '72f559e4-f3b5-4a42-9ed6-74c09563bc38'::uuid)
              Buffers: shared hit=2
Planning:
  Buffers: shared hit=2
Planning Time: 0.249 ms
Execution Time: 0.112 ms
````
