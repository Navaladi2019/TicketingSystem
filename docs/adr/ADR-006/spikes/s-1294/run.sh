#!/bin/sh
# Design spike S-1294 (TICK-1295, RFC-027 §6): does band (i)'s list query
# flip plans across ANALYZE resamples (H1), and does a stats-independent
# shape (P1 probe, P2 driven count, P3 driven page) meet A1-6's exit bar?
#
#   0. The S21 kit's fresh stack (docs/acceptance/S21/tools/run-kit.sh: 400k
#      incidents, priority and due_at flagged and backfilled). Its own p95
#      verdict does not matter here; its side-table check (verify) must pass.
#      S1294_KEEP_STACK=1 reuses a stack the kit already seeded.
#   1. Workers off: nava-worker stopped, so no backfill or outbox work runs.
#   2. docs/adr/ADR-006/spikes/s-1294/replay built for linux and copied into the postgres container:
#      every loop is statement level, nava_app over the Unix socket.
#   3. Capture: PostgreSQL logs every statement while capture.mjs sends one
#      list request per cell; the page and count SQL nava-core ran, with its
#      parameters, go to cells.json. Logging is reset at once (and on exit).
#   4. A, diagnose: S1294_CYCLES (10) cycles of ANALYZE records, rfv_num; the
#      value estimate and EXPLAIN (ANALYZE, BUFFERS, SETTINGS) of page and
#      count (the count under the savepoint's SET LOCALs, CountBudget 170 ms,
#      serial) for admin and Alice priority = 1; then an 8-client loop per
#      cell for S1294_SECONDS (20) s: page and count p50/p95 apart, and the
#      count's 57014 share.
#   5. B, prototype (SQL only): fixture F1 (fixtures.sql), then
#      S1294_B_CYCLES (3) cycles of ANALYZE and, per cell, EXPLAIN and loop of
#      today's statements and of P1-P3, k = 2% of the type: admin and Alice
#      priority = 1 (band i), both on F1 (anti-correlated; Alice's under the
#      cap), and admin and Alice priority = 3 (S21-19, band ii: P1 says >= k,
#      so today's shape runs behind the probe). F1 is removed after.
#
# Output in docs/adr/ADR-006/spikes/s-1294/out/ (S1294_OUT): raw.md (every
# plan and table), summary.tsv (one line per measurement), cells.json (the
# captured SQL), host.txt, contention.txt.
#
# CPU: 8 client goroutines plus PostgreSQL in the Docker VM for about 25 min
# after the kit (about 35 min). Needs a CPU slot (workspace rule): do not run
# it without one.
#
#   sh docs/adr/ADR-006/spikes/s-1294/run.sh
set -eu
cd "$(dirname "$0")/../../../../.."
MSYS_NO_PATHCONV=1
export MSYS_NO_PATHCONV
if [ -f .env ]; then set -a; . ./.env; set +a; fi
COMPOSE_PROJECT_NAME=${COMPOSE_PROJECT_NAME:-nava-s21}
NAVA_IMAGE_TAG=${NAVA_IMAGE_TAG:-s21}
export COMPOSE_PROJECT_NAME NAVA_IMAGE_TAG
S=docs/adr/ADR-006/spikes/s-1294
OUT=${S1294_OUT:-$S/out}
CYCLES=${S1294_CYCLES:-10}
BCYCLES=${S1294_B_CYCLES:-3}
SECS=${S1294_SECONDS:-20}
APP_PW=${NAVA_APP_DB_PASSWORD:-dev-only-app}
TENANT=00000000-0000-4000-8000-0000000000a1
mkdir -p "$OUT"
raw=$OUT/raw.md
stamp() { date -u +%Y-%m-%dT%H:%M:%SZ; }
psqlf() {
  docker compose exec -T postgres sh -c \
    'PGPASSWORD=$(cat /run/pg_superuser_password) psql -X -U pgadmin -d nava -v ON_ERROR_STOP=1 "$@"' sh "$@"
}
replay() { # in the postgres container, as nava_app; output to stdout
  docker compose exec -T -e PGPASSWORD="$APP_PW" postgres /tmp/s1294/replay "$@" \
    -cells /tmp/s1294/cells.json -csv /tmp/s1294/summary.tsv -clients 8 -seconds "$SECS"
}
logging_off() {
  psqlf -q -c "ALTER SYSTEM RESET log_min_duration_statement" -c "ALTER SYSTEM RESET log_line_prefix" -c "SELECT pg_reload_conf()" >/dev/null 2>&1 || true
}
sampler=""
cleanup() {
  [ -n "$sampler" ] && kill "$sampler" 2>/dev/null || true
  logging_off
  if [ -n "${FIELD:-}" ]; then psqlf -v field="$FIELD" -v op=drop < "$S/fixtures.sql" >/dev/null 2>&1 || true; fi
  docker compose cp postgres:/tmp/s1294/summary.tsv "$OUT/summary.tsv" >/dev/null 2>&1 || true
  rm -f "$OUT/pg-capture.log"
}
trap cleanup EXIT

