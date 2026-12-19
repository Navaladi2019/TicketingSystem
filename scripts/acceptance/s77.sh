#!/bin/sh
# S77 acceptance kit (TICK-1578, ADR-019 D10, D11): date triggers engine, on a fresh stack.
# See docs/acceptance/S77/README.md. Walks the story's five steps:
#   1  publish a date.due workflow, then one with when: both 422 workflow_definition_invalid, rule not_available
#   2  a date workflow loaded by SQL: an active contract due in 30 days starts it once, three more sweeps start
#      nothing, a draft contract due the same day starts nothing
#   3  saving the active contract with an end date already due starts it once more, at once; tenant B's contract
#      due the same day starts nothing
#   4  the chain is stopped (its start row dead, next_at 11 minutes back): DateSweepChainDead fires within 2
#      minutes; the admin's restart is 200 and the sweep runs again; a second restart is 409
#   5  the S11b kit still passes: docs/acceptance/S77/tools/run-kit.sh (make acceptance-s77) runs it after this script
# Publishing a date workflow is refused until S78, so the kit loads the definition, its state, the head and the
# first outbox row with SQL, as superuser. It runs the worker with NAVA_DATE_SWEEP_INTERVAL=1m.
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh):
#   sh scripts/acceptance/s77.sh | tee docs/acceptance/S77/fresh-stack-run.txt
# Exit 0 only when every check passes; 2 when a setup step fails. It runs once per fresh stack.
set -eu
cd "$(dirname "$0")/../.."
if [ -f .env ]; then set -a; . ./.env; set +a; fi
CORE="http://localhost:${NAVA_CORE_PORT:-18080}"
KC="${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}"
PROM="http://localhost:${PROMETHEUS_PORT:-9091}"
A=00000000-0000-4000-8000-0000000000a1
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
bad=0
pass() { echo "PASS $*"; }
fail() { echo "FAIL $*"; bad=1; }
die() { echo "s77: $*" >&2; exit 2; }
json() { node -e 'let v;try{const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));v=eval(process.argv[2])}catch{v="?"}process.stdout.write(typeof v==="string"?v:String(JSON.stringify(v)))' "$1" "$2"; }
key() { od -An -N8 -tx1 /dev/urandom | tr -d ' \n'; }
RUN=$(key)
# The SQL goes on stdin, so no shell parses it: the workflow body's double quotes and $b$ quoting stay intact.
# -q drops the command tags (INSERT 0 1), so a SELECT prints only its rows.
psql_su() { printf '%s\n' "$1" | MSYS_NO_PATHCONV=1 docker compose exec -T postgres sh -c 'PGPASSWORD=$(cat /run/pg_superuser_password) exec psql -q -At -X -v ON_ERROR_STOP=1 -U pgadmin -d nava'; }
token() { # <username> <password>
	curl -fsS -X POST "$KC/realms/nava/protocol/openid-connect/token" -d grant_type=password -d client_id=nava-test \
		-d scope=openid --data-urlencode "username=$1" --data-urlencode "password=$2" -o "$tmp/tok.json" || die "no token for $1 from $KC"
	json "$tmp/tok.json" j.access_token
}
call() { # <token> <method> <path> [json body] [Idempotency-Key]: writes $tmp/body, prints the status
	set -- "$@" "" ""
	curl -sS -o "$tmp/body" -w '%{http_code}' -X "$2" -H "Authorization: Bearer $1" -H "Content-Type: application/json" \
		-H "Idempotency-Key: ${5:-s77-$RUN-$(key)}" ${4:+--data "$4"} "$CORE$3"
}
eq() { if [ "$2" = "$3" ]; then pass "$1: $2"; else fail "$1: got $2, want $3 ($(head -c 300 "$tmp/body"))"; fi; }
# wait_for <seconds> <sql returning t>: polls the database.
wait_for() {
	n=$1
	while [ "$n" -gt 0 ]; do
		[ "$(psql_su "$2")" = t ] && return 0
		sleep 5; n=$((n - 5))
	done
	return 1
}
# alert_firing <name>: is the alert firing in Prometheus?
alert_firing() {
	curl -fsS "$PROM/api/v1/alerts" 2>/dev/null | node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>{try{process.exit(JSON.parse(s).data.alerts.some(a=>a.labels.alertname===process.argv[1]&&a.state==="firing")?0:1)}catch{process.exit(1)}})' "$1"
}

