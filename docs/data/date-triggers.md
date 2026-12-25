# Date triggers: sweep tables, grants and the trigger check (TICK-1575)

Design: ADR-019 D11 (`docs/adr/ADR-019-tenant-ontology.md`) and its annex,
sections 2 and 4 (`docs/adr/ADR-019/annex-tables-and-migrations.md`). The
ADR wins over this page. Schema:
`db/migrations/20261218140000_date_sweep.sql` and its validate step
`20261218140100`. Shared predicate: `internal/datesweep/predicate.go`. Tests:
`internal/db/dbtest/date_sweep_test.go`, `internal/datesweep/predicate_test.go`,
and the isolation registry entries in `internal/tenancy/isolation/registry.go`.

## Model

```mermaid
erDiagram
    tenants ||--o| date_sweep_head : "tenant_id"
    workflow_definitions ||--o{ date_sweep_state : "(tenant_id, definition_id)"
    workflow_definitions ||--o{ date_trigger_fired : "(tenant_id, definition_id)"
    records ||--o{ date_trigger_fired : "(tenant_id, record_id)"

    date_sweep_head {
        uuid tenant_id PK
        bigint version "DEFAULT 0"
        uuid next_outbox_id "no FK: outbox rows are purged"
        timestamptz next_at "NULL together with next_outbox_id"
    }
    date_sweep_state {
        uuid tenant_id PK
        uuid definition_id PK
        date sweep_from "NULL = no floor"
        date swept_through "NULL = never swept"
        timestamptz last_completed_at "NOT NULL DEFAULT now()"
    }
    date_trigger_fired {
        uuid tenant_id PK
        uuid record_id PK
        uuid definition_id PK
        date due_value PK "record data: erased with the record"
        text outcome "started | skipped | refused"
        timestamptz created_at "NOT NULL DEFAULT now()"
    }
```

- **`date_sweep_head`**, one row per tenant, names the only valid next
  `date.sweep` run. A run locks it and books the next run only if
  `next_outbox_id` is its own outbox id. The first date-trigger publish
  inserts it (P19-04); the migration adds no rows. It is never deleted.
- **`date_sweep_state`**, one row per date-trigger definition. Publishing
  creates, resets or deletes it; the sweep moves `swept_through` and
  `last_completed_at` only.
- **`date_trigger_fired`** is the once-per-date key. A record fires again only
  for a new due date (a renewed contract).

Every key leads with `tenant_id`. Every foreign key is composite with
`tenant_id`, so a row naming another tenant's record or definition is refused
(CI-10), and none has an `ON DELETE` rule: whoever erases a record or a
definition deletes its rows here first (Epic 30, S64).

## Constraints

