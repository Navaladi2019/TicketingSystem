# The S80 kit's helpers (scripts/acceptance/s80.sh), on top of S78's (sign-in, API calls, json,
# psql_su, wait_for, eq). Source it from the repository root with the stack up. Every name carries
# RUN, so a second run on one stack meets nothing of the first.
. docs/acceptance/S78/tools/lib.sh
die() { echo "s80: $*" >&2; exit 2; }
CASE=s80_case_$RUN
CONTRACT=s80_contract_$RUN
LETTERS=$(printf %s "$RUN" | cut -c1-5 | tr 0-9a-f A-P)
NOBODY=00000000-0000-7000-8000-000000000000

# call <token> <method> <path> [body] [If-Match] [content type] [Idempotency-Key]: the answer in
# $tmp/body and $tmp/headers, prints the status.
call() {
	set -- "$@" "" "" "" ""
	curl -sS -o "$tmp/body" -D "$tmp/headers" -w '%{http_code}' -X "$2" -H "Authorization: Bearer $1" \
		-H "Content-Type: ${6:-application/json}" -H "Idempotency-Key: ${7:-s80-$RUN-$(rand 8)}" ${5:+-H "If-Match: $5"} ${4:+--data "$4"} "$CORE$3"
}
etag() { sed -n 's/^[Ee][Tt][Aa][Gg]: *//p' "$tmp/headers" | tr -d '\r'; }
problem() { json "$tmp/body" '[j.code, ...(j.errors || []).map((e) => e.pointer + " " + e.rule)].join(" | ")'; }
# me <token> <expression on j>
me() { call "$1" GET /api/v1/me >/dev/null; json "$tmp/body" "$2"; }

# second_team: puts Alice in a second team, the Keycloak group /t/<A>/s80-team, which the group sync
# after it makes known. The realm gives her one team, /service-desk; /ou/eng/platform is an org unit.
# Made as seed.sh makes /admins. Idempotent.
second_team() {
	curl -fsS -X POST "$KC/realms/master/protocol/openid-connect/token" -d grant_type=password -d client_id=admin-cli \
		--data-urlencode "username=${KEYCLOAK_ADMIN:-admin}" --data-urlencode "password=${KEYCLOAK_ADMIN_PASSWORD:-dev-only-admin}" \
		-o "$tmp/kc.json" || die "no Keycloak admin token from $KC"
	kc_token=$(json "$tmp/kc.json" j.access_token)
	parent=$(kc_get "group-by-path/t/$A" j.id) || exit 2
	code=$(curl -sS -o "$tmp/kc.json" -w '%{http_code}' -X POST -H "Authorization: Bearer $kc_token" -H 'Content-Type: application/json' \
		-d '{"name":"s80-team"}' "$KC/admin/realms/nava/groups/$parent/children")
	case $code in 201 | 409) ;; *) die "create /t/$A/s80-team: HTTP $code" ;; esac
	team=$(kc_get "group-by-path/t/$A/s80-team" j.id) || exit 2
	user=$(kc_get "users?username=alice%40tenant-a.test&exact=true" 'j[0].id') || exit 2
	curl -fsS -o "$tmp/kc.json" -X PUT -H "Authorization: Bearer $kc_token" "$KC/admin/realms/nava/users/$user/groups/$team" || die "could not put alice in /t/$A/s80-team"
}
kc_get() { # <path> <expression on j>
	curl -fsS -H "Authorization: Bearer $kc_token" "$KC/admin/realms/nava/$1" -o "$tmp/kc.json" || die "Keycloak: GET $1 failed"
	json "$tmp/kc.json" "$2"
}

setup() {
	curl -fsS -o /dev/null "$CORE/health/ready" || die "nava-core is not ready at $CORE: start the stack first"
	sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
	# The realm has no tenant B admin: S18's kit adds one (idempotent), and one group sync makes it known.
	node docs/acceptance/S18/tools/kit.mjs admin-b >/dev/null || die "could not seed admin@tenant-b.test"
	second_team
	dc run --rm --no-deps nava-groupsync --once >/dev/null 2>&1 || die "the group sync failed"
	again
	[ "$(me "$ADMIN" j.tenant_id)" = "$A" ] || die "tenant A's admin: $(cat "$tmp/body")"
	ADMIN_ID=$(json "$tmp/body" j.user_id)
	[ "$(me "$ADMIN_B" j.tenant_id)" = "$B" ] || die "tenant B's admin: $(cat "$tmp/body")"
	ADMIN_B_ID=$(json "$tmp/body" j.user_id)
	ALICE_ID=$(me "$ALICE" j.user_id)
	DESK=$(json "$tmp/body" "(j.group_paths.find((g) => g.path.endsWith('/service-desk')) || {}).id || ''")
	[ -n "$DESK" ] || die "alice is not in /service-desk: $(cat "$tmp/body")"
	TEAM=$(json "$tmp/body" "(j.group_paths.find((g) => g.path === '/s80-team') || {}).id || ''")
	[ -n "$TEAM" ] || die "alice is not in /s80-team: $(cat "$tmp/body")"
	REQUESTER_ID=$(me "$REQUESTER" j.user_id)
	DESK_B=$(psql_su "SELECT id FROM groups WHERE tenant_id = '$B' AND path = '/t/$B/service-desk' AND deleted_at IS NULL")
	[ -n "$REQUESTER_ID" ] && [ -n "$DESK_B" ] || die "no requester, or no service-desk group in tenant B"
}
# Access tokens live 300 s: again before each step.
again() {
	sign_in
	REQUESTER=$(token requester-emea@tenant-a.test dev-only-requester-emea) || exit 2
	OUTSIDER=$(token requester-none@tenant-a.test dev-only-requester-none) || exit 2
}

