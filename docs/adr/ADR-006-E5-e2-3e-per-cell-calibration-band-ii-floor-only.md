---
type: adr-erratum
id: ADR-006-E5
title: "Erratum E5 to ADR-006 (amends E2): the (3e) serial-count check uses a per-cell calibrated control gate, and band (ii) is scored with the floor gate only"
status: ACCEPTED
date: 2026-12-05
issue: TICK-1279
rfc: none (erratum recording the Technical Architect's gate rulings on TICK-1098)
supersedes: none
amends: "[[ADR-006-E2-count-budget-170-serial-count]] E2-4 ((3e)'s host gate); [[ADR-006-A2-count-time-budget]] A2-8 (2a), for (3e) only"
source: "TICK-1098 rulings: 2026-12-03 (comment 01a23d08-0b9a, 'RULED: accept, with three changes') and 2026-12-04 (comment 01a24217-8e3e, 'RULED: (c)'); (3e) windows 5-8, PR #863 (squash 924f2c78) and PR #1094 (merge 0c076fd1), both into TICK-1159/s21c-e2; archived in docs/adr/ADR-006/spikes/e2-3e/"
deciders: Solution Architect (author; verdict ACCEPTED 2026-12-05); Technical Architect (author of both rulings; rev 0 critique, TICK-1279 comment 01a24487-f60d: no blocking findings, two text changes and two nits, all taken in rev 1, 'I don't need another round'); CTO (no tie-break needed: nothing contested)
---

# ADR-006 erratum E5 (amends E2): how the (3e) check gates the host

> **Status: ACCEPTED, rev 1** (2026-12-05). The Solution Architect gave the verdict on TICK-1279 after the Technical Architect's rev 0 critique, which had no blocking findings. Every change it asked for is taken, so nothing was contested and no CTO tie-break was needed. Number E5 is assumed: E4 is the highest ADR-006 erratum in `docs/adr/` on `main` and on `TICK-1159/s21c-e2`. Rev 0 and the verdict used the name `ADR-006-E2-E1`; it was renamed before merge because the handbook build accepts only `ADR-NNN-[AE]n` ids, and errata to an amendment or erratum are numbered at the parent ADR, as `ADR-001-E4` (amends A1) is. The content is unchanged by the rename.
>
> **Rev 1 changelog (TA critique, comment 01a24487-f60d).**
> - **Q1:** E5-3 now covers window 7 → 8 only, in the Technical Architect's text. Any other carry-over needs its own ruling.
> - **Q2:** the reuse rule in "Consequences" is now necessary, not sufficient: dropping the control gate for another cell needs a Technical Architect ruling, and the cell must have read 0% `unknown` in both arms in every window that scored it.
> - **Nit 1:** E5-3 cites TICK-1098 comment `01a242d1`, not PR #863, for the confirmation of the carry-over conditions.
> - **Nit 2:** E5-1 names the metric: the stability check and the 1.1 × median are both on the **control p95**. The p50 figures in E5-2's quote are a separate drift observation.
>
> **What this erratum is.** It writes down two gate deviations the Technical Architect ruled during the (3e) run on TICK-1098, so E2-4's text matches what produced the (3e) PASS. Both rulings were already accepted on TICK-1098 by the Solution Architect and are in force in the merged harness. E2-1 to E2-3 and E2-5 are not touched, and neither are (3e)'s pass line, ABBA order, verdict rule or plan checks.
>
> **Invariants source.** The project description defines no invariants, so the invariant check is **incomplete**. Checked against [[ADR-001-platform-blueprint]] §1, I1–I9, as ADR-006 and E2 are.

## In plain words

- **What changed:** (3e) compares two ways of running a list's count (arm A, the shipped one, against arm B, the fallback). Before and after each 15 s block, a *host gate* checks that the machine was quiet, so a slow block reflects the code and not a busy host. E2-4 used A2-8 (2a)'s fixed gate: a no-filter "control" list must have p95 ≤ 80.3 ms. That number is from an older seed and code, and an idle host failed it about half the time. So (3e) now measures its own gate per cell before the blocks (E5-1). For band (ii), whose control would not settle at all, the control gate is dropped, and only the floor gate (an absolute load check) is kept (E5-2).
- **Why it is safe:** the floor gate (`SELECT 1` p50 ≤ 3 ms) still judges every reading. A busy host can only make arm A slower, so a band (ii) p95 under 350 ms read on a busy host cannot be a false PASS. Band (ii) never shows `unknown` answers in either arm, so it adds nothing to the share comparison that the control gate protects. The `a50` cell, which does carry the share comparison, keeps a control gate.
- **Result it produced:** (3e) PASS. Band (ii), window 8: arm A p95 132.3 ms against the 350 ms limit, 0% `unknown` in both arms. `a50, pk = 3`, window 7, carried over: arm A 83.2% `unknown` against arm B's 93.6%, no `Gather` under arm A.
- **Codes used below:** *control*: the agents' no-filter list on P3-36's seed, read with the same 8 clients for 15 s. *Floor*: `SELECT 1` p50. *Cell*: one of (3e)'s two measured queries, band (ii) (`filter[kp]=3` over the agents) and `a50, pk = 3`. *Void*: the cell gets no score and makes (3e) INCONCLUSIVE (host).

## Decisions

| # | Decision |
|---|---|
| **E5-1** | **(3e) calibrates its control gate per cell** (Technical Architect, TICK-1098, 2026-12-03). It replaces A2-8 (2a)'s fixed 80.3 ms control gate for (3e) only; the (2) budget check is not rerun and keeps (2a). Before block 1 of each cell, the harness takes control-only readings (the same `host()` control, 8 clients, 15 s). **(1)** It stops when 3 readings in a row have a control p95 max/min ≤ 1.15 and all three floors pass, with at most 6 readings. **(2)** The cell's control gate is 1.1 × the median of those 3 control p95s (window 7, `a50`: 89.2 / 91.6 / 89.9 ms, max/min 1.027, gate 98.9 ms). The p50 figures in E5-2's quote are a separate drift observation, not the gated metric. **(3)** The cell is void (INCONCLUSIVE, host) if no stable 3 come up, or if the median is over 150 ms. The 150 ms cap is a sanity check with no measurement behind it. **(4)** The floor gate (`SELECT 1` p50 ≤ 3 ms) is unchanged and applies to every reading, calibration included; a failed floor breaks a run of three. Each cell is calibrated separately, because the S-A2-cancel fixture shrinks the agents' view between the two cells. Before band (ii)'s readings the harness settles: `CHECKPOINT`, wait until no autovacuum worker runs on the database (at most 5 min), then 60 s. At every gate reading it records autovacuum workers, the checkpointer and bgwriter deltas (from `pg_stat_bgwriter`: PostgreSQL 16 has no `pg_stat_checkpointer`), and `pg_stat_io` deltas for client backends. `raw.md` prints every reading, the chosen three and the gate. |
| **E5-2** | **Band (ii) drops the control gate** (Technical Architect, TICK-1098, 2026-12-04, ruling (c)). The deviation note, word for word: *"(3e) band (ii), window 8 on: the (2a) control gate is not applied. The control readings are printed, not gated. Basis: window 7, on a quiet host with PostgreSQL idle in all 6 readings (no autovacuum, checkpoint or disk reads), showed the control drifting from p50 30 to 47–56 ms. Host load can only raise arm A's latency, so a p95 ≤ 350 ms cannot be a false PASS, and the floor gate (p50 ≤ 3 ms) still guards against a false FAIL. Band (ii) has read 0% `unknown` in both arms in every window, so it does not contribute to the share comparison. `a50, pk = 3` keeps the calibrated control gate (window 7: 98.9 ms). Ruled by the Technical Architect, 2026-12-04."* In practice: band (ii) has no calibration loop; every block is gated on the floor only, before and after, with up to 2 reruns; a block that fails the floor three times makes the cell INCONCLUSIVE (host), the only way left for it to void. Arm A p95 > 350 ms on floor-clean blocks is a FAIL; otherwise E2-4's share line decides, as before. |
| **E5-3** | **Window 7's `a50` result carries over to window 8** (part of ruling (c); window 7 → 8 only). Window 8 ran band (ii) alone (`NAVA_E3_CELLS=band2`) and fed `e3Verdict` window 7's `a50` inputs unchanged. The carry-over was valid because all three conditions held, and breaking any one would have voided it: the code under test stayed T-E2-1 on `bdbf14e7`; the seed recipe stayed the same; the harness diff since `b7bd6ad8` was band (ii)'s gate path only. Any other carry-over needs its own ruling. The Technical Architect confirmed the conditions on `78995ef5` (TICK-1098, comment `01a242d1`). |

**Unchanged:** E2-4's pass line (arm A `unknown` share ≤ arm B's + max(1 point, 2 × SE)), arm A's band (ii) p95 ≤ 350 ms, the ABBA order, 8 clients × 15 s blocks, the plan check on `a50, pk = 3`, the verdict rule (`e3Verdict`, `TestE3Verdict`), ties to arm A, and E2-1, E2-2, E2-3, E2-5.

## Context it rests on

| Fact | Evidence | Known / inferred |
|---|---|---|
| The fixed 80.3 ms control gate is stale for (3e) | Window 5, idle host (floor 0.55–1.13 ms, all passing): `a50` control 78.1, 80.5, 85.6, 79.9, 80.6 ms, a 1.10× spread sitting on 80.3. Block 1 of both cells failed all 3 tries; no arm-A check failed | Known (`docs/data/adr-006-a2-gate.md`, window 5) |
| One baseline can't serve both cells | Window 5: band (ii) control p50 43–111 ms, `a50` control p50 31–39 ms; the fixture reassigns the agents' records between the cells | Known |
| Band (ii)'s control does not settle on a quiet host | Window 7: PostgreSQL idle in all 6 readings (no autovacuum, checkpoint or disk reads), floor passing on 5 of 6; control p50 moved from 30 to 47–56 ms after reading 1; no stable three | Known; the cause (request path or test process) is inferred, not shown |
| Band (ii) does not discriminate the arms on share | 0% `unknown` in both arms in every window that scored it; window 8: 0 of 2,540 (A), 0 of 2,311 (B) | Known |
| Host load only raises arm A's latency | Contention adds queueing and CPU wait; it cannot make a request faster | Inferred (ruling (c)'s stated basis) |
| The calibrated gate works where the control is stable | Window 7, `a50`: gate 98.9 ms, all 4 blocks pooled (block 4 after one rerun) | Known |

