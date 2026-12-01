# TICK-654: share-arm bench for callers in large groups

Harness only; **not run yet** (waits for a CPU slot, see the issue).

The `mine` list's share arm (`ReadBranches`, UNION ALL form shipped in
TICK-644) for req1 as a member of one group holding 10k, 50k or 200k record
shares, on P3-01's 800k shape (tenant 0: 400,000 records). Page and count
statements, page 1 and page 20, medians of 7 warm `EXPLAIN (ANALYZE, BUFFERS)`
runs as `nava_app`. Built by the real `authz` and `pipeline` code
(`internal/server/records_list_share_group_bench_integration_test.go`, reusing
the TICK-644 helpers). A median over 50 ms fails the test. Not in CI.

## Run

```
docker run -d --name tick654-pg --shm-size=3g -p 127.0.0.1:55654:5432 \
  -e POSTGRES_USER=pgadmin -e POSTGRES_PASSWORD=bench postgres:16.10 \
  -c shared_buffers=2GB -c effective_cache_size=6GB -c max_wal_size=8GB -c track_io_timing=on
go run scratch/tick-640/setup.go -url postgres://pgadmin:bench@127.0.0.1:55654/postgres -seed
go run scratch/tick-640/setup.go -url postgres://pgadmin:bench@127.0.0.1:55654/postgres -seed \
  -seed-file scratch/tick-654/large_groups.sql
NAVA_TICK654_URL=postgres://pgadmin:bench@127.0.0.1:55654/nava NAVA_TICK654_PLANS=1 \
  go test -tags integration ./internal/server -run TestShareArmLargeGroupBench -v -count=1 > scratch/tick-654/plans-before.txt
```

Only if a median breaks 50 ms: apply `candidate_index.sql` as the superuser
(`psql ... -f scratch/tick-654/candidate_index.sql`), rerun the test into
`plans-after.txt`, and record the index size (the test prints the
`record_shares` relation and index sizes) and the write cost (one more index
entry per share insert/delete). The candidate becomes a `CONCURRENTLY`
migration only with those numbers.

## Results

Pending the CPU slot. Hardware and PostgreSQL version go here with the table.
