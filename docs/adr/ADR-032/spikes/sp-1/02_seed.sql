-- SP-1 synthetic data. psql -v n=<tickets of tenant 1>; everything scales with
-- n. At n = 800,000, tenant 1 has:
--   800,000 tickets in 3 types (80/10/10%), each assigned to one of 50 teams;
--   5,000 people: 94% staff, 2% integration accounts, 4% customers;
--   10,000 live requests, 10,000 expired but still pending, 1,000,000 closed,
--   each with 3 excluded people; the closed ones with one decision each.
-- Team 1 is the current approver of 60% of the requests, teams 2 to 50 share
-- the rest. Half of the pending requests belong to a workflow run.
-- On 1 live request in 12 of team 1, each of the 4 readers has already decided.
-- Tenants 2 to 10 have n/80 tickets and n/800 live requests each.
-- Names: tenant md5('t'||k), person md5(k||'/p/'||j), team md5(k||'/g/'||g).
-- Readers: persons 1 to 4 (see runner/main.go).
\set ON_ERROR_STOP on
SET session_replication_role = replica;
SET maintenance_work_mem = '512MB';
SET synchronous_commit = off;
CREATE FUNCTION sp1_u7(ts timestamptz, seed text) RETURNS uuid LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
SELECT (lpad(to_hex((extract(epoch FROM ts) * 1000)::bigint), 12, '0') || '7' || substr(m, 1, 3) || '8' || substr(m, 4, 15))::uuid
FROM (SELECT md5(seed) AS m) x $$;
-- A spread-out non-negative number from (i, salt).
CREATE FUNCTION sp1_h(i bigint, s bigint) RETURNS bigint LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$ SELECT abs(hashint8extended(i, s) / 2) $$;
-- What a request's hash covers (RFC D5): the request's id, the requester and
-- data without the ignored fields, from the stored row.
CREATE FUNCTION sp1_hash(req uuid, requester uuid, data jsonb) RETURNS bytea LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
SELECT sha256(convert_to(req::text || ((data - '{internal_note}'::text[]) || jsonb_build_object('requester', requester))::text, 'UTF8')) $$;

CREATE TABLE sp1_tenant AS SELECT k, md5('t' || k)::uuid AS tid, CASE k WHEN 1 THEN :n ELSE :n / 80 END AS n, CASE k WHEN 1 THEN 5000 ELSE 500 END AS people
FROM generate_series(1, 10) k;
INSERT INTO tenants (id, state, time_zone, display_name) SELECT tid, 'active', 'UTC', 'SP-1 tenant ' || k FROM sp1_tenant;
-- 1 in 100 of the staff has no email, 1 in 200 was never synced (NULL links).
-- Every 50th is an integration account (half without an email); every 25th
-- other is a customer. Person 4901 has reader 1's email in other spelling.
INSERT INTO principals (tenant_id, id, keycloak_user_id, email, enabled, federated_links, synced_at, kind, display_name)
SELECT tid, md5(k || '/p/' || j)::uuid, CASE WHEN kind <> 'external' THEN 'kc-' || k || '-' || j END,
       CASE WHEN j = 4901 THEN ' P1@T' || k || '.Example ' WHEN kind = 'integration' AND j % 100 = 0 OR kind = 'user' AND j % 100 = 7 THEN NULL ELSE 'p' || j || '@t' || k || '.example' END,
       true, CASE WHEN kind = 'user' AND j % 200 <> 9 THEN jsonb_build_array(jsonb_build_object('identityProvider', 'idp-' || k, 'userId', 'up-' || j)) WHEN kind = 'user' THEN NULL ELSE '[]' END,
       now(), kind, 'Person ' || j
