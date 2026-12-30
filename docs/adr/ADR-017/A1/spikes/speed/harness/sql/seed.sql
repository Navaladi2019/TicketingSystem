-- RFC-059 section 7's data, run as the superuser with
-- session_replication_role = replica (no triggers, no foreign key checks).
-- The harness replaces :N (tickets of the large tenant, 1,000,000 at full size,
-- a multiple of 10,000) and the two /*stamp*/ places, and splits on the double semicolons.
-- spike_def(tn, tenant_id, def) holds the 100 tenants, 0 is the large one.
CREATE OR REPLACE FUNCTION spike_h(n bigint, seed bigint, m bigint) RETURNS bigint LANGUAGE sql IMMUTABLE PARALLEL SAFE
  AS $$ SELECT (hashint8extended(n, seed) & 9223372036854775807) % m $$;;
CREATE OR REPLACE FUNCTION spike_id(s text) RETURNS uuid LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$ SELECT md5(s)::uuid $$;;
-- 1,021 companies: 1 has 40% of the stamped tickets, 2 to 21 have 2% each,
-- 22 to 1,021 have 0.02% each. 2,000, 200 and 50 people.
CREATE TABLE spike_company AS SELECT c, spike_id('company' || c) AS id,
  CASE WHEN c = 1 THEN 2000 WHEN c <= 21 THEN 200 ELSE 50 END AS people FROM generate_series(1, 1021) c;;
INSERT INTO external_customer (tenant_id, id, name) SELECT d.tenant_id, c.id, 'Company ' || c.c FROM spike_company c, spike_def d WHERE d.tn = 0;;
INSERT INTO external_customer_domain (tenant_id, domain, customer_id) SELECT d.tenant_id, 'c' || c.c || '.test', c.id FROM spike_company c, spike_def d WHERE d.tn = 0;;
INSERT INTO principals (tenant_id, id, enabled, synced_at, kind, email)
  SELECT d.tenant_id, spike_id('person' || c.c || '/' || k), true, now(), 'external', 'p' || k || '@c' || c.c || '.test'
  FROM spike_company c, generate_series(0, c.people - 1) k, spike_def d WHERE d.tn = 0;;
INSERT INTO external_identity (tenant_id, id, principal_id, method, subject, customer_id, email_domain, state)
  SELECT d.tenant_id, spike_id('identity' || c.c || '/' || k), spike_id('person' || c.c || '/' || k), 'email', 'p' || k || '@c' || c.c || '.test', c.id, 'c' || c.c || '.test', 'active'
  FROM spike_company c, generate_series(0, c.people - 1) k, spike_def d WHERE d.tn = 0;;
INSERT INTO principals (tenant_id, id, keycloak_user_id, enabled, synced_at, kind)
  SELECT d.tenant_id, spike_id('staff' || d.tn || '/' || u), 'spike-' || d.tn || '-' || u, true, now(), 'user'
  FROM spike_def d, generate_series(0, CASE WHEN d.tn = 0 THEN 4999 ELSE 19 END) u
  ON CONFLICT DO NOTHING;;
-- Group 0 is case 3's rare group.
INSERT INTO groups (tenant_id, id, keycloak_group_id, path)
  SELECT d.tenant_id, spike_id('group' || d.tn || '/' || g), 'spike-' || d.tn || '-' || g, '/t/' || d.tenant_id || '/g' || g FROM spike_def d, generate_series(0, 50) g;;
-- 2 x :N tickets in the order they were raised, every second one the large
-- tenant's. Its first half is unstamped, its second half stamped; there, a
-- permutation spreads the companies over the whole second year.
INSERT INTO records (tenant_id, id, version, entity_definition_id, schema_version, number, state,
    requester_id, assignee_id, assignment_group_id, created_by, created_at, updated_at, data, causation_depth /*stamp column*/)
