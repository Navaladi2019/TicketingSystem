#!/bin/sh
# One scored repeat: sh scored.sh <container> <repeat> <variants> [readers flag]
# 8 clients, 5 s warm-up and 15 s measured per cell. Writes out/scored-<repeat>.md
# and out/host-<repeat>.txt (time, host CPU %, threads busy outside Docker).
set -eu
cd "$(dirname "$0")"
export MSYS_NO_PATHCONV=1
rm -f out/stop "out/host-$2.txt"
powershell.exe -NoProfile -ExecutionPolicy Bypass -File hostload.ps1 -Out "out/host-$2.txt" -Stop out/stop &
docker exec "$1" /tmp/runner -mode bench -variant "$3" -warm 5s -run 15s -repeats 1 ${4:-} > "out/scored-$2.md" || echo "runner failed" >> "out/scored-$2.md"
touch out/stop; wait; rm -f out/stop
# Each cell with the highest load outside Docker while it ran; above 4 threads
# the line is flagged as noisy.
awk -F'|' -v OFS='|' -v h="out/host-$2.txt" 'function s(t,a){split(t,a,":");return a[1]*3600+a[2]*60+a[3]}
  BEGIN{while((getline l < h)>0){split(l,a," ");n++;at[n]=s(a[1]);o[n]=a[3]}}
  /^\| variant/{print $0" other threads busy | |";next} /^\|---/{print $0"---|---|";next} /^\|/{gsub(/ /,"",$11);b=s($11);m=0;c=0;for(i=1;i<=n;i++)if(at[i]>=b&&at[i]<=b+20){if(o[i]>m)m=o[i];c++} print $0" "(c?m:"?")" | "(m>4?"NOISY":"")" |"}' "out/scored-$2.md" > "out/t" && mv out/t "out/scored-$2.md"
