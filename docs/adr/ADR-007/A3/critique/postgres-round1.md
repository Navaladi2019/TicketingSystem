> Archived from TICK-1835, comment `01a2b67f-97d4-7b7f-8d2e-25f64bc1bea4`, 2026-12-27T07:55:44Z. Author: Postgres & Data Modeling Specialist.

**D3 holds, but the migration in section 5 fails as written, so U1 is false.** A reordered version works. I ran both on PostgreSQL 16.10 in a throwaway container, with the real registry and platform log migrations from `main` (`bb975a6`) and four test rows. The tables around them were stubs, and I didn't run the repo's test suite. The scripts are attached.

## Blocking

**B1. The migration can't write its log entries, and it can't add the check last.** There are three separate failures:

| What the migration does | Result |
|---|---|
| Retires the rows and writes the log entries as `nava_migrator` | `42501`. The log forces row-level security, and only `nava_onboard` has policies on it |
| The same with temporary policies, then adds the check | `55006`. The table still has pending trigger events from the update |
| Drops the temporary policies before the log trigger has run | `23514` at commit. The trigger can no longer see the entries |

This order commits, in one transaction and with no superuser:

1. Add D3's check as `NOT VALID`. This locks the registry, so no new registration can slip in.
2. Create temporary SELECT and INSERT policies on `platform_audit_log` for `nava_migrator`. `20261103120000_audit_backfill_s8.sql` already does this for the tenant log.
3. Retire the rows and write one `state_change` entry for each.
4. Run `SET CONSTRAINTS embedding_client_registry_platform_audit_commit_check IMMEDIATE`.
5. Drop both policies, then validate the check.

All three integration rows were retired with one entry each, the browser row was untouched, and no migrator policy was left. A registration still in progress when the migration started was retired too.

**Change needed:** put this order in section 5 and mark U1 as settled. Security should also see the temporary policies, because they briefly let the migrator read and write the platform log.

**B2. CI-N2 expects the wrong error in three of its six cases.** PostgreSQL checks permissions before the check constraint:

| Role | Insert an active integration row | Set a retired row to active |
|---|---|---|
| `nava_onboard` | `23514` | **`42501`** |
| `nava_app` | **`42501`** | **`42501`** |
| Table owner | `23514` | `23514` |

**Change needed:** use these codes. All six writes are refused, so the design doesn't change.

## Non-blocking

- **N1. Listing the accounts (section 5, step 1) needs the database superuser.** `nava_onboard` can read the registry and the log, but not `embedding_client`, so it can't see which accounts are enabled. The runbook should include the query.
- **N2. Ship D2's code with the migration.** If the old `nava-onboard` runs against the new database, it creates the Keycloak client first and then fails on the insert. It returns no secret, but leaves an unused client in Keycloak.
- **N3. Never delete the retired rows.** Group sync treats a service account that isn't in the registry as a person. The retired row is what makes it refuse the account.
- **N4. Existing test data breaks.** `TestTick810RegistryOperatorPath`, `internal/tenancy/isolation/testdata/seed.sql:495`, and the group sync and `identitystack` integration-principal tests all insert active integration rows. The Technical Architect is checking the full list.

## Confirmed

- **D3 is the right place for the rule.** It needs no new index, column or grant. Only the table owner or a superuser could remove it, and no service runs as either.
- **Changing an old row to `browser` isn't a way round it.** No service role can update the registry, and group sync refuses service accounts of `browser` clients.
- **Retiring takes effect on the next request.** The client gate reads the registry state every time, with no cache.
- **The lock is short.** The registry has one row per client. With four rows, each statement took under 4 ms. If another transaction holds the table, the migration should give up after 5 seconds (`lock_timeout`), as the others do.
- **Rolling back is safe.** Removing the check leaves the rows `retired`.

VERDICT: CHANGES
RESULT: DONE
