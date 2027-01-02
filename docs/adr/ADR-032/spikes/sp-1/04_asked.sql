-- SP-1, repeat run: "ask one person first" (RFC-066 section 18), on top of a
-- loaded database. psql -v worst=0|1
--   worst=0  half of the pending requests have one person asked and are shared
--            with the team one day after they were created
--   worst=1  the same, but in the big team all live requests except 100 are
--            held back, each with one person asked
-- Reader 1 is the asked person on 300 live requests of the big team; the other
-- asks go to people of the approving team. Every closed request has one ended ask.
\set ON_ERROR_STOP on
SET session_replication_role = replica;
SET maintenance_work_mem = '512MB';
SET synchronous_commit = off;
-- Can run again on the same database, with the other case.
DROP TABLE IF EXISTS approval_asked, sp1_member, sp1_pick;
ALTER TABLE approval_request ADD COLUMN IF NOT EXISTS share_at timestamptz NOT NULL DEFAULT '2000-01-01';
CREATE TABLE approval_asked (
  tenant_id uuid NOT NULL, request_id uuid NOT NULL, stage smallint NOT NULL, principal_id uuid NOT NULL,
  asked_at timestamptz NOT NULL, expires_at timestamptz NOT NULL, ended_at timestamptz,
  PRIMARY KEY (tenant_id, request_id, stage, principal_id),
  FOREIGN KEY (tenant_id, request_id) REFERENCES approval_request (tenant_id, id),
  FOREIGN KEY (tenant_id, principal_id) REFERENCES principals (tenant_id, id));
ALTER TABLE approval_asked ENABLE ROW LEVEL SECURITY;
ALTER TABLE approval_asked FORCE ROW LEVEL SECURITY;
CREATE POLICY approval_asked_select ON approval_asked FOR SELECT TO nava_app, nava_worker USING (tenant_id = (NULLIF(current_setting('app.tenant_id', true), ''))::uuid);
GRANT SELECT ON approval_asked TO nava_app, nava_worker;

-- 02_seed.sql leaves team 1 without ordinary members: it gets 100 of tenant 1's
-- people (10 in the small tenants).
UPDATE approval_request SET share_at = '2000-01-01' WHERE state = 'pending' AND share_at <> '2000-01-01';
INSERT INTO group_members (tenant_id, group_id, principal_id)
SELECT tid, md5(k || '/g/1')::uuid, md5(k || '/p/' || j)::uuid FROM sp1_tenant, LATERAL generate_series(30, people, 50) j ON CONFLICT DO NOTHING;
CREATE TABLE sp1_member AS SELECT tenant_id, group_id, principal_id, row_number() OVER w - 1 AS j, count(*) OVER (PARTITION BY tenant_id, group_id) AS n
  FROM group_members m WHERE principal_id NOT IN (SELECT md5('1/p/' || p)::uuid FROM generate_series(1, 4) p) WINDOW w AS (PARTITION BY tenant_id, group_id ORDER BY principal_id);
CREATE UNIQUE INDEX ON sp1_member (tenant_id, group_id, j);
-- big: the live requests of tenant 1's team 1, in random order from 1.
CREATE TABLE sp1_pick AS
SELECT q.tenant_id, q.id, q.current_group_id, q.created_at, q.expires_at, hashtextextended(q.id::text, 21) / 2 AS h,
       CASE WHEN q.tenant_id = md5('t1')::uuid AND q.current_group_id = md5('1/g/1')::uuid AND q.expires_at > now() + interval '2 hours'
            THEN row_number() OVER (PARTITION BY q.tenant_id, q.current_group_id, q.expires_at > now() + interval '2 hours' ORDER BY md5(q.id::text)) END AS big
  FROM approval_request q WHERE q.state = 'pending';
DELETE FROM sp1_pick WHERE CASE WHEN big IS NULL THEN h % 2 = 0 WHEN :worst = 1 THEN big <= 100 ELSE big > 300 AND h % 2 = 0 END;
UPDATE approval_request q SET share_at = CASE WHEN p.big IS NOT NULL AND :worst = 1 THEN now() + interval '1 day' ELSE q.created_at + interval '1 day' END
  FROM sp1_pick p WHERE p.tenant_id = q.tenant_id AND p.id = q.id;
INSERT INTO approval_asked
SELECT p.tenant_id, p.id, 1, CASE WHEN p.big <= CASE :worst WHEN 1 THEN 400 ELSE 300 END THEN md5('1/p/1')::uuid ELSE m.principal_id END, p.created_at, p.expires_at, NULL
  FROM sp1_pick p JOIN sp1_member m ON m.tenant_id = p.tenant_id AND m.group_id = p.current_group_id AND m.j = abs(p.h) % m.n;
INSERT INTO approval_asked
SELECT q.tenant_id, q.id, 1, m.principal_id, q.created_at, q.expires_at, q.closed_at
  FROM approval_request q JOIN sp1_member m ON m.tenant_id = q.tenant_id AND m.group_id = q.current_group_id AND m.j = abs(hashtextextended(q.id::text, 22) / 2) % m.n
 WHERE q.state <> 'pending';
CREATE INDEX approval_asked_open ON approval_asked (tenant_id, principal_id, expires_at, request_id) WHERE ended_at IS NULL;
RESET session_replication_role;
VACUUM (ANALYZE) approval_request;
VACUUM (ANALYZE) approval_asked;
CHECKPOINT;
SELECT count(*) AS live_big_team, count(*) FILTER (WHERE share_at > now()) AS held_back FROM approval_request
 WHERE tenant_id = md5('t1')::uuid AND state = 'pending' AND expires_at > now() AND current_group_id = md5('1/g/1')::uuid;
SELECT count(*) AS asks, count(*) FILTER (WHERE ended_at IS NULL) AS open_asks, count(*) FILTER (WHERE ended_at IS NULL AND expires_at > now() AND principal_id = md5('1/p/1')::uuid) AS reader_1 FROM approval_asked WHERE tenant_id = md5('t1')::uuid;
SELECT relname, pg_size_pretty(pg_relation_size(oid)) AS size FROM pg_class WHERE relname IN ('approval_asked', 'approval_asked_pkey', 'approval_asked_open', 'approval_request_waiting') ORDER BY 1;
SELECT count(pg_prewarm(oid)) AS prewarmed FROM pg_class WHERE relname IN ('records', 'records_pkey', 'principals', 'principals_pkey', 'workflow_ref', 'workflow_ref_pkey', 'record_shares', 'record_shares_pkey') OR relname LIKE 'approval%' AND relkind IN ('r', 'i');
