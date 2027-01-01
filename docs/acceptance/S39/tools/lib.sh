# The S39 kit's helpers (scripts/acceptance/s39.sh), on top of S78's (sign-in, API calls, psql_su, eq). Source it
# from the repository root with the stack up. Names and ids must agree with docs/acceptance/guide/build/kits_s39.py
# and docs/acceptance/S39/seed/main.go.
. docs/acceptance/S78/tools/lib.sh
die() { echo "s39: $*" >&2; exit 2; }
TYPE=s39k_ticket_$RUN
OTHER_NAME=other-$RUN@tenant-a.test # the administrator who can't open the tickets
OTHER_PASSWORD=dev-only-other
ORDER="accepted rejected expired unpriced tampered" # the runs, numbered from 1, as in runs() of the seed

id() { echo "$RUN-0039-4000-8000-0000000000$1"; } # <kind><number>: kind 1 an AI run, 2 its workflow run
AI=/api/v1/ai/runs
ok() { [ "$1" = "$2" ] || die "$3: HTTP $1 $(cat "$tmp/body")"; } # <status> <wanted> <what>
me() { ok "$(call "$1" GET /api/v1/me)" 200 "me"; json "$tmp/body" j.user_id; } # <token>

setup() {
	curl -fsS -o /dev/null "$CORE/health/ready" || die "nava-core is not ready at $CORE: start the stack first"
	sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
	# S53's kit adds admin2 to tenant A and an administrator to tenant B (idempotent); S88's adds one more administrator of tenant A.
	node docs/acceptance/S53/tools/setup.mjs users >/dev/null || die "could not seed admin2@tenant-a.test and admin@tenant-b.test"
	node docs/acceptance/S88/tools/kit.mjs add "$OTHER_NAME" "$OTHER_PASSWORD" >/dev/null || die "could not seed $OTHER_NAME"
	dc run --rm --no-deps nava-groupsync --once >/dev/null 2>&1 || die "the group sync failed"
}
all_sign_in() {
	sign_in
	SECOND=$(token admin2@tenant-a.test dev-only-admin2) || exit 2
	OTHER=$(token "$OTHER_NAME" "$OTHER_PASSWORD") || exit 2
}

# tickets: the type, who reads it, its one action, and a ticket for each run. Only the two administrators named here read it,
# and only the first one reads the salary.
tickets() {
	ADMIN_ID=$(me "$ADMIN")
	second=$(me "$SECOND")
	ok "$(call "$ADMIN" POST /api/v1/entity-types "{\"key\":\"$TYPE\",\"name\":\"S39 ticket $RUN\",\"number_prefix\":\"$(printf %s "$RUN" | cut -c1-5 | tr 0-9a-f A-P)\",\"definition\":{
		\"schema\":{\"\$schema\":\"https://json-schema.org/draft/2020-12/schema\",\"type\":\"object\",\"additionalProperties\":false,\"required\":[\"title\"],\"properties\":{
			\"title\":{\"type\":\"string\",\"minLength\":1},\"state\":{\"type\":\"string\",\"enum\":[\"open\",\"closed\"]},\"flow\":{\"type\":\"string\",\"enum\":[\"none\",\"ai\"]},
			\"plan\":{\"type\":\"string\"},\"salary\":{\"type\":\"string\"}}},
		\"fixed_columns\":{\"state\":\"state\"},\"states\":{\"initial\":\"open\",\"states\":[\"open\",\"closed\"],\"transitions\":[{\"from\":\"open\",\"to\":\"closed\"}]}}}")" 201 "create the type"
	ok "$(call "$ADMIN" PUT "/api/v1/entity-types/$TYPE/access" "{\"rules\":[{\"id\":\"s39-staff\",\"ops\":[\"read\",\"write\"],\"who\":{\"users\":[\"$ADMIN_ID\",\"$second\"]}}],
		\"masks\":[{\"field\":\"salary\",\"read\":{\"users\":[\"$ADMIN_ID\"]},\"write\":{\"users\":[\"$ADMIN_ID\"]}}]}" 'W/"0"')" 200 "say who reads the tickets"
	ok "$(call "$ADMIN" PUT "/api/v1/entity-types/$TYPE/actions" '{"format":"nava.actions/v1","actions":{"set_plan":{"title":"Set the plan",
		"params":{"type":"object","additionalProperties":false,"required":["text"],"properties":{"text":{"type":"string","minLength":1,"maxLength":160}}},
		"edits":[{"set":{"field":"plan","param":"text"}}]}}}' 'W/"0"')" 200 "publish the action"
	TICKETS=
	for what in $ORDER; do
		ok "$(call "$ADMIN" POST "/api/v1/records/$TYPE" "{\"data\":{\"title\":\"S39 $RUN $what\",\"flow\":\"none\",\"salary\":\"S39-SALARY\"}}")" 201 "create the ticket $what"
		TICKETS="$TICKETS${TICKETS:+,}$(json "$tmp/body" j.id)"
	done
}
ticket() { psql_su "SELECT id FROM records WHERE tenant_id = '$A' AND data->>'title' = 'S39 $RUN $1'"; } # <run>

# ai_runs: the AI runs, straight into the database, as nothing can start an AI step before S40.
ai_runs() {
	AT=$(node -p 'new Date(Date.now() - 36e5).toISOString().slice(0, 19) + "Z"')
	type_id=$(psql_su "SELECT id FROM entity_definitions WHERE tenant_id = '$A' AND key = '$TYPE'")
	go run docs/acceptance/S39/seed/main.go -run "$RUN" -tenant "$A" -admin "$ADMIN_ID" -type-id "$type_id" -type "$TYPE" -at "$AT" -tickets "$TICKETS" >"$tmp/seed.sql" || die "the seed program failed"
	psql_su "$(cat "$tmp/seed.sql")" >/dev/null || die "the database refused the AI runs"
}

# tamper <AI run>: changes one number in its second turn, as somebody with access to the database could.
tamper() { psql_su "UPDATE agent_turn SET tokens_in = tokens_in + 1 WHERE run_id = '$1' AND turn_no = 1 RETURNING run_id"; }

# verified <AI run>: chain_verified as the administrator sees it, or the HTTP status
verified() {
	code=$(call "$ADMIN" GET "$AI/$1")
	[ "$code" = 200 ] || { echo "HTTP $code"; return 0; }
	json "$tmp/body" j.chain_verified
}
# answers <AI run> <workflow run>: status and body of the run and of the list, for both administrators who read the ticket
answers() {
	for who in "$ADMIN" "$SECOND"; do
		for path in "$AI/$1" "$AI?workflow_id=$2"; do
			echo "$(call "$who" GET "$path") $(cat "$tmp/body")"
		done
	done
}
# show <who> <token> <path>: the answer, for the transcript
show() {
	code=$(call "$2" GET "$3")
	echo "--- $1: GET $3: $code"
	node -p 'JSON.stringify(JSON.parse(require("fs").readFileSync(process.argv[1], "utf8")), null, 1)' "$tmp/body"
}
