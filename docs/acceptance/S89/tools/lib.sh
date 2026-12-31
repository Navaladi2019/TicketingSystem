# The S89 kit's helpers (scripts/acceptance/s89.sh), on top of S78's (sign-in, API calls, psql_su,
# wait_for, eq). Source it from the repository root with the stack up. Names must agree with
# docs/acceptance/guide/build/kits_s89.py.
. docs/acceptance/S78/tools/lib.sh
die() { echo "s89: $*" >&2; exit 2; }
TYPE=s89k_ticket_$RUN

# setup: the users the realm lacks, and nava-worker checking for dead runs every minute.
setup() {
	curl -fsS -o /dev/null "$CORE/health/ready" || die "nava-core is not ready at $CORE: start the stack first"
	running=$(docker inspect -f '{{.Config.Image}}' "$(dc ps -q nava-worker)") || die "nava-worker is not a running compose service"
	NAVA_IMAGE_TAG=${running##*:}
	NAVA_RUN_CHECK_INTERVAL=1m
	export NAVA_IMAGE_TAG NAVA_RUN_CHECK_INTERVAL
	sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
	# S53's kit adds admin2 and hr to tenant A and an administrator to tenant B (idempotent), and one
	# group sync makes them known.
	node docs/acceptance/S53/tools/setup.mjs users >/dev/null || die "could not seed admin2@tenant-a.test, hr@tenant-a.test and admin@tenant-b.test"
	dc run --rm --no-deps nava-groupsync --once >/dev/null 2>&1 || die "the group sync failed"
	dc up -d --no-deps --wait --wait-timeout 180 nava-worker >/dev/null 2>&1 || die "could not restart nava-worker with a 1-minute run check"
	# The Temporal UI ends a run by hand; it publishes no port, so the kit asks from inside it.
	dc --profile operator up -d --no-deps --wait --wait-timeout 180 temporal-ui >/dev/null 2>&1 || die "could not start temporal-ui"
}

# start_check: brings tenant A's next run check forward, as S77's kit starts its sweep. Checks book each
# other one interval ahead, so the one booked before the worker got its 1-minute interval may be an hour away.
start_check() {
	wait_for 90 "SELECT EXISTS (SELECT 1 FROM outbox WHERE tenant_id = '$A' AND kind = 'run.check' AND dispatched_at IS NULL AND dead_at IS NULL)" ||
		die "tenant A has no run check booked: see docs/operator/run-check.md, The chain"
	psql_su "UPDATE outbox SET available_at = now() WHERE tenant_id = '$A' AND kind = 'run.check' AND dispatched_at IS NULL AND dead_at IS NULL AND available_at > now() + interval '1 minute'"
}

ticket() { psql_su "SELECT id FROM records WHERE tenant_id = '$A' AND data->>'title' = 'S89 $RUN $1'"; } # <name>
run_of() { psql_su "SELECT outbox_id FROM workflow_ref WHERE tenant_id = '$A' AND record_id = '$1' AND kind = 'nava.interpreter'"; } # <record>
stops() { psql_su "SELECT count(*) FROM audit_log WHERE tenant_id = '$A' AND subject_type = 'workflow_run' AND subject_id = '$1' AND action = 'stop'"; } # <run>
new_ticket() { # <name> <flow>: prints its id
	[ "$(call "$ADMIN" POST "/api/v1/records/$TYPE" "{\"data\":{\"title\":\"S89 $RUN $1\",\"flow\":\"$2\"}}")" = 201 ] || die "create the ticket $1: $(cat "$tmp/body")"
	json "$tmp/body" j.id
}
wait_waiting() { wait_for 90 "SELECT EXISTS (SELECT 1 FROM workflow_ref WHERE outbox_id = '$1' AND wait_until IS NOT NULL)" || die "the run $1 does not wait after 90 s"; } # <run>
# page <run>: "<state> <step>:<status>... <can_stop>" as the administrator sees the run, or the HTTP status
page() {
	code=$(call "$ADMIN" GET "/api/v1/workflow-runs/$1")
	[ "$code" = 200 ] || { echo "HTTP $code"; return 0; }
	json "$tmp/body" '[j.state, ...j.steps.map((s) => s.key + ":" + s.status), j.can_stop].join(" ")'
}
# listed <record>: the states of the ticket's runs, as the administrator sees them, or the HTTP status
listed() {
	code=$(call "$ADMIN" GET "/api/v1/records/$TYPE/$1/runs")
	[ "$code" = 200 ] || { echo "HTTP $code"; return 0; }
	json "$tmp/body" 'j.items.map((i) => i.state).join(" ")'
}
# content <record>: "<version> <what the workflow wrote>"
content() { psql_su "SELECT version || ' ' || coalesce(data->>'outcome', 'none') FROM records WHERE tenant_id = '$A' AND id = '$1'"; }

# end_in_temporal <run>: what the button Terminate on the run's page in the Temporal UI does. The UI
# wants its form token (_csrf) back in a header.
end_in_temporal() {
	dc exec -T temporal-ui sh -c '
		ui=http://127.0.0.1:8080
		csrf=$(wget -S -q -O /dev/null "$ui/api/v1/settings" 2>&1 | sed -n "s/.*_csrf=\([^;]*\).*/\1/p")
		wget -q -O /dev/null --header "Content-Type: application/json" --header "Cookie: _csrf=$csrf" --header "X-CSRF-Token: $csrf" \
			--post-data "{\"reason\":\"S89 kit, check 6\"}" "$ui/api/v1/namespaces/nava/workflows/t%3A$1%3Anava.interpreter%3A$2/terminate"
	' sh "$A" "$1" || die "Temporal did not end the run $1"
}

# change <record>: saves the ticket as the administrator, which is what the workflow "waits" waits for; prints the status
change() { call "$ADMIN" PATCH "/api/v1/records/$TYPE/$1" '{"data":{"state":"pending"}}' 'W/"1"' application/merge-patch+json; }

# screen <label> <tag> <ticket>: one test of console/e2e/s89-kit.spec.ts. Its own output folder: Playwright empties the
# folder it is given, and the trace of a failed test must outlive the next one.
screen() {
	if (cd console && CONSOLE_URL="$CORE" S89_RUN="$RUN" S89_TICKET="$3" npx playwright test --project s89-kit --reporter=list --output "test-results/s89-$RUN-${2#@}" --grep "$2"); then pass "$1"; else fail "$1: see the Playwright output above"; fi
}
