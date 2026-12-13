#!/bin/sh
# S59 acceptance kit (TICK-1465, ADR-015): category fields, on a fresh stack.
# See docs/acceptance/S59/README.md.
#
#   setup  seed both tenants; tenant A's admin publishes its own type, category_incident (prefix CIN)
#   AC1    publish with Hardware and Software: the answer lists them, and the read has form_schema
#   AC2    create: missing or foreign category fields are refused; correct tickets share one list and one series
#   AC3    change category and back: the value returns unsent; filtering finds nothing while Software
#   AC4    hide Category from Alice: no category field in a ticket, list, history; filter 400; set 422
#   AC5    switch off (nava-core restarted with NAVA_CATEGORIES_ENABLED=false, then back on), and two tenants
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh):
#   sh scripts/acceptance/s59.sh | tee docs/acceptance/S59/fresh-stack-run.txt
# Exit 0 only when every check passes; 2 when a setup step fails. The script can run twice.
set -eu
cd "$(dirname "$0")/../.."
if [ -f .env ]; then set -a; . ./.env; set +a; fi
CORE="http://localhost:${NAVA_CORE_PORT:-18080}"
KC="${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
bad=0
pass() { echo "PASS $*"; }
fail() { echo "FAIL $*"; bad=1; }
die() { echo "s59: $*" >&2; exit 2; }
json() { node -e 'let v;try{const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));v=eval(process.argv[2])}catch{v="?"}process.stdout.write(typeof v==="string"?v:String(JSON.stringify(v)))' "$1" "$2"; }
key() { od -An -N8 -tx1 /dev/urandom | tr -d ' \n'; }
RUN=$(key)
token() { # <username> <password>
	curl -fsS -X POST "$KC/realms/nava/protocol/openid-connect/token" -d grant_type=password -d client_id=nava-test \
		-d scope=openid --data-urlencode "username=$1" --data-urlencode "password=$2" -o "$tmp/tok.json" || die "no token for $1 from $KC"
	json "$tmp/tok.json" j.access_token
}
# call <token> <method> <path> <if-match> <content-type> <json>: writes $tmp/body and $tmp/headers, prints the status.
call() {
	t=$1 m=$2 p=$3 e=$4 ct=$5 b=$6
	set -- -H "Authorization: Bearer $t"
	[ -z "$e" ] || set -- "$@" -H "If-Match: $e"
	case $m in GET) ;; *) set -- "$@" -H "Idempotency-Key: s59-$RUN-$(key)" -H "Content-Type: $ct" --data "$b" ;; esac
	curl -sS -o "$tmp/body" -D "$tmp/headers" -w '%{http_code}' -X "$m" "$@" "$CORE$p"
}
hdr_etag() { sed -n 's/^[Ee][Tt][Aa][Gg]: *//p' "$tmp/headers" | tr -d '\r'; }
eq() { if [ "$2" = "$3" ]; then pass "$1: $2"; else fail "$1: got $2, want $3 ($(head -c 300 "$tmp/body"))"; fi; }
J=application/json
M=application/merge-patch+json
T=/api/v1/entity-types/category_incident
R=/api/v1/records/category_incident

SCHEMA='{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,"required":["short_description","state"],"properties":{"short_description":{"type":"string","minLength":1,"maxLength":160},"state":{"type":"string","enum":["new","closed"],"default":"new"},"category":{"type":"string","title":"Category","enum":["hardware","software","network"]}}}'
TAIL='"fixed_columns":{"state":"state"},"states":{"initial":"new","states":["new","closed"],"transitions":[{"from":"new","to":"closed"}]}'
CATS_A='{"format":1,"field":"category","items":{"hardware":{"properties":{"device_model":{"type":"string","title":"Device model","x-nava-filterable":true},"serial_number":{"type":"string","title":"Serial number"}},"required":["device_model"]},"software":{"properties":{"app_name":{"type":"string","title":"App name"}},"required":["app_name"]}}}'
CATS_B='{"format":1,"field":"category","items":{"hardware":{"properties":{"serial_number":{"type":"string"},"device_model":{"type":"string"}},"required":["serial_number"]},"software":{"properties":{"app_name":{"type":"string"}}}}}'
DEF() { printf '{"schema":%s,%s,"categories":%s}' "$SCHEMA" "$TAIL" "$1"; }
# publish <token> <categories>: create the type, or publish a new version of it on a second run.
publish() {
	if [ "$(call "$1" GET "$T" "" "" "")" = 200 ]; then
		call "$1" POST "$T/versions" "" $J "{\"definition\":$(DEF "$2")}"
	else
		call "$1" POST /api/v1/entity-types "" $J "{\"key\":\"category_incident\",\"name\":\"Category incident\",\"number_prefix\":\"CIN\",\"definition\":$(DEF "$2")}"
	fi
}
# acl <admin token> <masks json> [users json]: the users (Alice and the admin) read and write the type; masks as given.
acl() {
	s=$(call "$1" GET "$T/access" "" "" ""); e='W/"0"'; [ "$s" != 200 ] || e=$(hdr_etag)
	call "$1" PUT "$T/access" "$e" $J "{\"rules\":[{\"id\":\"s59-users\",\"ops\":[\"read\",\"write\"],\"who\":{\"users\":${3:-[\"$ADMIN_ID\",\"$ALICE_ID\"]}}}],\"masks\":$2}"
}
wait_ready() { n=0; until curl -fsS -o /dev/null "$CORE/health/ready" 2>/dev/null; do n=$((n + 1)); [ "$n" -lt 60 ] || die "nava-core is not ready after the restart"; sleep 2; done; }

