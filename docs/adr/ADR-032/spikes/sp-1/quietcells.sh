#!/bin/sh
# The deciding cells, each started only when the host is quiet (quiet.ps1), or
# after 60 s of waiting: sh quietcells.sh <container> <repeat> <seconds in all>
# Cells: the control, list and count, both capped at 500, 4 readers.
# The load outside Docker is sampled before each cell, not during it.
set -eu
cd "$(dirname "$0")"
export MSYS_NO_PATHCONV=1
end=$(($(date +%s) + $3))
echo "| variant | reader | query | repeat | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | before the cell |"
echo "|---|---|---|---|---|---|---|---|---|---|---|"
for c in "capped-500 0" "capped-500 2" "capped-500 4" "capped-500 6" "capped-500 8" "capped-500 1" "capped-500 3" "capped-500 5" "capped-500 7"; do
    [ "$(date +%s)" -lt "$end" ] || { echo "out of time before $c"; exit 0; }
    q=$(powershell.exe -NoProfile -ExecutionPolicy Bypass -File quiet.ps1 -Max 60 | tr -d '\r')
    docker exec "$1" /tmp/runner -mode bench -variant "${c% *}" -only "${c#* }" -warm 5s -run 15s | sed "s/ | 1 | / | $2 | /; s/\$/ ${q#host before the run: } |/"
done