SELECT (ARRAY(SELECT tenant_id FROM spike_def ORDER BY tn))[z.tn + 1],
       (lpad(to_hex((extract(epoch FROM z.at) * 1000)::bigint), 12, '0') || '7' || substr(z.hx, 1, 3) || '8' || substr(z.hx, 5, 3) || substr(z.hx, 9, 12))::uuid,
       1, (ARRAY(SELECT def FROM spike_def ORDER BY tn))[z.tn + 1], 1, 'TKT' || lpad(z.n::text, 7, '0'),
       CASE WHEN z.st < 1 THEN 'escalated' WHEN z.st < 17 THEN 'on_hold' WHEN z.st < 517 THEN 'closed' WHEN z.st < 800 THEN 'new' ELSE 'in_progress' END,
       z.requester, CASE WHEN spike_h(z.i, 4, 10) < 9 THEN spike_id('staff' || z.tn || '/' || spike_h(z.i, 5, CASE WHEN z.tn = 0 THEN 5000 ELSE 20 END)) END,
       spike_id('group' || z.tn || '/' || CASE WHEN spike_h(z.i, 6, 1000) = 0 THEN 0 ELSE 1 + spike_h(z.i, 7, 50) END),
       z.requester, z.at, z.at + power(spike_h(z.i, 8, 1000000) / 1e6, 3) * interval '20 days',
       jsonb_build_object('priority', (1 + spike_h(z.i, 9, 5))::text, 'category', 'category-' || spike_h(z.i, 10, 20), 'impact', 1 + spike_h(z.i, 11, 3),
           'short_description', 'Record ' || z.n || ' ' || z.hx, 'description', repeat(z.hx, 27),
           'tags', jsonb_build_array('t' || spike_h(z.i, 12, 50), 't' || spike_h(z.i, 13, 50)), 'site', 's' || spike_h(z.i, 14, 200)),
       0 /*stamp value*/
FROM (
  SELECT y.*, md5(y.i::text) AS hx, spike_h(y.i, 3, 1000) AS st,
         timestamptz '2024-12-01 00:00:00+00' + y.i * (interval '730 days' / (2 * :N)) AS at,
         CASE WHEN y.tn > 0 THEN spike_id('staff' || y.tn || '/' || spike_h(y.i, 1, 20))
              -- 25 stamped (fewer at a small company) and 25 unstamped tickets for person 0 of companies 1, 2 and 22.
              WHEN y.c IN (1, 2, 22) AND y.j < y.own THEN spike_id('person' || y.c || '/0')
              WHEN y.c IS NOT NULL THEN spike_id('person' || y.c || '/' || 1 + spike_h(y.i, 1, CASE WHEN y.c = 1 THEN 1999 WHEN y.c <= 21 THEN 199 ELSE 49 END))
              WHEN y.n % (:N / 50) IN (1, 2, 3) THEN spike_id('person' || (ARRAY[1, 2, 22])[y.n % (:N / 50)] || '/0')
              ELSE spike_id('staff0/' || spike_h(y.i, 1, 5000)) END AS requester
  FROM (
    SELECT x.*, least(25, CASE WHEN x.c = 1 THEN :N / 5 WHEN x.c <= 21 THEN :N / 100 ELSE :N / 10000 END / 4) AS own,
           CASE WHEN x.k < :N / 5 THEN x.k WHEN x.k < :N / 5 * 2 THEN (x.k - :N / 5) % (:N / 100) ELSE (x.k - :N / 5 * 2) % (:N / 10000) END AS j
    FROM (
      SELECT w.*, CASE WHEN w.k IS NULL THEN NULL WHEN w.k < :N / 5 THEN 1 WHEN w.k < :N / 5 * 2 THEN 2 + (w.k - :N / 5) / (:N / 100)
                       ELSE 22 + (w.k - :N / 5 * 2) / (:N / 10000) END AS c
      FROM (
        SELECT i, CASE WHEN i % 2 = 1 THEN 0 ELSE 1 + (i / 2 - 1) % 99 END::int AS tn,
               CASE WHEN i % 2 = 1 THEN (i + 1) / 2 ELSE (i / 2 - 1) / 99 + 1 END AS n,
               CASE WHEN i % 2 = 1 AND (i + 1) / 2 > :N / 2 THEN (((i + 1) / 2 - :N / 2 - 1) * 314159) % (:N / 2) END AS k
        FROM generate_series(1::bigint, 2 * :N::bigint) i OFFSET 0) w OFFSET 0) x OFFSET 0) y OFFSET 0) z;;
INSERT INTO record_counters (tenant_id, entity_definition_id, next)
  SELECT tenant_id, def, 2 * :N + 1 FROM spike_def;;
