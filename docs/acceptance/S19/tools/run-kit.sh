#!/bin/sh
# S19 acceptance (TICK-683, PLAN-006 P6-17): one command from a clean state to
# the verdict. Story S19, TICK-678 (ADR-005 §12 step 4): a ticket number
# carries the code of an enum field ({field:branch}), each code counts on its
# own, and no mask or edit can make a number show what a reader may not see.
#
#   1. A fresh stack (volumes deleted) from this checkout, profile `operator`
#      (the Temporal UI tunnel S19F.26 reads), seeded with
#      docs/acceptance/guide/tools/seed.sh, tunnels.sh up.
#      admin@tenant-b.test is added (S18 kit.mjs admin-b, one group sync).
#   2. kit.mjs setup: the type `visa` (prefix VISA, `branch` a required,
#      immutable enum) and its ACL in tenants A and B.
#   3. Bruno folder `S19 field numbers` (bruno/S19/): the five story criteria
#      and the isolation checks.
#   4. The counters, numbers, epochs and ACL versions from the database.
#
# S19_FORCE_FAIL=1 makes one extra Bangalore create before the first
# criterion-1 create, so the numbers are one off: the kit must then exit 1.
# Give it its own evidence folder:
# S19_EVIDENCE=docs/acceptance/S19/evidence/forced-failure.
#
# Usage, from the repository root (Git Bash or any POSIX shell), Docker up,
# Node.js 22:
#   sh docs/acceptance/S19/tools/run-kit.sh
# About 5 minutes once the images are built (the first build takes about 10
# more). It deletes the stack's volumes first (docker compose down -v).
# Ports and the project name come from .env.
set -eu
cd "$(dirname "$0")/../../../.."
MSYS_NO_PATHCONV=1
export MSYS_NO_PATHCONV
if [ -f .env ]; then set -a; . ./.env; set +a; fi
COMPOSE_PROJECT_NAME=${COMPOSE_PROJECT_NAME:-nava-s19}
export COMPOSE_PROJECT_NAME
NAVA_IMAGE_TAG=${NAVA_IMAGE_TAG:-s19}
export NAVA_IMAGE_TAG
COMPOSE_PROFILES=${COMPOSE_PROFILES:-operator}
export COMPOSE_PROFILES
EV=${S19_EVIDENCE:-docs/acceptance/S19/evidence}
A=00000000-0000-4000-8000-0000000000a1
B=00000000-0000-4000-8000-0000000000b1
mkdir -p "$EV"
# Only this run's files: evidence/forced-failure/ stays when the PASS run is
# repeated.
find "$EV" -maxdepth 1 -type f -delete
# The raw Bruno reports hold dev-only tokens: never leave them behind (TICK-627).
trap 'rm -f "$EV"/.bruno-*.json "$EV"/setup.env' EXIT
FAILED=
stamp() { date -u +%Y-%m-%dT%H:%M:%SZ; }

sql() {
  docker compose exec -T postgres sh -c \
    'PGPASSWORD=$(cat /run/pg_superuser_password) psql -X -U pgadmin -d nava -v ON_ERROR_STOP=1 -P footer=off "$@"' sh "$@"
}

if [ "${S19_KEEP_STACK:-}" != 1 ]; then
  echo "s19: 1. fresh stack from $(git rev-parse HEAD) ($(stamp))"
  make dev-ca
  docker compose down -v
  docker compose up -d --build --wait
  env -u MSYS_NO_PATHCONV sh docs/acceptance/guide/tools/seed.sh
  env -u MSYS_NO_PATHCONV sh docs/acceptance/guide/tools/tunnels.sh up
fi
node docs/acceptance/S18/tools/kit.mjs admin-b
docker compose run --rm --no-deps nava-groupsync --once
node docs/acceptance/S18/tools/kit.mjs me-b "$EV"

echo "s19: 2. the visa type in tenants A and B ($(stamp))"
node docs/acceptance/S19/tools/kit.mjs setup "$EV"
envs=""
while IFS='=' read -r k v; do [ -n "$k" ] && envs="$envs --env-var $k=$v"; done < "$EV/setup.env"

echo "s19: 3. Bruno folder S19 ($(stamp))"
# shellcheck disable=SC2086 # envs is a list of words, none with spaces
env -u MSYS_NO_PATHCONV sh docs/acceptance/guide/tools/api-test.sh S19   --env-var "keycloak_issuer_url=${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}"   --env-var "s19_force_fail=${S19_FORCE_FAIL:-0}" $envs > "$EV/run.log" 2>&1 || FAILED="$FAILED S19"
# The run log holds the request names, test results and console lines; no
# tokens (Bruno prints none). Shown here too.
tail -n 40 "$EV/run.log"
cp docs/acceptance/guide/reports/S19.json "$EV/.bruno-S19.json"

