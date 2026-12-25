# The fill against an unlink: both reviewers' deadlock case

Run on 2026-12-16 by the Solution Architect, on a throwaway PostgreSQL 16.10 container with `deadlock_timeout` at 200 ms. Not a speed test.

Both reviewers reported the same case: records 1 and 2 are joined by links A and B, record 2 is finished, and the copies are empty. Session 1 removes link B and then finishes record 1. Session 2, 0.6 seconds later, runs the fill.

| | Deadlocks | Wrong copies |
|---|---|---|
| Before: the fill waits for link rows | 3 of 3, and the user's action was the one stopped | 0 |
| **`SKIP LOCKED` on link rows, step 4 `FOR SHARE`** | **0 of 9** | 0 |
| The same, removing link A instead | 0 of 3 | 0 |
| The same, with the fill holding the links first | 0 of 3 | 0 |

The Technical Architect's `FOR NO KEY UPDATE` was therefore not needed and wasn't rerun.

**Mixed load:** 7 deadlocks in 3 runs when the fill waits, and the fill was part of all 7; 0 in 3 runs when it skips. No wrong copy in either. The script runs two fill pages in one transaction and several fills at once, which the design doesn't do, so the 7 says nothing about how often it would happen. `finished_single_empty` counts links left empty by the skips, by clearing and by the list changes in the script; empty is safe.

**Change against revision 2:** only `sync_copies` (a `skip` setting, used only by the fill), `fill_batch` (pages by `updated_at, id`) and the index, which now has the real column order.

## Output: fixed order

~~~~text
installed: skip=f
== BEFORE: fill waits for link rows, step 4 FOR SHARE
unlink B then finish / fill starts meanwhile | deadlock=1 (action stopped=1) other_errors=0 wrong=0 copies=A:-/1 B:-/1 after next fill=A:-/1 B:-/1 wrong=0
unlink A then finish / fill starts meanwhile | deadlock=0 (action stopped=0) other_errors=0 wrong=0 copies=B:1/1 after next fill=B:1/1 wrong=0
fill holds the links / unlink B then finish | deadlock=0 (action stopped=0) other_errors=0 wrong=0 copies=A:1/1 after next fill=A:1/1 wrong=0
unlink B then finish / fill starts meanwhile | deadlock=1 (action stopped=1) other_errors=0 wrong=0 copies=A:-/1 B:-/1 after next fill=A:-/1 B:-/1 wrong=0
unlink A then finish / fill starts meanwhile | deadlock=0 (action stopped=0) other_errors=0 wrong=0 copies=B:1/1 after next fill=B:1/1 wrong=0
fill holds the links / unlink B then finish | deadlock=0 (action stopped=0) other_errors=0 wrong=0 copies=A:1/1 after next fill=A:1/1 wrong=0
unlink B then finish / fill starts meanwhile | deadlock=1 (action stopped=1) other_errors=0 wrong=0 copies=A:-/1 B:-/1 after next fill=A:-/1 B:-/1 wrong=0
unlink A then finish / fill starts meanwhile | deadlock=0 (action stopped=0) other_errors=0 wrong=0 copies=B:1/1 after next fill=B:1/1 wrong=0
fill holds the links / unlink B then finish | deadlock=0 (action stopped=0) other_errors=0 wrong=0 copies=A:1/1 after next fill=A:1/1 wrong=0
installed: skip=t
== FIX: fill skips locked link rows, step 4 FOR SHARE
unlink B then finish / fill starts meanwhile | deadlock=0 (action stopped=0) other_errors=0 wrong=0 copies=A:1/1 after next fill=A:1/1 wrong=0
unlink A then finish / fill starts meanwhile | deadlock=0 (action stopped=0) other_errors=0 wrong=0 copies=B:1/1 after next fill=B:1/1 wrong=0
fill holds the links / unlink B then finish | deadlock=0 (action stopped=0) other_errors=0 wrong=0 copies=A:1/1 after next fill=A:1/1 wrong=0
unlink B then finish / fill starts meanwhile | deadlock=0 (action stopped=0) other_errors=0 wrong=0 copies=A:1/1 after next fill=A:1/1 wrong=0
unlink A then finish / fill starts meanwhile | deadlock=0 (action stopped=0) other_errors=0 wrong=0 copies=B:1/1 after next fill=B:1/1 wrong=0
fill holds the links / unlink B then finish | deadlock=0 (action stopped=0) other_errors=0 wrong=0 copies=A:1/1 after next fill=A:1/1 wrong=0
unlink B then finish / fill starts meanwhile | deadlock=0 (action stopped=0) other_errors=0 wrong=0 copies=A:1/1 after next fill=A:1/1 wrong=0
unlink A then finish / fill starts meanwhile | deadlock=0 (action stopped=0) other_errors=0 wrong=0 copies=B:1/1 after next fill=B:1/1 wrong=0
fill holds the links / unlink B then finish | deadlock=0 (action stopped=0) other_errors=0 wrong=0 copies=A:1/1 after next fill=A:1/1 wrong=0
~~~~

