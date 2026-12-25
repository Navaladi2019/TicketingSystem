#!/bin/sh
# S70 acceptance kit (TICK-1505, TICK-1538): outside users on their tenant's support page, on a fresh stack with
# tenants A and B. See docs/acceptance/S70/README.md.
#
# Usage, from the repository root:
#   export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
#   export COMPOSE_PATH_SEPARATOR=: COMPOSE_FILE=compose.yaml:deploy/compose/compose.portal.yaml
#   sh scripts/acceptance/fresh-stack.sh
#   sh scripts/acceptance/s70.sh | tee docs/acceptance/S70/fresh-stack-run.txt
# Exit 0 only when every check passes; 2 when a setup step fails. It runs once per fresh stack.
set -eu
cd "$(dirname "$0")/../.."
if [ -f .env ]; then set -a; . ./.env; set +a; fi
bad=0
die() { echo "s70: $*" >&2; exit 2; }
curl -fsS "http://127.0.0.1:${NAVA_MAIL_PORT:-18084}/messages" >/dev/null || die "no mail catcher: start the stack with deploy/compose/compose.portal.yaml"
sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
# seed.sh gives tenant B an admins group with nobody in it.
node docs/acceptance/S18/tools/kit.mjs admin-b || die "could not add admin@tenant-b.test"
docker compose run --rm --no-deps nava-groupsync --once >/dev/null || die "group sync failed"
BRU=$(sh tools/bruno/install.sh) || die "no Bruno CLI"

echo "== the five steps through the API (docs/acceptance/S70/bruno)"
(cd docs/acceptance/S70/bruno && node "$BRU" run -r --env local --sandbox developer --disable-cookies --reporter-skip-headers Authorization Cookie \
	--env-var "core_url=http://127.0.0.1:${NAVA_CORE_PORT:-18080}" --env-var "keycloak_url=http://127.0.0.1:${KEYCLOAK_PORT:-18081}" \
	--env-var "onboard_url=http://127.0.0.1:${NAVA_OPERATOR_PORT:-18082}" --env-var "portal_url=http://127.0.0.1:${NAVA_PORTAL_PORT:-18083}" \
	--env-var "portal_port=${NAVA_PORTAL_PORT:-18083}" --env-var "mail_url=http://127.0.0.1:${NAVA_MAIL_PORT:-18084}") || bad=1

echo "== the five steps in a real browser (portal/e2e/stack.spec.ts)"
(cd portal && S70_CORE_URL="http://127.0.0.1:${NAVA_CORE_PORT:-18080}" S70_KEYCLOAK_URL="http://127.0.0.1:${KEYCLOAK_PORT:-18081}" \
	S70_ONBOARD_URL="http://127.0.0.1:${NAVA_OPERATOR_PORT:-18082}" S70_MAIL_URL="http://127.0.0.1:${NAVA_MAIL_PORT:-18084}" \
	S70_PORTAL_PORT="${NAVA_PORTAL_PORT:-18083}" S70_EVIDENCE=../docs/acceptance/S70/evidence npx playwright test --project stack --trace retain-on-failure) || bad=1

[ "$bad" = 0 ] && { echo "s70: PASS"; exit 0; }
echo "s70: FAIL"
exit 1
