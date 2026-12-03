#!/bin/sh
# S21d acceptance (TICK-1224, PLAN-007-A3 T10): one command from a clean state
# to the verdict. Story S21d, TICK-1212: an operator promotes a heavy custom
# field into a fast filter slot (ADR-006-A3), and filters on it read the slot.
#
#   1. A fresh stack (volumes deleted) from this checkout with the `operator`
#      profile, seeded with docs/acceptance/guide/tools/seed.sh (tenants A and
#      B, their users) and tunnels.sh up (the operator API at onboard_url).
#   2. tools/kit.mjs setup: tenant A's incident gains s21d_level (masked to
#      admins) and s21d_score, every flag removed; tenant B's incident gains
#      s21d_weight (flagged) and 50 incidents through the API.
#   3. tools/seed.sql: 400,000 tenant A incidents, as the superuser.
#   4. tools/kit.mjs flag: priority, s21d_level and s21d_score flagged; waits
#      for the three side-table backfills (about 8 minutes a field).
#   5. tools/expect.sql: what a JSON scan gives, passed to Bruno.
#   6. Bruno folder "S21d promoted filter slots" (bruno/S21d/): criteria 1-5.
#      While it runs, evidence/registry-samples.txt gets the registry rows
#      every 10 s, and the px_num_1 / px_num_2 fill of tenant A's incidents
#      while one of its fields is promoting, demoting or removing (no scan
#      while the timed cells run: nothing is in transition then).
#      S21d.13 times the slot cells on a settled table (decision on TICK-1248):
#      each cell once at `ready` (unscored), then tools/settle.sh (VACUUM
#      (ANALYZE) records, no autovacuum worker for 60 s, cap 15 min;
#      evidence/settle.txt), then the scored cells (evidence/slot-cells.json).
#      An unsettled table (cap hit, or n_dead_tup above 1% of n_live_tup) or
#      an admin no-filter control p95 over 80.3 ms (TICK-1205 host gate) makes
#      the run VOID, as a busy host does.
#   7. tools/verify.sql: the database end state behind criteria 1-5.
#   8. The logs of every nava-* service: no px_* column name and no
#      criterion-2 marker value (criterion 3: never in a log).
#
# Usage, from the repository root (Git Bash or any POSIX shell), Docker up,
# Node.js 22:
#   sh docs/acceptance/S21d/tools/run-kit.sh
# About 2 h 15 min on a 16-core host (run 3: 2 h 01 min, plus up to 15 min
# of settle): image build, three backfills, two promote sweeps, one
# unflag sweep and one demote (side rebuild + NULL sweep) over 400,000 rows.
# It deletes the stack's volumes first (docker compose down -v).
# S21D_KEEP_STACK=1 skips step 1 on a stack that is up and has had nothing but
# seed.sh and tunnels.sh. S21D_P95_SECONDS (default 15) sets each p95 cell.
#
# Host rule (the S21 kit's): criterion 1's p95 is scored only on a fresh stack
# on an idle host. host-check.txt is taken at the start and again right
# after the folder. A busy host at either point makes the run VOID: re-run it,
# do not score it. Functional checks still count.
set -eu
cd "$(dirname "$0")/../../../.."
MSYS_NO_PATHCONV=1
export MSYS_NO_PATHCONV
if [ -f .env ]; then set -a; . ./.env; set +a; fi
COMPOSE_PROJECT_NAME=${COMPOSE_PROJECT_NAME:-nava-s21d}
export COMPOSE_PROJECT_NAME
NAVA_IMAGE_TAG=${NAVA_IMAGE_TAG:-s21d}
export NAVA_IMAGE_TAG
COMPOSE_PROFILES=${COMPOSE_PROFILES:-operator}
export COMPOSE_PROFILES
EV=docs/acceptance/S21d/evidence
T=docs/acceptance/S21d/tools
A=00000000-0000-4000-8000-0000000000a1
B=00000000-0000-4000-8000-0000000000b1
mkdir -p "$EV"
find "$EV" -maxdepth 1 -type f -delete
# The raw Bruno reports hold dev-only tokens: never leave them behind (TICK-627).
trap 'rm -f "$EV"/.bruno-*.json' EXIT
FAILED=
stamp() { date -u +%Y-%m-%dT%H:%M:%SZ; }

