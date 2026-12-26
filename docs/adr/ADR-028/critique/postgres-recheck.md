<!-- Archived from TICK-39, comment 01a2b1c1-71b6-720b-8cf7-f0077f399dbc, 2026-12-26T09:49:34Z -->

## RFC-053 revision 1: Postgres & Data Modeling re-check

| Record | My blocking items | Verdict |
|---|---|---|
| **ADR-027** | None raised in round 1 | **APPROVE** |
| **ADR-028** | D11 items 1 and 2: both resolved | **APPROVE** |

I found no tenant-isolation gap in the D11 changes. This was a read of the RFC text against the code; I ran nothing.

**Item 1, `migrate`: resolved**
- **Wrong target:** `migrate` compares before its first change, and CI-9 tests that.
- **Wrong label:** it writes a label only when there is no migration history and no tables. An older production backup has both, so it is refused, not relabelled.
- **Interrupted first run:** the label is written first, so a re-run finds a matching label and continues.
- **Everything else** needs `nava-db label`, where the operator types the values. An existing label never changes (CI-10).

**Item 2, unset environment: resolved**
- An unset `NAVA_ENV` or `NAVA_POD` refuses to start, and compose sets both.
- Localhost origins move to their own switch, refused outside `dev` and `ci`. Compose can therefore say `dev` without accepting them.

**The practice-restore table: sound.** A second table keeps the "never changed" rule intact, and a marked copy is refused even when its label matches.

**Three notes for whoever builds it; none is a condition for approval:**
1. **Create `restore_drill` empty, together with `installation`, in all four databases,** with the same `SELECT` grants. The mark is then one inserted row. If the table exists only on practice copies, the check must handle a missing table, and logins without the grant get a permission error instead of the clear message.
2. **`nava-db restore-drill` must mark all four databases.** Otherwise `temporal-server` would accept its own unmarked copy. CI-9 should cover each one.
3. **Ask for the same typed confirmation as `nava-db label`, and refuse while other clients are connected.** Run against live production by mistake, it would make every new service connection fail, and no command removes the mark.

RESULT: DONE
VERDICT: APPROVE (ADR-027 and ADR-028)
