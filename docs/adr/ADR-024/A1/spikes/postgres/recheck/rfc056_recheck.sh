# RFC-056 rev 1 re-check: PG-1 (unanswered) and PG-2 (insert only when the position moves). Functional, not a benchmark.
# usage: bash rfc056_recheck.sh   (needs rfc056_setup.sql beside it, and Docker)
C=rfc056-rc2; docker run -d --rm --name $C --cpus 1 --memory 1g --network none -e POSTGRES_HOST_AUTH_METHOD=trust postgres:16.10 >/dev/null || exit 1
trap 'docker rm -f $C >/dev/null' EXIT
q(){ docker exec -i $C psql -h 127.0.0.1 -U postgres -qAtX -v ON_ERROR_STOP=1 "$@"; }
until q -c 'select 1' >/dev/null 2>&1; do sleep 1; done
q < rfc056_setup.sql >/dev/null || exit 1
docker exec -i $C bash <<'INNER'
q(){ psql -h 127.0.0.1 -U postgres -qAtX -v ON_ERROR_STOP=1 "$@"; }
waits(){ for i in $(seq 1 200); do n=$(q -c "SELECT count(*) FROM pg_stat_activity WHERE wait_event_type='Lock'"); [ "$n" -gt 0 ] && { echo "second session is waiting for the first"; return; }; sleep 0.02; done; echo "NO OVERLAP"; }
held(){ for i in $(seq 1 200); do [ "$(q -c "SELECT count(*) FROM pg_stat_activity WHERE wait_event='PgSleep'")" -gt 0 ] && return; sleep 0.02; done; }
sz(){ q -c "VACUUM FULL app_execution" -c "SELECT 'heap bytes '||pg_relation_size('app_execution')||', avg row '||round(avg(pg_column_size(e.*)),1) FROM app_execution e"; }
echo "== size without, then with unanswered"; sz
q -c "ALTER TABLE app_execution ADD unanswered boolean NOT NULL DEFAULT false; GRANT UPDATE(unanswered) ON app_execution TO nava_worker"; sz
TN=00000000-0000-0000-0000-000000000001; I=11111111-0000-0000-0000-000000000001; S=55555555-0000-0000-0000-000000000001
W="SET app.tenant_id='$TN'; SET ROLE nava_worker;"; A="SET app.tenant_id='$TN'; SET ROLE nava_app;"
run(){ echo "dddddddd-0000-0000-0000-00000000000$1"; }
# one NextStep that reaches S: lock run, decide, move, insert only if moved
next(){ q <<X
$W BEGIN;
SELECT step_id IS DISTINCT FROM '$S' AND app_execution_id IS NULL AS moves FROM workflow_ref WHERE tenant_id='$TN' AND outbox_id='$(run $1)' AND closed_at IS NULL FOR UPDATE \gset
\if :moves
UPDATE workflow_ref SET step_id='$S' WHERE tenant_id='$TN' AND outbox_id='$(run $1)';
INSERT INTO app_execution(tenant_id,id,installation_id,handler_key,trigger_kind,record_id,origin_id,run_id,step_id,definition_version_id,due_at) VALUES('$TN','eeeeeeee-0000-0000-0000-00000000000$1','$I','h','workflow',gen_random_uuid(),gen_random_uuid(),'$(run $1)','$S',gen_random_uuid(),now());
SELECT 'booked';
\else
SELECT CASE WHEN EXISTS(SELECT 1 FROM app_execution e JOIN workflow_ref w ON w.tenant_id=e.tenant_id AND e.id=COALESCE(w.app_execution_id,e.id) WHERE e.tenant_id='$TN' AND e.trigger_kind='workflow' AND w.outbox_id='$(run $1)' AND (w.app_execution_id IS NOT NULL OR e.run_id=w.outbox_id AND e.step_id='$S')) THEN 'uses the row' ELSE 'app_result_expired' END;
\endif
COMMIT;
X
}
newrun(){ q -c "INSERT INTO workflow_ref VALUES('$TN','$(run $1)','44444444-0000-0000-0000-000000000001',NULL,$2)"; }
age(){ q -c "UPDATE app_execution SET created_at=now()-interval '$2' WHERE id='eeeeeeee-0000-0000-0000-00000000000$1'" -c "UPDATE app_connection_call SET created_at=now()-interval '$2' WHERE execution_id='eeeeeeee-0000-0000-0000-00000000000$1'"; }
purge(){ q -c "SET ROLE nava_purge" -c "DELETE FROM app_execution" -c "DELETE FROM app_connection_call"; }
E(){ echo "eeeeeeee-0000-0000-0000-00000000000$1"; }
rec="UPDATE app_execution e SET unanswered=EXISTS(SELECT 1 FROM app_connection_call c WHERE c.tenant_id=e.tenant_id AND c.execution_id=e.id AND c.state='started')"
lock(){ echo "SELECT 1 FROM app_execution WHERE tenant_id='$TN' AND id='$(E $1)' AND state<>'closed' FOR UPDATE"; }
claim(){ q <<X
$W SET application_name='$1$2'; BEGIN; SELECT count(*)>0 AS open FROM ($(lock $1)) x \gset
\if :open
INSERT INTO app_connection_call VALUES('$TN','$(E $1)','$2','started'); $rec WHERE tenant_id='$TN' AND id='$(E $1)';
\endif
SELECT pg_sleep(${3:-0}) \g /dev/null
COMMIT;
X
}
store(){ q <<X
$W SET application_name='$1$2'; BEGIN; SELECT count(*)>0 AS open FROM ($(lock $1)) x \gset
\if :open
UPDATE app_connection_call SET state='$3' WHERE tenant_id='$TN' AND execution_id='$(E $1)' AND call_key='$2'; $rec WHERE tenant_id='$TN' AND id='$(E $1)';
\else
SELECT 'store refused: closed';
\endif
SELECT pg_sleep(${4:-0}) \g /dev/null
COMMIT;
X
}
stop(){ q -c "$A UPDATE app_execution SET state='closed',outcome='cancelled' WHERE tenant_id='$TN' AND run_id='$(run $1)' AND trigger_kind='workflow' AND state<>'closed'"; }
way(){ q -c "$W SELECT CASE WHEN unanswered THEN 'on_unknown' WHEN outcome='ok' THEN 'next' ELSE outcome END FROM app_execution WHERE id='$(E $1)'"; }
calls(){ q -c "SELECT 'call rows left '||count(*) FROM app_connection_call WHERE execution_id='$(E $1)'"; }
echo "== PG-2 first arrival, repeat, repeat after 33 days and the purge"; newrun 1 NULL; next 1; next 1; age 1 '33 days'; purge; next 1
q -c "SELECT 'executions of this run: '||count(*) FROM app_execution WHERE run_id='$(run 1)'"
echo "== PG-2 a run that took over an execution, before and after its purge"; newrun 2 NULL; next 2; newrun 3 "'$(E 2)'"; next 3; age 2 '33 days'; purge; next 3
echo "== PG-1 lost answer, app ends normally, day 8"; newrun 4 NULL; next 4; claim 4 create; q -c "$W UPDATE app_execution SET state='closed',outcome='ok' WHERE id='$(E 4)'"; way 4; age 4 '8 days'; purge; calls 4; way 4
echo "== PG-1 answered; never sent; one of two answered"; for n in 5 6 7; do newrun $n NULL; next $n; claim $n a; done; store 5 a done; store 6 a not_sent; claim 7 b; store 7 b done
for n in 5 6 7; do q -c "SELECT unanswered FROM app_execution WHERE id='$(E $n)'"; done
echo "== PG-1 stop waits for a claim in progress; a late answer is refused and changes nothing"; newrun 8 NULL; next 8; claim 8 a 3 & held; stop 8 & waits; wait; store 8 a done; q -c "SELECT state,outcome,unanswered FROM app_execution WHERE id='$(E 8)'"
echo "== PG-1 two transactions at once: late answer for a, new claim of b (expect t), then b answered (expect f)"; newrun 9 NULL; next 9; claim 9 a; store 9 a done 3 & held; claim 9 b & waits; wait; q -c "SELECT unanswered FROM app_execution WHERE id='$(E 9)'"; store 9 b done; q -c "SELECT unanswered FROM app_execution WHERE id='$(E 9)'"
echo "== nava_app writes acted or unanswered"; psql -h 127.0.0.1 -U postgres -qAtX -c "$A UPDATE app_execution SET unanswered=false" 2>&1; psql -h 127.0.0.1 -U postgres -qAtX -c "$A UPDATE app_execution SET acted=true" 2>&1
INNER
