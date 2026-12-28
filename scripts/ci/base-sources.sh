#!/bin/sh
# base-sources.sh: which registry serves each base image of make image-ci
# (TICK-1854) and of the acceptance kits' fresh-stack.sh (TICK-1890). ECR
# Public limits downloads per IP address, which GitHub's runners share, and then
# refuses every image. The build then takes the same digest from the image's
# next source in docs/pins.md "Image sources". The Dockerfiles stay as they are:
# a buildx named context replaces the FROM ref.
#
#   init <FROM ref>...      start $BASE_SOURCES, every image at its first source.
#                           Exit 1 when docs/pins.md pins another digest.
#   run <command>...        run a buildx bake or build with the contexts of the
#                           images that are not at their first source.
#   switch <registry>       move the images served by that registry to their next
#                           source; exit 1 when none has one.
#   report                  print the source of each image.
#
# $BASE_SOURCES is a file: per image "<FROM ref> <repository>...", the current
# source first. BuildKit checks what it downloads against the digest, so a
# source that serves other bytes fails the build. PINS_MD: for the tests.
# docs/quality/ci-pipeline.md "Image pulls".
set -eu
# No state file: every image stays at its first source.
if [ "${1:-}" = run ] && [ -z "${BASE_SOURCES:-}" ]; then
    shift
    exec "$@"
fi
: "${BASE_SOURCES:?base-sources: set BASE_SOURCES to the state file}"
pins=${PINS_MD:-$(dirname "$0")/../../docs/pins.md}
cmd=${1:-}
[ $# -eq 0 ] || shift

case $cmd in
init)
    : >"$BASE_SOURCES"
    for ref; do
        digest=${ref#*@}
        # The row whose first source and tag are the FROM line's.
        row=$(awk -F' *[|] *' -v from="${ref%@*}" '
            /^## / { on = ($0 == "## Image sources") }
            on && $2 ~ /^`/ {
                gsub(/[`]/, ""); gsub(/,/, " ", $4)
                split($4, repo, " "); tag = $2; sub(/.*:/, "", tag)
                if (repo[1] ":" tag == from) { print $3, $4; exit }
            }' "$pins")
        if [ -z "$row" ]; then
            tagged=${ref%@*}
            row="$digest ${tagged%:*}"
        fi
        if [ "${row%% *}" != "$digest" ]; then
            echo "base-sources: a Dockerfile builds from $ref, but docs/pins.md pins ${row%% *}" >&2
            exit 1
        fi
        echo "$ref ${row#* }" >>"$BASE_SOURCES"
    done
    ;;
run)
    case " $* " in *" bake "*) flag=--set prefix='*.contexts.' ;; *) flag=--build-context prefix= ;; esac
    while read -r ref repo _; do
        [ "${ref%:*@*}" = "$repo" ] || set -- "$@" "$flag" "$prefix$ref=docker-image://$repo@${ref#*@}"
    done <"$BASE_SOURCES"
    exec "$@"
    ;;
switch)
    awk -v reg="${1:?usage: base-sources.sh switch <registry>}" '
        index($2, reg "/") == 1 && NF > 2 {
            first = $2
            for (i = 2; i < NF; i++) $i = $(i + 1)
            $NF = first
            moved = 1
        }
        { print }
        END { exit !moved }' "$BASE_SOURCES" >"$BASE_SOURCES.new" || { rm -f "$BASE_SOURCES.new"; exit 1; }
    mv "$BASE_SOURCES.new" "$BASE_SOURCES"
    ;;
report)
    while read -r ref repo _; do echo "base-sources: $ref from $repo@${ref#*@}"; done <"$BASE_SOURCES"
    ;;
*)
    echo "usage: base-sources.sh init|run|switch|report ..." >&2
    exit 2
    ;;
esac
