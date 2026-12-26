# RFC-053 rev 1: roles, erasure and lease rules checked together

PostgreSQL 16.10, throwaway container, one CPU, 2026-12-26. **Correctness only, no speed.** Where two sessions must overlap (E2, E3), the first one holds its transaction until PostgreSQL reports the second as waiting for a lock (`second session is blocked`). An earlier run without that proof was thrown away.

`[]` means: no row stored or changed.

## Output

```
E1 late address and handover after erase
stored ann@x
erase: unfinished left 0
put: []
handover: []
E2 erase of a person not stored yet, address arrives at the same moment
erase: unfinished left 0
NOTICE:  second session is blocked
put, then: []
E3 handover in progress, erase waits and then sees it
stored cat@x
handed over
NOTICE:  second session is blocked
erase, then: [erase: unfinished left 0]
delivery: cancelled
E4 erase while claimed: message must not be ended
stored dan@x
handed over
claimed id 2 attempt 1
erase: unfinished left 1
worker save: []
2 -> cancelled
L1 save under valid lease; old attempt and lapsed lease refused
stored eve@x
handed over
claimed id 3 attempt 1
wrong attempt: []
lapsed: []
3 -> waiting
claimed id 3 attempt 2
attempt 1 again: []
committing saved
L2 lapsed committing becomes unknown and is not claimed again
3 -> unknown
claim: []
R1 scheduler can't mark a mail accepted, or read which person
stored fay@x
handed over
ERROR:  new row violates row-level security policy for table "delivery"
ERROR:  permission denied for table delivery
R2 no tenant set: error, not 0 rows
ERROR:  unrecognized configuration parameter "notify.app_id"
D1 R2's digest fits R1's table
digest
X1 plan
Limit
  ->  Index Only Scan using delivery_due on delivery
        Index Cond: ((app_id = 1) AND (tenant_id = 11) AND (due_at <= now()))
FINISHED
```

## Setup

```sql
-- RFC-053 rev 1: roles and policies together (functional check, PostgreSQL 16.10)
CREATE FUNCTION app() RETURNS bigint LANGUAGE sql STABLE AS $$ SELECT current_setting('notify.app_id')::bigint $$;
CREATE FUNCTION ten() RETURNS bigint LANGUAGE sql STABLE AS $$ SELECT current_setting('notify.tenant_id')::bigint $$;
CREATE TABLE subscriber(app_id bigint, tenant_id bigint, id bigint GENERATED ALWAYS AS IDENTITY, ref_hash text NOT NULL, ref text, address text, version bigint NOT NULL,
  state text NOT NULL DEFAULT 'active', PRIMARY KEY(app_id,tenant_id,id), UNIQUE(app_id,tenant_id,ref_hash),
  CHECK (state <> 'erased' OR (ref IS NULL AND address IS NULL)));
CREATE TABLE subject(app_id bigint, tenant_id bigint, ref_hash text, recalled_at timestamptz, PRIMARY KEY(app_id,tenant_id,ref_hash));
CREATE TABLE notification(app_id bigint, tenant_id bigint, id bigint GENERATED ALWAYS AS IDENTITY, event_id text, subscriber_id bigint, subject_hash text,
  PRIMARY KEY(app_id,tenant_id,id), UNIQUE(app_id,tenant_id,event_id,subscriber_id),
  FOREIGN KEY(app_id,tenant_id,subscriber_id) REFERENCES subscriber(app_id,tenant_id,id));
CREATE TABLE delivery(app_id bigint, tenant_id bigint, id bigint GENERATED ALWAYS AS IDENTITY, kind text NOT NULL DEFAULT 'single', notification_id bigint, channel text,
  state text NOT NULL DEFAULT 'waiting', due_at timestamptz NOT NULL, expires_at timestamptz NOT NULL, attempt int NOT NULL DEFAULT 0, lease_until timestamptz, cancelled_at timestamptz, finished_at timestamptz,
  PRIMARY KEY(app_id,tenant_id,id), UNIQUE(app_id,tenant_id,notification_id,channel),
  CHECK ((kind='single') = (notification_id IS NOT NULL)),
  CHECK ((finished_at IS NOT NULL) = (state IN ('accepted','failed','unknown','expired','skipped','cancelled'))));
CREATE INDEX delivery_due ON delivery(app_id,tenant_id,due_at,id) WHERE finished_at IS NULL;
DO $$ DECLARE t text; BEGIN FOREACH t IN ARRAY ARRAY['subscriber','subject','notification','delivery'] LOOP
 EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY; ALTER TABLE %I FORCE ROW LEVEL SECURITY',t,t); END LOOP; END $$;
CREATE ROLE notify_api LOGIN; CREATE ROLE notify_worker LOGIN; CREATE ROLE notify_scheduler LOGIN;
DO $$ DECLARE t text; BEGIN FOREACH t IN ARRAY ARRAY['subscriber','subject','notification','delivery'] LOOP
 EXECUTE format('CREATE POLICY wall ON %I TO notify_api, notify_worker USING (app_id=app() AND tenant_id=ten())',t); END LOOP; END $$;
CREATE POLICY sched_read ON delivery FOR SELECT TO notify_scheduler USING (finished_at IS NULL OR finished_at = now());
CREATE POLICY sched_write ON delivery FOR UPDATE TO notify_scheduler USING (finished_at IS NULL)
  WITH CHECK (state IN ('waiting','claimed','expired','unknown','cancelled') AND (finished_at IS NULL OR finished_at = now()));
GRANT SELECT,INSERT,UPDATE,DELETE ON subscriber,subject,notification,delivery TO notify_api;
GRANT SELECT ON subscriber,notification TO notify_worker; GRANT SELECT, UPDATE(state,attempt,lease_until,due_at,finished_at) ON delivery TO notify_worker;
GRANT SELECT(app_id,tenant_id,id,state,due_at,expires_at,attempt,lease_until,cancelled_at,finished_at), UPDATE(state,attempt,lease_until,due_at,finished_at) ON delivery TO notify_scheduler;
GRANT USAGE ON ALL SEQUENCES IN SCHEMA public TO notify_api;
```

