#!/bin/sh
# scripts/dev/down <task-id> [-purge] (TICK-1256): stops this task's local stack,
# its Keycloak and its forwards, releases its lease, and stops the box when it
# was the last lease on a box this tool created. Never touches another task's
# containers or a box it did not create. -purge also removes the local stack's
# volumes.
set -eu
[ $# -ge 1 ] || { echo "usage: scripts/dev/down.sh <task-id> [-purge]" >&2; exit 2; }
cd "$(dirname "$0")/../.."
task=$1
shift
exec go run ./tools/dev/kcpool down "$@" "$task"
