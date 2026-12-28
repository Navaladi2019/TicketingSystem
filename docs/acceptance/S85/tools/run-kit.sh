#!/bin/sh
# S85 acceptance kit (TICK-1668) end to end: a fresh stack, then scripts/acceptance/s85.sh on it.
# The transcript goes to S85_OUT (default docs/acceptance/S85/fresh-stack-run.txt). Exit 0 only when
# every check passes. Run with `make acceptance-s85` from the repository root (the GitHub workflow
# acceptance-s85 does). Deletes the stack's volumes first; about 30 minutes with the image build.
# The rotation changes the development keys in deploy/compose/secret-keys.
set -eu
# The Makefile exports NAVA_IMAGE_TAG=dev, which fresh-stack.sh refuses: use this checkout's tag then.
case ${NAVA_IMAGE_TAG:-dev} in dev) NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh) ;; esac
# The operator profile has nava-onboard, which registers the kit's app.
COMPOSE_PROFILES=${COMPOSE_PROFILES:-operator}
export NAVA_IMAGE_TAG COMPOSE_PROFILES
out=${S85_OUT:-docs/acceptance/S85/fresh-stack-run.txt}
mkdir -p "$(dirname "$out")"

sh scripts/acceptance/fresh-stack.sh
sh scripts/ci/retry-registry.sh docker compose --profile secrets build nava-secrets

echo "S85 kit, images $NAVA_IMAGE_TAG, $(date -u +%FT%TZ)" >"$out"
st=0
sh scripts/acceptance/s85.sh >>"$out" 2>&1 || st=$?
cat "$out"
[ "$st" -eq 0 ] || { echo "s85-kit: FAIL (exit $st)" | tee -a "$out"; exit 1; }
echo "s85-kit: PASS" | tee -a "$out"
