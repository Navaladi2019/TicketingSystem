# RFC-045 revision 2: functional check

**In one line:** the finished-only copy stayed exact or empty, and the proposed lock order never deadlocked, in 11 fixed-order cases and 12 mixed runs.

Throwaway `postgres:16.10`, 2 CPUs, 2026-12-16. **Not a speed test:** no timing is reported. Forced row security; roles `app` and `wrk` stand for `nava_app` and `nava_worker`, `mig` for the migrator; a count trigger like A1-3's. Simplified: whole-number ids, no audit, no outbox.

**Not covered:** uuid ids, audit, real sizes, time, the second level, and deadlocks between actions that unlink from each other's records, which the RFC accepts.

## One client (`v2single.sql`)

```text
== 20,000 tickets closed; copies at the ticket end, at the organization end
 count | count 
-------+-------
 20000 |     0
(1 row)

== candidates of "unfinished": empty copy, code not skippable (none), code newer than the version knows
                                                           QUERY PLAN                                                           
--------------------------------------------------------------------------------------------------------------------------------
 Append (actual rows=0 loops=1)
   Buffers: shared hit=8
   ->  Result (actual rows=0 loops=1)
         One-Time Filter: ((NULLIF(current_setting('a.t'::text, true), ''::text))::integer = 1)
         Buffers: shared hit=5
         ->  Index Only Scan using l_from_target on record_links (actual rows=0 loops=1)
               Index Cond: ((tenant_id = 1) AND (target_record_id = 1) AND (link_type = 'for'::text) AND (source_code IS NULL))
               Heap Fetches: 0
               Buffers: shared hit=5
   ->  Result (actual rows=0 loops=1)
         One-Time Filter: ((NULLIF(current_setting('a.t'::text, true), ''::text))::integer = 1)
         Buffers: shared hit=3
         ->  Index Only Scan using l_from_target on record_links record_links_1 (actual rows=0 loops=1)
               Index Cond: ((tenant_id = 1) AND (target_record_id = 1) AND (link_type = 'for'::text) AND (source_code > 3))
               Heap Fetches: 0
               Buffers: shared hit=3
 Planning:
   Buffers: shared hit=16
(18 rows)

== owner bug: ticket with 150 other links, organization link last, then closes
 org_link_copy 
---------------
             1
(1 row)

 copies 
--------
    101
(1 row)

 copies_after_reopen 
---------------------
                   0
(1 row)

== organization with 20,001 links finishes: link rows changed, buffers
                                           QUERY PLAN                                           
------------------------------------------------------------------------------------------------
 Update on records (actual rows=0 loops=1)
   Buffers: shared hit=10
   ->  Result (actual rows=1 loops=1)
         One-Time Filter: ((NULLIF(current_setting('a.t'::text, true), ''::text))::integer = 1)
         Buffers: shared hit=3
         ->  Index Scan using records_pkey on records (actual rows=1 loops=1)
               Index Cond: ((tenant_id = 1) AND (id = 1))
               Buffers: shared hit=3
 Trigger b: calls=1
 Trigger z: calls=1
(10 rows)

 org_end 
---------
     100
(1 row)

== shared name: closed leaves the ticket list, stays in the site list
by code (skip 3 only): want the ticket 40001 alone
 source_record_id | source_code 
------------------+-------------
            40001 |           1
(1 row)

== wrong role: must be an error
ERROR:  link copies: role mig can not see the links of this record
CONTEXT:  PL/pgSQL function links_guard(integer) line 3 at RAISE
SQL statement "SELECT links_guard(t)"
PL/pgSQL function sync_copies(integer,integer[]) line 4 at PERFORM
SQL statement "SELECT sync_copies(NEW.tenant_id, ARRAY[NEW.id])"
PL/pgSQL function on_state() line 1 at PERFORM
== right role, wrong tenant setting on a direct call: must be an error
ERROR:  link copies: role wrk can not see the links of this record
CONTEXT:  PL/pgSQL function links_guard(integer) line 3 at RAISE
SQL statement "SELECT links_guard(t)"
PL/pgSQL function sync_copies(integer,integer[]) line 4 at PERFORM
== tenant 2: no row of tenant 1 visible or changeable
 count 
-------
     0
(1 row)

== wrong copies
 count 
-------
     0
(1 row)

```

## Two sessions in a fixed order (`v2two.sh`), 3 rounds

`copies` lists each link as source/target: `-` is empty, `1` is "ticket, closed". Case 6a breaks the proposed order on purpose.

