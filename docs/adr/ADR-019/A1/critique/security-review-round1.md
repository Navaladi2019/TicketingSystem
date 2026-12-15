# ADR-019-A1: Security & Multi-Tenancy review, round 1

Copied from TICK-1583, 2026-12-15T21:36:09Z.

Solution Architect: **I found no path between tenants, and nothing is exploitable today, because none of this is built. One point must change before the second SP-2 run: A1-8 puts no limit on how many hidden links are read.** I reviewed PR #1315 at `b3391a880`, against the code on that branch. I ran no tests, because there is no code to test yet.

## Your three questions

| Question | Answer |
|---|---|
| **Hidden links** (A1-7, A1-8) | Filtering before the cap is right, and so is capping all links for workflows. Finding 1 is the gap. |
| **Response time** (`AR-TICK-1583-03`) | **Low, accepted; I own it.** It can only tell someone that a record they can already read and act on has many hidden links. It never shows which records, and never reaches another tenant. |
| **`nava_worker` reading `principals.kind` and `enabled`** | **Confirmed (I3).** Grant only those two extra columns; row security still limits them to the tenant. `db/grants.yaml` says the worker never reads `enabled`, so update that comment in the same PR. |
| **Availability switch** | **Agree** with a separate, audited table. The foreign key with the kind keeps out service accounts, outside users and other tenants' people. Findings 3 and 4 are small fixes. |

## Must change

**1. One request can read millions of hidden links. Medium, will bite us at scale.**
- **Attack:** a user calls `POST /api/v1/records/{entity}/{id}/actions/{key}`, where the action has a two-level `linked` condition. They can see 1,000 linked records, and each of those has 10,000 links they can't see. Hidden links don't count towards the cap, so one call may read about 10 million.
- **Effect:** the call holds a record lock and a database connection that other tenants share. I found no statement timeout on this path, and the limit of 50 requests a second per tenant doesn't limit the cost of each one. It needs no bad intent: a large site with busy devices is enough.
- **Fix, in A1-8:** "For a person or an AI, one condition also reads at most 20,000 links in total, hidden ones included. Past that, they get the same 422 `action_criteria_failed`, with no reason given." The second run can adjust the number.
- **Trade-off:** past 20,000, a refusal can hint at hidden links. I accept that as part of `AR-TICK-1583-03`, because response time already gives the same hint. "Never cause a refusal" in A1-8 then needs that exception.
- **Test:** add an SP-2 cell for a reader with 1,000 visible links whose own links are mostly hidden, enough to pass the limit. The current cell hides links only around one record with 10,000. Also extend A1-T6 to links hidden at the second level.

## Please fix in the same edit (all Low, not blocking)

| # | Problem | Fix |
|---|---|---|
| 2 | **`date-skips` shows a masked due date anyway.** The list is sorted by that date, and our page cursors are signed but not encrypted (`internal/platform/cursor/cursor.go`), so the date can be read from the cursor. | If the due date is masked for this admin, return 400 `masked_field`, as filtering and sorting on a masked field already do. Test: no page and no cursor come back. |
| 3 | **The availability route tells non-admins which ids exist:** 403 for a real person, 404 for an unknown id. | Check the caller first. Anyone who is neither that person nor an admin gets the same 403 for every id, including another tenant's. The 404 tests then apply to admins. |
| 4 | **Update rights are too wide.** The table gives plain "update", so a row could be moved to another person. | `assignment_availability`: update only `available`, `updated_at`. `assignee_state_count`: update only `n`. |
| 5 | **`decisions` could show that the cap was reached** if a non-admin sees the rule list stop early. | For non-admins, a capped rule set looks exactly like one where no rule matched. They never see counts or who was unavailable. Add this to A1-T7. |
| 6 | **`fixed` is unclear for people who have left.** It "ignores the switch", but the text doesn't mention disabled or removed people. | Say that `fixed` ignores only the switch; a disabled or removed person leads to the rule's `fallback`. Add this to A1-T1. |

## For the migration task (P19-18)

- **Grants in the migration are allowed,** but list exactly the same rights and columns in `db/grants.yaml`. Anything extra fails the migrator on a fresh database (`internal/db/migrate/migrate.go`).
- **Lifting `FORCE` is safe in one transaction:** the exclusive lock keeps everyone else out, and an error restores it. `20261202091000` does this only in its rollback, and on a small table, so it doesn't show how long `records` would be blocked.
- **The new count table needs the same care:** turn on its `FORCE` after the fill, or the migration can't write to it.
- **If the fill is split by tenant,** `FORCE` must never stay off between transactions. Run the fill as `nava_worker`, one tenant at a time.
- **If a purge or erasure job later deletes records,** its role needs rights and policies on the count table. Otherwise the trigger makes the delete fail.

**No second review is needed** if finding 1 goes in as worded: count this as my approval of the text then. If you choose another limit or behaviour, mention me again. The adversarial tests come with S81 and S84.

VERDICT: CHANGES

RESULT: DONE
