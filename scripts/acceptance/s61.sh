#!/bin/sh
# S61 acceptance kit (TICK-1472): a tenant admin sets up, requires, retires and locks category fields in the console's
# Categories tab, on a fresh stack. See docs/acceptance/S61/README.md.
#
#   setup    seed both tenants; console/e2e/category-admin-stack.spec.ts creates its own ticket types
#   1-4,6,7  the story's steps in Chromium, by keyboard, with the HAR, storage and axe guards; screenshots into
#            docs/acceptance/S61/evidence
#   isolation  tenant B's administrator (made as S49's kit makes one) gets 404 for the type and cannot publish to it
#   5        nava-core restarted with NAVA_CATEGORIES_ENABLED=false, the step-5 test; after the refusal the test restarts it
#            with categories on and presses Publish again, with no edit or reload (TICK-1473)
#   canary   the CI-C5 canary walk, the Categories tab included (console `canary` project; stub stack), one worker
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh) whose nava-core embeds this
# branch's console, and the NAVA_IMAGE_TAG it was started with still exported:
#   sh scripts/acceptance/s61.sh | tee docs/acceptance/S61/fresh-stack-run.txt
# Exit 0 only when every check passes; 2 when a setup step fails. The script can run twice.
set -eu
cd "$(dirname "$0")/../.."
if [ -f .env ]; then set -a; . ./.env; set +a; fi
CORE="http://localhost:${NAVA_CORE_PORT:-18080}"
bad=0
pass() { echo "PASS $*"; }
fail() { echo "FAIL $*"; bad=1; }
die() { echo "s61: $*" >&2; exit 2; }

# Not recomputed here: the evidence this run writes would change the tag (image-tag.sh hashes untracked files).
[ -n "${NAVA_IMAGE_TAG:-}" ] || die "export the NAVA_IMAGE_TAG the stack was started with"
export NAVA_IMAGE_TAG

# Recreates nava-core only, with the category switch on or off.
categories() {
	NAVA_CATEGORIES_ENABLED=$1 docker compose up -d --wait --no-build nava-core >/dev/null 2>&1 || die "could not restart nava-core with NAVA_CATEGORIES_ENABLED=$1"
}

journey() {
	(cd console && CONSOLE_URL="$CORE" S61_TENANT_B_ADMIN=1 S61_EVIDENCE="$PWD/../docs/acceptance/S61/evidence" S61_CATEGORIES_OFF="$1" \
		npx playwright test category-admin-stack --project stack-chromium --reporter=list)
}

echo "== setup"
curl -fsS -o /dev/null "$CORE/health/ready" || die "nava-core is not ready at $CORE: start a fresh stack first"
sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
make --no-print-directory console-browsers CONSOLE_BROWSERS=chromium >/dev/null || die "could not install Chromium"
categories true
node docs/acceptance/S18/tools/kit.mjs admin-b >/dev/null || die "seeding admin@tenant-b.test failed"
docker compose run --rm --no-deps nava-groupsync --once >/dev/null 2>&1 || die "one group sync cycle failed"

echo "== steps 1-4, 6, 7 and isolation: console/e2e/category-admin-stack.spec.ts"
if journey 0; then pass "steps 1-4, 6, 7 and isolation"; else fail "steps 1-4, 6, 7 and isolation: see the Playwright output above"; fi

echo "== step 5: NAVA_CATEGORIES_ENABLED=false"
trap 'NAVA_CATEGORIES_ENABLED=true docker compose up -d --no-build nava-core >/dev/null 2>&1 || true' EXIT
categories false
if journey 1; then pass "step 5 (categories off, then on: the same Publish works)"; else fail "step 5: see the Playwright output above"; fi
categories true
echo "categories on again"

echo "== the canary walk (CI-C5)"
if (cd console && npx vite build >/dev/null && npx vite build --mode canary >/dev/null && npx playwright test --project canary --workers=1 --reporter=list); then pass "canary walk green"; else fail "canary walk"; fi

[ "$bad" = 0 ] && echo "s61: PASS" || { echo "s61: FAIL"; exit 1; }
