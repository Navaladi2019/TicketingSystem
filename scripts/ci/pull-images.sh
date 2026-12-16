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
# TICK-1472: an image with a row in docs/pins.md "Image sources" is pulled by
# that row's digest, from the first of its sources that answers, and tagged
# with the name asked for, so a later `docker run postgres:<tag>` or compose
# start contacts no registry. Docker Hub comes last. One try asks every source.
# A local image of that name but another digest is replaced. Prints, on stdout,
# one line per image: a ref it has locally, with the digest for an image that
# has a row, also when it was there already.
#
# Callers: scripts/ci/test-integration.sh, scripts/ci/isolation.sh,
# scripts/ci/commit-check-budget.sh, make image-ci (scripts/ci/
# pull-stack-images.sh) and make buildkit-pull, on a laptop too.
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

pins=$(dirname "$0")/../../docs/pins.md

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

# source_row <image>: "<digest> <repository>..." from docs/pins.md, or nothing.
source_row() {
    awk -F' *[|] *' -v img="\`$1\`" '
        /^## / { on = ($0 == "## Image sources") }
        on && $2 == img { gsub(/[`,]/, "", $3); gsub(/[`,]/, " ", $4); print $3, $4; exit }' "$pins"
}

# is_local <image> <digest>: the image is here, at that digest when one is given.
is_local() {
    have=$(docker image inspect -f '{{join .RepoDigests " "}}' "$1" 2>/dev/null) || return 1
    case "$have " in *"@$2 "*) ;; *) [ -z "$2" ] || return 1 ;; esac
}

# pull_one <image>: 0 when the image is local or a try succeeded.
pull_one() {
    img=$1
    row=$(source_row "$img")
    digest=
    refs=$img
    regs=$(registry "$img")
    if [ -n "$row" ]; then
        # shellcheck disable=SC2086 # a digest and repositories, no spaces within
        set -- $row
        digest=$1
        shift
        refs=
        regs=
        for repo; do
            refs="$refs $repo@$digest"
            regs="$regs${regs:+, }$(registry "$repo")"
        done
    fi
    if is_local "$img" "$digest"; then
        log "$img: present locally"
        local_ref=$img
        for d in $have; do
            case $d in *"@${digest:-none}") local_ref=$d; break ;; esac
        done
        echo "$local_ref"
        return 0
    fi
    wait_s=$backoff
    n=1
    while :; do
        for ref in $refs; do
            reg=$(registry "$ref")
            status=0
            out=$(timeout -k 10 "$limit" docker pull -q "$ref" 2>&1) || status=$?
            if [ "$status" -eq 0 ] && [ "$ref" != "$img" ]; then
                out=$(docker tag "$ref" "$img" 2>&1) || status=$?
            fi
            if [ "$status" -eq 0 ]; then
                log "$img: pulled from $reg (try $n of $attempts)"
                echo "$ref"
                return 0
            fi
            case $status in
            124 | 137) err="no answer in $limit s" ;;
            *) err=$(printf '%s' "$out" | tail -n 1) ;;
            esac
            log "$img: try $n of $attempts from $reg failed ($err)"
        done
        if [ "$n" -ge "$attempts" ]; then
            msg="image pull failed: $img from registry $regs after $attempts tries; last error: $err. This is a registry or network fault, not a test failure."
            log "$msg"
            [ -z "${GITHUB_ACTIONS:-}" ] || echo "::error title=Image pull failed ($regs)::$msg" >&2
            return 1
        fi
        log "$img: retrying in $wait_s s"
        sleep "$wait_s"
        wait_s=$((wait_s * 2))
        n=$((n + 1))
    done
}

for img; do
    pull_one "$img" || exit 3
done