psqlf() {
  docker compose exec -T postgres sh -c \
    'PGPASSWORD=$(cat /run/pg_superuser_password) psql -X -U pgadmin -d nava -v ON_ERROR_STOP=1 "$@"' sh "$@"
}

# Another stack's test containers or a go test / vet / list job on the host
# (as the S21 kit, TICK-1049).
host_check() {
  {
    echo "checked_at: $(stamp)"
    echo "containers: $(docker ps --format '{{.Names}}' | grep -E '^nava-(it|a2gate|aclperf)-' | tr '\n' ' ')"
    if command -v powershell.exe >/dev/null 2>&1; then
      jobs=$(powershell.exe -NoProfile -Command "Get-CimInstance Win32_Process | ForEach-Object { \$_.CommandLine }" 2>/dev/null | tr -d '\r' | grep -E '(^|[\\/ "])go(\.exe)?"? +(test|vet|list)( |$)' | cut -c1-160 || true)
    else
      jobs=$(ps -eo args 2>/dev/null | grep -E '^(\S*/)?go (test|vet|list)( |$)' | cut -c1-160 || true)
    fi
    echo "go_jobs: $(printf '%s' "$jobs" | tr '\n' ';')"
    # Other nava compose stacks only: the Multica platform that runs the
    # agents (project multica) is always up and is not a test load.
    echo "other_compose_projects: $(docker ps --format '{{.Label "com.docker.compose.project"}}' | sort -u | grep '^nava' | grep -v "^$COMPOSE_PROJECT_NAME\$" | tr '\n' ' ')"
  } > "$1"
  if grep -qE '^(containers|go_jobs|other_compose_projects): .*[^ ]' "$1"; then echo "host: busy" >> "$1"; else echo "host: quiet" >> "$1"; fi
  cat "$1"
}
host_check "$EV/host-check.txt"

if [ "${S21D_KEEP_STACK:-}" != 1 ]; then
  echo "s21d: 1. fresh stack from $(git rev-parse HEAD) ($(stamp))"
  make dev-ca
  docker compose down -v
  docker compose up -d --build --wait
  env -u MSYS_NO_PATHCONV sh docs/acceptance/guide/tools/seed.sh
  env -u MSYS_NO_PATHCONV sh docs/acceptance/guide/tools/tunnels.sh up
fi
# admin@tenant-b (S21d.3, kit.mjs setup) as the S29 kit seeds it: the S18
# helper (idempotent), then one group sync cycle so its admins group resolves.
node docs/acceptance/S18/tools/kit.mjs admin-b "$EV"
docker compose run --rm --no-deps nava-groupsync --once

wait_sql() { # <label> <limit seconds> <SQL that returns 1 when done>
  i=0
  until [ "$(psqlf -At -c "$3" < /dev/null | tr -d '\r ')" = 1 ]; do
    i=$((i + 5))
    if [ "$i" -gt "$2" ]; then echo "s21d: $1 not done within $2 s" >&2; exit 1; fi
    sleep 5
  done
  echo "s21d: $1 (waited $i s)"
}
INC_A="SELECT id FROM entity_definitions WHERE tenant_id = '$A' AND key = 'incident'"

echo "s21d: 2. the S21d fields, the s21d_level mask, tenant B ($(stamp))"
node "$T/kit.mjs" setup "$EV"
wait_sql "tenant A incident flags removed" 300 \
  "SELECT (count(*) = 0)::int FROM record_index_fields WHERE tenant_id = '$A' AND entity_definition_id = ($INC_A)"

echo "s21d: 3. 400k incidents in tenant A ($(stamp))"
start=$(date +%s)
psqlf < "$T/seed.sql" | tee "$EV/seed.txt"
echo "seed took $(( $(date +%s) - start )) s" | tee -a "$EV/seed.txt"

