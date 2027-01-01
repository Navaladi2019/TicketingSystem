#!/bin/sh
# make check-stack-verdict (TICK-1979): the ci workflow's stack-verdict job,
# which reports the required check "stack". The stack cases run in two jobs,
# stack and stack-stories; this fails unless each did what the changes job
# decided: success when it was needed, success or skipped when it was not.
#
#   CHANGES       needs.changes.result
#   NEED_STACK    needs.changes.outputs.stack: true or false
#   NEED_STORIES  needs.changes.outputs.stack_stories: true on a full run
#   STACK         needs.stack.result
#   STORIES       needs.stack-stories.result
set -eu

bad=0
if [ "${CHANGES:-}" != success ]; then
    echo "stack-verdict: changes: ${CHANGES:-no result}, want success" >&2
    bad=1
fi
verdict() { # job, needed, result
    case "$2:$3" in
        true:success | false:success) echo "stack-verdict: $1: success" ;;
        false:skipped) echo "stack-verdict: $1: skipped, this run does not need it" ;;
        *)
            echo "stack-verdict: $1: ${3:-no result} (needed: ${2:-no decision})" >&2
            bad=1
            ;;
    esac
}
verdict stack "${NEED_STACK:-}" "${STACK:-}"
verdict stack-stories "${NEED_STORIES:-}" "${STORIES:-}"
exit "$bad"
