#!/bin/sh
# S26 acceptance (TICK-838, PLAN-008 P8-33): one command from a clean state to the verdict. Story
# S26, TICK-803: another company's page shows our records through <nava-records> (ADR-007 D7-D9,
# D1 as amended by ADR-007-A1).
#
#   1. A fresh stack (volumes deleted) from this checkout's images, with
#      tools/compose.dev-origins.yaml on top (NAVA_ENV=dev on nava-core, so a tenant may allow
#      http://localhost:5174).
#   2. The kit fixture scripts/acceptance/embedding-tenants.sh --check: Kit A and Kit B, each with
#      an upstream login realm, an admin and an agent; each agent signs in with its pair.
#   3. tools/kit.mjs setup: the operator registers kit-host for http://localhost:5174, Kit A's
#      admin publishes loan_application, masks incident.description and enables kit-host, Kit B's
#      admin writes B's row disabled, kit-host tokens live 60 s. Writes host-config.json.
#   4. The widget's CDN build (the same file nava-core embeds), then Playwright WIDGET_E2E=kit in
#      Chromium, Firefox and WebKit: widget/e2e/kit/s26.spec.ts through examples/host-app/ on
#      http://localhost:5174. Screenshots and kit-log.txt go to the evidence folder.
#
# Usage, from the repository root (Git Bash or any POSIX shell), Docker up, Node.js 22 and Go:
#   sh docs/acceptance/S26/tools/run-kit.sh
# About 20 minutes on a cold Docker cache, most of it the image build. It deletes the project's
# volumes first. S26_SKIP_BUILD=1 reuses this checkout's images (same NAVA_IMAGE_TAG) and only
# recreates the stack. S26_EVIDENCE picks the evidence folder. Ports come from .env as compose
# reads them; the kit needs 5174 free.
set -eu
cd "$(dirname "$0")/../../../.."
if [ -f .env ]; then set -a; . ./.env; set +a; fi
COMPOSE_PROJECT_NAME=${COMPOSE_PROJECT_NAME:-nava-s26}
COMPOSE_PATH_SEPARATOR=:
COMPOSE_FILE=compose.yaml:docs/acceptance/S26/tools/compose.dev-origins.yaml
COMPOSE_PROFILES=${COMPOSE_PROFILES:-operator}
NAVA_IMAGE_TAG=${NAVA_IMAGE_TAG:-$(sh scripts/acceptance/image-tag.sh)}
export COMPOSE_PROJECT_NAME COMPOSE_PATH_SEPARATOR COMPOSE_FILE COMPOSE_PROFILES NAVA_IMAGE_TAG
EV=${S26_EVIDENCE:-docs/acceptance/S26/evidence}
T=docs/acceptance/S26/tools
WORK=.s26-kit
rm -rf "$EV" "$WORK"
mkdir -p "$EV" "$WORK"
START=$(date +%s)
step() { echo "s26: $* at $(date -u +%Y-%m-%dT%H:%M:%SZ) (+$(( $(date +%s) - START )) s)" | tee -a "$EV/timings.txt"; }

step "1. fresh stack (project $COMPOSE_PROJECT_NAME, images nava/*:$NAVA_IMAGE_TAG)"
make dev-ca
if [ "${S26_SKIP_BUILD:-}" = 1 ]; then
  MSYS_NO_PATHCONV=1 docker compose down -v
  MSYS_NO_PATHCONV=1 docker compose up -d --wait --no-build
  sh scripts/acceptance/check-images.sh
else
  MSYS_NO_PATHCONV=1 sh scripts/acceptance/fresh-stack.sh
fi
MSYS_NO_PATHCONV=1 docker compose exec -T nava-core env | grep -qx 'NAVA_ENV=dev' || { echo "s26: nava-core runs without NAVA_ENV=dev: the override file was not applied" >&2; exit 1; }
MSYS_NO_PATHCONV=1 sh docs/acceptance/guide/tools/tunnels.sh up

step "2. kit fixture tenants (embedding-tenants.sh --check)"
sh scripts/acceptance/embedding-tenants.sh --check > "$WORK/kit-tenants.jsonl" 2> "$EV/fixture.log"
grep -q 'Kit B: PASS' "$EV/fixture.log" || { echo "s26: the fixture's sign-in check did not pass; see $EV/fixture.log" >&2; exit 1; }
# Evidence copy without the dev-only passwords.
sed 's/"password":"[^"]*"/"password":"(dev-only, see the fixture)"/' "$WORK/kit-tenants.jsonl" > "$EV/kit-tenants.jsonl"

step "3. kit-host registered and enabled for Kit A, disabled for Kit B (kit.mjs setup)"
node "$T/kit.mjs" setup "$WORK/kit-tenants.jsonl" "$WORK"
cp "$WORK/host-config.json" "$WORK/setup.json" "$EV/"

step "4. Playwright in Chromium, Firefox and WebKit through the sample host"
( cd sdk/ts && npm ci --silent && npm run build --silent )
( cd widget && npm ci --silent && npm run build --silent && npx playwright install chromium firefox webkit )
set +e
( cd widget && WIDGET_E2E=kit HOST_CONFIG="../$WORK/host-config.json" S26_TENANTS="../$WORK/kit-tenants.jsonl" \
    S26_SETUP="../$WORK/setup.json" S26_EVIDENCE="../$EV" PLATFORM_URL="http://localhost:${NAVA_CORE_PORT:-18080}" \
    npx playwright test kit/s26 --reporter=list ) 2>&1 | tee "$EV/playwright.txt"
set -e
grep -Eq '^ +[0-9]+ passed' "$EV/playwright.txt" && ! grep -Eq '^ +[0-9]+ failed' "$EV/playwright.txt"
rc=$?

{
  echo "commit: $(git rev-parse HEAD)"
  echo "images: $NAVA_IMAGE_TAG"
  git status --porcelain --untracked-files=no | sed 's/^/modified: /'
  echo "manifest: $(curl -s "http://127.0.0.1:${NAVA_CORE_PORT:-18080}/embed/v1/manifest.json")"
  echo "playwright: $(cd widget && npx playwright --version)"
} > "$EV/build.txt"
step "done"
if [ "$rc" != 0 ]; then echo "s26: FAILED at $(git rev-parse HEAD); evidence in $EV" | tee "$EV/result.txt" >&2; exit 1; fi
echo "s26: PASS at $(git rev-parse HEAD); evidence in $EV" | tee "$EV/result.txt"
