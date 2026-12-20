# Shared by the S78 kit (scripts/acceptance/s78.sh) and the stack case
# deploy/compose/test/cases/s78_date_triggers.sh: sign-in, API calls, the contract
# type, workflows, and counts read from the database. Source it from the repository
# root with the stack up. Every name carries RUN, so a second run on one stack meets
# nothing of the first. fail records a failure and goes on; die (a setup step) exits 2.
unset MSYS_NO_PATHCONV # only docker needs it: curl and node take Windows paths on Git Bash
if [ -f .env ]; then set -a; . ./.env; set +a; fi
CORE="http://localhost:${NAVA_CORE_PORT:-18080}"
KC="${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}"
A=00000000-0000-4000-8000-0000000000a1
B=00000000-0000-4000-8000-0000000000b1
tmp=$(mktemp -d)
: >"$tmp/body"
bad=0
pass() { echo "PASS $*"; }
fail() { echo "FAIL $*"; bad=1; }
die() { echo "s78: $*" >&2; exit 2; }
# json <file> <expression on j>: a string as it is, anything else as JSON; ? when it cannot be read.
json() { node -e 'let v;try{const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));v=eval(process.argv[2])}catch{v="?"}process.stdout.write(typeof v==="string"?v:String(JSON.stringify(v)))' "$1" "$2"; }
rand() { od -An -N"$1" -tx1 /dev/urandom | tr -d ' \n'; }
uuid() { node -p 'crypto.randomUUID()'; }
# day <zone> <n>: the date n days from today in zone.
day() { node -p 'const d=new Date(new Intl.DateTimeFormat("en-CA",{timeZone:process.argv[1],year:"numeric",month:"2-digit",day:"2-digit"}).format(new Date())+"T00:00:00Z");d.setUTCDate(d.getUTCDate()+Number(process.argv[2]));d.toISOString().slice(0,10)' "$1" "$2"; }
dc() { MSYS_NO_PATHCONV=1 docker compose "$@"; }
RUN=$(rand 4)
TYPE=s78_contract_$RUN
PREFIX=S$(printf %s "$RUN" | cut -c1-5 | tr 0-9a-f A-P)

# psql_su <sql>: as the superuser; the SQL goes on stdin, so no shell parses it.
psql_su() { printf '%s\n' "$1" | dc exec -T postgres sh -c 'PGPASSWORD=$(cat /run/pg_superuser_password) exec psql -q -At -X -v ON_ERROR_STOP=1 -U pgadmin -d nava'; }
# wait_for <seconds> <sql returning t>
wait_for() {
	end=$(($(date +%s) + $1))
	until [ "$(psql_su "$2")" = t ]; do
		[ "$(date +%s)" -lt "$end" ] || return 1
		sleep 2
	done
}
eq() { if [ "$2" = "$3" ]; then pass "$1: $2"; else fail "$1: got $2, want $3 (last answer: $(head -c 300 "$tmp/body"))"; fi; }

token() { # <username> <password>
	curl -fsS -X POST "$KC/realms/nava/protocol/openid-connect/token" -d grant_type=password -d client_id=nava-test \
		-d scope=openid --data-urlencode "username=$1" --data-urlencode "password=$2" -o "$tmp/tok.json" || die "no token for $1 from $KC"
	json "$tmp/tok.json" j.access_token
}
# Access tokens live 300 s: sign in again before each step.
sign_in() {
	ADMIN=$(token admin@tenant-a.test dev-only-admin-a) || exit 2
	ADMIN_B=$(token admin@tenant-b.test dev-only-admin-b) || exit 2
	ALICE=$(token alice@tenant-a.test dev-only-alice) || exit 2
}
# call <token> <method> <path> [body] [If-Match] [content type]: the answer in $tmp/body and $tmp/headers, prints the status.
call() {
	set -- "$@" "" "" ""
	curl -sS -o "$tmp/body" -D "$tmp/headers" -w '%{http_code}' -X "$2" -H "Authorization: Bearer $1" \
		-H "Content-Type: ${6:-application/json}" -H "Idempotency-Key: s78-$RUN-$(rand 8)" ${5:+-H "If-Match: $5"} ${4:+--data "$4"} "$CORE$3"
}

