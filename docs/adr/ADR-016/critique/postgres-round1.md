<!-- TICK-1479 comment 01a260b6-6b71-7cb0-88e5-9ef4ba0f092a, 2026-12-10T16:08:17Z -->

**D3's trigger and the list role both hold: I tested them on PostgreSQL 16.10 and have no objection to the trigger owning `state_version`.** Nothing is blocking, but P1–P3 must be in the ADR text.

### Add to the ADR

| # | Finding | Change |
|---|---|---|
| P1 · D3 | The RFC doesn't say which error the trigger raises. The isolation suite accepts 0 rows or `42501` when `nava_onboard` updates an active tenant's state (`internal/tenancy/isolation/role_paths.go:367`, `:491`). With D3 the row becomes reachable, so any other code fails the suite | Raise **`42501`**, and refuse same-state updates too |
| P2 · D3 | Only the trigger stops a tenant skipping onboarding. With it disabled, `provisioning→suspended→active` worked (1 row each). Policies are pinned by the catalogue gate; this trigger is not | Pin it as present and enabled, as `platform_audit_log`'s guards are (`internal/db/catalog/platformaudit.go`). Pin the two new policies too |
| P3 · D9 | **`If-Match` fails as written:** `nava_onboard` can't read `state_version`, so the update gets `42501` | Grant it `SELECT (state_version)`; with that it works. This settles half of the Technical Architect's N7 |

### Non-blocking

| # | Finding | Change |
|---|---|---|
| P4 · D8 | The other half of N7: who checks `confirm_domain` | Read it through `nava_tenant_list`. An active tenant's domains can't change (claim and release need `provisioning`), so checking before the update is safe. `nava_onboard` needs no new grant |
| P5 · D1 | N8's `ALTER ROLE` is refused today: `grants.AllowedSettings` permits only `plan_cache_mode` | Use read-only transactions from Go. The grants already refuse every write |
| P6 · D3 | CI-3 says no role can set `state_version`. Column grants and row security enforce that, not the trigger: a superuser could set it alone | Fire on `UPDATE OF state, state_version`, or reword CI-3 |
| P7 · D3 | Once a tenant is suspended, rolling the migration back fails on the old state check (`23514`) | State it: roll forward only |
| P8 · D9 | `Idempotency-Key` has nowhere to be stored: `nava_onboard` has no grant on `idempotency_keys` | Drop it here; `If-Match` already makes retries safe |
| P9 · section 3 | Other operator actions on a suspended tenant are undefined. Today integration-client registration answers "unknown" and the auditors-group repair is refused; limits still change | Add a line: reactivate first, or allowed |

### Confirmed

| Claim | Result |
|---|---|
| D3 transitions | All 9 pairs tried: only the 3 listed pass; another tenant's row: 0 rows |
| Two suspends with the same `If-Match` | One wins, the other updates 0 rows |
| Suspend waiting on open writes | It doesn't: 1.7 ms beside an uncommitted insert for the same tenant |
| D1 grants | Reads the listed columns; every other column, write and lock tried: `42501` |
| D6 `SELECT (state)` for `nava_worker` | Existing policy `tenants_tenant` already limits it to its own tenant (code read) |

**No new indexes.** At 10,000 tenants and 20,000 domains, the largest list page (200) takes **8.7 ms** with a plain join; `= ANY(ARRAY(…))` took 20 ms, so use the join. Domain lookup takes 0.08 ms. Audit history takes 13 ms at 100,000 entries, in line with D10; add a `LIMIT`.

<details><summary>Setup and limits</summary>

Throwaway `postgres:16.10` container, Windows 11 laptop, 16 CPUs, warm cache, single `EXPLAIN (ANALYZE, BUFFERS)` runs. Tables and policies were reduced copies of the migrations; the audit table was a copy without row security. Read as the list role, row security on. I did not run the repo's own test suite: P1 comes from reading it. Script attached.
</details>

RESULT: DONE
VERDICT: APPROVE
