---
type: adr-amendment
id: ADR-022-A2
title: "Amendment A2 to ADR-022: removing a tenant also deletes it in the notification product, with the legal hold read directly before that call"
status: PROPOSED
date: 2026-12-26
issue: TICK-478
rfc: "RFC-055 rev 1, section 6 (docs/adr/ADR-030/rfc/RFC-055-notification-product.md), and the re-check of the Security & Multi-Tenancy Reviewer (docs/adr/ADR-030/critique/security-recheck.md)"
supersedes: none
amends: "[[ADR-022-tenant-offboarding]] D8 (one more kept column), D9 (one new step), D12 (what a hold stops), D13 (one more condition and two report fields), D14 (one read right), Consequences (restore runbook)"
deciders: "Solution Architect (author); Security & Multi-Tenancy Reviewer (asked for A2-2; CHANGES on A2-3, A2-4, A2-7, included as written); CTO (this amendment; which tenants A2-7 covers; registration only when active)"
---

# ADR-022 amendment A2: also delete the tenant in the notification product

**Status: PROPOSED, waiting for Security on "Added after the review".** The Security & Multi-Tenancy Reviewer asked for A2-2, and the CTO for this amendment. Security then reviewed this text, and its wording for A2-3, A2-4, A2-6 and A2-7 is included.

**What changes:** when we remove a departed customer, the removal command also deletes that customer in the separate notification service, which sends our emails and fills the inbox. It checks for an order to keep the data immediately before it asks for that deletion.
**Why:** the notification service has a database of its own. Without this step, people's mail addresses and their messages would stay there after we had reported everything as deleted. And that deletion can't be stopped once it has started, so the check has to come first.
**What you'll see when it's done:** the deletion report has a line for the notification service with "finished, 0 left". If someone sets an order to keep the data before that point, the command stops and the notification service has deleted nothing.
**Codes used below:**
- **The product** = the notification service of [ADR-030](ADR-030-notification-product.md). **Tenant** = one customer. **Legal hold** = an order to keep data, `tenants.legal_hold`. **`nava-offboard`** = the command that exports and deletes a tenant; **D9** lists its steps, **D8** what is kept of a deleted tenant, **D12** is the rule for holds, **D13** the last transaction and the report, **D14** the rights of its database role `nava_offboard`, all in [ADR-022](ADR-022-tenant-offboarding.md). **Batch** = one database transaction of that command; it reads the hold before each. **Operator host** = the machine our team runs such commands from. **`tenant_delete`** = the product's key right that allows deleting a tenant and nothing else. **S64** = the story that builds `nava-offboard` (TICK-1481). **Registered** = the platform has created the tenant in the product, so that notifications can be sent for it. **Run** = one execution of a background workflow; it can hand over notifications. **D4** = the final export. **`notify after-restore`** = the product's own command for use after its database was restored. **Catalogue gate** = the check that the database's roles and rights are exactly as listed. **A2-*n*** = a decision here, **CI-A2-*n*** a test here.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9: all hold. Touched: I7 (the call is safe to repeat).

## Decision

| # | Decision |
|---|---|
| **A2-1 · new step 2b** | After D9 step 2, when no workflow run is left that could hand over a notification, and before step 3 (Keycloak), `nava-offboard delete` calls `DELETE /v1/tenants/{tenant}` in the product and asks `GET /v1/deletions/{id}` until it says "finished, 0 left". That takes at most about 11 minutes when a mail server doesn't answer. The key has the scope `tenant_delete` only and lies on the operator host only, like `nava_offboard`'s password. |
| **A2-2 · the hold is read directly before the call** | The job reads `legal_hold` in a statement of its own, with nothing between that read and the call. If it is set, the job stops, as at any batch. **The call counts as one batch:** a hold set after it stops the job at its next batch, but not the product's deletion. It is read again before each repeated call. |
| **A2-3 · any doubt stops the job** | The call is safe to repeat and returns the same deletion each time. Only a 202 with a deletion id, followed by "finished, 0 left" for that id, counts as deleted. On anything else, or if it isn't finished after 30 minutes, the job stops and says why. A 404 for a registered tenant means a wrong key or address, or a restored product, never "nothing to delete". |
| **A2-4 · without the product** | **The platform's database decides, not the job's settings.** Before the platform first registers a tenant in the product, it saves that fact on the tenant's row. If it is saved, step 2b is required, and a missing address or key stops the job. If it isn't, step 2b is skipped and the report says "never registered in the notification product". No notification is handed over for a tenant without it. A tenant is registered only when it becomes `active`, so a cancelled setup (ADR-018) leaves nothing behind. |
| **A2-5 · proof** | If step 2b was required, D13's last transaction also requires "finished, 0 left" for it, asked again just before it. The report adds the product's counts and the time it finished. `backups_expire_by` covers the product's database too. |
| **A2-6 · not in the export** | The final export (D4) contains nothing from the product. Its messages hold only a ticket number, what happened and a link, and the tickets themselves are exported. **What people have muted is not exported and is lost.** **The record of which notices were sent is also not exported and is lost.** The export's `manifest.json` lists both as not included. Decided again before field values are handed over. |
| **A2-7 · restore runbook** | After restoring a backup of the product: run `notify after-restore` first, which keeps sending stopped, then repeat every deletion that is newer than the backup, then confirm. After restoring the platform, the repeated `nava-offboard delete` runs step 2b again.<br/>**After restoring only the product,** the operator runs `nava-offboard product-delete --since <backup time>`. It works only on tenants that are `deleted` with a later `deleted_at` **and that A2-4 records as registered**, repeats step 2b for each, changes nothing in the platform's database, and prints the result per tenant. A 404 is listed as "not in the restored backup", and the operator checks that list before confirming. Sending stays stopped until every listed tenant is finished. |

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

