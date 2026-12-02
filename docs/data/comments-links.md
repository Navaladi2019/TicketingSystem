# Comments, work notes and record links (S12, TICK-902)

Implements the table part of the S12 interface contract (TICK-338, decisions
D-3-22 to D-3-25) under ADR-004 (audit) and PLAN-003 "Tables". Migrations:
`20261201120000` and `20261201120100` (audit subject types `comment` and
`record_link`, CHECK added `NOT VALID` then validated), `20261201120200` (the
tables), `20261201120300` (the ACL op `internal`, D-3-22).

```mermaid
erDiagram
    records ||--o{ comments : "has (tenant_id, record_id)"
    principals ||--o{ comments : "author (tenant_id, author_id)"
    records ||--o{ record_links : "source (tenant_id, source_record_id)"
    records ||--o{ record_links : "target (tenant_id, target_record_id)"
    principals ||--o{ record_links : "created_by (tenant_id, created_by)"
    comments ||--|| audit_log : "one entry, subject (comment, id)"
    record_links ||--|| audit_log : "one entry, subject (record_link, id)"

    comments {
        uuid tenant_id PK
        uuid id PK "UUIDv7 from the pipeline"
        uuid record_id FK
        text visibility "public | internal"
        text body "1 to 65536 characters"
        uuid author_id FK
        timestamptz created_at
    }
    record_links {
        uuid tenant_id PK
        uuid id PK "UUIDv7 from the pipeline"
        uuid source_record_id FK
        uuid target_record_id FK
        text link_type "relates_to"
        uuid created_by FK
        timestamptz created_at
    }
```

## Access patterns

| Pattern | Query shape | Index |
|---|---|---|
| List a record's comments, oldest first, keyset paging (`ListComments`) | `WHERE tenant_id = $t AND record_id = $r AND (created_at, id) > ($c, $i) ORDER BY created_at, id LIMIT n` | `comments_record (tenant_id, record_id, created_at, id)` |
| List a record's links, both directions, oldest first, capped at MaxLinks (`ListLinks`) | `WHERE tenant_id = $t AND (source_record_id = $r OR target_record_id = $r) ORDER BY created_at, id LIMIT MaxLinks` | `record_links_source`, `record_links_target` (BitmapOr) |
| Refuse a duplicate link in either direction | unique on the unordered pair | `record_links_pair (tenant_id, LEAST(s, t), GREATEST(s, t), link_type)` |
| Commit check (`audit_commit_check`) | probe `audit_log` by `(tenant_id, subject_type, subject_id)` | existing audit_log index |
| Record delete (FK action check) | probe each referencing table by `(tenant_id, record_id)` | `comments_record`, `record_links_source`, `record_links_target` |

RLS adds `tenant_id = app.tenant_id` to every query; `tenant_id` leads every
index, so the tenant predicate is index-backed.

## Index set

Six indexes: the two primary keys, the contract's three secondary indexes
(`comments_record`, `record_links_pair`, `record_links_target`), and
`record_links_source`, which the contract does not list. `record_links_pair` cannot
serve `source_record_id = $1`: its second key is `LEAST(source, target)`,
which equals the source only when the source is the smaller id. Without it,
half of every `ListLinks` call and every FK check from a deleted source record
would scan the tenant's links. Recorded on TICK-338 for the Technical Lead.

Write cost per row: comments carry two B-tree entries (pkey, `comments_record`);
links carry four (pkey, pair, source, target). Both tables are insert-only
(D-3-25), so there is no update amplification and no HOT concern.

## Evidence still owed

No `EXPLAIN (ANALYZE, BUFFERS)` at realistic row counts has been run yet: a
benchmark needs a CPU slot from the owner. The index choices above follow
from the leading columns of each query, not from a measurement. The
benchmark to run when a slot is allotted: 10,000,000 comments and 2,000,000
links over 1,000,000 records in 100 tenants; `ListComments` first page and a
deep keyset page, `ListLinks` for a record with 0, 5 and 500 links, each
before and after dropping `record_links_source`.

## Insert-only and isolation

`nava_app` has `SELECT` and `INSERT` only (`db/grants.yaml`), with one policy
per command `TO nava_app`; no other role has anything. Composite FKs carry
`tenant_id`, because PostgreSQL runs FK checks as the table owner and so
ignores RLS. Both tables are under `audited` in `db/audited-tables.yaml`
(`audited_columns: []`, `attached: true`): a row with no audit entry for its
subject in its transaction fails at COMMIT with 23514.