| Case and result | Rounds |
|---|---|
| after the fill: 1 | 6 |
| 1 state change then second link / other end closes · deadlock=0 other_errors=0 wrong=0 copies=1/1 1/- | 3 |
| 10 fill holds an empty link / ticket reopened · deadlock=0 other_errors=0 wrong=0 copies=-/- | 3 |
| 11 publish adds closed, not committed / ticket closes · deadlock=0 other_errors=0 wrong=0 copies=-/- | 3 |
| 2 same assignee, count rows · deadlock=0 other_errors=0 wrong=0 copies=1/- | 3 |
| 3 save queues a workflow / linked action · deadlock=0 other_errors=0 wrong=0 copies=1/1 | 3 |
| 4 unlink then state change / other end closes · deadlock=0 other_errors=0 wrong=0 copies=1/1 | 3 |
| 5 two actions link to each other's record · deadlock=0 other_errors=0 wrong=0 copies=1/- 1/1 | 3 |
| 6a same link added twice, record saved FIRST (not allowed) · deadlock=1 other_errors=0 wrong=0 copies=1/- 1/- | 3 |
| 6b the same, links before the save (the rule) · deadlock=0 other_errors=0 wrong=0 copies=1/1 1/1 | 3 |
| 7 link added to a finished ticket / ticket reopened, WITH lock · deadlock=0 other_errors=0 wrong=0 copies=-/- | 3 |
| 8 ticket being edited / single link added: left empty · deadlock=0 other_errors=0 wrong=0 copies=-/- | 3 |
| 9 ticket finishing / fill starts meanwhile · deadlock=0 other_errors=0 wrong=0 copies=1/- | 3 |

Control for case 7, with the lock taken out of the insert trigger:

```text
7c CONTROL without lock | deadlock=0 other_errors=0 wrong=1 copies=1/-
7c CONTROL without lock | deadlock=0 other_errors=0 wrong=1 copies=1/-
7c CONTROL without lock | deadlock=0 other_errors=0 wrong=1 copies=1/-
```

## Mixed load, 8 clients, 8 seconds a run

Columns: links, the most links at one organization, the most copies at an organization's end, wrong copies, and finished tickets whose single organization link has an empty copy.

```text
With list changes and the fill, 5 runs (transcribed):
1: links=1727 most=361 copies=100 wrong=0 empty=0 of 85
2: links=1531 most=341 copies=100 wrong=0 empty=48 of 171
3: links=1461 most=323 copies=4 wrong=0 empty=12 of 175
4: links=1533 most=359 copies=100 wrong=0 empty=95 of 191
5: links=1525 most=346 copies=100 wrong=0 empty=46 of 202

The same, one more run:
run 1 | links=1267 most_at_one_org=289 most_copies_one_end_many=100 wrong=0 finished_single_empty=0 of 78 |  processed: 2652 number of failed transactions: 0 (0.000%)  retried: 0 (0.000%) 
0

The same, then a full fill:
run 1 | links=1228 most_at_one_org=291 most_copies_one_end_many=100 wrong=0 finished_single_empty=1 of 76 |  processed: 2603 number of failed transactions: 0 (0.000%)  retried: 0 (0.000%) 
  after a full fill | links=1228 most_at_one_org=291 most_copies_one_end_many=100 wrong=0 finished_single_empty=0 of 76
run 2 | links=1257 most_at_one_org=290 most_copies_one_end_many=100 wrong=0 finished_single_empty=0 of 69 |  processed: 2587 number of failed transactions: 0 (0.000%)  retried: 0 (0.000%) 
  after a full fill | links=1257 most_at_one_org=290 most_copies_one_end_many=100 wrong=0 finished_single_empty=0 of 69
run 3 | links=1166 most_at_one_org=283 most_copies_one_end_many=100 wrong=0 finished_single_empty=0 of 66 |  processed: 2431 number of failed transactions: 0 (0.000%)  retried: 0 (0.000%) 
  after a full fill | links=1166 most_at_one_org=283 most_copies_one_end_many=100 wrong=0 finished_single_empty=0 of 66
0

Without list changes:
run 1 | links=1109 most_at_one_org=286 most_copies_one_end_many=3 wrong=0 finished_single_empty=0 of 118 |  processed: 2136 number of failed transactions: 0 (0.000%)  retried: 0 (0.000%) 
run 2 | links=1172 most_at_one_org=293 most_copies_one_end_many=100 wrong=0 finished_single_empty=0 of 141 |  processed: 2279 number of failed transactions: 0 (0.000%)  retried: 0 (0.000%) 
run 3 | links=1142 most_at_one_org=267 most_copies_one_end_many=100 wrong=0 finished_single_empty=0 of 122 |  processed: 2347 number of failed transactions: 0 (0.000%)  retried: 0 (0.000%) 
0
after a full fill | links=1142 most_at_one_org=267 most_copies_one_end_many=100 wrong=0 finished_single_empty=0 of 122
```

A line with only `0` is the number of deadlocks in the server log.

**Why copies were empty in the first block:** the load switches `resolved` on and off the list, and its fill covers only random parts. A full fill brings the number to 0.

## v2.sql

