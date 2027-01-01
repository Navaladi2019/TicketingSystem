"""Tables for docs/adr/ADR-033/spikes/sp-f2/README.md from one run's raw output.

pair_difference, p95 and the noise rule are SP-1's (bench/adr026-sp1/report.py).
"""
import json
import os
import random
import statistics
import sys

LINE, ROOM = 50.0, 2.8  # ms: the budget, and what the reference machine has to spare
TODAY, ONE, TWO = "today", "32 transfers, one process", "32 transfers, two processes"
LARGE, SMALL = "create, gaps, large tenant", "create, gaps, small tenants"
RESAMPLES = 2000


def read(folder, kind):
    """The lines of every complete unit of a kind; a .part file is a unit that was cut."""
    rows = []
    for name in sorted(os.listdir(folder)):
        if name.startswith(kind) and name.endswith(".jsonl"):
            with open(os.path.join(folder, name), encoding="utf-8") as f:
                rows += [json.loads(line) for line in f if line.strip()]
    return rows


def added(value, today):
    """What a state adds to today, in ms and in percent."""
    return f"{value - today:+.2f} ({100 * (value - today) / today:+.1f}%)" if today else f"{value - today:+.2f}"


def p95(ranked, size, weight):
    """The p95 of (latency, block) sorted slowest first, block i (size[i] saves) counting weight[i] times."""
    left = 0.05 * sum(n * w for n, w in zip(size, weight))
    for value, i in ranked:
        left -= weight[i]
        if left < 0:
            return value
    raise ValueError("no saves")


def pair_difference(blocks, seed=2021):
    """p95 of arm B minus arm A in ms, each arm's p95, and the difference's 95% interval.

    Whole blocks are resampled, the four of one A B B A together.
    """
    ranked = {arm: sorted(((us / 1000, i) for i, b in enumerate(blocks) if b["arm"] == arm for us in b["us"]), reverse=True)
              for arm in "AB"}
    size = {arm: [len(b["us"]) if b["arm"] == arm else 0 for b in blocks] for arm in "AB"}
    a, b = (p95(ranked[arm], size[arm], [1] * len(blocks)) for arm in "AB")
    groups, rng, diffs = len(blocks) // 4, random.Random(seed), []
    for _ in range(RESAMPLES):
        weight = [0] * len(blocks)
        for g in rng.choices(range(groups), k=groups):
            for i in range(4 * g, 4 * g + 4):
                weight[i] += 1
        diffs.append(p95(ranked["B"], size["B"], weight) - p95(ranked["A"], size["A"], weight))
    diffs.sort()
    return b - a, a, b, diffs[int(0.025 * RESAMPLES)], diffs[int(0.975 * RESAMPLES) - 1]


def noise_of(pair, todays):
    """The larger of the today / today interval's far end and today's round farthest from its median, in ms."""
    if pair is None or not todays:
        return None
    mid = statistics.median(todays)
    return max([pair] + [abs(v - mid) for v in todays])


def verdict(today, value, noise):
    """One table, one deployment: the 50 ms line; if today is over it, the Technical Architect rules."""
    if value is None:
        return "not measured"
    if value <= LINE:
        return "pass"
    if today is None or today <= LINE:
        return "**fail**"
    over = value - today - ROOM
    if noise is None or abs(over) <= noise:
        how = f"not resolved against {ROOM} ms"
    else:
        how = f"adds {'less' if over < 0 else 'more'} than {ROOM} ms"
    return f"**today is over the line too**: {how}; the Technical Architect rules"


def overall(by_table):
    """The issue's table: one deployment passes only if it passes for the large and the small tenants."""
    vs = [by_table.get(LARGE, "not measured"), by_table.get(SMALL, "not measured")]
    if all(v == "pass" for v in vs):
        return "PASS"
    if "**fail**" in vs:
        return "FAIL"
    return "NOT COMPLETE" if "not measured" in vs else "THE TECHNICAL ARCHITECT RULES"


def flags(rows, name):
    for r in rows:
        if r.get("flags"):
            print(f"- Flagged: {name(r)}: {'; '.join(r['flags'])}")


def steps(load):
    """Files and blocks between two samples: what moved at each second."""
    last = {"up": 0, "down": 0, "hashed": 0, "checked": 0}
    for s in load:
        yield {k: s[k] - last[k] for k in last}
        last = s


