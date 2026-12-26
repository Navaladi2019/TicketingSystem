# ADR-030 D16 and D17: key change, erase and forgotten deletes

PostgreSQL 16, throwaway container, correctness only. `old:` and `new:` stand for text under the old and new key; no real encryption was run. Tables and roles come from spikes/solution-architect/adr030_secret_content.sql.

```
K1 rekey reads without a lock, erase in between
read old:ann
   erased address=new:ann
K2 rekey reads FOR UPDATE, erase in between
read old:bob
   erased address=empty
K3 as written: status counts 0 while a serve with the old key is still writing
   status: 0 under key 1, old key removed
   afterwards under key 1: 1
K4 key row with a foreign key, same moment, other tenant
   retire key 1: [ERROR:  update or delete on table "encryption_key" violates foreign key constraint "subscriber_fk_key_id_fkey" on table "subscriber_fk"]
K5 after re-encryption key 1 is retired, then a late write under it
   retire key 1: [retired]
   late write: [ERROR:  insert or update on table "subscriber_fk" violates foreign key constraint "subscriber_fk_key_id_fkey"]
F1 as written: a code path ends the delivery and forgets the content
   content left: 1
F2 the same with a trigger (caller's rights): worker, scheduler, api
   worker, content left: 0
   scheduler and api, content left: 0
FINISHED
rfc053s7
```

