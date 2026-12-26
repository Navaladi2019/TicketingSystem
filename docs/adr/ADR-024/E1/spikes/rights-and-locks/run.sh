#!/bin/sh
# usage: sh run.sh   (needs Docker; one throwaway postgres:16.10, 1 CPU, no published port)
C=adr024e1-check; H=$(dirname "$0"); N=${N:-40}
docker run -d --rm --name $C --cpus 1 --memory 512m --network none -e POSTGRES_HOST_AUTH_METHOD=trust postgres:16.10 >/dev/null || exit 1
trap 'docker rm -f $C >/dev/null' EXIT
until docker exec $C psql -h 127.0.0.1 -U postgres -qc 'select 1' >/dev/null 2>&1; do sleep 1; done
P="docker exec -i $C psql -h 127.0.0.1 -U postgres -v VERBOSITY=terse"
$P -q -v QUIET=off < "$H/check.sql" 2>&1
T="SELECT set_config('app.tenant_id','aaaaaaaa-0000-0000-0000-000000000000',true);"
A="'aaaaaaaa-0000-0000-0000-000000000000'"
seed() { # N runs: parent p<n>, two agents c<n>, d<n>
echo "TRUNCATE workflow_ref, agent_run; SET client_min_messages = warning; DROP TABLE IF EXISTS t0; CREATE TABLE t0 AS SELECT clock_timestamp() + interval '10 s' AS t;
INSERT INTO workflow_ref SELECT $A, md5('p'||n)::uuid, 'nava.interpreter' FROM generate_series(1,$N) n;
INSERT INTO workflow_ref SELECT $A, md5(k||n)::uuid, 'nava.agent' FROM generate_series(1,$N) n, (VALUES ('c'),('d')) v(k);
INSERT INTO agent_run SELECT $A, md5(k||n)::uuid, 'p'||n, 'waiting' FROM generate_series(1,$N) n, (VALUES ('c'),('d')) v(k);"; }
at() { echo "SELECT pg_sleep_until((SELECT t FROM t0) + $1 * interval '100 ms' + random() * interval '25 ms');"; } # all sessions meet at run n
stop() { echo "BEGIN; SET LOCAL ROLE nava_app; $T
SELECT 1 FROM workflow_ref WHERE outbox_id=md5('p$1')::uuid AND closed_at IS NULL FOR UPDATE;
SELECT pg_sleep(0.01);
SELECT 1 FROM workflow_ref WHERE outbox_id IN (SELECT id FROM agent_run WHERE workflow_id='p$1') AND closed_at IS NULL ORDER BY outbox_id FOR UPDATE;
SELECT pg_sleep(0.01);
SELECT 1 FROM agent_run WHERE workflow_id='p$1' AND closed_at IS NULL ORDER BY id FOR UPDATE;
UPDATE workflow_ref SET closed_at=now(), outcome='stopped' WHERE closed_at IS NULL AND (outbox_id=md5('p$1')::uuid OR outbox_id IN (SELECT id FROM agent_run WHERE workflow_id='p$1'));
UPDATE agent_run SET status='cancelled', closed_at=now() WHERE workflow_id='p$1' AND closed_at IS NULL; COMMIT;"; }
finish() { echo "BEGIN; SET LOCAL ROLE nava_worker; $T
WITH r AS (UPDATE workflow_ref SET closed_at=now(), outcome='$3' WHERE outbox_id=md5('$1')::uuid AND closed_at IS NULL RETURNING outbox_id)
SELECT count(*) AS won FROM r \\gset
SELECT pg_sleep(0.01);
\\if :won
UPDATE agent_run SET status='$2', closed_at=now() WHERE id=md5('$1')::uuid AND closed_at IS NULL;
\\endif
COMMIT;"; }
wrong() { echo "BEGIN; SET LOCAL ROLE nava_worker; $T
UPDATE agent_run SET status='succeeded', closed_at=now() WHERE id=md5('$1')::uuid AND closed_at IS NULL;
SELECT pg_sleep(0.05);
UPDATE workflow_ref SET closed_at=now(), outcome='completed' WHERE outbox_id=md5('$1')::uuid AND closed_at IS NULL; COMMIT;"; }
each() { for n in $(seq 1 "$N"); do at "$n"; "$1" "$2$n" $3 $4; done; }
stops() { for n in $(seq 1 "$N"); do at "$n"; stop "$n"; done; }
race() { # $1 = the agent's way of finishing
rm -rf "$H/.tmp"; mkdir -p "$H/.tmp"
stops > "$H/.tmp/1"; each $1 c succeeded completed > "$H/.tmp/2"; each finish d failed failed > "$H/.tmp/3"; each finish c failed failed > "$H/.tmp/4"
seed | $P -q
for f in 1 2 3 4; do $P -q < "$H/.tmp/$f" > "$H/.tmp/$f.out" 2>&1 & done; wait
echo "errors: $(cat "$H"/.tmp/*.out | grep -c ERROR), deadlocks: $(cat "$H"/.tmp/*.out | grep -c 'deadlock detected')"
echo "SELECT count(*) AS agents, count(*) FILTER (WHERE (r.closed_at IS NULL) <> (a.closed_at IS NULL)) AS one_open_one_closed,
 count(*) FILTER (WHERE a.closed_at IS NULL) AS open,
 count(*) FILTER (WHERE (r.outcome, a.status) NOT IN (('stopped','cancelled'),('completed','succeeded'),('failed','failed'))) AS disagree,
 count(*) FILTER (WHERE status='cancelled') AS stopped, count(*) FILTER (WHERE status='succeeded') AS finished, count(*) FILTER (WHERE status='failed') AS failed
FROM workflow_ref r JOIN agent_run a ON a.tenant_id=r.tenant_id AND a.id=r.outbox_id;" | $P; rm -rf "$H/.tmp"; }
echo "==== 3 stop, the agent's own finish and the hourly check at once, $N runs with two agents each: expect 0 errors, 0 one_open_one_closed, 0 open, 0 disagree"
race finish
echo "==== 4 the same, but the agent's finish takes agent_run first (the wrong order): expect deadlocks"
race wrong
echo "==== 5 a stop while an agent is being created: the creator holds the parent FOR SHARE, so the stop waits and then finds the new agent. Expect 1 agent, stopped"
echo "TRUNCATE workflow_ref, agent_run; INSERT INTO workflow_ref VALUES ($A, md5('p1')::uuid, 'nava.interpreter');" | $P -q
echo "BEGIN; SET LOCAL ROLE nava_worker; $T SELECT 1 FROM workflow_ref WHERE outbox_id=md5('p1')::uuid AND closed_at IS NULL FOR SHARE;
SELECT pg_sleep(2);
INSERT INTO agent_run VALUES ($A, md5('c1')::uuid, 'p1'); INSERT INTO workflow_ref VALUES ($A, md5('c1')::uuid, 'nava.agent'); COMMIT;" | $P -q >/dev/null 2>&1 &
sleep 1; stop 1 | $P -q > /dev/null; wait
echo "SELECT kind, r.outcome, a.status FROM workflow_ref r LEFT JOIN agent_run a ON a.id=r.outbox_id ORDER BY kind;" | $P
echo "==== 6 creating an agent after the stop: expect no parent row, so nothing is inserted"
echo "BEGIN; SET LOCAL ROLE nava_worker; $T SELECT 1 AS parent FROM workflow_ref WHERE outbox_id=md5('p1')::uuid AND closed_at IS NULL FOR SHARE; COMMIT;" | $P -q
late() { # $1 = FOR SHARE or nothing: an agent's write is held between its check and its commit while a stop runs
echo "TRUNCATE workflow_ref, agent_run; DROP TABLE IF EXISTS wrote; CREATE TABLE wrote (at timestamptz); GRANT INSERT ON wrote TO nava_worker;
INSERT INTO workflow_ref VALUES ($A, md5('p1')::uuid, 'nava.interpreter'), ($A, md5('c1')::uuid, 'nava.agent'); INSERT INTO agent_run VALUES ($A, md5('c1')::uuid, 'p1', 'running');" | $P -q 2>/dev/null
echo "BEGIN; SET LOCAL ROLE nava_worker; $T SELECT count(*) AS open FROM (SELECT 1 FROM agent_run WHERE id=md5('c1')::uuid AND closed_at IS NULL $1) x \\gset
SELECT pg_sleep(20);
\\if :open
INSERT INTO wrote VALUES (clock_timestamp());
\\endif
COMMIT;" | $P -q >/dev/null 2>&1 &
sleep 6; stop 1 | $P -q >/dev/null 2>&1; echo "SELECT count(*) AS writes_committed_when_the_stop_returns FROM wrote;" | $P; wait
echo "SELECT count(*) AS writes_in_the_end FROM wrote;" | $P; }
echo "==== 7 an agent's write is held between its check and its commit, with FOR SHARE: expect 1 and 1, the stop waited"
late "FOR SHARE"
echo "==== 8 control, without FOR SHARE: expect 0 and 1, a write after the stop"
late ""
