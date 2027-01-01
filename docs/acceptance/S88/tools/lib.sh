# The S88 kit's helpers (scripts/acceptance/s88.sh), on top of S78's (sign-in, API calls, psql_su,
# wait_for, eq). Source it from the repository root with the stack up. Names must agree with
# docs/acceptance/guide/build/kits_s88.py.
. docs/acceptance/S78/tools/lib.sh
die() { echo "s88: $*" >&2; exit 2; }
TYPE=s88k_ticket_$RUN
PROGRAM_ID=

setup() {
	curl -fsS -o /dev/null "$CORE/health/ready" || die "nava-core is not ready at $CORE: start the stack first"
	sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
	# S53's kit adds admin2 to tenant A and an administrator to tenant B (idempotent).
	node docs/acceptance/S53/tools/setup.mjs users >/dev/null || die "could not seed admin2@tenant-a.test and admin@tenant-b.test"
	PROGRAM_ID=$(node docs/acceptance/S88/tools/kit.mjs add "program-$RUN@tenant-a.test" dev-only-program) || die "could not seed the program's account"
	dc run --rm --no-deps nava-groupsync --once >/dev/null 2>&1 || die "the group sync failed"
}
# finish: also after an error, lets go of every lock and leaves the stack running.
finish() {
	st=$?
	let_go row
	let_go keys
	dc start temporal nava-worker >/dev/null 2>&1 || echo "s88: temporal or nava-worker was not started again" >&2
	[ -z "$PROGRAM_ID" ] || node docs/acceptance/S88/tools/kit.mjs remove "$PROGRAM_ID" || true
	rm -rf "$tmp"
	exit "$st"
}
both_sign_in() {
	sign_in
	SECOND=$(token admin2@tenant-a.test dev-only-admin2) || exit 2
}

