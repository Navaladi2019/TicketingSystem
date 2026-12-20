---
title: "Upgrade: finish stuck setups"
section: operations
status: in-progress
sources: [docs/adr/ADR-016-operator-tenant-management.md, docs/delivery/plan-adr-016.md, docs/operator/onboarding.md, internal/operatorcli/tenants.go, internal/workflow/interp/hold.go]
adrs: [ADR-016, ADR-018]
stories: [S63, S62]
operations: [listTenants, onboardTenant]
---

For an installation that already has tenants. Story branch [S63](../stories/s63.md). This is the first half of the upgrade to suspending tenants ([ADR-016](../adr/adr-016.md)). The second half comes with S67 (TICK-1488), the next release.

**Do all three steps before you deploy the next release.**

```mermaid
flowchart LR
    A["1. Deploy S63<br/>to every worker"] --> B["2. List unfinished setups"]
    B --> C["3. Finish each one"]
    C --> D["Next release (S67)"]
```

## Steps

1. **Deploy this release everywhere, every `nava-worker` included.** `nava-onboard` now needs `NAVA_TENANT_LIST_DATABASE_URL` and refuses to start without it. The `db-roles` job needs a password for the new role, `DBROLES_PASSWORD_NAVA_TENANT_LIST`.
2. **List the unfinished setups.** Open the [tunnel](listeners.md#tunnels), then:

   ```sh
   nava-operator tenant list --state provisioning --all
   ```

   `No tenants.` means you are done.
3. **Finish each one by repeating its original request**: the same operator account, the same idempotency key and the same answers.

   ```sh
   nava-operator tenant create --idempotency-key <original key> --file <original request>.json
   ```

   Run the list again. A finished tenant no longer shows up in it.

## Why the order matters

| Skip this | What goes wrong after the next release |
|---|---|
| A worker still on older code | It does not [hold a suspended tenant's workflows](../workflows/nava-interpreter.md#a-suspended-tenants-run-is-held-s63), and it cannot continue one that another worker held |
| An unfinished setup | Operators get new accounts in the next release. A tenant's id is derived from the operator's account, so repeating the request from a new account would start a second tenant instead of finishing the first |

## If one can't be finished

It stays `provisioning`, and its email domains stay reserved. This happens when the original key or request is lost, or when Keycloak itself refused the sign-in settings. Nothing can cancel such a setup yet ([AR-036](../security/accepted-risks.md)); [ADR-018](../adr/adr-018.md) designs a way to. Note its id and go on: it does not block the upgrade.

More on recovering a setup: [`docs/operator/onboarding.md`](../../../operator/onboarding.md#steps-and-recovery).