echo "== setup"
curl -fsS -o /dev/null "$CORE/health/ready" || die "nava-core is not ready at $CORE: start a fresh stack first"
# The restarts below must recreate nava-core on the image that is running, not on a rebuilt nava/*:dev.
running=$(docker inspect -f '{{.Config.Image}}' "$(docker compose ps -q nava-core)") || die "nava-core is not a running compose service"
NAVA_IMAGE_TAG=${running##*:}
export NAVA_IMAGE_TAG
sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
# The realm has no tenant B admin: S18's kit adds one (idempotent), and one group sync makes it known.
node docs/acceptance/S18/tools/kit.mjs admin-b >/dev/null || die "could not seed admin@tenant-b.test"
MSYS_NO_PATHCONV=1 docker compose run --rm --no-deps nava-groupsync --once >/dev/null 2>&1 || die "the group sync failed"
ADMIN=$(token admin@tenant-a.test dev-only-admin-a)
ALICE=$(token alice@tenant-a.test dev-only-alice)
AUDITOR=$(token auditor@tenant-a.test dev-only-auditor-a)
ADMIN_B=$(token admin@tenant-b.test dev-only-admin-b)
call "$ADMIN" GET /api/v1/me "" "" "" >/dev/null; ADMIN_ID=$(json "$tmp/body" j.user_id)
call "$ALICE" GET /api/v1/me "" "" "" >/dev/null; ALICE_ID=$(json "$tmp/body" j.user_id)
call "$ADMIN_B" GET /api/v1/me "" "" "" >/dev/null; ADMIN_B_ID=$(json "$tmp/body" j.user_id)

echo "== AC1: publish with Hardware and Software"
eq "AC1 publish" "$(publish "$ADMIN" "$CATS_A")" 201
eq "AC1 the answer lists the categories" "$(json "$tmp/body" 'Object.keys(j.categories.items).sort().join(",")')" "hardware,software"
eq "AC1 the read" "$(call "$ADMIN" GET "$T" "" "" "")" 200
eq "AC1 form_schema names Device model" "$(json "$tmp/body" 'JSON.stringify(j.form_schema).includes("device_model")')" true
eq "AC1 access rule" "$(acl "$ADMIN" '[]')" 200

echo "== AC2: create"
eq "AC2 Hardware without Device model" "$(call "$ADMIN" POST "$R" "" $J "{\"data\":{\"short_description\":\"S59 $RUN\",\"category\":\"hardware\"}}")" 422
eq "AC2 the error names it" "$(json "$tmp/body" 'JSON.stringify(j.errors).includes("device_model")')" true
eq "AC2 Software with Device model" "$(call "$ADMIN" POST "$R" "" $J "{\"data\":{\"short_description\":\"S59 $RUN\",\"category\":\"software\",\"app_name\":\"x\",\"device_model\":\"X1\"}}")" 422
eq "AC2 Hardware" "$(call "$ADMIN" POST "$R" "" $J "{\"data\":{\"short_description\":\"S59 $RUN hw\",\"category\":\"hardware\",\"device_model\":\"X1\"}}")" 201
HW=$(json "$tmp/body" j.id); V=$(json "$tmp/body" j.version); N1=$(json "$tmp/body" j.number)
eq "AC2 Software" "$(call "$ADMIN" POST "$R" "" $J "{\"data\":{\"short_description\":\"S59 $RUN sw\",\"category\":\"software\",\"app_name\":\"Mail\"}}")" 201
N2=$(json "$tmp/body" j.number)
case "$N1 $N2" in CIN0*" "CIN0*) pass "AC2 one number series: $N1, $N2" ;; *) fail "AC2 numbers: $N1, $N2" ;; esac
eq "AC2 one list" "$(call "$ADMIN" GET "$R?limit=100" "" "" "")" 200
eq "AC2 both in it" "$(json "$tmp/body" 'j.items.filter(r=>(r.data.short_description||"").startsWith("S59 '"$RUN"'")).map(r=>r.data.category).sort().join(",")')" "hardware,software"

