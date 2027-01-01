#!/bin/sh
# THROWAWAY SPIKE (TICK-1749, SP-2). From this folder:
#   sh run.sh trial > out-trial.txt 2>&1   every case once, to show that the harness works
#   sh run.sh full  > out-full.txt  2>&1   the measurement. ONLY inside a CPU slot of the owner
# Needs Docker, 4 cores for the load case, and internet access for the first build.
# A case that misses its pass line is followed by its fallback from TICK-1749.
# "trial" runs every fallback, missed or not.
set -eu
MODE=${1:?trial or full}
case $MODE in
  trial) KILLS=1 MEMS=1 LOAD=5s APPS=1 STARTS=1 LEFT=1 RACES=60 ;;
  full)  KILLS=50 MEMS=20 LOAD=5m APPS=200 STARTS=1000 LEFT=20 RACES=60 ;;
  *) echo "trial or full" >&2; exit 2 ;;
esac
export MSYS_NO_PATHCONV=1 # Git Bash on Windows
IMG=public.ecr.aws/docker/library/golang:1.27.5-bookworm@sha256:d4287285014a0f2664e06158c254c19ac707abbdc2120e66cf6a5b6b6d29ed8f
HERE=$(pwd -W 2>/dev/null || pwd)
load() { docker run --rm "$IMG" cut -d' ' -f1-3 /proc/loadavg; }

echo "== $MODE, $(date -u +%FT%TZ), commit $(git rev-parse --short HEAD), other containers: $(docker ps -q | wc -l), load $(load)"
docker run --rm "$IMG" sh -c 'echo "$(nproc) CPUs,$(grep -m1 "model name" /proc/cpuinfo | cut -d: -f2), $(awk "/MemTotal/{print int(\$2/1024)}" /proc/meminfo) MiB, kernel $(uname -r), cgroup $(stat -fc %T /sys/fs/cgroup)"'
if [ "$MODE" = full ] && [ "$(docker ps -q | wc -l)" != 0 ]; then
  echo "FLAG: other containers are running, so the times below may be too high:"; docker ps --format '{{.Names}}'
fi

# Every counter a case needs, for cgroup v2 or v1. A missing one would lose its
# case only after minutes, so the run stops here instead.
docker run --rm --memory=512m --memory-swap=512m --cpus=2 "$IMG" sh -c '
  has() { grep -qs "$2" "$1"; }
  C=/sys/fs/cgroup
  if [ -f $C/cgroup.controllers ]; then
    M=$C P=$C/memory.peak E=$C/memory.events S="^anon " U=$C/cpu.stat
  else
    M=$C/memory P=$C/memory/memory.max_usage_in_bytes E=$C/memory/memory.oom_control S="^total_rss " U=$C/cpu/cpu.stat
  fi
  bad=0
  has $P "[0-9]" || { echo "STOP: no $P"; bad=1; }
  has $E "^oom_kill " || { echo "STOP: no oom_kill in $E"; bad=1; }
  has $M/memory.stat "$S" || { echo "STOP: no $S in $M/memory.stat"; bad=1; }
  has $U "^nr_throttled " || { echo "STOP: no nr_throttled in $U"; bad=1; }
  [ $bad = 0 ] && echo "counters: all found ($P)"
  exit $bad' || exit 4

# 1. Build. "patched" (no modules, no timers) is the engine that is measured.
#    The two "observe" builds add the sleep hook of TICK-705's patch, only to
#    write down each sleep: one on the patched engine, one on qjs as shipped.
docker volume rm -f sp2-run >/dev/null 2>&1 || true
docker volume create sp2-run >/dev/null
mkdir -p build; cp go.mod.txt go.mod; cp go.sum.txt go.sum
cp ../../../../spikes/tick-705-sandbox-engine/qjs-fork-nanosleep.patch build/sleep.patch
docker run --rm -v "$HERE":/src -v sp2-gomod:/go/pkg/mod -v sp2-gocache:/root/.cache/go-build -v sp2-run:/sp2 -w /src "$IMG" sh -ec '
  # A changed patch means a new engine.
  sha256sum qjs-refuse-imports.patch > /tmp/want
  cmp -s /tmp/want build/patched/built-from || { sh build-engine.sh; cp /tmp/want build/patched/built-from; }
  sha256sum build/patched/qjs.wasm
  rm -rf build/observe build/control && cp -r build/patched build/observe
  cp -r "$(go list -m -f "{{.Dir}}" github.com/fastschema/qjs)" build/control && chmod -R u+w build/control
  for v in observe control; do (cd build/$v && git apply ../../build/sleep.patch); done
  for v in patched observe control; do
    cp go.mod build/$v.mod; cp go.sum build/$v.sum
    go mod edit -replace github.com/fastschema/qjs=./build/$v build/$v.mod
    go build -modfile=build/$v.mod -o /sp2/$v/sp2 .
    QJS_CACHE_DIR=/sp2/$v/cache /sp2/$v/sp2 warm
  done
  chmod -R a+rX,go-w /sp2
  /sp2/patched/sp2 certs'

