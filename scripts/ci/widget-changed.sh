#!/bin/sh
# make ci-widget-changed (TICK-832, ADR-007 D7, RFC-017 CI-E13): whether the ci
# workflow's widget job (lint, tests, build, the one-chunk check on the CDN
# bundle) runs. Same rules as make ci-sdk-changed.
#
# Prints true or false; with GITHUB_OUTPUT set, also writes widget=true|false
# there. Reasons go to stderr.
#
#   CI_FULL=1       a full run (ci:full, a manual run, the daily run): true,
#                   even with CI_LINT_ONLY=1.
#   CI_LINT_ONLY=1  a pull request without ci:run: false.
#   PUSH_BEFORE     a push to main: the diff is PUSH_BEFORE..HEAD. An unknown
#                   or all-zero commit runs the job.
#   CI_ALL=1        without PUSH_BEFORE (a manual run on main): true.
#   otherwise       the diff from the merge base with BASE (default
#                   origin/main). A pull request into a TICK-* story branch
#                   diffs against the story branch, so a task PR that touches
#                   neither the API nor the SDK skips the job; the full-suite
#                   job accepts that skip only when this script said false.
#
# Inputs (whole files): widget/, sdk/ts/ (the widget builds on it), ui/ and the root
# npm manifests (the job also runs the ui gallery, TICK-1373), examples/host-app/
# (the sample host the cross-origin Playwright run serves, TICK-838), make/widget.mk,
# console/ and make/console.mk (the console job runs on this rule, TICK-1377, TICK-1378), the
# bundled OpenAPI spec (the console's HAR contract, CI-C1), internal/consolebundle and
# tools/ci/consoleembed (the console job's hashed-asset and embed checks), operator-console/
# (the console job builds and embeds it, ADR-016 D11), portal/ and internal/portalbundle (the console job
# tests and embeds the support page, TICK-1538),
# this script, and .github/workflows/ci.yml.
set -eu

say() {
    echo "ci-widget-changed: $2" >&2
    echo "$1"
    [ -z "${GITHUB_OUTPUT:-}" ] || echo "widget=$1" >>"$GITHUB_OUTPUT"
    exit 0
}

[ "${CI_FULL:-}" != 1 ] || say true "CI_FULL=1 (full run)"
[ "${CI_LINT_ONLY:-}" != 1 ] || say false "CI_LINT_ONLY=1 (no ci:run label)"

if [ -n "${PUSH_BEFORE:-}" ]; then
    case $PUSH_BEFORE in
        *[!0]*) ;;
        *) say true "push with no earlier commit ($PUSH_BEFORE)" ;;
    esac
    git cat-file -e "$PUSH_BEFORE^{commit}" 2>/dev/null || say true "push base $PUSH_BEFORE not in this checkout"
    from=$PUSH_BEFORE
elif [ "${CI_ALL:-}" = 1 ]; then
    say true "CI_ALL=1 without a push base (manual run on main)"
else
    base=${BASE:-origin/main}
    from=$(git merge-base "$base" HEAD) || { echo "ci-widget-changed: no merge base with $base; fetch it first" >&2; exit 2; }
fi

files=$(git diff --name-only --no-renames "$from" HEAD -- \
    widget sdk/ts tokens ui forms-core console operator-console portal package.json package-lock.json examples/host-app make/widget.mk make/console.mk api/openapi.bundled.yaml internal/consolebundle internal/portalbundle tools/ci/consoleembed scripts/ci/widget-changed.sh .github/workflows/ci.yml)
[ -z "$files" ] || say true "changed: $(echo "$files" | paste -s -d ' ' -)"
say false "no widget or SDK input changed since $from"