echo "== setup: seeded tenants, a 1-minute sweep, Prometheus"
curl -fsS -o /dev/null "$CORE/health/ready" || die "nava-core is not ready at $CORE: start a fresh stack first"
sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
NAVA_DATE_SWEEP_INTERVAL=1m docker compose up -d --no-deps nava-worker >/dev/null || die "could not restart nava-worker with a 1-minute sweep"
docker compose --profile operator up -d prometheus >/dev/null || die "could not start Prometheus"
ADMIN=$(token admin@tenant-a.test dev-only-admin-a)
BOB=$(token bob@tenant-b.test dev-only-bob)
[ "$(call "$ADMIN" GET /api/v1/me)" = 200 ] || die "admin's me: $(cat "$tmp/body")"
ADMINS=$(json "$tmp/body" "(j.group_paths.find((g) => g.path.endsWith('/admins')) || {}).id || ''")
ADMIN_ID=$(json "$tmp/body" j.user_id)
[ -n "$ADMINS" ] || die "the admin is not in /admins"
B=$(psql_su "SELECT id FROM tenants WHERE id <> '$A' ORDER BY created_at LIMIT 1")
[ -n "$B" ] || die "no second tenant"

SCHEMA='{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,"required":["title"],"properties":{"title":{"type":"string","minLength":1},"state":{"type":"string","enum":["open","closed"]},"status":{"type":"string","enum":["active","draft"]},"end_date":{"type":"string","format":"date","x-nava-filterable":true}}}'
TAIL='"fixed_columns":{"state":"state"},"states":{"initial":"open","states":["open","closed"],"transitions":[{"from":"open","to":"closed"}]}'
ACL="{\"rules\":{\"format\":2,\"conditions\":[],\"policies\":[{\"name\":\"kit_admins\",\"ops\":[\"read\",\"write\",\"internal\"],\"when\":{\"member_of\":{\"groups\":[\"$ADMINS\"]}}}]},\"masks\":[]}"
make_type() { # <token>
	[ "$(call "$1" POST /api/v1/entity-types "{\"key\":\"s77_contract\",\"name\":\"S77 contract\",\"number_prefix\":\"SCON\",\"definition\":{\"schema\":$SCHEMA,$TAIL}}")" = 201 ] || die "create type: $(cat "$tmp/body")"
}
make_type "$ADMIN"
# acl_version <token>: the newest published ACL version; a new type has none (404), and its first publish uses W/"0".
acl_version() {
	case $(call "$1" GET /api/v1/entity-types/s77_contract/access) in
	200) json "$tmp/body" j.version ;;
	404) echo 0 ;;
	*) die "type access: $(cat "$tmp/body")" ;;
	esac
}
V=$(acl_version "$ADMIN")
curl -fsS -o "$tmp/body" -X PUT -H "Authorization: Bearer $ADMIN" -H "Content-Type: application/json" -H "Idempotency-Key: s77-$RUN-acl" -H "If-Match: W/\"$V\"" \
	--data "$ACL" "$CORE/api/v1/entity-types/s77_contract/access" || die "publish the type's access: $(cat "$tmp/body")"
