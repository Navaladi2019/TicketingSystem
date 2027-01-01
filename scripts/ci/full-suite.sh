#!/bin/sh
# make check-full-suite (TICK-638): the full-suite job of the ci workflow on a
# pull request into a TICK-* story branch. RESULTS lists job=result for every
# suite job (the workflow passes needs.<job>.result). Fails unless every one
# of them is success: on a story-branch pull request every job must run, so a
# skipped job is not green, and neither is a missing one.
#
# One exception (TICK-695): temporal-server may be skipped when the changes
# job decided the module did not change (TEMPORAL_SERVER=false, the
# needs.changes.outputs.temporal_server of make ci-temporal-server-changed).
# The module has its own go.mod; the story -> main PR still runs the job
# whenever the story touched it.
#
# The same exception for sdk (TICK-827): skipped when the changes job found
# neither the API nor the SDK changed (SDK=false, the
# needs.changes.outputs.sdk of make ci-sdk-changed).
#
# And for widget (TICK-832): skipped when the changes job found neither widget/
# nor sdk/ts changed (WIDGET=false, the needs.changes.outputs.widget of
# make ci-widget-changed).
#
# And for console (TICK-1378): the console job runs on the widget job's rule
# (needs.changes.outputs.widget), so it may be skipped exactly when widget may
# (WIDGET=false).
#
# And for agent-temporal (TICK-1354): skipped when the changes job found no
# input of the agent host changed (AGENT_TEMPORAL=false, the
# needs.changes.outputs.agent_temporal of make ci-agent-temporal-changed).
#
# And for isolation (TICK-1003): the tenant isolation suite's job runs when
# the changes job's full output is true (FULL, from make ci-stages). Since
# TICK-1031 that output is true on every story-branch pull request, so in
# the workflow this exception no longer fires there; it stays so FULL=false
# keeps its meaning if the job is ever reused.
#
# And for stack-stories (TICK-1979): its cases run on full runs only, so it may
# be skipped when the changes job decided so (STACK_STORIES=false, the
# needs.changes.outputs.stack_stories).
set -eu

want="changes lint unit temporal-server agent-temporal integration integration-solo isolation commit-check-budget stack stack-stories coverage sdk widget console"
results=" ${RESULTS:-} "
bad=0
for job in $want; do
    case "$results" in
        *" $job=success "*) echo "full-suite: $job: success" ;;
        *" $job=skipped "*)
            if [ "$job" = temporal-server ] && [ "${TEMPORAL_SERVER:-}" = false ]; then
                echo "full-suite: $job: skipped, the module did not change (TICK-695)"
            elif [ "$job" = agent-temporal ] && [ "${AGENT_TEMPORAL:-}" = false ]; then
                echo "full-suite: $job: skipped, no input of the agent host changed (TICK-1354)"
            elif [ "$job" = sdk ] && [ "${SDK:-}" = false ]; then
                echo "full-suite: $job: skipped, neither the API nor the SDK changed (TICK-827)"
            elif [ "$job" = widget ] && [ "${WIDGET:-}" = false ]; then
                echo "full-suite: $job: skipped, neither widget/ nor sdk/ts changed (TICK-832)"
            elif [ "$job" = console ] && [ "${WIDGET:-}" = false ]; then
                echo "full-suite: $job: skipped, no frontend input changed (TICK-1378, the widget rule)"
            elif [ "$job" = isolation ] && [ "${FULL:-}" = false ]; then
                echo "full-suite: $job: skipped, FULL=false (TICK-1003)"
            elif [ "$job" = stack-stories ] && [ "${STACK_STORIES:-}" = false ]; then
                echo "full-suite: $job: skipped, not a full run (TICK-1979)"
            else
                echo "full-suite: $job: skipped, want success" >&2
                bad=1
            fi
            ;;
        *" $job="*)
            r=${results#*" $job="}
            r=${r%% *}
            echo "full-suite: $job: $r, want success" >&2
            bad=1
            ;;
        *)
            echo "full-suite: $job: no result, want success" >&2
            bad=1
            ;;
    esac
done
if [ "$bad" = 1 ]; then
    echo "full-suite: a pull request into a story branch runs every job; a skipped job is not green (TICK-638; temporal-server only when the module changed, TICK-695; agent-temporal only when the agent host changed, TICK-1354; sdk only when the API or SDK changed, TICK-827; widget and console only when a frontend input changed, TICK-832, TICK-1378; isolation and stack-stories only on a full run, TICK-1003, TICK-1979)" >&2
    exit 1
fi
echo "full-suite: every job succeeded"