ticket() { psql_su "SELECT id FROM records WHERE tenant_id = '$A' AND data->>'title' = 'S88 $RUN $1'"; } # <name>
# run_of <record>: its first run; retry_of <run>: the run that retries it
run_of() { psql_su "SELECT outbox_id FROM workflow_ref WHERE tenant_id = '$A' AND record_id = '$1' AND kind = 'nava.interpreter' AND retry_of IS NULL"; }
retry_of() { psql_su "SELECT outbox_id FROM workflow_ref WHERE tenant_id = '$A' AND retry_of = '$1'"; }
retries() { psql_su "SELECT count(*) FROM workflow_ref WHERE tenant_id = '$A' AND retry_of = '$1'"; } # <run>
audits() { psql_su "SELECT count(*) FROM audit_log WHERE tenant_id = '$A' AND subject_type = 'workflow_run' AND subject_id = '$1' AND action = '$2'"; } # <run> <action>
new_ticket() { # <name> <members of data after the title>: prints its id
	[ "$(call "$ADMIN" POST "/api/v1/records/$TYPE" "{\"data\":{\"title\":\"S88 $RUN $1\",$2}}")" = 201 ] || die "create the ticket $1: $(cat "$tmp/body")"
	json "$tmp/body" j.id
}
fill_in() { call "$ADMIN" PATCH "/api/v1/records/$TYPE/$1" '{"data":{"cost_center":"CC-1"}}' 'W/"1"' application/merge-patch+json; } # <record>
wait_closed() { wait_for "$2" "SELECT closed_at IS NOT NULL FROM workflow_ref WHERE outbox_id = '$1'" || fail "the run $1 did not close within $2 s"; } # <run> <seconds>
outcome() { psql_su "SELECT outcome FROM workflow_ref WHERE outbox_id = '$1'"; } # <run>
# page <token> <run> <expression on j>: from the run's answer, or the HTTP status
page() {
	code=$(call "$1" GET "/api/v1/workflow-runs/$2")
	[ "$code" = 200 ] || { echo "HTTP $code"; return 0; }
	json "$tmp/body" "$3"
}
# board <token> <workflow> <expression on j>: from the board's answer, or the HTTP status
board() {
	code=$(call "$1" GET "/api/v1/workflow-definitions/s88k_$2_$RUN/board")
	[ "$code" = 200 ] || { echo "HTTP $code"; return 0; }
	json "$tmp/body" "$3"
}
# crowd <run>: 1,000 more runs like it, on its ticket. Only their rows: Temporal has no such workflows. The check for
# dead runs asks about them once their wait, two days, is over.
crowd() {
	psql_su "INSERT INTO workflow_ref SELECT (jsonb_populate_record(r, jsonb_build_object('outbox_id', left(r.outbox_id::text, 24) || lpad(to_hex(n), 12, '0')))).*
		FROM workflow_ref r, generate_series(1, 1000) n WHERE r.tenant_id = '$A' AND r.outbox_id = '$1'" || die "check 2: could not add the runs"
}
# content <record>: "<version> <what the workflow wrote> <changes made by workflows>"
content() {
	psql_su "SELECT version || ' ' || coalesce(data->>'outcome', 'none') || ' ' || (SELECT count(*) FROM audit_log a WHERE a.tenant_id = r.tenant_id AND a.subject_id = r.id AND a.source = 'workflow')
		FROM records r WHERE tenant_id = '$A' AND id = '$1'"
}

# at_once <run>: both administrators retry it together, each with a key of their own; prints "<status> <code>" of both, sorted
at_once() {
	for who in "$ADMIN" "$SECOND"; do
		[ "$who" = "$ADMIN" ] && f=one || f=two
		curl -sS -o "$tmp/$f" -w '%{http_code}' -X POST -H "Authorization: Bearer $who" -H "Idempotency-Key: s88-$RUN-$(rand 8)" \
			"$CORE/api/v1/workflow-runs/$1:retry" >"$tmp/$f.status" &
	done
	wait
	for f in one two; do echo "$(cat "$tmp/$f.status") $(json "$tmp/$f" "j.code ?? 'started'")"; done | sort | tr '\n' ' ' | sed 's/ $//'
}

# hold <name> <statement that takes a lock>: a database session that keeps the lock until let_go <name>, 15 minutes at most.
hold() {
	printf "SET application_name = 's88-%s';\nBEGIN;\n%s;\nSELECT pg_sleep(900);\n" "$1" "$2" |
		dc exec -T postgres sh -c 'PGPASSWORD=$(cat /run/pg_superuser_password) exec psql -q -At -X -v ON_ERROR_STOP=1 -U pgadmin -d nava' >/dev/null 2>&1 &
}
let_go() { psql_su "SELECT count(pg_terminate_backend(pid)) FROM pg_stat_activity WHERE application_name = 's88-$1'" >/dev/null 2>&1 || true; }
# soon <what> <sql returning t>: like wait_for, but looks all the time: an attempt of a step has 10 seconds.
soon() {
	end=$(($(date +%s) + 40))
	until [ "$(psql_su "$2")" = t ]; do [ "$(date +%s)" -lt "$end" ] || die "check 5: $1, not within 40 s"; done
}
has() { echo "SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE application_name = 's88-$1' AND query LIKE '%pg_sleep%' AND wait_event = 'PgSleep')"; } # <name>: it has its lock

# again <service>: starts a killed container. Not with "dc start": that runs the one-shot services it depends on again,
# and migrate would wait for the lock on the saved changes, and the worker for migrate.
again() { docker start "$(dc ps -aq "$1")" >/dev/null || die "could not start $1"; }

# save_then_fail <record> <run>: the run's change is saved, but the worker is killed before it can say so, and
# every later attempt of the step fails until the engine gives up (ten attempts, about six minutes).
#   1  Hold the ticket. The step has looked for its own earlier change, found none, and waits for the ticket.
#   2  Cut the worker off from Temporal (its gateway), so that it can't report the step as done.
#   3  Queue a lock on the table of saved changes behind the step, and let go of the ticket: the step saves,
#      and the lock is ours the moment it has.
#   4  Kill the worker, then start both again. Each new attempt looks for the earlier change first and waits.
# Holding the ticket alone isn't enough: an attempt that finds the saved change never asks for the ticket.
save_then_fail() {
	hold row "SELECT 1 FROM records WHERE tenant_id = '$A' AND id = '$1' FOR UPDATE"
	soon "the kit holds the ticket" "$(has row)"
	soon "the step waits for the ticket" "SELECT EXISTS (SELECT 1 FROM pg_stat_activity w JOIN pg_stat_activity h ON h.pid = ANY (pg_blocking_pids(w.pid)) WHERE h.application_name = 's88-row')"
	dc kill temporal >/dev/null 2>&1 || die "could not stop the Temporal gateway"
	hold keys "LOCK TABLE record_write_keys IN ACCESS EXCLUSIVE MODE"
	soon "the kit waits behind the step" "SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE application_name = 's88-keys' AND cardinality(pg_blocking_pids(pid)) > 0)"
	let_go row
	soon "the change is saved" "SELECT data->>'outcome' IS NOT NULL FROM records WHERE tenant_id = '$A' AND id = '$1'"
	soon "the kit holds the saved changes" "$(has keys)"
	dc kill nava-worker >/dev/null 2>&1 || die "could not kill nava-worker"
	eq "check 5: the change is saved and the run is still open (version, outcome, changes by workflows, open)" \
		"$(content "$1") $(psql_su "SELECT closed_at IS NULL FROM workflow_ref WHERE outbox_id = '$2'")" "2 budget set 1 t"
	again temporal
	again nava-worker
	# Without this, a worker that never came back looks like a run that takes long.
	wait_for 120 "SELECT EXISTS (SELECT 1 FROM pg_stat_activity w JOIN pg_stat_activity h ON h.pid = ANY (pg_blocking_pids(w.pid)) WHERE h.application_name = 's88-keys' AND w.usename = 'nava_worker')" ||
		die "check 5: no new attempt of the step within 120 s: $(dc ps -a --format '{{.Service}} {{.Status}}' temporal nava-worker | tr '\n' ';')"
	pass "check 5: the worker is back and tries the step again"
	wait_closed "$2" 720
	let_go keys
}

# screen <label> <tag> <ticket> [runs]: one test of console/e2e/s88-kit.spec.ts, with an output folder of its own
# (Playwright empties the folder it is given).
screen() {
	if (cd console && CONSOLE_URL="$CORE" S88_RUN="$RUN" S88_TICKET="$3" S88_RUNS="${4:-}" npx playwright test --project s88-kit --reporter=list --output "test-results/s88-$RUN-${2#@}" --grep "$2"); then pass "$1"; else fail "$1: see the Playwright output above"; fi
}