# The end_date index backfills in the background; wait until it is ready.
wait_for 120 "SELECT state = 'ready' FROM record_index_fields WHERE tenant_id = '$A' AND field_key = 'end_date'" || die "the end_date index did not become ready"
# Tenant B gets the same type key, so step 3 has a tenant B contract with the same entity key and end date as
# tenant A's due one. Tenant B has no date workflow: any start or fired row for it is a cross-tenant leak of A's.
# admin@tenant-b.test is not in the realm import: the S18 kit's seeder adds it to organization tenant-b and to
# /t/<B>/admins (idempotent), and one group sync makes it resolve.
node docs/acceptance/S18/tools/kit.mjs admin-b >/dev/null || die "could not seed admin@tenant-b.test"
MSYS_NO_PATHCONV=1 docker compose run --rm --no-deps nava-groupsync --once >/dev/null 2>&1 || die "group sync after seeding admin@tenant-b.test failed"
ADMIN_B=$(token admin@tenant-b.test dev-only-admin-b)
# Access tokens live 300 s and the steps below take longer: sign in again before each step that calls the API.
resign() { ADMIN=$(token admin@tenant-a.test dev-only-admin-a); ADMIN_B=$(token admin@tenant-b.test dev-only-admin-b); BOB=$(token bob@tenant-b.test dev-only-bob); }
[ "$(call "$ADMIN_B" GET /api/v1/me)" = 200 ] || die "tenant B admin's me: $(cat "$tmp/body")"
ADMIN_B_ID=$(json "$tmp/body" j.user_id)
[ "$(json "$tmp/body" j.tenant_id)" = "$B" ] || die "admin@tenant-b.test is not in tenant $B: $(cat "$tmp/body")"
make_type "$ADMIN_B"
VB=$(acl_version "$ADMIN_B")
ACL_B="{\"rules\":{\"format\":2,\"conditions\":[],\"policies\":[{\"name\":\"kit_admin_b\",\"ops\":[\"read\",\"write\",\"internal\"],\"when\":{\"member_of\":{\"users\":[\"$ADMIN_B_ID\"]}}}]},\"masks\":[]}"
curl -fsS -o "$tmp/body" -X PUT -H "Authorization: Bearer $ADMIN_B" -H "Content-Type: application/json" -H "Idempotency-Key: s77-$RUN-acl-b" -H "If-Match: W/\"$VB\"" \
	--data "$ACL_B" "$CORE/api/v1/entity-types/s77_contract/access" || die "publish tenant B's type access: $(cat "$tmp/body")"

echo "== step 1: a date.due workflow and a when are refused"
DATEWF='{"format":"nava.workflow/v1","trigger":{"on":"date.due","entity":"s77_contract","field":"end_date","offset":"-P30D"},"start":"done","steps":[{"key":"done","type":"end"}]}'
WHENWF='{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"s77_contract","when":{"field":{"path":"/status","op":"eq","value":"active"}}},"start":"done","steps":[{"key":"done","type":"end"}]}'
for body in "$DATEWF" "$WHENWF"; do
	code=$(call "$ADMIN" POST "/api/v1/workflow-definitions/s77_probe_$(key | cut -c1-6)/versions" "$body")
	if [ "$code" = 422 ] && grep -q workflow_definition_invalid "$tmp/body" && grep -q not_available "$tmp/body"; then pass "step 1: 422 workflow_definition_invalid, not_available"; else fail "step 1: $code $(head -c 300 "$tmp/body")"; fi
done
[ "$(psql_su "SELECT count(*) FROM workflow_definitions WHERE tenant_id = '$A' AND key LIKE 's77_probe_%'")" = 0 ] && pass "step 1: nothing stored" || fail "step 1: a refused workflow was stored"

