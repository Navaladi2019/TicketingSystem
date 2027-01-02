#!/bin/sh
# Runs beside run.sh on nava-bench. Changes no harness code.
# 1. After a table's three pairs it ends the test once and starts again, so the
#    rounds get a fresh database, with 30 s rounds (NAVA_PERF_SECONDS).
# 2. Under 1.5 GB free it ends the test before PostgreSQL runs out of disk.
cd /data/workspace/sp1 || exit 1
out=bin/sp1/slot
log() { echo "$(date -u +%FT%TZ) $*"; }
end() { pkill -x sp1.test.exe; for _ in $(seq 60); do docker ps -aq -f name=nava-sp1-pg | grep -q . || pgrep -f 'run.sh slot' >/dev/null || return 0; sleep 1; done; log "didn't end in 60 s"; exit 1; }
again() { NAVA_SP1_SLOT=1 NAVA_SP1_ONLY='^create' NAVA_PERF_SECONDS=30 sh bench/adr026-sp1/run.sh start; }
n=0
while :; do
    sleep 5
    free=$(df -Pm /data | awk 'NR == 2 {print $4}')
    n=$((n + 1)); [ $((n % 60)) = 1 ] && log "free $free MB, files: $(ls $out/*.jsonl 2>/dev/null | wc -l)"
    if [ "$free" -lt 1500 ]; then log "STOPPED: only $free MB free"; end; exit 1; fi
    if grep -q '^finished:' $out/slot.log; then log finished; exit 0; fi
    for t in large-tenant small-tenants; do
        [ -e "/data/workspace/split-$t" ] && continue
        [ "$(ls $out/pair-create-gaps-$t-*.jsonl 2>/dev/null | wc -l)" = 3 ] || continue
        [ -e $out/rounds-create-gaps-$t.jsonl ] && continue
        log "pairs of $t complete, $free MB free: fresh database for the rounds"
        end; touch "/data/workspace/split-$t"; sleep 3; again
    done
done