## The (3e) result under these rules

| Cell | Window, harness | Arm A `unknown` | Arm B `unknown` | Limit | Arm A p95 | Plan check | Cell |
|---|---|---|---|---|---|---|---|
| band (ii) `kp = 3`, agents | 8 (2026-12-05 02:56–03:09Z), `78995ef5`, floor only | 0 of 2,540 | 0 of 2,311 | 0.0100 | **132.3 ms** (limit 350) | reported only: no `Gather` in either arm | **PASS** |
| `a50, pk = 3` | 7 (2026-12-04 17:06–17:21Z), `b7bd6ad8`, calibrated 98.9 ms, carried over | 823 of 989 (0.8322) | 944 of 1,009 (0.9356) | 0.9639 | 285.2 ms (not gated) | no `Gather` under A; `Gather` under B, peak 7 workers | **PASS** |

**(3e) PASS** (`e3Verdict`). (3a) leak check PASS in window 8: `pg_ls_tmpdir()` 0 files after the run and 60 s later; window 7 covered the spilling blocks (1,530 temp files, 3.96 GB, 0 left). Code under test: T-E2-1 on `bdbf14e7` (S21c). Windows 1–4 were lost or host-voided, window 5 failed the fixed gate, window 6 voided at calibration on a host busy with other agents' builds (floor failed 11 of 12).

