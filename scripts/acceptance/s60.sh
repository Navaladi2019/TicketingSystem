#!/bin/sh
# S60 acceptance kit (TICK-1467, ADR-015 D11): the portal and workspace forms change with the category, on a fresh
# stack. See docs/acceptance/S60/README.md.
#
#   setup    seed both tenants; console/e2e/category/seed.ts then publishes the type incident_by_category (prefix IBC)
#   AC1-AC5  console/e2e/category-stack.spec.ts in Chromium with the HAR, storage and axe guards; screenshots into
#            docs/acceptance/S60/evidence
#   isolation  tenant B's user gets 404 for the type and no form (in the same spec)
#   AC5      the CI-C5 canary walk of the same forms (console `canary` project; stub stack). One worker: with two, the
#            sign-in alone outlasted the walk's 5 s waits on a host that also runs the stack
#   AC6      not here: scripts/acceptance/s60-widget.sh
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh) whose nava-core embeds this
# branch's console:  sh scripts/acceptance/s60.sh | tee docs/acceptance/S60/fresh-stack-run.txt
# Exit 0 only when every check passes; 2 when a setup step fails. The script can run twice.
set -eu
cd "$(dirname "$0")/../.."
if [ -f .env ]; then set -a; . ./.env; set +a; fi
CORE="http://localhost:${NAVA_CORE_PORT:-18080}"
bad=0
pass() { echo "PASS $*"; }
fail() { echo "FAIL $*"; bad=1; }
die() { echo "s60: $*" >&2; exit 2; }

echo "== setup"
curl -fsS -o /dev/null "$CORE/health/ready" || die "nava-core is not ready at $CORE: start a fresh stack first"
sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
make --no-print-directory console-browsers CONSOLE_BROWSERS=chromium >/dev/null || die "could not install Chromium"

echo "== AC1-AC5: console/e2e/category-stack.spec.ts"
if (cd console && CONSOLE_URL="$CORE" S60_EVIDENCE="$PWD/../docs/acceptance/S60/evidence" npx playwright test category-stack --project stack-chromium --reporter=list); then
	pass "AC1-AC5 browser"
else
	fail "AC1-AC5 browser: see the Playwright output above"
fi

echo "== AC5: the canary walk (CI-C5)"
if (cd console && npx vite build >/dev/null && npx vite build --mode canary >/dev/null && npx playwright test --project canary --workers=1 --reporter=list); then pass "canary walk green"; else fail "canary walk"; fi

[ "$bad" = 0 ] && echo "s60: PASS" || { echo "s60: FAIL"; exit 1; }
