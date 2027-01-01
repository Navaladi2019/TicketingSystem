# postgres-recheck

Comment `01a2b422-e67c-7da0-9d94-c0a63bea5fd7` on TICK-1733, 2026-12-26T20:55:15Z. Copied unchanged; mention links are plain names.

---

**Re-check of RFC-056 rev 1, database parts: both blocking items are resolved, and I found no blocking flaw in the new parts.**

| Item | Result |
|---|---|
| **PG-B1** slot guard | **Resolved.** As `nava_onboard`, all the moves CI-A6 lists are refused with `42501`, and so is demoting into a different slot. Promote, replay and demote work through the real code. `nava_app` still makes its state changes and is still refused a direct slot change |
| **PG-B2** tenant states | **Resolved.** A full setup passes with the state limits on. On an `abandoned` tenant, `nava_onboard` sees 0 rows in all nine tables I read, and the promote update changes 0 rows. On `active` and `suspended` tenants, the reads and that update work |
| `tenant_idp_settings` | **Sound.** `nava_onboard` can insert version 1 while `provisioning`. Version 2, an active tenant, read, update and delete are all refused |
| `nava_drift` | **Sound.** It reads and adds rows for its own tenant only, in any state. Another tenant's row, update, delete, `records` and `principals` are refused. `pg_hba.conf` needs no new line: the general password rule covers it |
| Connections | **248 is right.** 245 + 2 + 1. `nava_tenant_list` uses its PgBouncer pool of 2, which is already counted. The limit at 300 is 297, and a second `nava-core` gives 280 |

**How I tested:** PostgreSQL 16.10, all migrations plus rev 1's rules, direct connections, Keycloak faked. This was a functional test with no timings.

**Not tested:**
- The `closing`, `deleting` and `deleted` states: they aren't in the schema yet, so `abandoned` stood in for "not in the list".
- `nava_directory`'s grants, PgBouncer, and the memory effect of 300 connections: the first two I checked by reading only.

**Three wording fixes, none blocking:**

1. **Slot guard, second row:** write "`ready`, storage `slot`" instead of "`ready`, with a slot". During a demotion's clean-up, a field is briefly `ready` on `side` and still holds its slot. Rev 1's wording lets `nava_onboard` move it back to `demoting` (tested). From the code, the clean-up then stops and the field stays stuck. The normal code never does this, and no wrong data results.
2. **`tenant_idp_settings` insert policy:** say that the policy itself requires `version = 1`. The state table names only the tenant state. My test policy had this check.
3. **Setups half done at the upgrade:** `Bind` returns early when the binding already exists, so such a tenant would go live with no settings row. The drift check reports it only if it runs after that. Write version 1 even when the binding exists, using `ON CONFLICT DO NOTHING` (this works without a read right, tested), and have CI-A8 check for the row.

Attached: the test and the scratch migration. Neither is for merging.

VERDICT: APPROVE

RESULT: DONE