echo "== step 2: load a date workflow by SQL; an active contract due in 30 days starts it once"
resign
ENT=$(psql_su "SELECT id FROM entity_definitions WHERE tenant_id = '$A' AND key = 's77_contract'")
DEF=$(psql_su "SELECT gen_random_uuid()")
VER=$(psql_su "SELECT gen_random_uuid()")
OB=$(psql_su "SELECT uuid_generate_v7()" 2>/dev/null || psql_su "SELECT gen_random_uuid()")
BODY='{"format": "v1", "trigger": {"on": "date.due", "entity": "s77_contract", "field": "end_date", "offset": "-P30D", "when": {"field": {"path": "/status", "op": "eq", "value": "active"}}}}'
psql_su "
WITH w AS (INSERT INTO workflow_definitions (tenant_id, id, key, entity_definition_id, current_version, created_by)
  VALUES ('$A', '$DEF', 's77_renewal', '$ENT', 1, '$ADMIN_ID') RETURNING tenant_id, id),
v AS (INSERT INTO workflow_definition_versions (tenant_id, id, definition_id, version, body, body_sha256, step_ids, trigger_on, trigger_entity_definition_id, published_by)
  SELECT '$A', '$VER', id, 1, \$b\$$BODY\$b\$::text::json, sha256(convert_to(\$b\$$BODY\$b\$::text, 'UTF8')), '{}', 'date.due', '$ENT', '$ADMIN_ID' FROM w RETURNING 1),
s AS (INSERT INTO date_sweep_state (tenant_id, definition_id) SELECT '$A', id FROM w RETURNING 1)
INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source, content_sha256)
SELECT tenant_id, gen_random_uuid(), 'config', 'create', 'workflow_definition', id, 'system', 'system', sha256(''::bytea) FROM w" >/dev/null || die "could not load the date workflow"
psql_su "INSERT INTO date_sweep_head (tenant_id, version) VALUES ('$A', 1)" >/dev/null || die "could not load the head"
psql_su "INSERT INTO outbox (id, tenant_id, kind, kind_version, dedupe_key, target_key, target_seq, causation_id, causation_depth, payload)
  VALUES ('$OB', '$A', 'date.sweep', 1, 'date.sweep:1', 'date.sweep:$OB', 1, '$OB', 0, '{}');
  UPDATE date_sweep_head SET next_outbox_id = '$OB', next_at = now() WHERE tenant_id = '$A'" >/dev/null || die "could not load the first run"
