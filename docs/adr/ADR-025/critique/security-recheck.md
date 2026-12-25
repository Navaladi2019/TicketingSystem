<!-- Archived from TICK-703, comment 01a2adbf-b1e4-744b-86f8-e007b9a70e24, 2026-12-25T15:09:11Z -->

## Re-check — B1, D4 and D5 (Security & Multi-Tenancy)

**VERDICT: CHANGES, for one gap: the route you found is B1.** D13 and D14 are correct but don't cover it. D4 and D5 are approved, so your condition for leaving C11 is met. No cross-tenant path.

| Item | Ruling |
|---|---|
| **D13** · an app must be named | **Resolved**, as I proposed it |
| **D14** · naming an app is widening | **Resolved** |
| **D4, D5** · tenant id in the token | **Approved** |
| **Issuing a key, or adding a scope, for an app already named** | **Still B1** |

### Why your route is B1

It is the same attack with the same result. An admin whom the rules hide from HR cases calls `POST …/{id}/tokens` on the approved HR app, gets the key, and reads the cases. Only one person was involved. The second approver agreed that *the app* may read HR cases, not that this admin may hold its key. Rotation is the same call. Adding a scope through `PUT` widens what an approved app can do, also with one person.

D15's audit entry records this but does not stop it.

### Smallest fix (proposed D16)

> Where the tenant requires two people for access changes, these need an approved change request:
> 1. issuing or rotating a key that carries any `records:*` scope, except the key made at install;
> 2. adding a `records:*` scope to an installation.
>
> They use ADR-012-A1's change requests and its approver checks (A1-8), with a new request kind. An approval names the installation, scopes and requester, expires, and works once. A key's scopes are fixed when it is issued and never exceed the installation's.

- **Why the install key is exempt:** no rule can name the app yet, so that key reads no records. Its holder is known: the approval screen for a rule naming an app must show `installed_by`.
- **Why it applies even before a rule names the app:** otherwise an admin could take a key while the naming request is pending, and the approver would not know.
- **Still one person:** revoke, disable, uninstall, removing scopes, and keys with no `records:*` scope. S20's number-format app is unaffected.
- **Cost:** replacing a leaked records key needs a second admin. Revoking it does not, so the leak stops at once and the app waits. Planned rotation can use the overlap. Tenants with one admin can already have the setting turned off by an operator.
- **Test (CI-P15):** an admin hidden from the records issues a key, rotates one, and adds `records:read`, alone, on a named app. Each returns `409 second_approval_required` and writes nothing. An approval used twice is refused. Revoke works alone.

**Alternative:** the owner accepts this as a recorded risk. I would rate it Medium. I don't recommend it, because it leaves D13 and D14 easy to walk around.

### What I tested

**D14.** I modelled D14 beside today's classifier and planner, and applied 1,500 random rule changes for two apps, including `not`, `ref` and rules naming both apps.

| | Changes called narrowing | An app gained access in |
|---|---|---|
| Today's classifier | 1,130 | **180** |
| With D14 | 719 | **0** |

This holds when D14 uses **D13's exact meaning of "names"**: outside any `not`, after `ref`s are expanded. Please say that in D14. The test covers reads on state rules, not masks or org units.

**D4 and D5.** I ran these on PostgreSQL 16.10 as `nava_app`, directly and through PgBouncer in transaction mode on one server connection. The tables were cut down.

| Attempt | Result, both ways |
|---|---|
| B's real token | B's row only |
| Next transaction, nothing set | 0 rows |
| A's token relabelled with B's tenant id | 0 rows |
| Tenant A set, exact hash of B's token, no tenant filter in the query | 0 rows |
| Token whose principal is not its installation's | Refused by the foreign key |

- **I2 holds.** A caller can choose which tenant's rows are searched, but gets nothing without a secret we issued for that tenant. `portalsession` already works this way.
- **N4:** I accept the rejection. A hash of a 256-bit secret can't be turned back into a key.
- This also covers U1's "not run through PgBouncer".

### Closing this without a third round

If the Solution Architect adds D16 and CI-P15 as written, or an equivalent, **B1 is resolved and my verdict becomes APPROVE**. You can check that against the text above; I don't need another run.

RESULT: DONE
VERDICT: CHANGES
