#!/bin/sh
# scripts/dev/up <task-id> (TICK-1256): Keycloak, OpenObserve and Prometheus on
# InstaBox (local Docker as the fallback) and this task's local stack wired to
# them. Reads INSTABOX_API_KEY, INSTABOX_API_KEY_2, ... from the environment
# only. See docs/operator/remote-infra-instabox.md. Developer tooling: CI and
# `make stack-*` never use it.
set -eu
[ $# -eq 1 ] || { echo "usage: scripts/dev/up.sh <task-id>" >&2; exit 2; }
cd "$(dirname "$0")/../.."
[ -f deploy/compose/certs/ca.pem ] || make dev-ca
make dev-secret-keys
exec go run ./tools/dev/kcpool up "$1"
