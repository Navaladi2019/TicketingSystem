# RFC-045 critique round 1: scripts behind the Postgres review

Throwaway `postgres:16.10`, 1 CPU, default settings, 2026-12-16. **Not a speed test.** Simplified: the finished-state list is per tenant, not per record type; no audit, no A1-3 count trigger. Row security was on only for the plan check (`rls.sql`).

| Order | Files |
|---|---|
| State copy (RFC) | base, rfc, trig, run |
| Finished-only copy | base, fin, trig, run |
| No triggers | base, first half of run |
| Plan with row security | rls, on the state-copy database |
| Concurrency, finished-only | base, fin, trig, then load: `pgbench -c 8 -j 1 -T 8 -D n=60` (or 300) |

| Concurrency run | Links at the end | Wrong copies |
|---|---|---|
| lock, 60 records, 3 runs | 1256 / 1117 / 1116 | 0 / 0 / 0 |
| lock, 300 records, 2 runs | 1782 / 1910 | 0 / 0 |
| no lock, 60 records, 3 runs | 1175 / 1170 / 1194 | 5 / 4 / 2 |

No failed transactions. The most links at one end was 29, so the limit of 100 was **not** reached under concurrency.

## base.sql

```sql
\set ON_ERROR_STOP on
CREATE TABLE records(tenant_id uuid, id uuid, state text, PRIMARY KEY(tenant_id,id));
CREATE TABLE finished(tenant_id uuid, state text, PRIMARY KEY(tenant_id,state));
CREATE TABLE record_links(tenant_id uuid, id uuid DEFAULT gen_random_uuid(), source_record_id uuid, target_record_id uuid, link_type text,
  single_target boolean not null default true,
  source_state text COLLATE "C", target_state text COLLATE "C", PRIMARY KEY(tenant_id,id),
  FOREIGN KEY(tenant_id,source_record_id) REFERENCES records, FOREIGN KEY(tenant_id,target_record_id) REFERENCES records);
CREATE UNIQUE INDEX l_source_type ON record_links(tenant_id,source_record_id,link_type,target_record_id);
CREATE INDEX l_from_source ON record_links(tenant_id,source_record_id,link_type,target_state,target_record_id);
CREATE INDEX l_from_target ON record_links(tenant_id,target_record_id,link_type,source_state,source_record_id);
CREATE INDEX l_own_source ON record_links(tenant_id,source_record_id) WHERE source_state IS NOT NULL;
CREATE INDEX l_own_target ON record_links(tenant_id,target_record_id) WHERE target_state IS NOT NULL;
CREATE UNIQUE INDEX l_single_target ON record_links(tenant_id,link_type,source_record_id) WHERE single_target;
CREATE FUNCTION u(i int) RETURNS uuid LANGUAGE sql IMMUTABLE AS $$ SELECT md5(i::text)::uuid $$;
INSERT INTO finished VALUES (u(0),'cancelled'),(u(0),'closed'),(u(0),'resolved');
```

## rfc.sql

