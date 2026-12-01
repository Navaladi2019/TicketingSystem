-- TICK-654 seed, run after scratch/tick-640's -seed by
--   go run scratch/tick-640/setup.go -url ... -seed -seed-file scratch/tick-654/large_groups.sql
-- (one statement per ";" line end; migrations already applied are skipped).
--
-- Adds three groups to tenant 0 (P3-01's large tenant, 400,000 records) that
-- hold 10,000, 50,000 and 200,000 record shares, and makes req1 (the
-- TICK-644 requester) a member of all three. Shares are picked by record
-- number, so they spread evenly over updated_at (it is random per record).
-- Deterministic: no random() here.

SET session_replication_role = replica;

INSERT INTO groups (tenant_id, id, keycloak_group_id, path)
 SELECT '809d4580-aaed-4156-5abc-38d58f77f840'::uuid, md5('big/' || k)::uuid, 'perf-big-' || k,
        '/t/809d4580-aaed-4156-5abc-38d58f77f840/big' || k
 FROM unnest(ARRAY['10k', '50k', '200k']) k
 ON CONFLICT DO NOTHING;

INSERT INTO group_members (tenant_id, group_id, principal_id)
 SELECT '809d4580-aaed-4156-5abc-38d58f77f840'::uuid, md5('big/' || k)::uuid, 'fccbb3fd-048d-a9ac-ec41-5c1548c480a0'::uuid
 FROM unnest(ARRAY['10k', '50k', '200k']) k
 ON CONFLICT DO NOTHING;

INSERT INTO record_shares (tenant_id, record_id, principal_kind, group_id)
 SELECT '809d4580-aaed-4156-5abc-38d58f77f840'::uuid, md5('r0/' || n)::uuid, 'group', md5('big/' || g.k)::uuid
 FROM (VALUES ('10k', 40), ('50k', 8), ('200k', 2)) g(k, every), generate_series(1, 400000) n
 WHERE n % g.every = 0
 ON CONFLICT DO NOTHING;

SET session_replication_role = origin;

VACUUM (ANALYZE) record_shares;

VACUUM (ANALYZE) groups;

VACUUM (ANALYZE) group_members