# reconcile <tenant ids...>: the operator's command; its last line's counts as published|unchanged|skipped|failed.
reconcile() {
	dc exec -T nava-onboard nava-onboard reconcile-default-actions "$@" >"$tmp/reconcile" 2>&1 || true
	grep 'default actions reconcile done' "$tmp/reconcile" | tail -n 1 >"$tmp/counts"
	json "$tmp/counts" '[j.published, j.unchanged, j.skipped, j.failed].join("|")'
}
# documents <tenant>: how many versions its action documents have, and a hash of them all.
documents() { psql_su "SELECT count(*) || ' ' || md5(coalesce(string_agg(entity_definition_id::text || version || doc::text, ',' ORDER BY entity_definition_id, version), '')) FROM entity_action_versions WHERE tenant_id = '$1'"; }

record() { # <token> <type> <data>: creates it, prints its id
	[ "$(call "$1" POST "/api/v1/records/$2" "{\"data\":$3}")" = 201 ] || die "create a $2: $(cat "$tmp/body")"
	json "$tmp/body" j.id
}
# data <token> <type> <record> <expression on the record j>
data() { call "$1" GET "/api/v1/records/$2/$3" >/dev/null; json "$tmp/body" "$4"; }
# run_action <token> <type> <record> <action> <inputs> <version> [Idempotency-Key]: prints the status
run_action() { call "$1" POST "/api/v1/records/$2/$3/actions/$4" "{\"inputs\":$5}" "W/\"$6\"" "" "${7:-}"; }
# read_actions <token> <type>: the document in $tmp/doc, its ETag in $TAG
read_actions() {
	[ "$(call "$1" GET "/api/v1/entity-types/$2/actions")" = 200 ] || die "read the actions of $2: $(cat "$tmp/body")"
	json "$tmp/body" j.document >"$tmp/doc"
	TAG=$(etag)
}
# with_action <key> <action>: $tmp/doc and one more action
with_action() { node -e 'const d=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));d.actions[process.argv[2]]=JSON.parse(process.argv[3]);process.stdout.write(JSON.stringify(d))' "$tmp/doc" "$1" "$2"; }
# put_actions <token> <type> <document> <If-Match> [query]: prints the status
put_actions() { call "$1" PUT "/api/v1/entity-types/$2/actions${5:+?$5}" "$3" "$4"; }

NO_INPUTS='"params":{"type":"object","additionalProperties":false,"properties":{}}'
TEXT='"params":{"type":"object","additionalProperties":false,"required":["text"],"properties":{"text":{"type":"string","minLength":1,"maxLength":200}}}'

# make_type <key> <name> <prefix> <definition> <access body>: as tenant A's admin
make_type() {
	[ "$(call "$ADMIN" POST /api/v1/entity-types "{\"key\":\"$1\",\"name\":\"$2\",\"number_prefix\":\"$3\",\"definition\":$4}")" = 201 ] || die "create the type $1: $(cat "$tmp/body")"
	[ "$(call "$ADMIN" PUT "/api/v1/entity-types/$1/access" "$5" 'W/"0"')" = 200 ] || die "publish the access of $1: $(cat "$tmp/body")"
}
publish_workflow() { # <key> <trigger> <start and steps>
	[ "$(call "$ADMIN" POST "/api/v1/workflow-definitions/$1/versions" "{\"format\":\"nava.workflow/v1\",\"trigger\":$2,$3}")" = 201 ] || die "publish the workflow $1: $(cat "$tmp/body")"
}

# example <what> <token> <method> <path> [body] [If-Match]: makes the request and prints it with its answer.
example() {
	what=$1
	shift
	status=$(call "$@")
	echo "--- $what"
	echo "$2 $3"
	[ -z "${5:-}" ] || echo "If-Match: $5"
	[ -z "${4:-}" ] || printf '%s\n' "$4" | node -p 'JSON.stringify(JSON.parse(require("fs").readFileSync(0,"utf8")),null,2)'
	echo
	echo "$status$(etag | sed 's/^\(.\)/  ETag: \1/')"
	json "$tmp/body" 'JSON.stringify(j,null,2)'
	echo
	echo
}
