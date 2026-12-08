#!/bin/sh
# S24 acceptance (TICK-824, PLAN-008 P8-19): one command from a clean state to
# the verdict. Story S24, TICK-804: a host backend reads and writes as its own
# integration principal (ADR-007 D4, D13).
#
#   1. A fresh stack from this checkout (scripts/acceptance/fresh-stack.sh:
#      images built, volumes deleted, every service healthy), and the
#      operator tunnel.
#   2. The kit fixture (scripts/acceptance/embedding-tenants.sh) onboards Kit A
#      and Kit B. The seeded tenant-a/tenant-b cannot be used: the operator
#      route finds a tenant's organization by the alias t-<tenant_id>.
#   3. The Keycloak group /t/<Kit A>/s24-integration (tools/kit.mjs group),
#      synced once, for the operator to name.
#   4. The operator registers kit-backend, kind integration, for Kit A and
#      that group (tools/kit.mjs register): 201 with the one-time secret,
#      which goes to a git-ignored file only. Exactly one platform_audit_log
#      row (create, embedding_client_registry, kit-backend, operator:<sub>,
#      tenant_id = Kit A), read as nava_onboard, and no new row in either kit
#      tenant's audit_log.
#   5. One directory sync cycle: the service account becomes a principal of
#      kind integration in Kit A, with empty links and no email.
#   6. Bruno folder "S24 integration principal" (bruno/S24/): the five
#      criteria, the opt-in 403 -> 200 -> 403 included.
#   7. The database after the run: kit-backend's audit rows (actor the
#      integration principal, via_client_id kit-backend) in Kit A and none in
#      Kit B, the embedding_client rows, still one platform_audit_log row.
#
# Usage, from the repository root (Git Bash or any POSIX shell), Docker up,
# Node.js 22 and Go:
#   sh docs/acceptance/S24/tools/run-kit.sh     # or: make acceptance-s24
# About 15 minutes, most of it one image build. It deletes the stack's
# volumes first (docker compose down -v). Ports and the project name come
# from .env, as compose reads them. S24_EVIDENCE picks the evidence folder.
set -eu
cd "$(dirname "$0")/../../../.."
MSYS_NO_PATHCONV=1
export MSYS_NO_PATHCONV
if [ -f .env ]; then set -a; . ./.env; set +a; fi
COMPOSE_PROJECT_NAME=${COMPOSE_PROJECT_NAME:-nava-s24}
export COMPOSE_PROJECT_NAME
COMPOSE_PROFILES=${COMPOSE_PROFILES:-operator}
export COMPOSE_PROFILES
EV=${S24_EVIDENCE:-docs/acceptance/S24/evidence}
T=docs/acceptance/S24/tools
# lib/s24.js reads the secret from here (git-ignored, removed on exit).
SECRET=docs/acceptance/guide/reports/.s24-kit-backend.secret
rm -rf "$EV"
mkdir -p "$EV"
# The raw Bruno reports hold dev-only tokens and the secret: never leave them
# behind (TICK-627).
trap 'rm -f "$EV"/.bruno-*.json "$SECRET" docs/acceptance/guide/reports/S24.*' EXIT
FAILED=
START=$(date +%s)
stamp() { echo "$(date -u +%Y-%m-%dT%H:%M:%SZ) (+$(( $(date +%s) - START )) s)"; }
step() { echo "s24: $* at $(stamp)" | tee -a "$EV/timings.txt"; }
fail() { echo "s24: FAILED: $*" >&2; FAILED="$FAILED $1"; }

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
groupsync_once() {
  docker compose run --rm --no-deps -T nava-groupsync --once > /dev/null 2>> "$EV/groupsync.log" || fail groupsync "nava-groupsync --once ($1)"
}

step "1. fresh stack on $(git rev-parse --short HEAD)"
NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
export NAVA_IMAGE_TAG
make dev-ca
sh scripts/acceptance/fresh-stack.sh
env -u MSYS_NO_PATHCONV sh docs/acceptance/guide/tools/tunnels.sh up

