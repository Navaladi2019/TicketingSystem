# TICK-654: share-arm bench for callers in large groups

The `mine` list (`ReadBranches`, the UNION ALL form shipped in TICK-644) for a
caller in one group holding 1k to 200k record shares, on P3-01's 800k shape.
Page and count statements, page 1 and page 20. Each figure is the median of 7
warm `EXPLAIN (ANALYZE, BUFFERS)` runs as `nava_app` in the large tenant (400,000
records). Built by the real `authz` and `pipeline` code
(`internal/server/records_list_share_group_bench_integration_test.go`, reusing
the TICK-644 helpers). A median over 50 ms fails the test. Not in CI.

Two callers, both members of every big group:

- **req1**, the TICK-644 requester. It is the requester on more than 1,001
  records, so the requester arm fills the page and the capped count before
  the share arm runs.
- **share-only**, a new user who is neither requester nor assignee on any
  record. The share arm produces every row. This is the worst case for the
  arm.

## Run

```
docker run -d --name tick654-pg --shm-size=3g -p 127.0.0.1:55654:5432 \
  -e POSTGRES_USER=pgadmin -e POSTGRES_PASSWORD=bench postgres:16.10 \
  -c shared_buffers=2GB -c effective_cache_size=6GB -c max_wal_size=8GB -c track_io_timing=on
go run scratch/tick-640/setup.go -url postgres://pgadmin:bench@127.0.0.1:55654/postgres -seed
docker exec -i tick654-pg psql -U pgadmin -d nava -v ON_ERROR_STOP=1 -q < scratch/tick-654/large_groups.sql
NAVA_TICK654_URL=postgres://pgadmin:bench@127.0.0.1:55654/nava NAVA_TICK654_PLANS=1 \
  go test -tags integration ./internal/server -run TestShareArmLargeGroupBench -v -count=1 > scratch/tick-654/plans.txt
docker rm -f tick654-pg
```

Apply `large_groups.sql` with psql, not with a second `setup.go` run. The
second run's catalogue checks refuse the first seed's `perf_tenant` table and
the `pg_prewarm` grants.

## Results (2026-12-02)

- **Host:** Intel Core i7-1260P (12 cores, 16 threads) laptop, Windows 11,
  Docker Desktop (16 vCPU, 24.5 GiB).
- **PostgreSQL:** 16.10 (Debian 16.10-1.pgdg13+1), `shared_buffers` 2GB.
- **Rows:** 800,000 records (400,000 in the large tenant), 291,839
  `record_shares` rows (7,869 user shares plus 276,024 group shares in the
  large tenant, and the small tenants' shares).

Medians in ms; `plans.txt` holds every plan.

| Group shares | share-only page p1 / p20 | share-only count p1 / p20 | req1 page p1 / p20 | req1 count p1 / p20 |
| --- | --- | --- | --- | --- |
| 1,000 | 9.27 / 4.94 | 10.38 / 4.90 | 9.16 / 8.57 | 1.97 / 1.98 |
| 3,007 | 19.04 / 17.90 | 7.01 / 7.07 | 19.40 / 16.34 | 2.00 / 1.94 |
| 5,000 | 21.44 / 17.53 | 8.99 / 8.28 | 8.93 / 14.16 | 0.83 / 1.54 |
| 7,017 | 12.18 / 15.33 | 8.09 / 9.61 | 14.17 / 7.52 | 1.39 / 1.93 |
| 10,000 | 12.63 / 8.60 | 14.16 / 13.97 | 7.53 / 5.26 | 2.00 / 0.69 |
| 50,000 | 2.18 / 2.68 | 20.80 / 23.44 | 1.53 / 1.63 | 0.68 / 0.80 |
| 200,000 | 1.23 / 1.02 | 7.97 / 8.73 | 0.70 / 0.78 | 1.02 / 0.95 |

**Highest median: 23.44 ms** (share-only, 50k group, count, page 20), under
half the 50 ms budget. All 56 medians pass.

### Plan shapes (share arm, share-only caller)

The planner uses one of two shapes for the page statement:

- **Small groups (≤ 3k shares):** Bitmap Heap Scan on `record_shares` (index
  `record_shares_principal`), then HashAggregate, then a `records_pkey` lookup
  per share, then `Sort` (top-N heapsort, about 195 kB), then `Limit`. This
  is the `Sort` the issue was about. It costs about 5.8 µs per share
  (3,007 → 17.4 ms).
- **5k shares and up:** no `Sort`. An Index Scan on `records_list_updated` in
  `updated_at` order, with a Nested Loop Semi Join to `record_shares_pkey`
  (Index Only Scan, 0 heap fetches), stopping at 51 rows. The cost is about
  1/share density: at 5k (1.25%) it walks about 4k records in 21 ms, and at
  200k it walks about 100 records in 1 ms.

The crossover sits between 3k and 5k, so the `Sort` never sees more than a
few thousand rows. The peak cost, about 21 ms, is at the crossover. The count
statement (capped at 1,001 rows) uses a Parallel Hash Semi Join from the
group's shares to `records` for 50k. That is the 23 ms cell.

## Decision

No index. The budget holds with more than 2× margin at every size, so
the candidate `(tenant_id, principal_kind, principal_id[, record_id])` index
is not added. That avoids one more index entry per share insert and delete,
and an index about the size of `record_shares_principal` (2.5 MB here).
`record_shares_principal` and `record_shares_pkey` already serve both
shapes.

Re-open this if a group falls in the 3k to 5k crossover and the tenant's
records grow well past 400k. The walk shape's cost scales with the tenant's
record count divided by the group's shares.
