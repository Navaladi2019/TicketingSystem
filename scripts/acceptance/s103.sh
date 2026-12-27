#!/bin/sh
# S103 acceptance kit (TICK-1804, ADR-027 D5 to D7): two people get an email when workflows can't run.
# See docs/acceptance/S103/README.md. Walks the story's four criteria:
#   1  Temporal stops: both people get TemporalUnreachable within 8 minutes; it starts again: both are told
#      so, and a ticket saved meanwhile gets its workflow
#   2  the relay stops: both people get RelayCheckDown within 8 minutes, and are told when it is back
#   3  a lock blocks the relay's claims: each claim ends after 10 seconds with an error, and work goes on
#      when the lock is gone
#   4  the rule tests: each of the eight alerts fires just above its limit and not before
# and that no other outage alert was emailed, no email names a tenant, and tenant B can't see the ticket.
#
# Usage, from the repository root, in the shell that started the fresh stack (README, "Try it"):
#   sh scripts/acceptance/s103.sh
# About 30 minutes, most of it waiting. Exit 0 only when every check passes; 2 when a setup step fails.
# It uses new names each run, so it can run twice.
set -eu
cd "$(dirname "$0")/../.."
. docs/acceptance/S78/tools/lib.sh
die() { echo "s103: $*" >&2; exit 2; }
MAIL="http://localhost:${NAVA_MAIL_PORT:-18084}"
PROM="http://localhost:${PROMETHEUS_PORT:-9091}"
AM="http://localhost:${ALERTMANAGER_PORT:-9093}"
TYPE=s103_ticket_$RUN
stopped=
finish() {
	st=$?
	# shellcheck disable=SC2086 # service names
	[ -z "$stopped" ] || dc start $stopped >/dev/null 2>&1 || echo "s103: could not start $stopped again" >&2
	rm -rf "$tmp"
	exit "$st"
}
trap finish EXIT

mail() { mode=$1; shift; node docs/acceptance/S103/tools/mail.mjs "$mode" "$MAIL" "$@"; }
# emailed <check> <FIRING|RESOLVED> <alert> <since> <seconds>: both people got it in time, with the environment, the pod and the page.
emailed() {
	if out=$(mail wait "$2" "$3" "$4" "$5"); then pass "$1"; else fail "$1"; fi
	printf '%s\n' "$out" | sed 's/^/       /'
}
stop() { stopped=$*; dc stop "$@" >/dev/null 2>&1 || die "could not stop $*"; }
start() { dc start "$@" >/dev/null 2>&1 || die "could not start $*"; stopped=; }
sign_in() {
	ADMIN=$(token admin@tenant-a.test dev-only-admin-a) || exit 2
	BOB=$(token bob@tenant-b.test dev-only-bob) || exit 2
}
ticket() { contract "$ADMIN" active "$(day UTC 10)"; }
# rows <record> <condition>: how many of the record's workflow starts match it.
rows() { echo "SELECT count(*) FROM outbox WHERE tenant_id = '$A' AND kind = 'nava.interpreter' AND payload->>'record_id' = '$1' AND $2"; }
ran() { # <check> <record> <seconds>: the ticket's workflow finished, once.
	wait_for "$3" "SELECT (SELECT count(*) FROM workflow_ref WHERE tenant_id = '$A' AND record_id = '$2' AND closed_at IS NOT NULL) = 1" || true
	sign_in
	eq "$1" "$(field "$ADMIN" "$2" renewal)" due
}

echo "== setup: run $RUN, the tenants, a ticket type and a workflow that starts with each new ticket"
curl -fsS -o /dev/null "$CORE/health/ready" || die "nava-core is not ready at $CORE: start the stack first"
curl -fsS -o /dev/null "$PROM/-/ready" || die "no Prometheus at $PROM: start the stack with COMPOSE_PROFILES=operator"
curl -fsS -o /dev/null "$AM/-/ready" || die "no Alertmanager at $AM: start the stack with COMPOSE_PROFILES=operator"
BEGAN=$(mail now) || die "no mail catcher at $MAIL: start the stack with deploy/compose/compose.portal.yaml"
sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
sign_in
make_type "$ADMIN" "$A"
eq "setup: publish the workflow" "$(publish "$ADMIN" "s103_mark_$RUN" "{\"format\":\"nava.workflow/v1\",\"trigger\":{\"on\":\"record.created\",\"entity\":\"$TYPE\"},$SET_DUE}")" 201
FIRST=$(ticket)
ran "setup: a ticket's workflow runs while all is well" "$FIRST" 60

