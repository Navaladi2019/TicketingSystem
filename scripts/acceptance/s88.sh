#!/bin/sh
# S88 acceptance kit (TICK-1971, ADR-024 D8, D9, ADR-024-E4): the board, retry a failed run, and the run as a diagram.
# See docs/acceptance/S88/README.md. The Bruno folder S88-kit publishes every workflow and walks checks 1 to 4,
# 6 and 7 as requests; the browser part (console/e2e/s88-kit.spec.ts) does all seven on screen; and this
# script does what neither can:
#   2  1,001 runs at one step, 1,000 of them inserted with SQL
#   4  two administrators retry one run at the same moment
#   5  a run whose change is saved, but whose worker is killed before it can say so. The run then fails, and its
#      retry must not make the change again. An administrator who may not see the choice before that step isn't
#      told which step it was
#   6  a program's account with administrator rights
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh) whose
# nava-core embeds this branch's console, and Chromium installed (make console-browsers
# CONSOLE_BROWSERS=chromium):
#   sh scripts/acceptance/s88.sh
# About 8 minutes, six of them in check 5: nothing else on the stack can save a record meanwhile.
# S88_SKIP_CHECK_5=1 leaves check 5 out, and says so; the stack case s88_workflow_retry sets it. Needs Node.js
# and npm. Screenshots: S88_EVIDENCE (default docs/acceptance/S88/evidence). It adds admin2@tenant-a.test and
# admin@tenant-b.test, and leaves them.
# Exit 0 only when every check passes; 2 when a setup step fails. New names each run: it can run twice.
set -eu
cd "$(dirname "$0")/../.."
. docs/acceptance/S88/tools/lib.sh
trap finish EXIT

echo "== setup: run $RUN and the kit's users"
setup

echo "== checks 1 to 4, 6 and 7 through the API (docs/acceptance/guide/bruno/S88-kit)"
# The rest is done also when a request fails, so one run reports everything.
if sh docs/acceptance/guide/tools/api-test.sh S88-kit --env-var "s88k_run=$RUN"; then pass "checks 1 to 4, 6 and 7: every request answered as expected"; else fail "checks 1 to 4, 6 and 7: a request failed, see above"; fi

echo "== check 2: more runs at one step than are counted"
both_sign_in
AUDITOR=$(token auditor@tenant-a.test dev-only-auditor-a) || exit 2
crowd "$(run_of "$(ticket crowd)")"
eq "check 2: 1,001 runs at the step, one at a hidden one" "$(psql_su "SELECT string_agg(n::text, ' ' ORDER BY n DESC) FROM (SELECT count(*) AS n FROM workflow_ref WHERE tenant_id = '$A' AND closed_at IS NULL AND definition_id = '$(def_id "$A" "s88k_crowd_$RUN")' GROUP BY step_id) x")" "1001 1"
eq "check 2: the auditor is told that not all were counted, at the step and at the hidden one (step, hidden)" "$(board "$AUDITOR" crowd 'JSON.stringify([j.steps.find((s) => s.key === "in_line").runs, j.hidden])')" \
	'[{"count":null,"not_all_counted":true},{"count":null,"not_all_counted":true}]'

echo "== checks 1 and 2 on screen"
screen "check 1 on screen: the board, and the tickets of a step, oldest first" @board "$(ticket crowd)"
screen "check 2 on screen: the auditor's board, and Not all counted" @auditor "$(ticket crowd)"

echo "== check 6: a program's account with administrator rights"
both_sign_in
OTHERS=$(run_of "$(ticket "for others")")
WAITING=$(run_of "$(ticket waits)")
# The next group sync would refuse the changed account, so it is changed and used at once.
eq "check 6: mark the account as a program's" "$(psql_su "UPDATE principals SET kind = 'integration' WHERE tenant_id = '$A' AND keycloak_user_id = '$PROGRAM_ID' RETURNING kind")" integration
PROGRAM=$(token "program-$RUN@tenant-a.test" dev-only-program) || exit 2
eq "check 6: it has administrator rights: it opens the failed run, but is offered no retry" "$(page "$PROGRAM" "$OTHERS" '[j.state, j.retry.allowed].join(" ")')" "failed false"
eq "check 6: its retry is refused" "$(call "$PROGRAM" POST "/api/v1/workflow-runs/$OTHERS:retry") $(json "$tmp/body" j.code)" "403 forbidden"
eq "check 6: its stop is refused" "$(call "$PROGRAM" POST "/api/v1/workflow-runs/$WAITING:stop") $(json "$tmp/body" j.code)" "403 forbidden"
eq "check 6: nothing was started, stopped or recorded (retries|open|audit entries)" \
	"$(retries "$OTHERS")|$(psql_su "SELECT closed_at IS NULL FROM workflow_ref WHERE outbox_id = '$WAITING'")|$(audits "$OTHERS" retry)|$(audits "$WAITING" stop)" "0|t|0|0"