echo "== AC3: change category and back"
eq "AC3 filter while Hardware" "$(call "$ADMIN" GET "$R?filter%5Bdevice_model%5D=X1" "" "" "")" 200
eq "AC3 it is found" "$(json "$tmp/body" 'j.items.some(r=>r.id==="'"$HW"'")')" true
eq "AC3 to Software" "$(call "$ADMIN" PATCH "$R/$HW" "W/\"$V\"" $M '{"data":{"category":"software","app_name":"Mail"}}')" 200
eq "AC3 Device model is gone" "$(json "$tmp/body" '"device_model" in j.data')" false
V=$(json "$tmp/body" j.version)
eq "AC3 filter while Software" "$(call "$ADMIN" GET "$R?filter%5Bdevice_model%5D=X1" "" "" "")" 200
eq "AC3 it is not found" "$(json "$tmp/body" 'j.items.some(r=>r.id==="'"$HW"'")')" false
eq "AC3 back to Hardware" "$(call "$ADMIN" PATCH "$R/$HW" "W/\"$V\"" $M '{"data":{"category":"hardware"}}')" 200
eq "AC3 Device model returns, unsent" "$(json "$tmp/body" j.data.device_model)" X1
V=$(json "$tmp/body" j.version)

echo "== AC4: hide Category from Alice"
HIDDEN='device_model\|app_name\|serial_number\|"category"\|/category'
eq "AC4 mask" "$(acl "$ADMIN" "[{\"field\":\"category\",\"read\":{\"users\":[\"$ADMIN_ID\"]},\"write\":{\"users\":[\"$ADMIN_ID\"]}}]")" 200
eq "AC4 Alice reads the ticket" "$(call "$ALICE" GET "$R/$HW" "" "" "")" 200
eq "AC4 no category field" "$(json "$tmp/body" '["category","device_model","serial_number","app_name"].filter(f=>f in j.data).length')" 0
eq "AC4 Alice's list" "$(call "$ALICE" GET "$R?limit=100" "" "" "")" 200
eq "AC4 no category field in it" "$(json "$tmp/body" 'j.items.filter(r=>["category","device_model","app_name"].some(f=>f in r.data)).length')" 0
eq "AC4 filter by Category" "$(call "$ALICE" GET "$R?filter%5Bcategory%5D=hardware" "" "" "")" 400
eq "AC4 filter by a category field" "$(call "$ALICE" GET "$R?filter%5Bdevice_model%5D=X1" "" "" "")" 400
eq "AC4 set a category field" "$(call "$ALICE" PATCH "$R/$HW" "W/\"$V\"" $M '{"data":{"device_model":"Z9"}}')" 422
eq "AC4 Alice's history" "$(call "$ALICE" GET "$R/$HW/history" "" "" "")" 200
if grep -q "$HIDDEN" "$tmp/body"; then fail "AC4 history shows a category field"; else pass "AC4 history shows no category field"; fi
AUD="subject_type=record&subject_id=$HW"
eq "AC4 the admin's audit log" "$(call "$ADMIN" GET "/api/v1/audit/entries?$AUD" "" "" "")" 200
if grep -q device_model "$tmp/body"; then pass "AC4 the admin still sees the category fields in it"; else fail "AC4 the admin's audit log has no category field, so the next checks prove nothing"; fi
eq "AC4 the auditor's audit log" "$(call "$AUDITOR" GET "/api/v1/audit/entries?$AUD" "" "" "")" 200
eq "AC4 its diffs that touch a category field are redacted" "$(json "$tmp/body" 'j.items.length>0&&j.items.filter(i=>i.diff_redacted).length>=3')" true
if grep -q "$HIDDEN" "$tmp/body"; then fail "AC4 audit log shows a category field"; else pass "AC4 audit log shows no category field"; fi
eq "AC4 the admin's audit export" "$(call "$ADMIN" GET "/api/v1/audit/entries:export?$AUD" "" "" "")" 200
if grep -q device_model "$tmp/body"; then pass "AC4 the admin still sees the category fields in it"; else fail "AC4 the admin's audit export has no category field, so the next check proves nothing"; fi
eq "AC4 the auditor's audit export" "$(call "$AUDITOR" GET "/api/v1/audit/entries:export?$AUD" "" "" "")" 200
if grep -q "$HIDDEN" "$tmp/body"; then fail "AC4 audit export shows a category field"; else pass "AC4 audit export shows no category field"; fi
eq "AC4 remove the mask" "$(acl "$ADMIN" '[]')" 200

