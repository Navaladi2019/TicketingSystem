#!/bin/sh
# S47 acceptance kit (TICK-1382, PLAN-014 P14-10): the requester portal on a fresh stack, as tenant A's seeded
# requester. See docs/acceptance/S47/README.md.
#
#   setup  seed both tenants; as the requester create an incident; as the tenant admin (a fulfiller; alice cannot read an unassigned incident) add a public comment
#          and a work note to it
#   AC1    (API) the types the requester holds `create` on (entity-types + capabilities): the list the browser
#          must offer, nothing more
#   AC3    (API) the requester's comment list holds the public comment and no work note
#   iso    (API, browser) tenant B's bob cannot open, comment on, read the history of or list the incident
#   AC1-3  (browser) console/e2e/s47-kit.spec.ts in Chromium with the HAR, storage and axe guards;
#          screenshots into docs/acceptance/S47/evidence
#   AC4    the canary walk with every portal screen (console `canary` project; stub stack, no cost to the stack)
#   AC5    the widget tests and its one-chunk check (npm test -w widget)
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh) whose nava-core
# embeds this branch's console:  sh scripts/acceptance/s47.sh | tee s47.txt
# Exit 0 only when every check passes.
set -eu
cd "$(dirname "$0")/../.."
if [ -f .env ]; then set -a; . ./.env; set +a; fi
CORE="http://localhost:${NAVA_CORE_PORT:-18080}"
KC="${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}"
RUN=$(date +%s)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
bad=0
pass() { echo "PASS $*"; }
fail() { echo "FAIL $*"; bad=1; }
die() { echo "s47: $*" >&2; exit 2; }
json() { node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));const v=eval(process.argv[2]);process.stdout.write(typeof v==="string"?v:JSON.stringify(v))' "$1" "$2"; }
token() {
	curl -fsS -X POST "$KC/realms/nava/protocol/openid-connect/token" -d grant_type=password -d client_id=nava-test \
		-d scope=openid --data-urlencode "username=$1" --data-urlencode "password=$2" -o "$tmp/tok.json" || die "no token for $1 from $KC"
	json "$tmp/tok.json" j.access_token
}
key() { od -An -N8 -tx1 /dev/urandom | tr -d ' \n'; }
call() {
	set -- "$@" ""
	curl -sS -o "$tmp/body" -w '%{http_code}' -X "$2" -H "Authorization: Bearer $1" -H "Content-Type: application/json" \
		-H "Idempotency-Key: s47-$RUN-$(key)" ${4:+--data "$4"} "$CORE$3"
}

