#!/bin/sh
# fetch-base-images.sh <docker buildx bake arguments>...: before that bake,
# asks for the base images of its Dockerfiles one at a time (TICK-1472). The
# bake asks for all of them in the same instant, and ECR Public refused that
# burst with "429 Too Many Requests" (run 49925044236).
#
# It fetches the manifests and the config, not the layers: BuildKit keeps them
# by digest, so the bake resolves these images without asking the registry. The
# layers it needs come during the bake, which make image-ci retries. Only
# images pinned by digest are kept that way, so only those are fetched.
#
# With $BASE_SOURCES set (make image-ci, fresh-stack.sh), it starts that file,
# so an image its registry refuses is fetched, and then built, from its next source
# (base-sources.sh, TICK-1854).
set -eu
here=$(dirname "$0")
[ $# -gt 0 ] || { echo "usage: fetch-base-images.sh <bake arguments>..." >&2; exit 2; }

plan=$(docker buildx bake --print "$@")
# bake --print writes one "context" and then one "dockerfile" line per target.
files=$(printf '%s\n' "$plan" | awk -F'"' '
    { gsub(/\\\\/, "/") } # Windows paths, escaped in the JSON
    $2 == "context" { c = $4 }
    $2 == "dockerfile" { print (c == "." ? "" : c "/") $4 }' | sort -u)
[ -n "$files" ] || { echo "fetch-base-images: the bake names no Dockerfile" >&2; exit 1; }
# shellcheck disable=SC2086 # one path per word
images=$(awk 'toupper($1) == "FROM" { for (i = 2; i <= NF; i++) if ($i ~ /@sha256:/) { print $i; break } }' $files | sort -u)

# The pipe is inside the retried command, so every try gets the Dockerfile.
# shellcheck disable=SC2016 # $1 is the inner shell's
build='printf "FROM %s\n" "$1" | sh "$2/base-sources.sh" run docker buildx build --quiet --provenance=false --output type=cacheonly -'
# shellcheck disable=SC2086 # one image per word
[ -z "${BASE_SOURCES:-}" ] || sh "$here/base-sources.sh" init $images
for img in $images; do
    echo "fetch-base-images: $img"
    sh "$here/retry-registry.sh" sh -c "$build" sh "$img" "$here"
done
