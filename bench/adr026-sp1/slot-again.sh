#!/bin/sh
# Repeats rounds that ran while the host limited the machine to one vCPU. The
# first output stays in bin/sp1/slot; the repeat goes to a folder of its own.
#   sh slot-again.sh FOLDER ONLY UNIT...   ONLY as NAVA_SP1_ONLY; UNIT: files to measure again
# NAVA_SP1_TEST=FILE.gz: the test program to put in place first.
# It waits for the run before it. Under 1.5 GB free it ends the test.
cd "${NAVA_SP1_ROOT:-/data/workspace/sp1}" || exit 1
first=$(pwd)/bin/sp1/slot again=$(pwd)/bin/sp1/$1 only=$2
shift 2
log() { echo "$(date -u +%FT%TZ) $*"; }
busy() { pgrep -f 'run.sh slot' >/dev/null; }
log "waiting, then again: $*"
while busy; do sleep 5; done
[ ! -e "$again" ] || { log "$again is there already"; exit 1; }
mkdir -p "$again"
cp "$first"/*.jsonl "$first/plans.txt" "$again"/
for unit in "$@"; do rm "$again/$unit" || exit 1; done
if [ -n "${NAVA_SP1_TEST:-}" ]; then
    gunzip -c "$NAVA_SP1_TEST" > bin/sp1/sp1.next.exe && chmod +x bin/sp1/sp1.next.exe && mv bin/sp1/sp1.next.exe bin/sp1/sp1.test.exe || exit 1
fi
log "test $(sha256sum bin/sp1/sp1.test.exe | cut -c1-12)"
NAVA_SP1_SLOT=1 NAVA_SP1_OUT=$again NAVA_SP1_ONLY=$only NAVA_PERF_SECONDS=30 sh bench/adr026-sp1/run.sh start
sleep 10
while busy; do
    free=$(df -Pm . | awk 'NR == 2 {print $4}')
    if [ "$free" -lt 1500 ]; then log "STOPPED: only $free MB free"; pkill -x sp1.test.exe; exit 1; fi
    sleep 5
done
if grep -q '^finished:' "$again/slot.log"; then log finished; else log "ended without finishing, see slot.log"; exit 1; fi
