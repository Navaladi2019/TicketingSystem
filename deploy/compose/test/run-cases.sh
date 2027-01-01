#!/bin/sh
# The stack-test registry, derived from the files in cases/. Each case carries one header line:
#   # stack-case: job=<stack|stack-stories|stack-db|stack-internal|none>[,<job>] order=<n> mode=<serial|parallel> [area=<keycloak|pgbouncer|db>] [tier=smoke]
#                [profile=operator]
# job: the CI stack that runs it (none: by name only). stack-stories (TICK-1979) is a CI job of its own, on full
# runs only: the slowest story kits, on a stack that has seen no other case, so each seeds what it needs.
# TestEveryCaseRunsOnceInAFullRun fails when a case would run in no job, or in two. order: run order, lower first; the
# default is 20; cases that stop or restart services sort after the read-only ones.
# mode: parallel cases only read the stack, so `PARALLEL=1` runs them at once.
# area (TICK-563): the service the case tests. `run` skips it unless AREAS names that area
# (AREAS: all, the default, none, or a comma list; CI sets it from cichanged -areas). A case
# without area= always runs: identity_attacks and every tenant-isolation case have none.
# tier (TICK-652): smoke marks the cases a fast CI run keeps. `run` with STACK_TIER=smoke runs
# only those, still filtered by AREAS, and prints "SKIP <case> (full tier, ...)" for the rest;
# STACK_TIER unset or all (the default, as on a laptop) runs every case. ci.yml sets
# STACK_TIER=smoke on a pull request with ci:run, on a pull request into a story branch and on a
# push to main, and all on a full run (the daily run on main, ci:full, a manual run): the stack
# job's STACK_TIER expression, not CI_FULL, which also covers story-branch pull requests.
# profile (TICK-696): operator marks a case that needs a service of compose.yaml's operator
# profile (temporal-ui, openobserve, prometheus) up. `profiles` prints operator when a case that
# runs under AREAS and STACK_TIER has it, nothing otherwise; make/stack.mk sets COMPOSE_PROFILES
# from it when STACK_TIER is set (CI), so a fast run neither pulls nor starts those three.
# TestOperatorServicesNeedTheProfile fails when a case names one without profile=operator.
#
#   run-cases.sh list <jobs>              case names in run order (<jobs>: a comma list, or all)
#   run-cases.sh registry                 the registry as YAML
#   run-cases.sh run <jobs>               run them; stops at the first failed serial case
#   run-cases.sh check                    every case has a valid header
#   run-cases.sh profiles <jobs>          the compose profiles the selected cases need (operator or nothing)
# A bad header (missing, unknown key, job, area, tier or profile, non-numeric order, bad mode) makes every command
# exit 1 naming the file, never a silent skip. CASES_DIR overrides cases/ (the tests use it).
# CI calls `make stack-tests JOB=<job>`; a failure names the case.
set -eu
dir=$(cd "$(dirname "$0")" && pwd)
cases=${CASES_DIR:-$dir/cases}
die() { echo "run-cases: $*" >&2; exit 1; }

