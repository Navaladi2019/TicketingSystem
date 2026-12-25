#!/bin/sh
# SP-2: the scored table from a run's output. For each cell and tenant: the
# three p95 values, their median, and PASS when the median is within 50 ms.
#   sh bench/adr019-sp2/table.sh bin/adr019-sp2-output-800000.txt
set -eu
grep '^RESULT cell=' "$1" | grep -v '50 clients' | awk '
{
    match($0, /cell="[^"]*"/); label = substr($0, RSTART + 6, RLENGTH - 7)
    match($0, /tenant=[0-9]+/); k = substr($0, RSTART + 7, RLENGTH - 7)
    match($0, /p95_ms=[0-9.]+/); v = substr($0, RSTART + 7, RLENGTH - 7)
    match($0, /tps=[0-9.]+/); t = substr($0, RSTART + 4, RLENGTH - 4)
    key = label "|" (k == 1 ? "large" : "small")
    if (!(key in n)) order[++m] = key
    vals[key, ++n[key]] = v; tps[key] = tps[key] (tps[key] == "" ? "" : " / ") int(t)
}
END {
    print "| Cell | Tenant | p95 of each repeat (ms) | Median p95 (ms) | tps | Limit 50 ms |"
    print "|---|---|---|---|---|---|"
    for (i = 1; i <= m; i++) {
        key = order[i]; c = n[key]
        for (a = 1; a <= c; a++) s[a] = vals[key, a] + 0
        for (a = 1; a <= c; a++) for (b = a + 1; b <= c; b++) if (s[b] < s[a]) { x = s[a]; s[a] = s[b]; s[b] = x }
        med = (c % 2) ? s[(c + 1) / 2] : (s[c / 2] + s[c / 2 + 1]) / 2
        list = ""
        for (a = 1; a <= c; a++) list = list (a > 1 ? " / " : "") vals[key, a]
        split(key, p, "|")
        printf "| %s | %s | %s | %.2f | %s | %s |\n", p[1], p[2], list, med, tps[key], (med <= 50 ? "PASS" : "**FAIL**")
    }
}'
