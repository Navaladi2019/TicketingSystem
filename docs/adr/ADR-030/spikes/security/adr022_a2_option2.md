# ADR-022-A2, option 2: unknown tenant and late registration

PostgreSQL 16, throwaway container, correctness only.

```
N1 bare 404, then a late registration
   delete: []
   late put: [registered]
   app 1: active
N2 delete leaves a marker, then a late registration
   delete: [finished]
   late put: []
   app 1: deleted
N3 same moment, delete first
finished
   put: []
   app 1: deleted
N4 same moment, registration first
registered
   delete: [finished]
   app 1: deleted
N5 key limited to tenant other, bare 404 for a tenant that has data
   delete: []
   app 1: active
   app 2: active
N6 same key, delete with a marker
   delete: [ERROR:  new row violates row-level security policy for table "tenant"]
   app 1: active
   app 2: active
FINISHED
rfc053o2
```

```bash
#!/bin/bash
export PGPASSWORD=x
P(){ psql -U postgres -h 127.0.0.1 -v ON_ERROR_STOP=1 -qAt 2>&1; }
P <<'S'
CREATE TABLE tenant(app_id bigint, id bigint GENERATED ALWAYS AS IDENTITY, ref text, state text NOT NULL, PRIMARY KEY(app_id,id), UNIQUE(app_id,ref));
ALTER TABLE tenant ENABLE ROW LEVEL SECURITY; ALTER TABLE tenant FORCE ROW LEVEL SECURITY;
CREATE ROLE notify_api LOGIN; GRANT SELECT,INSERT,UPDATE ON tenant TO notify_api;
CREATE POLICY wall ON tenant TO notify_api USING (app_id=current_setting('notify.app_id')::bigint AND (nullif(current_setting('notify.key_tenant',true),'') IS NULL OR ref=current_setting('notify.key_tenant',true)));
INSERT INTO tenant(app_id,ref,state) VALUES(1,'live','active'),(2,'live','active');
S
q(){ echo "BEGIN; SET LOCAL ROLE notify_api; SET LOCAL notify.app_id='$1'; SET LOCAL notify.key_tenant='$2'; $3 $4 COMMIT;" | P; }
put(){ echo "INSERT INTO tenant(app_id,ref,state) VALUES(1,'$1','active') ON CONFLICT(app_id,ref) DO UPDATE SET state='active' WHERE tenant.state<>'deleted' RETURNING 'registered';"; }
del404(){ echo "UPDATE tenant SET state='deleted' WHERE ref='$1' RETURNING 'deleted';"; }
del(){ echo "INSERT INTO tenant(app_id,ref,state) VALUES($2,'$1','deleted') ON CONFLICT(app_id,ref) DO UPDATE SET state='deleted' RETURNING 'finished';"; }
st(){ echo "SELECT '   app '||app_id||': '||state FROM tenant WHERE ref='$1' ORDER BY app_id" | P; }
H="RESET ROLE; DO \$\$ BEGIN PERFORM pg_sleep(4); END \$\$;"
echo "N1 bare 404, then a late registration"; echo "   delete: [$(q 1 '' "$(del404 a)")]"; echo "   late put: [$(q 1 '' "$(put a)")]"; st a
echo "N2 delete leaves a marker, then a late registration"; echo "   delete: [$(q 1 '' "$(del b 1)")]"; echo "   late put: [$(q 1 '' "$(put b)")]"; st b
echo "N3 same moment, delete first"; q 1 '' "$(del c 1)" "$H" & sleep 1.5; echo "   put: [$(q 1 '' "$(put c)")]"; wait; st c
echo "N4 same moment, registration first"; q 1 '' "$(put d)" "$H" & sleep 1.5; echo "   delete: [$(q 1 '' "$(del d 1)")]"; wait; st d
echo "N5 key limited to tenant other, bare 404 for a tenant that has data"; echo "   delete: [$(q 1 other "$(del404 live)")]"; st live
echo "N6 same key, delete with a marker"; echo "   delete: [$(q 1 other "$(del live 1)")]"; st live
echo FINISHED
```
