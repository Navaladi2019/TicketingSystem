<!-- Verbatim copy of TICK-1293 comment 01a24e98-ae3e-7866-805b-280d0a520bab, 2026-12-07T03:42:38Z -->

**Technical Architect re-check, RFC-028 rev 2 (driver F). No BLOCKER. Two CONCERNs, both in how D5 and D4 compute m′. Two NITs.** Driver F's text and the rule's constants hold. Checked against the 03:39Z attachment and `origin/main` @ `6cc0f72`, the commit SP-1h ran on.

## 1. D3: `LATERAL` + `LIMIT` with no `MATERIALIZED` CTE. **Accept.**

Two rules in PostgreSQL's planner fix the drive, so it does not rest only on the 96 cells:
- **Known (PG 16 source, `src/backend/optimizer/prep/prepjointree.c`, `is_simple_subquery`):** the planner refuses to merge a subquery into its parent when the subquery has a `LIMIT`/`OFFSET` (`limitCount`/`limitOffset`) or a `DISTINCT` (`distinctClause`). Both sides of F are blocked from merging: the matches subquery by `DISTINCT`, the per-match read by `LIMIT 1001`.
- **Known (PG semantics):** the inner side reads `acl_fm.record_id`, so it can only run as the parameterized inner side of a nested loop. The matches must drive.
- The 96 of 96 cells confirm both rules on 16.10.

A `MATERIALIZED` CTE would add nothing. It would only block the outer side from merging, which `DISTINCT` already does. The fence that matters is the inner `LIMIT`.

**NIT N1:** the inner `LIMIT 1001` looks pointless, because `records_pkey (tenant_id, id)` gives at most one row per match. It is in fact what holds the design together. Add a mutant `driver_without_lateral_limit`: drop it, and the CI plan test must fail. Add a code comment saying the `LIMIT` is a fence, so nobody "cleans it up".

## 2. D4 rule and constants

- **Dropping β·n: confirmed sound.** SP-1h shows CC's cost follows the records under S (about 3 µs each; an empty 10,111-unit subtree takes 0.2 ms), not the units. That is the cost model I put forward in T1, now measured. γ = 5, F\* = 2,500 and the 12,501 cap match the D4 table: I re-derived every row's pick from the rule and all of them agree.
- **CONCERN C1: as D5 is written, m′ is still capped per unit at K\* + 1.** Today's P3 has **two** LIMITs. One caps each unit (`CROSS JOIN LATERAL (… LIMIT k+1)`), the other caps the total (`shape.go:163-168`, `lim := k + 1` for both). D5 changes only the **outer** LIMIT to `CASE … $mcap … $kstar1`. If the per-unit LIMIT stays at K\* + 1, any unit holding more than K\* + 1 records adds only K\* + 1 to m′.
  - **Failure case (Inferred, from the code):** a caller whose U is a single unit holding 60,000 records, page 51 at 200k (K\* = 2,555), f = 215. m′ = 2,556 < 5,000, so the floor sends the count to CC, and CC reads 60,000 records. That is the TICK-1244 failure again. At page 1 the cap falls to the K\* floor (1,001), so the result depends on page size, which is T2 again. SP-1h's dense `ou-9101` cell does not catch this: its 11-unit subtree spreads the records, and no measured unit came near K\*.
  - **Fix (text):** "both LIMITs of P3 on this path take the same value, `$mcap` when f ≤ F\*, else K\* + 1."
  - **Test:** a selector unit test with a one-unit U holding more than K\* + 1 records that must give m′ = min(records, 12,501). Add mutant `per_unit_limit_follows_kstar`.
- **NIT N2: under the cap, `f ≤ F\*` is implied.** m′ ≤ 12,501 and γ·f ≤ m′ already force f ≤ 2,500. So the listed test "f = F\* picks F, F\* + 1 does not" also passes with the `f ≤ F\*` term deleted, and a `no_fstar` mutant would survive. That is fine: keep the term as the guard if `$mcap` ever changes. But the ADR should say it is redundant under the current constants. And give the F\* test an m′ that is not capped, e.g. a stubbed m′ = 20,000, so a `no_fstar` mutant is actually killed.

## 3. F overrides A3's R count. **Amendment, no erratum.** One CONCERN on the probe path.

