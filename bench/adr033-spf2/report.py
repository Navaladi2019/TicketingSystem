"""Tables for docs/adr/ADR-033/spikes/sp-f2/README.md from one run's raw output.

pair_difference, p95 and the noise rule are SP-1's (bench/adr026-sp1/report.py).
"""
import json
import os
import random
import statistics
import sys

LINE, ROOM = 50.0, 2.8  # ms: the budget, and what the reference machine has to spare
MOVING = 28  # of 32 transfers, in the median of a round
PASS, FAIL, NOT_PROVEN, NO_ROWS, RULES = "PASS", "FAIL", "PASS NOT PROVEN", "NOT COMPLETE", "THE TECHNICAL ARCHITECT RULES"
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


def failed(r):
    """Transfers or saves that failed: over 1%, or no save at all."""
    out = []
    if r["state"] != TODAY and r["failed_transfers"] > 0.01 * (r["files_up"] + r["files_down"]):
        out.append("over 1% of the transfers failed")
    if r["saves"] == 0:
        out.append("no save succeeded")
    elif r["errors"] > 0.01 * (r["saves"] + r["errors"]):
        out.append("over 1% of the saves failed")
    return out


def thin(r):
    """Transfers that didn't fail, but are too few to prove a pass."""
    out = []
    if r["state"] != TODAY:
        if statistics.median([x["active"] for x in r.get("load") or []] or [0]) < MOVING:
            out.append(f"fewer than {MOVING} transfers moving bytes in the median")
        if r["files_up"] == 0 or r["files_down"] == 0:
            out.append("no file finished in one direction")
    return out


def missing(r):
    """Why a counted round proves no pass: its transfers or its saves are missing."""
    return thin(r) + failed(r)


def broken(r):
    """Why a smoke round stops the slot: the harness doesn't work. Thin load is a result, not a reason."""
    still = r["state"] != TODAY and 0 in (r["blocks_hashed"], r["blocks_checked"])
    return (["no block moved in one direction"] if still else []) + failed(r)


def named(rows, why):
    """Each reason once, with its rounds."""
    at = {}
    for r in rows:
        for w in why(r):
            at.setdefault(w, []).append(r["round"])
    return [f"{w if len(w) <= 120 else w[:117] + '...'} (round{'s' if len(n) > 1 else ''} {', '.join(map(str, n))})" for w, n in at.items()]


def p95s(rows):
    """Each round's p95. A round in which every save failed has none: its 0 ms isn't a time."""
    return [r["p95_ms"] for r in rows if r["saves"] > 0]


def judge(rows, todays, pair):
    """One table, one deployment.

    A p95 over the line stays a fail when transfers are missing: more of them
    wouldn't make it faster. A pass needs the transfers and the saves.
    """
    if not rows:
        return {"status": NO_ROWS}
    mine, base, near = p95s(rows), p95s(todays), noise_of(pair, p95s(todays))
    value, today = (statistics.median(v) if v else None for v in (mine, base))
    if near is not None and mine:  # rounds under load can differ more than today's
        near = max([near] + [abs(v - value) for v in mine])
    lacks = named(rows, missing) + [f"today: {w}" for w in named(todays, missing)]
    out = {"value": value, "noise": near, "missing": lacks, "detail": "",
           "flags": [w for w in named(rows, lambda r: r.get("flags") or []) if w not in lacks],
           "within": value is not None and near is not None and abs(value - LINE) <= near}
    if value is None or (value <= LINE and lacks):
        out["status"] = NOT_PROVEN
    elif value <= LINE:
        out["status"] = PASS
    elif today is not None and today <= LINE:
        out["status"] = FAIL
    else:
        out["status"] = RULES
        if today is None:
            out["detail"] = "today has no p95 to compare with"
        else:
            over = value - today - ROOM
            how = f"not resolved against {ROOM} ms" if near is None or abs(over) <= near else f"adds {'less' if over < 0 else 'more'} than {ROOM} ms"
            out["detail"] = f"today is over the line too ({today:.1f} ms): {how}"
    return out


def overall(by_table):
    """One deployment in words. It passes only if it passes for the large and the small tenants."""
    tables = {c: by_table.get(c, {"status": NO_ROWS}) for c in (LARGE, SMALL)}
    status = next(s for s in (FAIL, NO_ROWS, NOT_PROVEN, RULES, PASS) if any(t["status"] == s for t in tables.values()))
    short = lambda c: c.removeprefix("create, gaps, ")
    why = lambda key: "; ".join(f"{short(c)}: {w}" for c, t in tables.items() for w in t.get(key, []))
    text = status
    # A fail is within the noise only if every table that fails is; for a pass, one is enough.
    close = [t["within"] for t in tables.values() if t["status"] == status] if status in (PASS, FAIL) else [False]
    if (all if status == FAIL else any)(close):
        text += ", WITHIN THE NOISE"
    lacks, flagged = why("missing"), why("flags")
    if status == NOT_PROVEN:
        text += f": {lacks}"
    elif lacks or flagged:
        text += f", with flagged rounds: {'; '.join(w for w in (lacks, flagged) if w)}"
    places = []
    for c, t in tables.items():
        if t.get("value") is None:
            places.append(f"{short(c)}: no p95")
            continue
        off = LINE - t["value"]
        places.append(f"{short(c)}: p95 {t['value']:.1f} ms, {abs(off):.1f} ms {'below' if off >= 0 else 'over'} the line, noise "
                      + (f"{t['noise']:.1f} ms" if t["noise"] is not None else "unknown") + (f", {t['detail']}" if t["detail"] else ""))
    return f"{text} [{'; '.join(places)}]"


