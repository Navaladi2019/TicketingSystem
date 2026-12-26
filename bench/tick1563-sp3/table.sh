#!/bin/sh
# SP-3: the scored table from a run's output. A cell passes when the median of
# its p95 values is within its limit; a write with the log must also have a
# median time within 5 ms of "write: today". A noisy repeat is flagged and
# kept: its p95 is over 1.5 times the cell's median.
#   sh bench/tick1563-sp3/table.sh bin/tick1563-sp3-output-800000.txt
set -eu
awk '
function med(key, what,   a, b, c, x, s) {
    c = cnt[key]
    for (a = 1; a <= c; a++) s[a] = val[key, what, a] + 0
    for (a = 1; a <= c; a++) for (b = a + 1; b <= c; b++) if (s[b] < s[a]) { x = s[a]; s[a] = s[b]; s[b] = x }
    return (c % 2) ? s[(c + 1) / 2] : (s[c / 2] + s[c / 2 + 1]) / 2
}
function field(name) { if (!match($0, name "=[0-9.]+")) return ""; return substr($0, RSTART + length(name) + 1, RLENGTH - length(name) - 1) }
/^PROBE/ { probes = probes (probes == "" ? "" : " / ") field("cpu_ms") " ms, " field("fdatasync_us") " us" }
/^RESULT cell=/ {
    match($0, /cell="[^"]*"/); label = substr($0, RSTART + 6, RLENGTH - 7)
    key = label "|" (field("tenant") == 1 ? "large" : "small")
    if (!(key in cnt)) order[++m] = key
    i = ++cnt[key]; val[key, "p50", i] = field("p50_ms"); val[key, "p95", i] = field("p95_ms")
    limit[key] = field("limit_ms") + 0; if (/ error=/) bad[key] = 1
}
END {
    print "| Cell | Tenant | p95 of each repeat (ms) | Median p95 (ms) | Median time (ms) | Limit p95 (ms) | Result |"
    print "|---|---|---|---|---|---|---|"
    for (i = 1; i <= m; i++) {
        key = order[i]; split(key, p, "|"); m95 = med(key, "p95"); m50 = med(key, "p50"); list = ""
        for (a = 1; a <= cnt[key]; a++) list = list (a > 1 ? " / " : "") val[key, "p95", a] (val[key, "p95", a] + 0 > 1.5 * m95 ? " (noisy)" : "")
        r = m95 <= limit[key] ? "PASS" : "**FAIL**"; gap = ""
        if (p[1] ~ /^write: log/) { g = m50 - med("write: today|" p[2], "p50"); gap = sprintf(" (%+.2f)", g); if (g > 5) r = "**FAIL**" }
        if (limit[key] == 0) r = "reported"
        if (key in bad) r = "**FAIL**, the script stopped: see the output"
        printf "| %s | %s | %s | %.2f | %.2f%s | %s | %s |\n", p[1], p[2], list, m95, m50, gap, (limit[key] == 0 ? "-" : limit[key]), r
    }
    print ""; print "Probes, in order: " probes
}' "$1"
