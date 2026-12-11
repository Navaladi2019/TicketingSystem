# ADR-013-A2 Technical Architect review, round 1 (TICK-1529, 2026-12-11T07:19:00Z)

**VERDICT: CHANGES.** One blocking item: the No group query doesn't use `records_list_group` as written. Adding a sort prefix fixes it, with no new index. Both "Why not A now" claims hold.

## Findings

| # | Mechanism | Finding | Evidence |
|---|---|---|---|
| 1 | Page of the No group view | **blocking** | Spike below (Known) |
| 2 | Count of the No group view | **confirmed sound** | Index-only scan on `records_list_group`, or `records_list_group_state` with the state filter; at most 24 buffers (Known) |
| 3 | A service-desk member's group rule combined with "no group" | **confirmed sound** | The two conditions contradict: 0 rows, 0 buffers (Known) |
| 4 | "There's no group to route to" | **confirmed sound** | `onboard.go` records only `admins` and `auditors`. `PublishDefaultIncident` skips the service-desk rule when that group is missing, and `PublishIfNone` never republishes (Known, from code) |
| 5 | "A workflow can't check for no group" | **confirmed sound** | `Record.Payload` omits the key, and `Condition.Holds` treats a missing key like another id. The one way round is `in` over every group id, and those aren't known at onboarding (Known, from code) |
| 6 | A2-5 retry time | **non-blocking** | The fix is right: `ErrValidation` becomes a non-retryable rejection. But 10 attempts back off for 1+2+4+8+16+32+60+60+60 = 243 s, so write "about four minutes" |

## Blocking: the page isn't read from the group index

**Cause.** PostgreSQL drops a column from the required sort order when it's fixed by `=`, but not by `IS NULL`. The list sorts by `updated_at, id`, while the index gives `assignment_group_id, updated_at, id`. So the planner walks `records_list_updated` and discards every ticket that has a group.

**Failing case.** Once admins keep up with sorting, the tickets still without a group are old. The default view (newest first) then reads most of the type on each queue refresh.

Buffers for a 51-row page, with 200,000 tickets:

| Data | As written | As written + open states | With the fix | With the fix + open states |
|---|---|---|---|---|
| 2% no group, spread evenly | 225 | 736 | 54 | 173 |
| 2% no group, the oldest tickets | **16,049** | **16,058** | 7 | 16 |

In the second row it discards 196,000 rows to return 51. Test 6 would go red.

**Fix, to add to A2-2:**

> When the list has an `[empty]` filter on column `c`, no data-field filter, and sorts by another column, each page arm's `ORDER BY` starts with `r.c`, in the sort's direction (`DESC NULLS FIRST` or `ASC NULLS LAST`). `c` is NULL in every row, so the row order and the cursor don't change.

- **Checked:** `updated_at` in both directions and a deep page are index-ordered with no Sort.
- **Not run:** sorting by `state` should work through `records_list_group_state`. Sorting by `created_at` has no matching index, so the ADR shouldn't claim one.
- **Data-field filters are left out** because the prefix could break the slot indexes' own order (Inferred).

**Also correct:**
- **Options table, C:** "already serves it" is true only with this prefix.
- **Test 6:** add a fixture where the tickets with no group are the oldest, and run it with and without the state filter. Assert the index name as well as no Sort: as written, the query also shows no Sort, on the wrong index.

I'd approve once A2-2 and test 6 say this.

<details><summary>Spike: setup, method and limits</summary>

- **Hypothesis:** `IS NULL` on `records_list_group` gives index order under row-level security. **Pass:** an index scan on `records_list_group*` with no Sort. **Result: fail as written, pass with the prefix.**
- **Setup:** throwaway `postgres:16.10` container limited to 1 CPU; one tenant, one type, 200,000 rows; the six `records_list_*` indexes plus `records_list_group_state`, the `records_acl_group_mcv` statistics and the RLS policy from `db/migrations`.
- **Limits:** plans and buffers only, no timings. Literals instead of bind parameters, and a cut-down table without the page's two joins. All-rows reader, plus finding 3. I also ran 95% no group: as written is fine there (2 rows discarded).

```sql
-- As written. The fix puts r.assignment_group_id DESC NULLS FIRST first in ORDER BY.
EXPLAIN (ANALYZE, BUFFERS) SELECT r.* FROM records r
WHERE r.tenant_id = :t AND r.entity_definition_id = :d AND r.assignment_group_id IS NULL
  AND r.state = ANY('{new,in_progress,on_hold}')  -- optional
ORDER BY r.updated_at DESC NULLS FIRST, r.id DESC LIMIT 51;
```

```text
As written, oldest tickets:
Index Scan using records_list_updated on records r (actual rows=51)
  Filter: (assignment_group_id IS NULL)
  Rows Removed by Filter: 196000
  Buffers: shared hit=16049
With the fix:
Index Scan using records_list_group on records r (actual rows=51)
  Index Cond: (tenant_id = …) AND (entity_definition_id = …) AND (assignment_group_id IS NULL)
  Buffers: shared hit=4 read=3
```

To rerun: seed with `updated_at = now() - g * interval '1 min'` for g = 1 to 200,000, no group where g > 196,000 (or g % 53 = 0 for the spread case), otherwise one of 40 groups; 30% of rows in open states. `VACUUM ANALYZE`, then run as a non-owner role with `app.tenant_id` set.

</details>

RESULT: DONE
VERDICT: CHANGES