```bash
#!/bin/bash
export PGPASSWORD=x
P(){ psql -U postgres -h 127.0.0.1 -v ON_ERROR_STOP=1 -v VERBOSITY=terse -qAt 2>&1; }
sed '/^\\pset tuples_only/,$d' /secret.sql | P
P <<'S'
CREATE ROLE notify_rekey LOGIN;
CREATE TABLE encryption_key(id int PRIMARY KEY, app_id bigint, check_value bytea NOT NULL);
ALTER TABLE encryption_key ENABLE ROW LEVEL SECURITY; ALTER TABLE encryption_key FORCE ROW LEVEL SECURITY;
CREATE POLICY k ON encryption_key TO notify_rekey USING (true); GRANT SELECT,DELETE ON encryption_key TO notify_rekey;
INSERT INTO encryption_key VALUES(1,NULL,'\x01'),(2,NULL,'\x02');
CREATE TABLE subscriber(app_id bigint, tenant_id bigint, id bigint, state text NOT NULL DEFAULT 'active', key_id int, sealed text, PRIMARY KEY(app_id,tenant_id,id));
CREATE TABLE subscriber_fk(LIKE subscriber INCLUDING ALL, FOREIGN KEY(key_id) REFERENCES encryption_key);
ALTER TABLE subscriber ENABLE ROW LEVEL SECURITY; ALTER TABLE subscriber FORCE ROW LEVEL SECURITY;
ALTER TABLE subscriber_fk ENABLE ROW LEVEL SECURITY; ALTER TABLE subscriber_fk FORCE ROW LEVEL SECURITY;
CREATE POLICY w ON subscriber TO notify_api,notify_rekey USING (app_id=app() AND tenant_id=ten());
CREATE POLICY w ON subscriber_fk TO notify_api,notify_rekey USING (app_id=app() AND tenant_id=ten());
GRANT SELECT,INSERT,UPDATE ON subscriber,subscriber_fk TO notify_api; GRANT SELECT,UPDATE(key_id,sealed) ON subscriber,subscriber_fk TO notify_rekey;
INSERT INTO subscriber VALUES(1,11,1,'active',1,'old:ann'),(1,11,2,'active',1,'old:bob');
S
t(){ echo "BEGIN; SET LOCAL ROLE $1; SET LOCAL notify.app_id='1'; SET LOCAL notify.tenant_id='${T:-11}'; $2 COMMIT;" | P; }
SL="DO \$\$ BEGIN PERFORM pg_sleep(4); END \$\$;"
erase(){ echo "UPDATE subscriber SET state='erased',sealed=NULL,key_id=NULL WHERE id=$1;"; }
echo "K1 rekey reads without a lock, erase in between"
t notify_rekey "SELECT 'read '||sealed FROM subscriber WHERE id=1; $SL UPDATE subscriber SET sealed='new:ann',key_id=2 WHERE id=1;" & sleep 1.5; t notify_api "$(erase 1)"; wait
echo "SELECT '   '||state||' address='||coalesce(sealed,'empty') FROM subscriber WHERE id=1" | P
echo "K2 rekey reads FOR UPDATE, erase in between"
t notify_rekey "SELECT 'read '||sealed FROM subscriber WHERE id=2 AND key_id=1 FOR UPDATE; $SL UPDATE subscriber SET sealed='new:bob',key_id=2 WHERE id=2;" & sleep 1.5; t notify_api "$(erase 2)"; wait
echo "SELECT '   '||state||' address='||coalesce(sealed,'empty') FROM subscriber WHERE id=2" | P
echo "K3 as written: status counts 0 while a serve with the old key is still writing"
t notify_api "INSERT INTO subscriber VALUES(1,11,3,'active',1,'old:cid'); $SL" & sleep 1.5; echo "   status: $(t notify_rekey "SELECT count(*) FROM subscriber WHERE key_id=1;") under key 1, old key removed"; wait
echo "SELECT '   afterwards under key 1: '||count(*) FROM subscriber WHERE key_id=1" | P
echo "K4 key row with a foreign key, same moment, other tenant"
T=22 t notify_api "INSERT INTO subscriber_fk VALUES(1,22,3,'active',1,'old:cid'); $SL" & sleep 1.5; echo "   retire key 1: [$(t notify_rekey "DELETE FROM encryption_key WHERE id=1 RETURNING 'retired';")]"; wait
echo "K5 after re-encryption key 1 is retired, then a late write under it"
T=22 t notify_rekey "UPDATE subscriber_fk SET sealed='new:cid',key_id=2 WHERE key_id=1;"; echo "   retire key 1: [$(t notify_rekey "DELETE FROM encryption_key WHERE id=1 RETURNING 'retired';")]"
echo "   late write: [$(t notify_api "INSERT INTO subscriber_fk VALUES(1,11,9,'active',1,'old:dan');")]"
D="INSERT INTO delivery(app_id,tenant_id,id) VALUES(1,11,50),(1,11,51); INSERT INTO secret_content SELECT 1,11,g,2,'\\xaa',now()+interval '10 min' FROM generate_series(50,51) g;"
t notify_api "$D"
echo "F1 as written: a code path ends the delivery and forgets the content"
t notify_worker "UPDATE delivery SET state='accepted',finished_at=now() WHERE id=50;"; echo "SELECT '   content left: '||count(*) FROM secret_content WHERE delivery_id=50" | P
P <<'S'
CREATE FUNCTION drop_secret() RETURNS trigger LANGUAGE plpgsql SECURITY INVOKER AS $$ BEGIN DELETE FROM secret_content WHERE app_id=NEW.app_id AND tenant_id=NEW.tenant_id AND delivery_id=NEW.id; RETURN NULL; END $$;
CREATE TRIGGER drop_secret AFTER UPDATE OF finished_at ON delivery FOR EACH ROW WHEN (NEW.finished_at IS NOT NULL) EXECUTE FUNCTION drop_secret();
S
echo "F2 the same with a trigger (caller's rights): worker, scheduler, api"
t notify_worker "UPDATE delivery SET state='accepted',finished_at=now() WHERE id=51;"; echo "SELECT '   worker, content left: '||count(*) FROM secret_content WHERE delivery_id=51" | P
t notify_api "$(echo "$D" | sed 's/50/60/g;s/51/61/g')"
echo "BEGIN; SET LOCAL ROLE notify_scheduler; UPDATE delivery SET state='expired',finished_at=now() WHERE id=60; COMMIT;" | P; t notify_api "UPDATE delivery SET state='cancelled',finished_at=now() WHERE id=61;"
echo "SELECT '   scheduler and api, content left: '||count(*) FROM secret_content WHERE delivery_id IN (60,61)" | P
echo FINISHED
```
