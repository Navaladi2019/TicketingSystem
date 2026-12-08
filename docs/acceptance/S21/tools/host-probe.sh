#!/bin/sh
# Host probes for the S21 kit's run validity (TICK-1049, TICK-1099), shared by
# run-kit.sh and wait-quiet.sh. Sourced, not run. Needs COMPOSE_PROJECT_NAME.

test_containers() { docker ps --format '{{.Names}}' 2>/dev/null | grep -E '^nava-(it|a2gate)-' | tr '\n' ' '; }
# Go toolchain processes by image name, cheap enough to run every 10 s: the go
# command, golangci-lint, the compiler and linker any build runs, and test
# binaries. gopls (an editor's language server) is not on the list.
toolchain_procs() {
  # Git Bash's ps -W lists Windows processes (about 0.6 s; tasklist takes 5 to
  # 13 s on a loaded host); procps has no -W and falls through.
  if ps -W >/dev/null 2>&1; then
    ps -W 2>/dev/null | tr -d '\r' | awk '{ print $NF }' | sed 's#.*[\\/]##'
  else
    ps -eo comm= 2>/dev/null
  fi | grep -iE '^(go|golangci-lint|compile|link|vet|asm|cgo)(\.exe)?$|\.test(\.exe)?$' | sort | uniq -c | awk '{ printf "%s x%s ", $2, $1 }'
}
# Other stacks' load, which the process list cannot see (another task's
# acceptance stack in use, run 8 of TICK-1099): the summed CPU % (100 = one
# core) of every container outside this project, then the top three. About 2 s
# a call. An empty total means docker stats failed, and kit.mjs flags it.
# The third field is this stack's own Postgres container (ADR-006-A6 A6-7,
# C6), recorded but never judged: it is the load the cells themselves cause.
other_cpu() {
  out=$(docker stats --no-stream --format '{{.Name}} {{.CPUPerc}}' 2>/dev/null) || { printf '|docker stats failed|'; return 0; }
  pg=$(printf '%s\n' "$out" | tr -d '%' | awk -v n="$COMPOSE_PROJECT_NAME-postgres-1" '$1 == n { printf "%.0f", $2 }')
  printf '%s\n' "$out" | grep -v "^$COMPOSE_PROJECT_NAME-" | tr -d '%' | sort -k2 -rn |
    awk -v pg="$pg" 'NF == 2 { t += $2; if (++n <= 3) top = top $1 "=" $2 " " } END { printf "%.0f|%s|%s", t, top, pg }'
}
