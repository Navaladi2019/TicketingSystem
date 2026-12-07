#!/bin/sh
# Wait until the host is quiet by the S21 kit's own probes (host-probe.sh), so
# a run does not start into another task's lint or test job and get flagged.
# Quiet means no nava-it-* / nava-a2gate-* container, no Go toolchain process
# (exact image names: go, golangci-lint, compile, link, vet, asm, cgo, *.test)
# and other stacks' summed container CPU at or under S21_QUIET_CPU (default
# 50, the kit's median threshold), held for S21_QUIET_SECONDS in a row
# (default 60). Gives up after S21_QUIET_MAX_SECONDS (default 1800), exit 1.
# It matches processes by exact name, not by a pattern over the whole list:
# an earlier hand-written loop matched Windows' backgroundTaskHost.exe and
# taskhostw.exe and never saw quiet (TICK-1099, 2026-12-07).
#
# Usage, from the repository root:
#   sh docs/acceptance/S21/tools/wait-quiet.sh && sh docs/acceptance/S21/tools/run-kit.sh
set -eu
cd "$(dirname "$0")/../../../.."
if [ -f .env ]; then set -a; . ./.env; set +a; fi
COMPOSE_PROJECT_NAME=${COMPOSE_PROJECT_NAME:-nava-s21}
. docs/acceptance/S21/tools/host-probe.sh
need=${S21_QUIET_SECONDS:-60}
max=${S21_QUIET_MAX_SECONDS:-1800}
cpu_max=${S21_QUIET_CPU:-50}
start=$(date +%s)
quiet_since=
while :; do
  now=$(date +%s)
  busy="$(test_containers)$(toolchain_procs)"
  cpu=$(other_cpu | cut -d'|' -f1)
  if [ -z "$cpu" ]; then busy="$busy docker stats failed"
  elif [ "$cpu" -gt "$cpu_max" ]; then busy="$busy other stacks' CPU ${cpu}%"
  fi
  if [ -n "$(printf '%s' "$busy" | tr -d ' ')" ]; then
    quiet_since=
    echo "wait-quiet: busy at $(date -u +%H:%M:%SZ): $busy"
  else
    quiet_since=${quiet_since:-$now}
    if [ $((now - quiet_since)) -ge "$need" ]; then
      echo "wait-quiet: quiet for ${need} s at $(date -u +%H:%M:%SZ)"
      exit 0
    fi
  fi
  if [ $((now - start)) -ge "$max" ]; then
    echo "wait-quiet: still busy after ${max} s" >&2
    exit 1
  fi
  sleep 5
done