FROM sp1_tenant, LATERAL generate_series(1, people) j, LATERAL (SELECT CASE WHEN j % 50 = 0 THEN 'integration' WHEN j % 25 = 3 AND j > 4 THEN 'external' ELSE 'user' END AS kind) x;
INSERT INTO groups (tenant_id, id, keycloak_group_id, path)
SELECT tid, md5(k || '/g/' || g)::uuid, 'kcg-' || k || '-' || g, '/t/' || tid || '/team' || g FROM sp1_tenant, generate_series(0, 50) g;
INSERT INTO group_members (tenant_id, group_id, principal_id)
SELECT tid, md5(k || '/g/' || (1 + j % 50))::uuid, md5(k || '/p/' || j)::uuid FROM sp1_tenant, LATERAL generate_series(5, people) j WHERE j % 50 <> 0 AND j % 25 <> 3
UNION SELECT tid, md5(k || '/g/' || g)::uuid, md5(k || '/p/' || j)::uuid FROM sp1_tenant, (VALUES (1, 1), (2, 5), (3, 20), (4, 1)) v(j, teams), LATERAL generate_series(1, teams) g;
INSERT INTO entity_definitions (tenant_id, id, key, name, number_prefix, current_version)
SELECT tid, md5(k || '/ed/' || d)::uuid, 'type' || d, 'Type ' || d, 'T' || chr(64 + d), 1 FROM sp1_tenant, generate_series(1, 3) d;

INSERT INTO records (tenant_id, id, version, entity_definition_id, schema_version, number, state, requester_id, assignee_id, assignment_group_id, created_by, created_at, updated_at, data, px_list_at)
SELECT tid, sp1_u7(ts, k || '/r/' || i), 1, md5(k || '/ed/' || CASE WHEN i % 10 < 8 THEN 1 ELSE i % 10 - 6 END)::uuid, 1, 'T-' || i,
       CASE WHEN i % 5 = 0 THEN 'open' ELSE 'closed' END,
       md5(k || '/p/' || (1 + sp1_h(i, 1) % people))::uuid, md5(k || '/p/' || (1 + sp1_h(i, 2) % people))::uuid, md5(k || '/g/' || (1 + sp1_h(i, 3) % 50))::uuid,
       md5(k || '/p/' || (1 + sp1_h(i, 4) % people))::uuid, ts, ts,
       jsonb_build_object('title', 'Synthetic ticket ' || i || ' ' || repeat('x', 200), 'priority', (ARRAY['low','medium','high'])[1 + i % 3],
         'amount', sp1_h(i, 5) % 100000, 'description', repeat(md5(i::text) || ' ', 12), 'internal_note', 'n' || i), ts
FROM sp1_tenant, LATERAL generate_series(1, n) i, LATERAL (SELECT now() - (1 - i::float8 / n) * interval '365 days' AS ts) a
ORDER BY ts, k;
-- 1 ticket in 1,000 is shared with one person.
INSERT INTO record_shares (tenant_id, record_id, user_id, principal_kind)
SELECT r.tenant_id, r.id, md5(k || '/p/' || (1 + sp1_h(substr(r.number, 3)::bigint, 6) % people))::uuid, 'user'
FROM records r JOIN sp1_tenant t ON t.tid = r.tenant_id WHERE substr(r.number, 3)::bigint % 1000 = 0;

-- The requests. Live and expired: one per ticket, on the newest n/40 tickets
-- spread evenly; closed: on the other tickets, 1.25 x n of them.
CREATE TABLE sp1_req AS
SELECT k, tid, people, i, kind, CASE WHEN sp1_h(i, 11) % 100 < 60 THEN 1 ELSE 2 + sp1_h(i, 12) % 49 END AS g,
       CASE kind WHEN 'live' THEN now() + (1 + sp1_h(i, 13) % 2592000) * interval '1 second'
                 WHEN 'old' THEN now() - (1 + sp1_h(i, 13) % 7776000) * interval '1 second'
                 ELSE now() - (1 + sp1_h(i, 13) % 31536000) * interval '1 second' END AS exp,
       CASE WHEN kind <> 'closed' THEN n - i * 4 ELSE 1 + sp1_h(i, 14) % (n - n / 10) END AS ri