echo "== setup"
curl -fsS -o /dev/null "$CORE/health/ready" || die "nava-core is not ready at $CORE: start a fresh stack first"
sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
REQ=$(token requester-emea@tenant-a.test dev-only-requester-emea)
ADMIN=$(token admin@tenant-a.test dev-only-admin-a)
PUBLIC="S47 public reply $RUN"
NOTE="S47 work note $RUN"
[ "$(call "$REQ" POST /api/v1/records/incident "{\"data\":{\"short_description\":\"S47 kit $RUN\",\"state\":\"new\"}}")" = 201 ] ||
	die "the requester could not create an incident: $(cat "$tmp/body")"
RECORD=$(json "$tmp/body" j.id)
echo "  requester's incident: $RECORD"
[ "$(call "$ADMIN" POST "/api/v1/records/incident/$RECORD/comments" "{\"visibility\":\"public\",\"body\":\"$PUBLIC\"}")" = 201 ] || die "the admin's public comment: $(cat "$tmp/body")"
[ "$(call "$ADMIN" POST "/api/v1/records/incident/$RECORD/comments" "{\"visibility\":\"internal\",\"body\":\"$NOTE\"}")" = 201 ] || die "the admin's work note: $(cat "$tmp/body")"

echo "== AC1 (API): the types the requester may create"
[ "$(call "$REQ" GET /api/v1/entity-types)" = 200 ] || die "entity-types: $(cat "$tmp/body")"
RAISABLE="[]"
for k in $(json "$tmp/body" 'j.items.map((i) => i.key).join(" ")'); do
	[ "$(call "$REQ" GET "/api/v1/entity-types/$k/capabilities")" = 200 ] || continue
	if [ "$(json "$tmp/body" 'String(j.ops.includes("create"))')" = true ]; then
		call "$REQ" GET "/api/v1/entity-types/$k" >/dev/null
		RAISABLE=$(node -e 'const a=JSON.parse(process.argv[1]);a.push(process.argv[2]);process.stdout.write(JSON.stringify(a))' "$RAISABLE" "$(json "$tmp/body" j.name)")
	fi
done
echo "  the requester may create: $RAISABLE"
[ "$RAISABLE" != "[]" ] && pass "AC1 api: $RAISABLE" || fail "AC1 api: the requester may create nothing"

echo "== AC3 (API): the requester's comments hold the public reply and no work note"
[ "$(call "$REQ" GET "/api/v1/records/incident/$RECORD/comments")" = 200 ] || die "requester comments: $(cat "$tmp/body")"
if grep -q "$PUBLIC" "$tmp/body" && ! grep -q "$NOTE" "$tmp/body"; then pass "AC3 api: public reply listed, no work note"; else fail "AC3 api: $(cat "$tmp/body")"; fi

echo "== isolation (API): tenant B's bob and the requester's incident"
# bob holds read, create, write and internal on tenant B's incidents, so a refusal is the tenant boundary and not a
# missing right. Each refusal must be the 404 of an id that does not exist, byte for byte.
BOB=$(token bob@tenant-b.test dev-only-bob)
BTITLE="S47 tenant B $RUN"
[ "$(call "$BOB" POST /api/v1/records/incident "{\"data\":{\"short_description\":\"$BTITLE\",\"state\":\"new\"}}")" = 201 ] || die "bob could not create an incident in tenant B: $(cat "$tmp/body")"
OWN=$(json "$tmp/body" j.id)
for p in "" /comments /history; do
	[ "$(call "$BOB" GET "/api/v1/records/incident/$OWN$p")" = 200 ] && pass "control: bob reads bob's own incident$p" || fail "control: bob's own incident$p: $(cat "$tmp/body")"
done
[ "$(call "$BOB" POST "/api/v1/records/incident/$OWN/comments" '{"visibility":"public","body":"own"}')" = 201 ] && pass "control: bob comments on bob's own incident" || fail "control: bob's own comment: $(cat "$tmp/body")"
counts() { # the requester's incident as tenant A's admin sees it: version, comments, history entries
	call "$ADMIN" GET "/api/v1/records/incident/$RECORD" >/dev/null; c1=$(json "$tmp/body" j.version)
	call "$ADMIN" GET "/api/v1/records/incident/$RECORD/comments" >/dev/null; c2=$(json "$tmp/body" j.items.length)
	call "$ADMIN" GET "/api/v1/records/incident/$RECORD/history" >/dev/null; echo "$c1/$c2/$(json "$tmp/body" j.items.length)"
}
BEFORE=$(counts)
NONE=00000000-0000-7000-8000-000000000000
refused() { # <label> <method> <path suffix> [json]
	a=$(call "$BOB" "$2" "/api/v1/records/incident/$RECORD$3" ${4:+"$4"}); cp "$tmp/body" "$tmp/a"
	b=$(call "$BOB" "$2" "/api/v1/records/incident/$NONE$3" ${4:+"$4"})
	if [ "$a" = 404 ] && [ "$b" = 404 ] && cmp -s "$tmp/a" "$tmp/body"; then pass "isolation: bob $1: 404, same as an unknown id"; else fail "isolation: bob $1: $a / $b $(cat "$tmp/a")"; fi
}
refused "opens it" GET ""
refused "reads its comments" GET /comments
refused "reads its history" GET /history
refused "adds a public comment" POST /comments '{"visibility":"public","body":"S47 from tenant B"}'
refused "adds a work note" POST /comments '{"visibility":"internal","body":"S47 from tenant B"}'
AFTER=$(counts)
[ "$BEFORE" = "$AFTER" ] && pass "isolation: the incident is unchanged (version/comments/history $AFTER)" || fail "isolation: the incident changed: $BEFORE -> $AFTER"
call "$REQ" GET /api/v1/me >/dev/null
REQ_ID=$(json "$tmp/body" j.user_id)
[ "$(call "$BOB" GET "/api/v1/records/incident?limit=200")" = 200 ] || die "bob's list: $(cat "$tmp/body")"
[ "$(json "$tmp/body" j.next_cursor)" = null ] || die "bob has over 200 incidents: use a fresh stack"
if grep -q "$OWN" "$tmp/body" && ! grep -q "$RECORD\|S47 kit" "$tmp/body"; then pass "isolation: bob's list has bob's incident and none of tenant A's"; else fail "isolation: bob's list: $(cat "$tmp/body")"; fi
[ "$(call "$BOB" GET "/api/v1/records/incident?filter%5Brequester%5D=$REQ_ID")" = 200 ] && [ "$(json "$tmp/body" 'j.items.length + "/" + j.total')" = 0/0 ] && pass "isolation: bob's list by tenant A's requester is empty" || fail "isolation: bob's list by requester: $(cat "$tmp/body")"

echo "== AC1-AC3, AC6 and isolation (browser): console/e2e/s47-kit.spec.ts"
make --no-print-directory console-browsers CONSOLE_BROWSERS=chromium >/dev/null
if (cd console && CONSOLE_URL="$CORE" S47_RECORD_ID="$RECORD" S47_RECORD_TITLE="S47 kit $RUN" S47_B_RECORD_ID="$OWN" S47_B_TITLE="$BTITLE" S47_PUBLIC_COMMENT="$PUBLIC" S47_WORKNOTE="$NOTE" S47_RAISABLE="$RAISABLE" npx playwright test --project s47-kit --reporter=list); then
	pass "AC1-AC3, AC6 and isolation browser: screenshots in docs/acceptance/S47/evidence"
else
	fail "AC1-AC3, AC6 and isolation browser: see the Playwright output above"
fi

echo "== AC4: the canary walk with every portal screen"
if (cd console && npx vite build >/dev/null && npx vite build --mode canary >/dev/null && npx playwright test --project canary --reporter=list); then pass "AC4 canary walk green"; else fail "AC4 canary walk"; fi

echo "== AC5: the widget builds as one chunk and its tests pass with forms-core"
if npm test -w widget >/dev/null 2>"$tmp/widget.err"; then pass "AC5 widget tests and chunk check"; else fail "AC5 widget: $(tail -5 "$tmp/widget.err")"; fi

[ "$bad" = 0 ] && echo "s47: PASS" || { echo "s47: FAIL"; exit 1; }