D30=$(date -u -d '+30 days' +%F 2>/dev/null || date -u -v+30d +%F)
mk() { # <token> <path> <status> <end date>: prints the record id
	[ "$(call "$1" POST "$2" "{\"data\":{\"title\":\"S77 $RUN\",\"status\":\"$3\",\"end_date\":\"$4\"}}")" = 201 ] || die "create a contract: $(cat "$tmp/body")"
	json "$tmp/body" j.id
}
ACTIVE=$(mk "$ADMIN" /api/v1/records/s77_contract active "$D30")
DRAFT=$(mk "$ADMIN" /api/v1/records/s77_contract draft "$D30")
starts() { psql_su "SELECT count(*) FROM outbox WHERE kind = 'nava.interpreter' AND payload->>'definition_version_id' = '$VER' AND payload->>'record_id' = '$1'"; }
wait_for 240 "SELECT count(*) = 1 FROM date_trigger_fired WHERE tenant_id = '$A' AND record_id = '$ACTIVE'" || fail "step 2: the sweep did not fire the active contract"
eq "step 2: the active contract started the workflow once" "$(starts "$ACTIVE")" 1
sleep 200 # three more sweeps at one minute each
eq "step 2: three more sweeps started nothing" "$(starts "$ACTIVE")" 1
eq "step 2: the draft contract started nothing" "$(starts "$DRAFT")" 0

echo "== step 3: an end date already due starts it once more, at once; tenant B starts nothing"
resign
TODAY=$(date -u +%F)
BCON=$(mk "$ADMIN_B" /api/v1/records/s77_contract active "$TODAY")
b_rows() { psql_su "SELECT (SELECT count(*) FROM outbox WHERE kind = 'nava.interpreter' AND payload->>'record_id' = '$BCON') || '|' || (SELECT count(*) FROM date_trigger_fired WHERE record_id = '$BCON') || '|' || (SELECT count(*) FROM outbox WHERE tenant_id = '$B' AND kind = 'nava.interpreter' AND payload->>'definition_version_id' = '$VER')"; }
call "$ADMIN" GET "/api/v1/records/s77_contract/$ACTIVE" >/dev/null; VERSION=$(json "$tmp/body" j.version)
curl -sS -o "$tmp/body" -X PATCH -H "Authorization: Bearer $ADMIN" -H "Content-Type: application/merge-patch+json" -H "Idempotency-Key: s77-$RUN-patch" -H "If-Match: W/\"$VERSION\"" \
	--data "{\"data\":{\"end_date\":\"$TODAY\"}}" "$CORE/api/v1/records/s77_contract/$ACTIVE" >/dev/null
sleep 5
eq "step 3: the save started it once more" "$(starts "$ACTIVE")" 2
sleep 70 # at least one more tenant A sweep over the same entity key and due date
eq "step 3: tenant B's due contract started nothing (start rows|fired rows|B rows on A's version)" "$(b_rows)" "0|0|0"

echo "== step 4: the chain stops, the alert fires, the restart works once"
resign
HEAD=$(psql_su "SELECT next_outbox_id FROM date_sweep_head WHERE tenant_id = '$A'")
psql_su "UPDATE outbox SET dead_at = now(), dispatched_at = NULL WHERE id = '$HEAD'" >/dev/null 2>&1 || true
psql_su "UPDATE date_sweep_head SET next_at = now() - interval '11 minutes' WHERE tenant_id = '$A'" >/dev/null || die "could not stop the chain"
n=150; until alert_firing DateSweepChainDead; do n=$((n - 5)); [ "$n" -gt 0 ] || break; sleep 5; done
if [ "$n" -gt 0 ]; then pass "step 4: DateSweepChainDead fires"; else fail "step 4: DateSweepChainDead did not fire within 2 minutes"; fi
# A record falls due while the chain is dead.
resign # after up to 150 s waiting for the alert
LATE=$(mk "$ADMIN" /api/v1/records/s77_contract active "$TODAY")
RK="s77-$RUN-restart"
eq "step 4: restart" "$(call "$ADMIN" POST /api/v1/workflows/date-sweep:restart "" "$RK")" 200
NEWOB=$(json "$tmp/body" j.sweep_outbox_id)
eq "step 4: the head points at the new run" "$(psql_su "SELECT next_outbox_id = '$NEWOB' FROM date_sweep_head WHERE tenant_id = '$A'")" t
eq "step 4: one restart entry" "$(psql_su "SELECT count(*) FROM audit_log WHERE tenant_id = '$A' AND action = 'restart' AND subject_type = 'date_sweep'")" 1
wait_for 180 "SELECT count(*) = 1 FROM date_trigger_fired WHERE tenant_id = '$A' AND record_id = '$LATE'" && pass "step 4: the record that came due meanwhile fired once" || fail "step 4: the record that came due meanwhile did not fire"
resign # after up to 180 s waiting for the late record
eq "step 4: a second restart is refused" "$(call "$ADMIN" POST /api/v1/workflows/date-sweep:restart)" 409
grep -q date_sweep_alive "$tmp/body" && pass "step 4: date_sweep_alive" || fail "step 4: the 409 is not date_sweep_alive: $(cat "$tmp/body")"
eq "step 4: tenant B's user is not an admin and cannot restart" "$(call "$BOB" POST /api/v1/workflows/date-sweep:restart)" 403
eq "step 3 (recheck after the restart's sweeps): tenant B's due contract still started nothing" "$(b_rows)" "0|0|0"

echo "== step 5: the S11b kit runs next in docs/acceptance/S77/tools/run-kit.sh (make acceptance-s77)"
[ "$bad" = 0 ] && echo "s77: PASS" || { echo "s77: FAIL"; exit 1; }