FROM sp1_tenant, LATERAL (
  SELECT i, CASE WHEN i % 2 = 0 THEN 'live' ELSE 'old' END AS kind FROM generate_series(0, CASE k WHEN 1 THEN n / 40 ELSE n / 5 END - 1) i
  UNION ALL SELECT 10000000 + i, 'closed' FROM generate_series(1, n + n / 4) i) x;
ALTER TABLE sp1_req ADD COLUMN id uuid, ADD COLUMN rec uuid, ADD COLUMN at timestamptz;
UPDATE sp1_req SET at = exp - interval '30 days', id = sp1_u7(exp - interval '30 days', k || '/q/' || i);
CREATE INDEX ON sp1_req (k, ri);
UPDATE sp1_req q SET rec = r.id FROM records r WHERE r.tenant_id = q.tid AND r.number = 'T-' || q.ri;
DO $$BEGIN IF EXISTS (SELECT 1 FROM sp1_req WHERE rec IS NULL) THEN RAISE EXCEPTION 'request without a ticket'; END IF; END$$;

INSERT INTO approval_request
SELECT q.tid, q.id, q.rec, 'open', 'approved', jsonb_build_object('stages', jsonb_build_array(jsonb_build_object('group', g, 'needed', 2), jsonb_build_object('group', g + 1, 'needed', 1))),
       1, CASE WHEN kind = 'closed' THEN sha256(q.id::text::bytea) ELSE sp1_hash(q.id, r.requester_id, r.data) END, '{title,priority,amount,description}',
       md5(k || '/p/' || (1 + sp1_h(i, 15) % people))::uuid, CASE WHEN i % 4 < 2 THEN md5(k || '/w/' || i)::uuid END, CASE WHEN i % 4 < 2 THEN md5('step')::uuid END, NULL,
       CASE WHEN kind <> 'closed' THEN 'pending' ELSE (ARRAY['approved','approved','approved','refused','withdrawn','expired','replaced'])[1 + i % 7] END,
       1, md5(k || '/g/' || g)::uuid, q.at, q.exp, NULL,
       CASE WHEN kind = 'closed' THEN q.at + interval '2 days' END, CASE WHEN kind = 'closed' AND i % 7 < 3 THEN 2 END
FROM sp1_req q JOIN records r ON r.tenant_id = q.tid AND r.id = q.rec ORDER BY q.at;
-- Requester, creator and opener, as RFC section 5 (fewer than 3 if the same).
INSERT INTO approval_excluded
SELECT q.tenant_id, q.id, x.p, min(x.why) FROM approval_request q JOIN records r ON r.tenant_id = q.tenant_id AND r.id = q.record_id,
  LATERAL (VALUES (r.requester_id, 'requester'), (r.created_by, 'creator'), (q.opened_by, 'opener')) x(p, why) GROUP BY 1, 2, 3 ORDER BY 1, 2;
-- 1 in 100 of the live requests excludes reader 1's second account.
INSERT INTO approval_excluded SELECT tid, id, md5(k || '/p/4901')::uuid, 'run' FROM sp1_req WHERE k = 1 AND kind = 'live' AND i % 200 = 0 ON CONFLICT DO NOTHING;
INSERT INTO approval_decision
SELECT tid, id, md5(k || '/p/' || (5 + sp1_h(i, 16) % (people - 5)))::uuid, 1, 'approve', false, at + interval '1 day' FROM sp1_req WHERE kind = 'closed'
UNION ALL SELECT tid, id, md5(k || '/p/' || p)::uuid, 1, 'approve', false, now() FROM sp1_req, generate_series(1, 4) p WHERE kind = 'live' AND g = 1 AND sp1_h(i, 17) % 12 = 0;
-- The runs of the pending requests; 1 in 20 has ended.
INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, created_at, closed_at)
SELECT tid, md5(k || '/w/' || i)::uuid, rec, 'nava.interpreter', at, CASE WHEN i % 20 = 0 THEN now() END FROM sp1_req WHERE kind <> 'closed' AND i % 4 < 2;
RESET session_replication_role;
