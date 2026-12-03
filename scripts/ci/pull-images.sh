#!/bin/sh
# TICK-1233: pulls each image given as an argument before a suite starts its
# containers, with a bounded retry, so one reset connection to a registry
# (run 46254684660: edoburu/pgbouncer, "connection reset by peer" from Docker
# Hub's CDN) does not fail the job before any test runs. An image already
# present locally is not pulled again.
#
# Each image gets PULL_ATTEMPTS tries (default 4), each stopped after
# PULL_TIMEOUT seconds (default 300); the waits between them start at
# PULL_BACKOFF seconds (default 5) and double. When every try fails, the
# script prints one line naming the registry, the image and the last error,
# a GitHub annotation under GITHUB_ACTIONS, and exits 3 (not 1, the code a
# failing go test gives), so a registry outage reads as one in the log.
#
# Callers: scripts/ci/test-integration.sh, scripts/ci/isolation.sh,
# scripts/ci/commit-check-budget.sh, so make test-integration, make isolation
# and make test-commit-check-budget pull this way, on a laptop too.
# docs/quality/ci-pipeline.md "Image pulls".
set -eu

attempts=${PULL_ATTEMPTS:-4}
limit=${PULL_TIMEOUT:-300}
backoff=${PULL_BACKOFF:-5}
for v in "$attempts" "$limit" "$backoff"; do
    case $v in '' | *[!0-9]*) echo "pull-images: PULL_ATTEMPTS, PULL_TIMEOUT and PULL_BACKOFF are whole numbers" >&2; exit 2 ;; esac
done
[ "$attempts" -ge 1 ] || { echo "pull-images: PULL_ATTEMPTS must be at least 1" >&2; exit 2; }
[ $# -gt 0 ] || { echo "usage: pull-images.sh <image>..." >&2; exit 2; }

log() { echo "pull-images: $*" >&2; }

# registry <image>: the host Docker pulls it from. A first path component
# with a dot or a colon, or "localhost", is a host; anything else is Docker Hub.
registry() {
    case $1 in
    */*)
        first=${1%%/*}
        case $first in *.* | *:* | localhost) echo "$first"; return ;; esac
        ;;
    esac
    echo docker.io
}

# pull_one <image>: 0 when the image is local or a try succeeded.
pull_one() {
    img=$1
    if docker image inspect "$img" >/dev/null 2>&1; then
        log "$img: present locally"
        return 0
    fi
    reg=$(registry "$img")
    wait_s=$backoff
    n=1
    while :; do
        status=0
        out=$(timeout -k 10 "$limit" docker pull -q "$img" 2>&1) || status=$?
        if [ "$status" -eq 0 ]; then
            log "$img: pulled from $reg (try $n of $attempts)"
            return 0
        fi
        case $status in
        124 | 137) err="no answer in $limit s" ;;
        *) err=$(printf '%s' "$out" | tail -n 1) ;;
        esac
        if [ "$n" -ge "$attempts" ]; then
            msg="image pull failed: $img from registry $reg after $attempts tries; last error: $err. This is a registry or network fault, not a test failure."
            log "$msg"
            [ -z "${GITHUB_ACTIONS:-}" ] || echo "::error title=Image pull failed ($reg)::$msg"
            return 1
        fi
        log "$img: try $n of $attempts from $reg failed ($err); retrying in $wait_s s"
        sleep "$wait_s"
        wait_s=$((wait_s * 2))
        n=$((n + 1))
    done
}

for img; do
    pull_one "$img" || exit 3
done
