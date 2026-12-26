#!/bin/sh
# THROWAWAY SPIKE (TICK-705, review round). One InstaBox session, everything the
# Solution Architect's CHANGES verdict on PR #1445 asks for. From this directory:
#   cp go.mod.txt go.mod && cp go.sum.txt go.sum && sh run-review.sh > out-review.txt 2>&1
# Steps:
#   0. box facts; build stock qjs (spike-linux) and the patched fork (spike-linux-fork,
#      qjs-fork-nanosleep.patch: every guest sleep bounded by the deadline, then aborted);
#   1. every case, both builds, container 1 GiB / 2 CPUs;
#   2. memory cases at 256 MiB, GOMEMLIMIT off and 192MiB;
#   3. 1, 2 and 4 mem-loop scripts at once in one process, 256 MiB, GOMEMLIMIT off and 192MiB;
#   4. in-process bench (as before) for the fork;
#   5. engine in its own container (ADR-023 D9): supervisor + engine child, 256 MiB,
#      GOMEMLIMIT=192MiB, 2 CPUs; client in a second container; both builds.
set -eu
IMG=public.ecr.aws/docker/library/golang:1.27.5-bookworm@sha256:d4287285014a0f2664e06158c254c19ac707abbdc2120e66cf6a5b6b6d29ed8f
load() { cut -d' ' -f1-3 /proc/loadavg; }
echo "== host: $(nproc) vCPU, $(free -m | awk '/Mem:/{print $2}') MiB,$(grep -m1 'model name' /proc/cpuinfo | cut -d: -f2), kernel $(uname -r), load $(load), containers running: $(docker ps -q | wc -l)"
if [ "$(docker ps -q | wc -l)" != "0" ]; then echo "ABORT: other containers are running"; docker ps --format '{{.Names}}'; exit 3; fi

docker volume create tick705-gomod >/dev/null
docker run --rm -v "$PWD":/src -v tick705-gomod:/go/pkg/mod -w /src "$IMG" sh -c '
  set -e
  go build -o /src/spike-linux .
  rm -rf /tmp/f && mkdir /tmp/f && cp *.go go.mod go.sum qjs-fork-nanosleep.patch /tmp/f/ && cd /tmp/f
  go mod download github.com/fastschema/qjs
  cp -r "$(go list -m -f "{{.Dir}}" github.com/fastschema/qjs)" qjs-fork && chmod -R u+w qjs-fork
  (cd qjs-fork && git apply ../qjs-fork-nanosleep.patch)
  go mod edit -replace github.com/fastschema/qjs=./qjs-fork
  go build -o /src/spike-linux-fork .'

echo "== 1. all cases, 1 GiB, load $(load)"
for B in spike-linux spike-linux-fork; do
  echo "-- $B"
  docker run --rm --memory=1g --cpus=2 -v "$PWD":/src -w /src "$IMG" ./$B all qjs
done

echo "== 2. memory cases at 256 MiB, load $(load)"
for ML in off 192MiB; do
  for C in mem-loop mem-string mem-buffer; do
    docker run --rm --memory=256m --memory-swap=256m --cpus=2 -e GOMEMLIMIT="$ML" -v "$PWD":/src -w /src "$IMG" \
      sh -c "./spike-linux-fork run qjs $C; echo \"{\\\"exit\\\":\$?,\\\"case\\\":\\\"$C\\\",\\\"cap\\\":\\\"256m\\\",\\\"gomemlimit\\\":\\\"$ML\\\"}\""
  done
done

echo "== 3. concurrent mem-loop in one process, 256 MiB, load $(load)"
for ML in off 192MiB; do
  for N in 1 2 4; do
    docker run --rm --memory=256m --memory-swap=256m --cpus=2 -e GOMEMLIMIT="$ML" -v "$PWD":/src -w /src "$IMG" \
      sh -c "./spike-linux-fork conc -n $N; echo \"{\\\"exit\\\":\$?,\\\"conc\\\":$N,\\\"cap\\\":\\\"256m\\\",\\\"gomemlimit\\\":\\\"$ML\\\"}\""
  done
done

echo "== 4. in-process bench (fork), load $(load)"
docker run --rm --memory=1g --cpus=2 -v "$PWD":/src -w /src "$IMG" ./spike-linux-fork bench qjs -n 2000

echo "== 5. engine in its own container, client in another, load $(load)"
docker network create tick705 >/dev/null 2>&1 || true
for B in spike-linux-fork spike-linux; do
  echo "-- engine build: $B"
  docker run -d --rm --name tick705-engine --network tick705 --memory=256m --memory-swap=256m --cpus=2 \
    -e GOMEMLIMIT=192MiB -e QJS_CACHE_DIR=/tmp/qjs-cache -v "$PWD":/src -w /src "$IMG" ./$B serve -addr :9000 >/dev/null
  docker run --rm --name tick705-client --network tick705 --cpus=1 -v "$PWD":/src -w /src "$IMG" \
    ./$B client -addr tick705-engine:9000 -n 2000
  docker logs tick705-engine 2>&1 | tail -20
  docker stop -t 1 tick705-engine >/dev/null
done
docker network rm tick705 >/dev/null
echo "== done, load $(load), containers running: $(docker ps -q | wc -l)"
