# run inside the container
T="SET app.tenant_id='00000000-0000-0000-0000-000000000001';"; I=11111111-0000-0000-0000-000000000001; TN=00000000-0000-0000-0000-000000000001
q(){ psql -qAtX -U postgres "$@"; }
q -c "DELETE FROM app_execution WHERE tenant_id='$TN' AND state='open'; INSERT INTO app_execution(tenant_id,id,installation_id,handler_key,trigger_kind,trigger_at) VALUES('$TN','aaaaaaaa-0000-0000-0000-000000000001','$I','h','manual',now()),('$TN','aaaaaaaa-0000-0000-0000-000000000002','$I','h','manual',now())"
echo "== R1 engine count then update, limit 1"
c(){ q <<S
$T SET ROLE w; BEGIN;
UPDATE app_execution SET attempt=1,running_until=now()+interval '150 s' WHERE tenant_id='$TN' AND id='$1' AND (SELECT count(*) FROM app_execution WHERE tenant_id='$TN' AND running_until>now())<1;
SELECT pg_sleep(1); COMMIT;
S
}
c aaaaaaaa-0000-0000-0000-000000000001 & c aaaaaaaa-0000-0000-0000-000000000002 & wait
q -c "SELECT 'running at once: '||count(*) FROM app_execution WHERE running_until>now()"
echo "== R1b slot row, limit 1"
s(){ q <<S
$T SET ROLE w; BEGIN;
WITH f AS (SELECT slot FROM app_engine_slot WHERE tenant_id='$TN' AND slot<=1 AND running_until<now() ORDER BY slot LIMIT 1 FOR UPDATE SKIP LOCKED)
UPDATE app_engine_slot s SET execution_id='$1',running_until=now()+interval '150 s' FROM f WHERE s.tenant_id='$TN' AND s.slot=f.slot RETURNING 'claimed by '||s.execution_id;
SELECT pg_sleep(1); COMMIT;
S
}
s aaaaaaaa-0000-0000-0000-000000000001 & s aaaaaaaa-0000-0000-0000-000000000002 & wait
kv(){ q <<S
$T SET ROLE w; BEGIN; $1
SELECT 'worker reads '||state FROM app_installation WHERE id='$I'; 
SELECT 'worker holds execution lock '||attempt FROM app_execution WHERE tenant_id='$TN' AND id='aaaaaaaa-0000-0000-0000-000000000001' AND state='open' FOR SHARE;
SELECT pg_sleep(2);
INSERT INTO app_kv SELECT '$TN','$I','k','v',1 WHERE EXISTS(SELECT 1 FROM app_installation WHERE id='$I' AND state='enabled' OR $2); COMMIT;
S
}
un(){ sleep $2; q <<S
$T SET ROLE a; BEGIN; $1
UPDATE app_installation SET state='uninstalled' WHERE id='$I';
DELETE FROM app_kv WHERE installation_id='$I'; COMMIT;
S
}
echo "== R2 kv.set against uninstall, as written"
kv "" true & un "" 1 & wait
q -c "SELECT 'state '||(SELECT state FROM app_installation)||', kv rows left: '||count(*) FROM app_kv"
L="SELECT pg_advisory_xact_lock"; K="(hashtextextended('app:$I',0));"
echo "== R2b with shared/exclusive advisory lock: worker first"
q -c "TRUNCATE app_kv; UPDATE app_installation SET state='enabled'"
kv "${L}_shared$K" true & un "$L$K" 1 & wait
q -c "SELECT 'state '||(SELECT state FROM app_installation)||', kv rows left: '||count(*) FROM app_kv"
echo "== R3 late attempt: FOR SHARE vs next claim"
( q <<S
$T SET ROLE w; BEGIN; UPDATE app_execution SET attempt=2 WHERE tenant_id='$TN' AND id='aaaaaaaa-0000-0000-0000-000000000001'; SELECT pg_sleep(1.5); COMMIT;
S
) & sleep 0.5; q <<S
$T SET ROLE w; BEGIN; SELECT 'old attempt passes' FROM app_execution WHERE tenant_id='$TN' AND id='aaaaaaaa-0000-0000-0000-000000000001' AND state='open' AND attempt=1 FOR SHARE; SELECT 'old attempt check done'; COMMIT;
S
wait
T="SET app.tenant_id='00000000-0000-0000-0000-000000000001';"; I=11111111-0000-0000-0000-000000000001; TN=00000000-0000-0000-0000-000000000001
K="(hashtextextended('app:$I',0))"
psql -qAtX -U postgres -c "TRUNCATE app_kv; UPDATE app_installation SET state='enabled'"
psql -qAtX -U postgres <<S &
$T SET ROLE a; BEGIN; SELECT pg_advisory_xact_lock$K; UPDATE app_installation SET state='uninstalled' WHERE id='$I'; DELETE FROM app_kv; SELECT pg_sleep(2); COMMIT;
S
sleep 0.7
psql -qAtX -U postgres <<S
$T SET ROLE w; BEGIN; SELECT pg_advisory_xact_lock_shared$K; SELECT 'worker reads '||state FROM app_installation WHERE id='$I'; COMMIT;
S
wait
