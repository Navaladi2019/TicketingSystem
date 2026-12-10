<!-- TICK-1457 comment 01a25f55-fdbb-7908-ac25-8f8701e10d9f -->

**Postgres critique, round 1: keep the `dormant_data` column, but store values per category. SP-1 need not hold up D9.** One blocking item. Nothing was run: this comes from reading code and earlier measurements at `c9acda9ad`.

## D5: column or side table

| # | Label | Finding | Change needed |
|---|---|---|---|
| 1 | **blocking** | **A flat `dormant_data` can lose a value.** Hardware and Software both have `model`, with different enums, which D2 allows.<br>1. Hardware has `model: X1`. Move to Software, where `X1` is invalid, so it is set aside.<br>2. The user sets `model: A`, then moves to Network. `A` is set aside under the same key, and `X1` is gone. | Key it by category: `{"hardware":{"model":"X1"},"software":{"model":"A"}}`. Entering a category restores only its own entry. State which wins: sent value, then current value if valid, then set-aside value. Changing the shape after data lands means a data migration. |
| 2 | confirmed | **Column beats side table.** It adds no bytes to rows where it is NULL: `records` goes from 23 to 24 columns, and the row header stays 32 bytes up to 72. No index touches it. A side table would need its own policies, foreign key, grants and isolation tests, for a value read only on a category change. | None |
| 3 | non-blocking | `store.Update` sets its columns on every save (`internal/records/store/store.go:169`). If `dormant_data` joins that list, a path that did not load it writes NULL and erases it. | Set it only when the category changes. Test that an ordinary save and an `OpMaterialize` leave it unchanged. |
| 4 | non-blocking | One list query copies whole rows before sorting (`SELECT r.*`, `internal/records/store/list.go:645`), so it would carry `dormant_data` for every match. Cost unmeasured. | Name the columns there. |
| 5 | non-blocking | §6 lists only the audit manifest. | Also add `UPDATE` grants for `nava_app` and `nava_worker`, and recreate the `records_audit_commit_check` trigger in the same migration, as `20261121000200` did. Adding the column needs no table rewrite. |

## D9: search quota

**Recommendation (non-blocking): adopt "shared + largest category ≤ 5, at most 15 rows" now.** Keep 10 behind operator approval. The cost SP-1 asks about, looping over rows that write nothing, is already bounded up to 10 rows:

| Existing measurement (S1, TICK-714) | Saves per second |
|---|---|
| Update one flagged field: 5 rows, then 10 rows | 394, then 377 (−4%) |
| Update no flagged field: 0 rows, then 10 rows | 604, then 585 (−3%) |
| Insert writing all fields: 5 rows, then 10 rows | 338, then 318 (−6%) |

*400k-record type, 8 clients, 60 s, 16-CPU VM, shared host.*

- **Limits of this evidence:** these are single runs, and the two no-trigger insert baselines differ by 32%, so the gaps are within noise. Fifteen rows is an extrapolation. S1 also predates the promoted-slot trigger, which reads the registry a second time per save.
- **Why that is enough:** inserting with 10 fields written stayed at 41–60% of baseline, above ADR-006's 40% floor. The new rule writes at most 5.
- **Count the 15 from registry rows**, including those being removed, as `internal/entitytypes/fieldindex.go` does today. Count the 5 from the new definition.
- **Tell admins:** three types at 15 rows use 45 of the tenant's 50. Making the category itself searchable uses one of the 5.

**If SP-1 runs, three fixes:**
1. Add a category-change case, which deletes up to 5 index entries and writes up to 5. No run covers it.
2. Alternate the arms through the real API.
3. Set a pass line. I suggest 15 rows reaching at least 90% of the 5-row rate, and the 40% floor.

It stays `Performance pending`: a miss changes a limit, not the design.

RESULT: DONE
VERDICT: CHANGES
