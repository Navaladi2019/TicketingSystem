# RFC-045: functional check of the state copy

**In one line:** the index goes straight to the unfinished links, a busy record updates only 100 links, and the share lock is what keeps copies right when things happen at once.

Throwaway `postgres:16.10` container, default settings, TICK-1592, 2026-12-16. **This is not a speed test:** no timing is reported. The tables are cut down: no row security, no audit, whole-number ids.

## Results at 20,000 links

| Check | Result |
|---|---|
| 20,000 tickets linked to one organization | 20,000 copies at the ticket end, 100 at the organization end |
| "Unfinished" with all 20,000 closed | 0 links found, 10 index pages, index-only |
| One ticket in `on_hold`, which no list names | Found; gone again once closed |
| The organization changes state | 100 link rows updated |
| 5,000 tickets opened and closed, no vacuum | First read 67 pages in the affected range, second 27 |
| Wrong copies at the end | 0 |

## Results with changes at the same time

8 clients, 8 seconds a run: half state changes, 40% new links, 10% removed links. "Wrong" = a filled copy that differs from its record's state.

| `FOR SHARE` in the insert trigger | Records | Transactions | Links at the end | Wrong copies |
|---|---|---|---|---|
| yes | 60 | 6408 | 1607 | 0 |
| yes | 60 | 6643 | 1679 | 0 |
| yes | 60 | 6404 | 1634 | 0 |
| yes | 60 | 4271 | 1299 | 0 |
| yes | 60 | 3519 | 1102 | 0 |
| yes | 60 | 6011 | 1615 | 0 |
| yes | 150 | 8943 | 3232 | 0 |
| yes | 150 | 9420 | 3380 | 0 |
| **no** | 60 | 7461 | 1804 | 2 |
| **no** | 60 | 7174 | 1814 | 4 |
| **no** | 60 | 6723 | 1660 | 1 |
| **no** | 60 | 7859 | 1874 | 0 |
| **no** | 60 | 6561 | 1699 | 4 |
| **no** | 60 | 6686 | 1694 | 0 |
| **no** | 150 | 8959 | 3156 | 7 |
| **no** | 150 | 2772 | 1062 | 8 |

**No deadlock in any run.**

**Not covered:** records with over 100 links while changes run at the same time, several links added by one action, row security, the count trigger of A1-3, and any time.

**One set of runs was thrown away.** It was labelled "with the lock" but a failed earlier script had left the version without it in place. It showed 1 wrong copy. The runs above read the installed function before each run.

## Tables, triggers and single-client checks

