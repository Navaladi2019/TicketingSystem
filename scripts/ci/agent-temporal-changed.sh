#!/bin/sh
# make ci-agent-temporal-changed (TICK-1354): whether the ci workflow's
# agent-temporal job (make agent-temporal-test: the agent host on a real
# Temporal server) runs. The rules of make ci-sdk-changed (TICK-827), with other
# inputs; that script's header explains CI_FULL, CI_LINT_ONLY, PUSH_BEFORE,
# CI_ALL and BASE.
#
# Prints true or false; with GITHUB_OUTPUT set, also writes
# agent_temporal=true|false there. Reasons go to stderr.
#
# Inputs: the agent host, the interpreter that starts it, the worker guard and
# the outbox, go.mod (the SDK, ADK and its add-on), docs/pins.md (the server's
# version, TICK-1355), and the job itself.
set -eu

say() {
    echo "ci-agent-temporal-changed: $2" >&2
    echo "$1"
    [ -z "${GITHUB_OUTPUT:-}" ] || echo "agent_temporal=$1" >>"$GITHUB_OUTPUT"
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
    from=$(git merge-base "$base" HEAD) || { echo "ci-agent-temporal-changed: no merge base with $base; fetch it first" >&2; exit 2; }
fi

files=$(git diff --name-only --no-renames "$from" HEAD -- \
    internal/ai/agent internal/workflow/interp internal/workerguard internal/outbox go.mod docs/pins.md \
    make/workflow.mk scripts/ci/agent-temporal-changed.sh scripts/ci/agent-temporal-test.sh scripts/ci/agent-temporal-test.yaml .github/workflows/ci.yml)
[ -z "$files" ] || say true "changed: $(echo "$files" | paste -s -d ' ' -)"
say false "no input of the agent host changed since $from"
