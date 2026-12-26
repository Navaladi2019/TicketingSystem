---
type: adr-amendment
id: ADR-022-A2
title: "Amendment A2 to ADR-022: removing a tenant also deletes it in the notification product, with the legal hold read directly before that call"
status: PROPOSED
date: 2026-12-26
issue: TICK-478
rfc: "RFC-055 rev 1, section 6 (docs/adr/ADR-030/rfc/RFC-055-notification-product.md), and the re-check of the Security & Multi-Tenancy Reviewer (docs/adr/ADR-030/critique/security-recheck.md)"
supersedes: none
amends: "[[ADR-022-tenant-offboarding]] D9 (one new step), D12 (what a hold stops), D13 (one more condition and two report fields), Consequences (restore runbook)"
deciders: "Solution Architect (author); Security & Multi-Tenancy Reviewer (asked for A2-2); CTO (this amendment)"
---

# ADR-022 amendment A2: also delete the tenant in the notification product

**Status: PROPOSED.** The Security & Multi-Tenancy Reviewer asked for A2-2, and the CTO for this amendment. **A2-3, A2-4 and A2-6 are new here** and weren't part of the RFC review.

**What changes:** when we remove a departed customer, the removal command also deletes that customer in the separate notification service, which sends our emails and fills the inbox. It checks for an order to keep the data immediately before it asks for that deletion.
**Why:** the notification service has a database of its own. Without this step, people's mail addresses and their messages would stay there after we had reported everything as deleted. And that deletion can't be stopped once it has started, so the check has to come first.
**What you'll see when it's done:** the deletion report has a line for the notification service with "finished, 0 left". If someone sets an order to keep the data before that point, the command stops and the notification service has deleted nothing.
**Codes used below:**
- **The product** = the notification service of [ADR-030](ADR-030-notification-product.md). **Tenant** = one customer. **Legal hold** = an order to keep data, `tenants.legal_hold`. **`nava-offboard`** = the command that exports and deletes a tenant; **D9** lists its steps, **D12** is the rule for holds, **D13** the last transaction and the report, all in [ADR-022](ADR-022-tenant-offboarding.md). **Batch** = one database transaction of that command; it reads the hold before each. **Operator host** = the machine our team runs such commands from. **`tenant_delete`** = the product's key right that allows deleting a tenant and nothing else. **S64** = the story that builds `nava-offboard` (TICK-1481). **A2-*n*** = a decision here, **CI-A2-*n*** a test here.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9: all hold. Touched: I7 (the call is safe to repeat).

## Decision

| # | Decision |
|---|---|
| **A2-1 · new step 2b** | After D9 step 2, when no workflow run is left that could hand over a notification, and before step 3 (Keycloak), `nava-offboard delete` calls `DELETE /v1/tenants/{tenant}` in the product and asks `GET /v1/deletions/{id}` until it says "finished, 0 left". That takes at most about 11 minutes when a mail server doesn't answer. The key has the scope `tenant_delete` only and lies on the operator host only, like `nava_offboard`'s password. |
| **A2-2 · the hold is read directly before the call** | The job reads `legal_hold` in a statement of its own, with nothing between that read and the call. If it is set, the job stops, as at any batch. **The call counts as one batch:** a hold set after it stops the job at its next batch, but not the product's deletion. It is read again before each repeated call. |
| **A2-3 · any doubt stops the job** | The call is safe to repeat and returns the same deletion each time. If the product can't be reached, or answers 401, 403 or 404, the job stops and says why. 404 isn't read as "nothing to delete": the platform registers every tenant in the product, so an unknown tenant means a wrong key or address. |
| **A2-4 · without the product** | If the installation has no address for the product, step 2b is skipped and the report says "notification product: not installed". If the address is set but the key is missing, the job refuses to start. |
| **A2-5 · proof** | D13's last transaction also requires "finished, 0 left" for step 2b, asked again just before it. The report adds the product's counts and the time it finished. `backups_expire_by` covers the product's database too. |
| **A2-6 · not in the export** | The final export (D4) contains nothing from the product. Its messages hold only a ticket number, what happened and a link, and the tickets themselves are exported. **What people have muted is not exported and is lost.** |
| **A2-7 · restore runbook** | After restoring a backup of the product: run `notify after-restore` first, which keeps sending stopped, then repeat every deletion that is newer than the backup, then confirm. After restoring the platform, the repeated `nava-offboard delete` runs step 2b again. |

```mermaid
sequenceDiagram
  participant J as nava-offboard
  participant DB as Platform database
  participant N as Notification product
  J->>DB: steps 1 and 2, no run left
  J->>DB: read legal_hold
  alt hold is set
    J-->>J: stop, nothing deleted in the product
  else no hold
    J->>N: delete tenant
    N-->>J: 202 and a deletion id
    J->>N: ask until finished, 0 left
    J->>DB: step 3 and onwards
  end
```

## Consequences

- **S64 doesn't wait for this.** The product isn't built, so S64 ships without step 2b. The step belongs to the story that connects the platform to the product, and **that story must not hand over a real tenant's notification before step 2b works.**
- **Erasing one person** in a live tenant follows the same order: read the hold, then ask the product to delete, then ask until it is finished. That job isn't built (`nava_erasure`); this rule binds it.
- **Expiry goes on during a hold.** D12 stops deletes and says nothing about expiry. The product deletes inbox texts after 30 days and the send record after 90, also during a hold (ADR-030 NR8).

## Tests

| # | Test | Catches |
|---|---|---|
| CI-A2-1 | A hold set after step 2 and before step 2b: the job stops, and the product still has every row of the tenant | A hold that comes too late |
| CI-A2-2 | A hold set while the product deletes: the product finishes, and the job stops before step 3 | A job that ignores the hold |
| CI-A2-3 | The job is killed after the call, then started again: one deletion, the same id | A second deletion, or a stuck job |
| CI-A2-4 | The product down, and answers 401, 403 and 404: the job stops, names the reason, and the tenant isn't `deleted` | A false proof of deletion |
| CI-A2-5 | Tenant A deleted: tenant B's rows in the product are unchanged | Deleting the wrong customer |
| CI-A2-6 | No address configured: step skipped, and the report says so. Address without key: refuses to start | A silent gap |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| A2-R1 | A hold set in the moment between the read and the call doesn't save the product's rows: people's addresses and mutes, and messages with a number and a link. The tickets and the audit log are still in the platform then, and the job stops at its next batch | Security & Multi-Tenancy Reviewer | Field values are handed over to the product |
| A2-R2 | One more system must be reachable for a tenant's removal to finish | Technical Lead | A removal is held up for more than a day |

## Rejected options

| Option | Why |
|---|---|
| Rely on the hold check at the start of the job | A hold set during the earlier steps would be missed, and this deletion can't be stopped |
| A deletion in the product that can be paused | The product would have to know about legal holds, which are the host's matter (ADR-030 P6) |
| Tell the product about each hold | A second copy of the hold that can be out of date |
| Call the product last, after the platform's tables | A run or a late handover is already impossible after step 2, and the platform's rows are what a hold needs most, so they should go last |

**Dissent:** none.

## Competitive Gate (ADR-008)

**Result:** N/A. Operator lifecycle only: no product axis, limit or tenant-facing setting changes. Parity: I1–I9 held.
