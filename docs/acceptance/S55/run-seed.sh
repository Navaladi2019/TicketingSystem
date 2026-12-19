#!/bin/sh
# S55 acceptance kit (TICK-1429): the seed for the browser journeys. See docs/acceptance/S55/README.md.
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh):
#   sh docs/acceptance/S55/run-seed.sh
# Run it once per fresh stack, then: cd console && npx playwright test --project s55-kit
set -eu
cd "$(dirname "$0")/../../.."
if [ -f .env ]; then set -a; . ./.env; set +a; fi

echo "s55: seed tenants (acme = tenant A)"
sh docs/acceptance/guide/tools/seed.sh >/dev/null
echo "s55: Bob, HR, Contractors (the S53 setup)"
node docs/acceptance/S53/tools/setup.mjs users
MSYS_NO_PATHCONV=1 docker compose run --rm --no-deps nava-groupsync --once >/dev/null
node docs/acceptance/S53/tools/setup.mjs data
echo "s55: the canary ticket and the salary mask"
node docs/acceptance/S55/tools/seed.mjs
echo "s55: seeded"
