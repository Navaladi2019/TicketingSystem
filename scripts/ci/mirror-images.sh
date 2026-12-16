#!/bin/sh
# make mirror-images (TICK-1472): copies each docs/pins.md "Image sources"
# image that lists a ghcr.io/navaladi2019/nava-mirror-* source to that
# repository, from its other sources, by digest. Run by the prebuilt-images
# workflow on main only (GH_TOKEN with packages: write, GH_ACTOR).
#
# The whole index is copied unchanged, so the copy has the pinned digest; the
# script reads it back and fails when it does not. A copy that is already there
# is left alone. A failed run costs nothing in ci: pull-images.sh then goes on
# to the image's next source.
set -eu
cd "$(dirname "$0")/../.."
: "${GH_TOKEN:?mirror-images needs GH_TOKEN (packages: write)}" "${GH_ACTOR:?mirror-images needs GH_ACTOR}"

log() { echo "mirror-images: $*" >&2; }
digest_of() { docker buildx imagetools inspect --format '{{.Manifest.Digest}}' "$1" 2>/dev/null; }

printf '%s' "$GH_TOKEN" | docker login ghcr.io -u "$GH_ACTOR" --password-stdin >&2

rows=$(awk -F' *[|] *' '
    /^## / { on = ($0 == "## Image sources") }
    on && $4 ~ /`ghcr\.io\/navaladi2019\/nava-mirror-/ { gsub(/[`,]/, " "); print $2, $3, $4 }' docs/pins.md)
[ -n "$rows" ] || { log "docs/pins.md lists no nava-mirror source"; exit 1; }

failed=0
while read -r img digest sources; do
    dst= from=
    for repo in $sources; do
        case $repo in
        ghcr.io/navaladi2019/nava-mirror-*) dst=$repo:${img##*:} ;;
        *) from="$from $repo" ;;
        esac
    done
    if [ "$(digest_of "$dst")" = "$digest" ]; then
        log "$dst already is $digest"
        continue
    fi
    for repo in $from; do
        docker buildx imagetools create --tag "$dst" "$repo@$digest" </dev/null >&2 && break
        log "copying $img from $repo failed"
    done
    got=$(digest_of "$dst") || true
    if [ "$got" != "$digest" ]; then
        log "$dst is '$got', want $digest"
        failed=1
        continue
    fi
    log "copied $img to $dst ($digest)"
done <<END
$rows
END
exit "$failed"
