# Switching the kept count on while people save

**Question:** can A1-3's count be switched on, or repaired, for one tenant and type during saves, without losing any? **Answer: yes, with the lock.** 2026-12-17, throwaway `postgres:16.10`, 40,000 records in two tenants, forced RLS, as `nava_app`. This tests correctness. **It says nothing about speed.**

| Case | With the lock | Without it (control) |
|---|---|---|
| First fill under load, 8 connections, 3 runs | 0 wrong counts each | **26, 23 and 24 wrong counts** |
| Repair of damaged counts under load | 0 wrong in 3 runs | 0 wrong in 2 runs; **a deadlock in the third** |
| Fixed order: a save is open, then the fill starts | 0 wrong | **2 wrong** |
| Rows for types or tenants not switched on | 0 | 0 |

- **Also seen:** `nava_worker` can't switch a type on (`permission denied`). A save at `REPEATABLE READ` that began before the switch is missed (2 wrong counts). ADR-006-E1's trigger already refuses such writes to `records`; this small test doesn't have that trigger.
- **Void runs:** in the first attempts the load never started (a path error), or a second fill hid the first one's errors. They showed 0 wrong even without the lock, so they prove nothing and aren't counted. The script now stops if no transaction ran.
- **Not covered:** the insert and delete triggers, which must follow the same steps, and time. A1-T3 covers the first; the second isn't measured.

## Output

```text
first-fill under load nolock=0: wrong=0 switched_on=1 counted=10000 expected=10000 other_types=0 tx=1595
repair under load nolock=0: wrong=0 switched_on=1 counted=10000 expected=10000 other_types=0 tx=1617
first-fill under load nolock=0: wrong=0 switched_on=1 counted=10000 expected=10000 other_types=0 tx=1680
repair under load nolock=0: wrong=0 switched_on=1 counted=10000 expected=10000 other_types=0 tx=1655
first-fill under load nolock=0: wrong=0 switched_on=1 counted=10000 expected=10000 other_types=0 tx=1523
repair under load nolock=0: wrong=0 switched_on=1 counted=10000 expected=10000 other_types=0 tx=1639
first-fill under load nolock=1: wrong=26 switched_on=1 counted=10000 expected=10000 other_types=0 tx=1792
repair under load nolock=1: wrong=0 switched_on=1 counted=10000 expected=10000 other_types=0 tx=1501
first-fill under load nolock=1: wrong=23 switched_on=1 counted=10000 expected=10000 other_types=0 tx=1661
repair under load nolock=1: wrong=0 switched_on=1 counted=10000 expected=10000 other_types=0 tx=827
first-fill under load nolock=1: wrong=24 switched_on=1 counted=10000 expected=10000 other_types=0 tx=1799
ERROR:  deadlock detected
DETAIL:  Process 832 waits for ShareLock on transaction 19137; blocked by process 823.
Process 823 waits for ShareLock on transaction 19139; blocked by process 832.
HINT:  See server log for query details.
CONTEXT:  while updating tuple (0,63) in relation "assignee_state_count"
SQL statement "UPDATE assignee_state_count SET n=0 WHERE tenant_id=t AND entity_definition_id=d AND n<>0"
PL/pgSQL function assignee_count_fill(uuid) line 7 at SQL statement
```

The deadlock ended that script, so the fixed order ran on its own:

```text
fixed order: save open, then fill nolock=0: wrong=0 switched_on=1 counted=10000 expected=10000 other_types=0 tx=
fixed order: save open, then fill nolock=1: wrong=2 switched_on=1 counted=10000 expected=10000 other_types=0 tx=
deadlocks=0
```

## Setup

`spike.nolock=1` turns the lock off, for the control.

