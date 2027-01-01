# Identity tables under forced RLS (T16)

Scope: TICK-69. ADR-001 A.1 (step 3 and platform rules), A.3 (group sync
row), PLAN-001 T16 and D-P13. Migration
`db/migrations/00003_identity_tables.sql`, grants in `db/grants.yaml`.
PostgreSQL 16.10.

Group sync (`nava_groupsync`, T25) writes these tables from the Keycloak
admin API, one transaction per tenant. Tenant resolution (`nava_app`, T17)
reads them. Keycloak user and group ids come only from these rows, read
under RLS (A.1).

## Tables

```mermaid
erDiagram
    tenants ||--o{ principals : "tenant_id"
    tenants ||--o{ groups : "tenant_id"
    tenants ||--o{ org_units : "tenant_id"
    principals ||--o{ group_members : "(tenant_id, principal_id) CASCADE"
    groups ||--o{ group_members : "(tenant_id, group_id) CASCADE"
    org_units |o--o{ org_units : "(tenant_id, parent_id)"

    principals {
        uuid tenant_id PK,FK
        uuid id PK
        text keycloak_user_id "UNIQUE (tenant_id, keycloak_user_id); NULL only for external"
        text email "nullable"
        boolean enabled
        jsonb federated_links "NULL = unknown; no default"
        timestamptz synced_at
        text kind "user | integration | external; INSERT only (TICK-821, TICK-1512)"
        text display_name "nullable; groupsync; never email or username (TICK-1375)"
    }
    groups {
        uuid tenant_id PK,FK
        uuid id PK
        text keycloak_group_id "UNIQUE (tenant_id, keycloak_group_id)"
        text path "under /t/<tenant_id>/"
    }
    group_members {
        uuid tenant_id PK,FK
        uuid group_id PK,FK
        uuid principal_id PK,FK
    }
    org_units {
        uuid tenant_id PK,FK
        uuid id PK
        uuid parent_id FK "NULL = root"
        text keycloak_group_id "UNIQUE (tenant_id, keycloak_group_id)"
        text name
    }
```

Every table is `ENABLE` + `FORCE ROW LEVEL SECURITY`. Every primary key,
unique key and foreign key leads with `tenant_id`, so a membership cannot
join a principal to another tenant's group and an org unit cannot hang under
another tenant's unit. The database refuses both with SQLSTATE 23503, even
when the tenant's own sync writes them.

### `federated_links`: NULL fails closed

| Value | Meaning | Resolver (A.1 step 3) |
| --- | --- | --- |
| `NULL` | Unknown: sync has not recorded the user's links | 401 |
| `'[]'` | Synced, no federated identity | Passes the link check |
| `'[{"identityProvider": "idp-a", ...}]'` | Synced links, as the Keycloak admin API returns them | Every `identityProvider` must be a bound alias, else 401 |
| no row | User not synced yet | 401 (unknown, the same as `NULL`) |

The column is `jsonb` with no `NOT NULL` and no default. A writer that omits
it stores `NULL`. `NOT NULL DEFAULT '[]'` would turn "not synced" into
"synced, no links" and fail open. `TestT16FederatedLinksFailClosed` reads
`attnotnull` and `atthasdef` from the catalogue and fails if either is set.

`principals_federated_links_check` accepts only `NULL` or an array whose
elements are all objects with a string `identityProvider`. It rejects `{}`,
`null`, `[1]`, `["idp-a"]`, `[{"userId": "u1"}]` and
`[{"identityProvider": 7}]`. The resolver therefore never sees a link that it
cannot compare with the bound aliases and might skip.

### Other constraints

- `groups_path_check`: `path` starts with `/t/<own tenant_id>/`. A group from
  another tenant's subtree, or from the realm root, is refused (23514), even
  when sync maps it wrongly.
- `org_units_parent_check`: a unit cannot be its own parent.
- `group_members` FKs are `ON DELETE CASCADE`, so deleting a principal or a
  group removes its memberships. The key includes `tenant_id`, so the cascade
  stays inside one tenant (tested).
- `org_units_parent_fkey` is `NO ACTION`. A parent with children cannot be
  deleted on its own, but sync can delete a whole subtree in one statement.

## Policies and grants

Each policy uses the canonical tenant predicate
`tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid`, is
`FOR` one command and is `TO` named roles. None is on the A.3 allow-list, so
`TestT09PolicyAllowList` still counts 10 allow-listed policies, and the
catalogue gate checks the 15 new ones.

| Table | `nava_app` | `nava_groupsync` |
| --- | --- | --- |
| `principals` | SELECT | SELECT, INSERT, UPDATE (`email`, `enabled`, `federated_links`, `synced_at`, `deleted_at`, `display_name`; never `kind`) |
| `embedding_client_registry` (platform table, TICK-821) | SELECT (`client_id`, `display_name`, `kind`, `state`) | SELECT (`client_id`, `kind`, `state`) |
| `groups` | SELECT | SELECT, INSERT, UPDATE (`path`), DELETE |
| `group_members` | SELECT | SELECT, INSERT, DELETE |
| `org_units` | SELECT | SELECT, INSERT, UPDATE (`parent_id`, `name`), DELETE |

Policy names are `<table>_select` (TO `nava_app`, `nava_groupsync`) and
`<table>_insert`, `_update`, `_delete` (TO `nava_groupsync`).

`principals` differs since ADR-017 D2 (TICK-1510,
`db/migrations/20261210205000_principals_hide_outside_users.sql`): outside
users (`kind = 'external'`) are out of group sync's reach. `T` is the tenant
predicate above.

| Policy | Command, role | Predicate |
| --- | --- | --- |
| `principals_select` | SELECT, `nava_app`, `nava_worker` | `T` |
| `principals_groupsync_select` | SELECT, `nava_groupsync` | `T AND kind IN ('user', 'integration')` |
| `principals_insert` | INSERT, `nava_groupsync` | check `T AND kind IN ('user', 'integration')` |
| `principals_update` | UPDATE, `nava_groupsync` | using and check `T AND kind IN ('user', 'integration')` |
| `principals_external_select` | SELECT, `nava_portal` | `T AND kind = 'external'` |
| `principals_external_insert` | INSERT, `nava_portal` | check `T AND kind = 'external'` |
| `principals_external_update` | UPDATE (`enabled`, `email`, `display_name`, `deleted_at`), `nava_app` | using and check `T AND kind = 'external'` |
| `principals_external_address_update` (TICK-1836) | UPDATE (`email`), `nava_portal` | using and check `T AND kind = 'external'`, and an `external_identity` of theirs has `method = 'oidc'` |
| `principals_app_insert` (TICK-1684) | INSERT (`tenant_id`, `id`, `kind`, `enabled`, `display_name`, `synced_at`), `nava_app` | check `T AND kind = 'app'` |
| `principals_app_update` (TICK-1684) | UPDATE, `nava_app` | using and check `T AND kind = 'app'` |