echo "s21d: 4. flag priority, s21d_level, s21d_score and wait for the backfills ($(stamp))"
start=$(date +%s)
node "$T/kit.mjs" flag "$EV"
wait_sql "three tenant A backfills ready" 3600 \
  "SELECT (count(*) FILTER (WHERE state = 'ready') = 3)::int FROM record_index_fields WHERE tenant_id = '$A' AND entity_definition_id = ($INC_A) AND field_key IN ('priority', 's21d_level', 's21d_score')"
echo "backfills took $(( $(date +%s) - start )) s" | tee -a "$EV/seed.txt"
psqlf -c "ANALYZE records; ANALYZE rfv_num;" < /dev/null

echo "s21d: 5. the JSON scan's expectations ($(stamp))"
psqlf < "$T/expect.sql" | grep '^s21d_' | tee "$EV/expect.txt"
envs=""
while IFS='=' read -r k v; do
  envs="$envs --env-var $k=$v"
done < "$EV/expect.txt"
host=$(sed -n 's/^host: //p' "$EV/host-check.txt")

echo "s21d: 6. Bruno folder S21d ($(stamp))"
echo "sampled_at|tenant|type|field|state|storage|slot|px_num_1|px_num_2" > "$EV/registry-samples.txt"
( while :; do
    psqlf -At -c "SELECT to_char(now() AT TIME ZONE 'UTC', 'YYYY-MM-DD\"T\"HH24:MI:SS\"Z\"'), f.tenant_id, d.key, f.field_key, f.state, f.storage, coalesce(f.slot::text, '-'),
                         CASE WHEN t.busy THEN (SELECT count(px_num_1) FROM records WHERE tenant_id = '$A' AND entity_definition_id = ($INC_A))::text ELSE '-' END,
                         CASE WHEN t.busy THEN (SELECT count(px_num_2) FROM records WHERE tenant_id = '$A' AND entity_definition_id = ($INC_A))::text ELSE '-' END
                    FROM record_index_fields f JOIN entity_definitions d ON d.tenant_id = f.tenant_id AND d.id = f.entity_definition_id
                    CROSS JOIN (SELECT EXISTS (SELECT 1 FROM record_index_fields WHERE tenant_id = '$A' AND entity_definition_id = ($INC_A)
                                                  AND state IN ('promoting', 'demoting', 'removing')) AS busy) t
                   WHERE d.key = 'incident' AND f.tenant_id IN ('$A', '$B') ORDER BY 2, 4" < /dev/null >> "$EV/registry-samples.txt" 2>/dev/null || true
    sleep 10
  done ) &
SAMPLER=$!
trap 'kill "$SAMPLER" 2>/dev/null || true; rm -f "$EV"/.bruno-*.json' EXIT
# shellcheck disable=SC2086 # envs is a list of words, none with spaces
env -u MSYS_NO_PATHCONV sh docs/acceptance/guide/tools/api-test.sh S21d \
  --env-var "keycloak_issuer_url=${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}" \
  --env-var "s21d_p95_seconds=${S21D_P95_SECONDS:-15}" \
  --env-var "s21d_host=$host" $envs || FAILED="$FAILED S21d"
cp docs/acceptance/guide/reports/S21d.json "$EV/.bruno-S21d.json" 2>/dev/null || true
kill "$SAMPLER" 2>/dev/null || true
wait "$SAMPLER" 2>/dev/null || true
host_check "$EV/host-check-end.txt"

echo "s21d: 7. the database end state ($(stamp))"
psqlf < "$T/verify.sql" | tee "$EV/verify.txt"
if grep '^check|' "$EV/verify.txt" | grep -qv '|ok$' || ! grep -q '^check|' "$EV/verify.txt"; then
  echo "s21d: verify FAILED" >&2
  FAILED="$FAILED verify"
fi

