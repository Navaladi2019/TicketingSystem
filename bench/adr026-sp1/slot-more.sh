#!/bin/sh
# Runs beside slot-drive.sh on nava-bench. When the planned tables are finished,
# it puts the newer test in place (3 and 5 handlers always run) and starts it.
# Under 1.5 GB free it ends the test before PostgreSQL runs out of disk.
root=${NAVA_SP1_ROOT:-/data/workspace/sp1}
cd "$root" || exit 1
out=bin/sp1/slot new=bin/sp1/sp1.more.gz
log() { echo "$(date -u +%FT%TZ) $*"; }
ends() { grep -c '^finished:' "$out/slot.log"; }
log "waiting for the planned tables"
until [ "$(ends)" -ge 1 ] && ! pgrep -f 'run.sh slot' >/dev/null; do sleep 10; done
[ -e bin/sp1/sp1.first.exe ] || cp bin/sp1/sp1.test.exe bin/sp1/sp1.first.exe
gunzip -c "$new" > bin/sp1/sp1.next.exe && chmod +x bin/sp1/sp1.next.exe && mv bin/sp1/sp1.next.exe bin/sp1/sp1.test.exe || exit 1
before=$(ends)
NAVA_SP1_SLOT=1 NAVA_SP1_ONLY='^create' NAVA_PERF_SECONDS=30 sh bench/adr026-sp1/run.sh start
log "started 3 and 5 handlers, test $(sha256sum bin/sp1/sp1.test.exe | cut -c1-12)"
sleep 10
while pgrep -f 'run.sh slot' >/dev/null; do
    free=$(df -Pm "$root" | awk 'NR == 2 {print $4}')
    if [ "$free" -lt 1500 ]; then log "STOPPED: only $free MB free"; pkill -x sp1.test.exe; exit 1; fi
    sleep 5
done
if [ "$(ends)" -gt "$before" ]; then log finished; else log "ended without finishing, see slot.log"; exit 1; fi