```sql
CREATE ROLE nava_app; CREATE ROLE nava_worker;
CREATE TABLE records(tenant_id uuid, id uuid, entity_definition_id uuid NOT NULL, state text NOT NULL, assignee_id uuid, title text, PRIMARY KEY(tenant_id,id));
CREATE TABLE assignee_count_types(tenant_id uuid, entity_definition_id uuid, PRIMARY KEY(tenant_id,entity_definition_id));
CREATE TABLE assignee_state_count(tenant_id uuid, principal_id uuid, entity_definition_id uuid, state text, n bigint NOT NULL, PRIMARY KEY(tenant_id,principal_id,entity_definition_id,state));
DO $$ DECLARE t text; BEGIN FOREACH t IN ARRAY ARRAY['records','assignee_count_types','assignee_state_count'] LOOP
 EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY; ALTER TABLE %I FORCE ROW LEVEL SECURITY',t,t);
 EXECUTE format($p$CREATE POLICY p ON %I TO nava_app,nava_worker USING (tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid) WITH CHECK (tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid)$p$,t);
END LOOP; END $$;
GRANT SELECT,INSERT,UPDATE,DELETE ON records TO nava_app,nava_worker;
GRANT SELECT,INSERT ON assignee_count_types TO nava_app; GRANT SELECT ON assignee_count_types TO nava_worker;
GRANT SELECT,INSERT,UPDATE(n) ON assignee_state_count TO nava_app,nava_worker;
CREATE FUNCTION assignee_count_key(t uuid,d uuid) RETURNS bigint LANGUAGE sql IMMUTABLE AS $$ SELECT hashtextextended('assignee_count:'||t||':'||d,0) $$;
CREATE FUNCTION sync_upd() RETURNS trigger LANGUAGE plpgsql SECURITY INVOKER SET search_path=pg_catalog,public AS $f$
DECLARE k record;
BEGIN
 -- statement 1: lock each type whose counts change, in order
 FOR k IN SELECT x.tenant_id t,x.entity_definition_id e FROM (
     SELECT tenant_id,entity_definition_id,assignee_id,state,1 d FROM newt UNION ALL SELECT tenant_id,entity_definition_id,assignee_id,state,-1 FROM oldt) x
   WHERE assignee_id IS NOT NULL GROUP BY tenant_id,entity_definition_id,assignee_id,state HAVING sum(d)<>0 ORDER BY 1,2
 LOOP
  IF current_setting('spike.nolock',true) IS DISTINCT FROM '1' THEN PERFORM pg_advisory_xact_lock_shared(assignee_count_key(k.t,k.e)); END IF;
 END LOOP;
 IF NOT FOUND THEN RETURN NULL; END IF;
 -- statement 2: new snapshot, sees a switch committed while we waited
 INSERT INTO assignee_state_count AS c
 SELECT x.tenant_id,x.assignee_id,x.entity_definition_id,x.state,sum(d) FROM (
     SELECT tenant_id,entity_definition_id,assignee_id,state,1 d FROM newt UNION ALL SELECT tenant_id,entity_definition_id,assignee_id,state,-1 FROM oldt) x
   JOIN assignee_count_types s USING(tenant_id,entity_definition_id)
  WHERE x.assignee_id IS NOT NULL GROUP BY 1,2,3,4 HAVING sum(d)<>0 ORDER BY 1,2,3,4
 ON CONFLICT(tenant_id,principal_id,entity_definition_id,state) DO UPDATE SET n=c.n+excluded.n;
 RETURN NULL; END $f$;
CREATE TRIGGER u AFTER UPDATE ON records REFERENCING OLD TABLE AS oldt NEW TABLE AS newt FOR EACH STATEMENT EXECUTE FUNCTION sync_upd();
-- first fill and repair: the same function, as nava_app, no FORCE lifted
CREATE FUNCTION assignee_count_fill(d uuid) RETURNS void LANGUAGE plpgsql SECURITY INVOKER SET search_path=pg_catalog,public AS $f$
DECLARE t uuid := NULLIF(current_setting('app.tenant_id',true),'')::uuid;
BEGIN
 IF t IS NULL THEN RAISE 'app.tenant_id is not set'; END IF;
 IF current_setting('spike.nolock',true) IS DISTINCT FROM '1' THEN PERFORM pg_advisory_xact_lock(assignee_count_key(t,d)); END IF;
 INSERT INTO assignee_count_types VALUES(t,d) ON CONFLICT DO NOTHING;
 UPDATE assignee_state_count SET n=0 WHERE tenant_id=t AND entity_definition_id=d AND n<>0;
 INSERT INTO assignee_state_count AS c SELECT tenant_id,assignee_id,entity_definition_id,state,count(*) FROM records
  WHERE tenant_id=t AND entity_definition_id=d AND assignee_id IS NOT NULL GROUP BY 1,2,3,4 ORDER BY 1,2,3,4
 ON CONFLICT(tenant_id,principal_id,entity_definition_id,state) DO UPDATE SET n=excluded.n;
END $f$;
INSERT INTO records SELECT md5('t'||i%2)::uuid,md5('r'||i)::uuid,md5('d'||(i/2)%2)::uuid,(ARRAY['new','open','closed'])[1+i%3],md5('p'||i%10)::uuid FROM generate_series(1,40000) i;
CREATE VIEW wrong AS SELECT count(*) bad FROM (SELECT tenant_id,assignee_id p,entity_definition_id,state,count(*) n FROM records JOIN assignee_count_types USING(tenant_id,entity_definition_id) GROUP BY 1,2,3,4) a FULL JOIN (SELECT * FROM assignee_state_count WHERE n<>0) b ON (a.tenant_id,a.p,a.entity_definition_id,a.state)=(b.tenant_id,b.principal_id,b.entity_definition_id,b.state) WHERE a.n IS DISTINCT FROM b.n;
```

