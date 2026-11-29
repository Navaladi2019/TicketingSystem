#!/bin/sh
# S21b acceptance walk (TICK-1010, PLAN-007-A1 T-A1-4; story TICK-1006,
# ADR-006-A1 A1-4 and A1-7). Run from the repository root on a fresh, healthy
# stack of this checkout's images, with Prometheus (operator profile) up:
#   make dev-ca
#   export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
#   sh scripts/acceptance/fresh-stack.sh
#   docker compose --profile operator up -d --wait --no-build prometheus
#   sh docs/acceptance/S21b/run.sh 2>&1 | tee docs/acceptance/S21b/fresh-stack-run.txt
# Criterion 1: the metric by row_acl (kit.mjs metric). Criterion 2: one
# forced slow list and its log line (lock.sql, kit.mjs slow-request,
# slow-line). Criterion 3: promtool test rules. Criterion 4: the S1/S2 rows
# of docs/budgets.md. Prints no token or password; exit status is non-zero
# on any failure.
set -eu
MSYS_NO_PATHCONV=1
export MSYS_NO_PATHCONV
T=docs/acceptance/S21b/tools
FAILED=
step() { printf '\n== %s (%s)\n' "$*" "$(date -u +%Y-%m-%dT%H:%M:%SZ)"; }
psqlf() {
  docker compose exec -T postgres sh -c \
    'PGPASSWORD=$(cat /run/pg_superuser_password) exec psql -X -U pgadmin -d nava -v ON_ERROR_STOP=1 "$@"' psql "$@"
}
slow_lines() { docker compose logs --no-log-prefix nava-core 2>/dev/null | grep -c 'records list slow' || true; }

step "build: $(git rev-parse HEAD), images nava/*:${NAVA_IMAGE_TAG:-?}"
sh scripts/acceptance/check-images.sh
docker compose ps --format '{{.Service}} {{.State}}' prometheus | grep -q 'prometheus running' ||
  { echo "s21b: Prometheus is not up: docker compose --profile operator up -d --wait --no-build prometheus" >&2; exit 2; }

step "seed tenants A and B"
env -u MSYS_NO_PATHCONV sh docs/acceptance/guide/tools/seed.sh | tail -3

step "setup: flag s21b_site_code, wait for ready, 300 incidents through the API"
node "$T/kit.mjs" setup

step "criterion 1: nava_records_list_data_filter_seconds by row_acl, no other label"
node "$T/kit.mjs" metric || FAILED="$FAILED c1"

step "criterion 2: LOCK TABLE rfv_text IN ACCESS EXCLUSIVE MODE for 500 ms while one filtered list runs"
before=$(slow_lines)
echo "\"records list slow\" lines in the nava-core log before: $before"
logs_from=$(docker compose logs --no-log-prefix nava-core 2>/dev/null | wc -l)
psqlf < "$T/lock.sql" > lock.out 2>&1 &
LOCKER=$!
i=0
until [ "$(psqlf -At -c "SELECT count(*) FROM pg_locks WHERE relation = 'rfv_text'::regclass AND mode = 'AccessExclusiveLock' AND granted" < /dev/null)" = 1 ]; do
  i=$((i + 1)); [ $i -lt 100 ] || { echo "s21b: the lock was never granted" >&2; kill $LOCKER; exit 1; }
  sleep 0.1
done
echo "ACCESS EXCLUSIVE on rfv_text granted"
node "$T/kit.mjs" slow-request || FAILED="$FAILED c2-request"
wait $LOCKER || FAILED="$FAILED c2-lock"
grep -E 's21b lock|ERROR' lock.out || true
rm -f lock.out
sleep 1
docker compose logs --no-log-prefix nava-core 2>/dev/null | tail -n +"$((logs_from + 1))" > slow-new.log
echo "\"records list slow\" lines in the nava-core log after: $(slow_lines)"
node "$T/kit.mjs" slow-line slow-new.log || FAILED="$FAILED c2"
rm -f slow-new.log

step "criterion 3: promtool test rules (RecordsDataFilterListSlow, TICK-1008)"
img=$(docker compose config --images prometheus 2>/dev/null | head -1)
img=${img:-prom/prometheus:v3.7.3}
here=$(pwd -W 2>/dev/null || pwd)
promtool() { docker run --rm --network none --entrypoint promtool -v "$here/$1:/p:ro" -w /p/tests "$img" test rules records_test.yml; }
echo "the RecordsDataFilterListSlow cases in deploy/compose/prometheus/tests/records_test.yml:"
grep -nE '^  # [0-9.]+ % over 350 ms' deploy/compose/prometheus/tests/records_test.yml
if promtool deploy/compose/prometheus; then echo "promtool ($img): PASS"; else FAILED="$FAILED c3"; fi
# The test bites: the same cases against a copy of the rule with its 1 %
# threshold moved to 3 % must fail (the 2 % case then never fires).
mut=$(mktemp -d .s21b-promtool.XXXXXX)
mkdir -p "$mut/rules" "$mut/tests"
cp deploy/compose/prometheus/tests/records_test.yml "$mut/tests/"
awk '/alert: RecordsDataFilterListSlow/ { a = 1 } a && /\) > 0\.01$/ { sub(/0\.01$/, "0.03"); a = 0 } { print }'   deploy/compose/prometheus/rules/records.yml > "$mut/rules/records.yml"
if cmp -s deploy/compose/prometheus/rules/records.yml "$mut/rules/records.yml"; then
  echo "s21b: the mutant is identical to the rule" >&2; FAILED="$FAILED c3-mutant"
elif promtool "$mut" > "$mut/out.txt" 2>&1; then
  echo "s21b: promtool passed against the 3 % mutant" >&2; FAILED="$FAILED c3-mutant"
else
  echo "promtool against the rule with 3 % instead of 1 %: FAILED as it must:"
  grep -E 'alertname: RecordsDataFilterListSlow|FAILED' "$mut/out.txt" | head -6
fi
rm -rf "$mut"

step "criterion 4: the S1/S2 rows of docs/budgets.md (A1-7)"
if grep -n 'S1 band edge (5%, 10%, 20%) and S2 ACL breadth' docs/budgets.md | cut -c1-400; then
  echo "budgets: the S1/S2 row is present"
else
  echo "budgets: no S1/S2 row" >&2; FAILED="$FAILED c4"
fi

if [ -n "$FAILED" ]; then echo "s21b: FAILED:$FAILED at $(git rev-parse HEAD)" >&2; exit 1; fi
echo "s21b: PASS at $(git rev-parse HEAD)"