echo "s19: 4. database after the run ($(stamp))"
sql -c "SELECT c.tenant_id, d.key, c.scope_key, c.period_end, c.next
          FROM record_counters c JOIN entity_definitions d ON d.tenant_id = c.tenant_id AND d.id = c.entity_definition_id
         WHERE d.key = 'visa' ORDER BY c.tenant_id, c.scope_key" < /dev/null | tee "$EV/counters-after-run.txt"
sql -c "SELECT r.tenant_id, r.number, r.data->>'branch' AS branch, r.version, r.created_at
          FROM records r JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id
         WHERE d.key = 'visa' ORDER BY r.tenant_id, r.created_at" < /dev/null | tee "$EV/numbers-after-run.txt"
sql -c "SELECT d.tenant_id, v.version, v.number_format_id IS NOT NULL AS has_format, v.number_format_version, v.compat
          FROM entity_definition_versions v JOIN entity_definitions d ON d.tenant_id = v.tenant_id AND d.id = v.definition_id
         WHERE d.key = 'visa' ORDER BY d.tenant_id, v.version" < /dev/null | tee "$EV/visa-versions.txt" || true
sql -c "SELECT d.tenant_id, a.version, jsonb_array_length(coalesce(a.masks, '[]'::jsonb)) AS masks
          FROM acl_versions a JOIN entity_definitions d ON d.tenant_id = a.tenant_id AND d.id = a.entity_definition_id
         WHERE d.key = 'visa' ORDER BY d.tenant_id, a.version" < /dev/null | tee "$EV/visa-acl-versions.txt" || true
# Criterion 1 in the database: tenant A's Bangalore and Delhi counters are two
# rows of their own (scope key per code and month), both at next = 3 or more.
n=$(sql -Atc "SELECT count(DISTINCT c.scope_key) FROM record_counters c JOIN entity_definitions d ON d.tenant_id = c.tenant_id AND d.id = c.entity_definition_id
              WHERE d.key = 'visa' AND c.tenant_id = '$A' AND c.scope_key <> ''" < /dev/null | tr -d '\r ')
echo "tenant A visa counter rows with a scope key: $n" | tee -a "$EV/counters-after-run.txt"
[ "${n:-0}" -ge 2 ] || { echo "s19: AC1 FAILED: tenant A has fewer than two scoped visa counters" >&2; FAILED="$FAILED AC1-db"; }
# Criterion 3: no stored branch changed or was removed. In every tenant, each
# visa record whose number carries a code still holds that code's branch (a
# removed branch is NULL, which IS DISTINCT FROM counts).
bad=$(sql -Atc "SELECT count(*) FROM records r JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id
                WHERE d.key = 'visa' AND r.number LIKE 'VISA/%'
                  AND split_part(r.number, '/', 2) IS DISTINCT FROM CASE r.data->>'branch' WHEN 'bangalore' THEN 'BLR' WHEN 'delhi' THEN 'DEL' WHEN 'chennai' THEN 'MAA' END" < /dev/null | tr -d '\r ')
echo "records whose number code differs from their branch: $bad" | tee -a "$EV/numbers-after-run.txt"
[ "$bad" = 0 ] || { echo "s19: AC3 FAILED: a branch no longer matches its number" >&2; FAILED="$FAILED AC3-db"; }
docker compose logs --no-log-prefix nava-worker 2>/dev/null | grep -E 'update_record rejected|WorkflowRejected' | tail -n 20 > "$EV/worker-rejections.txt" || true

node docs/acceptance/S15/tools/evidence.mjs "$EV" || FAILED="$FAILED evidence"
{ git rev-parse HEAD; git status --porcelain --untracked-files=no | sed 's/^/modified: /'; } > "$EV/build.txt"
docker compose images --format '{{.Repository}}:{{.Tag}} {{.ID}}' 2>/dev/null | grep '^nava/' | sort -u >> "$EV/build.txt" || true
if [ -n "$FAILED" ]; then echo "s19: FAILED:$FAILED at $(git rev-parse HEAD); evidence in $EV ($(stamp))" | tee "$EV/result.txt" >&2; exit 1; fi
echo "s19: PASS at $(git rev-parse HEAD); evidence in $EV ($(stamp))" | tee "$EV/result.txt"
