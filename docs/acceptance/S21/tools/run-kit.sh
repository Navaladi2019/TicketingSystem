#!/bin/sh
# S21 acceptance (TICK-749, PLAN-007 P7-09): one command from a clean state to
# the verdict. Story S21, TICK-739: flag a top-level field x-nava-filterable,
# watch it index, then filter a 400k type on it.
#
#   1. A fresh stack (volumes deleted) from this checkout, seeded with
#      docs/acceptance/guide/tools/seed.sh (tenants A and B, their users).
#   2. tools/kit.mjs setup: admin@tenant-a adds `due_at` (date-time) to the
#      incident type and masks `description` to the admins group.
#   3. tools/seed.sql: 400,000 incidents in tenant A, 50 in tenant B, as the
#      superuser (about a minute). tools/expect.sql: what a JSON scan gives
#      for the kit's filters, passed to Bruno.
#   4. Bruno folder "S21 filterable fields" (bruno/S21/): criteria 1 to 5.
#      It publishes x-nava-filterable on priority and due_at and waits for
#      the backfill (about 8 minutes a field on the reference machine).
#   5. tools/verify.sql: the side tables against a JSON scan, both fields.
#   6. tools/kit.mjs report: the ADR-006-A2 checks on the evidence (total
#      contract, short results exact, the >= 40% ACL cell's total_state, p95 (recorded only) and share
#      of `unknown`, the no-filter controls) into evidence/p95.txt. While step
#      4 runs, rfv_num's and rfv_ts's relpages / relallvisible are sampled
#      every 10 s into evidence/visibility.txt, so the all-visible share at the
#      moment S21.19's cells run is on record (A2-7). The host check is
#      repeated every 10 s into evidence/host-during.txt: a test container or
#      Go toolchain process (golangci-lint, go, compile, link, *.test) right
#      before or during S21.19 voids the run (TICK-1099; TICK-1291 traced the
#      AND-cell reds to another task's golangci-lint starting mid-run).
#      nava-core's /metrics is
#      scraped every second into evidence/metrics-scrapes.txt, and the report
#      adds one "server <phase> p50/p95" line per cell (ADR-006-A4 A4-5).
#
# Usage, from the repository root (Git Bash or any POSIX shell), Docker up,
# Node.js 22:
#   sh docs/acceptance/S21/tools/run-kit.sh
# About 35 minutes: the image build, then mostly the two backfills. Ports and
# the project name come from .env, as compose reads them. It deletes the
# stack's volumes first (docker compose down -v). S21_KEEP_STACK=1 skips step
# 1 and reuses a stack that is up but has had nothing but tools/seed.sh.
# S21_P95_SECONDS (default 15) is the length of each p95 cell.
set -eu
cd "$(dirname "$0")/../../../.."
MSYS_NO_PATHCONV=1
export MSYS_NO_PATHCONV
if [ -f .env ]; then set -a; . ./.env; set +a; fi
COMPOSE_PROJECT_NAME=${COMPOSE_PROJECT_NAME:-nava-s21}
export COMPOSE_PROJECT_NAME
# Its own image tag: another stack on the host building nava/*:dev from
# another commit would otherwise swap the images under this one.
NAVA_IMAGE_TAG=${NAVA_IMAGE_TAG:-s21}
export NAVA_IMAGE_TAG
EV=${S21_EVIDENCE:-docs/acceptance/S21/evidence}
T=docs/acceptance/S21/tools
case "$EV" in
  *..*) echo "s21: S21_EVIDENCE must not contain .. (got: $EV)" >&2; exit 2 ;;
  docs/acceptance/S21/evidence|docs/acceptance/S21/evidence/*) ;;
  *) echo "s21: S21_EVIDENCE must be docs/acceptance/S21/evidence or a folder under it (got: $EV)" >&2; exit 2 ;;
esac
mkdir -p "$EV"
# A fresh run replaces the top-level evidence; subfolders (earlier runs kept
# on purpose, such as stack1-p95-miss/) stay.
find "$EV" -maxdepth 1 -type f -delete
# The raw Bruno reports hold dev-only tokens: never leave them behind (TICK-627).
trap 'rm -f "$EV"/.bruno-*.json' EXIT
FAILED=
stamp() { date -u +%Y-%m-%dT%H:%M:%SZ; }

psqlf() {
  docker compose exec -T postgres sh -c \
    'PGPASSWORD=$(cat /run/pg_superuser_password) psql -X -U pgadmin -d nava -v ON_ERROR_STOP=1 "$@"' sh "$@"
}

# Run validity (TICK-1049 acceptance criterion 1): at start, no other
# nava-it-* / nava-a2gate-* container, no go test / vet / list / build job and
# no golangci-lint on the host. kit.mjs report reads this file, host-during.txt
# (the container and toolchain checks again every 10 s while step 4 runs,
# TICK-1099) and the no-filter control (<= 80 ms).
test_containers() { docker ps --format '{{.Names}}' 2>/dev/null | grep -E '^nava-(it|a2gate)-' | tr '\n' ' '; }
# Go toolchain processes by image name, cheap enough to run every 10 s: the go
# command, golangci-lint, the compiler and linker any build runs, and test
# binaries. gopls (an editor's language server) is not on the list.
toolchain_procs() {
  # Git Bash's ps -W lists Windows processes (about 0.6 s; tasklist takes 5 to
  # 13 s on a loaded host); procps has no -W and falls through.
  if ps -W >/dev/null 2>&1; then
    ps -W 2>/dev/null | tr -d '\r' | awk '{ print $NF }' | sed 's#.*[\\/]##'
  else
    ps -eo comm= 2>/dev/null
  fi | grep -iE '^(go|golangci-lint|compile|link|vet|asm|cgo)(\.exe)?$|\.test(\.exe)?$' | sort | uniq -c | awk '{ printf "%s x%s ", $2, $1 }'
}
# Other stacks' load, which the process list cannot see (another task's
# acceptance stack in use, run 8 of TICK-1099): the summed CPU % (100 = one
# core) of every container outside this project, then the top three. About 2 s
# a call. An empty total means docker stats failed, and kit.mjs voids on it.
other_cpu() {
  out=$(docker stats --no-stream --format '{{.Name}} {{.CPUPerc}}' 2>/dev/null) || { printf '|docker stats failed'; return 0; }
  printf '%s\n' "$out" | grep -v "^$COMPOSE_PROJECT_NAME-" | tr -d '%' | sort -k2 -rn |
    awk 'NF == 2 { t += $2; if (++n <= 3) top = top $1 "=" $2 " " } END { printf "%.0f|%s", t, top }'
}
{
  echo "checked_at: $(stamp)"
  echo "containers: $(test_containers)"
  # golangci-lint only as the program run (after a path separator, a quote or
  # the line start, then a space, a quote or the end), so a shell or grep
  # whose arguments merely mention the name does not match; lin[t] keeps this
  # grep's own command line from matching itself.
  if command -v powershell.exe >/dev/null 2>&1; then
    jobs=$(powershell.exe -NoProfile -Command "Get-CimInstance Win32_Process | ForEach-Object { \$_.CommandLine }" 2>/dev/null | tr -d '\r' | grep -E '(^|[\\/ "])go(\.exe)?"? +(test|vet|list|build|run|install)( |$)|(^|[\\/"])golangci-lin[t](\.exe)?"?( |$)' | grep -v 'nava-a2gate-' | cut -c1-160 || true)
  else
    jobs=$(ps -eo args 2>/dev/null | grep -E '^(\S*/)?go (test|vet|list|build|run|install)( |$)|^(\S*/)?golangci-lint( |$)' | cut -c1-160 || true)
  fi
  echo "go_jobs: $(printf '%s' "$jobs" | tr '\n' ';')"
  echo "toolchain: $(toolchain_procs)"
  # Recorded, not judged: one sample at start is too noisy (kit.mjs judges
  # the median over S21.19's window).
  echo "other_cpu: $(other_cpu)"
} > "$EV/host-check.txt"
if grep -qE '^(containers|go_jobs|toolchain): .*[^ ]' "$EV/host-check.txt"; then echo "host_at_start: busy" >> "$EV/host-check.txt"; else echo "host_at_start: quiet" >> "$EV/host-check.txt"; fi
cat "$EV/host-check.txt"