```sql
\set ON_ERROR_STOP on
CREATE TABLE records(tenant_id int, id int, state text, title text, version int default 0, PRIMARY KEY(tenant_id,id));
CREATE TABLE record_links(tenant_id int, id int GENERATED ALWAYS AS IDENTITY, source_record_id int, target_record_id int, link_type text,
  source_state text COLLATE "C", target_state text COLLATE "C",
  PRIMARY KEY(tenant_id,id),
  FOREIGN KEY(tenant_id,source_record_id) REFERENCES records, FOREIGN KEY(tenant_id,target_record_id) REFERENCES records);
CREATE UNIQUE INDEX l_source_type ON record_links(tenant_id,source_record_id,link_type,target_record_id);
CREATE INDEX l_from_source ON record_links(tenant_id,source_record_id,link_type,target_state,target_record_id);
CREATE INDEX l_from_target ON record_links(tenant_id,target_record_id,link_type,source_state,source_record_id);
CREATE INDEX l_own_source ON record_links(tenant_id,source_record_id) WHERE source_state IS NOT NULL;
CREATE INDEX l_own_target ON record_links(tenant_id,target_record_id) WHERE target_state IS NOT NULL;
CREATE FUNCTION stamp_new() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE e int; s text; n int;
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
CREATE TRIGGER a BEFORE INSERT ON record_links FOR EACH ROW EXECUTE FUNCTION stamp_new();
CREATE FUNCTION stamp_state() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
  PERFORM 1 FROM (SELECT id FROM record_links WHERE tenant_id=NEW.tenant_id AND
     ((source_record_id=NEW.id AND source_state IS NOT NULL) OR (target_record_id=NEW.id AND target_state IS NOT NULL))
     ORDER BY id FOR NO KEY UPDATE) x;
  UPDATE record_links SET source_state=NEW.state WHERE tenant_id=NEW.tenant_id AND source_record_id=NEW.id AND source_state IS NOT NULL;
  UPDATE record_links SET target_state=NEW.state WHERE tenant_id=NEW.tenant_id AND target_record_id=NEW.id AND target_state IS NOT NULL;
  RETURN NULL;
END $f$;
CREATE TRIGGER b AFTER UPDATE OF state ON records FOR EACH ROW WHEN (OLD.state IS DISTINCT FROM NEW.state) EXECUTE FUNCTION stamp_state();
-- org 1, 20,000 closed tickets linked to it (ticket = source)
INSERT INTO records SELECT 1,1,'active','org' UNION ALL SELECT 1,g,'closed','t' FROM generate_series(2,20001) g;
INSERT INTO record_links(tenant_id,source_record_id,target_record_id,link_type) SELECT 1,g,1,'for' FROM generate_series(2,20001) g;
VACUUM ANALYZE;
\echo == budget: org-end copies (want 100) and ticket-end copies (want 20000)
SELECT count(target_state) org_end, count(source_state) ticket_end FROM record_links;
CREATE VIEW q AS
 SELECT source_record_id id FROM (
  (SELECT source_record_id FROM record_links WHERE tenant_id=1 AND target_record_id=1 AND link_type='for' AND source_state IS NULL LIMIT 1001) UNION ALL
  (SELECT source_record_id FROM record_links WHERE tenant_id=1 AND target_record_id=1 AND link_type='for' AND source_state < 'cancelled' LIMIT 1001) UNION ALL
  (SELECT source_record_id FROM record_links WHERE tenant_id=1 AND target_record_id=1 AND link_type='for' AND source_state > 'cancelled' AND source_state < 'closed' LIMIT 1001) UNION ALL
  (SELECT source_record_id FROM record_links WHERE tenant_id=1 AND target_record_id=1 AND link_type='for' AND source_state > 'closed' AND source_state < 'resolved' LIMIT 1001) UNION ALL
  (SELECT source_record_id FROM record_links WHERE tenant_id=1 AND target_record_id=1 AND link_type='for' AND source_state > 'resolved' LIMIT 1001)) u LIMIT 1001;
\echo == none unfinished
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING OFF, SUMMARY OFF) SELECT * FROM q;
\echo == all links of the type, for comparison
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING OFF, SUMMARY OFF) SELECT r.id FROM record_links l JOIN records r ON r.tenant_id=1 AND r.id=l.source_record_id AND r.state<>'closed' WHERE l.tenant_id=1 AND l.target_record_id=1 AND link_type='for';
\echo == unknown state on_hold counts as unfinished
UPDATE records SET state='on_hold' WHERE id=777; SELECT * FROM q; UPDATE records SET state='closed' WHERE id=777; SELECT count(*) after_close FROM q;
\echo == org state change touches 100 links
UPDATE records SET state='suspended' WHERE id=1;
SELECT target_state, count(*) FROM record_links GROUP BY 1 ORDER BY 1;
\echo == dead entries: open 5000, close them, no vacuum, evaluate twice
ALTER TABLE record_links SET (autovacuum_enabled=off);
UPDATE records SET state='new' WHERE id BETWEEN 2 AND 5001;
UPDATE records SET state='closed' WHERE id BETWEEN 2 AND 5001;
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING OFF, SUMMARY OFF) SELECT * FROM q;
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING OFF, SUMMARY OFF) SELECT * FROM q;
SELECT count(*) stale FROM record_links l JOIN records s ON s.id=l.source_record_id JOIN records t ON t.id=l.target_record_id WHERE source_state<>s.state OR target_state<>t.state;
```

## Load (`pgbench -c 8 -j 2 -T 8 -D n=<records>`)

```sql
\set op random(1,10)
\set a random(1,:n)
\set b random(1,:n)
\set s random(1,3)
\if :op <= 5
UPDATE records SET state=(ARRAY['new','closed','on_hold'])[:s], version=version+1 WHERE tenant_id=1 AND id=:a;
\elif :op <= 9
INSERT INTO record_links(tenant_id,source_record_id,target_record_id,link_type) SELECT 1,:a,:b,'for' WHERE :a<>:b ON CONFLICT DO NOTHING;
\else
BEGIN;
SELECT 1 FROM records WHERE tenant_id=1 AND id IN (:a,:b) ORDER BY id FOR UPDATE;
DELETE FROM record_links WHERE tenant_id=1 AND source_record_id=:a AND target_record_id=:b;
COMMIT;
\endif

-- afterwards
SELECT count(*) FROM record_links l
  JOIN records s ON s.id=l.source_record_id JOIN records t ON t.id=l.target_record_id
 WHERE source_state<>s.state OR target_state<>t.state;
```
