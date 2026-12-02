-- TICK-654 seed, run after scratch/tick-640's -seed, as the superuser, with
--   docker exec -i tick654-pg psql -U pgadmin -d nava -v ON_ERROR_STOP=1 -q < scratch/tick-654/large_groups.sql
-- Not with a second setup.go -seed-file run: its catalogue checks refuse the
-- first seed's perf_tenant table and pg_prewarm grants (README.md).
--
-- Adds seven groups to tenant 0 (P3-01's large tenant, 400,000 records) that
-- hold 1,000, 3,007, 5,000, 7,017, 10,000, 50,000 and 200,000 record shares,
-- and makes two callers members of all seven: req1 (the TICK-644 requester,
-- who is the requester on more than 1,001 records, so the requester arm
-- fills the page and the capped count) and share-only, a new user who is
-- neither requester nor assignee on any record, so the share arm produces
-- every row (worst case). Shares are picked by record number, so they spread
-- evenly over updated_at (it is random per record). Skewed shares are
-- TICK-1246.
-- Deterministic: no random() here.

SET session_replication_role = replica;

INSERT INTO groups (tenant_id, id, keycloak_group_id, path)
 SELECT '809d4580-aaed-4156-5abc-38d58f77f840'::uuid, md5('big/' || k)::uuid, 'perf-big-' || k,
        '/t/809d4580-aaed-4156-5abc-38d58f77f840/big' || k
 FROM unnest(ARRAY['1k', '3k', '5k', '7k', '10k', '50k', '200k']) k
 ON CONFLICT DO NOTHING;

INSERT INTO principals (tenant_id, id, keycloak_user_id, email, enabled, federated_links, synced_at)
 VALUES ('809d4580-aaed-4156-5abc-38d58f77f840', md5('share-only')::uuid, 'perf-share-only', 'share-only@t0.test', true, '[]', now())
 ON CONFLICT DO NOTHING;

INSERT INTO group_members (tenant_id, group_id, principal_id)
 SELECT '809d4580-aaed-4156-5abc-38d58f77f840'::uuid, md5('big/' || k)::uuid, m
 FROM unnest(ARRAY['1k', '3k', '5k', '7k', '10k', '50k', '200k']) k,
      unnest(ARRAY['fccbb3fd-048d-a9ac-ec41-5c1548c480a0'::uuid, md5('share-only')::uuid]) m
 ON CONFLICT DO NOTHING;

INSERT INTO record_shares (tenant_id, record_id, principal_kind, group_id)
 SELECT '809d4580-aaed-4156-5abc-38d58f77f840'::uuid, md5('r0/' || n)::uuid, 'group', md5('big/' || g.k)::uuid
 FROM (VALUES ('1k', 400), ('3k', 133), ('5k', 80), ('7k', 57), ('10k', 40), ('50k', 8), ('200k', 2)) g(k, every), generate_series(1, 400000) n
 WHERE n % g.every = 0
 ON CONFLICT DO NOTHING;

SET session_replication_role = origin;

VACUUM (ANALYZE) record_shares;

VACUUM (ANALYZE) groups;

VACUUM (ANALYZE) group_members;

VACUUM (ANALYZE) principals