## Output: six more rounds of the reviewers' case

~~~~text
FIX, reviewers' case | deadlock=0 (action stopped=0) other_errors=0 wrong=0 copies=A:1/1 after next fill=A:1/1 wrong=0
FIX, reviewers' case | deadlock=0 (action stopped=0) other_errors=0 wrong=0 copies=A:1/1 after next fill=A:1/1 wrong=0
FIX, reviewers' case | deadlock=0 (action stopped=0) other_errors=0 wrong=0 copies=A:1/1 after next fill=A:1/1 wrong=0
FIX, reviewers' case | deadlock=0 (action stopped=0) other_errors=0 wrong=0 copies=A:1/1 after next fill=A:1/1 wrong=0
FIX, reviewers' case | deadlock=0 (action stopped=0) other_errors=0 wrong=0 copies=A:1/1 after next fill=A:1/1 wrong=0
FIX, reviewers' case | deadlock=0 (action stopped=0) other_errors=0 wrong=0 copies=A:1/1 after next fill=A:1/1 wrong=0
~~~~

## Output: mixed load

~~~~text
run 1 | links=1330 most_at_one_org=321 most_copies_one_end_many=3 wrong=0 finished_single_empty=85 of 174 |  processed: 2960 number of failed transactions: 0 (0.000%)  retried: 2 (0.068%)
run 2 | links=1388 most_at_one_org=331 most_copies_one_end_many=100 wrong=0 finished_single_empty=0 of 64 |  processed: 2910 number of failed transactions: 0 (0.000%)  retried: 5 (0.172%)
run 3 | links=1452 most_at_one_org=332 most_copies_one_end_many=5 wrong=0 finished_single_empty=0 of 75 |  processed: 3082 number of failed transactions: 0 (0.000%)  retried: 0 (0.000%)
SKIP=false deadlocks in the server log: 7, of which the fill took part in: 14
      7 ERROR:  deadlock detected
run 1 | links=1381 most_at_one_org=324 most_copies_one_end_many=3 wrong=0 finished_single_empty=22 of 172 |  processed: 3194 number of failed transactions: 0 (0.000%)  retried: 0 (0.000%)
run 2 | links=1016 most_at_one_org=257 most_copies_one_end_many=100 wrong=0 finished_single_empty=8 of 90 |  processed: 1719 number of failed transactions: 0 (0.000%)  retried: 0 (0.000%)
run 3 | links=1163 most_at_one_org=283 most_copies_one_end_many=100 wrong=0 finished_single_empty=0 of 73 |  processed: 2142 number of failed transactions: 0 (0.000%)  retried: 0 (0.000%)
SKIP=true deadlocks in the server log: 0, of which the fill took part in: 0
~~~~

## Output: paging