### Added after the review

The comprehension check found that A2-4 and A2-7 leave cases open. **These rules close them. Security has not seen them yet.**

| # | Case | Rule |
|---|---|---|
| **A2-8 · platform restored** | The platform's database is restored from a backup made before a tenant was registered. The mark is gone, the tenant's data is still in the product, and a later removal would report "never registered" | After restoring the platform, the operator runs a command of `nava-onboard` that asks the product for every tenant without a mark (`GET /v1/tenants/{t}`) and marks each one it knows. **Until that has finished, `nava-offboard delete` refuses to start.** |
| **A2-9 · the mark is a time** | `product-delete` lists a 404, and the operator can't tell whether it is harmless | The mark is the time of registration. A 404 is explained, and counts as finished, only if that time is later than the backup. Any other 404 is an error and sending stays stopped. |
| **A2-10 · a registration that never finished** | The mark is saved, then `nava-onboard` crashes. The removal stops with a 404 | The operator checks the address and the key, repeats the registration with a `nava-onboard` command, and runs the job again. This is allowed in any state before `deleted`, and only for a tenant that has the mark. |

## Consequences

- **The registered mark survives the deletion.** D8 blanks every column of the tenant's row that it doesn't list, so the mark joins D8's list and `keep_columns`. Without it, `product-delete` would find nobody.
- **One new read right for `nava_offboard` (D14):** listing the id, `deleted_at` and the mark of all tenants in state `deleted`. Those rows hold no customer data. Today's plan lets the role read one such row at a time. The new policy is pinned by the catalogue gate, and Security reviews it in the pull request that adds it. **Also new since the review.**
- **Tenants that are active when the product is connected** are registered then, before their first notification.
- **S64 doesn't wait for this.** The product isn't built, so S64 ships without step 2b. The step belongs to the story that connects the platform to the product, and **that story must not hand over a real tenant's notification before step 2b works.**
- **Erasing one person** in a live tenant follows the same order: read the hold, then ask the product to delete, then ask until it is finished. That job isn't built (`nava_erasure`); this rule binds it.
- **Expiry goes on during a hold.** D12 stops deletes and says nothing about expiry. The product deletes inbox texts after 30 days and the send record after 90, also during a hold (ADR-030 NR8).

## Tests

| # | Test | Catches |
|---|---|---|
| CI-A2-1 | A hold set after step 2 and before step 2b: the job stops, and the product still has every row of the tenant | A hold that comes too late |
| CI-A2-2 | A hold set while the product deletes: the product finishes, and the job stops before step 3 | A job that ignores the hold |
| CI-A2-3 | The job is killed after the call, then started again: one deletion, the same id | A second deletion, or a stuck job |
| CI-A2-4 | The product down, answers 401, 403, 404, 409 and 500, and a deletion that never finishes: the job stops, names the reason, and the tenant isn't `deleted` | A false proof of deletion |
| CI-A2-5 | Tenant A deleted: tenant B's rows in the product are unchanged | Deleting the wrong customer |
| CI-A2-6 | Tenant registered, and the address or the key is missing on the operator host: the job stops, and the tenant isn't `deleted`. Tenant never registered: the step is skipped, and the report says so | A silent gap |
| CI-A2-7 | The product is restored from a backup made before tenant A's removal: the command deletes A again, leaves tenant B unchanged, and refuses a tenant that isn't `deleted` | A removed customer who comes back |
| CI-A2-8 | The platform is restored from a backup made before tenant A was registered: the removal refuses to start until the marks are repaired, and then deletes A in the product | A false "never registered" |
| CI-A2-9 | `product-delete` gets a 404 for a tenant registered before the backup, and for one registered after it: the first is an error, the second counts as finished | A wrong key taken for an empty product |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| A2-R1 | A hold set in the moment between the read and the call doesn't save the product's rows: people's addresses and mutes, and messages with a number and a link. The tickets and the audit log are still in the platform then, and the job stops at its next batch | Security & Multi-Tenancy Reviewer | Field values are handed over to the product |
| A2-R3 | The mark is saved first, so a crash can leave a tenant marked but not registered. Its removal then stops with a 404 until an operator follows A2-10 | Technical Lead | First such case |
| A2-R2 | One more system must be reachable for a tenant's removal to finish | Technical Lead | A removal is held up for more than a day |

## Rejected options

| Option | Why |
|---|---|
| Let the job's settings decide whether the product exists | A rebuilt operator host without the address would report "not installed" while the data is still there |
| Always call the product, mark or no mark | A 404 would have to count as "nothing to delete", and a wrong key gives the same answer |
| Rely on the hold check at the start of the job | A hold set during the earlier steps would be missed, and this deletion can't be stopped |
| A deletion in the product that can be paused | The product would have to know about legal holds, which are the host's matter (ADR-030 P6) |
| Tell the product about each hold | A second copy of the hold that can be out of date |
| Call the product last, after the platform's tables | A run or a late handover is already impossible after step 2, and the platform's rows are what a hold needs most, so they should go last |

**Dissent:** none.

## Competitive Gate (ADR-008)

**Result:** N/A. Operator lifecycle only: no product axis, limit or tenant-facing setting changes. Parity: I1–I9 held.
