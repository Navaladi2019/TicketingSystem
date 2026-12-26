# Check: one key per agent run (ADR-012-E6)

**Question:** do row security, grants and foreign keys alone give the rules of E6-1, E6-4 and E6-5?
**Answer:** yes, on PostgreSQL 16.10 with simplified tables. Run by the Solution Architect on 2026-12-26 (TICK-1348).

- [Schema](#schema): the tables, grants and policies.
- [Checks](#checks): 13 checks in one session, each with its expected result.
- [Output](#output): the raw output (`SET` and `RESET` lines removed).

To run it again, start an empty `postgres:16.10` container and pipe the schema and then the checks into `psql -U postgres`.

**Found on the way**
- `nava_purge` can clear `agent_turn.content` without the right to read it, because the condition "content isn't NULL" sits in the policy, not in the statement.
- The purge needs no tenant setting. Its policy on `agent_run` shows it only runs whose time is up, and the other policies build on that.

**Not covered:** the real tables, two sessions at once (Security ran that separately, see [the review](../../critique/security-round1.md)), the converter, and the cost of a replay or of a purge on large tables.

## Schema

```sql
-- Throwaway model of the ADR-012-E6 tables. Simplified: only the columns the rules touch.
CREATE EXTENSION pgcrypto;
CREATE ROLE nava_worker; CREATE ROLE nava_purge; CREATE ROLE nava_app;
CREATE TABLE tenant_ai_settings (tenant_id uuid PRIMARY KEY, turn_text_retention_days int NOT NULL DEFAULT 30);
CREATE TABLE agent_run (tenant_id uuid, id uuid, closed_at timestamptz, PRIMARY KEY (tenant_id, id));
CREATE TABLE agent_run_key (
  tenant_id uuid, run_id uuid, key bytea NOT NULL CHECK (octet_length(key) = 32),
  PRIMARY KEY (tenant_id, run_id),
  FOREIGN KEY (tenant_id, run_id) REFERENCES agent_run (tenant_id, id));
CREATE TABLE agent_payload (
  tenant_id uuid, run_id uuid, mac bytea CHECK (octet_length(mac) = 32),
  encoding text NOT NULL, bytes bytea NOT NULL,
  PRIMARY KEY (tenant_id, run_id, mac),
  FOREIGN KEY (tenant_id, run_id) REFERENCES agent_run_key (tenant_id, run_id));
CREATE TABLE agent_turn (
  tenant_id uuid, run_id uuid, turn_no int, content jsonb, content_hash bytea NOT NULL,
  PRIMARY KEY (tenant_id, run_id, turn_no),
  FOREIGN KEY (tenant_id, run_id) REFERENCES agent_run (tenant_id, id));

DO $$ DECLARE t text; BEGIN
  FOREACH t IN ARRAY ARRAY['tenant_ai_settings','agent_run','agent_run_key','agent_payload','agent_turn'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant ON %I TO nava_worker, nava_app USING (tenant_id = current_setting(''app.tenant_id'')::uuid)', t);
  END LOOP; END $$;

-- E6-4: no key for a run that has ended.
CREATE POLICY agent_run_key_open_run ON agent_run_key AS RESTRICTIVE FOR INSERT TO nava_worker
  WITH CHECK (EXISTS (SELECT 1 FROM agent_run r
    WHERE r.tenant_id = agent_run_key.tenant_id AND r.id = agent_run_key.run_id AND r.closed_at IS NULL));

-- E6-5: the purge reaches only runs that have ended and whose time is up.
CREATE POLICY settings_purge ON tenant_ai_settings FOR SELECT TO nava_purge USING (true);
CREATE POLICY agent_run_purge ON agent_run FOR SELECT TO nava_purge
  USING (closed_at + make_interval(days => COALESCE((SELECT s.turn_text_retention_days
    FROM tenant_ai_settings s WHERE s.tenant_id = agent_run.tenant_id), 30)) <= now());
CREATE POLICY key_purge ON agent_run_key TO nava_purge
  USING (EXISTS (SELECT 1 FROM agent_run r WHERE r.tenant_id = agent_run_key.tenant_id AND r.id = agent_run_key.run_id))
  WITH CHECK (false);
CREATE POLICY payload_purge ON agent_payload TO nava_purge
  USING (EXISTS (SELECT 1 FROM agent_run r WHERE r.tenant_id = agent_payload.tenant_id AND r.id = agent_payload.run_id))
  WITH CHECK (false);
CREATE POLICY turn_purge_select ON agent_turn FOR SELECT TO nava_purge
  USING (EXISTS (SELECT 1 FROM agent_run r WHERE r.tenant_id = agent_turn.tenant_id AND r.id = agent_turn.run_id));
CREATE POLICY turn_purge_update ON agent_turn FOR UPDATE TO nava_purge
  USING (content IS NOT NULL AND EXISTS (SELECT 1 FROM agent_run r WHERE r.tenant_id = agent_turn.tenant_id AND r.id = agent_turn.run_id))
  WITH CHECK (content IS NULL);

GRANT SELECT, INSERT ON agent_run, agent_run_key, agent_payload, agent_turn TO nava_worker;
GRANT UPDATE (closed_at) ON agent_run TO nava_worker;
GRANT SELECT ON tenant_ai_settings TO nava_purge;
GRANT SELECT (tenant_id, id, closed_at) ON agent_run TO nava_purge;
GRANT SELECT (tenant_id, run_id), DELETE ON agent_run_key TO nava_purge;
GRANT SELECT (tenant_id, run_id, mac), DELETE ON agent_payload TO nava_purge;
GRANT SELECT (tenant_id, run_id, turn_no), UPDATE (content) ON agent_turn TO nava_purge;

-- Tenant A: run 1 (retention 0) will end, run 2 stays open. Tenant B (no settings row, so 30 days): run 3.
INSERT INTO tenant_ai_settings VALUES ('00000000-0000-0000-0000-00000000000a', 0);
```

## Checks

```sql
-- Run after the schema, in one psql session. Expected errors are part of the output.
\set VERBOSITY sqlstate
\set QUIET off
\pset tuples_only on
\pset format unaligned
\echo 'setup'
RESET ROLE; SET app.tenant_id = '00000000-0000-0000-0000-00000000000a'; SET ROLE nava_worker;
INSERT INTO agent_run VALUES ('00000000-0000-0000-0000-00000000000a','00000000-0000-0000-0000-000000000001');
INSERT INTO agent_run_key VALUES ('00000000-0000-0000-0000-00000000000a','00000000-0000-0000-0000-000000000001',gen_random_bytes(32)) ON CONFLICT DO NOTHING;
INSERT INTO agent_payload VALUES ('00000000-0000-0000-0000-00000000000a','00000000-0000-0000-0000-000000000001',digest('a','sha256'),'json/plain','a');
INSERT INTO agent_turn VALUES ('00000000-0000-0000-0000-00000000000a','00000000-0000-0000-0000-000000000001',1,'"approved"',digest('1','sha256'));
RESET ROLE; SET app.tenant_id = '00000000-0000-0000-0000-00000000000a'; SET ROLE nava_worker;
INSERT INTO agent_run VALUES ('00000000-0000-0000-0000-00000000000a','00000000-0000-0000-0000-000000000002');
INSERT INTO agent_run_key VALUES ('00000000-0000-0000-0000-00000000000a','00000000-0000-0000-0000-000000000002',gen_random_bytes(32)) ON CONFLICT DO NOTHING;
INSERT INTO agent_payload VALUES ('00000000-0000-0000-0000-00000000000a','00000000-0000-0000-0000-000000000002',digest('a','sha256'),'json/plain','a');
INSERT INTO agent_turn VALUES ('00000000-0000-0000-0000-00000000000a','00000000-0000-0000-0000-000000000002',1,'"approved"',digest('1','sha256'));
RESET ROLE; SET app.tenant_id = '00000000-0000-0000-0000-00000000000b'; SET ROLE nava_worker;
INSERT INTO agent_run VALUES ('00000000-0000-0000-0000-00000000000b','00000000-0000-0000-0000-000000000003');
INSERT INTO agent_run_key VALUES ('00000000-0000-0000-0000-00000000000b','00000000-0000-0000-0000-000000000003',gen_random_bytes(32)) ON CONFLICT DO NOTHING;
INSERT INTO agent_payload VALUES ('00000000-0000-0000-0000-00000000000b','00000000-0000-0000-0000-000000000003',digest('a','sha256'),'json/plain','a');
INSERT INTO agent_turn VALUES ('00000000-0000-0000-0000-00000000000b','00000000-0000-0000-0000-000000000003',1,'"approved"',digest('1','sha256'));
\echo '1 same text in three runs, distinct HMACs (want 3); same content in two turns of one run (want 2)'
RESET ROLE; SELECT count(DISTINCT hmac('approved'::bytea,key,'sha256')) FROM agent_run_key;
SELECT count(DISTINCT hmac(convert_to('nava.agent_turn.v1','UTF8')||'\x00'::bytea||convert_to(n::text,'UTF8')||'\x00'::bytea||convert_to('"approved"','UTF8'),key,'sha256')) FROM agent_run_key, generate_series(1,2) n WHERE run_id='00000000-0000-0000-0000-000000000001';
\echo '2 nava_app, then nava_purge, read a key (want 42501 twice)'
RESET ROLE; SET app.tenant_id = '00000000-0000-0000-0000-00000000000a'; SET ROLE nava_app;
SELECT key FROM agent_run_key;
RESET ROLE; SET app.tenant_id = '00000000-0000-0000-0000-00000000000a'; SET ROLE nava_purge;
SELECT key FROM agent_run_key;
\echo '3 nava_purge reads a text, then the text of a turn (want 42501 twice)'
SELECT bytes FROM agent_payload;
SELECT content FROM agent_turn;
\echo '4 worker of tenant A stores a key, then a text, under a run of tenant B (want errors)'
RESET ROLE; SET app.tenant_id = '00000000-0000-0000-0000-00000000000a'; SET ROLE nava_worker;
INSERT INTO agent_run_key VALUES ('00000000-0000-0000-0000-00000000000b','00000000-0000-0000-0000-000000000003',gen_random_bytes(32)) ON CONFLICT DO NOTHING;
INSERT INTO agent_payload VALUES ('00000000-0000-0000-0000-00000000000a','00000000-0000-0000-0000-000000000003',digest('x','sha256'),'json/plain','x');
\echo '5 all runs open: purge of texts, turns, keys without WHERE (want 0, 0, 0)'
RESET ROLE; SET app.tenant_id = '00000000-0000-0000-0000-00000000000a'; SET ROLE nava_purge;
DELETE FROM agent_payload;
UPDATE agent_turn SET content = NULL;
DELETE FROM agent_run_key;
\echo '6 create repeated while the run is open (want INSERT 0 0: key kept)'
RESET ROLE; SET app.tenant_id = '00000000-0000-0000-0000-00000000000a'; SET ROLE nava_worker;
INSERT INTO agent_run_key VALUES ('00000000-0000-0000-0000-00000000000a','00000000-0000-0000-0000-000000000001',gen_random_bytes(32)) ON CONFLICT DO NOTHING;
\echo '7 runs 1 and 3 end. Texts purged, a late text arrives, then the key deletion (want 1, 1, INSERT, 23503)'
UPDATE agent_run SET closed_at = now() WHERE id = '00000000-0000-0000-0000-000000000001';
RESET ROLE; SET app.tenant_id = '00000000-0000-0000-0000-00000000000b'; SET ROLE nava_worker;
UPDATE agent_run SET closed_at = now() WHERE id = '00000000-0000-0000-0000-000000000003';
RESET ROLE; SET app.tenant_id = '00000000-0000-0000-0000-00000000000a'; SET ROLE nava_purge;
DELETE FROM agent_payload;
UPDATE agent_turn SET content = NULL;
RESET ROLE; SET app.tenant_id = '00000000-0000-0000-0000-00000000000a'; SET ROLE nava_worker;
INSERT INTO agent_payload VALUES ('00000000-0000-0000-0000-00000000000a','00000000-0000-0000-0000-000000000001',digest('late','sha256'),'json/plain','late');
RESET ROLE; SET app.tenant_id = '00000000-0000-0000-0000-00000000000a'; SET ROLE nava_purge;
DELETE FROM agent_run_key;
RESET ROLE;
SELECT 'state of run 1: texts=' || (SELECT count(*) FROM agent_payload WHERE run_id='00000000-0000-0000-0000-000000000001') || ' turn_texts=' || (SELECT count(*) FROM agent_turn WHERE run_id='00000000-0000-0000-0000-000000000001' AND content IS NOT NULL) || ' keys=' || (SELECT count(*) FROM agent_run_key WHERE run_id='00000000-0000-0000-0000-000000000001');
\echo '8 next pass (want 1, 0, 1)'
RESET ROLE; SET app.tenant_id = '00000000-0000-0000-0000-00000000000a'; SET ROLE nava_purge;
DELETE FROM agent_payload;
UPDATE agent_turn SET content = NULL;
DELETE FROM agent_run_key;
RESET ROLE;
SELECT 'state of run 1: texts=' || (SELECT count(*) FROM agent_payload WHERE run_id='00000000-0000-0000-0000-000000000001') || ' turn_texts=' || (SELECT count(*) FROM agent_turn WHERE run_id='00000000-0000-0000-0000-000000000001' AND content IS NOT NULL) || ' keys=' || (SELECT count(*) FROM agent_run_key WHERE run_id='00000000-0000-0000-0000-000000000001');
\echo '9 late text after the key is gone (want 23503)'
RESET ROLE; SET app.tenant_id = '00000000-0000-0000-0000-00000000000a'; SET ROLE nava_worker;
INSERT INTO agent_payload VALUES ('00000000-0000-0000-0000-00000000000a','00000000-0000-0000-0000-000000000001',digest('later','sha256'),'json/plain','later');
\echo '10 create repeated after the purge (want 42501, no key)'
INSERT INTO agent_run_key VALUES ('00000000-0000-0000-0000-00000000000a','00000000-0000-0000-0000-000000000001',gen_random_bytes(32)) ON CONFLICT DO NOTHING;
RESET ROLE;
SELECT 'state of run 1: texts=' || (SELECT count(*) FROM agent_payload WHERE run_id='00000000-0000-0000-0000-000000000001') || ' turn_texts=' || (SELECT count(*) FROM agent_turn WHERE run_id='00000000-0000-0000-0000-000000000001' AND content IS NOT NULL) || ' keys=' || (SELECT count(*) FROM agent_run_key WHERE run_id='00000000-0000-0000-0000-000000000001');
\echo '11 late turn after the key is gone (accepted), then the next pass (want it cleared)'
RESET ROLE; SET app.tenant_id = '00000000-0000-0000-0000-00000000000a'; SET ROLE nava_worker;
INSERT INTO agent_turn VALUES ('00000000-0000-0000-0000-00000000000a','00000000-0000-0000-0000-000000000001',2,'"approved"',digest('2','sha256'));
RESET ROLE;
SELECT 'state of run 1: texts=' || (SELECT count(*) FROM agent_payload WHERE run_id='00000000-0000-0000-0000-000000000001') || ' turn_texts=' || (SELECT count(*) FROM agent_turn WHERE run_id='00000000-0000-0000-0000-000000000001' AND content IS NOT NULL) || ' keys=' || (SELECT count(*) FROM agent_run_key WHERE run_id='00000000-0000-0000-0000-000000000001');
RESET ROLE; SET app.tenant_id = '00000000-0000-0000-0000-00000000000a'; SET ROLE nava_purge;
UPDATE agent_turn SET content = NULL;
RESET ROLE;
SELECT 'state of run 1: texts=' || (SELECT count(*) FROM agent_payload WHERE run_id='00000000-0000-0000-0000-000000000001') || ' turn_texts=' || (SELECT count(*) FROM agent_turn WHERE run_id='00000000-0000-0000-0000-000000000001' AND content IS NOT NULL) || ' keys=' || (SELECT count(*) FROM agent_run_key WHERE run_id='00000000-0000-0000-0000-000000000001');
\echo '12 nava_purge writes a text instead of NULL (want 42501)'
RESET ROLE; SET app.tenant_id = '00000000-0000-0000-0000-00000000000a'; SET ROLE nava_worker;
INSERT INTO agent_turn VALUES ('00000000-0000-0000-0000-00000000000a','00000000-0000-0000-0000-000000000001',3,'"approved"',digest('3','sha256'));
RESET ROLE; SET app.tenant_id = '00000000-0000-0000-0000-00000000000a'; SET ROLE nava_purge;
UPDATE agent_turn SET content = '1';
\echo '13 untouched: run 2 is open; run 3 ended, but its 30 days are not over (want 1, 1, 1 for both)'
RESET ROLE;
SELECT 'state of run 2: texts=' || (SELECT count(*) FROM agent_payload WHERE run_id='00000000-0000-0000-0000-000000000002') || ' turn_texts=' || (SELECT count(*) FROM agent_turn WHERE run_id='00000000-0000-0000-0000-000000000002' AND content IS NOT NULL) || ' keys=' || (SELECT count(*) FROM agent_run_key WHERE run_id='00000000-0000-0000-0000-000000000002');
RESET ROLE;
SELECT 'state of run 3: texts=' || (SELECT count(*) FROM agent_payload WHERE run_id='00000000-0000-0000-0000-000000000003') || ' turn_texts=' || (SELECT count(*) FROM agent_turn WHERE run_id='00000000-0000-0000-0000-000000000003' AND content IS NOT NULL) || ' keys=' || (SELECT count(*) FROM agent_run_key WHERE run_id='00000000-0000-0000-0000-000000000003');
```

## Output

```text
Output format is unaligned.
setup
INSERT 0 1
INSERT 0 1
INSERT 0 1
INSERT 0 1
INSERT 0 1
INSERT 0 1
INSERT 0 1
INSERT 0 1
INSERT 0 1
INSERT 0 1
INSERT 0 1
INSERT 0 1
1 same text in three runs, distinct HMACs (want 3); same content in two turns of one run (want 2)
3
2
2 nava_app, then nava_purge, read a key (want 42501 twice)
ERROR:  42501
ERROR:  42501
3 nava_purge reads a text, then the text of a turn (want 42501 twice)
ERROR:  42501
ERROR:  42501
4 worker of tenant A stores a key, then a text, under a run of tenant B (want errors)
ERROR:  42501
ERROR:  23503
5 all runs open: purge of texts, turns, keys without WHERE (want 0, 0, 0)
DELETE 0
UPDATE 0
DELETE 0
6 create repeated while the run is open (want INSERT 0 0: key kept)
INSERT 0 0
7 runs 1 and 3 end. Texts purged, a late text arrives, then the key deletion (want 1, 1, INSERT, 23503)
UPDATE 1
UPDATE 1
DELETE 1
UPDATE 1
INSERT 0 1
ERROR:  23503
state of run 1: texts=1 turn_texts=0 keys=1
8 next pass (want 1, 0, 1)
DELETE 1
UPDATE 0
DELETE 1
state of run 1: texts=0 turn_texts=0 keys=0
9 late text after the key is gone (want 23503)
ERROR:  23503
10 create repeated after the purge (want 42501, no key)
ERROR:  42501
state of run 1: texts=0 turn_texts=0 keys=0
11 late turn after the key is gone (accepted), then the next pass (want it cleared)
INSERT 0 1
state of run 1: texts=0 turn_texts=1 keys=0
UPDATE 1
state of run 1: texts=0 turn_texts=0 keys=0
12 nava_purge writes a text instead of NULL (want 42501)
INSERT 0 1
ERROR:  42501
13 untouched: run 2 is open; run 3 ended, but its 30 days are not over (want 1, 1, 1 for both)
state of run 2: texts=1 turn_texts=1 keys=1
state of run 3: texts=1 turn_texts=1 keys=1
```
