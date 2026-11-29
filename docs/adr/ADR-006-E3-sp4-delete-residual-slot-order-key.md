---
type: adr-erratum
id: ADR-006-E3
title: "Erratum E3 to ADR-006 (A3): the delete cost is a residual (not option D), line 1a is settled, P-1 and P-2 are adopted, P-3 is not and the compiler never emits the per-group merge"
status: PROPOSED
date: 2026-11-29
issue: TICK-1213
rfc: none (erratum from SP-4's stop rule, A3 §9.1; source thread TICK-1213, comment 01a22671-3bea, and the results comment 01a226b3-2927)
supersedes: none
amends: "[[ADR-006-A3-promoted-filter-slots]] §2 line 3, §3 P-1/P-2/P-3, A3-1 (index list and key), A3-4 (trigger columns), A3-6 (the open merge question), §8 residuals R-c and R-e, new R-g"
source: "SP-4 (TICK-1213, PR #999 at 07423414), one window 07:39-09:44Z on 2026-11-29; archived in docs/adr/ADR-006/spikes/a3-promoted-slots/sp4/"
deciders: Solution Architect (author); Technical Architect (critique pending); CTO (tie-break if contested)
---

# ADR-006 erratum E3: SP-4's results, the delete residual and the slot order key

> **Status: PROPOSED, rev 0** (2026-11-29). Written by the Solution Architect after SP-4's stop rule fired on §7 line 3. It waits for the Technical Architect's critique and, if anything is contested, the CTO's tie-break. Number E3 is assumed: E2 is the highest ADR-006 erratum in `docs/adr/` on main.
>
> **Invariants source.** The project description defines no invariants, so the invariant check is incomplete. Checked against [[ADR-001-platform-blueprint]] §1, I1–I9, as A3 is.

## In plain words

- **What happened:** A3 (promoted slots) was accepted on the condition that a timed run, SP-4, showed that inserting and deleting records stays about as fast as today. Inserts passed. Deletes failed on the average: 29 ms against today's 20 ms, 1.44 to 1.48 times. The rule then said: stop, and let the Solution Architect choose between the fallback design (option D) and accepting the cost.
- **The decision:** we accept the delete cost as a recorded residual. We do not switch to option D. Option D cannot make deletes cheaper (its delete is today's delete), and it makes every update of every filterable field slower.
- **Why the number is odd:** in each slot arm, one of the three runs read about 49 ms and the other two read 18.7–20.3 ms, the same as today. A delete adds nothing to the slot indexes, so the design gives no reason for the spikes, and we have not found one. A one-hour diagnostic run (not a gate) looks for the cause.
- **The rest of SP-4 also lands here:** the new sort column `px_list_at` (P-1) and the second index per slot (P-2) are adopted. They take the broad "value the newest rows lack" case from 290–559 ms to 73–129 ms. The rule for choosing between two query shapes (P-3) is not adopted: the simpler shape won every pair, so the compiler only emits that one.
- **Codes used below:** §7 lines 1a/1b/2a/2b/3 are RFC-025's write-cost lines, scored against D7 (today's side-table path) with the same number of flagged fields. *p95*: the 95th-percentile latency. *Provisional* (A1-8): within 10% of the line, either way. *Slot*: one of five typed columns `px_*` on `records` that a promoted field is copied into. R-c, R-e: A3's residuals.

## Decisions

| # | Decision |
|---|---|
| **E3-1** | **§7 line 3 (delete) is accepted as residual R-g. Option D is not chosen.** Measured: mean p95 28.7 ms (group only) and 29.4 ms (group + plain) against D7's 19.9 ms, ratios 1.441 and 1.475; line 1.15. Per rep, each slot arm has one cell at about 49 ms (48.5, 49.1) and two at 18.7–20.3 ms; D7 reads 19.2–21.3 ms. The fail stands as scored: the line is the mean, and E3 does not rescore it on medians or drop reps. Reasons, in order: **(1) D cannot fix it.** Under D, deleting a record deletes its side rows, which is D7's delete path plus two wider columns, so D's delete is at best D7's. B's delete is a heap `DELETE` (sets `xmax`; no index entry is added) and the BEFORE trigger is `INSERT OR UPDATE` only; WAL per delete was 12.4–24.6 kB across all three arms. Nothing in either design explains a 49 ms cell, so moving to D would trade an unexplained tail for an unknown one. **(2) D's cost lands on every write.** D rewrites the side row of every flagged field on every record update (heap row plus two index entries each), for every flagged type, promoted or not. That is unmeasured and larger by mechanism than B, whose updates pass 2a/2b. **(3) The size.** The worst cell is 49 ms p95 on a single-record delete; deletes are rare next to updates, and no D13 read line moves. **No rerun of line 3 to rescore it:** a passing rerun would not explain the two cells, and rerunning until a pass is not evidence. |
| **E3-2** | **R-g diagnostic (Performance pending, not a gate on T1).** One delete-only run in a CTO-granted window: D7, group, group + plain, **5 alternating reps** each, 30 s, 8 clients, the SP-4 harness unchanged, plus per-second samples of `pg_stat_bgwriter`/`pg_stat_checkpointer` (checkpoint start and end), `pg_stat_progress_vacuum` and autovacuum on `records` and `audit`, the D4 purge's timing, and `wait_event` of the 8 sessions. It is **recorded, not scored**. **Reopen trigger:** if 2 or more of the 10 slot cells are above 1.15 × D7's mean while no D7 cell is, and the samples do not tie them to a checkpoint, vacuum or purge that also runs under D7, E3 reopens through a new erratum on the delete path. That erratum looks at the mechanism first; D is a candidate only with its own measured cell. Owner: Postgres & Data Modeling Specialist. The same window carries E3-4's 2a rerun. |
| **E3-3** | **§7 line 1a is settled: pass.** 0.954 (group only) and 0.936 (group + plain) of D7, both above 0.90; A1-8 labels them provisional because they are within 10% of the line, which does not reopen a pass. Condition §9.1's 1a half is met. Line 1b reads 0.899 (group only, provisional miss) and 0.904 (group + plain, provisional pass); TICK-1205 read 1.029 at the same line; it is recorded, and it is not a stop line. |
| **E3-4** | **P-1 and P-2 are adopted together** into A3-1 and A3-4. **(a) Columns and trigger:** one column `px_list_at timestamptz`; the A3-4 BEFORE trigger fires on `INSERT OR UPDATE OF data, updated_at` and sets `px_list_at := NEW.updated_at` when any `px_*` is non-NULL, else NULL; the A3-5 sweeps set it too. **(b) Indexes, two per slot, both partial `WHERE px_<s> IS NOT NULL`, built `CONCURRENTLY`:** group `(tenant_id, entity_definition_id, px_<s>, assignment_group_id, px_list_at DESC, id DESC)` and plain `(tenant_id, entity_definition_id, px_<s>, px_list_at DESC, id DESC)`. **(c) Reads:** for the `updated_at` sort, a list filtered on a promoted field orders and keysets by `(px_list_at, id)` and still selects `updated_at` as `sort_key`. Evidence: 12 equality cells read 51 rows per slot scan at 72.6–129.1 ms (one compiled anti-correlated cell read 475 rows at 94.0 ms, inside the line); the no-ACL broad page needs the plain index and reads 51 rows (72.6 ms at 400k, 116.1 ms at 2.78M); the consistency check was 0 after (a), (d) and (e). **(d) The plain index's write cost is provisional:** line 2a reads 1.207 with it (1.076 without), inside A1-8's 10% band (≤ 1.265). It is settled by one rerun of 2a (3 alternating reps, both arms) in E3-2's window. If the rerun reads above 1.15, the Technical Architect and the CTO decide between keeping the plain index (2a becomes a residual) and dropping it (`DROP INDEX CONCURRENTLY` in a platform migration; no-ACL broad pages go back to R-e). Either way the column and the group index stay, so T1 is not held. |
| **E3-5** | **R-e is narrowed.** It now covers, on a promoted field: ranges (`lt`, `gte`, between) and `in` lists that match broadly (326–1,108 ms; the plan fetches every match, then sorts), and every sort other than `updated_at` (`created_at` anti-correlated: 844.2 ms). The per-value merge for `in` lists is not built now: narrow `in` lists pass (S-c2, 3 values: 100.3–107.5 ms), and the broad case is the same top-N problem as a range. Trigger unchanged: the A1-4 slow-list log line with `storage = slot`. |
| **E3-6** | **P-3 is not adopted, and A3-6's open question is closed: the compiler never emits the per-group `UNION ALL` merge.** The rule failed 1 of 17 pairs (S-b3 a6: merge 152.3 ms, compiled 129.1 ms), and its MCV variant failed the same cell. With `px_list_at`, the compiled single statement was faster than the merge in all 17 pairs, by 13–74 ms on equality cells. A promoted field therefore compiles exactly as A3-6 says: a column predicate inside the one list statement with the compiled row ACL. This removes the merge's cross-tenant test surface from T5. "Compiled always" was observed, not scored as a rule; T9's cells score it on the shapes T9 already runs. |
| **E3-7** | **R-c gets an operations note for `REINDEX CONCURRENTLY`.** On the 400k type, rebuilding one group slot index took 6.8 s under `ShareUpdateExclusiveLock` and live p95 rose to 964.9 ms over that window (about 200 operations). It is a recovery step, not part of a transition: run it only under an operator action, outside the tenant's peak, one index at a time. The cell does not say whether I/O or waits cause it; that is a Performance pending item for the Postgres specialist. The sweeps themselves pass D10 in both directions (demote +2.5%, promote +5.9%, `RowExclusiveLock`, autovacuum caught up 2m19s after the promote sweep), which closes R-c's "still to be reported" part. |

**Not changed:** A3-2, A3-3, A3-5's steps, A3-7's lines, A3-8, D1 (slots stay derived, rebuildable and never read into a payload), RLS and the row-ACL compiler, the A3-6 static test.

## Options considered for line 3

| Option | What it costs | What it buys | Verdict |
|---|---|---|---|
| **R. Accept as residual R-g, with a diagnostic (E3-1, E3-2)** | A delete p95 tail of up to ~49 ms in 1 of 3 cells; one hour of bench | T1 unblocked; the cause is looked for with samples that can name it | **Chosen** |
| D. Denormalize into side rows (A3 §6) with a spike | A spike window; every update of every flagged field rewrites side rows; P-1's read gains do not carry over (D has no `px_list_at` equivalent measured) | At best D7's delete, which B already matches in 4 of 6 cells | Rejected: cannot remove a tail that its own delete path shares, and costs every write |
| Rerun line 3 and score the rerun | One window | A pass would not explain the two cells | Rejected: rerunning to a pass is not evidence |
| Rescore on medians (0.98 / 1.05) | Nothing | A pass on paper | Rejected: the line is the mean (stop rule: do not work around it) |

## Effect on the plan (PLAN-007-A3, TICK-1211)

- **T1 (TICK-1212)** may merge once E3 is ACCEPTED and merged. Its migration carries the five slots, `px_list_at`, both partial indexes per slot (E3-4 (b)), and the trigger on `data, updated_at`. Security's U4/I3 sign-off (A3 §9.3) is unchanged.
- **T5** (compiler) drops the per-group merge: one statement, ordered by `(px_list_at, id)` on promoted filters with the `updated_at` sort.
- **New, Performance pending, owner Postgres specialist:** the E3-2 window (delete diagnostic plus the 2a rerun) and the E3-7 REINDEX characterisation. Neither gates a story.
- **Handbook:** the ADR-006-A3 and benchmark pages change (index list, R-e scope, R-g, the merge removed).

## Residuals (A3 §8, after E3)

| # | Residual | Owner | Trigger |
|---|---|---|---|
| R-c (updated) | Sweeps pass D10 both ways (E3-7). `REINDEX CONCURRENTLY` of a slot index pushes live p95 to ~965 ms for ~7 s on 400k | Postgres specialist | A sweep past +25% or replica lag; any REINDEX outside an operator action |
| R-e (narrowed) | Broad ranges and `in` lists on a promoted field, and sorts other than `updated_at` (326–1,108 ms) | Solution Architect | A1-4 slow-list line with `storage = slot` |
| **R-g (new)** | Delete p95 1.44–1.48 × D7 on the mean; one cell per slot arm at ~49 ms, cause not identified | Postgres specialist | E3-2's reopen rule; in production, delete p95 on promoted types above 1.15 × the same tenant's unpromoted types for a day |

## Invariants touched (check incomplete; ADR-001 I1–I9)

No change from A3 §7. Tenant isolation: the merge removal (E3-6) removes a code path; every read stays one statement under forced RLS. `px_list_at` is derived, never selected into a payload (D1). No new vendor, cost or component.

## Evidence

- `docs/adr/ADR-006/spikes/a3-promoted-slots/sp4/sp4-results.md` (verdicts and tables), `sp4-raw.md`, `sp4-explain.md` (one `EXPLAIN (ANALYZE, BUFFERS, SETTINGS)` per read cell, as `nava_app`, forced RLS, `force_custom_plan`), `sp4.host`. PR #999 head `07423414`, one window, no quick mode.
- Host gate: floor p50 0.55 ms before, 1.11 ms after; admin control 72.1 ms (line 80.3). The harness's a6-only control read 92.5 ms; it is not P3-36's agent-set control and read 88.2 ms on the idle smoke too. E3 accepts the specialist's reading that the gate passed.