```sql
CREATE FUNCTION stamp_new() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE e uuid; s text; n int;
BEGIN
  NEW.source_state := NULL; NEW.target_state := NULL;
  FOREACH e IN ARRAY ARRAY[least(NEW.source_record_id,NEW.target_record_id),greatest(NEW.source_record_id,NEW.target_record_id)] LOOP
    IF e = NEW.source_record_id THEN
      SELECT count(*) INTO n FROM (SELECT 1 FROM record_links WHERE tenant_id=NEW.tenant_id AND source_record_id=e AND source_state IS NOT NULL LIMIT 100) x;
    ELSE
      SELECT count(*) INTO n FROM (SELECT 1 FROM record_links WHERE tenant_id=NEW.tenant_id AND target_record_id=e AND target_state IS NOT NULL LIMIT 100) x;
    END IF;
    CONTINUE WHEN n >= 100;
    SELECT state INTO s FROM records WHERE tenant_id=NEW.tenant_id AND id=e FOR SHARE;
    IF e = NEW.source_record_id THEN NEW.source_state := s; ELSE NEW.target_state := s; END IF;
  END LOOP;
  RETURN NEW;
END $f$;
CREATE FUNCTION stamp_state() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
  PERFORM 1 FROM (SELECT id FROM record_links WHERE tenant_id=NEW.tenant_id AND
     ((source_record_id=NEW.id AND source_state IS NOT NULL) OR (target_record_id=NEW.id AND target_state IS NOT NULL)) ORDER BY id FOR NO KEY UPDATE) x;
  UPDATE record_links SET source_state=NEW.state WHERE tenant_id=NEW.tenant_id AND source_record_id=NEW.id AND source_state IS NOT NULL;
  UPDATE record_links SET target_state=NEW.state WHERE tenant_id=NEW.tenant_id AND target_record_id=NEW.id AND target_state IS NOT NULL;
  RETURN NULL;
END $f$;
```

## fin.sql

```sql
-- finished-only copy: filled only while the record is in a listed finished state
CREATE FUNCTION fin(t uuid, s text) RETURNS text LANGUAGE sql STABLE AS $$ SELECT f.state FROM finished f WHERE f.tenant_id=t AND f.state=s $$;
CREATE FUNCTION stamp_new() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE e uuid; s text; n int;
BEGIN
  NEW.source_state := NULL; NEW.target_state := NULL;
  FOREACH e IN ARRAY ARRAY[least(NEW.source_record_id,NEW.target_record_id),greatest(NEW.source_record_id,NEW.target_record_id)] LOOP
    SELECT fin(NEW.tenant_id,state) INTO s FROM records WHERE tenant_id=NEW.tenant_id AND id=e;
    CONTINUE WHEN s IS NULL;           -- unfinished: no lock, no copy
    IF e = NEW.source_record_id THEN
      SELECT count(*) INTO n FROM (SELECT 1 FROM record_links WHERE tenant_id=NEW.tenant_id AND source_record_id=e AND source_state IS NOT NULL AND NOT single_target LIMIT 100) x;
      CONTINUE WHEN n >= 100 AND NOT NEW.single_target;
    ELSE
      SELECT count(*) INTO n FROM (SELECT 1 FROM record_links WHERE tenant_id=NEW.tenant_id AND target_record_id=e AND target_state IS NOT NULL LIMIT 100) x;
      CONTINUE WHEN n >= 100;
    END IF;
    SELECT state INTO s FROM records WHERE tenant_id=NEW.tenant_id AND id=e FOR SHARE;
    s := fin(NEW.tenant_id,s);
    IF e = NEW.source_record_id THEN NEW.source_state := s; ELSE NEW.target_state := s; END IF;
  END LOOP;
  RETURN NEW;
END $f$;
CREATE FUNCTION stamp_state() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE s text := fin(NEW.tenant_id,NEW.state); src uuid[]; tgt uuid[];
BEGIN
  IF s IS NULL AND fin(NEW.tenant_id,OLD.state) IS NULL AND NOT EXISTS (SELECT 1 FROM record_links WHERE tenant_id=NEW.tenant_id AND source_record_id=NEW.id AND source_state IS NOT NULL)
     AND NOT EXISTS (SELECT 1 FROM record_links WHERE tenant_id=NEW.tenant_id AND target_record_id=NEW.id AND target_state IS NOT NULL) THEN RETURN NULL; END IF;
  SELECT array_agg(id) INTO src FROM (
    SELECT id FROM record_links WHERE tenant_id=NEW.tenant_id AND source_record_id=NEW.id AND source_state IS NOT NULL
    UNION SELECT id FROM record_links WHERE s IS NOT NULL AND tenant_id=NEW.tenant_id AND source_record_id=NEW.id AND single_target
    UNION (SELECT id FROM record_links WHERE s IS NOT NULL AND tenant_id=NEW.tenant_id AND source_record_id=NEW.id AND NOT single_target AND source_state IS NULL
       LIMIT greatest(0,100-(SELECT count(*) FROM record_links WHERE tenant_id=NEW.tenant_id AND source_record_id=NEW.id AND source_state IS NOT NULL AND NOT single_target)))) x;
  SELECT array_agg(id) INTO tgt FROM (
    SELECT id FROM record_links WHERE tenant_id=NEW.tenant_id AND target_record_id=NEW.id AND target_state IS NOT NULL
    UNION (SELECT id FROM record_links WHERE s IS NOT NULL AND tenant_id=NEW.tenant_id AND target_record_id=NEW.id AND target_state IS NULL
       LIMIT greatest(0,100-(SELECT count(*) FROM record_links WHERE tenant_id=NEW.tenant_id AND target_record_id=NEW.id AND target_state IS NOT NULL)))) x;
  PERFORM 1 FROM (SELECT id FROM record_links WHERE tenant_id=NEW.tenant_id AND id = ANY(src||tgt) ORDER BY id FOR NO KEY UPDATE) x;
  UPDATE record_links SET source_state=s WHERE tenant_id=NEW.tenant_id AND id=ANY(src) AND source_state IS DISTINCT FROM s;
  UPDATE record_links SET target_state=s WHERE tenant_id=NEW.tenant_id AND id=ANY(tgt) AND target_state IS DISTINCT FROM s;
  RETURN NULL;
END $f$;
```

