# RFC-058: the migration order with narrow temporary policies

PostgreSQL 16.10 in a throwaway container. The setup is the Setup block of `rfc-058-u1-spike.md` (Postgres specialist, TICK-1835), unchanged: real registry and platform log tables from `bb975a6`, stubs around them, 3 integration rows and 1 browser row. Functional check only; the repo's test suite wasn't run.

## Script
```sql
\set VERBOSITY verbose
SET SESSION AUTHORIZATION nava_migrator;
BEGIN;
SET LOCAL lock_timeout='5s';
ALTER TABLE embedding_client_registry ADD CONSTRAINT embedding_client_registry_integration_retired_check CHECK (kind <> 'integration' OR state='retired') NOT VALID;
CREATE POLICY tmp_s ON platform_audit_log FOR SELECT TO nava_migrator USING (subject_type = 'embedding_client_registry' AND action = 'state_change' AND actor_system = 'migration:adr-007-a3' AND txid = pg_current_xact_id());
CREATE POLICY tmp_i ON platform_audit_log FOR INSERT TO nava_migrator WITH CHECK (subject_type = 'embedding_client_registry' AND action = 'state_change' AND actor_system = 'migration:adr-007-a3' AND txid = pg_current_xact_id());
\echo older entries the migrator can see (want 0)
SELECT count(*) FROM platform_audit_log;
SAVEPOINT a;
\echo another subject (want 42501)
INSERT INTO platform_audit_log(id,action,subject_type,subject_key,actor_system,source) VALUES (gen_random_uuid(),'state_change','tenant','x','migration:adr-007-a3','system');
ROLLBACK TO a;
\echo another actor (want 42501)
INSERT INTO platform_audit_log(id,action,subject_type,subject_key,actor_system,source) VALUES (gen_random_uuid(),'state_change','embedding_client_registry','int-1','operator:op','system');
ROLLBACK TO a;
WITH r AS (UPDATE embedding_client_registry SET state='retired' WHERE kind='integration' AND state='active' RETURNING client_id)
INSERT INTO platform_audit_log(id,action,subject_type,subject_key,actor_system,source)
SELECT gen_random_uuid(),'state_change','embedding_client_registry',client_id,'migration:adr-007-a3','system' FROM r;
SET CONSTRAINTS embedding_client_registry_platform_audit_commit_check IMMEDIATE;
DROP POLICY tmp_s ON platform_audit_log;
DROP POLICY tmp_i ON platform_audit_log;
ALTER TABLE embedding_client_registry VALIDATE CONSTRAINT embedding_client_registry_integration_retired_check;
COMMIT;
RESET SESSION AUTHORIZATION;
SELECT client_id,kind,state FROM embedding_client_registry ORDER BY 1;
SELECT action,actor_system,count(*) FROM platform_audit_log GROUP BY 1,2 ORDER BY 1,2;
SELECT count(*) AS migrator_policies FROM pg_policy WHERE 'nava_migrator'::regrole = ANY(polroles);
SELECT conname,convalidated FROM pg_constraint WHERE conname LIKE '%retired_check';
```

## Output
```
SET
BEGIN
SET
ALTER TABLE
CREATE POLICY
CREATE POLICY
older entries the migrator can see (want 0)
 count 
-------
     0
(1 row)

SAVEPOINT
another subject (want 42501)
ERROR:  42501: new row violates row-level security policy for table "platform_audit_log"
LOCATION:  ExecWithCheckOptions, execMain.c:2182
ROLLBACK
another actor (want 42501)
ERROR:  42501: new row violates row-level security policy for table "platform_audit_log"
LOCATION:  ExecWithCheckOptions, execMain.c:2182
ROLLBACK
INSERT 0 3
SET CONSTRAINTS
DROP POLICY
DROP POLICY
ALTER TABLE
COMMIT
RESET
 client_id |    kind     |  state  
-----------+-------------+---------
 int-1     | integration | retired
 int-2     | integration | retired
 int-3     | integration | retired
 web-1     | browser     | active
(4 rows)

    action    |     actor_system     | count 
--------------+----------------------+-------
 create       | operator:op          |     4
 state_change | migration:adr-007-a3 |     3
(2 rows)

 migrator_policies 
-------------------
                 0
(1 row)

                       conname                       | convalidated 
-----------------------------------------------------+--------------
 embedding_client_registry_integration_retired_check | t
(1 row)

```
