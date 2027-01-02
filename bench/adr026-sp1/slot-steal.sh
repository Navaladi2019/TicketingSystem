#!/bin/sh
# One line every 5 s: UTC time, percent of all 4 vCPUs used, percent taken by the host (steal).
set -- $(head -n 1 /proc/stat); 
p() { head -n 1 /proc/stat | awk '{u=$2+$3+$4+$7+$8; print u, $9, u+$5+$6+$9}'; }
a=$(p)
while sleep 5; do b=$(p); echo "$a $b" | awk -v t="$(date -u +%FT%TZ)" '{d=$6-$3; printf "%s %.1f %.1f\n", t, 100*($4-$1)/d, 100*($5-$2)/d}'; a=$b; done