~~~~text
empty before: 1000
WARNING:  pages 5, last record seen 900
empty after: 0
Limit (actual rows=200 loops=1)
  Buffers: shared hit=7
  ->  Result (actual rows=200 loops=1)
        One-Time Filter: ((NULLIF(current_setting('a.t'::text, true), ''::text))::integer = 1)
        Buffers: shared hit=7
        ->  Index Only Scan Backward using records_list_state on records (actual rows=200 loops=1)
              Index Cond: ((tenant_id = 1) AND (def = 1) AND (state = 'closed'::text) AND (ROW(updated_at, id) > ROW('-infinity'::timestamp with time zone, 0)))
              Heap Fetches: 200
              Buffers: shared hit=7
~~~~

## v3.sql

~~~~sql
\set ON_ERROR_STOP on
DO $$ BEGIN CREATE ROLE app; CREATE ROLE wrk; CREATE ROLE mig NOBYPASSRLS; EXCEPTION WHEN duplicate_object THEN NULL; END $$;
GRANT ALL ON SCHEMA public TO mig; GRANT app, wrk, mig TO postgres;
DROP TABLE IF EXISTS record_links, record_link_types, finished_states, cnt, records CASCADE;
DROP FUNCTION IF EXISTS fin, links_guard, sync_copies, on_state, on_link, cnt_f, fill_batch CASCADE;
SET ROLE mig;
CREATE TABLE records(tenant_id int, id int, def int NOT NULL, state text, assignee int, title text, version int DEFAULT 0, updated_at timestamptz NOT NULL DEFAULT clock_timestamp(), PRIMARY KEY(tenant_id,id));
CREATE INDEX records_list_state ON records(tenant_id,def,state DESC,updated_at DESC,id DESC); -- as the real index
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
-- skip = true is for the background fill only: it takes the link rows it can get and leaves the others empty.
-- The state trigger must always wait (skip = false), or a copy could stay wrong.
CREATE FUNCTION sync_copies(t int, rids int[], skip boolean DEFAULT false) RETURNS int LANGUAGE plpgsql AS $f$
DECLARE src int[]; tgt int[]; got int[]; n int; m int;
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
  IF skip THEN
    SELECT array_agg(id) INTO got FROM (SELECT id FROM record_links WHERE tenant_id=t AND id=ANY(coalesce(src,'{}')||coalesce(tgt,'{}')) ORDER BY id FOR NO KEY UPDATE SKIP LOCKED) x;
    src := ARRAY(SELECT unnest(src) INTERSECT SELECT unnest(got)); tgt := ARRAY(SELECT unnest(tgt) INTERSECT SELECT unnest(got));
  ELSE
    PERFORM 1 FROM (SELECT id FROM record_links WHERE tenant_id=t AND id=ANY(coalesce(src,'{}')||coalesce(tgt,'{}')) ORDER BY id FOR NO KEY UPDATE) x;
  END IF;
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

-- One batch of the background fill, oldest edit first, after the cursor (at, after): returns the new cursor, or no row.
-- It waits for no record and no link row.
CREATE FUNCTION fill_batch(t int, d int, s text, at timestamptz, after int, sz int) RETURNS TABLE(last_at timestamptz, last_id int) LANGUAGE plpgsql AS $f$
DECLARE page int[]; ids int[];
BEGIN
  SELECT array_agg(x.id), max(x.updated_at), (array_agg(x.id ORDER BY x.updated_at DESC, x.id DESC))[1] INTO page, last_at, last_id
    FROM (SELECT id, updated_at FROM records WHERE tenant_id=t AND def=d AND state=s AND (updated_at,id)>(at,after) ORDER BY updated_at, id LIMIT sz) x;
  IF page IS NULL THEN RETURN; END IF;
  SELECT array_agg(id) INTO ids FROM (SELECT id FROM records WHERE tenant_id=t AND id=ANY(page) AND def=d AND state=s ORDER BY id FOR SHARE SKIP LOCKED) x;
  PERFORM sync_copies(t, coalesce(ids,'{}'), true); RETURN NEXT;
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
~~~~

## v3fill.sh