# The engine container of RFC-052 D18 and D23. The supervisor is process 1.
FLAGS="--rm --read-only --tmpfs /tmp:size=16m,mode=1777 --cap-drop ALL --cap-add SETUID --cap-add SETGID --cap-add KILL --security-opt no-new-privileges --pids-limit 256 --cpus=2 -v sp2-run:/sp2:ro"
engine() { # engine <build> <memory> <extra docker flags> <command...>
  build=$1 mem=$2 extra=$3; shift 3
  # shellcheck disable=SC2086
  docker run $FLAGS --memory="$mem" --memory-swap="$mem" $extra -e QJS_CACHE_DIR=/sp2/$build/cache "$IMG" /sp2/$build/sp2 "$@"
}
OFF="--network none"
fallback() { [ "$MODE" = trial ] || [ "$MISS" = yes ]; }
title() { echo; echo "== $*, load $(load)"; }

title "1. import check, patched engine"
if ! engine patched 512m "$OFF" imports > build/imports.txt; then
  cat build/imports.txt
  echo "STOP: the import check failed, so this engine is not measured"; exit 5
fi
tail -14 build/imports.txt
title "1a. does the engine sleep for an app? and the control on qjs as shipped"
engine observe 512m "$OFF" sleeps || true
engine control 512m "$OFF" sleeps control || true

title "2. kill after the limit"
MISS=no
engine patched 512m "$OFF" kill -n $KILLS || MISS=yes
if fallback; then
  title "2a. fallback: 20 ms, supervisor at a higher priority"
  engine patched 512m "$OFF --cap-add SYS_NICE" kill -n $KILLS -pass 20ms -nice -10 || true
fi

title "3. memory, killed at the turn limit"
MISS=no
engine patched 512m "$OFF" mem -n $MEMS || MISS=yes
title "3a. memory, 500 ms of allocation, all the code time of one execution"
engine patched 512m "$OFF" mem -n $MEMS -limit 500 || MISS=yes
title "3b. memory, worst case: at the engine's cap until the kill"
engine patched 512m "$OFF" mem -n $MEMS -hold -limit 3000 || MISS=yes
if fallback; then
  title "3c. fallback: 768 MiB"
  engine patched 768m "$OFF" mem -n $MEMS -hold -limit 3000 -pass 675 || true
  title "3d. fallback: no spare"
  engine patched 512m "$OFF" mem -n $MEMS -hold -limit 3000 -children 1 || true
fi

title "4. replacing a child under load, two containers for $LOAD"
engine patched 512m "$OFF" load -for $LOAD -name 1 & A=$!
engine patched 512m "$OFF" load -for $LOAD -name 2 & B=$!
wait $A || true
wait $B || true

title "5. first turn of a 256 KiB app"
MISS=no
engine patched 512m "$OFF" app -n $APPS || MISS=yes
if fallback; then
  for KIB in 128 64; do
    title "5a. fallback: $KIB KiB"
    engine patched 512m "$OFF" app -n $APPS -kib $KIB || true
  done
fi

title "6. start with a spare ready, worker in its own container"
docker network rm sp2 >/dev/null 2>&1 || true
docker network create --internal sp2 >/dev/null
engine patched 512m "-d --name sp2-engine --network sp2 --network-alias engine" serve >/dev/null
docker run --rm --network sp2 --cpus=1 -v sp2-run:/sp2:ro "$IMG" /sp2/patched/sp2 client -n $STARTS || true
docker logs sp2-engine 2>&1 | tail -5
docker stop -t 1 sp2-engine >/dev/null
docker network rm sp2 >/dev/null

title "7. leftovers of an escaped child"
engine patched 512m "$OFF" left -n $LEFT || true
title "7a. files that dying processes are still creating"
engine patched 512m "$OFF" race -n $RACES || true
title "7b. control: the same as 7 without the clean-up, once"
engine patched 512m "$OFF" left -n 1 -control || true

echo; echo "== done, $(date -u +%FT%TZ), load $(load)"
docker volume rm -f sp2-run >/dev/null