```sql
\set ON_ERROR_STOP on
DO $$ BEGIN CREATE ROLE app; CREATE ROLE wrk; CREATE ROLE mig NOBYPASSRLS; EXCEPTION WHEN duplicate_object THEN NULL; END $$;
GRANT ALL ON SCHEMA public TO mig; GRANT app, wrk, mig TO postgres;
DROP TABLE IF EXISTS record_links, record_link_types, finished_states, cnt, records CASCADE;
DROP FUNCTION IF EXISTS fin, links_guard, sync_copies, on_state, on_link, cnt_f, fill_batch CASCADE;
SET ROLE mig;
CREATE TABLE records(tenant_id int, id int, def int NOT NULL, state text, assignee int, title text, version int DEFAULT 0, PRIMARY KEY(tenant_id,id));
CREATE INDEX records_list_state ON records(tenant_id,def,state,id);
CREATE TABLE finished_states(tenant_id int, def int, state text, code int NOT NULL, listed boolean NOT NULL, PRIMARY KEY(tenant_id,def,state), UNIQUE(tenant_id,code));
CREATE TABLE record_link_types(tenant_id int, key text, single_source boolean NOT NULL, single_target boolean NOT NULL, PRIMARY KEY(tenant_id,key), UNIQUE(tenant_id,key,single_source,single_target));
CREATE TABLE record_links(tenant_id int, id int GENERATED ALWAYS AS IDENTITY, source_record_id int, target_record_id int, link_type text,
  single_source boolean, single_target boolean, source_code int, target_code int, PRIMARY KEY(tenant_id,id),
  FOREIGN KEY(tenant_id,source_record_id) REFERENCES records, FOREIGN KEY(tenant_id,target_record_id) REFERENCES records);
CREATE UNIQUE INDEX l_source_type ON record_links(tenant_id,source_record_id,link_type,target_record_id);
CREATE INDEX l_from_source ON record_links(tenant_id,source_record_id,link_type,target_code,target_record_id);
CREATE INDEX l_from_target ON record_links(tenant_id,target_record_id,link_type,source_code,source_record_id);
CREATE INDEX l_own_source ON record_links(tenant_id,source_record_id) WHERE source_code IS NOT NULL;
CREATE INDEX l_own_target ON record_links(tenant_id,target_record_id) WHERE target_code IS NOT NULL;
CREATE UNIQUE INDEX l_single_source ON record_links(tenant_id,link_type,target_record_id) WHERE single_source;
CREATE UNIQUE INDEX l_single_target ON record_links(tenant_id,link_type,source_record_id) WHERE single_target;
CREATE TABLE cnt(tenant_id int, assignee int, state text, n int, PRIMARY KEY(tenant_id,assignee,state));

-- the record's code, or none: only while its state is listed as finished
CREATE FUNCTION fin(t int, d int, s text) RETURNS int LANGUAGE sql STABLE AS $$ SELECT code FROM finished_states WHERE tenant_id=t AND def=d AND state=s AND listed $$;

CREATE FUNCTION links_guard(t int) RETURNS void LANGUAGE plpgsql AS $f$ BEGIN
  IF row_security_active('record_links') AND (current_user NOT IN ('app','wrk') OR current_setting('a.t',true) IS DISTINCT FROM t::text) THEN
    RAISE EXCEPTION 'link copies: role % can not see the links of this record', current_user; END IF; END $f$;

-- Brings the copies of these records (already locked by the caller) up to date.
-- Every link row it changes is locked first, in id order, across all records.
CREATE FUNCTION sync_copies(t int, rids int[]) RETURNS int LANGUAGE plpgsql AS $f$
DECLARE src int[]; tgt int[]; n int; m int;
BEGIN
  PERFORM links_guard(t);
  WITH r AS MATERIALIZED (SELECT id, fin(t,def,state) AS c FROM records WHERE tenant_id=t AND id=ANY(rids))
  SELECT (SELECT array_agg(x.id) FROM r CROSS JOIN LATERAL (
            SELECT l.id FROM record_links l WHERE l.tenant_id=t AND l.source_record_id=r.id AND l.source_code IS NOT NULL AND l.source_code IS DISTINCT FROM r.c
            UNION SELECT l.id FROM record_link_types k JOIN record_links l ON l.tenant_id=t AND l.link_type=k.key AND l.source_record_id=r.id AND l.single_target
              WHERE r.c IS NOT NULL AND k.tenant_id=t AND k.single_target AND l.source_code IS NULL
            UNION (SELECT l.id FROM record_links l WHERE r.c IS NOT NULL AND l.tenant_id=t AND l.source_record_id=r.id AND l.source_code IS NULL AND l.single_target IS NOT TRUE
              LIMIT greatest(0,100-(SELECT count(*) FROM record_links f WHERE f.tenant_id=t AND f.source_record_id=r.id AND f.source_code IS NOT NULL AND f.single_target IS NOT TRUE)))) x),
         (SELECT array_agg(x.id) FROM r CROSS JOIN LATERAL (
            SELECT l.id FROM record_links l WHERE l.tenant_id=t AND l.target_record_id=r.id AND l.target_code IS NOT NULL AND l.target_code IS DISTINCT FROM r.c
            UNION SELECT l.id FROM record_link_types k JOIN record_links l ON l.tenant_id=t AND l.link_type=k.key AND l.target_record_id=r.id AND l.single_source
              WHERE r.c IS NOT NULL AND k.tenant_id=t AND k.single_source AND l.target_code IS NULL
            UNION (SELECT l.id FROM record_links l WHERE r.c IS NOT NULL AND l.tenant_id=t AND l.target_record_id=r.id AND l.target_code IS NULL AND l.single_source IS NOT TRUE
              LIMIT greatest(0,100-(SELECT count(*) FROM record_links f WHERE f.tenant_id=t AND f.target_record_id=r.id AND f.target_code IS NOT NULL AND f.single_source IS NOT TRUE)))) x)
    INTO src, tgt;
  IF src IS NULL AND tgt IS NULL THEN RETURN 0; END IF;
  PERFORM 1 FROM (SELECT id FROM record_links WHERE tenant_id=t AND id=ANY(coalesce(src,'{}')||coalesce(tgt,'{}')) ORDER BY id FOR NO KEY UPDATE) x;
  UPDATE record_links l SET source_code=fin(t,r.def,r.state) FROM records r WHERE l.tenant_id=t AND l.id=ANY(src) AND r.tenant_id=t AND r.id=l.source_record_id;
  GET DIAGNOSTICS n=ROW_COUNT;
  UPDATE record_links l SET target_code=fin(t,r.def,r.state) FROM records r WHERE l.tenant_id=t AND l.id=ANY(tgt) AND r.tenant_id=t AND r.id=l.target_record_id;
  GET DIAGNOSTICS m=ROW_COUNT;
  RETURN n+m;
END $f$;

CREATE FUNCTION on_state() RETURNS trigger LANGUAGE plpgsql AS $f$ BEGIN PERFORM sync_copies(NEW.tenant_id, ARRAY[NEW.id]); RETURN NULL; END $f$;
CREATE TRIGGER b AFTER UPDATE OF state ON records FOR EACH ROW WHEN (OLD.state IS DISTINCT FROM NEW.state) EXECUTE FUNCTION on_state();

CREATE FUNCTION on_link() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE e int; c int; n int;
BEGIN
  NEW.source_code := NULL; NEW.target_code := NULL;
  FOREACH e IN ARRAY ARRAY[least(NEW.source_record_id,NEW.target_record_id),greatest(NEW.source_record_id,NEW.target_record_id)] LOOP
    SELECT fin(tenant_id,def,state) INTO c FROM records WHERE tenant_id=NEW.tenant_id AND id=e;
    CONTINUE WHEN c IS NULL;                         -- unfinished: no lock, no copy
    IF e=NEW.source_record_id AND NEW.single_target IS NOT TRUE THEN
      SELECT count(*) INTO n FROM record_links WHERE tenant_id=NEW.tenant_id AND source_record_id=e AND source_code IS NOT NULL AND single_target IS NOT TRUE;
      CONTINUE WHEN n>=100;
    ELSIF e=NEW.target_record_id AND NEW.single_source IS NOT TRUE THEN
      SELECT count(*) INTO n FROM record_links WHERE tenant_id=NEW.tenant_id AND target_record_id=e AND target_code IS NOT NULL AND single_source IS NOT TRUE;
      CONTINUE WHEN n>=100;
    END IF;
    c := NULL;
    SELECT fin(x.tenant_id,x.def,x.state) INTO c FROM (SELECT tenant_id,def,state FROM records WHERE tenant_id=NEW.tenant_id AND id=e FOR SHARE SKIP LOCKED) x;
    IF e=NEW.source_record_id THEN NEW.source_code:=c; ELSE NEW.target_code:=c; END IF;
  END LOOP;
  RETURN NEW;
END $f$;
CREATE TRIGGER a BEFORE INSERT ON record_links FOR EACH ROW EXECUTE FUNCTION on_link();

CREATE FUNCTION cnt_f() RETURNS trigger LANGUAGE plpgsql AS $f$ BEGIN
 INSERT INTO cnt SELECT tenant_id,assignee,state,sum(d) FROM (SELECT tenant_id,assignee,state,1 d FROM newt UNION ALL SELECT tenant_id,assignee,state,-1 FROM oldt) x
  WHERE assignee IS NOT NULL GROUP BY 1,2,3 HAVING sum(d)<>0 ORDER BY 1,2,3
 ON CONFLICT (tenant_id,assignee,state) DO UPDATE SET n=cnt.n+excluded.n; RETURN NULL; END $f$;
CREATE TRIGGER z AFTER UPDATE ON records REFERENCING NEW TABLE newt OLD TABLE oldt FOR EACH STATEMENT EXECUTE FUNCTION cnt_f();

-- One batch of the background fill, after record id `after`: returns the last id seen.
CREATE FUNCTION fill_batch(t int, d int, s text, after int, sz int) RETURNS int LANGUAGE plpgsql AS $f$
DECLARE ids int[]; last int;
BEGIN
  SELECT max(id) INTO last FROM (SELECT id FROM records WHERE tenant_id=t AND def=d AND state=s AND id>after ORDER BY id LIMIT sz) x;
  IF last IS NULL THEN RETURN NULL; END IF;
  SELECT array_agg(id) INTO ids FROM (SELECT id FROM records WHERE tenant_id=t AND def=d AND state=s AND id>after AND id<=last ORDER BY id FOR SHARE SKIP LOCKED) x;
  PERFORM sync_copies(t, coalesce(ids,'{}')); RETURN last;
END $f$;

DO $$ DECLARE r text; BEGIN
 FOREACH r IN ARRAY ARRAY['records','finished_states','record_link_types','record_links','cnt'] LOOP
  EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',r); EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY',r);
  EXECUTE format('CREATE POLICY p_all ON %I TO app,wrk USING (tenant_id=nullif(current_setting(''a.t'',true),'''')::int)',r);
 END LOOP; END $$;
GRANT SELECT,INSERT,UPDATE ON records,cnt TO app,wrk; GRANT SELECT,INSERT,DELETE,UPDATE(source_code,target_code) ON record_links TO app,wrk;
GRANT SELECT ON finished_states,record_link_types TO wrk; GRANT SELECT,INSERT,UPDATE ON finished_states,record_link_types TO app;
RESET ROLE;
-- def 1 = ticket, 2 = site (has its own closed), 3 = organization
INSERT INTO finished_states VALUES (1,1,'closed',1,true),(1,1,'resolved',2,true),(1,2,'closed',3,true);
INSERT INTO record_link_types VALUES (1,'for',false,true),(1,'rel',false,false),(1,'A',false,false),(1,'B',false,false);
```

