#!/bin/sh
# S71 acceptance kit (TICK-1506, TICK-1641): sign-in through a customer's company, on a fresh stack with tenants
# A and B and the stand-in company login. See docs/acceptance/S71/README.md.
#
# Usage, from the repository root:
#   export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
#   export COMPOSE_PATH_SEPARATOR=: COMPOSE_FILE=compose.yaml:deploy/compose/compose.portal.yaml
#   sh scripts/acceptance/fresh-stack.sh
#   sh scripts/acceptance/s71.sh | tee docs/acceptance/S71/fresh-stack-run.txt
# Exit 0 only when every check passes; 2 when a setup step fails.
set -eu
cd "$(dirname "$0")/../.."
if [ -f .env ]; then set -a; . ./.env; set +a; fi
bad=0
die() { echo "s71: $*" >&2; exit 2; }
curl -fsS "http://127.0.0.1:${NAVA_MAIL_PORT:-18084}/messages" >/dev/null || die "no mail catcher: start the stack with deploy/compose/compose.portal.yaml"
sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
# seed.sh gives tenant B an admins group with nobody in it.
node docs/acceptance/S18/tools/kit.mjs admin-b || die "could not add admin@tenant-b.test"
docker compose run --rm --no-deps nava-groupsync --once >/dev/null || die "group sync failed"
# WebKit's path runs on the built page.
npm run build -w @nava/portal >/dev/null || die "the portal does not build"

export S71_CORE_URL="http://127.0.0.1:${NAVA_CORE_PORT:-18080}" S71_KEYCLOAK_URL="http://localhost:${KEYCLOAK_PORT:-18081}" \
	S71_ONBOARD_URL="http://127.0.0.1:${NAVA_OPERATOR_PORT:-18082}" S71_MAIL_URL="http://127.0.0.1:${NAVA_MAIL_PORT:-18084}" \
	S71_PORTAL_PORT="${NAVA_PORTAL_PORT:-18083}" S71_EVIDENCE=../docs/acceptance/S71/evidence

echo "== the story through the API and in a browser, and the whole path (portal/e2e/company.spec.ts)"
(cd portal && npx playwright test --project s71-chromium --project s71-firefox --trace retain-on-failure) || bad=1

echo "== WebKit's whole path, on the built page with a fake company (portal/e2e/company-path.spec.ts)"
(cd portal && npx playwright test --project built-webkit --trace retain-on-failure --output test-results/webkit) || bad=1

echo "== the 15 states at desktop and 320 px, saved for the design review (portal/e2e/company-screens.spec.ts)"
(cd portal && npx playwright test --project s71-screens --output test-results/screens) || bad=1

[ "$bad" = 0 ] && { echo "s71: PASS"; exit 0; }
echo "s71: FAIL"
exit 1
