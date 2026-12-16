#!/bin/sh
# make buildkit-pull (TICK-1472): pulls the BuildKit image of docs/pins.md
# through pull-images.sh (digest, sources and retry) and exports the ref that
# served as BUILDKIT_IMAGE (GITHUB_ENV) for the buildx builder created next.
# Left to itself, buildx pulls the floating moby/buildkit:buildx-stable-1 from
# Docker Hub, once. When buildx cannot pull an image it uses the local one, so
# after this step the builder starts even if every registry refuses.
set -eu
cd "$(dirname "$0")/../.."
tag=$(sed -n 's/^| `moby\/buildkit` | \([^ |]*\) |.*/\1/p' docs/pins.md)
[ -n "$tag" ] || { echo "no moby/buildkit row in docs/pins.md" >&2; exit 1; }
ref=$(sh scripts/ci/pull-images.sh "moby/buildkit:$tag")
# Never a bare tag: buildx asks the registry for it before it looks here, and a
# moved tag would run another BuildKit, privileged.
case $ref in *@sha256:*) ;; *) echo "pull-buildkit: $ref carries no digest; docs/pins.md needs an Image sources row for moby/buildkit:$tag" >&2; exit 1 ;; esac
echo "BUILDKIT_IMAGE=$ref" >>"${GITHUB_ENV:-/dev/stdout}"