# setup: both tenants seeded, tenant B's admin known, and nava-worker sweeping every minute.
setup() {
	curl -fsS -o /dev/null "$CORE/health/ready" || die "nava-core is not ready at $CORE: start the stack first"
	# Recreate nava-worker on the image that runs, not on a rebuilt nava/*:dev.
	running=$(docker inspect -f '{{.Config.Image}}' "$(dc ps -q nava-worker)") || die "nava-worker is not a running compose service"
	NAVA_IMAGE_TAG=${running##*:}
	NAVA_DATE_SWEEP_INTERVAL=1m
	export NAVA_IMAGE_TAG NAVA_DATE_SWEEP_INTERVAL
	sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
	# The realm has no tenant B admin: S18's kit adds one (idempotent), and one group sync makes it known.
	node docs/acceptance/S18/tools/kit.mjs admin-b >/dev/null || die "could not seed admin@tenant-b.test"
	dc run --rm --no-deps nava-groupsync --once >/dev/null 2>&1 || die "the group sync failed"
	dc up -d --no-deps --wait --wait-timeout 180 nava-worker >/dev/null 2>&1 || die "could not restart nava-worker with a 1-minute sweep"
	sign_in
}

# definition <end_date's flags>: the contract type.
definition() { printf '{"schema":{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,"required":["title"],"properties":{"title":{"type":"string","minLength":1},"state":{"type":"string","enum":["open","closed"]},"status":{"type":"string","enum":["active","draft"]},"renewal":{"type":"string","enum":["due"]},"end_date":{"type":"string","format":"date"%s}}},"fixed_columns":{"state":"state"},"states":{"initial":"open","states":["open","closed"],"transitions":[{"from":"open","to":"closed"}]}}' "$1"; }
# make_type <token> <tenant>: creates the type, lets that admin read and write it, waits for the end_date index.
make_type() {
	[ "$(call "$1" GET /api/v1/me)" = 200 ] || die "me: $(cat "$tmp/body")"
	[ "$(json "$tmp/body" j.tenant_id)" = "$2" ] || die "the admin is not in tenant $2: $(cat "$tmp/body")"
	me=$(json "$tmp/body" j.user_id)
	[ "$(call "$1" POST /api/v1/entity-types "{\"key\":\"$TYPE\",\"name\":\"S78 contract $RUN\",\"number_prefix\":\"$PREFIX\",\"definition\":$(definition ',"x-nava-filterable":true')}")" = 201 ] || die "create the type: $(cat "$tmp/body")"
	[ "$(call "$1" PUT "/api/v1/entity-types/$TYPE/access" "{\"rules\":[{\"id\":\"s78-admin\",\"ops\":[\"read\",\"write\"],\"who\":{\"users\":[\"$me\"]}}],\"masks\":[]}" 'W/"0"')" = 200 ] || die "publish the type's access: $(cat "$tmp/body")"
	wait_for 120 "SELECT f.state = 'ready' FROM record_index_fields f JOIN entity_definitions d ON d.tenant_id = f.tenant_id AND d.id = f.entity_definition_id
		WHERE f.tenant_id = '$2' AND d.key = '$TYPE' AND f.field_key = 'end_date'" || die "the end_date index did not become ready"
}

# contract <token> <status> <end date>: prints the new record's id.
contract() {
	[ "$(call "$1" POST "/api/v1/records/$TYPE" "{\"data\":{\"title\":\"S78 $RUN\",\"status\":\"$2\",\"end_date\":\"$3\"}}")" = 201 ] || die "create a contract: $(cat "$tmp/body")"
	json "$tmp/body" j.id
}
# edit <token> <record> <merge patch of data>: prints the status. A workflow may write between the read and the PATCH, so a stale version is read again.
edit() {
	for _ in 1 2 3 4 5; do
		call "$1" GET "/api/v1/records/$TYPE/$2" >/dev/null
		code=$(call "$1" PATCH "/api/v1/records/$TYPE/$2" "{\"data\":$3}" "W/\"$(json "$tmp/body" j.version)\"" application/merge-patch+json)
		case $code in 409 | 412) sleep 1 ;; *) break ;; esac
	done
	echo "$code"
}
field() { # <token> <record> <property>
	call "$1" GET "/api/v1/records/$TYPE/$2" >/dev/null
	json "$tmp/body" "j.data.$3 ?? 'none'"
}

ACTIVE='"when":{"field":{"path":"/status","op":"eq","value":"active"}}'
SET_DUE='"start":"renew","steps":[{"key":"renew","type":"update_record","set":{"renewal":"due"},"next":"done"},{"key":"done","type":"end"}]'
# due_workflow <offset>: that many days from end_date, when status is active, set renewal to due.
due_workflow() { printf '{"format":"nava.workflow/v1","trigger":{"on":"date.due","entity":"%s","field":"end_date","offset":"%s",%s},%s}' "$TYPE" "$1" "$ACTIVE" "$SET_DUE"; }
# edited_workflow: on every edit that leaves status active. It writes nothing, so it cannot start itself.
edited_workflow() { printf '{"format":"nava.workflow/v1","trigger":{"on":"record.updated","entity":"%s",%s},"start":"done","steps":[{"key":"done","type":"end"}]}' "$TYPE" "$ACTIVE"; }
publish() { call "$1" POST "/api/v1/workflow-definitions/$2/versions${4:+?$4}" "$3"; } # <token> <key> <body> [query]
def_id() { psql_su "SELECT id FROM workflow_definitions WHERE tenant_id = '$1' AND key = '$2'"; } # <tenant> <key>

# starts <tenant> <definition> <record>: the workflow's start rows for the record.
starts_sql() { echo "SELECT count(*) FROM outbox o JOIN workflow_definition_versions v ON v.tenant_id = o.tenant_id AND v.id = (o.payload->>'definition_version_id')::uuid
	WHERE o.tenant_id = '$1' AND o.kind = 'nava.interpreter' AND v.definition_id = '$2' AND o.payload->>'record_id' = '$3'"; }
starts() { psql_su "$(starts_sql "$@")"; }
# tally <tenant> <definition> <record>: "fired rows|start rows|finished runs|writes by any workflow to the record".
tally_sql() { echo "(SELECT count(*) FROM date_trigger_fired WHERE tenant_id = '$1' AND definition_id = '$2' AND record_id = '$3')
	|| '|' || ($(starts_sql "$@"))
	|| '|' || (SELECT count(*) FROM workflow_ref f JOIN outbox o ON o.tenant_id = f.tenant_id AND o.id = f.outbox_id
		JOIN workflow_definition_versions v ON v.tenant_id = o.tenant_id AND v.id = (o.payload->>'definition_version_id')::uuid
		WHERE f.tenant_id = '$1' AND f.record_id = '$3' AND v.definition_id = '$2' AND f.closed_at IS NOT NULL)
	|| '|' || (SELECT count(*) FROM audit_log WHERE tenant_id = '$1' AND subject_id = '$3' AND source = 'workflow')"; }
tally() { psql_su "SELECT $(tally_sql "$@")"; }
# reaches <seconds> <tenant> <definition> <record> <tally>: waits for that tally; eq then reports it either way.
reaches() { wait_for "$1" "SELECT $(tally_sql "$2" "$3" "$4") = '$5'" || true; }
completed() { psql_su "SELECT last_completed_at FROM date_sweep_state WHERE tenant_id = '$1' AND definition_id = '$2'"; }
# sweeps <n> <tenant> <definition>: waits until n more sweeps of the workflow have finished (last_completed_at moved n times).
sweeps() {
	n=$1
	while [ "$n" -gt 0 ]; do
		was=$(completed "$2" "$3")
		[ -n "$was" ] || die "no sweep state for definition $3"
		wait_for 180 "SELECT last_completed_at > '$was' FROM date_sweep_state WHERE tenant_id = '$2' AND definition_id = '$3'" || { fail "no sweep of definition $3 finished within 180 s"; return 0; }
		n=$((n - 1))
	done
}
# first_sweep <tenant> <definition>: waits until one sweep has finished since the workflow's newest version was published.
first_sweep() {
	wait_for 180 "SELECT s.last_completed_at > max(v.published_at) FROM date_sweep_state s JOIN workflow_definition_versions v ON v.tenant_id = s.tenant_id AND v.definition_id = s.definition_id
		WHERE s.tenant_id = '$1' AND s.definition_id = '$2' GROUP BY s.last_completed_at" || fail "no sweep of definition $2 finished within 180 s of its publish"
}
# no_rows_b <record>: tenant B's record was touched by nothing: "fired rows|start rows|writes by a workflow".
no_rows_b() { psql_su "SELECT (SELECT count(*) FROM date_trigger_fired WHERE record_id = '$1') || '|' || (SELECT count(*) FROM outbox WHERE kind = 'nava.interpreter' AND payload->>'record_id' = '$1')
	|| '|' || (SELECT count(*) FROM audit_log WHERE subject_id = '$1' AND source = 'workflow')"; }