def speed(rows):
    """MB/s in both directions, median of the rounds."""
    return statistics.median([r["mb_s_up"] + r["mb_s_down"] for r in rows]) if rows else 0


def smoke(folder):
    """Whether the slot may go on: 1 if the harness is broken in any round. Thin load is only noted."""
    rounds = read(folder, "rounds-")
    say = lambda why: [f"{r['combo']}, {r['state']}, round {r['round']}: {w}" for r in rounds for w in why(r)]
    bad, notes = say(broken) if rounds else ["no round"], say(thin)
    print("Smoke run: " + ("STOP" if bad else f"go on; {len(rounds)} rounds, and the harness works in all of them"))
    for line in bad:
        print(f"- {line}")
    for line in notes:
        print(f"- Note, doesn't stop the slot: {line}")
    return 1 if bad else 0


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
    at = {c: {s: [r for r in kept[c] if r["state"] == s] for s in (TODAY, ONE, TWO)} for c in combos}
    for c in combos:
        for s in (ONE, TWO):
            results[s][c] = judge(at[c][s], at[c][TODAY], noise.get(c))
    share = {c: f"{100 * speed(at[c][TWO]) / speed(at[c][ONE]):.0f}%" for c in combos if speed(at[c][ONE]) and at[c][TWO]}
    moved = ", ".join(f"{c.removeprefix('create, gaps, ')} {v}" for c, v in share.items())
    if trial:
        print("**TRIAL on small data: it shows that the harness works. None of its times is a result.**")
    else:
        print(f"**In one process: {overall(results[ONE])}. In two processes: {overall(results[TWO])}"
              f"; MB/s compared with one process: {moved or 'unknown'}.**")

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
        rows = {s: rs for s, rs in at[c].items() if rs}
        todays = p95s(rows.get(TODAY, []))
        today, near = statistics.median(todays) if todays else None, noise_of(noise.get(c), todays)
        print(f"\n### {c}\n")
        if not trial:
            print(f"Noise of this table: {near:.2f} ms. In the first line, a deployment's own rounds can make it larger.\n" if near is not None else "Noise of this table: unknown.\n")
            print("| State | Rounds | Saves | p50 ms | p95 ms (each round) | Added p95, ms (%) | p99 ms | Failed | Line: 50 ms | MB/s compared with one process |\n|---|---|---|---|---|---|---|---|---|---|")
            for s, rs in rows.items():
                v = statistics.median(p95s(rs) or [0])
                print(f"| {s} | {len(rs)} | {sum(r['saves'] for r in rs)} | {mid(rs, lambda r: r['p50_ms']):.1f} "
                      f"| **{v:.1f}** ({', '.join(format(r['p95_ms'], '.1f') for r in rs)}) | {added(v, today) if s != TODAY and today is not None else ''} "
                      f"| {mid(rs, lambda r: r['p99_ms']):.1f} | {sum(r['errors'] for r in rs)} | {results[s][c]['status'] if s != TODAY else ''} | {share.get(c, '') if s == TWO else ''} |")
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
        print("| State | " + " | ".join(f"CPU {p}" for p in parts) + " | Whole machine busy | Peak memory, MiB | WAL flush, ms | Had to wait for a connection | Requests waiting for one, on average |\n|" + "---|" * (len(parts) + 6))
        for s, rs in rows.items():
            peak = ", ".join(f"{p} {max(r['peak_rss_mib'].get(p, 0) for r in rs):.0f}" for p in sorted(rs[0]["peak_rss_mib"]))
            waits = ", ".join(f"{p} {sum(r['pool_waits'].get(p, 0) for r in rs)}" for p in sorted(rs[0]["pool_waits"]))
            queue = ", ".join(f"{p} {statistics.mean(r['pool_wait_ms'].get(p, 0) / 1000 / r['seconds'] for r in rs):.1f}" for p in sorted(rs[0]["pool_wait_ms"]))
            print(f"| {s} | " + " | ".join(f"{mid(rs, lambda r: r['cores'].get(p, 0)):.2f}" for p in parts)
                  + f" | {mid(rs, lambda r: r['cpu_busy_percent']):.0f}% | {peak} | {mid(rs, lambda r: r['wal_sync_ms']):.2f} | {waits} | {queue} |")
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
    if sys.argv[1] == "--smoke":
        sys.exit(smoke(sys.argv[2]))
    main(sys.argv[1])