if [ "${S21_KEEP_STACK:-}" != 1 ]; then
  echo "s21: 1. fresh stack from $(git rev-parse HEAD) ($(stamp))"
  make dev-ca
  docker compose down -v
  docker compose up -d --build --wait
  env -u MSYS_NO_PATHCONV sh docs/acceptance/guide/tools/seed.sh
fi

echo "s21: 2. due_at and the description mask ($(stamp))"
node "$T/kit.mjs" setup "$EV"
# Since TICK-752 the seed template flags priority, and setup's publish removes
# that flag (ADR-006 D11). Wait for the removal to delete the registry row:
# seed.sql must write with no field flagged, and S21.8 would answer 409
# field_index_busy while the removal runs.
i=0
until [ "$(psqlf -At -c "SELECT count(*) FROM record_index_fields f JOIN entity_definitions d ON d.tenant_id = f.tenant_id AND d.id = f.entity_definition_id WHERE f.tenant_id = '00000000-0000-4000-8000-0000000000a1' AND d.key = 'incident'" < /dev/null | tr -d '\r ')" = 0 ]; do
  i=$((i + 1))
  if [ "$i" -gt 120 ]; then echo "s21: tenant A's incident index rows were not removed within 240 s" >&2; exit 1; fi
  sleep 2
done
echo "s21: no incident field flagged before the seed (waited $((i * 2)) s)"

