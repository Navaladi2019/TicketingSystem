#!/bin/sh
# S12 acceptance (TICK-907, PLAN-003 P3-54): one command from a clean state to
# the verdict. Story S12, TICK-338: an agent comments and writes a work note,
# the requester sees the comment but never the note (list, by id, history),
# two linked incidents each show the link, each action is in the history once,
# and tenant B gets the made-up id's 404 for tenant A's comments.
#
#   1. A fresh stack (volumes deleted) from this checkout, seeded with
#      docs/acceptance/guide/tools/seed.sh (tenants A and B, the default
#      incident ACL with the `internal` op on default-service-desk and
#      default-admins).
#   2. Bruno folder "S12 comments" (docs/acceptance/guide/bruno/S12/),
#      S12.1 to S12.52.
#   3. tools/verify.sql: the database behind criteria 1, 3 and 4 for this
#      run's incidents.
#
# Usage, from the repository root (Git Bash or any POSIX shell), Docker up,
# Node.js 22:
#   sh docs/acceptance/S12/tools/run-kit.sh
# It deletes the stack's volumes first (docker compose down -v).
# S12_KEEP_STACK=1 skips step 1 on a stack that is up and seeded (the
# s12_comments stack case runs it that way in CI).
set -eu
cd "$(dirname "$0")/../../../.."
MSYS_NO_PATHCONV=1
export MSYS_NO_PATHCONV
# The stack case exports the CI stack's project; .env must not replace it.
keep_project=${COMPOSE_PROJECT_NAME:-}
if [ -f .env ]; then set -a; . ./.env; set +a; fi
if [ "${S12_KEEP_STACK:-}" = 1 ] && [ -n "$keep_project" ]; then
  COMPOSE_PROJECT_NAME=$keep_project
  export COMPOSE_PROJECT_NAME
fi
if [ "${S12_KEEP_STACK:-}" != 1 ]; then
  COMPOSE_PROJECT_NAME=${COMPOSE_PROJECT_NAME:-nava-s12}
  NAVA_IMAGE_TAG=${NAVA_IMAGE_TAG:-s12}
  export COMPOSE_PROJECT_NAME NAVA_IMAGE_TAG
fi
EV=docs/acceptance/S12/evidence
T=docs/acceptance/S12/tools
mkdir -p "$EV"
find "$EV" -maxdepth 1 -type f ! -name '*.png' -delete
# The raw Bruno reports hold dev-only tokens: never leave them behind (TICK-627).
trap 'rm -f "$EV"/.bruno-*.json' EXIT
FAILED=
stamp() { date -u +%Y-%m-%dT%H:%M:%SZ; }

psqlf() {
  docker compose exec -T postgres sh -c \
    'PGPASSWORD=$(cat /run/pg_superuser_password) psql -X -U pgadmin -d nava -v ON_ERROR_STOP=1 "$@"' sh "$@"
}

if [ "${S12_KEEP_STACK:-}" != 1 ]; then
  echo "s12: 1. fresh stack from $(git rev-parse HEAD) ($(stamp))"
  make dev-ca
  docker compose down -v
  docker compose up -d --build --wait
  env -u MSYS_NO_PATHCONV sh docs/acceptance/guide/tools/seed.sh
fi

run=$(od -An -N4 -tx1 /dev/urandom | tr -d ' \n')
echo "s12: 2. Bruno folder S12 comments, run $run ($(stamp))"
env -u MSYS_NO_PATHCONV sh docs/acceptance/guide/tools/api-test.sh S12 \
  --env-var "s12_run_id=$run" \
  --env-var "keycloak_issuer_url=${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}" || FAILED="$FAILED S12"
cp docs/acceptance/guide/reports/S12.json "$EV/.bruno-S12.json" 2>/dev/null || true

echo "s12: 3. the database behind criteria 1, 3 and 4 ($(stamp))"
psqlf -v run="S12 $run " < "$T/verify.sql" | tee "$EV/verify.txt" || FAILED="$FAILED verify-sql"
if grep '^check|' "$EV/verify.txt" | grep -qv '|ok$' || ! grep -q '^check|' "$EV/verify.txt"; then
  echo "s12: verify FAILED" >&2
  FAILED="$FAILED verify"
fi

node docs/acceptance/S15/tools/evidence.mjs "$EV" || true
{ git rev-parse HEAD; git status --porcelain --untracked-files=no | sed 's/^/modified: /'; } > "$EV/build.txt"
docker compose images --format '{{.Repository}}:{{.Tag}} {{.ID}}' 2>/dev/null | grep '^nava/' | sort -u >> "$EV/build.txt" || true
if [ -n "$FAILED" ]; then echo "s12: FAILED:$FAILED at $(git rev-parse HEAD); evidence in $EV ($(stamp))" | tee "$EV/result.txt" >&2; exit 1; fi
echo "s12: PASS at $(git rev-parse HEAD); evidence in $EV ($(stamp))" | tee "$EV/result.txt"