step "2. kit fixture tenants"
env -u MSYS_NO_PATHCONV sh scripts/acceptance/embedding-tenants.sh > "$EV/kit-tenants.jsonl" 2> "$EV/fixture.log"
A=$(sed -n 1p "$EV/kit-tenants.jsonl" | sed 's/.*"tenant_id":"\([^"]*\)".*/\1/')
B=$(sed -n 2p "$EV/kit-tenants.jsonl" | sed 's/.*"tenant_id":"\([^"]*\)".*/\1/')
echo "s24: Kit A $A, Kit B $B"

step "3. kit-backend's group in Kit A"
node "$T/kit.mjs" group "$A" || fail group "create /t/$A/s24-integration"
groupsync_once "the new group"

step "4. the operator registers kit-backend (kind integration) for Kit A"
a0=$(tenant_rows "$A"); b0=$(tenant_rows "$B")
node "$T/kit.mjs" register "$EV" "$A" "$SECRET" || fail register "POST /api/v1/operator/embedding-clients"
a1=$(tenant_rows "$A"); b1=$(tenant_rows "$B")
platform_check() {
  echo "== platform_audit_log rows for kit-backend, read as nava_onboard ($1)"
  sql_onboard -c "SELECT action, subject_type, subject_key, actor_system, source, request_id IS NOT NULL AS has_request_id, detail::text AS detail
                    FROM platform_audit_log WHERE subject_type = 'embedding_client_registry' AND subject_key = 'kit-backend'
                   ORDER BY occurred_at"
  echo "== audit_log rows: Kit A $a0 -> $a1, Kit B $b0 -> $b1 around the registration"
}
platform_check "after the registration" | tee "$EV/platform-audit.txt"
n=$(sql_onboard -Atc "SELECT count(*) FROM platform_audit_log WHERE subject_type = 'embedding_client_registry' AND subject_key = 'kit-backend'
                        AND action = 'create' AND actor_system LIKE 'operator:%' AND detail::text LIKE '%$A%'")
[ "$n" = 1 ] || fail platform-row "want one platform_audit_log create row for kit-backend by operator:<sub> naming Kit A, got $n"
[ "$a0" = "$a1" ] && [ "$b0" = "$b1" ] || fail pa5 "the registration wrote a kit tenant audit_log row (A $a0->$a1, B $b0->$b1)"
[ "$(sql -Atc "SELECT kind FROM embedding_client_registry WHERE client_id = 'kit-backend'")" = integration ] || fail registry-kind "the registry row is not kind integration"

step "5. one directory sync cycle: the integration principal"
groupsync_once "the service account"
principal_check() {
  echo "== principals of kind integration ($1)"
  sql -c "SELECT tenant_id, id, kind, federated_links::text AS links, email, enabled, deleted_at IS NOT NULL AS tombstoned
            FROM principals WHERE kind = 'integration' ORDER BY tenant_id"
}
principal_check "after the sync" | tee "$EV/principal.txt"
P=$(sql -Atc "SELECT id FROM principals WHERE kind = 'integration' AND tenant_id = '$A' AND enabled AND deleted_at IS NULL AND federated_links::text = '[]' AND email IS NULL")
[ -n "$P" ] || fail principal "no live integration principal with empty links and no email in Kit A"
[ "$(sql -Atc "SELECT count(*) FROM principals WHERE kind = 'integration' AND tenant_id <> '$A'")" = 0 ] || fail principal-b "an integration principal outside Kit A"

step "6. Bruno folder S24"
vars=$(node "$T/kit.mjs" env "$EV/kit-tenants.jsonl")
# Bruno (Node on Windows) needs Git Bash to convert its report paths.
# shellcheck disable=SC2086
env -u MSYS_NO_PATHCONV sh docs/acceptance/guide/tools/api-test.sh S24 \
  --env-var "keycloak_issuer_url=${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}" $vars || fail bruno "Bruno folder S24"
cp docs/acceptance/guide/reports/S24.json "$EV/.bruno-S24.json" 2>/dev/null || true

step "7. the database after the run"
{
  principal_check "after the run (no sync ran since the second organization was removed)"
  echo "== Kit A audit_log rows by kit-backend's principal ($P), by via_client_id"
  sql -c "SELECT domain, action, subject_type, via_client_id, actor_principal_id = '$P'::uuid AS actor_is_integration, count(*)
            FROM audit_log WHERE tenant_id = '$A' AND (actor_principal_id = '$P'::uuid OR via_client_id = 'kit-backend')
           GROUP BY 1, 2, 3, 4, 5 ORDER BY 1, 2, 3"
  echo "== Kit B audit_log rows via kit-backend (want none)"
  sql -c "SELECT count(*) FROM audit_log WHERE tenant_id = '$B' AND via_client_id = 'kit-backend'"
  echo "== embedding_client rows"
  sql -c "SELECT tenant_id, client_id, state, allowed_origins, version FROM embedding_client ORDER BY tenant_id, client_id"
} | tee "$EV/db-after.txt"
[ "$(sql -Atc "SELECT count(*) FROM audit_log WHERE tenant_id = '$A' AND domain = 'record' AND action = 'create'
                 AND actor_principal_id = '$P'::uuid AND via_client_id = 'kit-backend'")" -gt 0 ] \
  || fail a-via "no Kit A record create entry with actor = the integration principal and via_client_id = kit-backend"
[ "$(sql -Atc "SELECT count(*) FROM audit_log WHERE tenant_id = '$A' AND actor_principal_id = '$P'::uuid
                 AND via_client_id IS DISTINCT FROM 'kit-backend'")" = 0 ] \
  || fail a-via-all "an entry by the integration principal without via_client_id = kit-backend"
[ "$(sql -Atc "SELECT count(*) FROM audit_log WHERE tenant_id = '$B' AND via_client_id = 'kit-backend'")" = 0 ] \
  || fail b-via "Kit B has an audit row via kit-backend"
[ "$(sql -Atc "SELECT state || ' ' || version FROM embedding_client WHERE tenant_id = '$A' AND client_id = 'kit-backend'")" = "disabled 2" ] \
  || fail a-row "Kit A's kit-backend row is not disabled at version 2"
[ "$(sql -Atc "SELECT count(*) FROM embedding_client WHERE tenant_id = '$B'")" = 0 ] || fail b-row "Kit B has an embedding_client row"
platform_check "after the Bruno run (S24.2 was a replay)" | tee -a "$EV/platform-audit.txt"
n=$(sql_onboard -Atc "SELECT count(*) FROM platform_audit_log WHERE subject_type = 'embedding_client_registry' AND subject_key = 'kit-backend'")
[ "$n" = 1 ] || fail platform-replay "want one platform_audit_log row for kit-backend after the replay, got $n"

node docs/acceptance/S15/tools/evidence.mjs "$EV" || true
# The secret never reaches the evidence: fail if it did.
if [ -s "$SECRET" ] && grep -rqF "$(cat "$SECRET")" "$EV"; then fail secret "kit-backend's secret is in the evidence"; fi
{
  echo "commit: $(git rev-parse HEAD)"
  echo "images: $NAVA_IMAGE_TAG"
  echo "kit A: $A"
  echo "kit B: $B"
  echo "integration principal: $P"
  git status --porcelain --untracked-files=no | sed 's/^/modified: /'
  docker compose images --format '{{.Repository}}:{{.Tag}} {{.ID}}' 2>/dev/null | grep '^nava/' | sort -u || true
} > "$EV/build.txt"
step "done"
if [ -n "$FAILED" ]; then echo "s24: FAILED:$FAILED at $(git rev-parse HEAD); evidence in $EV" | tee "$EV/result.txt" >&2; exit 1; fi
echo "s24: PASS at $(git rev-parse HEAD); evidence in $EV" | tee "$EV/result.txt"