def main(folder):
    rounds, pairs, sums = read(folder, "rounds-"), read(folder, "pair-"), read(folder, "sums")
    trial = any(r.get("trial") for r in rounds + pairs + sums)
    mid = lambda rows, f: statistics.median([f(r) for r in rows])
    out, noise, results = [], {}, {ONE: {}, TWO: {}}
    for p in pairs:
        diff, a, b, low, high = pair_difference(p["blocks"])
        noise[p["combo"]] = max(abs(low), abs(high))
        out.append((p, diff, a, b, low, high))
    combos = list(dict.fromkeys(r["combo"] for r in rounds))
    kept = {c: [r for r in rounds if r["combo"] == c and r["round"] > 0] for c in combos}
    for c in combos:
        of = lambda s: [r["p95_ms"] for r in kept[c] if r["state"] == s]
        today = statistics.median(of(TODAY)) if of(TODAY) else None
        for s in (ONE, TWO):
            results[s][c] = verdict(today, statistics.median(of(s)) if of(s) else None, noise_of(noise.get(c), of(TODAY)))
    if trial:
        print("**TRIAL on small data: it shows that the harness works. None of its times is a result.**")
    else:
        print(f"**In one process: {overall(results[ONE])}. In two processes: {overall(results[TWO])}.**")

    if pairs:
        print("\n### Noise: today against itself\n")
        print("| Table | Blocks | Saves, A / B | p95 ms, A / B | Difference, ms (%) | 95% interval, ms | Failed |\n|---|---|---|---|---|---|---|")
        for p, diff, a, b, low, high in out:
            n = [sum(len(x["us"]) for x in p["blocks"] if x["arm"] == arm) for arm in "AB"]
            times = "(trial) | | |" if trial else f"{a:.1f} / {b:.1f} | {added(b, a)} | {low:+.2f} to {high:+.2f} |"
            print(f"| {p['combo']} | {len(p['blocks'])} of {p['block_ms'] / 1000:g} s | {n[0]} / {n[1]} | {times} {p['errors']} |")
        print()
        flags(pairs, lambda p: p["combo"])

    for c in combos:
        rows = {s: [r for r in kept[c] if r["state"] == s] for s in (TODAY, ONE, TWO)}
        rows = {s: rs for s, rs in rows.items() if rs}
        todays = [r["p95_ms"] for r in rows.get(TODAY, [])]
        today, near = statistics.median(todays) if todays else None, noise_of(noise.get(c), todays)
        print(f"\n### {c}\n")
        if not trial:
            print(f"Noise of this table: {near:.2f} ms.\n" if near is not None else "Noise of this table: unknown.\n")
            print("| State | Rounds | Saves | p50 ms | p95 ms (each round) | Added p95, ms (%) | p99 ms | Failed | Line: 50 ms |\n|---|---|---|---|---|---|---|---|---|")
            for s, rs in rows.items():
                v = mid(rs, lambda r: r["p95_ms"])
                print(f"| {s} | {len(rs)} | {sum(r['saves'] for r in rs)} | {mid(rs, lambda r: r['p50_ms']):.1f} "
                      f"| **{v:.1f}** ({', '.join(format(r['p95_ms'], '.1f') for r in rs)}) | {added(v, today) if s != TODAY and today is not None else ''} "
                      f"| {mid(rs, lambda r: r['p99_ms']):.1f} | {sum(r['errors'] for r in rs)} | {results[s][c] if s != TODAY else ''} |")
            print()
        print("Load, over all counted rounds:\n")
        print("| State | Transfers running at a second, least / median | Seconds with fewer than 30 | Moving bytes in the server, least / median | Files up / down | Blocks hashed / checked | Seconds without a block | MB/s up / down |")
        print("|---|---|---|---|---|---|---|---|")
        for s, rs in rows.items():
            if s == TODAY:
                continue
            load = [x for r in rs for x in r.get("load") or []]
            idle = sum(1 for r in rs for d in steps(r.get("load") or []) if d["hashed"] + d["checked"] == 0)
            run, act = ([x[k] for x in load] or [0] for k in ("running", "active"))
            print(f"| {s} | {min(run)} / {statistics.median(run):g} | {sum(v < 30 for v in run)} of {len(load)} | {min(act)} / {statistics.median(act):g} "
                  f"| {sum(r['files_up'] for r in rs)} / {sum(r['files_down'] for r in rs)} | {sum(r['blocks_hashed'] for r in rs)} / {sum(r['blocks_checked'] for r in rs)} "
                  f"| {idle} | {'(trial)' if trial else format(mid(rs, lambda r: r['mb_s_up']), '.0f') + ' / ' + format(mid(rs, lambda r: r['mb_s_down']), '.0f')} |")
        print("\nMachine, median of the counted rounds. CPU in cores; memory is the highest of any round:\n")
        parts = ["core", "core16", "files", "store", "pg", "driver"]
        print("| State | " + " | ".join(f"CPU {p}" for p in parts) + " | Whole machine busy | Peak memory, MiB | WAL flush, ms | Waits for a connection |\n|" + "---|" * (len(parts) + 5))
        for s, rs in rows.items():
            peak = ", ".join(f"{p} {max(r['peak_rss_mib'].get(p, 0) for r in rs):.0f}" for p in sorted(rs[0]["peak_rss_mib"]))
            waits = ", ".join(f"{p} {sum(r['pool_waits'].get(p, 0) for r in rs)}" for p in sorted(rs[0]["pool_waits"]))
            print(f"| {s} | " + " | ".join(f"{mid(rs, lambda r: r['cores'].get(p, 0)):.2f}" for p in parts)
                  + f" | {mid(rs, lambda r: r['cpu_busy_percent']):.0f}% | {peak} | {mid(rs, lambda r: r['wal_sync_ms']):.2f} | {waits} |")
        print()
        flags(kept[c], lambda r: f"{r['state']}, round {r['round']}")

    if sums:
        print("\n### The two sums behind a reservation, as `nava_app` with row-level security\n")
        print("| Sum | Group | Files in the tenant | Files in the group | Runs | p50 ms | p95 ms |\n|---|---|---|---|---|---|---|")
        for s in sums:
            times = "(trial) | " if trial else f"{s['p50_ms']:.1f} | {s['p95_ms']:.1f}"
            print(f"| {s['sum']} | {s['group']} | {s['files_in_tenant']} | {s['files_in_group']} | {s['runs']} | {times} |")


if __name__ == "__main__":
    sys.stdout.reconfigure(encoding="utf-8")
    main(sys.argv[1])