echo "== check 4: two administrators at the same moment"
T4=$(ticket "for others")
eq "check 4: fill in the cost center" "$(fill_in "$T4")" 200
eq "check 4: one retry starts, the other is refused" "$(at_once "$OTHERS")" "200 started 409 already_retried"
eq "check 4: one new run, one audit entry" "$(retries "$OTHERS")|$(audits "$OTHERS" retry)" "1|1"
N4=$(retry_of "$OTHERS")
wait_closed "$N4" 90
eq "check 4: it finished" "$(outcome "$N4")" completed

echo "== checks 3 and 4 on screen"
both_sign_in
S3=$(new_ticket "retried on screen" '"flow":"order"')
wait_closed "$(run_of "$S3")" 90
screen "checks 3 and 4 on screen: retry, both runs on the ticket, and a colleague's retry comes too late" @retry "$S3"
eq "check 4 on screen: one new run" "$(retries "$(run_of "$S3")")" 1

echo "== checks 6 and 7 on screen"
screen "check 6 on screen: the run that the loop limit ended has no Retry" @loop "$(ticket chain)" "$(psql_su "SELECT outbox_id FROM workflow_ref WHERE tenant_id = '$A' AND record_id = '$(ticket chain)' AND outcome = 'failed'")"
both_sign_in
F7=$(new_ticket "failed, for the diagram" '"flow":"order"')
wait_closed "$(run_of "$F7")" 90
screen "check 7 on screen: the diagram, done, waiting, failed and stopped; and further progress hidden" @diagram "$F7" \
	"$WAITING,$(run_of "$F7"),$(run_of "$(ticket stopped)"),$(run_of "$(ticket "hidden progress")")"

done_with() { # <the checks that ran>
	[ "$bad" = 0 ] || { echo "s88: FAIL"; exit 1; }
	echo "s88: PASS ($1)"
	exit 0
}

if [ "${S88_SKIP_CHECK_5:-}" = 1 ]; then
	echo "== check 5: SKIPPED (S88_SKIP_CHECK_5=1); make acceptance-s88 runs it"
	done_with "checks 1 to 4, 6 and 7; check 5 skipped"
fi

echo "== check 5: the worker is killed after the change was saved (about six minutes)"
both_sign_in
T5=$(new_ticket "saved, then failed" '"flow":"budget","salary":"high"')
wait_for 90 "SELECT EXISTS (SELECT 1 FROM workflow_ref WHERE record_id = '$T5' AND wait_until IS NOT NULL)" || die "check 5: the run does not wait after 90 s"
R5=$(run_of "$T5")
save_then_fail "$T5" "$R5"
both_sign_in
eq "check 5: the run failed at the step whose change is saved" "$(page "$ADMIN" "$R5" '[j.state, j.failure.step, j.failure.exact, j.retry.allowed].join(" ")')" "failed set_budget true true"
CODE5=$(psql_su "SELECT failure_code FROM workflow_ref WHERE outbox_id = '$R5'")
case $CODE5 in timeout | other) pass "check 5: because it got no answer: $CODE5" ;; *) fail "check 5: the failure code is $CODE5, want timeout or other" ;; esac
eq "check 5: the change is there, made once (version, outcome, changes by workflows)" "$(content "$T5")" "2 budget set 1"
eq "check 5: who may not see the choice isn't told the step (steps, failure, hidden, retry)" \
	"$(page "$SECOND" "$R5" 'JSON.stringify([j.steps.map((s) => s.key), j.failure, j.further_steps_hidden, j.retry])')" '[[],null,true,{"allowed":true,"reason":null}]'
screen "check 5 on screen: the page and the dialog name no step to who may not see the choice; the other administrator retries" @saved "$T5" "$R5"
N5=$(retry_of "$R5")
[ -n "$N5" ] || die "check 5: no run retries $R5"
wait_closed "$N5" 90
both_sign_in
eq "check 5: the retry began at that step and finished" "$(page "$ADMIN" "$N5" '[j.state, ...j.steps.map((s) => s.key + ":" + s.status)].join(" ")')" "finished set_budget:done granted:done"
eq "check 5: it did not make the change again (version, outcome, changes by workflows)" "$(content "$T5")" "2 budget set 1"
eq "check 5: who may not see the choice sees no step of the retry either (state, steps, result, hidden)" \
	"$(page "$SECOND" "$N5" 'JSON.stringify([j.state, j.steps, j.result, j.further_steps_hidden])')" '["finished",[],null,true]'

done_with "checks 1 to 7"