## trig.sql

```sql
CREATE TRIGGER a BEFORE INSERT ON record_links FOR EACH ROW EXECUTE FUNCTION stamp_new();
CREATE TRIGGER b AFTER UPDATE OF state ON records FOR EACH ROW WHEN (OLD.state IS DISTINCT FROM NEW.state) EXECUTE FUNCTION stamp_state();
```

## run.sql

```sql
\set ON_ERROR_STOP on
-- org=1; tickets 2..20001 new, linked to the org, plus two other links each (type rel, many-to-many)
INSERT INTO records SELECT u(0),u(1),'active' UNION ALL SELECT u(0),u(g),'new' FROM generate_series(2,20001) g;
INSERT INTO record_links(tenant_id,source_record_id,target_record_id,link_type,single_target) SELECT u(0),u(g),u(1),'for',true FROM generate_series(2,20001) g;
INSERT INTO record_links(tenant_id,source_record_id,target_record_id,link_type,single_target) SELECT u(0),u(g),u(2+(g*7+k*13)%20000),'rel',false FROM generate_series(2,20001) g, generate_series(1,2) k WHERE u(g)<>u(2+(g*7+k*13)%20000) ON CONFLICT DO NOTHING;
VACUUM ANALYZE; CHECKPOINT;
\echo == life of 2,000 tickets: 5 state changes; link rows rewritten, WAL after a checkpoint
SELECT pg_stat_reset() \g /dev/null
SELECT pg_current_wal_insert_lsn() l0 \gset
DO $$ DECLARE s text; i int; BEGIN FOREACH s IN ARRAY ARRAY['assigned','in_progress','waiting','resolved','closed'] LOOP
 FOR i IN 2..2001 LOOP UPDATE records SET state=s WHERE tenant_id=u(0) AND id=u(i); END LOOP; END LOOP; END $$;
SELECT pg_size_pretty(pg_current_wal_insert_lsn()-:'l0'::pg_lsn) wal;
SELECT pg_stat_force_next_flush() \g /dev/null
SELECT n_tup_upd link_rows_rewritten, n_tup_hot_upd hot FROM pg_stat_user_tables WHERE relname='record_links';
\echo == org (unlisted states) changes state
SELECT n_tup_upd b FROM pg_stat_user_tables WHERE relname='record_links' \gset
UPDATE records SET state='suspended' WHERE id=u(1);
SELECT pg_stat_force_next_flush() \g /dev/null
SELECT n_tup_upd-:b org_change_rows FROM pg_stat_user_tables WHERE relname='record_links';
UPDATE records SET state='closed' WHERE id<>u(1) AND state<>'closed';
VACUUM ANALYZE;
\echo == wrong copies
SELECT count(*) FROM record_links l JOIN records s ON s.id=l.source_record_id JOIN records t ON t.id=l.target_record_id WHERE source_state<>s.state OR target_state<>t.state;
\echo == case A: ticket 5 gets 150 rel links first, then (re)links to org2; is its org copy filled?
INSERT INTO records SELECT u(0),u(g),'new' FROM generate_series(30000,30200) g;
INSERT INTO record_links(tenant_id,source_record_id,target_record_id,link_type,single_target) SELECT u(0),u(30000),u(g),'rel',false FROM generate_series(30001,30150) g;
INSERT INTO record_links(tenant_id,source_record_id,target_record_id,link_type,single_target) VALUES (u(0),u(30000),u(1),'for',true);
UPDATE records SET state='closed' WHERE id=u(30000);
SELECT coalesce(source_state,'EMPTY') org_link_copy FROM record_links WHERE source_record_id=u(30000) AND link_type='for';
SELECT count(source_state) copies_on_ticket FROM record_links WHERE source_record_id=u(30000);
```