## v2single.sql

```sql
\set ON_ERROR_STOP on
SET a.t='1';
INSERT INTO records SELECT 1,1,3,'active' UNION ALL SELECT 1,g,1,'new' FROM generate_series(2,20001) g;
SET ROLE app;
INSERT INTO record_links(tenant_id,source_record_id,target_record_id,link_type,single_source,single_target) SELECT 1,g,1,'for',false,true FROM generate_series(2,20001) g;
UPDATE records SET state='closed' WHERE tenant_id=1 AND id>1;
RESET ROLE; VACUUM ANALYZE;
\echo == 20,000 tickets closed; copies at the ticket end, at the organization end
SELECT count(source_code), count(target_code) FROM record_links;
SET ROLE app;
\echo == candidates of "unfinished": empty copy, code not skippable (none), code newer than the version knows
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF,SUMMARY OFF) SELECT source_record_id FROM record_links WHERE tenant_id=1 AND target_record_id=1 AND link_type='for' AND source_code IS NULL UNION ALL SELECT source_record_id FROM record_links WHERE tenant_id=1 AND target_record_id=1 AND link_type='for' AND source_code > 3;
RESET ROLE;
\echo == owner bug: ticket with 150 other links, organization link last, then closes
INSERT INTO records SELECT 1,g,1,'new' FROM generate_series(30000,30200) g;
SET ROLE app;
INSERT INTO record_links(tenant_id,source_record_id,target_record_id,link_type,single_source,single_target) SELECT 1,30000,g,'rel',false,false FROM generate_series(30001,30150) g;
INSERT INTO record_links(tenant_id,source_record_id,target_record_id,link_type,single_source,single_target) VALUES (1,30000,1,'for',false,true);
UPDATE records SET state='closed' WHERE tenant_id=1 AND id=30000;
SELECT source_code AS org_link_copy FROM record_links WHERE source_record_id=30000 AND link_type='for';
SELECT count(source_code) AS copies FROM record_links WHERE source_record_id=30000;
UPDATE records SET state='new' WHERE tenant_id=1 AND id=30000;
SELECT count(source_code) AS copies_after_reopen FROM record_links WHERE source_record_id=30000;
\echo == organization with 20,001 links finishes: link rows changed, buffers
RESET ROLE; INSERT INTO finished_states VALUES (1,3,'gone',4,true); SET ROLE app;
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF,SUMMARY OFF) UPDATE records SET state='gone' WHERE tenant_id=1 AND id=1;
SELECT count(target_code) AS org_end FROM record_links;
UPDATE records SET state='active' WHERE tenant_id=1 AND id=1;
\echo == shared name: closed leaves the ticket list, stays in the site list
RESET ROLE; INSERT INTO records VALUES (1,40001,1,'closed'),(1,40002,2,'closed'),(1,40000,3,'active');
SET ROLE app;
INSERT INTO record_links(tenant_id,source_record_id,target_record_id,link_type,single_source,single_target) VALUES (1,40001,40000,'rel',false,false),(1,40002,40000,'rel',false,false);
UPDATE finished_states SET listed=false WHERE def=1 AND state='closed';
\echo by code (skip 3 only): want the ticket 40001 alone
SELECT source_record_id, source_code FROM record_links WHERE tenant_id=1 AND target_record_id=40000 AND link_type='rel' AND (source_code IS NULL OR source_code=ANY('{1}') OR source_code>4);
UPDATE finished_states SET listed=true WHERE def=1 AND state='closed';
\echo == wrong role: must be an error
RESET ROLE; GRANT SELECT,UPDATE ON records TO mig;
\set ON_ERROR_STOP off
SET ROLE mig; BEGIN; ALTER TABLE records NO FORCE ROW LEVEL SECURITY; UPDATE records SET state='new' WHERE id=2; ROLLBACK; RESET ROLE;
\echo == right role, wrong tenant setting on a direct call: must be an error
SET ROLE wrk; SET a.t='2'; SELECT sync_copies(1,'{2}'); RESET ROLE; SET a.t='1';
\echo == tenant 2: no row of tenant 1 visible or changeable
SET ROLE wrk; SET a.t='2'; SELECT count(*) FROM finished_states; UPDATE record_links SET source_code=1; RESET ROLE; SET a.t='1';
\echo == wrong copies
SELECT count(*) FROM record_links l JOIN records r ON r.id=l.source_record_id WHERE source_code IS NOT NULL AND NOT EXISTS (SELECT 1 FROM finished_states f WHERE f.code=l.source_code AND f.def=r.def AND f.state=r.state);
```

