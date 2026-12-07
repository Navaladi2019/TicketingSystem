# SP-1H report (Senior Software Engineer, TICK-1301 comment 01a24e91-bb6d-7823-bdfc-82812e1169b0, 2026-12-07T03:35:03Z)

Verbatim copy of the result comment. Raw output and scripts: `../sp1h-raw.zip`.

**RESULT: DONE. SP-1h passes: driver F plans as RFC-028 rev 2 says, at 200k and 400k.** Three findings below bear on the ADR text: the `f ≤ m` term, the generic plan, and F\*.

All times are median / p95 ms over 20 runs, as `nava_app` with row-level security on. "Negated" is the 5-arm statement 12; "alone" is the region-only caller. F and CC totals matched in every cell.

## Rows 1, 2, 5 and 7 (f = 215)

| Size, caller | F negated | F alone | CC negated | CC alone | Verdict |
|---|---|---|---|---|---|
| 200k, root (rows 1, 2) | 3.88 / 3.92 | 1.33 / 1.36 | 140.65 / 141.41 | 125.24 / 125.75 | **pass** |
| 200k, `ou-9101` (row 5) | 3.84 / 3.87 | 1.31 / 1.35 | 116.78 / 121.22 | 101.77 / 102.22 | **pass** |
| 400k, root (row 7) | 7.76 / 8.21 | 1.59 / 1.98 | 513.03 / 548.39 | 417.19 / 439.98 | **pass** |
| 400k, `ou-9101` (row 7) | 7.78 / 8.14 | 1.62 / 1.95 | 464.55 / 505.08 | 395.70 / 458.48 | **pass** |

**Plan:** `rfv_text_value` → `Unique` → Nested Loop `records_pkey` (loops=215) → closure PK SubPlan. All custom-plan F cells at both sizes (96) drive this way.

## Row 3: f sweep (200k, after `VACUUM ANALYZE`; medians)
The count stops at 1,001 rows, so a root caller stops early. I added the worst case, a caller whose subtree holds no records, where F must probe every match.

| f | F neg / alone, root | F neg / alone, worst case | CC neg / alone, root | CC neg / alone, worst case |
|---|---|---|---|---|
| 215 | 4.0 / 1.4 | 3.2 / 0.9 | 147 / 129 | 2.6 / 0.3 |
| 1,000 | 22.5 / 16.3 | 18.0 / 13.7 | 393 / 391 | 3.0 / 0.2 |
| 2,500 | 14.0 / 9.0 | 19.4 / 14.0 | 148 / 157 | 3.5 / 0.2 |
| 4,000 | 13.9 / 9.4 | **28.9** / 22.4 | 82 / 100 | 4.1 / 0.2 |
| 5,000 | 13.9 / 9.3 | **35.1** / 28.2 | 64 / 76 | 4.4 / 0.2 |
| 10,000 | 12.0 / 9.4 | 63.6 / 54.5 | 23 / 38 | 5.2 / 0.2 |
| 20,000 | 6.2 / 9.6 | 6.2 / 104.0 | 6 / 19 | 6.2 / 0.2 |

**F\*:** the largest tested f at or under 30 ms is **4,000** (p95 30.75 in the negated worst case). I would keep **2,500**: on the spread data of row 4, the 3,033-unit caller at f = 2,500 already reads 30.8 ms negated.

## Row 4: sparse callers (200k spread, about 20 records per unit)

| Units | f | F neg / alone | CC neg / alone |
|---|---|---|---|
| 101 | 215 | 3.2 / 0.9 | 6.9 / 4.0 |
| 101 | 1,000 | 18.2 / 13.5 | **6.9 / 4.3** |
| 101 | 2,500 | 19.5 / 14.2 | **7.6 / 4.4** |
| 101 | 20,000 | 6.2 / 105.5 | 6.2 / **4.9** |
| 1,011 | 215 | 3.4 / 1.0 | 58.6 / 47.3 |
| 1,011 | 2,500 | 21.7 / 15.3 | 54.7 / 49.5 |
| 1,011 | 10,000 | 38.5 / 59.3 | **30.3** / 54.5 |
| 3,033 | 215 | 3.8 / 1.4 | 172.4 / 148.8 |
| 3,033 | 2,500 | 30.8 / 25.2 | 171.8 / 173.9 |

f = 1,000, 5,000, 10,000 and 20,000 for all three sizes are in the raw file.

**β:** at 101 units CC and F cross near f = 400, so **about 4 matches per unit**. At 1,011 units the crossing is near f = 8,000 (alone, interpolated), above F\*. At 3,033 units F was never slower. β = 1.0 is on the safe side.

## Row 6: probe alone (closure cap 2,501)

| Case | Median / p95 | Verdict |
|---|---|---|
| P3 alone (runs today) | 1.11 / 1.13 | reference |
| Broad, E = 1 | 1.80 / 1.81 | **pass** (≤ 2) |
| Broad, E = 3 | 3.00 / 3.04 | reported |
| Selective at root | 1.93 / 1.95 | **pass** (≤ 6) |
| Broad, E = 1, right after a bulk update, no vacuum | 2.42 / 2.49 | reported |

## Row 8: generic plan (report only)

| Size | F negated | F alone |
|---|---|---|
| 200k | 40.75 / 40.95 | **845.60 / 866.66** |
| 400k | 90.21 / 92.27 | **2,276 / 2,332** |

## Findings for the ADR
1. **`f ≤ m` can pick the slower plan.** "F never reads more than CC" holds for rows, not for time: one F probe costs several times one CC row. At 101 units and f = 1,000, m = 1,998, so the rule picks F, which takes 18.2 ms against CC's 6.9 (alone: 13.5 against 4.3). The loss is small in absolute terms, and the same term wins by 30 times or more on the dense subtree.
2. **The text fixes the outer drive, not the inner index.** Under a generic plan, F alone reads `records` through `records_list_updated` instead of `records_pkey`. The server uses custom plans, so nothing breaks today. D7's "the bound comes from the text" should say it also depends on custom plans, and the CI plan test should check `records_pkey`.
3. **Today's CC is worse than the 123 ms we quoted for some values.** At root with f = 1,000 it takes about 390 ms: it probes `rfv_text` once per record (200,000 loops).

## Method notes
- Same seed and code as SP-1g (`main` at `6cc0f72` plus PR #1129's commit), InstaBox 4 vCPU / 8 GB, `postgres:16.10`.
- The first 400k seed filled the box's root disk. The rerun kept the Postgres data on `/data`.
- Row 4's spread updates `records` with triggers off (`session_replication_role = replica`), because the audit trigger rejects a hand update.
- The raw 200k file also has the first sweep, run before the vacuum. There CC at f = 215 read 362 ms.
- I did not run the predicate-form (P) rerun from the 02:37Z comment: rev 2 replaces it. There is no two-filter row, as you specified.
- Box rules from the 03:02Z comment: I used account 3, which had no other box, so I removed nothing else. `sp1g-perf` is deleted. No product code changed, no PR, and no `task test` / `task lint` run. The harness test passed at both sizes.

Attached: `raw-200k.md`, `raw-400k.md`, `sp1h.py` (it loads `sp1g.py`), `sp1g.py`, `seed.sh`, `plancheck.py`.
