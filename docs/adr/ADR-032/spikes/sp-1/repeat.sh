#!/bin/sh
# One repeat of the deciding cells on nava_half and nava_worst:
#   sh repeat.sh <container> <name> [-counts]
# 8 clients, 3 s warm-up, 10 s measured. Writes out/repeat-<name>.md with the
# host's CPU (%) while each cell ran, and threads busy outside Docker (estimate).
set -eu
cd "$(dirname "$0")"
export MSYS_NO_PATHCONV=1
rm -f out/stop "out/host-r$2.txt"
powershell.exe -NoProfile -ExecutionPolicy Bypass -File hostload.ps1 -Out "out/host-r$2.txt" -Stop out/stop &
docker exec "$1" /tmp/runner -mode final ${3:-} -warm 3s -run 10s > out/t || echo "runner failed" >> out/t
touch out/stop; wait; rm -f out/stop
{
    echo "| data | query | reader | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | host CPU % | threads busy outside Docker |"
    echo "|---|---|---|---|---|---|---|---|---|---|---|"
    awk -F'|' -v h="out/host-r$2.txt" 'function s(t,a){split(t,a,":");return a[1]*3600+a[2]*60+a[3]}
      BEGIN{while((getline l < h)>0){split(l,a," ");n++;at[n]=s(a[1]);c[n]=a[2];o[n]=a[3]}}
      {t=$10;gsub(/ /,"",t);b=s(t);m=0;x=0;k=0;for(i=1;i<=n;i++)if(at[i]>=b+1&&at[i]<=b+13){if(c[i]>x)x=c[i];if(o[i]>m)m=o[i];k++} print $0" "(k?x:"?")" | "(k?m:"?")" |"}' out/t
} > "out/repeat-$2.md"
rm -f out/t
