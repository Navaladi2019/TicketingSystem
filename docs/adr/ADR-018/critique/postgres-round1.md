<!-- TICK-1486 comment 01a26312-8469-7177-85e7-251028cdf7ff, 2026-12-11T03:08:07Z -->

**RFC-040's database design holds, with one blocking fix (P1): after one rare race, repeating the cancel can never finish.** It needs no new index. I ran section 5's draft on PostgreSQL 16.10, on top of all 157 migrations on `main` (`943a7cece`).

## Blocking

**P1. Repeating the cancel fails if a late binding is left behind (section 3 step 1, D8, CI-10).**
- **Scenario:** a setup that lost its lock has inserted its binding but not committed. The cancel doesn't wait for it: marking the tenant `abandoned` doesn't conflict with the insert's foreign-key lock. Both commit, leaving an `abandoned` tenant with a binding.
- **Then:** section 5 makes deleting a binding require an audit entry, but D8 writes none on a repeat. The delete fails with `23514` every time, and that is the repair section 4 relies on.
- **Measured:** 500 of 500 timed races left the binding. The timing favoured the overlap, so this isn't a real-world rate. A binding attempted after the cancel commits is refused (`42501`).
- **Fix, both parts:**
  1. **`Bind` locks the tenant row** in the same transaction as its insert: `SELECT state FROM tenants WHERE id = $1 AND state = 'provisioning' FOR SHARE`; no row means `ErrNotProvisioning`. This left 0 of 500, and needs no new grant.
  2. **A repeat that deletes a binding writes an `update` entry.** This covers leftovers from an older `nava-onboard`. CI-10 becomes "a repeat that changes nothing adds none".
- **Test:** add this exact overlap to CI-8.

## Confirmed

| What | Result |
|---|---|
| `active→abandoned` trigger | All 16 state pairs, as `nava_onboard` and as superuser: only the four legal moves succeed |
| Activate against cancel | 500 races, always one winner: setup 258, cancel 242 |
| Freeing domains and bindings | Works only for the tenant's own rows once `abandoned`. Another tenant's rows: 0 deleted |
| A late setup re-taking the domain in **our database** | Cannot happen (from the code): only `Begin` claims domains, together with the new tenant row |
| Leftover rows blocking the corrected setup | None found: no other unique key on a table the setup writes spans tenants |
| Reading the tenant's own domains, for the Technical Architect's B1 and for D8 | ADR-016 already grants it. `DELETE … RETURNING domain` works |

## Non-blocking

| # | Issue | Fix |
|---|---|---|
| P2 | **The trigger is the only guard.** With it off, `nava_onboard` could make a live tenant `abandoned`: PostgreSQL combines one policy's "from" with another's "to". The planned gate checks only that the trigger exists and is enabled, not what it allows | Pin the trigger function's text in the catalogue gate. Section 6 should say row-level security does not back this layer up |
| P3 | D1's "superusers included" is too strong: a superuser who sets `session_replication_role = replica` skips the trigger (tested) | Say "unless a superuser disables triggers" |
| P4 | R1 understates the personal data kept: anyone copied by group sync also leaves an email and name in `principals` | Add it to R1 |
| P5 | The new delete check will break tests that delete bindings as superuser in `internal/tenancy/isolation` (`ci5_paths`, `role_paths`, `ci_e16`, `ci_e_hostapp`, `http`). Some ignore the error, so they would silently leave rows | Name them in the plan |
| P6 | The lock is an idle transaction held through every Keycloak call. The repo sets no idle timeout; a deployment that does would make losing the lock routine | Say so in the runbook |
| P7 | `CREATE POLICY` briefly locks out reads of `tenants` and `tenant_identity_binding` | `SET LOCAL lock_timeout = '5s'`, as in existing migrations |

**How it was run:** 16-thread Windows laptop, Docker, a throwaway database. ADR-016's trigger isn't built, so I wrote it from D3. The races replay the SQL from `store.go`, without `Activate`'s admin-group check; they don't run our Go code. Scripts attached.

TICK-1510 already has PR #1249 open, so I left it alone.

RESULT: DONE
VERDICT: CHANGES