echo "== step 1: Temporal stops"
T=$(mail now)
stop temporal temporal-server
sign_in
WAITING=$(ticket)
eq "step 1: a ticket is saved while Temporal is down" "$(json "$tmp/body" j.id)" "$WAITING"
emailed "step 1: within 8 minutes both people get TemporalUnreachable, with the environment, the pod and the page" FIRING TemporalUnreachable "$T" 480
eq "step 1: the ticket's workflow start is still waiting" "$(psql_su "$(rows "$WAITING" 'dispatched_at IS NULL AND dead_at IS NULL')")" 1
T=$(mail now)
start temporal-server temporal
emailed "step 1: Temporal is back, and both are told that it is over" RESOLVED TemporalUnreachable "$T" 600
ran "step 1: the ticket saved during the outage got its workflow" "$WAITING" 420

echo "== step 2: the relay stops"
T=$(mail now)
stop nava-relay
emailed "step 2: within 8 minutes both people get RelayCheckDown" FIRING RelayCheckDown "$T" 480
T=$(mail now)
start nava-relay
emailed "step 2: the relay is back, and both are told that it is over" RESOLVED RelayCheckDown "$T" 600

echo "== step 3: a lock blocks the relay's claims for 45 seconds"
SINCE=$(psql_su "SELECT to_char(now() AT TIME ZONE 'UTC', 'YYYY-MM-DD\"T\"HH24:MI:SS\"Z\"')")
psql_su "BEGIN; LOCK TABLE outbox IN EXCLUSIVE MODE; SELECT pg_sleep(45); COMMIT;" >/dev/null &
wait $! || die "could not lock the outbox"
dc logs --no-log-prefix --since "$SINCE" nava-relay >"$tmp/relay.log" 2>&1
# The seconds between one failed claim and the next: 10, and the 0.5 s the relay waits between polls.
GAPS=$(node -e 'const t=require("fs").readFileSync(process.argv[1],"utf8").split("\n").flatMap(l=>{try{const j=JSON.parse(l);return j.msg==="outbox relay poll failed"?[new Date(j.time)]:[]}catch{return[]}});process.stdout.write(t.slice(1).map((x,i)=>((x-t[i])/1000).toFixed(1)).join(" "))' "$tmp/relay.log")
grep -m1 'outbox relay poll failed' "$tmp/relay.log" | sed 's/^/       /' || true
eq "step 3: each claim ends after 10 seconds with an error (seconds between them: $GAPS)" \
	"$(node -p 'const g=process.argv[1].split(" ").filter(Boolean).map(Number);g.length>=2&&g.every(x=>x>=10&&x<12)' "$GAPS")" true
sign_in
AFTER=$(ticket)
ran "step 3: the lock is gone, and a new ticket gets its workflow" "$AFTER" 60

echo "== step 4: the rule tests"
tag=$(sed -n 's/^| `prom\/prometheus` | \([^ |]*\) |.*/\1/p' docs/pins.md)
rules=$(cd deploy/compose/prometheus && { pwd -W 2>/dev/null || pwd; })
if MSYS_NO_PATHCONV=1 docker run --rm --network none --entrypoint promtool -v "$rules:/p:ro" -w /p/tests "prom/prometheus:$tag" \
	test rules relay_test.yml >"$tmp/promtool" 2>&1; then
	pass "step 4: each alert fires just above its limit and not before; a large import sets none off"
else
	fail "step 4: $(cat "$tmp/promtool")"
fi
for alert in TemporalUnreachable RelayLoopStalled RelayCheckDown RelayNotSending OutboxRedeliveryLate OutboxRedeliveryUrgent OutboxOverdue OutboxRowsDead; do
	eq "step 4: $alert is loaded in the running Prometheus" \
		"$(curl -fsS "$PROM/api/v1/rules?type=alert&rule_name[]=$alert" -g -o "$tmp/body" && json "$tmp/body" 'j.data.groups.flatMap(g=>g.rules).map(r=>r.name+" "+r.labels.severity).join()')" "$alert critical"
done

echo "== no false alarm, no tenant"
FIRED=$(mail fired "$BEGAN")
echo "       alerts emailed during the run: $FIRED"
others=$(printf '%s\n' "$FIRED" | tr ' ' '\n' | grep -E '^(Relay|Outbox|Temporal)' | grep -vxE 'TemporalUnreachable|RelayCheckDown' | tr '\n' ' ' || true)
eq "no other outage alert was emailed" "${others:-none}" none
eq "emails that name a tenant" "$(mail mentions "$A" "$B" tenant-a tenant-b)" 0
eq "tenant B can't see tenant A's ticket" "$(call "$BOB" GET "/api/v1/records/$TYPE/$WAITING")" 404

[ "$bad" = 0 ] && echo "s103: PASS" || { echo "s103: FAIL"; exit 1; }
