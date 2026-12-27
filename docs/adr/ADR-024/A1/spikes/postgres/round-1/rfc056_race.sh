q(){ psql -qAtX -h 127.0.0.1 -U postgres "$@"; }
T="SET app.tenant_id='00000000-0000-0000-0000-000000000001'; SET ROLE nava_app;"; TN=00000000-0000-0000-0000-000000000001; I=99999999-0000-0000-0000-000000000001
reset(){ q -c "DELETE FROM workflow_app_use; DELETE FROM app_installation; INSERT INTO app_installation VALUES('$TN','$I',1)"; }
publish(){ q <<S
$T BEGIN; SELECT pg_sleep(${2:-0}) \g /dev/null
SELECT app_version FROM app_installation WHERE id='$I' $1 \g /dev/null
SELECT app_version=1 AS ok FROM app_installation WHERE id='$I' \gset
SELECT pg_sleep(1) \g /dev/null
\if :ok
INSERT INTO workflow_app_use VALUES('$TN',gen_random_uuid(),gen_random_uuid(),'$I','create_issue');
\endif
COMMIT;
S
}
upgrade(){ q <<S
$T SELECT pg_sleep(0.3) \g /dev/null
BEGIN; SELECT 1 FROM app_installation WHERE id='$I' $1 \g /dev/null
SELECT count(*)=0 AS free FROM workflow_app_use WHERE installation_id='$I' \gset
SELECT pg_sleep($2) \g /dev/null
\if :free
UPDATE app_installation SET app_version=2 WHERE id='$I';
\endif
COMMIT;
S
}
show(){ q -c "SELECT 'version '||app_version||', workflows using the removed handler: '||(SELECT count(*) FROM workflow_app_use) FROM app_installation"; }
echo "==== U1 publish and upgrade at once, no lock (foreign key present)"; reset; publish "" & upgrade "" 0 & wait; show
echo "==== U2 publish FOR SHARE, upgrade FOR NO KEY UPDATE first"; reset; publish "FOR SHARE" & upgrade "FOR NO KEY UPDATE" 0 & wait; show
echo "==== U3 the same locks, upgrade first"; reset; upgrade "FOR NO KEY UPDATE" 1 & publish "FOR SHARE" 0.6 & wait; show
