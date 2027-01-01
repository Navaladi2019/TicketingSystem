# Postgres & Data Modeling Specialist, round 1

> Copied from TICK-1790, comment `01a2ccd5-ec74-7816-893d-78aa385fac4a`, 2026-12-31. Attached files are in [`../spikes/`](../spikes/README.md).

**The table and the approval rule hold up when things happen at the same moment, but three points must change before the ADR.** I ran the RFC's functions on our real schema, with every migration on `main`, on PostgreSQL 16.10, the version we ship. The RFC's own 17 cases give the same results there as on 17.11.

## Must change

| # | Problem | What happened | Fix (tested, except where noted) |
|---|---|---|---|
| **B1 · blocking** | **The rights in section 3 don't fit the real tables, and the trigger then fails open.** `nava_app` can't read `tenants.state_version`. `nava_groupsync` has no row policy on `tenants`, and the RFC doesn't mention that it needs one. | **Stop this**, pressed by staff: refused, `42501`, and the restore stays open (N1). With the column right but no policy, a **suspended** tenant's restore was completed (P1). If `nava_directory` lacks its policy on `principals`, a working administrator isn't listed and the notice is 7 days, not 14 (P3). | The trigger reads `tenants` only for `nava_directory` and `nava_groupsync`, and compares with `IS DISTINCT FROM`. `enabled_admins` raises an error if the administrators group or a member's account isn't visible (F1 to F3). The RFC lists each policy by role and table; the catalogue check pins them. |
| **B2 · blocking** | **The 7-day wait counts from `placed_at`, before the person is administrator.** | Row placed on day 8, but the change in Keycloak only succeeded on day 15. The new administrator approved support access at once (W1). | Count from `written_at`; while it is empty, the wait applies. A row that is placed but not written also blocks a second restore (F4). |
| **B3 · blocking** | **D13 is avoided by doing things in a different order.** One operator can switch the two-person rule off *before* filing. The existing command allows it when the group has exactly one person, and it counts disabled ones too. | Switched off, then filed and confirmed: the rule stayed off during the notice (X2). | Treat the rule as on while a restore is open or waiting, whatever the setting says. That is one condition in `twoPersonSQL` (`internal/authz/twoperson.go`), and it replaces the RFC's trigger on `tenants` (the query is tested in F7, the Go change isn't). |

**B2 needs a way out:** if the person can never be added, for example because their account was deleted, the row would block new restores for ever. `nava_groupsync` should close it, but only after Keycloak confirms that the person isn't in the group. I haven't tested this part.

## Same-moment cases you asked about

| Case | Result |
|---|---|
| Stop and complete together, either order | `confirmed`: the second waits, then changes 0 rows. The first to commit wins (C1, C2) |
| Two completions, two confirmations, two filings | `confirmed`: one succeeds. The second filing gets `23505`, which maps to 409 (C3 to C5) |
| Approval while a restore is being completed or stopped | `confirmed`: a new administrator is refused (A1, A2). Once a stop is committed, the wait ends |
| Approval while the notice is being confirmed | `confirmed`: only someone who was already administrator gets through (A3) |
| Second restore during the first one's wait | `confirmed` with the B2 fix: the first one's administrator is still refused (F6) |
| Suspension and completion together | `non-blocking`: both can commit (X1). The full notice has already run by then, so it equals suspending a second later (R-5). No lock needed |

## Should be in the ADR (non-blocking)

1. **Compare with `listed_admins`, not `added_at`.** `added_at` is the start of the sync transaction. Someone added by a sync that overlapped the confirmation counted as an older administrator and could approve (S1). The rule becomes "`decided_by` is in `listed_admins`" (F5), on top of ADR-029's check that they are still administrator. An administrator who was disabled at the confirmation then also has to wait.
2. **Expired rows block new ones.** A request not confirmed in 72 hours, or a lapsed notice, still gives `23505` (L1, L2). Filing should first close it in the same transaction (F8).
3. **A repeated stop is refused by the trigger** (C6). The service must read the row first to answer 200, or 409 if it is already completed.
4. **`stopped_by` accepts any id** (Q1). Add a foreign key to `principals`. The trigger should check for an enabled person, and for `admin_present`, someone in `listed_admins`.
5. **Audit rights:**
   - `nava_directory` and `nava_groupsync` need to insert into `audit_log` and read its commit-check columns, for the subject `admin_restore` only. The policies we generate today would let them write entries on **any** subject.
   - The check on `platform_audit_log` must fire only for `nava_directory`. On the whole table it blocks the staff's **Stop this** (K1).

## Index and cost

**No index beyond the primary key and the one-open-restore key.** The lookup for `GET /me` and approvals used the primary key: 0.11 ms, 10 buffers, 10,174 rows, one run on a laptop, container limited to 2 CPUs. The table is 3.4 MB, its indexes 0.6 MB. The table is new, so the migration rewrites nothing.

## Not tested

- `support_grant` is the RFC's simplified table, because S100 isn't built. `nava_directory` is a role I created for the test.
- PgBouncer and the Go code.
- **For Security:** the wait covers support approvals only. Two new administrators could still approve each other's wider access rules during it.

Scripts and output are attached; case numbers refer to them.

VERDICT: CHANGES (B1, B2, B3)
RESULT: DONE
