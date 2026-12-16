#!/bin/sh
# S60 acceptance step 6 (TICK-1456): the embedded create form follows the category, on the S26 sample host page, in
# Chromium, Firefox and WebKit. See docs/acceptance/S60/README.md.
#
#   1. nava-core is recreated with docs/acceptance/S26/tools/compose.dev-origins.yaml (NAVA_ENV=dev, so a tenant may allow
#      http://localhost:5174; S26's README lists everything that flag changes). Same images, same data
#   2. the S26 tenants (Kit A, Kit B) and host app registration: embedding-tenants.sh, then kit.mjs setup
#   3. kit.mjs category: the S60 type on Kit A, and a copy where the agent may read Category but not set it
#   4. widget/e2e/kit/s60.spec.ts through examples/host-app; screenshots into docs/acceptance/S60/evidence
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh), once per fresh stack
# (kit.mjs setup), port 5174 free:
#   sh scripts/acceptance/s60-widget.sh | tee docs/acceptance/S60/widget-run.txt
# Run it after s60.sh. Exit 0 only when every check passes; 2 when a setup step fails.
set -eu
cd "$(dirname "$0")/../.."
if [ -f .env ]; then set -a; . ./.env; set +a; fi
# The running stack's own tag: s60.sh's screenshots are new files, so image-tag.sh would now answer "-dirty".
NAVA_IMAGE_TAG=$(docker inspect --format '{{.Config.Image}}' "${COMPOSE_PROJECT_NAME:-nava}-nava-core-1" | sed 's/.*://') || { echo "s60-widget: no nava-core container: start a fresh stack first" >&2; exit 2; }
NAVA_CATEGORIES_ENABLED=${NAVA_CATEGORIES_ENABLED:-true}
COMPOSE_PATH_SEPARATOR=:
COMPOSE_FILE=compose.yaml:docs/acceptance/S26/tools/compose.dev-origins.yaml
export NAVA_IMAGE_TAG NAVA_CATEGORIES_ENABLED COMPOSE_PATH_SEPARATOR COMPOSE_FILE
CORE="http://localhost:${NAVA_CORE_PORT:-18080}"
T=docs/acceptance/S26/tools
WORK=.s26-kit
die() { echo "s60-widget: $*" >&2; exit 2; }
trap 'sh docs/acceptance/guide/tools/tunnels.sh down >/dev/null 2>&1 || true' EXIT

echo "== setup"
rm -rf "$WORK"
mkdir -p "$WORK"
MSYS_NO_PATHCONV=1 docker compose up -d --wait --no-build --no-deps nava-core || die "could not recreate nava-core with the dev-origins file"
MSYS_NO_PATHCONV=1 docker compose exec -T nava-core env | grep -qx 'NAVA_ENV=dev' || die "nava-core runs without NAVA_ENV=dev"
sh scripts/acceptance/check-images.sh || die "a container runs another image"
MSYS_NO_PATHCONV=1 sh docs/acceptance/guide/tools/tunnels.sh up || die "tunnels.sh failed"
sh scripts/acceptance/embedding-tenants.sh --check >"$WORK/kit-tenants.jsonl" || die "embedding-tenants.sh failed"
node "$T/kit.mjs" setup "$WORK/kit-tenants.jsonl" "$WORK" || die "kit.mjs setup failed"
node --experimental-strip-types --no-warnings "$T/kit.mjs" category "$WORK/kit-tenants.jsonl" "$WORK" || die "kit.mjs category failed"
(cd widget && npx playwright install chromium firefox webkit >/dev/null) || die "could not install the browsers"

echo "== AC6: widget/e2e/kit/s60.spec.ts at $(git rev-parse HEAD)"
if (cd widget && WIDGET_E2E=kit HOST_CONFIG="../$WORK/host-config.json" S26_TENANTS="../$WORK/kit-tenants.jsonl" \
	S60_EVIDENCE="../docs/acceptance/S60/evidence" PLATFORM_URL="$CORE" npx playwright test kit/s60 --reporter=list); then
	echo "PASS AC6 embedded form"
	echo "s60-widget: PASS"
else
	echo "FAIL AC6 embedded form: see the Playwright output above"
	echo "s60-widget: FAIL"
	exit 1
fi
