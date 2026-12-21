---
title: "Upgrade: move operators to their own accounts"
section: operations
status: in-progress
sources: [docs/operator/operators-realm.md, docs/adr/ADR-016-operator-tenant-management.md, docs/delivery/plan-adr-016.md, internal/platform/config/onboard.go, tools/realm-upgrade/realm-upgrade.mjs, deploy/keycloak/realm-nava-operators.production.json]
adrs: [ADR-016]
stories: [S67, S63]
tests: [TestOperatorSignInNeedsTheCode, TestOperatorWithoutRoleOrCodeAndLockout]
---

For an installation that already has tenants. This is the second half of the upgrade to suspending tenants, for the [S67](../stories/s67.md) release. The first half is [Upgrade: finish stuck setups](finish-stuck-setups.md).

**What changes:** operators move out of the customers' accounts into their own realm (a separate set of accounts in Keycloak), `nava-operators`, and sign in with a password and a one-time code. You do this once.

The full commands and settings are in [`docs/operator/operators-realm.md`](../../../operator/operators-realm.md). Follow that page; this one is the overview.

```mermaid
flowchart LR
    A["Step 0: S63's release runs<br/>on every worker"] --> B["Step 1: Import the realm"]
    B --> C["Step 2: Create operators,<br/>each sets up a code"]
    C --> D["Step 3: Finish stuck setups,<br/>on the old release"]
    D --> E["Step 4: Deploy S67<br/>with new settings"]
    E --> F["Steps 5 to 7: Check, set lockout,<br/>remove old operators"]
```

| Step | What | Why in this order |
|---|---|---|
| 0 | Every `nava-worker` runs S63's release | An older worker keeps running a suspended tenant's steps, and can make a held workflow [fail for good](../workflows/nava-interpreter.md#a-suspended-tenants-run-is-held-s63) |
| 1 | Import `realm-nava-operators.production.json` | It holds no user and no secret |
| 2 | Create each operator there, with a first and last name and the role `nava-operator`. They set a password and register a one-time code | Set up the code **before** the operator's id goes into `NAVA_OPERATORS` |
| 3 | [Finish every stuck setup](finish-stuck-setups.md) and start no new one. List once more just before step 4 | After the move operators have new ids, so an unfinished setup can no longer be finished |
| 4 | Deploy S67. On `nava-onboard` only: `NAVA_OIDC_ISSUERS` lists both realms, and `NAVA_OPERATORS` names the new accounts. `NAVA_ONBOARD_ISSUER` stays the customers' realm | `nava-onboard` refuses to start while `NAVA_OPERATORS` names the customers' realm |
| 5 | Sign in with `nava-operator tenant list` | |
| 6 | Set brute-force lock and a password policy on the live `nava` realm | Importing never changes a realm that exists |
| 7 | `realm-upgrade.mjs --remove-operators`, then delete the old operator accounts by hand | The old accounts give no operator access after step 4, but they would again if `nava-onboard` were rolled back with its old settings |

**Save the list step 7 prints.** It names the old operator accounts to delete, and it is printed only once.

**No way back after a suspension.** Once a tenant has been suspended, don't go back to an older `nava-onboard`: it can't reactivate it.

## If sign-in fails

| Symptom | Cause |
|---|---|
| "sign-in refused", exit 1 | A wrong password or code, or a locked account |
| Keycloak answers HTTP 500 for one operator | That account has the role but no code set up. It is not an outage: register the code |
| "Account is not fully set up" | The account has no first or last name |