echo "s21: 3. 400k incidents in tenant A, 50 in tenant B ($(stamp))"
start=$(date +%s)
psqlf < "$T/seed.sql" | tee "$EV/seed.txt"
echo "seed took $(( $(date +%s) - start )) s" | tee -a "$EV/seed.txt"
psqlf < "$T/expect.sql" | grep '^s21_' | tee "$EV/expect.txt"
envs=""
while IFS='=' read -r k v; do
  envs="$envs --env-var $k=$v"
done < "$EV/expect.txt"

echo "s21: 4. Bruno folder S21 ($(stamp))"
# The visibility map of the side tables while the folder runs (A2-7: broad ACL
# counts are slow until autovacuum has marked their pages all-visible).
echo "sampled_at|relname|relpages|relallvisible|n_live_tup|last_autovacuum|last_autoanalyze" > "$EV/visibility.txt"
( while :; do
    psqlf -At -c "SELECT to_char(now() AT TIME ZONE 'UTC', 'YYYY-MM-DD\"T\"HH24:MI:SS\"Z\"'), c.relname, c.relpages, c.relallvisible, s.n_live_tup, s.last_autovacuum, s.last_autoanalyze FROM pg_class c JOIN pg_stat_all_tables s ON s.relid = c.oid WHERE c.relname IN ('rfv_num', 'rfv_ts') ORDER BY 2" < /dev/null >> "$EV/visibility.txt" 2>/dev/null || true
    sleep 10
  done ) &
SAMPLER=$!
# The host check again every ~10 s (TICK-1099): kit.mjs report voids the run
# when a sample from just before S21.19 to its end is busy (test container,
# Go toolchain process, or other stacks' CPU over its thresholds), or there is
# none.
echo "sampled_at|containers|toolchain|other_cpu|other_top" > "$EV/host-during.txt"
( while :; do
    echo "$(stamp)|$(test_containers)|$(toolchain_procs)|$(other_cpu)" >> "$EV/host-during.txt"
    sleep 10
  done ) &
HOSTSAMPLER=$!
# ADR-006-A4 A4-5: nava-core's list histogram every second while the folder
# runs; kit.mjs report brackets each S21.19 cell with two of these scrapes. The
# admin listener is not published, so it is read inside the container.
: > "$EV/metrics-scrapes.txt"
( while :; do
    ts=$(stamp)
    docker compose exec -T nava-core wget -qO- http://127.0.0.1:9090/metrics < /dev/null 2>/dev/null \
      | grep '^nava_records_list_data_filter_seconds_bucket' | sed "s/^/$ts /" >> "$EV/metrics-scrapes.txt" || true
    sleep 1
  done ) &
