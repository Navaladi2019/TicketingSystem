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
  trial) KILLS=1 MEMS=1 LOAD=5s APPS=1 STARTS=1 LEFT=1 ;;
  full)  KILLS=50 MEMS=20 LOAD=5m APPS=200 STARTS=1000 LEFT=20 ;;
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

# 1. Build. Three engines: "patched" (imports refused) is the one that is
#    measured; "stock" is qjs as shipped; "sleep" is patched plus TICK-705's patch.
docker volume rm -f sp2-run >/dev/null 2>&1 || true
docker volume create sp2-run >/dev/null
cp go.mod.txt go.mod; cp go.sum.txt go.sum
cp ../../../../spikes/tick-705-sandbox-engine/qjs-fork-nanosleep.patch bin-sleep.patch
docker run --rm -v "$HERE":/src -v sp2-gomod:/go/pkg/mod -v sp2-gocache:/root/.cache/go-build -v sp2-run:/sp2 -w /src "$IMG" sh -ec '
  [ -f qjs-patched/qjs.wasm ] || sh build-engine.sh
  sha256sum qjs-patched/qjs.wasm
  rm -rf qjs-sleep && cp -r qjs-patched qjs-sleep && (cd qjs-sleep && git apply ../bin-sleep.patch)
  go build -o /sp2/stock/sp2 .
  for v in patched sleep; do
    cp go.mod $v.gen.mod; cp go.sum $v.gen.sum
    go mod edit -replace github.com/fastschema/qjs=./qjs-$v $v.gen.mod
    go build -modfile=$v.gen.mod -o /sp2/$v/sp2 .
  done
  for v in stock patched sleep; do QJS_CACHE_DIR=/sp2/$v/cache /sp2/$v/sp2 warm; done
  chmod -R a+rX /sp2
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
engine patched 512m "$OFF" imports | tail -1

title "2. kill after the limit"
MISS=no
engine patched 512m "$OFF" kill -n $KILLS || MISS=yes
if fallback; then
  title "2a. fallback: 20 ms, supervisor at a higher priority"
  engine patched 512m "$OFF --cap-add SYS_NICE" kill -n $KILLS -pass 20ms -nice -10 || true
  title "2b. fallback for sleeps: TICK-705's sleep patch"
  engine sleep 512m "$OFF" kill -n $KILLS || true
fi
title "2c. for information: os.sleep on the engine as shipped"
engine stock 512m "$OFF" kill -n $KILLS -sleeps || true

title "3. memory, killed at the turn limit"
MISS=no
engine patched 512m "$OFF" mem -n $MEMS || MISS=yes
title "3a. memory, upper bound: 500 ms of allocation, all the code time of one execution"
engine patched 512m "$OFF" mem -n $MEMS -limit 500 || MISS=yes
if fallback; then
  title "3b. fallback: 768 MiB"
  engine patched 768m "$OFF" mem -n $MEMS -limit 500 -pass 675 || true
  title "3c. fallback: no spare"
  engine patched 512m "$OFF" mem -n $MEMS -limit 500 -children 1 || true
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
title "7a. control: the same without the clean-up, once"
engine patched 512m "$OFF" left -n 1 -control || true

echo; echo "== done, $(date -u +%FT%TZ), load $(load)"
docker volume rm -f sp2-run >/dev/null