## v2two.sh

```sh
export MSYS_NO_PATHCONV=1
q() { docker exec -i tick1592-pg psql -U postgres -qAt 2>&1; }
H="SET a.t='1'; SET ROLE wrk;"
reset() { echo "TRUNCATE records, record_links, cnt CASCADE; UPDATE finished_states SET listed=true;
INSERT INTO records VALUES (1,1,1,'$1',7),(1,2,1,'$2',7);" | q; }
link="INSERT INTO record_links(tenant_id,source_record_id,target_record_id,link_type,single_source,single_target)"
both() { # name, s1, s2, optional delay
  (echo "$H $2" | q > scratch/s1.out) & sleep 0.6; echo "$H $3" | q > scratch/s2.out; wait
  echo "$1 | deadlock=$(cat scratch/s1.out scratch/s2.out | grep -c 'deadlock detected') other_errors=$(cat scratch/s1.out scratch/s2.out | grep ERROR | grep -vc 'deadlock detected') wrong=$(echo "$WRONG" | q) copies=$(echo "SELECT string_agg(coalesce(source_code::text,'-')||'/'||coalesce(target_code::text,'-'),' ' ORDER BY id) FROM record_links" | q)"; }
WRONG="SELECT count(*) FROM record_links l JOIN records s ON s.id=l.source_record_id JOIN records t ON t.id=l.target_record_id WHERE (source_code IS NOT NULL AND NOT EXISTS (SELECT 1 FROM finished_states f WHERE f.code=source_code AND f.def=s.def AND f.state=s.state)) OR (target_code IS NOT NULL AND NOT EXISTS (SELECT 1 FROM finished_states f WHERE f.code=target_code AND f.def=t.def AND f.state=t.state))"
L12="$link VALUES (1,1,2,'A',false,false);"
own="SELECT 1 FROM records WHERE tenant_id=1 AND id=1 FOR NO KEY UPDATE;"
for k in $ROUNDS; do
reset new new; echo "$H $L12" | q
both "1 state change then second link / other end closes" "BEGIN; $own SELECT 1 FROM records WHERE id=2 FOR KEY SHARE; UPDATE records SET state='closed' WHERE id=1; SELECT pg_sleep(1.2); $link VALUES (1,1,2,'B',false,false); COMMIT;" "UPDATE records SET state='closed' WHERE id=2;"
reset new new
both "2 same assignee, count rows" "BEGIN; $own SELECT 1 FROM records WHERE id=2 FOR KEY SHARE; UPDATE records SET state='closed' WHERE id=1; SELECT pg_sleep(1.2); $link VALUES (1,1,2,'B',false,false); COMMIT;" "UPDATE records SET state='closed' WHERE id=2;"
reset new new; echo "$H $L12" | q
both "3 save queues a workflow / linked action" "BEGIN; UPDATE records SET state='closed' WHERE id=2; SELECT pg_sleep(1.2); SELECT 1 FROM records WHERE id=2 FOR NO KEY UPDATE; COMMIT;" "BEGIN; $own SELECT 1 FROM records WHERE id=2 FOR KEY SHARE; UPDATE records SET state='closed' WHERE id=1; COMMIT;"
reset new new; echo "$H $L12 $link VALUES (1,1,2,'B',false,false);" | q
both "4 unlink then state change / other end closes" "BEGIN; $own SELECT 1 FROM records WHERE id=2 FOR SHARE; DELETE FROM record_links WHERE link_type='B'; SELECT pg_sleep(1.2); UPDATE records SET state='closed' WHERE id=1; COMMIT;" "UPDATE records SET state='closed' WHERE id=2;"
reset new new
both "5 two actions link to each other's record" "BEGIN; $own SELECT pg_sleep(1.2); SELECT 1 FROM records WHERE id=2 FOR KEY SHARE; $link VALUES (1,1,2,'A',false,false); UPDATE records SET state='closed' WHERE id=1; COMMIT;" "BEGIN; SELECT 1 FROM records WHERE id=2 FOR NO KEY UPDATE; SELECT 1 FROM records WHERE id=1 FOR KEY SHARE; $link VALUES (1,2,1,'A',false,false); SELECT pg_sleep(1); UPDATE records SET state='closed' WHERE id=2; COMMIT;"
reset new new; echo "$H $L12" | q
both "6a same link added twice, record saved FIRST (not allowed)" "BEGIN; $own $link VALUES (1,1,2,'B',false,false); SELECT pg_sleep(1.2); UPDATE records SET state='closed' WHERE id=1; COMMIT;" "BEGIN; UPDATE records SET state='closed' WHERE id=2; $link VALUES (1,1,2,'B',false,false) ON CONFLICT DO NOTHING; COMMIT;"
reset new new; echo "$H $L12" | q
both "6b the same, links before the save (the rule)" "BEGIN; $own $link VALUES (1,1,2,'B',false,false); SELECT pg_sleep(1.2); UPDATE records SET state='closed' WHERE id=1; COMMIT;" "BEGIN; SELECT 1 FROM records WHERE id=2 FOR NO KEY UPDATE; $link VALUES (1,1,2,'B',false,false) ON CONFLICT DO NOTHING; UPDATE records SET state='closed' WHERE id=2; COMMIT;"
reset closed new
both "7 link added to a finished ticket / ticket reopened, WITH lock" "BEGIN; $link VALUES (1,1,2,'for',false,true); SELECT pg_sleep(1.2); COMMIT;" "UPDATE records SET state='new' WHERE id=1;"
reset closed new
both "8 ticket being edited / single link added: left empty" "BEGIN; UPDATE records SET title='x' WHERE id=1; SELECT pg_sleep(1.2); COMMIT;" "$link VALUES (1,1,2,'for',false,true);"
echo "$H SELECT fill_batch(1,1,'closed',0,200);" | q >/dev/null; echo "   after the fill: $(echo "SELECT coalesce(source_code::text,'-') FROM record_links" | q)"
reset new new; echo "$H $link VALUES (1,1,2,'for',false,true);" | q
both "9 ticket finishing / fill starts meanwhile" "BEGIN; UPDATE records SET state='closed' WHERE id=1; SELECT pg_sleep(1.2); COMMIT;" "SELECT fill_batch(1,1,'closed',0,200);"
reset closed new; echo "ALTER TABLE record_links DISABLE TRIGGER a; $link VALUES (1,1,2,'for',false,true); ALTER TABLE record_links ENABLE TRIGGER a;" | q
both "10 fill holds an empty link / ticket reopened" "BEGIN; SELECT fill_batch(1,1,'closed',0,200); SELECT pg_sleep(1.2); COMMIT;" "UPDATE records SET state='new' WHERE id=1;"
reset new new; echo "$H $link VALUES (1,1,2,'for',false,true);" | q; echo "UPDATE finished_states SET listed=false WHERE def=1 AND state='closed'" | q
both "11 publish adds closed, not committed / ticket closes" "RESET ROLE; SET ROLE app; BEGIN; UPDATE finished_states SET listed=true WHERE def=1 AND state='closed'; SELECT pg_sleep(1.2); COMMIT;" "UPDATE records SET state='closed' WHERE id=1;"
echo "$H SELECT fill_batch(1,1,'closed',0,200);" | q >/dev/null; echo "   after the fill: $(echo "SELECT coalesce(source_code::text,'-') FROM record_links" | q)"
done
# control for 7: same order, no lock
[ -n "$CTRL" ] && docker exec tick1592-pg psql -U postgres -Atq -c "SELECT replace(pg_get_functiondef('on_link'::regproc),' FOR SHARE SKIP LOCKED','')" | q
for k in $CTRL; do reset closed new
both "7c CONTROL without lock" "BEGIN; $link VALUES (1,1,2,'for',false,true); SELECT pg_sleep(1.2); COMMIT;" "UPDATE records SET state='new' WHERE id=1;"; done
```

