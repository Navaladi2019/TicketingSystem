#!/bin/sh
# S51 acceptance kit (TICK-1409; story TICK-1400): from a clean state to the sample site, for a person to try.
#
#   1. A fresh stack (volumes deleted) from this checkout's images, with the S26 override
#      docs/acceptance/S26/tools/compose.dev-origins.yaml on top (NAVA_ENV=dev on nava-core, so tenant acme may allow
#      http://localhost:5174 as an origin). It checks that nava-core really runs with it.
#   2. The seeded tenants (docs/acceptance/guide/tools/seed.sh: acme = tenant A, globex = tenant B) and the local
#      port forwards (tunnels.sh up: the operator API on 127.0.0.1:18082).
#   3. tools/setup.mjs: registers s51-host, enables it in acme, creates the requester's open incident (with a work
#      note) and resolved incident and someone else's incident, checks them, writes .s51-kit/config.json.
#   4. Builds the SDK, the widget and the four framework hosts (npm run s1:build).
#   5. Starts the sample site on http://localhost:5174 in the foreground (Ctrl-C stops it; the stack keeps running).
#
# Usage, from the repository root (Git Bash or any POSIX shell), Docker up, Node.js 22, Go, port 5174 free:
#   sh docs/acceptance/S51/tools/run-kit.sh
# S51_SKIP_BUILD=1 reuses this checkout's images (same NAVA_IMAGE_TAG) and only recreates the stack.
set -eu
cd "$(dirname "$0")/../../../.."
if [ -f .env ]; then set -a; . ./.env; set +a; fi
COMPOSE_PROJECT_NAME=${COMPOSE_PROJECT_NAME:-nava-s51}
COMPOSE_PATH_SEPARATOR=:
COMPOSE_FILE=compose.yaml:docs/acceptance/S26/tools/compose.dev-origins.yaml
COMPOSE_PROFILES=${COMPOSE_PROFILES:-operator}
NAVA_IMAGE_TAG=${NAVA_IMAGE_TAG:-$(sh scripts/acceptance/image-tag.sh)}
export COMPOSE_PROJECT_NAME COMPOSE_PATH_SEPARATOR COMPOSE_FILE COMPOSE_PROFILES NAVA_IMAGE_TAG
step() { echo "s51: $* at $(date -u +%Y-%m-%dT%H:%M:%SZ)"; }

step "1. fresh stack (project $COMPOSE_PROJECT_NAME, images nava/*:$NAVA_IMAGE_TAG)"
make dev-ca
if [ "${S51_SKIP_BUILD:-}" = 1 ]; then
  MSYS_NO_PATHCONV=1 docker compose down -v
  MSYS_NO_PATHCONV=1 docker compose up -d --wait --no-build
  sh scripts/acceptance/check-images.sh
else
  MSYS_NO_PATHCONV=1 sh scripts/acceptance/fresh-stack.sh
fi
MSYS_NO_PATHCONV=1 docker compose exec -T nava-core env | grep -qx 'NAVA_ENV=dev' || { echo "s51: nava-core runs without NAVA_ENV=dev: the override file was not applied" >&2; exit 1; }

step "2. seeded tenants acme and globex, local port forwards"
sh docs/acceptance/guide/tools/seed.sh
MSYS_NO_PATHCONV=1 sh docs/acceptance/guide/tools/tunnels.sh up

step "3. s51-host registered and enabled in acme, test data (setup.mjs)"
node docs/acceptance/S51/tools/setup.mjs .s51-kit

step "4. SDK, widget and the four framework hosts"
npm ci --silent
npm run build --silent -w sdk/ts
npm run s1:build -w widget

step "5. the sample site"
echo "s51: open http://localhost:5174 and sign in as requester-emea@tenant-a.test / dev-only-requester-emea"
exec env PLATFORM_URL="http://localhost:${NAVA_CORE_PORT:-18080}" CONFIG=.s51-kit/config.json node docs/acceptance/S51/site/server.mjs
