"""Tables for docs/adr/ADR-026/spikes/sp1/README.md from one run's raw output."""
import json
import os
import random
import statistics
import sys

LINE, ADDED, ZERO = 50.0, 2.8, 1.0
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
    return f"{value - today:+.2f} ({100 * (value - today) / today:+.1f}%)"


def p95(ranked, size, weight):
    """The p95 of (latency, block) sorted slowest first, block i (size[i] saves) counting weight[i] times."""
    left = 0.05 * sum(n * w for n, w in zip(size, weight))
    for value, i in ranked:
        left -= weight[i]
        if left < 0:
            return value
    raise ValueError("no saves")


def pair_difference(blocks, seed=1748):
    """p95 of arm B minus arm A in ms, each arm's p95, and the difference's 95% interval.

    Whole blocks are resampled, the four of one A B B A together: they ran side
    by side, so a slow drift stays in both arms and doesn't widen the interval.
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


def pair_verdict(low, high):
    if high <= ZERO:
        return "pass"
    return "**miss**" if low > ZERO else "**not resolved**"


def verdict(combo, state, today, value, noise):
    """The 50 ms line, or on a slow day at most ADDED more than today, give or take the noise."""
    if not combo.startswith("create, gaps") or state == "today" or state.startswith("0 handlers") or today is None:
        return ""
    if today <= LINE:
        return "pass" if value <= LINE else "**miss**"
    over = value - today - ADDED
    if noise is None:
        return "**not resolved** (no today / today pair)"
    if abs(over) <= noise:
        return "**not resolved**"
    return "pass" if over < 0 else "**miss**"


def noise_of(pair, todays, paired):
    """The larger of the today / today interval's far end and today's round farthest from its median, in ms."""
    if not todays or (paired and pair is None):
        return None
    mid = statistics.median(todays)
    return max([pair or 0.0] + [abs(v - mid) for v in todays])


def headroom(over_today, noise):
    """Added p95 beside what the reference machine has to spare (ADDED ms)."""
    if noise is None or abs(over_today - ADDED) <= noise:
        return f"**not resolved against {ADDED} ms**"
    return "less" if over_today < ADDED else "**more**"


def flags(rows, name):
    for r in rows:
        if r.get("flags"):
            print(f"- Flagged: {name(r)}: {'; '.join(r['flags'])}")


def main(folder):
    rounds, pairs, costs = read(folder, "rounds-"), read(folder, "pair-"), read(folder, "costs-")
    if any(r.get("trial") for r in rounds + pairs):
        print("**TRIAL on small data: it shows that the harness works. None of its times is a result.**")
        rounds = []
    noise = {}
    for combo in dict.fromkeys(p["combo"] for p in pairs):
        mine = [p for p in pairs if p["combo"] == combo]
        print(f"\n### {combo}: 0 handlers against today, in pairs\n")
        print("| Pair | Blocks | Saves, today / other | p95 ms, today / other | Added p95, ms (%) | 95% interval, ms | Failed | Line: at most 1 ms |")
        print("|---|---|---|---|---|---|---|---|")
        for p in mine:
            diff, a, b, low, high = pair_difference(p["blocks"])
            same = p["state"] == "today"
            if same:
                noise[combo] = max(abs(low), abs(high))
            n = [sum(len(x["us"]) for x in p["blocks"] if x["arm"] == arm) for arm in "AB"]
            print(f"| today / {p['state']} | {len(p['blocks'])} of {p['block_ms'] / 1000:g} s | {n[0]} / {n[1]} | {a:.1f} / {b:.1f} | **{added(b, a)}** "
                  f"| {low:+.2f} to {high:+.2f} | {p['errors']} | {'(the noise)' if same else '(trial)' if p.get('trial') else pair_verdict(low, high)} |")
        print()
        flags(mine, lambda p: f"today / {p['state']}")
    for combo in dict.fromkeys(r["combo"] for r in rounds):
        kept = [r for r in rounds if r["combo"] == combo and r["round"] > 0]
        states = sorted(dict.fromkeys(r["state"] for r in rounds if r["combo"] == combo), key=lambda s: (s != "today", s))
        of = lambda s, k: [r[k] for r in kept if r["state"] == s]
        today = statistics.median(of("today", "p95_ms")) if of("today", "p95_ms") else None
        near = noise_of(noise.get(combo.removesuffix(", 3 and 5 handlers")), of("today", "p95_ms"), combo.startswith("create, gaps"))
        print(f"\n### {combo}, in rounds\n")
        if today is not None and today > LINE:
            print(f"**Flag: slow day.** \"Today\" is {today:.1f} ms, so handlers may add at most {ADDED} ms. "
                  + ("Closer to that than the noise is not resolved.\n" if near is not None else "There is no today / today pair to judge that by.\n"))
        print(f"Noise of this table: {near:.2f} ms.\n" if near is not None else "Noise of this table: unknown.\n")
        print("| State | Rounds | Saves | p50 ms | p95 ms (each round) | Added p95, ms (%) | p99 ms | Failed | 50 ms line | Added, beside 2.8 ms |")
        print("|---|---|---|---|---|---|---|---|---|---|")
        for s in states:
            p95s = of(s, "p95_ms")
            if not p95s:
                continue
            mid = statistics.median(p95s)
            diff = "" if today is None or s == "today" else added(mid, today)
            print(f"| {s} | {len(p95s)} | {sum(of(s, 'saves'))} | {statistics.median(of(s, 'p50_ms')):.1f} | **{mid:.1f}** "
                  f"({', '.join(f'{v:.1f}' for v in p95s)}) | {diff} | {statistics.median(of(s, 'p99_ms')):.1f} "
                  f"| {sum(of(s, 'errors'))} | {verdict(combo, s, today, mid, near)} "
                  f"| {'' if diff == '' else headroom(mid - today, near)} |")
        print()
        flags(kept, lambda r: f"{r['state']}, round {r['round']}")
    if costs:
        print("\n### Cost of one save, 1 client, not timed\n")
        print("| Table | State | Round trips | Statements | Buffers | WAL, bytes | Executions | Outbox rows |")
        print("|---|---|---|---|---|---|---|---|")
        for c in costs:
            print(f"| {c['combo']} | {c['state']} | {c['round_trips']:.1f} | {c['statements']:.1f} | {c['buffers']:.0f} "
                  f"| {c['wal_bytes']:.0f} | {c['executions']:.1f} | {c['outbox_rows']:.1f} |")
    relay = read(folder, "relay")
    if relay:
        print("\n### Relay, one tenant\n\n| Run | Rows | Started | Dead | Retried | Seconds | Rows a second |\n|---|---|---|---|---|---|---|")
        for r in relay:
            print(f"| {r['rep']} | {r['rows']} | {r['started']} | {r['dead']} | {r['retried']} | {r['seconds']} | **{r['rows_per_second']}** |")


if __name__ == "__main__":
    sys.stdout.reconfigure(encoding="utf-8")
    main(sys.argv[1])
