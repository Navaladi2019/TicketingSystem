#!/bin/sh
# THROWAWAY SPIKE (TICK-705). Linux rerun in the pinned compose builder image.
# From this directory:  cp go.mod.txt go.mod && cp go.sum.txt go.sum && sh run-linux.sh
# Builds the pure-Go binary (goja, qjs) in golang:1.27.5-bookworm (docs/pins.md digest), then runs
#   1. all cases, container limited to 1 GiB / 2 CPUs;
#   2. the memory cases again with the container capped at 256 MiB (no swap), without and with
#      GOMEMLIMIT=192MiB, so a worker OOM shows up as exit 137.
#   3. the p95 benches (bench goja/qjs -n 2000) in the same image, --cpus=2 (CPU slot only).
# v8go (tommie/v8go v0.46.0; copy engine_v8.go.txt to engine_v8.go, build -tags v8) is not built here: it failed to compile with the image's
# g++ 12 (-stdlib=libc++ unknown), Debian clang 14 and apt.llvm.org clang 19 (bundled libc++ headers).
set -eu
echo "== host: $(nproc) vCPU, $(free -m | awk '/Mem:/{print $2}') MiB, $(grep -m1 'model name' /proc/cpuinfo | cut -d: -f2), load: $(cut -d' ' -f1-3 /proc/loadavg), containers running: $(docker ps -q | wc -l)"
IMG=public.ecr.aws/docker/library/golang:1.27.5-bookworm@sha256:d4287285014a0f2664e06158c254c19ac707abbdc2120e66cf6a5b6b6d29ed8f
docker volume create tick705-gomod >/dev/null
docker run --rm -v "$PWD":/src -v tick705-gomod:/go/pkg/mod -w /src "$IMG" go build -o /src/spike-linux .
docker run --rm --memory=1g --cpus=2 -v "$PWD":/src -w /src "$IMG" ./spike-linux all goja qjs
for ML in off 192MiB; do
  for E in goja qjs; do
    for C in mem-loop mem-string mem-buffer; do
      docker run --rm --memory=256m --memory-swap=256m --cpus=2 -e GOMEMLIMIT="$ML" \
        -v "$PWD":/src -w /src "$IMG" sh -c "./spike-linux run $E $C; echo \"{\\\"exit\\\":\$?,\\\"engine\\\":\\\"$E\\\",\\\"case\\\":\\\"$C\\\",\\\"cap\\\":\\\"256m\\\",\\\"gomemlimit\\\":\\\"$ML\\\"}\""
    done
  done
done
echo "== bench, load before: $(cut -d' ' -f1-3 /proc/loadavg)"
for E in goja qjs; do
  docker run --rm --memory=1g --cpus=2 -v "$PWD":/src -w /src "$IMG" ./spike-linux bench $E -n 2000
done
echo "== load after: $(cut -d' ' -f1-3 /proc/loadavg)"
