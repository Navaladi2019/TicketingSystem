---
title: "Cancel a failed setup"
section: operations
status: in-progress
sources: [docs/operator/onboarding.md, docs/adr/ADR-018-abandon-failed-onboarding.md, internal/operatorcli/tenantabandon.go, internal/server/operator_abandon.go, internal/onboard/abandon.go, internal/onboard/abandonstore.go, internal/identity/keycloak/removetenant.go]
adrs: [ADR-018]
stories: [S75, S62, S63]
operations: [abandonTenant, onboardTenant, listTenants]
tests: [TestAbandonWithTerminalShowsAndAsks, TestAbandonWithNoTerminalNeedsConfirmDomain, TestAbandonRepeatAsksNothing, TestAbandonErrors, TestAbandonTenantConflict, TestAbandonTenantIncompleteThenRepeat]
---

For an operator whose customer setup stopped halfway and cannot be finished ([S75](../stories/s75.md), [ADR-018](../adr/adr-018.md), story branch). Cancelling removes what the setup made and frees the customer's email domains.

**First ask: were the settings right?** If yes, and you still have the key, don't cancel. Repeat `tenant create` with the same key and the same answers, and the setup carries on. Cancel when the details were wrong, the key is lost, or the customer withdrew.

## Before the first cancel

**Upgrade every `nava-onboard`.** An older one does not know the state `abandoned` and would resume a cancelled setup.

Two PostgreSQL settings must stay as they are for the role `nava_onboard`, whether set on the role, the database or the server:

| Setting | Keep | Otherwise |
|---|---|---|
| `idle_in_transaction_session_timeout` | not set | The setup's lock sits in an idle transaction while Keycloak is called. The timeout would end it halfway |
| `default_transaction_isolation` | `read committed`, the default | A cancel could leave behind the sign-in binding of a setup that was still running. Repeating the cancel removes it |

## Steps

1. **Find the setup:**

   ```sh
   nava-operator tenant list --state provisioning
   ```

2. **Cancel it.** The command shows the tenant's name, state and domains, and asks you to type one of its email domains:

   ```sh
   nava-operator tenant abandon <id> --reason wrong_details --reference TICK-123
   ```

3. **Set the customer up again** with `nava-operator tenant create` and a **new** key. It becomes a new tenant with a new id.

Reasons: `wrong_details`, `customer_withdrew`, `duplicate`, `other`. `--reference` is an optional ticket id. In a script, `--confirm-domain` is required.

**A cancel cannot be undone. Repeating one is safe:** it asks nothing, changes nothing if the cancel had finished, and finishes it if it had stopped.

**An empty group can stay behind.** If a setup lost its lock just before the cancel finished, an empty `/t/<tenant id>` group can stay in Keycloak. It has no members and blocks nothing; repeating the cancel removes it. This was found by reading the code, not reproduced.

## If the command refuses

| Answer | What it means | Do this |
|---|---|---|
| 422 `invalid_abandon_request` | The typed domain is not this tenant's, or the reason or reference is not valid. Nothing changed | Check the tenant id and the domain |
| 409 `tenant_not_abandonable` | The customer is live | Nothing. To stop access, [suspend it](suspend-tenant.md) |
| 409 `tenant_busy` | A setup or a cancel of this tenant is running. Nothing changed | Wait, then repeat |
| 503 `retry_later` | Keycloak could not be checked, or no connection was free. Nothing changed | Repeat |
| 503 `abandon_incomplete` | Cancelled, but the clean-up stopped. The domains are still reserved | Repeat until it succeeds. The list says `(clean-up pending)` until then |
| 409 `abandon_conflict` | Something outside the tenant is tied to it in Keycloak. The tenant is still `provisioning` if the tie was found first, else `abandoned` with its clean-up pending. Its domains stay reserved either way | See the next section |
| 404 `not_found` | No tenant has this id | Check the id |

## Clearing a conflict

After `abandon_conflict`, an account or the customer's login link is also tied to something outside this tenant. It may belong to someone else, so a person decides.

1. Find the warning lines in the `nava-onboard` log with this `tenant_id`. Each names one Keycloak account or organization and, for an account, a `reason`.
2. In Keycloak's admin console, realm `nava`, find out whose account it is. **Keep a real person's or a service's account:** only remove its tie to this tenant.
3. If the account came only from this setup, remove what ties it elsewhere. What to remove for each `reason`: "Clearing an abandon_conflict" in [`docs/operator/onboarding.md`](../../../operator/onboarding.md).
4. Repeat the cancel.

Do not delete the organization or any database row by hand.

## If the new setup is refused

When Keycloak causes a `domain_claimed`, the `nava-onboard` log has a warning, "email domain held by another organization". Its `holder_alias` is `t-<tenant id>` of the tenant holding the domain. The domain itself is never logged.

| What you see | Do this |
|---|---|
| `holder_alias` names a cancelled tenant | Cancel that tenant again, then repeat the setup with the **same** key |
| It comes back after that | Cancel the new tenant too, then set up with a **new** key |

With no such warning, or one without a `holder_alias` (Keycloak's search failed or found no holder), look the domain up with `nava-operator tenant list --domain <domain>`: an earlier setup may still hold it.

## What is recorded

`nava-operator tenant history <id>` shows who cancelled, when and why. `nava-onboard` also logs one warning line, "tenant setup cancelled", with counts of accounts deleted and left alone, and no email address or domain.
