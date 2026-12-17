#!/bin/sh
# TICK-1472: the registry images of the compose stack about to start
# (COMPOSE_FILE, COMPOSE_PROFILES), through pull-images.sh, so compose finds
# each one locally and asks no registry. Left out: the images built here
# (nava/*) and OpenObserve, which compose.yaml pins by digest and
# make openobserve-pull fetches.
set -eu
images=$(docker compose config --images)
images=$(printf '%s\n' "$images" | grep -v -e '^nava/' -e '@sha256:' | sort -u)
[ -n "$images" ] || { echo "pull-stack-images: compose names no registry image" >&2; exit 1; }
# shellcheck disable=SC2086 # one image per word
exec sh "$(dirname "$0")/pull-images.sh" $images
