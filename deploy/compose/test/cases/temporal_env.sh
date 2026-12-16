#!/bin/sh
# stack-case: job=stack order=10 mode=parallel tier=smoke
set -eu
. "$(dirname "$0")/../case-env.sh"

# The Temporal server image has no default environment (ADR-020 D3, CI-5):
# started without arguments it must not fall back to the in-memory development
# configuration, so it exits non-zero and lists the choices.
t_temporal_env() {
    want="--env is required; choose one of: development, production"
    # timeout: an image that falls back to a default would serve until killed.
    rc=0
    out=$(timeout 60 docker run --rm "$TEMPORAL_IMAGE" 2>&1) || rc=$?
    [ "$rc" -ne 0 ] || fail "$TEMPORAL_IMAGE with no arguments exited 0: $out"
    case $out in
        *"$want"*) ;;
        *) fail "$TEMPORAL_IMAGE with no arguments (exit $rc) did not print \"$want\": $out" ;;
    esac
    pass "the Temporal server image refuses to start without --env and lists the choices"
}

t_temporal_env
