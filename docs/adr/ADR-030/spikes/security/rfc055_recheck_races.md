# RFC-053 rev 1: a delete at the same moment as a handover

PostgreSQL 16, throwaway container, one CPU, correctness only. Setup is the one from RFC-053-rev1-check.md plus a `tenant` table. S = subject, P = person, T = tenant.

## Output
```
stored ann@x
S0 late handover after a recall
recall: unfinished left 0
   []
   delivery afterwards: none
S1 as written: handover in progress, recall at the same moment
handed over
   recall: unfinished left 0
   delivery afterwards: waiting
S2 with a lock on the subject, handover first
handed over
   recall: unfinished left 0
   delivery afterwards: cancelled
S3 with the lock, recall first
recall: unfinished left 0
   []
   delivery afterwards: none
P1 person, erase first, handover waits (order the RFC did not run)
stored bea@x
erase: unfinished left 0
   []
   delivery afterwards: none
P2 person, address first, erase waits (order the RFC did not run)
stored cid@x
   erase: unfinished left 0
   erased address=empty
T1 tenant, state read without a lock
handed over
   tenant delete: left 0
   delivery afterwards: waiting
T2 tenant, state read FOR SHARE
handed over
   tenant delete: left 1
   delivery afterwards: cancelled
FINISHED
rfc053r1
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

CREATE TABLE tenant(app_id bigint, id bigint, state text NOT NULL DEFAULT 'active', PRIMARY KEY(app_id,id));
ALTER TABLE tenant ENABLE ROW LEVEL SECURITY; ALTER TABLE tenant FORCE ROW LEVEL SECURITY;
CREATE POLICY wall ON tenant TO notify_api USING (app_id=app() AND id=ten()); GRANT SELECT,UPDATE ON tenant TO notify_api;
INSERT INTO tenant VALUES(1,11);
```
## Script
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

del="UPDATE delivery SET state='cancelled',finished_at=now(),cancelled_at=now() WHERE state='waiting'"
left="SELECT 'left '||count(*) FROM delivery"
ins(){ echo "WITH p AS (SELECT id FROM subscriber WHERE ref_hash='h-$1' AND state='active' FOR SHARE), n AS (INSERT INTO notification(app_id,tenant_id,event_id,subscriber_id,subject_hash) SELECT 1,11,'$2',id,'$3' FROM p WHERE $4 ON CONFLICT DO NOTHING RETURNING id) INSERT INTO delivery(app_id,tenant_id,notification_id,channel,due_at,expires_at) SELECT 1,11,id,'email',now(),now()+interval '1 day' FROM n RETURNING 'handed over';"; }
ok(){ echo "NOT EXISTS (SELECT 1 FROM subject WHERE ref_hash='$1' AND recalled_at IS NOT NULL)"; }
recall(){ echo "INSERT INTO subject VALUES(1,11,'$1',now()) ON CONFLICT(app_id,tenant_id,ref_hash) DO UPDATE SET recalled_at=now();
UPDATE delivery d SET state='cancelled',finished_at=now(),cancelled_at=now() FROM notification n WHERE d.notification_id=n.id AND n.subject_hash='$1' AND d.state='waiting';
SELECT 'recall: unfinished left '||count(*) FROM delivery d JOIN notification n ON n.id=d.notification_id WHERE n.subject_hash='$1' AND d.finished_at IS NULL;"; }
st(){ echo "SELECT '   delivery afterwards: '||coalesce((SELECT d.state FROM delivery d JOIN notification n ON n.id=d.notification_id WHERE n.event_id='$1'),'none')" | P; }
# holder that always holds 6 s, so a non-blocked second session can finish
H6="RESET ROLE; SELECT pg_sleep(6) \\g /dev/null
"
LS(){ echo "DO \$\$ BEGIN PERFORM pg_advisory_xact_lock_shared(hashtextextended('1/11/$1',0)); END \$\$;"; }
LX(){ echo "DO \$\$ BEGIN PERFORM pg_advisory_xact_lock(hashtextextended('1/11/$1',0)); END \$\$;"; }
api "$(put ann 1)"
echo "S0 late handover after a recall"; api "$(recall t0)"; echo "   [$(api "$(ins ann s0 t0 "$(ok t0)")")]"; st s0
echo "S1 as written: handover in progress, recall at the same moment"; PGAPPNAME=first api "$(ins ann s1 t1 "$(ok t1)") $H6" & ready; echo "   $(PGAPPNAME=second api "$(recall t1)")"; wait; st s1
echo "S2 with a lock on the subject, handover first"; PGAPPNAME=first api "$(LS t2)$(ins ann s2 t2 "$(ok t2)") $H6" & ready; echo "   $(PGAPPNAME=second api "$(LX t2)$(recall t2)")"; wait; st s2
echo "S3 with the lock, recall first"; PGAPPNAME=first api "$(LX t3)$(recall t3) $H6" & ready; echo "   [$(PGAPPNAME=second api "$(LS t3)$(ins ann s3 t3 "$(ok t3)")")]"; wait; st s3
echo "P1 person, erase first, handover waits (order the RFC did not run)"; api "$(put bea 1)"; PGAPPNAME=first api "$(erase bea) $H6" & ready; echo "   [$(PGAPPNAME=second api "$(ins bea p1 tx true)")]"; wait; st p1
echo "P2 person, address first, erase waits (order the RFC did not run)"; PGAPPNAME=first api "$(put cid 5) $H6" & ready; echo "   $(PGAPPNAME=second api "$(erase cid)")"; wait; echo "SELECT '   '||state||' address='||coalesce(address,'empty') FROM subscriber WHERE ref_hash='h-cid'" | P
tdel="UPDATE tenant SET state='deleted'; UPDATE delivery d SET state='cancelled',finished_at=now(),cancelled_at=now() FROM notification n WHERE n.id=d.notification_id AND n.subject_hash='tt' AND d.finished_at IS NULL; SELECT 'tenant delete: left '||count(*) FROM notification WHERE subject_hash='tt';"
echo "T1 tenant, state read without a lock"; PGAPPNAME=first api "$(ins ann t1 tt "EXISTS (SELECT 1 FROM tenant WHERE state='active')") $H6" & ready; echo "   $(PGAPPNAME=second api "$tdel")"; wait; st t1
echo "UPDATE tenant SET state='active'; UPDATE notification SET subject_hash='old' WHERE subject_hash='tt'" | P
echo "T2 tenant, state read FOR SHARE"; PGAPPNAME=first api "SELECT 1 FROM tenant FOR SHARE \\g /dev/null
$(ins ann t2 tt "EXISTS (SELECT 1 FROM tenant WHERE state='active')") $H6" & ready; echo "   $(PGAPPNAME=second api "$tdel")"; wait; st t2
echo FINISHED
```