~~~~bash
export MSYS_NO_PATHCONV=1
q() { docker exec -i tick1592-pg psql -U postgres -qAt 2>&1; }
H="SET a.t='1'; SET ROLE wrk;"
FILL="SELECT * FROM fill_batch(1,1,'closed','-infinity',0,200);"
WRONG="SELECT count(*) FROM record_links l JOIN records s ON s.id=l.source_record_id JOIN records t ON t.id=l.target_record_id WHERE (source_code IS NOT NULL AND NOT EXISTS (SELECT 1 FROM finished_states f WHERE f.code=source_code AND f.def=s.def AND f.state=s.state)) OR (target_code IS NOT NULL AND NOT EXISTS (SELECT 1 FROM finished_states f WHERE f.code=target_code AND f.def=t.def AND f.state=t.state))"
COP="SELECT string_agg(link_type||':'||coalesce(source_code::text,'-')||'/'||coalesce(target_code::text,'-'),' ' ORDER BY id) FROM record_links"
reset() { echo "TRUNCATE records, record_links, cnt CASCADE; UPDATE finished_states SET listed=true;
INSERT INTO records VALUES (1,1,1,'new',7),(1,2,1,'closed',8);
ALTER TABLE record_links DISABLE TRIGGER a;
INSERT INTO record_links(tenant_id,source_record_id,target_record_id,link_type,single_source,single_target) VALUES (1,1,2,'A',false,false),(1,1,2,'B',false,false);
ALTER TABLE record_links ENABLE TRIGGER a;" | q; }
act() { echo "BEGIN; SELECT 1 FROM records WHERE tenant_id=1 AND id=1 FOR NO KEY UPDATE; SELECT 1 FROM records WHERE id=2 FOR $2; DELETE FROM record_links WHERE link_type='$1'; SELECT pg_sleep(1.2); UPDATE records SET state='closed' WHERE id=1; COMMIT;"; }
run() { # name s1 s2
  reset; (echo "$H $2" | q > s1.out) & sleep 0.6; echo "$H $3" | q > s2.out; wait
  echo "$1 | deadlock=$(cat s1.out s2.out | grep -c 'deadlock detected') (action stopped=$(echo "SELECT count(*) FROM records WHERE id=1 AND state='new'" | q)) other_errors=$(cat s1.out s2.out | grep ERROR | grep -vc 'deadlock detected') wrong=$(echo "$WRONG" | q) copies=$(echo "$COP" | q) after next fill=$(echo "$H $FILL" | q >/dev/null; echo "$COP" | q) wrong=$(echo "$WRONG" | q)"; }
variant() { echo "== $1"; for k in 1 2 3; do
  run "unlink B then finish / fill starts meanwhile" "$(act B "$2")" "$FILL"
  run "unlink A then finish / fill starts meanwhile" "$(act A "$2")" "$FILL"
  run "fill holds the links / unlink B then finish" "BEGIN; $FILL SELECT pg_sleep(1.2); COMMIT;" "$(act B "$2")"
done; }
docker exec -i tick1592-pg psql -U postgres -q < v3.sql 2>&1 | grep -v NOTICE
# baseline: the fill waits for link rows, as in revision 2
sed "s/coalesce(ids,'{}'), true)/coalesce(ids,'{}'), false)/" v3.sql | q | grep -v NOTICE
echo "installed: skip=$(echo "SELECT pg_get_functiondef('fill_batch'::regproc) LIKE '%''{}''), true)%'" | q)"
variant "BEFORE: fill waits for link rows, step 4 FOR SHARE" SHARE
docker exec -i tick1592-pg psql -U postgres -q < v3.sql 2>&1 | grep -v NOTICE
echo "installed: skip=$(echo "SELECT pg_get_functiondef('fill_batch'::regproc) LIKE '%''{}''), true)%'" | q)"
variant "FIX: fill skips locked link rows, step 4 FOR SHARE" SHARE
~~~~

## v3mixed.sh

~~~~bash
T0=$(date +%s)
export MSYS_NO_PATHCONV=1
P="docker exec -i tick1592-pg psql -U postgres -q"
sed "s/coalesce(ids,'{}'), true)/coalesce(ids,'{}'), $SKIP)/" v3.sql | $P 2>&1 | grep -v NOTICE
cat > m3.pgb <<'S'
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
\elif :op <= 84
UPDATE record_links SET source_code=NULL, target_code=NULL WHERE tenant_id=1 AND id IN (SELECT id FROM record_links WHERE tenant_id=1 AND source_record_id BETWEEN :a AND :a+30 ORDER BY id FOR NO KEY UPDATE SKIP LOCKED);
\elif :op <= 92
SELECT 1 FROM records WHERE tenant_id=1 AND id=:a FOR NO KEY UPDATE;
SELECT 1 FROM records WHERE tenant_id=1 AND id=:h FOR SHARE;
DELETE FROM record_links WHERE tenant_id=1 AND source_record_id=:a AND target_record_id=:h;
UPDATE records SET state=(ARRAY['new','closed','resolved','on_hold'])[:s] WHERE tenant_id=1 AND id=:a;
\elif :op <= 96
SELECT * FROM fill_batch(1,1,(ARRAY['closed','resolved'])[1+:s%2],'-infinity',0,200);
SELECT * FROM fill_batch(1,3,(ARRAY['closed','resolved'])[1+:s%2],'-infinity',0,200);
\else
UPDATE finished_states SET listed=NOT listed WHERE tenant_id=1 AND def IN (1,3) AND state='resolved';
\endif
COMMIT;
S
docker cp -q m3.pgb tick1592-pg:/tmp/m.pgb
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
done
echo "SKIP=$SKIP deadlocks in the server log: $(docker logs --since $T0 tick1592-pg 2>&1 | grep -c 'deadlock detected'), of which the fill took part in: $(docker logs --since $T0 tick1592-pg 2>&1 | grep -A8 'ERROR:  deadlock detected' | grep -E 'Process [0-9]+: ' | tr -d '\t' | grep -c fill_batch)"
docker logs --since $T0 tick1592-pg 2>&1 | grep ERROR | sed 's/.*ERROR/ERROR/' | sort | uniq -c
~~~~

## v3page.sh

~~~~bash
export MSYS_NO_PATHCONV=1
P="docker exec -i tick1592-pg psql -U postgres -qAt"
$P < v3.sql 2>&1 | grep -v NOTICE
$P <<'S'
INSERT INTO records(tenant_id,id,def,state,assignee) SELECT 1,g,3,'active',1 FROM generate_series(1,3) g;
INSERT INTO records(tenant_id,id,def,state,assignee) SELECT 1,g,2,'closed',1 FROM generate_series(10000,14000) g;
INSERT INTO records(tenant_id,id,def,state,assignee) SELECT 1,g,1,'closed',1 FROM generate_series(4,1003) g;
ALTER TABLE record_links DISABLE TRIGGER a;
INSERT INTO record_links(tenant_id,source_record_id,target_record_id,link_type,single_source,single_target) SELECT 1,g,1+g%3,'for',false,true FROM generate_series(4,1003) g;
ALTER TABLE record_links ENABLE TRIGGER a; ANALYZE;
SET a.t='1'; SET ROLE wrk;
SELECT 'empty before: '||count(*) FROM record_links WHERE source_code IS NULL;
DO $$ DECLARE at timestamptz:='-infinity'; i int:=0; r record; pages int:=0; BEGIN
 LOOP SELECT * INTO r FROM fill_batch(1,1,'closed',at,i,200); EXIT WHEN r.last_id IS NULL; at:=r.last_at; i:=r.last_id; pages:=pages+1;
  IF pages=2 THEN UPDATE records SET title='edited', updated_at=clock_timestamp() WHERE tenant_id=1 AND id=900; END IF; END LOOP; RAISE WARNING 'pages %, last record seen %', pages, i; END $$;
SELECT 'empty after: '||count(*) FROM record_links WHERE source_code IS NULL;
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING OFF, SUMMARY OFF) SELECT id, updated_at FROM records WHERE tenant_id=1 AND def=1 AND state='closed' AND (updated_at,id)>('-infinity',0) ORDER BY updated_at, id LIMIT 200;
S
~~~~