# 0. The kit's stack.
if [ "${S1294_KEEP_STACK:-}" != 1 ]; then
  echo "s-1294: 0. the S21 kit's fresh stack ($(stamp))"
  S21_EVIDENCE=docs/acceptance/S21/evidence/s-1294 sh docs/acceptance/S21/tools/run-kit.sh || true
  if ! grep -q '^s21: ' docs/acceptance/S21/evidence/s-1294/result.txt || grep -q 'FAILED:.* verify' docs/acceptance/S21/evidence/s-1294/result.txt; then
    echo "s-1294: the kit did not finish or its side-table check failed; see docs/acceptance/S21/evidence/s-1294/" >&2
    exit 1
  fi
fi
{
  echo "started: $(stamp)"
  echo "build: $(git rev-parse HEAD) $(git status --porcelain --untracked-files=no | wc -l | tr -d ' ') modified files"
  docker info --format 'docker VM: {{.NCPU}} CPUs, {{.MemTotal}} bytes, {{.ServerVersion}}, kernel {{.KernelVersion}}, {{.Architecture}}'
  echo "postgres: $(psqlf -At -c 'SELECT version()' < /dev/null | tr -d '\r')"
  echo "settings: $(psqlf -At -c "SELECT string_agg(name || '=' || setting, ' ' ORDER BY name) FROM pg_settings WHERE name IN ('shared_buffers','work_mem','effective_cache_size','random_page_cost','default_statistics_target','max_parallel_workers_per_gather','jit','fsync')" < /dev/null | tr -d '\r')"
  echo "other containers: $(docker ps --format '{{.Names}}' | grep -v "^$COMPOSE_PROJECT_NAME" | tr '\n' ' ')"
  echo "CYCLES=$CYCLES B_CYCLES=$BCYCLES SECONDS=$SECS clients=8 CountBudget=170ms"
} | tee "$OUT/host.txt"

# 1. Workers off.
echo "s-1294: 1. nava-worker off ($(stamp))"
docker compose stop nava-worker
echo "nava-worker stopped: $(stamp)" >> "$OUT/host.txt"
( while :; do
    echo "$(date -u +%H:%M:%S) load $(docker compose exec -T postgres cut -d' ' -f1-3 /proc/loadavg 2>/dev/null | tr -d '\r') $(docker stats --no-stream --format '{{.Name}}={{.CPUPerc}}' | tr '\n' ' ')"
    sleep 10
  done ) > "$OUT/contention.txt" 2>/dev/null &
sampler=$!

