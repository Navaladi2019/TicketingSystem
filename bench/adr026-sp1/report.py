"""Tables for docs/adr/ADR-026/spikes/sp1/README.md from one run's raw output."""
import json
import os
import statistics
import sys

LINE, ADDED, ZERO = 50.0, 2.8, 1.0


def read(folder, name):
    path = os.path.join(folder, name)
    if not os.path.exists(path):
        return []
    with open(path, encoding="utf-8") as f:
        return [json.loads(line) for line in f if line.strip()]


def verdict(combo, state, today, p95):
    if not combo.startswith("create, gaps") or state == "today" or today is None:
        return ""
    if state.startswith("0 handlers"):
        return "pass" if p95 <= today + ZERO else "**miss**"
    limit = LINE if today <= LINE else today + ADDED
    return "pass" if p95 <= limit else "**miss**"


def main(folder):
    rounds, costs = read(folder, "rounds.jsonl"), read(folder, "costs.jsonl")
    for combo in dict.fromkeys(r["combo"] for r in rounds):
        kept = [r for r in rounds if r["combo"] == combo and r["round"] > 0]
        states = list(dict.fromkeys(r["state"] for r in rounds if r["combo"] == combo))
        of = lambda s, k: [r[k] for r in kept if r["state"] == s]
        today = statistics.median(of("today", "p95_ms")) if of("today", "p95_ms") else None
        print(f"\n### {combo}\n")
        if today is not None and today > LINE:
            print(f"**Flag: slow day.** \"Today\" is {today:.1f} ms, so handlers may add at most {ADDED} ms.\n")
        print("| State | Rounds | Saves | p50 ms | p95 ms (each round) | Against today | p99 ms | Failed | Line |")
        print("|---|---|---|---|---|---|---|---|---|")
        for s in states:
            p95s = of(s, "p95_ms")
            if not p95s:
                continue
            p95 = statistics.median(p95s)
            diff = "" if today is None or s == "today" else f"{p95 - today:+.1f}"
            print(f"| {s} | {len(p95s)} | {sum(of(s, 'saves'))} | {statistics.median(of(s, 'p50_ms')):.1f} | **{p95:.1f}** "
                  f"({', '.join(f'{v:.1f}' for v in p95s)}) | {diff} | {statistics.median(of(s, 'p99_ms')):.1f} "
                  f"| {sum(of(s, 'errors'))} | {verdict(combo, s, today, p95)} |")
        for r in kept:
            if r.get("flags"):
                print(f"\n- Flagged: {r['state']}, round {r['round']}: {'; '.join(r['flags'])}", end="")
        print()
    if costs:
        print("\n### Cost of one save, 1 client, not timed\n")
        print("| Table | State | Round trips | Statements | Buffers | WAL, bytes | Executions | Outbox rows |")
        print("|---|---|---|---|---|---|---|---|")
        for c in costs:
            print(f"| {c['combo']} | {c['state']} | {c['round_trips']:.1f} | {c['statements']:.1f} | {c['buffers']:.0f} "
                  f"| {c['wal_bytes']:.0f} | {c['executions']:.1f} | {c['outbox_rows']:.1f} |")
    relay = read(folder, "relay.jsonl")
    if relay:
        print("\n### Relay, one tenant\n\n| Run | Rows | Started | Dead | Retried | Seconds | Rows a second |\n|---|---|---|---|---|---|---|")
        for r in relay:
            print(f"| {r['rep']} | {r['rows']} | {r['started']} | {r['dead']} | {r['retried']} | {r['seconds']} | **{r['rows_per_second']}** |")


if __name__ == "__main__":
    sys.stdout.reconfigure(encoding="utf-8")
    main(sys.argv[1])