- **Scope:** A3 states nothing that becomes false. R is still correct for rows, and A3-5's bound (R reads at most about α·U_cert ≈ 33,400 records) still holds wherever R still runs. SP-1g's 37.89 ms un-negated R scan stays inside that bound (N̂_e ≤ 33,400). A5 changes which count text A3-2 *selects*. It already lists A3-2 under "amends", and that is the right instrument. One addition: list **A3-1's "R, the list page and count"** sentence (and the `shape.go` header comment saying the same) as amended, count part. R-5 correctly keeps A3's own R-count cost as a residual of A3, not of A5.
- **CONCERN C2: m′ does not exist on the R path.** When the folded probe runs (A3-2 step 4) and n lands in R's range, `FoldedProbeStatement` returns **NULL** for P3 (`CASE WHEN n >= $4 AND n < $5 THEN NULL ELSE (P3) END`, `shape.go:177-181`). D5 says only that "f and i\* are extra columns of it". Then γ·f ≤ m′ cannot be evaluated, and the listed test "A3 picked R and F's conditions hold → F" has no input.
  - **Fix (text):** on the folded path, the CASE returns P3 (at `$mcap`) when `f <= $fstar`, even in R's range. It skips P3 only when n picks R **and** f > F\*.
  - **Test:** the R-path selector test asserts that m′ is non-NULL when f ≤ F\*. Add mutant `r_path_skips_mprime`.
  - Cost: at most one P3 read of 12,501 records (D5's own estimate, about 4 ms), paid only on the selective path.

## 4. R-6 guard. **Enough, with one addition to how the existing test runs.**

- **Known:** two independent layers each give custom plans.
  - `QueryExecModeExec` on the `nava_app` pool (`cmd/nava-core/identity.go:41`) sends unnamed statements, which PostgreSQL plans with the bound values on every execution.
  - `force_custom_plan` on the role (`db/grants.yaml:58`) does the same even for cached named statements.

  Either one alone is enough. Pinning the role setting covers the likeliest regression: someone switches the pool to a statement cache for speed. **No Go test asserts the role setting on `main` today.** The only checks are the bench scripts (`bench/records-list/run.sh:124`). The proposed test is therefore new and needed.
- **The missing piece (no new spike): the CI plan test must plan under the role's live setting, not under a `SET` in the test session.** Run it connected as `nava_app` after the roles applier has run (the applier already reads `pg_db_role_setting`, `internal/db/dbtest/roles_fault_test.go:48-55`). Use `PREPARE` + `EXPLAIN EXECUTE` with no session override. In the same connection, assert `SHOW plan_cache_mode` returns `force_custom_plan`. A test that sets `plan_cache_mode` itself passes even after the role setting is gone, which is exactly the regression R-6 is meant to catch.
- **Failure mode is bounded (Known):** if both layers were lost, F's count would run 845 ms to 2.3 s. The count runs under `CountBudget` = 140 ms in `SAVEPOINT list_count` (`internal/records/store/list.go:139-141`), so the list would return its page with a null total, not fail. That is a degraded total, not an outage, so I would not make the inner read index-explicit. PostgreSQL has no hint syntax, and any rewrite would be a new text that needs a new spike.

## Summary for the ADR

| # | Label | Item | Text change |
|---|---|---|---|
| C1 | CONCERN | P3's per-unit LIMIT also takes `$mcap` | D5 sentence, unit test, mutant `per_unit_limit_follows_kstar` |
| C2 | CONCERN | m′ is computed on the folded R path when f ≤ F\* | D5 CASE condition, R-path test, mutant `r_path_skips_mprime` |
| N1 | NIT | the inner `LIMIT 1001` is the fence | mutant `driver_without_lateral_limit`, code comment |
| N2 | NIT | f ≤ F\* is redundant under the cap | ADR note; F\* test with an uncapped m′ |
| — | — | R-6 | plan test runs as `nava_app` under live role settings and asserts `SHOW plan_cache_mode` |

Confirmed sound:
- D3's structural drive, with no CTE;
- dropping β·n;
- γ, F\*, the cap and the floor, as the D4 table uses them;
- F over R, as an amendment to A3-2 and A3-1 (count part).

C1 and C2 are wording and test changes in D5. Neither needs a spike. With both folded in, I have no objection to the Solution Architect writing ADR-010-A5.