## Consequences

- **Code:** none. Both rulings are already in the merged harness (`internal/server/records_e2_serial_perf_integration_test.go`, `scratch/tick-1098-e2-3e/run.sh`; PR #863 squash `924f2c78` into `TICK-1159/s21c-e2`).
- **E2-2 stands.** (3e) passed, so "If E2-2 falls away" does not apply and `CountBudget` = 170 ms with workers off ships with S21c. TICK-1099 (T-E2-3, the kit rerun) is unblocked.
- **Scope of the deviation:** (3e) only. A2-8 (2a)'s fixed gate still governs the (2) budget check and any other cell that cites it. A future (3e)-style A/B run should start from E5-1's calibrated gate. Dropping the control gate for another cell needs a Technical Architect ruling, and the cell must at least (i) be judged on a one-sided latency limit and (ii) have read 0% `unknown` in both arms in every window that scored it.
- **Register:** new row AR-TICK-1279-01 (R15 below).
- **Handbook:** the A2 gate benchmark page and the ADR-006-E2 page change subject (Technical Lead).

## Invariant check (incomplete: no project invariants)

| Invariant | Effect |
|---|---|
| I1 tenant wall | Not touched. Test harness gating only; no query, policy or role changes. |
| I2–I9 | Not touched. |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| R15 | (3e)'s band (ii) result was scored without a control gate, and E5-1's 150 ms void cap has no measurement behind it. If band (ii) ever shows `unknown` answers, its share comparison would run without drift protection between arms. Band (ii)'s control drift on a quiet host is unexplained. No isolation effect. | Technical Lead | Band (ii) shows any `unknown` share in either arm; the S21c kit (A2-8 (7)) reads band (ii) p95 above 300 ms; a later A/B run proposes reusing E5-2 for another cell |

## Rejected options

| Option | Why |
|---|---|
| Keep the fixed 80.3 ms gate | An idle host failed it half the time (window 5). It measured the code, not the host. |
| Re-baseline once for both cells | The fixture changes the control's workload between the cells (p50 43–111 vs 31–39 ms in window 5). |
| A fixed 60 s settle instead of the stability rule | A guess; the stability rule tests the same thing directly. |
| Band (ii): extend calibration to 12 readings | PostgreSQL was idle in window 7 and the control still drifted, so a longer warm-up has no shown reason to settle it; it would most likely spend 12 × 15 s and fall back anyway. |
| Band (ii): drop the floor gate too | The floor is the only guard against a false FAIL from host load. |
| Drop the control gate for `a50` too | `a50`'s share comparison carries the verdict (83.2% vs 93.6%); drift between arms there could change it. |
| Rerun `a50` in window 8 instead of carrying it over | It spends a CPU slot to re-measure a cell whose code, seed and harness path did not change; the carry-over conditions make that checkable. |
| Make the carry-over a general rule (rev 0's E5-3) | Ruling (c) was a one-off for one slot; nobody reviewed a general rule (TA critique, Q1). |

**Dissent:** none. Both rulings were accepted on TICK-1098 without objection, and the rev 0 critique had no blocking findings.

## Competitive Gate (ADR-008)

**Result:** PASS (no axis moved). This erratum changes how a test is gated, not product behaviour. It lets (3e) reach the verdict that ships E2's X3 (speed) gain: band (ii) within 350 ms p95.

## Evidence

- Critique: TICK-1279 comment 01a24487-f60d (rev 0, no blocking findings).
- Rulings: TICK-1098 comments 01a23d08-0b9a (2026-12-03) and 01a24217-8e3e (2026-12-04); Solution Architect acceptances 01a23d08-45ce and 01a24217-fef2.
- Gate record: `docs/data/adr-006-a2-gate.md`, (3e) section, on `TICK-1159/s21c-e2`; copied to `docs/adr/ADR-006/spikes/e2-3e/gate-3e-section.md`.
- Raw output: `docs/data/adr-006-a2-gate/run-e2-3e/window-{1..8}/` on `TICK-1159/s21c-e2`; windows 7 and 8 (`raw.md`, `plans.md`, `host.txt`) copied to `docs/adr/ADR-006/spikes/e2-3e/`.
- PRs: #863 (harness, squash `924f2c78`), #1094 (sync `main` → story, merge `0c076fd1`), both into `TICK-1159/s21c-e2`.
