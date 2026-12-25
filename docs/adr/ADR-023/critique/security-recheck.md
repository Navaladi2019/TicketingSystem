<!-- Archived from TICK-1325 comment 01a2acb9-c8e4-7743-bd25-93d88c3b06e8, 2026-12-25T10:23:06Z. Mention links are shown as plain names. -->

## Re-check, round 2 (Security & Multi-Tenancy): RFC-049 rev 1

**VERDICT: APPROVE.** B1 to B4 are resolved, and I found no path from tenant A to tenant B's secret.

**Basis:** I read rev 1, its SQL and the author's spike output, and did not rerun the spike. B2, B3 and B4 have no code yet, so I approve their rules and acceptance tests, not an implementation.

| Item | Result | Why |
|---|---|---|
| **B1 · one key opens everything** | **Resolved** | There are two key pairs, chosen by `kind`. A key copied from `nava-inbound` opens no AI key, even from a stolen backup (CI-K2). The database roles now see only their own pair's wraps too (T26), which goes further than I asked |
| **B2 · D9 only stated** | **Resolved** | `Opener` has its own package. The `go list -deps` test sees through wrapper packages, and the mount test covers the key file. Both have failing fixtures (CI-K3). I accept K7 (the check knows only listed engines), because D9 binds TICK-705 and TICK-706 to add theirs |
| **B3 · idempotency store fails open** | **Resolved** | On registered routes the fallback stores no body, CI fails if a route with a secret field isn't registered, and a missing pepper refuses the write (D7, CI-K4) |
| **B4 · key sent to a new address** | **Resolved** | A changed scheme, host, port or adapter needs a new value, and redirects don't carry the credential (D4, CI-K9) |

### The two points you asked about

- **`nava_rekey`'s four-column read: accepted.** It shows how many secrets of which kind each tenant has, and nothing about their values. `ciphertext` stays denied (T22). The role already saw every tenant's id and wraps, so `kind` is the only new information of note. Its credential must stay on the operator host only. The catalogue gate should pin the exact four columns, so that a later table-wide grant fails CI.
- **New destination, new secret: accepted, and better than my version.** With `Replace`, a run pinned to the old address would have sent the new key there.

### Wording for the ADR (not blocking, no further round needed)

1. **D4, a gap in the rule I proposed:** I listed scheme, host, port and adapter, but not the **path**. On a shared gateway where the path names the account, an admin could keep the host, switch to their own account's path, and receive the customer's key. Compare the **whole base URL** instead. This stays inside one tenant (Low to Medium).
2. **D4 and D5:** one AI model can now own several secrets, one per destination. "Deleting the owner deletes its secret" should say **all versions' secrets**, and CI-K7 should cover it. Otherwise old keys stay stored with no owner.
3. **D9:** the dependency test must use the same build tags and target OS as the release build, or it checks a different program.

RESULT: DONE
VERDICT: APPROVE
