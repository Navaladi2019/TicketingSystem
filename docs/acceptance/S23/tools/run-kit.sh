#!/bin/sh
# S23 acceptance (TICK-819, PLAN-008 P8-14): one command from a clean state to
# the verdict. Story S23, TICK-802: a tenant admin lets a registered host app
# call the API from its own web origin (ADR-007 D1, D2, D3, D5, D6, D13,
# amended by ADR-007-A1).
#
#   1. A fresh stack (volumes deleted) on the build the story branch was cut
#      from, PRE_REF (default 28edf3f5: `main` before any S23 commit), from the
#      sibling worktree ../s23-pre. Every audit entry it writes is envelope v1.
#   2. On that build, the kit fixture (scripts/acceptance/embedding-tenants.sh)
#      onboards Kit A and Kit B: their onboarding writes the tenants' first
#      audit entries, which stay v1 after the upgrade (AC4's mixed chain).
#   3. The same stack (same volumes and project) is upgraded to this checkout:
#      the migrate service applies S23's migrations, and tools/realm-upgrade/realm-upgrade.mjs
#      (the shipped step, TICK-1277) applies S23's realm-nava.json delta to the existing realm (Keycloak
#      imports the file only into a new realm). The fixture runs again
#      with --check: it creates nothing, prints the same two lines, and signs
#      each agent in with the pair.
#   4. The operator registers kit-host (tools/kit.mjs register). Exactly one
#      platform_audit_log row (create, embedding_client_registry, kit-host,
#      operator:<sub>), read as nava_onboard, and no new row in either kit
#      tenant's audit_log (ADR-004-A3 PA-5, D-A3-6).
#   5. Bruno folder "S23 embedding gate" (bruno/S23/): the five criteria as
#      the operator and the Kit A / Kit B admins and agents. S23.38 writes
#      tenant A's audit export to the evidence folder.
#   6. The offline verifier (nava audit verify) on that export: exit 0.
#   7. The database after the run: both embedding_client rows, the kit-host
#      audit rows, still one platform_audit_log row.
#
# Usage, from the repository root (Git Bash or any POSIX shell), Docker up,
# Node.js 22 and Go:
#   sh docs/acceptance/S23/tools/run-kit.sh
# About 25 minutes, most of it two image builds. It deletes the stack's
# volumes first (docker compose down -v). Ports and the project name come
# from .env, as compose reads them. S23_EVIDENCE picks the evidence folder.
# S23_KEEP_PRE=1 skips step 1's rebuild on a pre-S23 stack that is up and
# untouched since its fresh start (a rerun after a failed step 2).
set -eu
cd "$(dirname "$0")/../../../.."
ROOT=$(pwd)
MSYS_NO_PATHCONV=1
export MSYS_NO_PATHCONV
if [ -f .env ]; then set -a; . ./.env; set +a; fi
PRE_REF=${PRE_REF:-28edf3f5}
COMPOSE_PROJECT_NAME=${COMPOSE_PROJECT_NAME:-nava-s23}
export COMPOSE_PROJECT_NAME
COMPOSE_PROFILES=${COMPOSE_PROFILES:-operator}
export COMPOSE_PROFILES
PRE="$ROOT/../s23-pre"
EV=${S23_EVIDENCE:-docs/acceptance/S23/evidence}
T=docs/acceptance/S23/tools
rm -rf "$EV"
mkdir -p "$EV"
# The raw Bruno report holds dev-only tokens: never leave it behind (TICK-627).
trap 'rm -f "$EV"/.bruno-*.json' EXIT
FAILED=
START=$(date +%s)
stamp() { echo "$(date -u +%Y-%m-%dT%H:%M:%SZ) (+$(( $(date +%s) - START )) s)"; }
step() { echo "s23: $* at $(stamp)" | tee -a "$EV/timings.txt"; }
fail() { echo "s23: FAILED: $*" >&2; FAILED="$FAILED $1"; }

sql() {
  docker compose exec -T postgres sh -c \
    'PGPASSWORD=$(cat /run/pg_superuser_password) psql -X -U pgadmin -d nava -v ON_ERROR_STOP=1 -P footer=off "$@"' sh "$@"
}
# As nava_onboard, the only role platform_audit_log's policies admit.
sql_onboard() {
  docker compose exec -T -e PGPASSWORD="${NAVA_ONBOARD_DB_PASSWORD:-dev-only-onboard}" postgres \
    psql -X -h 127.0.0.1 -U nava_onboard -d nava -v ON_ERROR_STOP=1 -P footer=off "$@"
}
tenant_rows() {
  sql -Atc "SELECT count(*) FROM audit_log WHERE tenant_id = '$1'"
}

