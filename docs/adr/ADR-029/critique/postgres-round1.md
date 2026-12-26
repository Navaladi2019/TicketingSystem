# Postgres & Data Modeling Specialist, round 1 (rev 0)

> Copied from TICK-40, comment `01a2b18c-39b5-7690-a9d9-b4ee34e5deb0`, 2026-12-26. The RFC was numbered RFC-053 then; it is RFC-054 now, and ADR-027 became ADR-029.

**RFC-053 critique, round 1, data layer: the two tables, the consent policies and the separate release transaction are sound. Three rules need fixing before the ADR. All are small and none changes the design.**

Checked on PostgreSQL 16.10 in a throwaway container with simplified tables, functional only. Scripts and output are attached.

## Blocking

| # | What goes wrong | Fix |
|---|---|---|
| **B1 · an approval can be extended (D1, D10)** | D1 guards state changes only. As `nava_app`, I moved `decided_at` and `expires_at` on an approved 4-hour grant without changing its state. It was accepted, with **724 hours** left. The CHECK compares the two dates only with each other, so one bug in `nava-core` breaks "no renewal". | The trigger fires on **every** UPDATE and allows only the five changes listed below. It sets `decided_at` itself from `clock_timestamp()`, and refuses approval after 72 hours. |
| **B2 · an operator can't end access while the tenant is suspended (D3, D10, D12)** | D10 puts `state = 'active'` in every `nava_onboard` policy. With the tenant suspended, End changed **0 rows with no error**. After reactivation the grant was still `approved`, so access resumes if its window is still open. D10 also misquotes ADR-022 D17, which requires `provisioning`, `active` or `suspended`. | Require `active` only to **insert** a grant or session. SELECT and UPDATE use D17's list. |
| **B3 · release can pass an expired grant (D7)** | If release checks the clock in the same statement that takes the lock, PostgreSQL doesn't check again after a wait that changed nothing. The grant expired during the wait and release still got **1 row**. | Lock first, then check state and expiry in the **next statement**. That returned 0 rows. Add this order to CI-S5. |

**The state trigger, §9 item 1.** I tested all 50 combinations of role, old state and new state. Only these five pass:
- `nava_app`: `pending → approved`, `pending → rejected`, `approved → ended`
- `nava_onboard`: `pending → withdrawn`, `approved → ended`

## Non-blocking, for the ADR

1. **Use `FOR NO KEY UPDATE`, not `FOR SHARE` (D7).** New shared locks jump ahead of a waiting **End access**. With six overlapping releases held 4 s each, End waited **13.1 s** and all six went out. With the stronger lock it waited **3.0 s** and only the first went out. The cost is that releases under one grant run one at a time.
2. **Release should check everything the entry check does (D4, D12).** D7 rechecks only grant and session. If the approver is removed or the tenant suspended during a request, that answer still goes out.
3. **The log can show a read after the end (D8).** `occurred_at` is when the transaction started. In my test, a read that committed *before* the end was stamped 2 s *after* it. Store `ended_at` and the release time from `clock_timestamp()`, taken after the lock, and show those.
4. **Columns D1 and D6 leave out:**
   - Grant: `version` (the 412 needs it), `ended_at`, and who ended it, as either a principal or an operator.
   - Grant: a CHECK that ties the decision columns to the state.
   - Session: a CHECK for the 60-minute limit; the RFC's spike doesn't have one.
   - Session: code and key hashes that can each be set or used once. `nava_onboard` gets no INSERT on the key hash.
5. **"At most 5 pending" needs a lock (D11).** Two requests at once can both count 4. Use a per-tenant advisory lock, as `internal/entitytypes/fieldindex.go:157` does, and don't count requests older than 72 hours.
6. **The `read` entry needs two more rules (D8).** Name its `domain`: a `config` entry without `content_sha256` is refused by `audit_log_config_content_check`. Also cap ids per answer, because `audit.Append` cuts a diff at 64 KB, which would drop ids.

## Indexes

Two primary keys, plus one unique index each on `(tenant_id, code_hash)` and `(tenant_id, key_hash)`. **No index for the grant list:** a tenant should have few grants, and the primary key already starts with `tenant_id`. Revisit if one tenant passes about 1,000 grants. That threshold is my estimate, not a measurement.

## Confirmed

- **A session created just as a grant ends is harmless.** The policy takes no lock on the grant, but every request rechecks it.
- **Release doesn't wait for the audit chain.** `audit.Append` is a plain insert, and sealing happens later.
- **`group_members.added_at` works for D3.** A re-sync keeps it, and removing then re-adding a member gives a newer time (`internal/groupsync/added_at_integration_test.go`).
- **The migration can run online.** Both tables are new. The wider `audit_log` checks go in as `NOT VALID` and are validated in a second migration, as before.

**Not checked:** the real schema and migrations, PgBouncer, and the cost of release under load.

**What would change my mind:** for B1 and B2, an existing rule I missed that refuses these cases; for B3, a release that already checks the clock in a separate statement after the lock.

RESULT: DONE
VERDICT: CHANGES