## Script, run inside the container

```bash
#!/bin/bash
# Runs inside the container. Overlaps are proved: the holder keeps its transaction open until a blocked session is visible.
export PGPASSWORD=x
P(){ psql -U postgres -h 127.0.0.1 -v ON_ERROR_STOP=1 -qAt 2>&1; }
HOLD="RESET ROLE; DO \$\$ BEGIN FOR i IN 1..300 LOOP PERFORM pg_sleep(0.1); PERFORM pg_stat_clear_snapshot(); IF EXISTS (SELECT 1 FROM pg_stat_activity WHERE wait_event_type='Lock' AND application_name='second') THEN RAISE NOTICE 'second session is blocked'; RETURN; END IF; END LOOP; RAISE NOTICE 'NO OVERLAP'; END \$\$;"
ready(){ for i in $(seq 200); do [ "$(echo "SELECT count(*) FROM pg_stat_activity WHERE application_name='first' AND wait_event='PgSleep'" | P)" = 1 ] && return; sleep 0.1; done; echo "FIRST NOT READY"; }
CTX="SELECT set_config('notify.app_id','1',true)||set_config('notify.tenant_id','11',true)||''"
api(){ echo "BEGIN; SET LOCAL ROLE notify_api; $CTX \\g /dev/null
$1 COMMIT;" | P; }
wrk(){ echo "BEGIN; SET LOCAL ROLE notify_worker; $CTX \\g /dev/null
$1 COMMIT;" | P; }
sch(){ echo "BEGIN; SET LOCAL ROLE notify_scheduler; $1 COMMIT;" | P; }
P < /setup.sql
put(){ echo "INSERT INTO subscriber(app_id,tenant_id,ref_hash,ref,address,version) VALUES(1,11,'h-$1','$1','$1@x',$2) ON CONFLICT(app_id,tenant_id,ref_hash) DO UPDATE SET address=EXCLUDED.address,version=EXCLUDED.version WHERE subscriber.state<>'erased' AND subscriber.version<EXCLUDED.version RETURNING 'stored '||address;"; }
erase(){ echo "INSERT INTO subscriber(app_id,tenant_id,ref_hash,version,state) VALUES(1,11,'h-$1',0,'erased') ON CONFLICT(app_id,tenant_id,ref_hash) DO UPDATE SET state='erased',ref=NULL,address=NULL;
UPDATE delivery d SET state='cancelled',finished_at=now(),cancelled_at=now() FROM notification n JOIN subscriber s ON s.id=n.subscriber_id WHERE d.notification_id=n.id AND s.ref_hash='h-$1' AND d.state='waiting';
UPDATE delivery d SET cancelled_at=now() FROM notification n JOIN subscriber s ON s.id=n.subscriber_id WHERE d.notification_id=n.id AND s.ref_hash='h-$1' AND d.finished_at IS NULL;
SELECT 'erase: unfinished left '||count(*) FROM delivery d JOIN notification n ON n.id=d.notification_id JOIN subscriber s ON s.id=n.subscriber_id WHERE s.ref_hash='h-$1' AND d.finished_at IS NULL;"; }
hand(){ echo "WITH p AS (SELECT id FROM subscriber WHERE ref_hash='h-$1' AND state='active' FOR SHARE), n AS (INSERT INTO notification(app_id,tenant_id,event_id,subscriber_id) SELECT 1,11,'$2',id FROM p ON CONFLICT DO NOTHING RETURNING id) INSERT INTO delivery(app_id,tenant_id,notification_id,channel,due_at,expires_at) SELECT 1,11,id,'email',now(),now()+interval '1 day' FROM n RETURNING 'handed over';"; }
claim="UPDATE delivery SET state='claimed',attempt=attempt+1,lease_until=now()+interval '2 min' WHERE id=(SELECT id FROM delivery WHERE finished_at IS NULL AND state='waiting' AND due_at<=now() ORDER BY due_at LIMIT 1 FOR UPDATE SKIP LOCKED) RETURNING 'claimed id '||id||' attempt '||attempt;"
commitq(){ echo "UPDATE delivery SET state='committing',lease_until=clock_timestamp()+interval '11 min' WHERE id=$1 AND state='claimed' AND attempt=$2 AND lease_until>clock_timestamp() AND cancelled_at IS NULL RETURNING 'committing saved';"; }
lapse="UPDATE delivery SET state=CASE WHEN state='committing' THEN 'unknown' WHEN cancelled_at IS NOT NULL THEN 'cancelled' ELSE 'waiting' END, finished_at=CASE WHEN state='committing' OR cancelled_at IS NOT NULL THEN now() END, lease_until=NULL WHERE finished_at IS NULL AND state IN ('claimed','committing') AND lease_until<=now() RETURNING id||' -> '||state;"
echo "E1 late address and handover after erase"; api "$(put ann 1)"; api "$(erase ann)"; echo "put: [$(api "$(put ann 9)")]"; echo "handover: [$(api "$(hand ann e1)")]"
echo "E2 erase of a person not stored yet, address arrives at the same moment"; PGAPPNAME=first api "$(erase bob) $HOLD" & ready; echo "put, then: [$(PGAPPNAME=second api "$(put bob 1)")]"; wait
echo "E3 handover in progress, erase waits and then sees it"; api "$(put cat 1)"; PGAPPNAME=first api "$(hand cat e3) $HOLD" & ready; echo "erase, then: [$(PGAPPNAME=second api "$(erase cat)")]"; wait; echo "SELECT 'delivery: '||state FROM delivery" | P
echo "E4 erase while claimed: message must not be ended"; api "$(put dan 1)"; api "$(hand dan e4)"; sch "$claim"; I=$(echo "SELECT max(id) FROM delivery"|P); api "$(erase dan)"; echo "worker save: [$(wrk "$(commitq $I 1)")]"; echo "UPDATE delivery SET lease_until=now()-interval '1 s' WHERE id=$I"|P; sch "$lapse"
echo "L1 save under valid lease; old attempt and lapsed lease refused"; api "$(put eve 1)"; api "$(hand eve e5)"; sch "$claim"; I=$(echo "SELECT max(id) FROM delivery"|P); echo "wrong attempt: [$(wrk "$(commitq $I 7)")]"; echo "UPDATE delivery SET lease_until=now()-interval '1 s' WHERE id=$I"|P; echo "lapsed: [$(wrk "$(commitq $I 1)")]"; sch "$lapse"; sch "$claim"; echo "attempt 1 again: [$(wrk "$(commitq $I 1)")]"; wrk "$(commitq $I 2)"
echo "L2 lapsed committing becomes unknown and is not claimed again"; echo "UPDATE delivery SET lease_until=now()-interval '1 s' WHERE id=$I"|P; sch "$lapse"; echo "claim: [$(sch "$claim")]"
echo "R1 scheduler can't mark a mail accepted, or read which person"; api "$(put fay 1)"; api "$(hand fay e6)"; sch "UPDATE delivery SET state='accepted',finished_at=now() WHERE finished_at IS NULL;"; sch "SELECT notification_id FROM delivery;"
echo "R2 no tenant set: error, not 0 rows"; echo "SET ROLE notify_worker; SELECT count(*) FROM delivery;" | P
echo "D1 R2's digest fits R1's table"; echo "INSERT INTO delivery(app_id,tenant_id,kind,channel,due_at,expires_at) VALUES(1,11,'digest','email',now(),now()) RETURNING kind" | P
echo "X1 plan"; echo "SET enable_seqscan=off; EXPLAIN (COSTS OFF) SELECT id FROM delivery WHERE app_id=1 AND tenant_id=11 AND finished_at IS NULL AND due_at<=now() ORDER BY due_at,id LIMIT 2;" | P

```

**Not covered:** the reverse orders of E2 and E3, subjects and tenants, `notify_inbox`, `notify_purge`, key and token lookups.
