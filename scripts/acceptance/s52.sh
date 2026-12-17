#!/bin/sh
# S52 acceptance kit (TICK-1412): the branded portal and Reopen/Cancel for requesters, on a fresh stack. See
# docs/acceptance/S52/README.md. Walks the story's four lines in Chromium (console/e2e/s52-kit.spec.ts), then the
# canary walk, then leaves two sample requests of alice's to try by hand.
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh) whose nava-core embeds this
# branch's console, and the NAVA_IMAGE_TAG it was started with still exported:
#   sh scripts/acceptance/s52.sh | tee docs/acceptance/S52/fresh-stack-run.txt
# Exit 0 only when every check passes; 2 when a setup step fails. The script can run twice.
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
die() { echo "s52: $*" >&2; exit 2; }
json() { node -e 'const j=JSON.parse(require("fs").readFileSync(0,"utf8"));process.stdout.write(String(eval(process.argv[1])))' "$1" <"$tmp/body"; }
token() {
	curl -fsS -X POST "$KC/realms/nava/protocol/openid-connect/token" -d grant_type=password -d client_id=nava-test \
		-d scope=openid --data-urlencode "username=$1" --data-urlencode "password=$2" >"$tmp/body" || die "no token for $1 from $KC"
	json j.access_token
}
call() { # <token> <method> <path> [json body] [If-Match]
	set -- "$@" "" ""
	curl -sS -o "$tmp/body" -w '%{http_code}' -X "$2" -H "Authorization: Bearer $1" -H "Content-Type: application/json" \
		-H "Idempotency-Key: s52-$RUN-$(od -An -N8 -tx1 /dev/urandom | tr -d ' \n')" ${5:+-H "If-Match: $5"} ${4:+--data "$4"} "$CORE$3"
}
INC=/api/v1/records/incident
sample() { # <title> <state to move to...>: alice raises it, tenant A's admin moves it
	title=$1; shift
	[ "$(call "$ALICE" POST $INC "{\"data\":{\"short_description\":\"$title\"}}")" = 201 ] || die "alice could not raise a request"
	id=$(json j.id); v=$(json j.version)
	for to in "$@"; do
		[ "$(call "$ADMIN" POST "$INC/$id/transitions" "{\"to\":\"$to\"}" "W/\"$v\"")" = 200 ] || die "the admin could not move the sample to $to"
		v=$(json j.version)
	done
	echo "  $title: $CORE/portal/requests/incident/$id"
}

echo "== setup"
curl -fsS -o /dev/null "$CORE/health/ready" || die "nava-core is not ready at $CORE: start a fresh stack first"
sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
make --no-print-directory console-browsers CONSOLE_BROWSERS=chromium >/dev/null || die "could not install Chromium"

echo "== lines 1-4: console/e2e/s52-kit.spec.ts"
if (cd console && CONSOLE_URL="$CORE" npx playwright test --project s52-kit --reporter=list); then pass "lines 1-4: screenshots in docs/acceptance/S52/evidence"; else fail "lines 1-4: see the Playwright output above"; fi

echo "== the canary walk (CI-C5)"
if (cd console && npx vite build >/dev/null 2>&1 && npx playwright test --project canary --workers=4 --reporter=list); then pass "canary walk green"; else fail "canary walk"; fi

echo "== two sample requests of alice's for line 4, to try by hand"
ALICE=$(token alice@tenant-a.test dev-only-alice)
ADMIN=$(token admin@tenant-a.test dev-only-admin-a)
sample "S52 sample: resolved, to reopen" in_progress resolved
sample "S52 sample: new, to cancel"

[ "$bad" = 0 ] && echo "s52: PASS" || { echo "s52: FAIL"; exit 1; }
