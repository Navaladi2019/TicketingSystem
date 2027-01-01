#!/bin/sh
# S72 acceptance kit (TICK-1507, TICK-1728): guests raise one ticket without an email address, on a fresh stack with
# tenants A and B. See docs/acceptance/S72/README.md.
#
# Usage, from the repository root:
#   export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
#   export COMPOSE_PATH_SEPARATOR=: COMPOSE_FILE=compose.yaml:deploy/compose/compose.portal.yaml
#   sh scripts/acceptance/fresh-stack.sh
#   sh scripts/acceptance/s72.sh | tee docs/acceptance/S72/fresh-stack-run.txt
# Exit 0 only when every check passes; 2 when a setup step fails.
set -eu
cd "$(dirname "$0")/../.."
if [ -f .env ]; then set -a; . ./.env; set +a; fi
bad=0
die() { echo "s72: $*" >&2; exit 2; }
curl -fsS "http://127.0.0.1:${NAVA_MAIL_PORT:-18084}/messages" >/dev/null || die "no mail catcher: start the stack with deploy/compose/compose.portal.yaml"
sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
# seed.sh gives tenant B an admins group with nobody in it.
node docs/acceptance/S18/tools/kit.mjs admin-b || die "could not add admin@tenant-b.test"
docker compose run --rm --no-deps nava-groupsync --once >/dev/null || die "group sync failed"

CORE="http://127.0.0.1:${NAVA_CORE_PORT:-18080}" KEYCLOAK="http://localhost:${KEYCLOAK_PORT:-18081}"
ONBOARD="http://127.0.0.1:${NAVA_OPERATOR_PORT:-18082}" MAIL="http://127.0.0.1:${NAVA_MAIL_PORT:-18084}" PORTAL="${NAVA_PORTAL_PORT:-18083}"
export S70_CORE_URL="$CORE" S70_KEYCLOAK_URL="$KEYCLOAK" S70_ONBOARD_URL="$ONBOARD" S70_MAIL_URL="$MAIL" S70_PORTAL_PORT="$PORTAL"
export S71_CORE_URL="$CORE" S71_KEYCLOAK_URL="$KEYCLOAK" S71_ONBOARD_URL="$ONBOARD" S71_MAIL_URL="$MAIL" S71_PORTAL_PORT="$PORTAL"
export S72_CORE_URL="$CORE" S72_CONSOLE_URL="http://localhost:${NAVA_CORE_PORT:-18080}" S72_EVIDENCE=../docs/acceptance/S72/evidence

echo "== the API's refusals (docs/acceptance/guide/bruno/S72)"
sh docs/acceptance/guide/tools/api-test.sh S72 || bad=1

# Lookups are limited to 10 an hour from one network, counted in nava-portal's memory: each run starts from none.
fresh_limits() {
	docker compose restart nava-portal >/dev/null 2>&1 || die "nava-portal did not restart"
	docker compose up -d --wait --no-build nava-portal >/dev/null 2>&1 || die "nava-portal is not healthy"
}
for browser in chromium firefox; do
	echo "== the four points, $browser (portal/e2e/guest-kit.spec.ts)"
	fresh_limits
	(cd portal && npx playwright test --project "s72-kit-$browser" --trace retain-on-failure --output "test-results/kit-$browser") || bad=1
	echo "== the guest path, $browser (portal/e2e/guest.spec.ts)"
	fresh_limits
	(cd portal && npx playwright test --project "s72-$browser" --trace retain-on-failure --output "test-results/path-$browser") || bad=1
done

[ "$bad" = 0 ] && { echo "s72: PASS"; exit 0; }
echo "s72: FAIL"
exit 1