# 2. The replayer.
echo "s-1294: 2. build docs/adr/ADR-006/spikes/s-1294/replay ($(stamp))"
arch=$(docker info --format '{{.Architecture}}')
case "$arch" in x86_64|amd64) goarch=amd64 ;; aarch64|arm64) goarch=arm64 ;; *) echo "unknown arch $arch" >&2; exit 1 ;; esac
# replay/ has no go.mod of its own (a tracked go.mod outside the module set
# fails check-pins, ADR-001-A7 V-7) and docs/ is fenced off from the root
# module: build a copy in bin/ (git-ignored), inside the root module, with
# its pinned pgx and go.sum. The tracked files are //go:build ignore, so
# tools/ci/buildtags makes no docs tag set for them (CI lint); the copy
# rewrites the tag to bench. Never build with -tags ignore: it pulls in the
# stdlib's and x/text's own ignore-tagged generators.
src=bin/s1294-replay-src
rm -rf "$src" && mkdir -p "$src"
for f in "$S"/replay/*.go; do sed '1s|^//go:build ignore$|//go:build bench|' "$f" > "$src/$(basename "$f")"; done
GOOS=linux GOARCH=$goarch CGO_ENABLED=0 go build -tags bench -o bin/s1294-replay "./$src"
docker compose exec -T postgres sh -c 'rm -rf /tmp/s1294 && mkdir -p /tmp/s1294'
docker compose cp bin/s1294-replay postgres:/tmp/s1294/replay
docker compose exec -T -u root postgres chmod 755 /tmp/s1294/replay

# 3. Capture the server's SQL.
echo "s-1294: 3. capture ($(stamp))"
psqlf -q -c "ALTER SYSTEM SET log_min_duration_statement = 0" -c "ALTER SYSTEM SET log_line_prefix = '%m [%p] %u@%d '" -c "SELECT pg_reload_conf()" > /dev/null
sleep 2
since=$(stamp)
NAMES=admin_p1,alice_p1,admin_p3,alice_p3
node "$S/capture.mjs" admin_p1 alice_p1 admin_p3 alice_p3 | tee "$OUT/capture.txt"
sleep 2
logging_off
docker compose logs --no-log-prefix --since "$since" postgres > "$OUT/pg-capture.log"
go run -tags bench "./$src" capture -log "$OUT/pg-capture.log" -names "$NAMES" -out "$OUT/cells.json"
rm -f "$OUT/pg-capture.log"
docker compose cp "$OUT/cells.json" postgres:/tmp/s1294/cells.json
FIELD=$(node -e 'const c = JSON.parse(require("fs").readFileSync(process.argv[1], "utf8"))[0]; process.stdout.write(c.page.args[c.field_arg - 1])' "$OUT/cells.json")
K=$(psqlf -At -c "SELECT ceil(0.02 * count(*))::int FROM records r JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id AND d.key = 'incident' WHERE r.tenant_id = '$TENANT'" < /dev/null | tr -d '\r ')
echo "priority field $FIELD, k = $K (2% of the type)" | tee -a "$OUT/host.txt"

stats() { # what ANALYZE sampled this time
  echo '```'
  psqlf -c "SELECT relname, n_live_tup, last_analyze, last_autoanalyze FROM pg_stat_user_tables WHERE relname IN ('records', 'rfv_num') ORDER BY 1" \
        -c "SELECT attname, n_distinct, correlation, array_length(most_common_vals::text::text[], 1) AS n_mcv, (most_common_vals::text::text[])[1:8] AS mcv, most_common_freqs[1:8] AS mcf FROM pg_stats WHERE tablename = 'rfv_num' AND attname IN ('value', 'field_id') ORDER BY 1" \
        -c "SELECT attname, correlation FROM pg_stats WHERE tablename = 'records' AND attname = 'updated_at'" \
        -c "SELECT statistics_name, most_common_vals, most_common_freqs FROM pg_stats_ext WHERE tablename = 'rfv_num'" < /dev/null 2>&1 | tr -d '\r'
  echo '```'
}

# 4. A: diagnose.
{
  echo "# S-1294 raw: $(git rev-parse --short HEAD), $(stamp)"
  echo
  echo "Rows: 400,000 incidents in tenant A (S21 kit seed). Host: see host.txt. Every time in ms, statement level (nava_app over the Unix socket, QueryExecModeExec)."
  echo
  echo "## A. Diagnose: $CYCLES ANALYZE resamples"
} > "$raw"
i=1
while [ "$i" -le "$CYCLES" ]; do
  echo "s-1294: 4. A cycle $i/$CYCLES ($(stamp))"
  psqlf -q -c "ANALYZE records, rfv_num" < /dev/null
  { echo; echo "## A cycle $i ($(stamp))"; echo; stats; echo; } >> "$raw"
  replay explain -run admin_p1,alice_p1 -label "A$i" >> "$raw"
  replay loop -run admin_p1,alice_p1 -label "A$i" >> "$raw"
  docker compose cp postgres:/tmp/s1294/summary.tsv "$OUT/summary.tsv" >/dev/null
  i=$((i + 1))
done

# 5. B: prototype.
echo "s-1294: 5. B, fixture F1 ($(stamp))"
{ echo; echo "## B. Prototype P1-P3, k = $K"; echo; echo '```'; } >> "$raw"
psqlf -v field="$FIELD" -v op=add < "$S/fixtures.sql" | tr -d '\r' >> "$raw"
echo '```' >> "$raw"
j=1
while [ "$j" -le "$BCYCLES" ]; do
  echo "s-1294: 5. B cycle $j/$BCYCLES ($(stamp))"
  psqlf -q -c "ANALYZE records, rfv_num" < /dev/null
  { echo; echo "## B cycle $j ($(stamp))"; echo; stats; echo; } >> "$raw"
  for proto in "" "-proto"; do
    # shellcheck disable=SC2086 # proto is one flag or none
    replay explain -run admin_p1,alice_p1,admin_p3,alice_p3 -k "$K" $proto -label "B$j" >> "$raw"
    # shellcheck disable=SC2086
    replay explain -run admin_p1,alice_p1 -value 101 -suffix @F1 -k "$K" $proto -label "B$j" >> "$raw"
    # shellcheck disable=SC2086
    replay loop -run admin_p1,alice_p1,admin_p3,alice_p3 -k "$K" $proto -label "B$j" >> "$raw"
    # shellcheck disable=SC2086
    replay loop -run admin_p1,alice_p1 -value 101 -suffix @F1 -k "$K" $proto -label "B$j" >> "$raw"
  done
  docker compose cp postgres:/tmp/s1294/summary.tsv "$OUT/summary.tsv" >/dev/null
  j=$((j + 1))
done
psqlf -v field="$FIELD" -v op=drop < "$S/fixtures.sql" > /dev/null
FIELD=
psqlf -q -c "ANALYZE rfv_num" < /dev/null
echo "finished: $(stamp)" >> "$OUT/host.txt"
echo "s-1294: done; $raw and $OUT/summary.tsv ($(stamp))"