All but the first are pinned in `internal/db/catalog/policy.go`. The
`principals_external_*` policies came with the [portal tables](#portal-tables-tick-1534).
`group_members_insert` and `org_unit_members_insert` also require a principal
of kind `user` or `integration`. Accounts of kind `app` belong to
[installed apps and agents](app-installations.md).

`group_members` has no UPDATE grant or policy. `UPDATE` never covers a key
column: sync re-keys a row by deleting and inserting it, so a bug cannot
point an existing id at a different Keycloak user (`TestT16WriteGrants`).
No other role holds anything on these tables.

## Tests

| Acceptance criterion | Test |
| --- | --- |
| RLS hides tenant B's rows from tenant A in every new table | `TestT16TenantRowsInvisible`: as `nava_app` and `nava_groupsync`, with tenant A, an empty tenant and none. Also: A's inserts of B rows are refused (42501); A's updates and deletes reach 0 of B's rows |
| FKs reject cross-tenant references | `TestT16ForeignKeysRejectCrossTenant` |
| A `group_members` row cannot reference another tenant's group | `TestT16ForeignKeysRejectCrossTenant` (23503); also another tenant's principal and parent unit |
| T10/T11 pick the tables up from the catalogue | The catalogue gate runs after every migration in every dbtest. `make isolation` runs CI-2 over all four tables as every runtime role, directly and through PgBouncer. Its seed (`internal/tenancy/isolation/testdata/seed.sql`) has rows of both tenants, with the Keycloak ids repeated across tenants. |

Also covered: `TestT16FederatedLinksFailClosed`, `TestT16KeysArePerTenant`
(Keycloak ids are unique per tenant, not globally; group path check),
`TestT16DeletesCascadeWithinTenant` (a group is tombstoned once its members are gone, ADR-004-E5), `TestT16WriteGrants`.
`TestT09EveryTableForcesRLS` now expects the 4 new tables as well.

## Evidence

Measured on 2026-10-25 with `sh docs/data/identity-bench/run.sh`, which
writes its full output to `bin/identity-bench-output.txt` (gitignored).
Setup: PostgreSQL 16.10
(`postgres:16.10`) on Docker Desktop 28.0.1 under Windows 11, 16 CPUs,
19.4 GiB in the VM, `shared_buffers=1GB`. The roles and every migration were
applied by `nava-db roles` and `nava-db migrate`, so the catalogue gate
passed on this schema.

The data covers 200 tenants. Ten large tenants are at the acceptance volume,
each with **50,000 principals, 5,000 groups**, 8 memberships per principal
and 500 org units. 190 small tenants each have 100 principals and 10 groups.
The large tenants hold 96% of the rows. Totals: `principals` 519,000,
`groups` 51,900, `group_members` 4,154,300, `org_units` 11,900. One
principal per tenant is in 200 groups, the worst case the resolver reads.
One principal in three has a federated link.

Each plan ran as the role that issues the query, with RLS on and the tenant
set transaction-locally, as `InTenantTx` does it. None ran as the owner or a
superuser.

### The resolver lookup (A.1 step 3)

After the binding lookup (T09 Q1: 0.239 ms) has given the tenant, T17 reads
the principal, its links and its group ids in one statement:

```sql
SELECT p.id, p.kind, p.enabled, p.federated_links,
       ARRAY(SELECT gm.group_id FROM group_members gm
             WHERE gm.tenant_id = p.tenant_id AND gm.principal_id = p.id
             ORDER BY gm.group_id) AS groups
FROM principals p
WHERE p.tenant_id = $1 AND p.keycloak_user_id = $2;
```

TICK-1513 added `p.kind` after the measurement below; it is a column of the
same heap row, so the plan is the same. The resolver gives a tenant session
only to the kinds `user` and `integration` (any other is a 401), and an
`external` principal carries no groups, whatever `group_members` holds. The
planner reads the kind too: see "The own-tickets floor" in
[`acl-tables.md`](acl-tables.md#the-own-tickets-floor).

| Query (`nava_app`) | Plan | Buffers (warm) | Time cold / warm |
| --- | --- | --- | --- |
| R1 Large tenant, user in 8 groups | Index Scan `principals_keycloak_user_key` + Index Scan `group_members_principal` | 18 | 0.941 / 0.497 ms |
| R1b Large tenant, user in 200 groups | same | 10 | 0.523 / 0.412 ms |
| R1c R1 with RLS as the only tenant filter | same, RLS predicate in both Index Conds | 15 | 0.224 / 0.128 ms |
| R1d Unknown user (no row, 401) | Index Scan `principals_keycloak_user_key`, 0 rows | 3 | 0.256 / 0.096 ms |
| R1e Small tenant, user in 8 groups | same as R1 | 15 | 0.499 / 0.783 ms |

"Cold" is the first run after the seed and `VACUUM ANALYZE`, and "warm" is
the second. Every Index Cond leads with `tenant_id`, including R1c, where
the only tenant filter is the RLS policy. That works because `uuid =` and
`text =` are leakproof. No query reads `federated_links` through an
operator, so the column needs no GIN index. The resolver reads it whole and
compares it in Go.

An earlier run with the same index measured R1 warm at 0.311 ms, with the
same plan and buffer count. The spread comes from the shared laptop.

### Group sync (T25, `nava_groupsync`, large tenant)

| Query | Plan | Buffers | Time |
| --- | --- | --- | --- |
| S1 Snapshot of all 50,000 principals | Bitmap Heap Scan via `principals_pkey` | 1,432 | 53.8 ms |
| S2 Snapshot of all 400,192 memberships | Index Only Scan `group_members_pkey`, 0 heap fetches | 93,381 | 364 ms |
| S3 Members of one group (81) | Index Only Scan `group_members_pkey` | 23 | 1.69 ms |
| S4 Children of an org unit | Index Scan `org_units_parent` | 3 | 0.127 ms |
| S5 Tombstone a principal: delete its 8 memberships, then disable it | `group_members_principal`, then `principals_pkey` | 27 + 42 | 0.404 + 0.797 ms |
| S6 Tombstone a group: delete its 80 members, then set `deleted_at` | `group_members_pkey`, then `groups_live_key`; `group_members_group_live_fkey` check 0.777 ms | 244 + 42 | 1.71 + 1.53 ms |
| S7 Delete a leaf org unit (FK check for children) | `org_units_pkey`; FK check trigger | 8 | 1.55 ms |

S5 and S6 were re-measured on 2026-11-04 (TICK-538, same script and seed,
Intel i7-1260P, 16 threads, Docker 29.9.2, Windows 11 host): group sync no
longer deletes a principal or a group, it removes the memberships and
tombstones the row (ADR-004-E5). The tombstone does not fire
`records_assignment_group_fkey`, which references `(tenant_id, id)`, not
`deleted_at`. The earlier deletes measured 3.69 ms (S5) and 6.02 ms (S6).

S2 is the most expensive read: a full snapshot of a 50k-user tenant, once
per 5-minute tick (D-P13). It reads the primary key only.

### Index choice: `group_members (tenant_id, principal_id)`

I measured the description's two-column index against a covering
`(tenant_id, principal_id, group_id)`, which allows an index-only scan. Both
were freshly built on the same 4.15 M rows:

| Index | Size | R1 plan | R1 buffers (warm) | R1 warm |
| --- | --- | --- | --- | --- |
| `(tenant_id, principal_id)` (shipped) | **51 MB** (69 MB as built by inserts) | Index Scan + 8 heap rows | 18 | 0.497 ms |
| `(tenant_id, principal_id, group_id)` | 269 MB | Index Only Scan, 0 heap fetches | 10 | 0.502 ms |

The two-column index is about a fifth of the size. B-tree deduplication
(PostgreSQL 13+) folds each principal's 8 entries into one posting list,
while three unique columns cannot deduplicate. It costs 8 more buffer hits
per lookup and no measurable time. The migration ships the two-column form.

### Index cost

| Index | Size | Why it exists |
| --- | --- | --- |
| `group_members_pkey` | 363 MB | PK; sync snapshot (S2), members of a group (S3), the group FK's cascade |
| `group_members_principal` | 69 MB | resolver (R1), the principal FK's cascade |
| `principals_keycloak_user_key` | 52 MB | resolver lookup by Keycloak user id; sync upsert |
| `principals_pkey` | 34 MB | PK; FK target |
| `groups_keycloak_group_key`, `groups_pkey` | 5.2 MB, 3.3 MB | sync upsert by Keycloak id; PK |
| `org_units_keycloak_group_key`, `org_units_pkey`, `org_units_parent` | 592 kB, 416 kB, 136 kB | sync upsert; PK; the self-FK's check on delete and children-of (S4) |

Heaps: `group_members` 309 MB, `principals` 92 MB, `groups` 7.6 MB,
`org_units` 728 kB. Two indexes go beyond the description's contract.
`org_units_keycloak_group_key` exists because sync upserts units by Keycloak
id, the same as groups. `org_units_parent` backs the self-FK: without it,
every delete checks for children with a sequential scan, and because RI
checks bypass RLS, that scan covers every tenant's units. There is no JSONB
index.

Write cost as `nava_groupsync` in one tenant transaction, with every index,
FK check and `WITH CHECK`, over three runs on the same host. The first run
had the three-column membership index; the other two had the shipped
schema:

| Write | Rows | Time | Per row |
| --- | --- | --- | --- |
| W1a Insert principals | 10,000 | 330–726 ms | 33–73 µs |
| W1b Insert memberships (2 indexes, 2 FK checks) | 80,000 | 3.5–8.7 s | 44–109 µs |
| W2 Touch every principal of a tenant (`synced_at`, `federated_links`) | 60,000 | 1.27–2.56 s | 21–43 µs |

The runs vary by up to 2.5x on a shared laptop. Treat these as ranges until
they run on dedicated hardware, as in [platform-tables.md](platform-tables.md).
A full 50k-user resync touches every principal in about 2.6 s at worst. Sync
should still write only the rows that changed (T25's diff), because W2
rewrites every principal row and its indexes.

## Migration safety

All four tables are new and empty, so `CREATE TABLE`, the constraints and the
plain `CREATE INDEX` statements take no lock on existing data. They run in
one goose transaction. No tenant is locked, and no per-tenant DDL is needed.
Later column additions go through expand/contract. A new index on a populated
table needs `CREATE INDEX CONCURRENTLY` in its own `NO TRANSACTION`
migration (db/README.md).

## Not done here (owners)

- The resolver query in Go, the `idp` claim check, and 401 for `NULL` links
  or a missing row: T17 (TICK-72). The query above is the one measured.
- The sync diff, the per-tenant advisory lock, and writing only changed rows:
  T25.
- Registered named isolation paths for these tables (`Paths()` in
  `internal/tenancy/isolation/registry.go`). That file needs CTO sign-off,
  and the generic CI-2 checks already cover all four tables.

## Tenant email domains (T18a)

Scope: TICK-194, security finding 3 on PR #101 (T18). Migration
`db/migrations/00004_tenant_email_domain.sql`. Keycloak `InviteUser` accepts
a new email (it records a pending invite, see `docs/operator/onboarding.md`) only
when the email's domain is one the tenant owns
(`Registry.TenantOwnsEmailDomain`, implemented by `pgstore.Store`). Without
this rule, tenant A could pre-create `anyone@tenant-b.test` and lock B's
federated user out of their first brokered login.

```mermaid
erDiagram
    tenants ||--o{ tenant_email_domain : "tenant_id"
    tenant_email_domain {
        text domain PK "global; INCLUDE (tenant_id)"
        uuid tenant_id FK
    }
```

- **One owner per domain, realm-wide.** The primary key is `(domain)`, not
  `(tenant_id, domain)`, for the same reason
  `tenant_identity_binding`'s `UNIQUE (issuer, org_id)` is global: two
  tenants claiming one domain is the conflict this table exists to refuse
  (SQLSTATE 23505).
- **`CHECK`**: lower-case ASCII labels (an IDN in punycode form), at least
  two labels, at most 253 bytes. A mixed-case row would never match the
  lower-cased lookup. The store lower-cases its input too.
- **Policies.** `email_domain_select`: `nava_app`, canonical tenant
  predicate. Another tenant's domain is no row, so it reads as `false`, the
  same as a domain nobody owns, and the caller never learns who owns it.
  `email_domain_onboard`: `nava_onboard` `INSERT` (columns `tenant_id`,
  `domain`), tenant predicate **and** "tenant is provisioning". This is
  pinned in `catalog.PinnedTenantPolicies`, like `binding_onboard`, so
  domains are claimed only in T21's onboarding transaction, never added to
  an active tenant.
  `email_domain_release` (TICK-280, `00007_email_domain_release.sql`):
  `nava_onboard` `DELETE`, the same guard on `USING`, also pinned, so a
  stuck provisioning tenant could free its domains (since TICK-1522 only an
  `abandoned` one, ADR-018 D9) and an active
  tenant's never move. `email_domain_onboard_select`: `nava_onboard`
  `SELECT` on `tenant_id` and, since TICK-1489, `domain` (to check
  `confirm_domain`, ADR-016 D8), canonical tenant predicate. The release
  (`DELETE ... WHERE tenant_id = $1`) reads `tenant_id`, and CI-2 needs the
  key readable to prove another tenant's rows are out of reach. A `DELETE`
  that reads a column runs under both policies, so the guard holds.
  `email_domain_list` (TICK-1489, ADR-016 D1): `nava_tenant_list` `SELECT` on
  `tenant_id` and `domain`, `USING (true)`, every tenant, for the operator's
  tenant list. No role has `UPDATE`.

### Release evidence (TICK-280)

Same host and image as below; 25,003 rows (the volume below, plus one
provisioning tenant with 3 domains). `EXPLAIN (ANALYZE, BUFFERS)` as
`nava_onboard`, FORCE RLS on, warm. Script: `scratch/tick280-release-bench/`.

| Case (tenant context) | No extra index | With `(tenant_id)` index |
| --- | --- | --- |
| Stuck provisioning tenant, 3 rows freed | Seq Scan, 210 hit, 2.32 ms | Index Scan, 9 hit, 0.13 ms |
| Active tenant, own transaction, 0 rows | Seq Scan, 210 hit, 1.60 ms | Index Scan, 6 hit, 0.06 ms |
| Large active tenant (5,000 domains), 0 rows | Seq Scan, 210 hit, 1.46 ms | Index Scan, 52 hit, 0.55 ms |

The provisioning test is a hashed subplan on `tenants_pkey` (3 buffers).
**No index added.** The release runs once per abandoned tenant, an
operator action; 2.3 ms at 25,003 rows grows linearly (about 23 ms at
250,000). The index would cost 504 kB (21 % on top of the 2,440 kB
primary key) and a second index write on every domain claim, to save 2 ms
on a rare path. Revisit if the release joins a hot path or the table
passes about 1 M rows.

### Evidence

PostgreSQL 16.10 (`postgres:16.10`, Docker 29.9.2), fsync off. Intel
i7-1260P, 16 threads, 19 GB RAM, Windows 11 host. 25,000 rows: 10,000
active tenants with 1–3 domains each, plus one large tenant with 5,000
domains. The `EXPLAIN` ran as `nava_app` with FORCE RLS on, in a
transaction with `app.tenant_id` set (queries under "Reproducing" below).
Statement: `pgstore.emailDomainSQL`.

| Case (tenant context) | Plan | Buffers | Execution |
| --- | --- | --- | --- |
| Own domain, small tenant | Index Only Scan `tenant_email_domain_pkey`, Heap Fetches 0 | 4 hit | 0.150 ms |
| Large tenant's domain, from a small tenant | same; Rows Removed by Filter 1 | 4 hit | 0.104 ms |
| Domain nobody owns | same | 3 hit | 0.071 ms |
| Own domain, large tenant | same | 4 hit | 0.183 ms |

```text
Result  (actual time=0.054..0.056 rows=1 loops=1)
  InitPlan 1 (returns $0)
    ->  Result  (actual time=0.051..0.052 rows=0 loops=1)
          One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '...0005'::uuid)
          ->  Index Only Scan using tenant_email_domain_pkey on tenant_email_domain  (actual time=0.039..0.040 rows=0 loops=1)
                Index Cond: (domain = 'big-d17.example'::text)
                Filter: (tenant_id = '...0005'::uuid)
                Rows Removed by Filter: 1
                Heap Fetches: 0
```

The planner turns the RLS predicate into a one-time filter, because the
query names the same tenant. The unique `domain` key finds at most one
entry, and the `INCLUDE`d `tenant_id` answers the tenant predicate from the
index, without touching the heap. The tenant predicate is index-backed for
every tenant size.

### Index cost

The shape comparison under "Reproducing" compared the chosen key with the binding's
shape, `PRIMARY KEY (tenant_id, domain)` + `UNIQUE (domain)`, on the same
25,000 rows inserted in random order:

| Shape | Indexes | Index size | Heap | Insert of 25,000 rows (median of 5) |
| --- | --- | --- | --- | --- |
| `PRIMARY KEY (domain) INCLUDE (tenant_id)` (chosen) | 1 | 1,952 kB | 1,656 kB | 329 ms |
| `PK (tenant_id, domain)` + `UNIQUE (domain)` | 2 | 3,192 kB | 1,656 kB | 376 ms |

The second index would add one index write per row and 64% more index
storage. It would serve only "all domains of a tenant", and no query asks
for that yet. Writes are rare (onboarding only), so either shape is cheap.
The rule of the fewest indexes decides. The foreign key to `tenants` has no
index of its own, because tenants are never deleted at runtime. The table
holds two short columns, so a seq-scanned FK check on a tenant delete would
read about 1.6 MB at 25,000 rows.

### Reproducing

As the superuser on a migrated `nava` database (a dbtest cluster), load the
volume, then run the lookups as `nava_app`:

```sql
INSERT INTO tenants (id, state)
SELECT ('00000000-0000-4000-8000-' || lpad(to_hex(g), 12, '0'))::uuid, 'active'
FROM generate_series(1, 10001) g;
-- 10,000 tenants with 1-3 domains each
INSERT INTO tenant_email_domain (tenant_id, domain)
SELECT ('00000000-0000-4000-8000-' || lpad(to_hex(g), 12, '0'))::uuid, 't' || g || '-d' || d || '.example'
FROM generate_series(1, 10000) g, generate_series(1, 1 + g % 3) d;
-- the large tenant (0x2711 = 10001): 5,000 domains
INSERT INTO tenant_email_domain (tenant_id, domain)
SELECT '00000000-0000-4000-8000-000000002711', 'big-d' || d || '.example'
FROM generate_series(1, 5000) d;
VACUUM ANALYZE tenant_email_domain;

SET ROLE nava_app;
BEGIN;
SELECT set_config('app.tenant_id', '00000000-0000-4000-8000-000000000005', true);
EXPLAIN (ANALYZE, BUFFERS) SELECT EXISTS (SELECT 1 FROM tenant_email_domain
WHERE tenant_id = '00000000-0000-4000-8000-000000000005' AND domain = 't5-d2.example');   -- own
-- the same with domain = 'big-d17.example' (another tenant's) and
-- 'nobody.example' (nobody's)
COMMIT;
BEGIN;
SELECT set_config('app.tenant_id', '00000000-0000-4000-8000-000000002711', true);
EXPLAIN (ANALYZE, BUFFERS) SELECT EXISTS (SELECT 1 FROM tenant_email_domain
WHERE tenant_id = '00000000-0000-4000-8000-000000002711' AND domain = 'big-d4999.example');
COMMIT;
RESET ROLE;
```

The index-shape comparison, as the superuser on the same database. Run the
`TRUNCATE` and the two timed inserts (psql `\timing on`) five times and take
the median:

```sql
CREATE TABLE bench_one (tenant_id uuid NOT NULL, domain text NOT NULL,
    PRIMARY KEY (domain) INCLUDE (tenant_id));
CREATE TABLE bench_two (tenant_id uuid NOT NULL, domain text NOT NULL,
    PRIMARY KEY (tenant_id, domain), UNIQUE (domain));
CREATE TEMP TABLE src AS SELECT tenant_id, domain FROM tenant_email_domain ORDER BY random();
TRUNCATE bench_one, bench_two;
INSERT INTO bench_one SELECT * FROM src;
INSERT INTO bench_two SELECT * FROM src;
SELECT relname, pg_size_pretty(pg_indexes_size(oid)) AS indexes, pg_size_pretty(pg_relation_size(oid)) AS heap
FROM pg_class WHERE relname IN ('bench_one', 'bench_two');
DROP TABLE bench_one, bench_two;
```

### Not done here (owners)

- Inserting the domains in `CreateTenantOrg`, in the binding's
  transaction: T21 (TICK-81). The contract is one `INSERT` per domain into
  `tenant_email_domain (tenant_id, domain)`, as `nava_onboard`, inside
  `tenancy.InTenantTx` for the provisioning tenant. A 23505 means another
  tenant already owns the domain. T21 decides how an operator verifies that
  the tenant really owns a domain before claiming it. The first claim wins.
- A Postgres implementation of the rest of `keycloak.Registry` (user, group
  and alias lookups). Only `TenantOwnsEmailDomain` is in `pgstore` so far.

## Removed principals (TICK-220)

A principal who leaves the directory is tombstoned (`deleted_at`), not
deleted. See [principal-tombstone.md](principal-tombstone.md).

## Pending invites (T252a)

Scope: TICK-254, the schema for the option-2 fix to TICK-252 (CTO,
2026-10-27). Migration `db/migrations/00006_pending_invite.sql`. For an
unknown email, `DirectoryAdmin.InviteUser` no longer creates a Keycloak user.
It records the invite here. The invitee's first broker login creates the
user, and group sync then places them in `/t/<tenant_id>/` and consumes the
invite (TICK-252 conditions 2a, 2c and 2d).

```mermaid
erDiagram
    tenants ||--o{ pending_invite : "tenant_id"
    pending_invite {
        uuid tenant_id PK,FK
        text email PK "normalized, lower(btrim(email)), contains @"
        timestamptz expires_at "CHECK > created_at"
        timestamptz consumed_at "NULL = not used yet"
        timestamptz created_at "DEFAULT now()"
    }
```

**Lifecycle.** An invite starts **pending** (`consumed_at IS NULL`,
`expires_at > now()`). It ends in one of two states:

- **Consumed:** group sync sets `consumed_at` exactly once.
- **Expired:** `expires_at` passes before anyone consumes it. Nothing writes
  the row.

Re-inviting a pending invite only moves `expires_at`. Re-inviting a consumed
invite changes nothing, so a consumed invite stays consumed. An expired
invite that was never consumed can be re-invited, which makes it pending
again with the new `expires_at`. The table only stores the expiry; the
default TTL lives in the code (TICK-252).

```sql
-- nava_onboard, InviteUser: 1 row for a new or pending invite, 0 for a consumed one
INSERT INTO pending_invite (tenant_id, email, expires_at) VALUES ($1, $2, $3)
ON CONFLICT (tenant_id, email) DO UPDATE SET expires_at = EXCLUDED.expires_at
WHERE pending_invite.consumed_at IS NULL;
-- nava_groupsync, condition 2d, inside tenancy.InTenantTx
UPDATE pending_invite SET consumed_at = now()
WHERE tenant_id = $1 AND email = $2 AND consumed_at IS NULL AND expires_at > now()
RETURNING tenant_id, email;
```

- **Key.** `PRIMARY KEY (tenant_id, email)` is the `UNIQUE (tenant_id,
  email)` Security requires, and the only index. It is the upsert's conflict
  arbiter and the consume lookup. The same email can have an invite in each
  of two tenants; condition 2c decides which one, if any, applies.
- **`CHECK`s.** The email must equal `lower(btrim(email))` and contain `@`,
  the same form `keycloak.normalizeEmail` returns, so a row that the
  normalized lookup could never match cannot be written. A second CHECK
  requires `expires_at > created_at`.
- **Policies.** There is one policy per command and role. Each tests the
  canonical tenant predicate (on both USING and WITH CHECK for UPDATE), and
  the `nava_onboard` write policies also require the tenant to be
  provisioning:
  - `pending_invite_select`: `nava_onboard` and `nava_groupsync`.
  - `pending_invite_insert`: `nava_onboard`, tenant predicate **and**
    `tenant_id IN (SELECT id FROM tenants WHERE state = 'provisioning')`.
  - `pending_invite_reinvite`: `nava_onboard` UPDATE, the same guard on
    USING and WITH CHECK. `nava_onboard` needs an UPDATE policy because
    `ON CONFLICT DO UPDATE` checks the existing row against it. Without one,
    a re-invite fails with `new row violates row-level security policy
    (USING expression)` (checked on PG 16.10).
  - `pending_invite_consume`: `nava_groupsync` UPDATE, tenant predicate
    only, because group sync consumes invites in active tenants.

  The guard matches `email_domain_onboard` and `binding_onboard`: every
  `nava_onboard` write is limited to its own tenant while that tenant is
  provisioning, so onboarding cannot plant or extend an invite in an active
  tenant (security finding 1 on PR #164). `inviteAdmin` runs before
  `Activate`, so InviteUser's statements are unchanged. Both guarded
  policies are pinned in `catalog.PinnedTenantPolicies`.
- **Grants** (`db/grants.yaml`):
  - `nava_onboard`: SELECT `(tenant_id, email, expires_at, consumed_at)`,
    INSERT `(tenant_id, email, expires_at)`, UPDATE `(expires_at)`. The
    upsert reads the conflict key, `consumed_at` in its WHERE, and
    `EXCLUDED.expires_at`, and needs SELECT on each.
  - `nava_groupsync`: SELECT on the same four columns and UPDATE
    `(consumed_at)`.
  - No other role has any grant.

  `nava_onboard` has no UPDATE on `consumed_at`, so it can neither consume an
  invite nor reopen one. That is also why the upsert leaves `consumed_at =
  NULL` out of its SET: under the WHERE it would change nothing, and it
  would need that grant.
- **No DELETE.** No role may delete a row. A row is the record that an
  invite was issued and whether it was used. A delete would turn "consumed"
  back into "never invited", and then a second invite with a fresh expiry
  could place the same email in the tenant again, which breaks the
  single-use rule (`TestInviteIsSingleUse`). Expired and consumed rows are
  few (one per invited admin) and stay. If they ever need a purge, it would
  be a `nava_purge` policy on the A.3 allow-list, like the others.

### Evidence

PostgreSQL 16.10 (`postgres:16.10`, Docker 29.9.2), on an Intel i7-1260P
(16 threads, 19 GB RAM) with a Windows 11 host. The table holds 70,000 rows:
10,000 tenants with 1–3 invites each, plus one large tenant with 50,000. A
third of all rows are consumed. Each `EXPLAIN (ANALYZE, BUFFERS)` ran as its
runtime role, with FORCE RLS on and `app.tenant_id` set. The two re-invite
rows were measured before the provisioning guard was added; the guard adds
one `tenants` primary-key lookup to each.

| Case (role, tenant context) | Plan | Buffers | Execution |
| --- | --- | --- | --- |
| Consume, large tenant (`nava_groupsync`) | Index Scan `pending_invite_pkey` on both key columns, 1 row | 8 hit | 0.265 ms |
| Consume an already-consumed invite, small tenant | same; Rows Removed by Filter 1, 0 rows | 4 hit | 0.338 ms |
| Consume the large tenant's invite from a small tenant | One-Time Filter false, index scan never executed | 0 | 0.145 ms |
| Open invites of a small tenant (3 rows) | Index Scan `pending_invite_pkey`, `tenant_id` prefix | 4 hit | 0.455 ms |
| Open invites of the large tenant (33,334 of 70,000 rows) | Seq Scan (it returns 48% of the table) | 743 hit | 30.2 ms |
| Re-invite a pending invite (`nava_onboard`) | Conflict Arbiter `pending_invite_pkey`, updated | 7 hit | 0.271 ms |
| Re-invite a consumed invite | same; Rows Removed by Conflict Filter 1 | 6 hit | 0.138 ms |

```text
Update on pending_invite  (actual time=0.200..0.205 rows=1 loops=1)
  Buffers: shared hit=8
  ->  Result  (actual time=0.058..0.062 rows=1 loops=1)
        One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '...2711'::uuid)
        ->  Index Scan using pending_invite_pkey on pending_invite  (actual time=0.049..0.053 rows=1 loops=1)
              Index Cond: ((tenant_id = '...2711'::uuid) AND (email = 'u49999@big.example'::text))
              Filter: ((consumed_at IS NULL) AND (expires_at > now()))
```

The tenant predicate is index-backed. The planner folds the RLS predicate
into a one-time filter, and the key scan leads with `tenant_id`. A
cross-tenant consume never reaches the index.

### Index cost

At 70,000 rows the heap is 5,944 kB and the one index is 5,968 kB. Loading
all 70,000 rows as the superuser took 2.5 s (fsync off), so each insert costs
one heap write and one index write. No partial index on open invites is
added: the large-tenant listing is the only seq scan, and it returns about
half the table, so an index on it would save little and add one write per
invite and per consume. Writes are rare (one per invited admin), so the
fewest-indexes rule decides. The foreign key to `tenants` has no index of
its own, because tenants are never deleted at runtime (the same as T18a).

### Tests

- `internal/db/dbtest/pending_invite_test.go`:
  - Security's negative test 10, the table part: from tenant B's
    transaction, and with `app.tenant_id` unset or empty, neither role reads,
    inserts, re-invites, extends or consumes tenant A's invite.
  - The lifecycle, in a provisioning tenant: invite, extend, consume once,
    then a second consume and a re-invite of the consumed invite both change
    nothing; an expired invite cannot be consumed. Once the tenant is
    active, `nava_onboard` can neither invite nor extend there (42501 and 0
    rows), and `nava_groupsync` still consumes.
  - The grants: no DELETE, `nava_onboard` cannot touch `consumed_at`,
    `nava_groupsync` writes only `consumed_at`, and no other role can read
    the table.
  - The CHECKs.
- Isolation suite: generic CI-2 checks over every role, plus six registered
  `pending_invite:` paths in `internal/tenancy/isolation/registry.go`. Its
  seed has the same email invited by both tenants. The CI-9 path
  `onboardCannotWriteActive` also covers the insert, the re-invite upsert
  and the `expires_at` update. From tenant A's own transaction, against A
  against B from A's, and against A from P's, all of them are refused or reach 0
  rows. Its positive control (`onboardInvitesOnlyProvisioning`) runs the
  same statements for provisioning tenant P and each reaches a row; after
  P is activated in the same transaction, none of them do.

### Not done here (owners)

- The `InviteUser` write, the group-sync placement and consume, the default
  TTL, and the Keycloak flow: TICK-252.
- The migration is forward-only, like every migration here (`db/README.md`).
  To back it out, a later migration would drop the table, once no code
  reads it.

## Outside users (TICK-1512)

ADR-017 D1: a customer, partner, citizen or guest is a `principals` row with
`kind = 'external'` and no Keycloak id. Migrations
`db/migrations/20261221170000_external_principals.sql` and its validate step
`20261221170100`; tests `internal/db/dbtest/external_principals_test.go`.

| Rule | Enforced by |
| --- | --- |
| `external` has no Keycloak id; `user` and `integration` have one | `principals_external_keycloak_check`: `(kind = 'external') = (keycloak_user_id IS NULL)` |
| The kind is one of three, never unset | `principals_kind_check`; `NOT NULL DEFAULT 'user'` |
| A tenant holds any number of them | `principals_keycloak_user_key` treats NULLs as distinct |
| Group sync never sees, changes or creates one | the policies under "Policies and grants" (TICK-1510) |
| **Only `nava_portal` can create one** | `principals_insert` refuses the kind; `principals_external_insert` allows nothing else (`TestTICK1512NobodyCreatesAnExternalPrincipal`, every role in `db/grants.yaml`) |
| None is ever in a group or an org unit | `group_members_insert` and `org_unit_members_insert` refuse the kind; no role may UPDATE a membership's principal (`TestTICK1534OutsideUsersJoinNoGroup`) |

`nava_worker` may read `kind`, beside `tenant_id`, `id` and `deleted_at`.

**No rollback after the first outside user.** Down refuses while an external
row exists. Switch outside access off instead, and fix forward.

### `external_access_settings` (ADR-017 D14)

```mermaid
erDiagram
    tenants ||--o| external_access_settings : "tenant_id"
    external_access_settings {
        uuid tenant_id PK,FK
        bigint version "1 on insert"
        jsonb doc "an object, checked in Go"
    }
```

At most one row per tenant; **no row means everything is off**. The part of
`doc` read in S69 (S70 adds keys; a key S69 does not read is ignored):

```json
{"enabled": false, "types": {"<entity type key>": {"read": ["<field>"], "write": ["<field>"]}}}
```

`nava_app` holds SELECT, INSERT and UPDATE (`version`, `doc`) and
`nava_portal` SELECT (TICK-1534), each under the tenant predicate; there is no DELETE. Every write needs an audit
entry with subject type `external_access_settings` and the tenant id as
subject, checked at commit. The primary key serves the only lookup, by
`tenant_id`, so there is no other index.

**Reader (TICK-1514):** `externalaccess.Load(ctx, tx)` in
`internal/externalaccess/settings.go`, on every outside user's request, never
cached. It returns the document as stored (`ParseSettings`, shared with the
publish checks of TICK-1515): keys it does not read are ignored, a wrong type
is an error. Outside users' requests ask `Settings.ExposedTypes()` or
`Settings.Type()`, which expose nothing while `enabled` is false.

## Portal tables (TICK-1534)

ADR-017 D3, D4, D7 and ADR-017-E2: how an outside user signs in on a tenant's
own address. Migrations `db/migrations/20261224100000_portal_tables.sql` and
its validate step `20261224100100`; tests
`internal/db/dbtest/portal_tables_test.go`.

```mermaid
erDiagram
    tenants ||--o{ portal_address : "tenant_id"
    tenants ||--o{ external_customer : "tenant_id"
    external_customer ||--o{ external_customer_domain : "tenant_id, customer_id"
    external_customer |o--o{ external_identity : "tenant_id, customer_id"
    external_customer |o--o{ external_invitation : "tenant_id, customer_id"
    principals ||--o{ external_identity : "tenant_id, principal_id, kind = external"
    external_identity ||--o{ external_session : "tenant_id, identity_id"
    external_identity ||--o{ external_consent : "tenant_id, identity_id"
    tenants ||--o{ external_challenge : "tenant_id"
    tenants ||--o{ external_code_day : "tenant_id"
    tenants ||--o{ external_bot_proof : "tenant_id"
    tenants ||--o{ external_connection : "tenant_id"
    external_customer |o--o{ external_connection : "tenant_id, customer_id"
    external_connection |o--o{ external_identity : "tenant_id, connection_id"
    external_connection ||--o{ external_login_state : "tenant_id, connection_id"
    portal_address {
        text host PK "lower-case ASCII, used once for ever"
        uuid tenant_id FK "one live address per tenant"
        timestamptz retired_at
    }
    external_customer {
        uuid tenant_id PK,FK
        uuid id PK
        text name
        boolean enabled
        bigint version
    }
    external_customer_domain {
        uuid tenant_id PK
        text domain PK
        uuid customer_id FK
    }
    external_identity {
        uuid tenant_id PK
        uuid id PK
        uuid principal_id FK
        text principal_kind FK "always external"
        text method UK "email, oidc or guest"
        uuid connection_id UK "set exactly for oidc; FK to external_connection"
        text subject UK
        uuid customer_id FK
        text email_domain
        text state "unused, pending, active or retired"
        timestamptz created_at
    }
    external_invitation {
        uuid tenant_id PK,FK
        uuid id PK
        text email "lower case; one open per address"
        uuid customer_id FK
        timestamptz created_at
        timestamptz expires_at
        timestamptz used_at
        timestamptz withdrawn_at
    }
    external_challenge {
        uuid tenant_id PK,FK
        uuid id PK
        text address_key
        bytea code_hmac "32 bytes"
        bytea browser_hash "32 bytes"
        integer attempts
        boolean over_limit
        timestamptz created_at "the database's clock; no role may set it"
        timestamptz expires_at
        timestamptz used_at
    }
    external_code_day {
        uuid tenant_id PK,FK
        date day PK
        integer new_codes
        integer all_codes
    }
    external_bot_proof {
        uuid tenant_id PK,FK
        bytea proof_hash PK "32 bytes"
        timestamptz expires_at
    }
    external_session {
        uuid tenant_id PK
        bytea token_hash PK "32 bytes; never the token"
        uuid identity_id FK
        timestamptz created_at
        timestamptz expires_at
        timestamptz idle_at
    }
    external_consent {
        uuid tenant_id PK
        uuid identity_id PK,FK
        text version PK
        timestamptz accepted_at
    }
    external_connection {
        uuid tenant_id PK,FK
        uuid id PK "in the callback address"
        uuid customer_id FK "null: the tenant's own sign-in"
        text label "on the button"
        text issuer "exactly as the company's system names itself"
        text client_id
        text client_secret_ref "the secret's NAME, never the secret"
        boolean listed "everyone sees the button"
        boolean sso_only "no emailed codes for the company's domains"
        boolean enabled
        boolean admits_new_people "null with a customer company"
        bigint version
        timestamptz created_at
    }
    external_login_state {
        uuid tenant_id PK
        bytea state_hash PK "32 bytes; never the state"
        uuid connection_id FK
        bytea browser_hash "32 bytes"
        text nonce
        text code_verifier
        text consent_version
        timestamptz created_at "the database's clock; no role may set it"
        timestamptz expires_at "at most 10 minutes later"
        timestamptz used_at
    }
```

| Rule | Enforced by |
| --- | --- |
| An identity never points at staff | `external_identity_principal_fkey` on `(tenant_id, principal_id, principal_kind)` and `principal_kind = 'external'` |
| One identity per method and subject, even with no `connection_id` | `external_identity_subject_key`, `UNIQUE NULLS NOT DISTINCT`; two first sign-ins at once give one row and one 23505 |
| No session is longer than 168 hours | `external_session_length_check` on `created_at`, which no role may set (`TestTICK1536SessionCap`) |
| A host is never reused or moved | primary key `host`; no role holds DELETE, or UPDATE of `host` or `tenant_id` |
| One live address per tenant, one open invitation per address | partial unique indexes `portal_address_one_live`, `external_invitation_one_open` |
| One enabled connection per customer company: a mail domain leads to one sign-in system | partial unique index `external_connection_one_enabled` |
| A repeated create gives no second connection, also without a customer company | `external_connection_same_key`, `UNIQUE NULLS NOT DISTINCT` on tenant, customer, issuer, client id |
| `listed` and `admits_new_people` only without a customer company, `sso_only` only with one | `external_connection_listed_check`, `_admits_check`, `_sso_only_check` |
| A sign-in under way lives 10 minutes at most | `external_login_state_length_check` on `created_at`, which no role may set |

### Who may do what

Every table is under `FORCE ROW LEVEL SECURITY` with plain tenant policies.
Two sets of policies cross tenants, both allow-listed:
`portal_address_lookup` and the eight purge policies.

| Table | `nava_portal` | `nava_app` | Others |
| --- | --- | --- | --- |
| `portal_address` | SELECT `host`, `tenant_id` of every live host (`portal_address_lookup`) | SELECT | `nava_onboard`: SELECT, INSERT, UPDATE `retired_at` |
| `external_customer` | SELECT | SELECT, INSERT, UPDATE `name`, `enabled`, `version` | |
| `external_customer_domain` | SELECT | SELECT, INSERT, DELETE | |
| `external_identity` | SELECT, INSERT, UPDATE `email_domain` where `method = 'oidc'` (`external_identity_address_update`) | SELECT, UPDATE `state`, `customer_id`, `subject` | `nava_worker`: SELECT `tenant_id`, `principal_id`, `method`; `nava_erasure`: DELETE |
| `external_invitation` | SELECT, UPDATE `used_at` | SELECT, INSERT, UPDATE `used_at`, `withdrawn_at` | `nava_erasure`: DELETE |
| `external_challenge` | SELECT, INSERT (not `created_at`), UPDATE `attempts`, `used_at` | | `nava_purge`: DELETE |
| `external_code_day` | SELECT, INSERT, UPDATE `new_codes`, `all_codes` | | |
| `external_bot_proof` | INSERT | | `nava_purge`: DELETE |
| `external_session` | SELECT `tenant_id`, `token_hash`; INSERT (not `created_at`), DELETE | SELECT, UPDATE `idle_at`, DELETE | `nava_erasure`, `nava_purge`: DELETE |
| `external_consent` | SELECT, INSERT | SELECT | `nava_erasure`: DELETE |
| `external_connection` | SELECT | SELECT, but never `issuer`, `client_id`, `client_secret_ref`, `version` or `created_at` | `nava_onboard`: SELECT, INSERT, UPDATE of all but the keys, `customer_id` and `created_at` |
| `external_login_state` | SELECT, INSERT (not `created_at`), UPDATE `used_at` | | `nava_purge`: DELETE |

`nava_onboard` also reads `tenant_id` and `connection_id` of
`external_identity`: a connection someone has signed in through keeps its issuer
and client id. `nava_portal` also reads its tenant's `id`, `state` and `display_name`, its
`external_access_settings`, and reads and creates external `principals`. At a
company sign-in it replaces `principals.email` and `email_domain` when the
address changed (ADR-017-E5 E5-1, `internal/portal/company_store.go`); each
update must change exactly one row, or the sign-in fails with 500.
`TestTICK1534GrantsAreExactlyThese` holds the whole list, column by column.

- **Sign-in methods without a session (TICK-1724).** `nava_worker` reads how an
  outside user signs in, because a workflow step's policy test must hold a guest
  to their own floor ([record ACL](../architecture/record-acl.md)). It never reads
  `subject`, which holds the hash of a guest's code. `nava_app` updates
  `subject` to replace that code. The policy came with
  `db/migrations/20270101122217_external_identity_worker_select.sql`; tests
  `internal/db/dbtest/identity_method_test.go`.
- **Bot proofs are insert-only.** A replay is `INSERT ... ON CONFLICT DO
  NOTHING` with no conflict target and no `RETURNING`, and 0 affected rows.
  Naming the columns would need SELECT.
- **Audit.** A change of `external_customer` or a domain needs an
  `external_customer` entry, and a new or retired `portal_address` a platform
  entry for its tenant, both checked at COMMIT. The other tables are exempt in
  `db/audited-tables.yaml`; `nava-core`'s routes write `external_user` and
  `external_invitation` entries themselves. A domain removal counts the people
  it touches in the company's `external_customer` entry.
- **Removed domain (TICK-1918, ADR-017-A1).** Removing a domain from a company
  also sets `customer_id` to NULL for the company's people at it, unless a
  personal invitation names that company
  (`internal/externalaccess/customers.go`).
  `20261228141500_external_identity_removed_domain.sql` did the same once for
  domains removed earlier. It takes `ACCESS EXCLUSIVE` on
  `external_identity`, `principals`, `external_invitation` and
  `external_customer_domain`, in that order, and holds them until it commits.
  `lock_timeout` is 200 ms, so it gives up before a deadlock and is tried again
  (`TestTICK1918NeverDeadlocksWithRequests`). Its Down changes no data.
- **Clean-up.** `nava-purge` deletes challenges 24 hours after `created_at`,
  and bot proofs, sessions and sign-ins under way at `expires_at`. Each has a plain index on that
  column (`external_challenge_purge_created`, `external_bot_proof_purge_expires`,
  `external_session_purge_expires`, `external_login_state_purge_expires`). Invitations, daily counts and consents stay.

**Company sign-ins (TICK-1639, S71).** `external_connection` and
`external_login_state` came with
`db/migrations/20261225100000_external_connection.sql` and its validate step
`20261225100100`; tests `internal/db/dbtest/external_connection_test.go`. A
connection is written only by the operator's routes on `nava-onboard`
([how to add one](../operator/company-connections.md)), under the tenant's
outside-access lock, each change with an `external_connection` audit entry that
never holds the secret's name. It is never deleted, only disabled. Nothing
writes `external_login_state` until `nava-portal` serves company sign-ins
(P17-14b).

No timing has been measured on these tables. `nava-portal` writes the others
(`internal/portal`, TICK-1536).

**Going back.** Down refuses while an outside user, a portal address, or an
audit entry about a customer, outside user or invitation exists. The company
sign-in tables come off first; that Down refuses once any connection was made,
because its audit entry stays.

## Integration principals (TICK-821)

**Closed by ADR-007-A3 (TICK-1898).** No integration client can be active any
more, so sync refuses every registered service account and closes the rows it
recorded earlier. The rules below still run and are what refuses them.

ADR-007 D4: a host backend calls the API with `client_credentials` on a
confidential client. Its Keycloak service-account user is recorded as a
`principals` row with `kind = 'integration'`, `federated_links = '[]'` and no
email, so the resolver's existing checks pass it without a new branch (spike
S2, `docs/adr/ADR-007/spikes/s2-service-account-org.md`). People get
`kind = 'user'`, the column default.

Keycloak 26.8.1 sends no service-account marker on the user routes sync
reads (no `serviceAccountClientId` on group members, `GET /users/{id}` or the
user search; checked against a real 26.8.1). The only sign is the username,
`service-account-<clientId>` in lower case, and an admin can create a person
with such a username. So the username is only a claim. Sync confirms it
against `embedding_client_registry` (plan contract C4), which only the
operator route writes after Keycloak created the client. Keycloak refuses to
create a client whose service-account username a person already holds (409),
so a registered client's username names its real service account.
`TestServiceAccountUsernameSquat` pins that 409 against the real Keycloak.
A registered client's username is trusted only while Keycloak holds it:
retire the registry row before deleting the client or changing its
`clientId`. Two registry rows whose `client_id` differs only by case make
the name ambiguous; sync refuses it rather than pick one.
`nava_groupsync` may read the registry's `client_id`, `kind` and `state`
(PR #1100 grant verdict, which replaces TICK-810's rule that group sync does
not read the registry).

A user whose name matches no registry row is a person (`kind = 'user'`), as
before ADR-007. Sync writes `kind` on INSERT only: `nava_groupsync` has no
UPDATE on it, and no policy lets it write a third kind, `external`. A
recorded row whose kind differs from the derived one (for example, a service
account synced before its client was registered) is never rewritten. Sync
tombstones it, drops its memberships and reports it with the refusals below;
an operator resolves that row.

Keycloak does not stop a service account joining a second organization or a
second tenant's group, so sync checks it on every cycle. A registered
account is recorded only when its client is an active `integration` client,
it has no federated links, it is in exactly one organization, that
organization is bound to the tenant, and it is in no group under another
tenant's `/t/` subtree. Otherwise sync records nothing for it (or tombstones the row an
earlier cycle wrote), logs a warning with the tenant id and client id, and
adds to `groupsync_integration_principals_refused`, which has no tenant
label. The counter counts every refusal of a registered service account:
an inactive or browser client, a case collision, federated links, the
one-tenant checks, a recorded row of the other kind, and Keycloak denying
(401/403) group sync's read of the account's groups or organizations. A
denied read refuses that account only; the tenant's people still sync. Any
other read error fails the tenant's snapshot and keeps the last applied
state. Group sync reads the account's organizations with
`view-organizations`, which `nava-groupsync` already holds (AR-038); no new
Keycloak role. The directory cursor does not cover the registry, so a
changed registry (a client registered or retired) forces an apply on the
next cycle even when Keycloak is unchanged.

Runbook: losing `view-organizations` (or `view-users`) on `nava-groupsync`
refuses every tenant's integration principals until the role is restored;
`groupsync_integration_principals_refused` rises by one per integration per
cycle. Each refused row revives by itself on the next clean cycle (same id,
kind, memberships). A kind-mismatch row does not: it stays tombstoned until
an operator acts.

```mermaid
flowchart LR
  SNAP["directory snapshot<br/>(member of /t/&lt;tenant&gt;/…)"] --> SA{"username service-account-&lt;id&gt;<br/>and &lt;id&gt; in the registry?"}
  SA -->|no| USER["principals row<br/>kind = user"]
  SA -->|yes| ONE{"active integration client,<br/>no federated links,<br/>one organization bound to the tenant,<br/>no other tenant's group?"}
  ONE -->|yes| INT["principals row<br/>kind = integration<br/>federated_links = []"]
  ONE -->|no| REF["no row (tombstone if one existed)<br/>warn log + refused counter"]
```
