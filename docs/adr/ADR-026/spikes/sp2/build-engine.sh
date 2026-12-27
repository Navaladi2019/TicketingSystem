#!/bin/sh
# THROWAWAY SPIKE (TICK-1749). Runs inside the pinned Go image, in this folder.
#   build-engine.sh          qjs v0.0.7 + qjs-refuse-imports.patch -> qjs-patched/
#   build-engine.sh control  the same build without the patch       -> qjs-control/
# run.sh adds TICK-705's sleep patch, which is in Go only, to a copy for one fallback.
# The patch is in C, so qjs.wasm is rebuilt: quickjs-ng v0.19.0, the commit that
# qjs v0.0.7 pins, with wasi-sdk 21, the version named inside its shipped qjs.wasm.
set -eu
OUT=$PWD/qjs-patched
if [ "${1:-}" = control ]; then OUT=$PWD/qjs-control; fi
QUICKJS=1be9d97be830a174ac53ff64fa3d819d264c62df
SDK_SHA256=f2fe0723b337c484556b19d64c0f6c6044827014bfcd403d00951c65a86cfa26

apt-get update -qq >/dev/null && apt-get install -qq -y cmake binaryen >/dev/null 2>&1
SDK=/tmp/wasi-sdk.tar.gz
curl -fsSL -o $SDK https://github.com/WebAssembly/wasi-sdk/releases/download/wasi-sdk-21/wasi-sdk-21.0-linux.tar.gz
echo "$SDK_SHA256  $SDK" | sha256sum -c -
mkdir -p /opt/wasi-sdk && tar xzf $SDK -C /opt/wasi-sdk --strip-components=1

rm -rf "$OUT" && cp -r "$(go list -m -f '{{.Dir}}' github.com/fastschema/qjs)" "$OUT" && chmod -R u+w "$OUT"
if [ "${1:-}" != control ]; then (cd "$OUT" && git apply ../qjs-refuse-imports.patch); fi

# Built outside the mounted folder, which is slow on Docker Desktop.
rm -rf /tmp/b && cp -r "$OUT" /tmp/b && cd /tmp/b
git clone -q https://github.com/quickjs-ng/quickjs.git qjswasm/quickjs
git -C qjswasm/quickjs checkout -q $QUICKJS
make build >/tmp/build.log 2>&1 || { tail -40 /tmp/build.log; exit 1; }
cp qjs.wasm "$OUT/qjs.wasm"
sha256sum "$OUT/qjs.wasm"