echo "== AC5: two tenants"
eq "AC5 tenant B publishes other categories" "$(publish "$ADMIN_B" "$CATS_B")" 201
eq "AC5 tenant A keeps its own" "$(call "$ADMIN" GET "$T" "" "" "")" 200
eq "AC5 A still requires device_model" "$(json "$tmp/body" 'j.categories.items.hardware.required.join()')" device_model

eq "AC5 tenant B's access rule" "$(acl "$ADMIN_B" '[]' "[\"$ADMIN_B_ID\"]")" 200
SERIAL_ONLY="{\"data\":{\"short_description\":\"S59 $RUN iso\",\"category\":\"hardware\",\"serial_number\":\"S1\"}}"
MODEL_ONLY="{\"data\":{\"short_description\":\"S59 $RUN iso\",\"category\":\"hardware\",\"device_model\":\"X1\"}}"
eq "AC5 B: Hardware without Serial number" "$(call "$ADMIN_B" POST "$R" "" $J "$MODEL_ONLY")" 422
eq "AC5 B: the error names it" "$(json "$tmp/body" 'JSON.stringify(j.errors).includes("serial_number")')" true
eq "AC5 B: Hardware with Serial number only" "$(call "$ADMIN_B" POST "$R" "" $J "$SERIAL_ONLY")" 201
eq "AC5 A: the same ticket is refused" "$(call "$ADMIN" POST "$R" "" $J "$SERIAL_ONLY")" 422
eq "AC5 A: the error names Device model" "$(json "$tmp/body" 'JSON.stringify(j.errors).includes("device_model")')" true
eq "AC5 B cannot read A's ticket" "$(call "$ADMIN_B" GET "$R/$HW" "" "" "")" 404

echo "== AC5: switch off, then on again (restarts nava-core)"
restart() { NAVA_CATEGORIES_ENABLED=$1 MSYS_NO_PATHCONV=1 docker compose up -d --no-deps --force-recreate nava-core >/dev/null || die "docker compose could not restart nava-core"; wait_ready; }
restart false
ADMIN=$(token admin@tenant-a.test dev-only-admin-a)
eq "AC5 off: publish with categories" "$(publish "$ADMIN" "$CATS_A")" 422
eq "AC5 off: its code" "$(json "$tmp/body" j.code)" categories_not_enabled
eq "AC5 off: its pointer" "$(json "$tmp/body" 'j.errors[0].pointer')" /definition/categories
eq "AC5 off: reads work" "$(call "$ADMIN" GET "$T" "" "" "")" 200
eq "AC5 off: saves work" "$(call "$ADMIN" PATCH "$R/$HW" "W/\"$V\"" $M '{"data":{"serial_number":"S1"}}')" 200
V=$(json "$tmp/body" j.version)
eq "AC5 off: a publish that omits categories keeps them" "$(call "$ADMIN" POST "$T/versions" "" $J "{\"definition\":{\"schema\":$SCHEMA,$TAIL}}")" 201
eq "AC5 off: they are kept" "$(json "$tmp/body" 'Object.keys(j.categories.items).sort().join(",")')" "hardware,software"
restart true
ADMIN=$(token admin@tenant-a.test dev-only-admin-a)
eq "AC5 on again: publish with categories" "$(publish "$ADMIN" "$CATS_A")" 201

[ "$bad" = 0 ] && echo "s59: PASS" || { echo "s59: FAIL"; exit 1; }