step "1. fresh stack on the pre-S23 build ($PRE_REF)"
# A relative path: with MSYS_NO_PATHCONV set, Git for Windows reads /c/... as
# C:/c/... and puts the worktree there.
[ -d "$PRE" ] || git worktree add -q --detach ../s23-pre "$PRE_REF"
( cd "$PRE" && git checkout -q --detach "$PRE_REF" )
make dev-ca
mkdir -p "$PRE/deploy/compose/certs" && cp -R deploy/compose/certs/. "$PRE/deploy/compose/certs/"
rm -f "$PRE/.env"
[ -f .env ] && cp .env "$PRE/.env"
PRE_TAG=s23pre-$(cd "$PRE" && git rev-parse --short=12 HEAD)
if [ "${S23_KEEP_PRE:-}" = 1 ]; then
  echo "s23: S23_KEEP_PRE=1: using the pre-S23 stack that is up (no fixture or S23 step has run on it)"
else
  ( cd "$PRE" && NAVA_IMAGE_TAG=$PRE_TAG sh scripts/acceptance/fresh-stack.sh )
fi

step "2. kit fixture tenants on the pre-S23 build"
NAVA_IMAGE_TAG=$PRE_TAG env -u MSYS_NO_PATHCONV sh scripts/acceptance/embedding-tenants.sh > "$EV/kit-tenants-pre.jsonl" 2> "$EV/fixture-pre.log"
A=$(sed -n 1p "$EV/kit-tenants-pre.jsonl" | sed 's/.*"tenant_id":"\([^"]*\)".*/\1/')
B=$(sed -n 2p "$EV/kit-tenants-pre.jsonl" | sed 's/.*"tenant_id":"\([^"]*\)".*/\1/')
{
  echo "== audit_log rows per kit tenant on the pre-S23 build (all envelope v1)"
  sql -c "SELECT tenant_id, count(*) AS rows FROM audit_log WHERE tenant_id IN ('$A', '$B') GROUP BY tenant_id ORDER BY tenant_id"
} | tee "$EV/audit-before-upgrade.txt"
[ "$(tenant_rows "$A")" -gt 0 ] || fail pre-v1 "Kit A has no audit entry before the upgrade, so AC4 has no v1 entry"

step "3. upgrade the same stack to $(git rev-parse --short HEAD)"
NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
export NAVA_IMAGE_TAG
docker compose build
docker compose up -d --wait --no-build
sh scripts/acceptance/check-images.sh
docker compose logs --no-log-prefix migrate | grep -E '"migrate done"|2026(11|12)[0-9]{8}' > "$EV/migrate-log.txt" || true
grep -q '"migrate done"' "$EV/migrate-log.txt" || fail migrate "the migrate service did not finish"
env -u MSYS_NO_PATHCONV sh docs/acceptance/guide/tools/tunnels.sh up
# Keycloak keeps the pre-S23 realm (it imports realm-nava.json only into a new
# realm): apply S23's realm delta from this checkout's file.
# No pipe: tee would hide node's exit code.
KEYCLOAK_ADMIN_PASSWORD=${KEYCLOAK_ADMIN_PASSWORD:-dev-only-admin} node tools/realm-upgrade/realm-upgrade.mjs > "$EV/realm-delta.txt" || fail realm-delta "applying S23's realm delta"
cat "$EV/realm-delta.txt"
env -u MSYS_NO_PATHCONV sh scripts/acceptance/embedding-tenants.sh --check > "$EV/kit-tenants.jsonl" 2> "$EV/fixture-check.log" || fail fixture "embedding-tenants.sh --check"
cmp -s "$EV/kit-tenants-pre.jsonl" "$EV/kit-tenants.jsonl" || fail fixture-same "the fixture lines changed across the upgrade"
grep -q 'PASS' "$EV/fixture-check.log" || fail fixture-check "the fixture's sign-in check did not pass"

step "4. the operator registers kit-host (PA-5)"
a0=$(tenant_rows "$A"); b0=$(tenant_rows "$B")
node "$T/kit.mjs" register "$EV" || fail register "POST /api/v1/operator/embedding-clients"
a1=$(tenant_rows "$A"); b1=$(tenant_rows "$B")
platform_check() {
  echo "== platform_audit_log rows for kit-host, read as nava_onboard ($1)"
  sql_onboard -c "SELECT action, subject_type, subject_key, actor_system, source, request_id IS NOT NULL AS has_request_id
                    FROM platform_audit_log WHERE subject_type = 'embedding_client_registry' AND subject_key = 'kit-host'
                   ORDER BY occurred_at"
  echo "== audit_log rows: Kit A $a0 -> $a1, Kit B $b0 -> $b1 around the registration"
}
platform_check "after the registration" | tee "$EV/platform-audit.txt"
n=$(sql_onboard -Atc "SELECT count(*) FROM platform_audit_log WHERE subject_type = 'embedding_client_registry' AND subject_key = 'kit-host' AND action = 'create' AND actor_system LIKE 'operator:%'")
[ "$n" = 1 ] || fail platform-row "want exactly one platform_audit_log create row for kit-host by operator:<sub>, got $n"
[ "$a0" = "$a1" ] && [ "$b0" = "$b1" ] || fail pa5 "the registration wrote a kit tenant audit_log row (A $a0->$a1, B $b0->$b1)"

