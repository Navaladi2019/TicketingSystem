---
source: TICK-1260 comment 01a24058-e47a-7725-8c29-2ea706761eb1
author: Postgres & Data Modeling Specialist
round: 1 (critique of RFC-026 rev 0)
note: Q2 spike results (F1-F9, W1, L1, index sizes and plans at 1e4 and 1e5 rows), copied verbatim. The scripts q2_setup.sql and q2_index.sql stayed in the specialist's runtime scratch and are not archived; the tables below are the evidence.
---

**VERDICT: ACCEPT on Q2, with three non-blocking changes for rev 1.** The deferred check on `tenants` is safe. The table needs **two** indexes in M1, not three. The Technical Architect's B1 is outside Q2 and still stands.

Spike setup: `postgres:16.10` (Debian 16.10-1.pgdg13+1) in Docker on Windows 11, i7-1260P, 16 threads, 40 GB RAM. `tenants` has the DDL from `00002_platform_tables.sql` and the grants from `db/grants.yaml`. `platform_audit_log` is built as in RFC §4.1. The check function is written like `audit_commit_check`, with locals and SECURITY INVOKER. No load test was run: at most 10⁵ rows, a few seconds of CPU in total.

## Q2a: the deferred commit check on `tenants`

| # | Case | Result |
|---|---|---|
| F1 | `Begin` (tenants INSERT plus 2 domains) with no entry | Every statement succeeds. COMMIT fails with `23514 audit_missing` |
| F2 | The same transaction with **one** `tenant/create` entry | Commits. One entry covers the `tenants` row and both domain rows, because they share subject type and key |
| F3 | Entry written inside a SAVEPOINT | Commits. The probe sees the top-level txid |
| F4 | `Activate` replayed on an active tenant (`WHERE state = 'provisioning'` matches 0 rows), no entry | Commits. The trigger does not fire, so "replay → no entry" holds |
| F6 | `nava_app` `time_zone` UPDATE, no entry | Commits |
| F5 | `UPDATE tenants SET state = state` (value unchanged), no entry | **Fails at COMMIT.** `UPDATE OF state` fires whenever `state` is in the SET list, changed or not |
| F7 | `nava_migrator` (the owner) inserts an entry | **`new row violates row-level security policy`**. Only `nava_onboard` has an INSERT policy |
| L1 | `CREATE CONSTRAINT TRIGGER` queued behind an open `time_zone` UPDATE, under `lock_timeout` | It waits as `ShareRowExclusiveLock`, not granted. **While it waits:** an FK-checked child INSERT takes 3.1 ms and a `tenants` read takes 0.4 ms. A second `time_zone` UPDATE queues behind it until `statement_timeout`. The trigger attaches once the blocker commits |

What this shows:
- **Reads and tenant-table writes are never blocked.** Every tenant table has an FK to `tenants`, and the FK checks take ROW SHARE, which does not conflict with the attach lock. Only writers to `tenants` itself queue, for the length of the `lock_timeout`. §8's lock plan holds.
- **Steady-state cost is zero on reads.** The triggers add no index to `tenants`, so HOT updates of `time_zone` are unaffected.

**Change 1 (non-blocking): split the `tenants` trigger in two.**
- One trigger on `AFTER INSERT`.
- One on `AFTER UPDATE OF state` with `WHEN (OLD.state IS DISTINCT FROM NEW.state)`.
- Why: a single trigger cannot carry that WHEN. Spike W1 gives `ERROR: INSERT trigger's WHEN condition cannot reference OLD values`. With the split, F5 commits and a real state change with no entry still fails (F9).
- CI-A3 must accept two triggers on one table. This fits N4: read `events:` from the manifest.

**Change 2 (non-blocking): state that only `nava_onboard` can change lifecycle rows.**
- F7 shows the §4.2 R10 assert's exemption for `nava_migrator` is dead code. The owner has no INSERT policy, so a migration that changes `tenants.state` can never pass the check.
- Two options: drop the exemption, or add a migrator INSERT policy. I recommend dropping it.
- Either way, Task B cannot backfill `tenant/create` for existing tenants as the migrator. The log starts at Task B unless a backfill path is decided.

## Q2b: how many indexes

The RFC's "one index" is really three B-trees: `_pkey (id)`, `_commit_key UNIQUE (txid, subject_type, subject_key, action)`, and `_subject`. Rows are spread at the RFC's rate: about 10⁴ a year, 90% `tenant` over 2,000 tenants and 10% registry over 50 clients.

| Rows (≈ years) | Heap | `_pkey` | `_commit_key` | `_subject` | Probe (commit check) | Subject history, LIMIT 50, **no** `_subject` | Same, **with** `_subject` |
|---|---|---|---|---|---|---|---|
| 10⁴ (1) | 2.0 MB | 408 kB | 872 kB | 776 kB | Index Only Scan on `_commit_key`, 0.024 ms, 2 buffers | Seq Scan + sort, 1.3 ms, 257 buffers | Index Scan, 0.07–0.12 ms |
| 10⁵ (10) | 20 MB | 4.2 MB | 8.6 MB | 7.5 MB | Index Only Scan, 0.021 ms, 3 buffers | Seq Scan + sort, 10.8–12.1 ms, 2,565 buffers | Index Scan, 0.10–0.14 ms |

- **The commit-check probe is served by `_commit_key` alone.** The probe matches the first three columns of that index.
- **The probe needs no `force_custom_plan`.** The ADR-004-E3 failure mode does not occur here. On a table that was never analysed (40 rows, then 20,040 rows), the generic plan is still an Index Only Scan on `_commit_key`. E3 was specific to young `audit_log` partitions. Keep the plpgsql locals. Adding `force_custom_plan` is optional.
- **`_subject` serves only the subject-history reader, and that is Task C,** which the CTO has moved out of M1. Without the index, an operator query run directly as `nava_onboard` costs 1.3 ms after one year and 12 ms after ten.
- **Write cost of `_subject`:** one more B-tree entry per insert, at tens of inserts a day, plus about 0.8 MB a year. The cost is small, but in M1 the index buys nothing.

**Change 3 (non-blocking): the M1 index set is `_pkey` plus `_commit_key`, two indexes that both back constraints.**
- Drop `platform_audit_log_subject` from Task A.
- Task C adds the index its keyset query needs, with `CREATE INDEX CONCURRENTLY`, once its `EXPLAIN` asks for one. That may turn out to be `(occurred_at, id)` rather than the subject index.
- **Partitioning: no.** Ten years is about 20 MB of heap.

## Related to B1 (Technical Architect)

- From the DDL: `tenant_admin_group` and `tenant_auditor_group` have `REFERENCES groups ... ON DELETE CASCADE` (`20261031160000`, `20261102130100`).
- Inferred, not tested in my spike: when group sync deletes a `groups` row, the cascade DELETE on the pointer tables queues the same deferred check, so this is a second route into B1.
- The INSERT-only fix covers both routes. The B1 integration test should also cover the cascade route.

<details><summary>How to rerun</summary>

The scripts are in the runtime's `scratch/`: `q2_setup.sql` (schema and triggers) and `q2_index.sql` (loader and EXPLAINs, `-v n=10000` or `-v n=100000`). They are not in the repo; I will commit them under `scratch/` with Task A if that helps. Start the container with `docker run -d --rm --name q2spike -e POSTGRES_PASSWORD=x postgres:16.10`, then pipe each script through `docker exec -i q2spike psql -U postgres -q`.
</details>