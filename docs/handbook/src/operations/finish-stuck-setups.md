---
title: "Upgrade: finish stuck setups"
section: operations
status: delivered
sources: [docs/adr/ADR-016-operator-tenant-management.md, docs/delivery/plan-adr-016.md, docs/operator/onboarding.md, internal/operatorcli/tenants.go, internal/workflow/interp/hold.go]
adrs: [ADR-016, ADR-018]
stories: [S63, S62, S67, S75]
operations: [listTenants, onboardTenant]
---

For an installation that already has tenants. It starts with the [S63](../stories/s63.md) release. This is the first half of the upgrade to suspending tenants ([ADR-016](../adr/adr-016.md)). The second half, for the S67 release, is [Upgrade: move operators to their own accounts](move-operators.md).

**Do all four steps before you deploy the next release.**

```mermaid
flowchart LR
    A["Step 1: Deploy S63<br/>to every worker"] --> B["Step 2: List unfinished setups"]
    B --> C["Step 3: Finish each one"]
    C --> E["Step 4: Start no new setup,<br/>list once more"]
    E --> D["Next release (S67)"]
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

   The file can contain the customer's client secret. Take it from your secret store, and delete the copy afterwards.

   Run the list again. A finished tenant no longer shows up in it.
4. **From step 2 until the next release is deployed, start no new onboarding.** Just before you deploy it, list `provisioning` tenants again and finish any new one.

## Why the order matters

| Skip this | What goes wrong after the next release |
|---|---|
| A worker still on older code | It does not [hold a suspended tenant's workflows](../workflows/nava-interpreter.md#a-suspended-tenants-run-is-held-s63), and it can make a workflow that another worker held **fail for good** |
| An unfinished setup | Operators get new accounts in the next release. A tenant's id is derived from the operator's account, so the same request from a new account counts as a new tenant. It is refused with `409 domain_claimed`, because the unfinished setup still holds the email domains, and that setup can no longer be finished |

## If one can't be finished

It stays `provisioning`, and its email domains stay reserved. This happens when the original key or request is lost, or when Keycloak itself refused the sign-in settings. Note its id and go on: it does not block the upgrade. Once every `nava-onboard` runs the S75 release (story branch), [cancel it](cancel-setup.md) and set the customer up again. Don't cancel earlier: an older `nava-onboard` would resume a cancelled setup.

More on recovering a setup: [`docs/operator/onboarding.md`](../../../operator/onboarding.md#steps-and-recovery).
