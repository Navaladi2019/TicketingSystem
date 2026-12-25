T=00000000-0000-0000-0000-000000000001
q() { docker exec -i rfc048-dm1 psql -U postgres -X -q -At; }
tok() { q <<SQL
SET ROLE nava_app; BEGIN; SELECT set_config('app.tenant_id','$T',true) \g /dev/null
UPDATE app_installation SET version=version+1 WHERE tenant_id='$T';
SELECT count(*) AS n, count(*)<2 AS ok FROM scoped_token WHERE revoked_at IS NULL AND expires_at>now() \gset
\echo token $1: sees :n live, may issue :ok
SELECT pg_sleep(8) \g /dev/null
\if :ok
INSERT INTO scoped_token(tenant_id,token_hash,principal_id,installation_id,expires_at) SELECT tenant_id,sha256('$1'),principal_id,id,now()+interval '1 day' FROM app_installation;
INSERT INTO audit_log(tenant_id,action,subject_type,subject_id,version_after) SELECT tenant_id,'update','app_installation',id,version FROM app_installation;
COMMIT;
\else
ROLLBACK;
\endif
SQL
}
inst() { q <<SQL
SET ROLE nava_app; BEGIN; SELECT set_config('app.tenant_id','$T',true) \g /dev/null
SELECT pg_advisory_xact_lock(hashtextextended('app_installation:' || '$T', 0)) \g /dev/null
SELECT count(*) AS n, count(*)<2 AS ok FROM app_installation WHERE state<>'uninstalled' \gset
\echo install $1: sees :n live, limit 2 for the test, may install :ok
SELECT pg_sleep(8) \g /dev/null
\if :ok
INSERT INTO app_installation(tenant_id,id,principal_id,app_key) VALUES('$T',gen_random_uuid(),gen_random_uuid(),'$1');
INSERT INTO audit_log(tenant_id,action,subject_type,subject_id,version_after) SELECT tenant_id,'create','app_installation',id,version FROM app_installation WHERE app_key='$1';
COMMIT;
\else
ROLLBACK;
\endif
SQL
}
echo "DELETE FROM scoped_token; INSERT INTO scoped_token(tenant_id,token_hash,principal_id,installation_id,expires_at) SELECT tenant_id,sha256('live1'),principal_id,id,now()+interval '1 day' FROM app_installation;" | q
tok a & tok b & wait; echo "select 'live tokens after: '||count(*) from scoped_token" | q
inst a & inst b & wait; echo "select 'installations after: '||count(*) from app_installation" | q