step "5. Bruno folder S23"
vars=$(node "$T/kit.mjs" env "$EV/kit-tenants.jsonl")
# Bruno (Node on Windows) needs Git Bash to convert its report paths.
# shellcheck disable=SC2086
env -u MSYS_NO_PATHCONV sh docs/acceptance/guide/tools/api-test.sh S23 \
  --env-var "keycloak_issuer_url=${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}" \
  --env-var "s23_tenant_burst=${NAVA_RATE_LIMIT_BURST:-100}" \
  --env-var "s23_evidence=$EV" $vars || fail bruno "Bruno folder S23"
cp docs/acceptance/guide/reports/S23.json "$EV/.bruno-S23.json" 2>/dev/null || true

step "6. offline verifier on Kit A's export"
if [ -s "$EV/kit-a-audit-export.jsonl" ]; then
  # A built binary, not go run: go run turns every non-zero exit into 1, and
  # the verifier's exit codes (0 ok, 1 tampered, 3 pending, 4 unverifiable,
  # 5 empty) are the result.
  # A relative path: with MSYS_NO_PATHCONV set, Go on Windows cannot read a
  # /tmp/... path.
  bin=./.s23-nava$(go env GOEXE)
  go build -o "$bin" ./cmd/nava
  set +e
  "$bin" audit verify "$EV/kit-a-audit-export.jsonl" > "$EV/verify.txt" 2>&1
  rc=$?
  set -e
  rm -f "$bin"
  echo "exit $rc" >> "$EV/verify.txt"
  cat "$EV/verify.txt"
  [ "$rc" = 0 ] || fail verify "nava audit verify exit $rc"
  {
    echo "entries without envelope_version (v1): $(grep '"kind":"entry"' "$EV/kit-a-audit-export.jsonl" | grep -vc '"envelope_version"' || true)"
    echo "entries with envelope_version 2 (v2): $(grep -c '"envelope_version":2' "$EV/kit-a-audit-export.jsonl" || true)"
    echo "entries via kit-host: $(grep -c '"via_client_id":"kit-host"' "$EV/kit-a-audit-export.jsonl" || true)"
  } | tee -a "$EV/verify.txt"
else
  fail export "S23.38 wrote no export"
fi

step "7. the database after the run"
{
  echo "== embedding_client rows"
  sql -c "SELECT tenant_id, client_id, state, allowed_origins, rate_limit_share, version FROM embedding_client ORDER BY tenant_id"
  echo "== Kit A audit_log rows by envelope version and via_client_id"
  sql -c "SELECT envelope_version, via_client_id, domain, count(*) FROM audit_log WHERE tenant_id = '$A'
           GROUP BY 1, 2, 3 ORDER BY 1 NULLS FIRST, 2 NULLS FIRST, 3"
  echo "== Kit B audit_log rows via kit-host (want none)"
  sql -c "SELECT count(*) FROM audit_log WHERE tenant_id = '$B' AND via_client_id = 'kit-host'"
} | tee "$EV/db-after.txt"
platform_check "after the Bruno run (S23.2 was a replay)" | tee -a "$EV/platform-audit.txt"
n=$(sql_onboard -Atc "SELECT count(*) FROM platform_audit_log WHERE subject_type = 'embedding_client_registry' AND subject_key = 'kit-host'")
[ "$n" = 1 ] || fail platform-replay "want one platform_audit_log row for kit-host after the replay, got $n"
[ "$(sql -Atc "SELECT count(*) FROM audit_log WHERE tenant_id = '$B' AND via_client_id = 'kit-host'")" = 0 ] \
  || fail b-via "Kit B has an audit row via kit-host"
[ "$(sql -Atc "SELECT count(*) FROM audit_log WHERE tenant_id = '$A' AND via_client_id = 'kit-host'")" -gt 0 ] \
  || fail a-via "Kit A has no audit row via kit-host"

node docs/acceptance/S15/tools/evidence.mjs "$EV" || true
{
  echo "commit: $(git rev-parse HEAD)"
  echo "pre: $(cd "$PRE" && git rev-parse HEAD) ($PRE_TAG)"
  echo "images: $NAVA_IMAGE_TAG"
  git status --porcelain --untracked-files=no | sed 's/^/modified: /'
  docker compose images --format '{{.Repository}}:{{.Tag}} {{.ID}}' 2>/dev/null | grep '^nava/' | sort -u || true
} > "$EV/build.txt"
step "done"
if [ -n "$FAILED" ]; then echo "s23: FAILED:$FAILED at $(git rev-parse HEAD); evidence in $EV" | tee "$EV/result.txt" >&2; exit 1; fi
echo "s23: PASS at $(git rev-parse HEAD); evidence in $EV" | tee "$EV/result.txt"