## rls.sql

```sql
\set ON_ERROR_STOP on
SELECT proname,proleakproof FROM pg_proc WHERE proname IN ('texteq','text_lt','text_gt','uuid_eq') ORDER BY 1;
ALTER TABLE record_links ENABLE ROW LEVEL SECURITY; ALTER TABLE record_links FORCE ROW LEVEL SECURITY;
CREATE POLICY p ON record_links FOR SELECT TO app USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
GRANT SELECT ON record_links TO app; GRANT EXECUTE ON FUNCTION u TO app;
DELETE FROM record_links WHERE source_record_id=u(30000); VACUUM ANALYZE record_links;
\set q 'SELECT source_record_id FROM record_links WHERE tenant_id=md5(\'0\')::uuid AND target_record_id=md5(\'1\')::uuid AND link_type=\'for\' AND source_state '
SET ROLE app; SET app.tenant_id='cfcd2084-95d5-65ef-66e7-dff9f98764da';
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF,SUMMARY OFF) :q IS NULL UNION ALL :q < 'cancelled' UNION ALL :q > 'cancelled' AND source_state<'closed' UNION ALL :q > 'closed' AND source_state<'resolved' UNION ALL :q > 'resolved';
RESET ROLE;
\echo same, without row security (superuser)
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF,SUMMARY OFF) :q IS NULL UNION ALL :q < 'cancelled' UNION ALL :q > 'cancelled' AND source_state<'closed' UNION ALL :q > 'closed' AND source_state<'resolved' UNION ALL :q > 'resolved';
```

## load.sql

```sql
\set op random(1,10)
\set a random(1,:n)
\set b random(1,:n)
\set s random(1,4)
\if :op <= 5
UPDATE records SET state=(ARRAY['new','closed','on_hold','resolved'])[:s] WHERE tenant_id=u(0) AND id=u(:a);
\elif :op <= 9
INSERT INTO record_links(tenant_id,source_record_id,target_record_id,link_type,single_target) SELECT u(0),u(:a),u(:b),'rel',false WHERE :a<>:b ON CONFLICT DO NOTHING;
\else
BEGIN;
SELECT 1 FROM records WHERE tenant_id=u(0) AND id IN (u(:a),u(:b)) ORDER BY id FOR UPDATE;
DELETE FROM record_links WHERE tenant_id=u(0) AND source_record_id=u(:a) AND target_record_id=u(:b);
COMMIT;
\endif
```