SCRAPER=$!
trap 'kill "$SAMPLER" "$HOSTSAMPLER" "$SCRAPER" 2>/dev/null || true; rm -f "$EV"/.bruno-*.json' EXIT
# Bruno (Node on Windows) needs Git Bash to convert its report paths.
# shellcheck disable=SC2086 # envs is a list of words, none with spaces
env -u MSYS_NO_PATHCONV sh docs/acceptance/guide/tools/api-test.sh S21 \
  --env-var "keycloak_issuer_url=${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}" \
  --env-var "s21_p95_seconds=${S21_P95_SECONDS:-15}" $envs || FAILED="$FAILED S21"
cp docs/acceptance/guide/reports/S21.json "$EV/.bruno-S21.json"
kill "$SAMPLER" "$HOSTSAMPLER" "$SCRAPER" 2>/dev/null || true
wait "$SAMPLER" "$HOSTSAMPLER" "$SCRAPER" 2>/dev/null || true

echo "s21: 5. side tables against a JSON scan ($(stamp))"
psqlf < "$T/verify.sql" | tee "$EV/verify.txt"
# priority and due_at rows: missing, surplus and wrong are the last three columns.
if ! awk -F'|' 'NF == 6 && $2 ~ /^ *[0-9]+ *$/ && $1 ~ /^ *(priority|due_at) *$/ { n++; for (i = NF - 2; i <= NF; i++) { v = $i; gsub(/[ \r]/, "", v); if (v != "0") bad = 1 } }
                $1 ~ /tenant B side rows/ { b = $2; gsub(/[ \r]/, "", b); if (b != "0") bad = 1 }
                END { exit (bad || n != 2) }' "$EV/verify.txt"; then
  echo "s21: verify FAILED: a side table differs from the JSON scan, or tenant B has side rows" >&2
  FAILED="$FAILED verify"
fi
docker compose logs --no-log-prefix nava-worker 2>/dev/null | grep -iE 'fieldindex|field_index|backfill' | tail -n 200 > "$EV/worker-backfill-log.txt" || true

node docs/acceptance/S15/tools/evidence.mjs "$EV" || true
echo "s21: 6. ADR-006-A2 report: total_state, the >= 40% ACL cell, controls ($(stamp))"
S21_P95_SECONDS=${S21_P95_SECONDS:-15} node "$T/kit.mjs" report "$EV" || FAILED="$FAILED report"
{ git rev-parse HEAD; git status --porcelain --untracked-files=no | sed 's/^/modified: /'; } > "$EV/build.txt"
docker compose images --format '{{.Repository}}:{{.Tag}} {{.ID}}' 2>/dev/null | grep '^nava/' | sort -u >> "$EV/build.txt" || true
docker info --format 'docker: {{.NCPU}} CPUs, {{.MemTotal}} bytes, {{.ServerVersion}}' >> "$EV/build.txt"
echo "other containers: $(docker ps --format '{{.Names}}' | grep -v "^$COMPOSE_PROJECT_NAME" | tr '\n' ' ')" >> "$EV/build.txt"
# A void run (busy host before or during S21.19, or a slow control) is neither
# green nor red: it does not count and does not reset the count (TICK-1049,
# TICK-1099). Exit 3.
VOID=$(sed -n 's/^run validity: VOID //p' "$EV/p95.txt" 2>/dev/null || true)
if [ -n "$VOID" ]; then echo "s21: VOID $VOID at $(git rev-parse HEAD); kit ${FAILED:+FAILED:}${FAILED:-PASS}, not counted; evidence in $EV ($(stamp))" | tee "$EV/result.txt" >&2; exit 3; fi
if [ -n "$FAILED" ]; then echo "s21: FAILED:$FAILED at $(git rev-parse HEAD); evidence in $EV ($(stamp))" | tee "$EV/result.txt" >&2; exit 1; fi
echo "s21: PASS at $(git rev-parse HEAD); evidence in $EV ($(stamp))" | tee "$EV/result.txt"
