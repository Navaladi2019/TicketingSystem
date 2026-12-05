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

step "cross-tenant: tenant B sees none of tenant A's series or lines"
docker compose logs --no-log-prefix nava-core 2>/dev/null > core-all.log
node "$T/kit.mjs" cross-tenant core-all.log || FAILED="$FAILED cross-tenant"
rm -f core-all.log

step "criterion 3: promtool test rules (RecordsDataFilterListSlow, TICK-1008)"
img=$(docker compose config --images prometheus 2>/dev/null | head -1)
img=${img:-prom/prometheus:v3.7.3}
here=$(pwd -W 2>/dev/null || pwd)
promtool() { docker run --rm --network none --entrypoint promtool -v "$here/$1:/p:ro" -w /p/tests "$img" test rules "$2"; }
tests=deploy/compose/prometheus/tests/records_test.yml
echo "the RecordsDataFilterListSlow cases in $tests:"
grep -nE '^  # [0-9.]+ % over 350 ms' "$tests" || true
if promtool deploy/compose/prometheus records_test.yml; then echo "promtool ($img): PASS"; else FAILED="$FAILED c3"; fi
# Each criterion-3 case on its own: the sustained 2 % case and the sustained
# 0.5 % case are cut out of records_test.yml into a test file of one case.
# Each must pass against the rule and FAIL against a copy of the rule whose
# 1 % threshold is moved past it (3 %: the 2 % case never fires; 0.4 %: the
# 0.5 % case fires). A case that is missing, emptied or loosened fails here.
case_only() { # <pct> <dir>: the case whose comment starts "# <pct> % over 350 ms sustained"
  awk -v c="  # $1 % over 350 ms sustained" '
    !t { print; if ($0 == "tests:") t = 1; next }
    index($0, c) == 1 { on = 1; cmt = 1; print; next }
    on && /^  # / && !cmt { exit }
    on { print; cmt = ($0 ~ /^  # /) }' "$tests" > "$2/tests/case.yml"
  # Exactly one case: one case comment, one input block, and it tests the alert.
  sed '1,/^tests:$/d' "$2/tests/case.yml" > "$2/body.txt"
  [ "$(grep -c '% over 350 ms' "$2/body.txt")" = 1 ] &&
    [ "$(grep -c '^  - interval' "$2/body.txt")" = 1 ] &&
    grep -q 'alertname: RecordsDataFilterListSlow' "$2/body.txt"
}
isolated() { # <pct> <mutant threshold> <what it shows>
  mut=$(mktemp -d .s21b-promtool.XXXXXX)
  mkdir -p "$mut/rules" "$mut/tests"
  cp deploy/compose/prometheus/rules/records.yml "$mut/rules/"
  if ! case_only "$1" "$mut"; then
    echo "s21b: no sustained $1 % RecordsDataFilterListSlow case in $tests" >&2; FAILED="$FAILED c3-case-$1"
  elif ! promtool "$mut" case.yml > "$mut/out.txt" 2>&1; then
    cat "$mut/out.txt"; echo "s21b: the $1 % case alone fails against the rule" >&2; FAILED="$FAILED c3-case-$1"
  else
    echo "the $1 % case alone ($(grep -c 'eval_time' "$mut/tests/case.yml") evals) against the rule: SUCCESS"
    awk -v t="$2" '/alert: RecordsDataFilterListSlow/ { a = 1 } a && /\) > 0\.01$/ { sub(/0\.01$/, t); a = 0 } { print }' \
      deploy/compose/prometheus/rules/records.yml > "$mut/rules/records.yml"
    if cmp -s deploy/compose/prometheus/rules/records.yml "$mut/rules/records.yml"; then
      echo "s21b: the $2 mutant is identical to the rule" >&2; FAILED="$FAILED c3-mutant-$2"
    elif promtool "$mut" case.yml > "$mut/out.txt" 2>&1; then
      echo "s21b: the $1 % case passes against the rule with $2 instead of 0.01 ($3 is not guarded)" >&2; FAILED="$FAILED c3-mutant-$2"
    else
      echo "the $1 % case against the rule with $2 instead of 0.01: FAILED as it must ($3):"
      grep -E 'alertname: RecordsDataFilterListSlow|FAILED' "$mut/out.txt" | head -6
    fi
  fi
  rm -rf "$mut"
}
isolated 2 0.03 "firing at 2 %"
isolated 0.5 0.004 "silent at 0.5 %"

step "criterion 4: the S1/S2 row of docs/budgets.md and the A1-7 outcome"
row=$(grep 'S1 band edge (5%, 10%, 20%) and S2 ACL breadth' docs/budgets.md || true)
if [ -z "$row" ]; then
  echo "budgets: no S1/S2 row" >&2; FAILED="$FAILED c4"
else
  printf '%s\n' "$row" | cut -c1-300
  # Every band, operator, ACL arm, the plan reference and a scored value.
  for want in '5%' '10%' '20%' 'num lt' 'text eq' 'with ACL' 'without ACL' \
              '6%' '26%' '50%' 'field-index-measured.md` § TICK-1009'; do
    case $want in
      *[0-9]%) found=$(printf '%s' "$row" | grep -cE "(^|[^0-9.])$want" || true) ;; # 5% is not 25% or 0.5%
      *) found=$(printf '%s' "$row" | grep -cF -- "$want" || true) ;;
    esac
    if [ "$found" -gt 0 ]; then echo "budgets row has: $want"
    else echo "s21b: the S1/S2 row lacks: $want" >&2; FAILED="$FAILED c4"; fi
  done
  scored=$(printf '%s' "$row" | grep -oE '[0-9]+\.[0-9] ms' | head -3 | tr '\n' ' ')
  if [ -n "$scored" ]; then echo "budgets row has scored values: $scored..."
  else echo "s21b: the S1/S2 row has no scored value (NNN.N ms)" >&2; FAILED="$FAILED c4"; fi
fi
if grep -q '\*\*A1-7 outcome:\*\*' docs/acceptance/S21b/README.md; then echo "README states the A1-7 outcome"
else echo "s21b: the README does not state the A1-7 outcome" >&2; FAILED="$FAILED c4-readme"; fi

if [ -n "$FAILED" ]; then echo "s21b: FAILED:$FAILED at $(git rev-parse HEAD)" >&2; exit 1; fi
echo "s21b: PASS at $(git rev-parse HEAD)"
