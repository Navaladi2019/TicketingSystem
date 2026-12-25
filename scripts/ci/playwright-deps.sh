#!/bin/sh
# playwright-deps.sh <browser>...: downloads, without installing, the Ubuntu
# packages `npx playwright install --with-deps` is about to install, each try
# under a time limit (TICK-1472, run 49932345125: 155 MB took 6 min 44 s).
#
# Only the download is ever stopped, so dpkg is never interrupted. apt keeps the
# packages it has, so the next try goes on from there, and Playwright's own
# install fetches whatever is still missing. So this script never fails a run:
# it exits 0 even when every try was stopped.
#
# PW_DEPS_ATTEMPTS tries (default 3). PW_DEPS_TIMEOUT seconds (default 90) bound
# each apt-get update and each download; a finished update is not repeated.
# GitHub-hosted runners only (make console-browsers, widget-browsers): needs sudo.
set -eu

[ $# -gt 0 ] || { echo "usage: playwright-deps.sh <browser>..." >&2; exit 2; }
attempts=${PW_DEPS_ATTEMPTS:-3}
limit=${PW_DEPS_TIMEOUT:-90}
log() { echo "playwright-deps: $*" >&2; }

# timeout under sudo: it must be able to signal apt-get, which runs as root.
limited() { sudo timeout -k 10 "$limit" "$@"; }

# The update comes first: --dry-run asks apt, which lists a package that only
# needs an upgrade once it knows the newer version. --dry-run prints two spaces
# before each package and exits 1 when there are any.
updated=
n=1
while [ "$n" -le "$attempts" ]; do
    if [ -z "$updated" ] && limited apt-get update -qq; then
        updated=1
        pkgs=$(npx playwright install-deps --dry-run "$@" 2>/dev/null | sed -n 's/^  \([a-z0-9][a-z0-9.+:-]*\)$/\1/p') || true
        [ -n "$pkgs" ] || { log "no missing package listed"; exit 0; }
    fi
    # shellcheck disable=SC2086 # one word per package
    if [ -n "$updated" ] && limited apt-get install -y -qq --no-install-recommends --download-only $pkgs; then
        log "packages downloaded (try $n of $attempts)"
        exit 0
    fi
    log "try $n of $attempts failed or took over $limit s"
    n=$((n + 1))
done
log "going on: the browser install downloads the rest"