| Constraint | Rule |
|---|---|
| `date_sweep_head_next_check` | `next_outbox_id` and `next_at` are both NULL (the chain ended) or both set. |
| `date_trigger_fired_pkey` | `(tenant_id, record_id, definition_id, due_value)`: one row per date. |
| `date_trigger_fired_outcome_check` | `outcome IN ('started', 'skipped', 'refused')`, NOT NULL. |
| `workflow_definition_versions_trigger_on_check` | Now also `date.due`. Mirrors `def.Triggers()`. |
| `audit_log_action_check` | Now also `restart`. Mirrors `audit.Actions()`. |
| `audit_log_subject_type_check` | Now also `date_sweep` (subject id = the tenant's id). Mirrors `subjects.All()`. |

The three widened CHECKs are added `NOT VALID` (catalogue only) and validated
by `20261218140100` under `SHARE UPDATE EXCLUSIVE`. Every new constraint ends
up validated (tested).

## Row-level security and grants

RLS is enabled and forced on all three tables, with one policy per command
and the canonical tenant predicate. The exception is
`date_sweep_head_purge_select`, for the chain-dead alert. `nava_purge` works
across tenants, so this policy has no tenant predicate, like
`audit_chain_head_purge_select`. It shows only dead chains,
`next_at < now() - interval '10 minutes'` (`datesweep.DeadPredicate`; the
restart route uses the same text). `internal/db/catalog` pins its deparsed form
(`datesweep.DeadPolicyQual`).

| Table | `nava_app` | `nava_worker` | `nava_purge` |
|---|---|---|---|
| `date_sweep_head` | SELECT, INSERT, UPDATE (`version`, `next_outbox_id`, `next_at`) | SELECT, UPDATE (`version`, `next_outbox_id`, `next_at`) | SELECT (`tenant_id`, `next_at`) |
| `date_sweep_state` | SELECT, INSERT, UPDATE (`sweep_from`, `swept_through`, `last_completed_at`), DELETE | SELECT, UPDATE (`swept_through`, `last_completed_at`) | none |
| `date_trigger_fired` | SELECT, INSERT | SELECT, INSERT | none |

UPDATE never includes a key column, so no row moves to another tenant. No role
deletes a head or updates or deletes a fired row. `TestP1902Grants` compares
the full privilege list from `pg_class.relacl` and `pg_attribute.attacl` with
this table, so any extra privilege fails. All three tables are exempt in
`db/audited-tables.yaml`, like `cascade_start`. The publish and the restart
route write their own audit entries.

## Indexes: none new

| Access | Served by |
|---|---|
| Head lock, state read and write, fired insert | the primary key |
| `date_trigger_fired` → `records` FK | the primary key's leading `(tenant_id, record_id)` |
| Due records of a plain field | `rfv_ts_value (tenant_id, field_id, value, record_id)` (ADR-006) |
| Due records of a promoted field | `records_px_ts_1_plain (tenant_id, entity_definition_id, px_ts_1, …, id DESC)` (ADR-006-A3) |
| "Already fired" check (`NOT EXISTS`) | `date_trigger_fired_pkey`, an equality probe on all four columns |

A promoted field's page also sorts: `records_px_ts_1_plain` has no `id` right
after the date, so each page reads the whole remaining group of a day. For
10,000 records on one day that is 105,000 index rows instead of 10,000, about
16% on top of the buffers used to start them. An index in the page's order was
counted and not added, because it costs about 7% more buffers and WAL on every
edit of such a record. Look again at 100,000 records on one date
([SP-2](../adr/ADR-019/spikes/sp2/README.md#many-records-due-on-one-day-2026-12-21)).

The definition foreign keys of `date_sweep_state` and `date_trigger_fired`
have no index on the referencing side. Definitions are never deleted, so
nothing scans them. The Epic 30 erasure adds what its deletes need.

## Size

| Item | Figure |
|---|---|
| `date_trigger_fired`, heap and primary key, per row | 200 bytes (`pg_total_relation_size` / 102,000 rows, measured here); the annex measured 208 |
| 800,000 contracts firing once a year, one trigger | about 166 MB a year (annex 2, calculated) |
| `date_sweep_head` | one row per tenant |
| `date_sweep_state` | one row per date-trigger definition |

Rows are kept as long as the record exists. Purging them earlier would let a
date that is changed away and back fire twice.

## Query plans (`TestP1902SweepPlans`)

These plans are from P19-02. Since S78 the sweep's query ends its `NOT EXISTS`
in `OFFSET 0` and runs with `enable_sort = off`, so the check is a per-row
SubPlan. `TestSweepPagePlans` holds the current shape.

PostgreSQL 16.10 (`postgres:16.10`, the `docs/pins.md` pin) in Docker
(16 vCPUs, 24 GiB) on a Windows 11 laptop with an Intel Core i7-1260P and
40 GB RAM, with fsync off as in the integration suite. These are buffer counts
and plan shapes, not a timed benchmark; the timings are single warm runs. Data: 20,000
records (10,000 per tenant), each with one date at midnight UTC, spread over
1,000 days, stored both in `rfv_ts` and in `px_ts_1`. `date_trigger_fired`
holds 102,000 rows: five past due dates per record (five years of yearly
firing) plus this year's date for one record in ten. All three tables went
through `VACUUM ANALYZE` until every page was all-visible. Queries run as
`nava_worker` with tenant A set, with a three-day window and `LIMIT 500`.

Plain field (`rfv_ts`):

```sql
SELECT v.value, v.record_id FROM rfv_ts v
WHERE v.tenant_id = $tenant AND v.field_id = $field
  AND v.value > $from AND v.value <= $to
  AND NOT EXISTS (SELECT 1 FROM date_trigger_fired f WHERE f.tenant_id = $tenant AND f.record_id = v.record_id
                  AND f.definition_id = $def AND f.due_value = (v.value AT TIME ZONE 'UTC')::date)
ORDER BY v.value, v.record_id LIMIT 500
```

```text
Limit (actual rows=30 loops=1)
  Buffers: shared hit=95
  ->  Result (actual rows=30 loops=1)
        One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '0190a000-0000-7000-8000-00000000000a'::uuid)
        Buffers: shared hit=95
        ->  Nested Loop Anti Join (actual rows=30 loops=1)
              Buffers: shared hit=95
              ->  Index Only Scan using rfv_ts_value on rfv_ts v (actual rows=30 loops=1)
                    Index Cond: ((tenant_id = '0190a000-0000-7000-8000-00000000000a'::uuid) AND (field_id = '0190a000-0000-7000-8000-0000000019ff'::uuid) AND (value > '2026-06-01 00:00:00+00'::timestamp with time zone) AND (value <= '2026-06-04 00:00:00+00'::timestamp with time zone))
                    Heap Fetches: 0
                    Buffers: shared hit=4
              ->  Result (actual rows=0 loops=30)
                    One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '0190a000-0000-7000-8000-00000000000a'::uuid)
                    Buffers: shared hit=91
                    ->  Index Only Scan using date_trigger_fired_pkey on date_trigger_fired f (actual rows=0 loops=30)
                          Index Cond: ((tenant_id = '0190a000-0000-7000-8000-00000000000a'::uuid) AND (record_id = v.record_id) AND (definition_id = '0e000000-0000-4000-8000-0000000019d1'::uuid))
                          Filter: (due_value = ((v.value AT TIME ZONE 'UTC'::text))::date)
                          Rows Removed by Filter: 5
                          Heap Fetches: 0
                          Buffers: shared hit=91
Planning Time: 0.137 ms
Execution Time: 0.301 ms
```

Promoted field (`px_ts_1`): the same query on `records` (`r.px_ts_1, r.id`,
`entity_definition_id` in place of `field_id`):

```text
Limit (actual rows=30 loops=1)
  Buffers: shared hit=105
  ->  Incremental Sort (actual rows=30 loops=1)
        Sort Key: r.px_ts_1, r.id
        Presorted Key: r.px_ts_1
        Full-sort Groups: 1  Sort Method: quicksort  Average Memory: 27kB  Peak Memory: 27kB
        Buffers: shared hit=105
        ->  Result (actual rows=30 loops=1)
              One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '0190a000-0000-7000-8000-00000000000a'::uuid)
              Buffers: shared hit=96
              ->  Nested Loop Anti Join (actual rows=30 loops=1)
                    Buffers: shared hit=96
                    ->  Index Only Scan using records_px_ts_1_plain on records r (actual rows=30 loops=1)
                          Index Cond: ((tenant_id = '0190a000-0000-7000-8000-00000000000a'::uuid) AND (entity_definition_id = '0190a000-0000-7000-8000-00000000000a'::uuid) AND (px_ts_1 > '2026-06-01 00:00:00+00'::timestamp with time zone) AND (px_ts_1 <= '2026-06-04 00:00:00+00'::timestamp with time zone))
                          Heap Fetches: 0
                          Buffers: shared hit=5
                    ->  Result (actual rows=0 loops=30)
                          One-Time Filter: ((NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid = '0190a000-0000-7000-8000-00000000000a'::uuid)
                          Buffers: shared hit=91
                          ->  Index Only Scan using date_trigger_fired_pkey on date_trigger_fired f (actual rows=0 loops=30)
                                Index Cond: ((tenant_id = '0190a000-0000-7000-8000-00000000000a'::uuid) AND (record_id = r.id) AND (definition_id = '0e000000-0000-4000-8000-0000000019d1'::uuid))
                                Filter: (due_value = ((r.px_ts_1 AT TIME ZONE 'UTC'::text))::date)
                                Rows Removed by Filter: 5
                                Heap Fetches: 0
                                Buffers: shared hit=91
Planning:
  Buffers: shared hit=9
Planning Time: 0.209 ms
Execution Time: 0.362 ms
```

Reading the window takes 4 and 5 buffers, the same as the annex's
measurement. The whole page took 0.30 ms and 0.36 ms in this run. The "already fired" check costs about 3 buffers per candidate
record (one primary-key descent). With only 2,000 fired rows, an earlier run
chose a hash anti join over a sequential scan of the fired rows (25 buffers).
With multi-year volumes it switches to the probe shown above. That scan would
grow with the table, so the test seeds the larger table and asserts the probe.
`due_value` is applied as a Filter, not an Index Cond, because
`timezone()` is not leakproof, and RLS keeps a non-leakproof qual on
`date_trigger_fired` out of the index condition. The probe still descends
the primary key on `(tenant_id, record_id, definition_id)` and drops the
record's other fired dates (one a year; 5 here) on the same leaf page. A
sweep that passes the due date as a precomputed parameter would put it in the
index condition; this is noted for the sweep query (P19-04), not a schema
change. The sweep does this: see
[the date sweep](../architecture/date-sweep.md#the-due-date-bound-is-an-index-condition-p19-02-note). Without the visibility map set, the same plans did 30 heap fetches (34 and 35
buffers) instead of 0. The sweep relies on autovacuum keeping these tables
all-visible.

## Migration safety

- One transaction per file, with `lock_timeout = 5s`. Dropping and re-adding
  a CHECK takes a short `ACCESS EXCLUSIVE` lock on `workflow_definition_versions`
  and `audit_log`. It changes only the catalogue: the new lists are wider and
  `NOT VALID`.
- The validate step scans under `SHARE UPDATE EXCLUSIVE`, so reads, publishes
  and audit writes continue while it runs.
- New tables only; nothing is rewritten. The release before this one keeps
  publishing `record.created` workflows (tested).
- Down fails (`object_in_use`) while a workflow version uses `date.due`, or an
  audit entry uses `restart` or `date_sweep`: the narrower CHECKs would not
  hold, and neither kind of row is ever rewritten. Otherwise it drops the
  three tables and restores the older CHECKs, `NOT VALID`. Up, down and up are
  tested with `record.created` definitions present.