## Load, 8 connections

```sql
\set r random(1,20000)
\set p random(1,10)
\set s random(1,3)
BEGIN;
SELECT set_config('app.tenant_id',md5('t0')::uuid::text,true);
UPDATE records SET assignee_id=md5('p'||:p::int)::uuid,state=(ARRAY['new','open','closed'])[:s] WHERE tenant_id=md5('t0')::uuid AND id=md5('r'||(2*:r))::uuid;
SELECT pg_sleep(0.002);
COMMIT;
```

## Script

```sh
set -e
export MSYS_NO_PATHCONV=1
C=sp-a13b-$$; docker run -d --rm --name $C --cpus 2 -e POSTGRES_PASSWORD=x -e POSTGRES_HOST_AUTH_METHOD=trust postgres:16.10 >/dev/null
trap "docker rm -f $C >/dev/null" EXIT
sleep 6; P="docker exec -i $C psql -U postgres -qAt -v ON_ERROR_STOP=1"
$P < setup.sql; docker exec -i $C sh -c 'cat > /load.sql' < load.sql
D="md5('d0')::uuid"; T="md5('t0')::uuid"
AS="SET LOCAL ROLE nava_app; SELECT set_config('app.tenant_id',$T::text,true);"
FILL="BEGIN; $AS SELECT assignee_count_fill($D); SELECT pg_sleep(0.05); COMMIT;"
ex(){ docker exec -i -e PGOPTIONS="-c spike.nolock=$1" $C psql -U postgres -qAt -v ON_ERROR_STOP=1; }
res(){ echo "$1 nolock=$2: wrong=$($P -c 'select bad from wrong') switched_on=$($P -c 'select count(*) from assignee_count_types') counted=$($P -c 'select sum(n) from assignee_state_count') expected=$($P -c "select count(*) from records where tenant_id=$T and entity_definition_id=$D and assignee_id is not null") other_types=$($P -c "select count(*) from assignee_state_count where entity_definition_id<>$D or tenant_id<>$T") tx=$(grep -oE 'actually processed: [0-9]+' pb.txt | grep -oE '[0-9]+')"; }
load(){ docker exec -e PGOPTIONS="-c role=nava_app -c spike.nolock=$1" $C pgbench -U postgres -n -c 8 -j 2 -T 2 -f /load.sql postgres > pb.txt 2>&1; }
chk(){ grep -qE "actually processed: [1-9]" pb.txt || { echo "VOID: no load"; cat pb.txt; exit 1; }; }
for nl in 0 1; do for i in 1 2 3; do
 $P -c "TRUNCATE assignee_count_types, assignee_state_count"
 load $nl & sleep 1; echo "$FILL" | ex $nl >/dev/null; wait; chk; res "first-fill under load" $nl
 $P -c "UPDATE assignee_state_count SET n=n+7"
 load $nl & sleep 1; echo "$FILL" | ex $nl >/dev/null; wait; chk; res "repair under load" $nl
done; done
echo - > pb.txt
for nl in 0 1; do
 $P -c "TRUNCATE assignee_count_types, assignee_state_count"
 (echo "BEGIN; $AS UPDATE records SET assignee_id=md5('p99')::uuid WHERE id=(SELECT id FROM records WHERE entity_definition_id=$D AND assignee_id<>md5('p99')::uuid ORDER BY id LIMIT 1); SELECT pg_sleep(2); COMMIT;" | ex $nl >/dev/null) & sleep 0.8
 echo "$FILL" | ex $nl >/dev/null; wait; res "fixed order: save open, then fill" $nl
done
echo "deadlocks=$($P -c 'select sum(deadlocks) from pg_stat_database')"
```