echo "s21d: 8. no px_* column and no slot value in any service log ($(stamp))"
svcs=$(docker compose ps --services | grep '^nava-' | tr '\n' ' ')
# shellcheck disable=SC2086 # a list of service names
docker compose logs --no-log-prefix $svcs > "$EV/.all-logs.txt" 2>/dev/null || true
{
  echo "services: $svcs"
  # Migration file names (records_px_slots.sql ...) are not values: skipped.
  n=$(grep -E 'px_(num|text|ts)_[0-9]|px_list_at' "$EV/.all-logs.txt" | grep -vcE '\.sql' || true)
  echo "lines naming a px_* column: $n"
  # A whole number only: "duration":98765417 (ns) is not the marker (TICK-1248).
  m=$(grep -cE '(^|[^0-9])98765[45]([^0-9]|$)' "$EV/.all-logs.txt" || true)
  echo "lines carrying a criterion-2 marker value (987654, 987655): $m"
} | tee "$EV/log-check.txt"
grep -iE 'field_index|fieldindex|promot|demot|remove' "$EV/.all-logs.txt" | tail -n 300 > "$EV/worker-field-index-log.txt" || true
rm -f "$EV/.all-logs.txt"
if ! grep -q '^lines naming a px_\* column: 0$' "$EV/log-check.txt" || ! grep -q 'marker value (987654, 987655): 0$' "$EV/log-check.txt"; then
  FAILED="$FAILED log-check"
fi

node docs/acceptance/S15/tools/evidence.mjs "$EV" || true
{ git rev-parse HEAD; git status --porcelain --untracked-files=no | sed 's/^/modified: /'; } > "$EV/build.txt"
docker compose images --format '{{.Repository}}:{{.Tag}} {{.ID}}' 2>/dev/null | grep '^nava/' | sort -u >> "$EV/build.txt" || true
docker info --format 'docker: {{.NCPU}} CPUs, {{.MemTotal}} bytes, {{.ServerVersion}}' >> "$EV/build.txt"
validity=VALID
if grep -q '^host: busy' "$EV/host-check.txt" "$EV/host-check-end.txt"; then validity=VOID; fi
# Criterion 1 is scored on a settled table (TICK-1248): a capped settle step
# (or none at all) leaves the slot cells contended.
settled=$(sed -n 's/^settle: //p' "$EV/settle.txt" 2>/dev/null | cut -d' ' -f1)
if [ "$settled" != settled ]; then validity=VOID; fi
# The host gate on the scored cells' admin no-filter control (TICK-1205:
# p95 <= 80.3 ms), applied here rather than by the reader (TICK-1248 review,
# gap B). S21d.13 writes the cells to slot-cells.json.
GATE_MS=${S21D_CONTROL_GATE_MS:-80.3}
ctl=$(node -e "const o=JSON.parse(require('fs').readFileSync(process.argv[1],'utf8'));const c=(o.cells||[]).find(c=>c.who==='admin'&&c.filter==='(none)');process.stdout.write(c&&c.p95!=null?String(c.p95):'')" "$EV/slot-cells.json" 2>/dev/null || true)
if [ -z "$ctl" ]; then
  control="missing"
  validity=VOID
elif awk -v p="$ctl" -v g="$GATE_MS" 'BEGIN { exit !(p > g) }'; then
  control="p95 $ctl ms over the host gate $GATE_MS ms"
  validity=VOID
else
  control="p95 $ctl ms within the host gate $GATE_MS ms"
fi
echo "control: $control" | tee -a "$EV/build.txt"
echo "run validity: $validity (host at start: $host; at end: $(sed -n 's/^host: //p' "$EV/host-check-end.txt"); settle: ${settled:-missing}; control: $control)" | tee -a "$EV/build.txt"
if [ -n "$FAILED" ]; then echo "s21d: FAILED:$FAILED at $(git rev-parse HEAD), run validity $validity; evidence in $EV ($(stamp))" | tee "$EV/result.txt" >&2; exit 1; fi
if [ "$validity" = VOID ]; then
  echo "s21d: every check passed at $(git rev-parse HEAD), but run validity VOID (busy host, unsettled table or control over the host gate): re-run on an idle host before scoring criterion 1's p95 ($(stamp))" | tee "$EV/result.txt" >&2
  exit 3
fi
echo "s21d: PASS at $(git rev-parse HEAD), run validity VALID; evidence in $EV ($(stamp))" | tee "$EV/result.txt"