## v2pubfill.sh (mixed load)

```sh
export MSYS_NO_PATHCONV=1
P="docker exec -i tick1592-pg psql -U postgres -q"
$P < scratch/v2.sql 2>&1 | grep -v NOTICE
cat > scratch/m.pgb <<'S'
\set op random(1,100)
\set a random(4,:n)
\set b random(1,:n)
\set h random(1,3)
\set s random(1,4)
BEGIN;
SELECT set_config('a.t','1',true);
\if :op <= 15
UPDATE records SET state=(ARRAY['closed','active','resolved','active'])[:s] WHERE tenant_id=1 AND id=:h;
\elif :op <= 45
UPDATE records SET state=(ARRAY['new','closed','resolved','on_hold'])[:s] WHERE tenant_id=1 AND id=:a;
\elif :op <= 60
SELECT 1 FROM records WHERE tenant_id=1 AND id=:a FOR NO KEY UPDATE;
SELECT 1 FROM records WHERE tenant_id=1 AND id IN (:h,:b) ORDER BY id FOR KEY SHARE;
INSERT INTO record_links(tenant_id,source_record_id,target_record_id,link_type,single_source,single_target) SELECT 1,:a,x,'rel',false,false FROM unnest(ARRAY[:h,:b]) x WHERE x<>:a ON CONFLICT DO NOTHING;
UPDATE records SET state=(ARRAY['new','closed','resolved','on_hold'])[:s] WHERE tenant_id=1 AND id=:a;
\elif :op <= 80
INSERT INTO record_links(tenant_id,source_record_id,target_record_id,link_type,single_source,single_target) VALUES (1,:a,:h,'for',false,true) ON CONFLICT DO NOTHING;
\elif :op <= 92
SELECT 1 FROM records WHERE tenant_id=1 AND id IN (:a,:h) ORDER BY id FOR NO KEY UPDATE;
DELETE FROM record_links WHERE tenant_id=1 AND source_record_id=:a AND target_record_id=:h;
UPDATE records SET state=(ARRAY['new','closed','resolved','on_hold'])[:s] WHERE tenant_id=1 AND id=:a;
\elif :op <= 96
SELECT fill_batch(1,1,(ARRAY['closed','resolved'])[1+:s%2],:b,50);
\else
UPDATE finished_states SET listed=NOT listed WHERE tenant_id=1 AND def IN (1,3) AND state='resolved';
\endif
COMMIT;
S
docker cp -q scratch/m.pgb tick1592-pg:/tmp/m.pgb
docker exec tick1592-pg psql -U postgres -qc "ALTER ROLE app LOGIN"
BAD="SELECT 'links='||count(*)||' most_at_one_org='||(SELECT max(c) FROM (SELECT count(*) c FROM record_links GROUP BY target_record_id) x)||' most_copies_one_end_many='||(SELECT max(c) FROM (SELECT count(*) c FROM record_links WHERE target_code IS NOT NULL GROUP BY target_record_id) x)||' wrong='||count(*) FILTER (WHERE (source_code IS NOT NULL AND NOT EXISTS (SELECT 1 FROM finished_states f WHERE f.code=source_code AND f.def=s.def AND f.state=s.state)) OR (target_code IS NOT NULL AND NOT EXISTS (SELECT 1 FROM finished_states f WHERE f.code=target_code AND f.def=t.def AND f.state=t.state)))||' finished_single_empty='||count(*) FILTER (WHERE source_code IS NULL AND link_type='for' AND fin(1,s.def,s.state) IS NOT NULL)||' of '||count(*) FILTER (WHERE link_type='for' AND fin(1,s.def,s.state) IS NOT NULL) FROM record_links l JOIN records s ON s.id=l.source_record_id JOIN records t ON t.id=l.target_record_id"
for r in 1 2 3; do
$P <<S
TRUNCATE records, record_links, cnt CASCADE; UPDATE finished_states SET listed=true;
INSERT INTO finished_states VALUES (1,3,'closed',5,true),(1,3,'resolved',6,true) ON CONFLICT DO NOTHING;
INSERT INTO records SELECT 1,g,3,'active',1 FROM generate_series(1,3) g; INSERT INTO records SELECT 1,g,1,'new',g%10 FROM generate_series(4,600) g;
INSERT INTO record_links(tenant_id,source_record_id,target_record_id,link_type,single_source,single_target) SELECT 1,g,1+g%3,'rel',false,false FROM generate_series(4,300) g; ANALYZE;
S
out=$(docker exec tick1592-pg pgbench -U app -n -c 8 -j 2 -T 8 -D n=600 --max-tries=20 -f /tmp/m.pgb postgres 2>&1 | grep -E "processed|failed|retried|ERROR|abort" | sed 's/number of transactions//; s/actually //' | tr '\n' ' ')
echo "run $r | $(echo "$BAD" | $P -At) | $out"
echo "DO \$\$ DECLARE s text; a int; BEGIN PERFORM set_config('a.t','1',false); SET LOCAL ROLE wrk; FOREACH s IN ARRAY ARRAY['closed','resolved'] LOOP a:=0; LOOP a:=fill_batch(1,1,s,a,200); EXIT WHEN a IS NULL; END LOOP; END LOOP; END \$\$;" | $P
echo "  after a full fill | $(echo "$BAD" | $P -At)"
done
docker logs tick1592-pg 2>&1 | grep -c "deadlock detected"
```
