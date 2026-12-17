#!/bin/sh
# S53 acceptance kit (TICK-1422): the story's five steps, on a fresh stack.
# See docs/acceptance/S53/README.md.
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh):
#   sh docs/acceptance/S53/run-kit.sh | tee docs/acceptance/S53/fresh-stack-run.txt
# Exit 0 only when every request and check passes. Run it once per fresh stack:
# the steps publish access versions that a second run would find already there.
set -eu
cd "$(dirname "$0")/../../.."
if [ -f .env ]; then set -a; . ./.env; set +a; fi

echo "s53: seed tenants (acme = tenant A)"
sh docs/acceptance/guide/tools/seed.sh >/dev/null
echo "s53: Bob, HR, Contractors"
node docs/acceptance/S53/tools/setup.mjs users
MSYS_NO_PATHCONV=1 docker compose run --rm --no-deps nava-groupsync --once >/dev/null
node docs/acceptance/S53/tools/setup.mjs data

echo "s53: the five steps (Bruno)"
bru=$(sh tools/bruno/install.sh)
cd docs/acceptance/S53/bruno
node "$bru" run steps --env local --sandbox developer --reporter-skip-headers Authorization \
  --env-var core_url="http://127.0.0.1:${NAVA_CORE_PORT:-18080}" \
  --env-var keycloak_url="http://127.0.0.1:${KEYCLOAK_PORT:-18081}"
echo "s53: PASS"
