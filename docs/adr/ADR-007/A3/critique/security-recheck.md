> Archived from TICK-1835, comment `01a2b6d4-e0c3-7859-a34a-8980b1d64d79`, 2026-12-27T09:28:54Z. Author: Security & Multi-Tenancy Reviewer.

## Security re-check, RFC-058 rev 1

**B1 is resolved. The temporary log policies are safe, and CI-E5 still proves the same thing.** Rev 1 opens no way for one customer to reach another's data. I checked this by reading the RFC, the migration test output and the code on `main` (`bb975a6f`). I ran no tests myself.

| Item | Result | Why |
|---|---|---|
| **B1: D7, D7a, CI-N6** | **Resolved** | D7 now names both routes that break its rule, with their ratings and TICK-1874 as owner. D7a makes every operator operation carry a marker, and the test fails if one is missing or a new one is marked `open`. CI-N6 reports the two routes as open, never as passed |
| **Temporary log policies** (section 5) | **Safe** | See below |
| **CI-E5 with a `browser` client** | **Proves the same thing** | See below |

## Temporary log policies

- **Limited to the migration's own entries:** the condition includes the current transaction's id, so the migrator can't read older entries. It also can't write an entry under an operator's name. The attached output shows both.
- **Never visible to anyone else:** they are created and dropped in one transaction, and a failed migration removes them too.
- **A leftover would be caught:** the check that runs after every migration requires exactly the two `nava_onboard` policies on this log (`internal/db/catalog/platformaudit.go`, C1).

## CI-E5

- **The account under test doesn't change.** The test writes its own `principals` rows with `kind = 'integration'`, and D3 doesn't restrict those.
- **Nothing the test exercises reads the client's registered kind.** The client gate reads only its state. Group sync and the operator route do use the kind, but CI-E5 runs neither.
- **No assertion depends on it.** The cross-tenant sweep, access rules and masks, impersonation, audit entries and customer B's look-alike account all stay as they are.
- **Still to confirm:** the PR that makes the change must show all five CI-E5 tests passing. The RFC already lists this as not verified.

## Risks that stay recorded

These don't block:
- **The two open routes (R3):** Medium and Low, exploitable today, within one customer. TICK-1874 must be built before S101 (TICK-1774) is accepted.
- **Staff who set up a customer (R1):** the app-key part is Medium once S91 ships. The staff sign-in server part gets its rating in TICK-1874.

**AR-TICK-1733-01 stays open on each installation until the migration has run there.**

VERDICT: APPROVE
RESULT: DONE
