#!/bin/sh
# Acceptance kits (TICK-1021): a fresh stack from this checkout's images.
# Builds every image under NAVA_IMAGE_TAG (default: this checkout's tag,
# scripts/acceptance/image-tag.sh), removes the project's containers and
# volumes, starts it with --no-build and waits until every service is
# healthy, then runs check-images.sh. Stops at the first failing step: a failed
# or killed build fails here instead of leaving the previous images in place.
#
# A registry that refuses (429) or a network fault is retried, a build error is
# not (TICK-1642): the base images are asked for one at a time before the
# build, the build runs under retry-registry.sh, and the registry images
# compose would pull at the start come through pull-stack-images.sh. A base
# image its registry refuses is built from its next source in docs/pins.md, by
# the same digest (base-sources.sh, TICK-1890). That takes a bake: docker
# compose build can't replace a FROM ref from the command line. OpenObserve
# (operator profile), which pull-stack-images.sh leaves out, comes through
# pull-openobserve.sh, with its own second source.
# docs/quality/ci-pipeline.md "Image pulls".
#
# Run from the repository root, with the tag exported so later docker compose
# commands in the same shell use it too:
#   export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
#   sh scripts/acceptance/fresh-stack.sh
# A second stack on the same host also needs its own COMPOSE_PROJECT_NAME
# and host ports (compose.yaml, header).
set -eu
NAVA_IMAGE_TAG=${NAVA_IMAGE_TAG:-$(sh scripts/acceptance/image-tag.sh)}
export NAVA_IMAGE_TAG
# ADR-015 D12 (TICK-1465): the acceptance stack runs with category fields on.
NAVA_CATEGORIES_ENABLED=${NAVA_CATEGORIES_ENABLED:-true}
export NAVA_CATEGORIES_ENABLED
case $NAVA_IMAGE_TAG in
    dev) echo "fresh-stack: NAVA_IMAGE_TAG=dev is shared by every checkout; unset it or use image-tag.sh" >&2; exit 2 ;;
esac
# docker compose also reads COMPOSE_FILE from .env, the bake below only from the
# shell. With it only in .env, an overlay's images would not be built, and the
# start would fail after the old stack is gone.
if [ -z "${COMPOSE_FILE+x}" ] && [ -f .env ] &&
    grep -Eq '^[[:space:]]*(export[[:space:]]+)?COMPOSE_FILE[[:space:]]*[=:]' .env; then
    echo "fresh-stack: .env sets COMPOSE_FILE but the shell does not; export COMPOSE_FILE with the same value and run this again. The stack was not touched" >&2
    exit 2
fi
# The stack mounts the dev installation CA (make dev-ca, git-ignored). With no
# ca.pem, docker creates a directory at the mount source and Temporal and the
# platform services fail to start much later (QA note on the S33 kit run;
# TICK-1289): issue the CA first, or stop when the path is not a file.
ca=deploy/compose/certs/ca.pem
if [ ! -f "$ca" ]; then
    if [ -e "$ca" ]; then
        echo "fresh-stack: $ca is not a regular file (docker creates a directory there when the stack starts without a dev CA); remove it, run make dev-ca and run this again" >&2
        exit 2
    fi
    if ! command -v make >/dev/null 2>&1; then
        echo "fresh-stack: no dev CA at $ca; run make dev-ca and run this again" >&2
        exit 2
    fi
    echo "fresh-stack: no dev CA at $ca; running make dev-ca"
    make dev-ca
fi
# The same for the secret store's keys (TICK-1668), which a checkout with an older
# CA lacks.
sh scripts/dev/secret-keys.sh || { echo "fresh-stack: no keys for the secret store; see above" >&2; exit 2; }
echo "fresh-stack: project ${COMPOSE_PROJECT_NAME:-nava}, images nava/*:$NAVA_IMAGE_TAG"
stop() { echo "fresh-stack: $1 failed; the stack was not touched" >&2; exit 1; }
# bake --print does not read COMPOSE_FILE: one -f for each of its files.
sep=${COMPOSE_PATH_SEPARATOR:-}
[ -n "$sep" ] || case $(uname -s) in MINGW* | MSYS* | CYGWIN*) sep=';' ;; *) sep=: ;; esac
set -f
IFS=$sep
set --
for f in ${COMPOSE_FILE:-compose.yaml}; do set -- "$@" -f "$f"; done
unset IFS
set +f
BASE_SOURCES=$(mktemp)
export BASE_SOURCES
trap 'rm -f "$BASE_SOURCES"' EXIT
sh scripts/ci/fetch-base-images.sh "$@" || stop "fetching the base images"
sh scripts/ci/retry-registry.sh sh scripts/ci/base-sources.sh run docker buildx bake "$@" --load || stop "building the images"
sh scripts/ci/base-sources.sh report
sh scripts/ci/pull-stack-images.sh >/dev/null || stop "pulling the registry images"
if docker compose config --services | grep -qx openobserve; then
    OPENOBSERVE_REPO=$(sh scripts/ci/pull-openobserve.sh) || stop "pulling OpenObserve"
    export OPENOBSERVE_REPO
fi
docker compose down -v
docker compose up -d --wait --no-build
sh scripts/acceptance/check-images.sh
