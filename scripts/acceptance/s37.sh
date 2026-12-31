#!/bin/sh
# S37 acceptance kit (TICK-1351, ADR-012 D7): an administrator chooses the model for an AI job, and
# switches AI on and off. See docs/acceptance/S37/README.md. In order:
#   stack   nava-core and nava-worker read the same configuration, and nava-worker reaches the fake
#           model at the configured address
#   1 to 6  the Bruno folder S37, as the administrators of two tenants
#   then    what the requests left in the database, and that none of them reached the model
# Choosing a model at the start of a run (rest of checks 4 and 6) and a redirect (rest of check 2) have
# no request yet: scripts/acceptance/s37-tests.sh runs their tests by name.
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh):
#   sh scripts/acceptance/s37.sh
# About 1 minute. Needs Node.js and npm. It adds admin@tenant-b.test. Runs ONCE per stack: a model
# can't be deleted before S86 (TICK-1671). Exit 0 only when every check passes; 2 when a setup step fails.
set -eu
cd "$(dirname "$0")/../.."
. docs/acceptance/S78/tools/lib.sh
die() { echo "s37: $*" >&2; exit 2; }
trap 'rm -rf "$tmp"' EXIT

echo "== setup: two seeded tenants, each with an administrator"
curl -fsS -o /dev/null "$CORE/health/ready" || die "nava-core is not ready at $CORE: start the stack first"
[ "$(psql_su "SELECT count(*) FROM ai_model_config")" = 0 ] || die "this stack already has AI models, and they can't be deleted yet (TICK-1671): start again with a fresh stack (make acceptance-s37)"
running=$(docker inspect -f '{{.Config.Image}}' "$(dc ps -q nava-worker)") || die "nava-worker is not a running compose service"
NAVA_IMAGE_TAG=${running##*:}
export NAVA_IMAGE_TAG
sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
# The realm has no admin of tenant B: S18's kit adds one (idempotent), and one group sync makes it known.
node docs/acceptance/S18/tools/kit.mjs admin-b >/dev/null || die "could not seed admin@tenant-b.test"
dc run --rm --no-deps nava-groupsync --once >/dev/null 2>&1 || die "the group sync failed"

echo "== stack: one configuration, and the fake model behind it"
# shellcheck disable=SC2016 # expanded inside the container
config() { dc exec -T "$1" sh -c 'cat "$NAVA_AI_CONFIG_FILE"' | tr -d '\r'; }
config nava-core >"$tmp/core.yaml" || die "nava-core has no readable NAVA_AI_CONFIG_FILE"
config nava-worker >"$tmp/worker.yaml" || die "nava-worker has no readable NAVA_AI_CONFIG_FILE"
if [ -s "$tmp/core.yaml" ] && cmp -s "$tmp/core.yaml" "$tmp/worker.yaml"; then pass "stack: nava-core and nava-worker read the same file"; else fail "stack: nava-core and nava-worker read different files"; fi
addresses=$(sed -n 's/^ *address: *//p' "$tmp/worker.yaml" | sort -u)
eq "stack: the address of every installation model" "$addresses" "http://fake-model:8089/v1"

# Check 2 sends the name fake-model as a customer's address. Its refusal only counts if nava-core finds a private address for it.
private=$(dc exec -T nava-core getent hosts fake-model | tr -d '\r' | awk '{print $1}')
case $private in
10.* | 192.168.* | 172.1[6-9].* | 172.2[0-9].* | 172.3[01].*) pass "stack: nava-core finds a private address for the name fake-model" ;;
*) fail "stack: nava-core finds '$private' for the name fake-model, want a private address" ;;
esac

fake() { dc exec -T fake-model wget -q -O - "$@"; }
report() { fake http://127.0.0.1:8089/fake/report | tr -d '\r\n'; }
eq "stack: the fake model has no script and saw no request" "$(report)" '{"remaining":0,"unexpected":[]}'
# With no script, the fake refuses a request with 400 and writes it down.
ask='{"model":"fake-standard","messages":[{"role":"user","content":"hello"}]}'
dc exec -T nava-worker wget -q -O - --header 'Content-Type: application/json' --post-data "$ask" "$addresses/chat/completions" >"$tmp/chat" 2>&1 || true
eq "stack: a request from nava-worker reaches the fake model" "$(report)" '{"remaining":0,"unexpected":["a request after the last step"]}'

echo "== checks 1 to 6 through the API (docs/acceptance/guide/bruno/S37)"
# The database is read also when a request fails, so one run reports everything.
if sh docs/acceptance/guide/tools/api-test.sh S37; then pass "checks 1 to 6: every request answered as expected"; else fail "checks 1 to 6: a request failed, see above"; fi

echo "== after the requests"
rows() { psql_su "SELECT coalesce(string_agg(concat_ws(' ', version, state, role, coalesce(installation_model, 'own'), region), ', ' ORDER BY version), 'none') FROM ai_model_config WHERE tenant_id = '$1'"; }
eq "checks 1 and 2: tenant A has two versions, and nothing of the refused requests" "$(rows "$A")" "1 superseded triage standard eu-central, 2 active triage own us-east"
eq "check 5: tenant B has only its own" "$(rows "$B")" "1 active triage large us-east"
eq "check 4: tenant A's settings, AI off again; tenant B never changed any" \
	"$(psql_su "SELECT tenant_id || ' ' || opt_in || ' ' || coalesce(residency, 'any') FROM tenant_ai_settings")" "$A false any"
eq "one audit entry for each change (tenant A models|settings, tenant B models|settings)" \
	"$(psql_su "SELECT string_agg(n, ' ' ORDER BY t) FROM (SELECT t, (SELECT count(*) FROM audit_log WHERE tenant_id = t AND subject_type = 'ai_model_config') || '|' || (SELECT count(*) FROM audit_log WHERE tenant_id = t AND subject_type = 'tenant_ai_settings') AS n FROM unnest(ARRAY['$A', '$B']::uuid[]) AS t) x")" "2|2 1|0"
eq "no request went to the model" "$(report)" '{"remaining":0,"unexpected":["a request after the last step"]}'

[ "$bad" = 0 ] && echo "s37: PASS" || { echo "s37: FAIL"; exit 1; }