# TABLE: "order name mode jobs area tier profile" rows (area, tier and profile - for none), sorted. Built in this shell (not a pipeline's last
# stage) so a bad header stops the command.
load() {
    rows=$(
        for f in "$cases"/*.sh; do
            [ -f "$f" ] || die "no cases in $cases"
            n=$(basename "$f" .sh)
            h=$(sed -n 's/^# stack-case: //p' "$f" | head -n 1)
            [ -n "$h" ] || die "$f has no '# stack-case:' header"
            j=; o=20; m=serial; a=-; ti=-; pr=-
            for kv in $h; do
                case $kv in
                job=*) j=${kv#job=} ;;
                order=*) o=${kv#order=} ;;
                mode=*) m=${kv#mode=} ;;
                area=*) a=${kv#area=} ;;
                tier=*) ti=${kv#tier=} ;;
                profile=*) pr=${kv#profile=} ;;
                *) die "$f: unknown header field '$kv'" ;;
                esac
            done
            [ -n "$j" ] || die "$f: no job="
            for one in $(echo "$j" | tr ',' ' '); do
                case $one in stack|stack-stories|stack-db|stack-internal|none) ;; *) die "$f: unknown job '$one'" ;; esac
            done
            case $o in ''|*[!0-9]*) die "$f: order '$o' is not a number" ;; esac
            case $m in serial|parallel) ;; *) die "$f: mode '$m' is not serial or parallel" ;; esac
            case $a in -|keycloak|pgbouncer|db) ;; *) die "$f: unknown area '$a'" ;; esac
            case $ti in -|smoke) ;; *) die "$f: unknown tier '$ti'" ;; esac
            case $pr in -|operator) ;; *) die "$f: unknown profile '$pr'" ;; esac
            printf '%s %s %s %s %s %s %s\n' "$o" "$n" "$m" "$j" "$a" "$ti" "$pr"
        done
    ) || exit 1
    [ -n "$rows" ] || die "no cases in $cases"
    TABLE=$(printf '%s\n' "$rows" | sort -k1,1n -k2,2)
}

# rows <jobs>: the table rows of the cases that run in <jobs> (a comma list, or all)
rows() {
    printf '%s\n' "$TABLE" | awk -v want="$1" '
        BEGIN { n = split(want, w, ",") }
        { m = split($4, j, ","); ok = 0
          for (a = 1; a <= m; a++) { if (want == "all" && j[a] != "none") ok = 1; for (b = 1; b <= n; b++) if (j[a] == w[b]) ok = 1 }
          if (ok) print }'
}

# areas_check: AREAS is all, none, or a comma list of known areas.
areas_check() {
    case ${AREAS:-all} in all|none) return 0 ;; esac
    for one in $(echo "$AREAS" | tr ',' ' '); do
        case $one in keycloak|pgbouncer|db) ;; *) die "AREAS: unknown area '$one'" ;; esac
    done
}

# tier_check: STACK_TIER is all or smoke (TICK-652).
tier_check() {
    case ${STACK_TIER:-all} in all|smoke) ;; *) die "STACK_TIER: '$STACK_TIER' is not all or smoke" ;; esac
}

# touched <rows> [skip]: the rows that run under AREAS (no area, or an area AREAS names) and
# STACK_TIER (all, or the case is tier=smoke); with skip, one SKIP line for each of the others.
# The tier reason wins: a fast run skips a full-tier case whatever its area (TICK-652).
touched() {
    printf '%s\n' "$1" | awk -v areas="${AREAS:-all}" -v tier="${STACK_TIER:-all}" -v skip="${2:-}" '
        BEGIN { n = split(areas, w, ","); for (i = 1; i <= n; i++) on[w[i]] = 1 }
        NF { intier = (tier == "all" || $6 == tier)
             inarea = ($5 == "-" || areas == "all" || ($5 in on))
             if (skip == "" && intier && inarea) print
             if (skip != "" && !intier) printf "SKIP %s (full tier, STACK_TIER=%s)\n", $2, tier
             else if (skip != "" && !inarea) printf "SKIP %s (area %s not touched)\n", $2, $5 }'
}

# profiles <jobs>: operator when a case that runs in <jobs> under AREAS and STACK_TIER has
# profile=operator, nothing otherwise (TICK-696).
profiles() {
    areas_check
    tier_check
    touched "$(rows "$1")" | awk '$7 == "operator" { print "operator"; exit }'
}

# names <jobs> [mode]
names() { rows "$1" | awk -v mode="${2:-}" 'mode == "" || $3 == mode { print $2 }'; }

run_case() { # name: its output in a log group, status returned
    printf '::group::stack case %s\n' "$1"
    st=0; sh "$cases/$1.sh" || st=$?
    printf '::endgroup::\n'
    [ "$st" -eq 0 ] || printf '::error title=stack case failed::%s (exit %s)\n' "$1" "$st"
    return "$st"
}

failed=
run_serial() { # names: in order, stops at the first failure
    for c in $1; do
        run_case "$c" || { failed="$failed $c"; return 1; }
    done
}

run_parallel() { # names: at once, each output printed whole when it ends
    tmp=$(mktemp -d)
    for pc in $1; do
        ( run_case "$pc" >"$tmp/$pc.log" 2>&1 ) & echo $! >"$tmp/$pc.pid"
    done
    st=0
    for pc in $1; do
        wait "$(cat "$tmp/$pc.pid")" || { st=1; failed="$failed $pc"; }
        cat "$tmp/$pc.log"
    done
    rm -rf "$tmp"
    return "$st"
}

run() {
    areas_check
    tier_check
    whole=$(rows "$1")
    [ -n "$whole" ] || die "no case runs in job '$1'"
    touched "$whole" skip
    r=$(touched "$whole")
    if [ -z "$r" ]; then printf 'ok: every stack case in %s skipped (AREAS=%s STACK_TIER=%s)\n' "$1" "${AREAS:-all}" "${STACK_TIER:-all}"; return 0; fi
    # names and rows below read TABLE: keep only the cases that run.
    TABLE=$r
    if [ "${PARALLEL:-}" = 1 ]; then
        # The serial cases that sort before the first parallel one (healthy) gate the parallel
        # group, which runs next; the rest of the serial cases follow it.
        minp=$(printf '%s\n' "$r" | awk '$3 == "parallel" { print $1; exit }')
        if [ -z "$minp" ]; then
            run_serial "$(names "$1")" || true
        else
            pre=$(printf '%s\n' "$r" | awk -v m="$minp" '$3 == "serial" && $1 + 0 < m + 0 { print $2 }')
            post=$(printf '%s\n' "$r" | awk -v m="$minp" '$3 == "serial" && $1 + 0 >= m + 0 { print $2 }')
            run_serial "$pre" && run_parallel "$(names "$1" parallel)" && run_serial "$post" || true
        fi
    else
        run_serial "$(names "$1")" || true
    fi
    if [ -n "$failed" ]; then printf 'FAILED stack cases:%s\n' "$failed" >&2; return 1; fi
    printf 'ok: stack cases passed (%s)\n' "$1"
}

load
case ${1:-} in
list) names "${2:?jobs}" "${3:-}" ;;
registry) printf '%s\n' "$TABLE" | awk '{ printf "- name: %s\n  make: %s\n  serial: %s\n  order: %s\n  ci_jobs: [%s]\n", $2, "stack-test-" $2, ($3 == "serial" ? "true" : "false"), $1, $4; if ($5 != "-") printf "  area: %s\n", $5; if ($6 != "-") printf "  tier: %s\n", $6; if ($7 != "-") printf "  profile: %s\n", $7 }' ;;
run) run "${2:?jobs}" ;;
profiles) profiles "${2:?jobs}" ;;
check) echo "ok: $(printf '%s\n' "$TABLE" | wc -l | tr -d ' ') cases" ;;
*) echo "usage: run-cases.sh list|registry|run|check|profiles" >&2; exit 1 ;;
esac
