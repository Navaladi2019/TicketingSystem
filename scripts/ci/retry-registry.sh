#!/bin/sh
# retry-registry.sh <command>...: runs an image build and runs it again only
# when a registry refused it or the network failed (TICK-1472, run 49925044236:
# ECR Public answered "429 Too Many Requests" for a base image). Any other
# failure, such as a compile error, ends at once with the command's own status.
#
# What counts is BuildKit's final error, from its last "ERROR:" line on, or
# docker compose build's, from its last "target <service>: failed to solve:"
# line on (TICK-1642), never the build's output above it. A step of the
# Dockerfile that failed is not retried, whatever it printed.
#
# PULL_ATTEMPTS tries (default 4); the waits start at PULL_BACKOFF seconds
# (default 10) and double. When every try is refused: one line naming the
# registry, a GitHub annotation under GITHUB_ACTIONS, and exit 3, as
# pull-images.sh does.
#
# With BASE_SOURCES set (make image-ci, TICK-1854; fresh-stack.sh, TICK-1890), a
# refusal first moves the base images of that registry to their next source
# (base-sources.sh) and runs the command again at once, in the same try. docs/quality/ci-pipeline.md "Image pulls".
set -eu

attempts=${PULL_ATTEMPTS:-4}
wait_s=${PULL_BACKOFF:-10}
for v in "$attempts" "$wait_s"; do
    case $v in '' | *[!0-9]*) echo "retry-registry: PULL_ATTEMPTS and PULL_BACKOFF are whole numbers" >&2; exit 2 ;; esac
done
[ "$attempts" -ge 1 ] || { echo "retry-registry: PULL_ATTEMPTS must be at least 1" >&2; exit 2; }
[ $# -gt 0 ] || { echo "usage: retry-registry.sh <command>..." >&2; exit 2; }

dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
here=$(dirname "$0")
log() { echo "retry-registry: $*" >&2; }

# final_error: the last error line and what follows it, without blank lines,
# Docker Desktop's link and the progress lines ("#31 CANCELED") that compose
# still prints after its error.
final_error() { awk '/^$/ || /^View build details/ || /^#[0-9]+ / { next } /^ERROR: / || /^(target [^ ]+: )?failed to solve: / { out = "" ; on = 1 } on { out = out $0 "\n" } END { printf "%s", out }' "$dir/log"; }

# registry_fault <error>: the error is a refusal or a network fault.
registry_fault() {
    case $1 in *'did not complete successfully'*) return 1 ;; esac
    printf '%s\n' "$1" | grep -Eqi -e 'too ?many ?requests' -e 'rate exceeded' \
        -e 'unexpected status[^:]*: [^ ]+ 5[0-9][0-9]' -e '(status|https?://[^ ]+): 5[0-9][0-9] ' \
        -e 'authentication required' -e 'failed to authorize' -e 'failed to fetch (anonymous|oauth) token' \
        -e 'connection (reset|refused|timed out)' -e 'i/o timeout' -e 'TLS handshake timeout' \
        -e 'no such host' -e 'server misbehaving' -e 'network is unreachable' -e 'unexpected EOF' \
        -e 'context deadline exceeded'
}

# registry_of <error>: the registry of the image that failed. Tokens and layers
# come from other hosts of the same registry.
registry_of() {
    host=$(printf '%s\n' "$1" | sed -n 's|.*failed to solve: \([^/ ]*[.:][^/ ]*\)/.*|\1|p' | head -n 1)
    [ -n "$host" ] || host=$(printf '%s\n' "$1" | sed -n 's|.*source metadata for \([^/ ]*[.:][^/ ]*\)/.*|\1|p' | head -n 1)
    [ -n "$host" ] || host=$(printf '%s\n' "$1" | sed -n 's|.*https\{0,1\}://\([^/" ]*\)/.*|\1|p' | head -n 1)
    case $host in
    *.docker.io | *.docker.com) host=docker.io ;;
    *.cloudfront.net) host=public.ecr.aws ;;
    esac
    echo "${host:-unknown}"
}

n=1
regs=
switched=
while :; do
    echo 0 >"$dir/status"
    { "$@" 2>&1 || echo $? >"$dir/status"; } | tee "$dir/log"
    status=$(cat "$dir/status")
    [ "$status" -ne 0 ] || exit 0
    err=$(final_error)
    registry_fault "$err" || exit "$status"
    reg=$(registry_of "$err")
    last=$(printf '%s\n' "$err" | tail -n 1)
    case ", $regs," in *", $reg,"*) ;; *) regs="$regs${regs:+, }$reg" ;; esac
    if [ -n "${BASE_SOURCES:-}" ] && [ -z "$switched" ] && sh "$here/base-sources.sh" switch "$reg"; then
        switched=1
        log "try $n of $attempts: registry $reg failed ($last); building its base images from their next source"
        continue
    fi
    switched=
    if [ "$n" -ge "$attempts" ]; then
        msg="image build failed: registry $regs refused or did not answer after $attempts tries; last error: $last. This is a registry or network fault, not a build error."
        log "$msg"
        [ -z "${GITHUB_ACTIONS:-}" ] || echo "::error title=Image build failed ($regs)::$msg" >&2
        exit 3
    fi
    log "try $n of $attempts: registry $reg failed ($last); retrying in $wait_s s"
    sleep "$wait_s"
    wait_s=$((wait_s * 2))
    n=$((n + 1))
done
