---
title: "Suspend a tenant"
section: operations
status: delivered
sources: [docs/operator/onboarding.md, docs/adr/ADR-016-operator-tenant-management.md, internal/operatorcli/tenantstate.go, internal/server/operator_tenant_state.go, internal/workflow/interp/hold.go, deploy/compose/prometheus/rules/operator.yml]
adrs: [ADR-016]
stories: [S67, S63]
operations: [setTenantState, listTenantAudit, getTenant]
tests: [TestSuspendWithTerminalAsksForTheDomain, TestSuspendWithNoTerminalNeedsConfirmDomain, TestReactivateWarnsAndAsksYesOrNo, TestReactivateWithNoTerminalNeedsYes, TestSyncRemovesAUserOfASuspendedTenant]
---

For an operator who has to switch one customer off, for example because it has not paid or has been broken into, and on again later ([S67](../stories/s67.md), [ADR-016](../adr/adr-016.md)). Nothing is deleted, and nobody is signed out.

## Steps

Open the [tunnel](listeners.md#tunnels) and sign in as an operator, with your one-time code.

1. **Find the tenant:** `nava-operator tenant list --domain acme.example`.
2. **Suspend it.** The command shows its name, state and domains, and asks you to type one of its email domains (its id, if it has none):

   ```sh
   nava-operator tenant suspend <id> --reason nonpayment --reference TICK-123
   ```

3. **Reactivate it later.** The command warns about timers and asks yes or no:

   ```sh
   nava-operator tenant reactivate <id> --reason payment_received
   ```

4. **Check:** `nava-operator tenant history <id>` shows who changed it, when and why.

| | Reasons |
|---|---|
| `suspend` | `nonpayment`, `security`, `customer_request`, `other` |
| `reactivate` | `payment_received`, `incident_resolved`, `customer_request`, `other` |

`--reference` is an optional ticket id. In a script, `suspend` needs `--confirm-domain` and `reactivate` needs `--yes`. Both also need `NAVA_OPERATOR_USERNAME`, `NAVA_OPERATOR_PASSWORD` and `NAVA_OPERATOR_TOTP`.

## What stops, and what does not

| Thing | While suspended | After reactivation |
|---|---|---|
| The API, the widget and integration accounts | Refused from the next request: 403 `tenant_suspended` | Work again on the next request |
| The console | One full-screen notice | **Retry** brings the user back, if their session still lives |
| Workflows | Held at their next step, not cancelled | Go on within 5 minutes |
| A request or workflow step already running | **May finish; no guaranteed limit.** An audit export stops at 15 minutes | |
| Timers and deadlines | **Timers already running keep running.** Dates that come due still start workflows, which are held at their first step | **Every overdue step runs within about 5 minutes,** not spread out over the missed time |
| Signing in to Keycloak | Still works, but the token opens nothing | |
| Group sync, audit sealing, clean-up jobs | Keep running, so people removed meanwhile are still removed | |
| Other tenants | Not affected | |

**If the reason is a break-in:**

- Work already running may finish (AR-TICK-1479-02).
- Suspending signs nobody out. Before you reactivate, end the affected users' Keycloak sessions and reset their credentials. If they sign in through the customer's own login system, the customer must do the reset there.

## If the command refuses

| It says | Do this |
|---|---|
| "Someone else changed this tenant" | Read `tenant history`, then run it again if it is still needed |
| Already suspended, or already active | Nothing: no change request was sent |
| The tenant is `provisioning` | It can't be suspended until its setup is finished |
| The tenant is `abandoned` | Its setup was [cancelled](cancel-setup.md) (S75, story branch). It can be neither suspended nor reactivated |
| Exit `3`: network or server error | The change may have been made. Read `tenant history` before repeating it |

## Who gets told

Each suspension writes one entry to the platform audit log, in the same transaction. The tenant can't read that log. **This entry is the only record that is always there.**

A suspension also writes a warning log line and raises the Prometheus alert `OperatorTenantSuspended` ([where to look](observability.md#metrics-and-alerts)). Suspensions less than about 15 minutes apart show as one alert, so check the log lines for others.

**The alert can miss a suspension** made just before `nava-onboard` stops or just after it starts, because Prometheus reads the counter only every 15 seconds. If the command ended with exit `3`, the log line can be missing too. Read `tenant history`.

Every flag: [`docs/operator/onboarding.md`](../../../operator/onboarding.md#suspend-reactivate-and-read-a-tenants-history-s67).
