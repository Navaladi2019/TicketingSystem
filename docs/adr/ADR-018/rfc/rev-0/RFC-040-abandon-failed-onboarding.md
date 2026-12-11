---
type: rfc
id: RFC-040
title: "How the operator cancels a customer setup that failed halfway"
status: DRAFT
date: 2026-12-11
issue: TICK-1486
amends: "ADR-016 D2, D3, D4; ADR-004-A3 A3-11"
closes: AR-036
---

# RFC-040: Cancelling a failed customer setup

> **Invariants source.** The issue has no project, and the project description defines no invariants, so that check is **incomplete**. Checked against ADR-001 I1 to I9 instead (section 7).
>
> **Numbering.** RFC-039 is the highest in the repo, so this assumes RFC-040 and, later, ADR-018.

**What changes:** our own staff get one command that cancels a customer setup that failed halfway.
**Why:** a failed setup keeps the customer's email domain reserved. If the details were wrong, nobody can set that customer up again without editing the database by hand.
**What you'll see when it's done:** you cancel the failed setup, then set the same customer up again with the same email domain, and it works. Cancelling a customer who is already live is refused.

**Codes used below:**
- **Tenant** = one customer. **Operator** = a member of our team who runs the platform. **Request key** = the `Idempotency-Key` header sent with a setup request, so that repeating it resumes the same setup.
- **States:** `provisioning` = setup not finished. `active` = live. `suspended` = switched off (added by ADR-016, not built yet). `abandoned` = setup cancelled (new here).
- **Keycloak** = our login server. For each tenant it holds an **organization**, an **IdP** (the link to the customer's own login), **groups** under `/t/<tenant id>`, and the **accounts** of people who signed in. **Binding** = our database row tying a tenant to its organization. **Group sync** = the job that copies accounts from Keycloak into our database.
- **`nava-onboard`** = the process that serves operators; **`nava_onboard`** = its database role. **RLS** = row-level security: PostgreSQL itself hides other tenants' rows.
- **ADR-016** = how staff list and suspend tenants. Its stories are **S63** (list) and **S67** (suspend), neither built yet. **ADR-004-A3** = the operator audit log. **AR-036** = the accepted risk this closes. **D23** (TICK-38) = the future design for deleting a live tenant.
- **TA**, **TL** = the Technical Architect and the Technical Lead.

## 1. Summary

- **Cancelling marks the tenant `abandoned`, permanently. It does not delete the tenant row.** The row is what stops an old request, or one still running, from bringing the setup back.
- **The order is: mark it, clean up Keycloak, free the domain.** The domain goes last, so it is never offered while Keycloak would still refuse it.
- **To retry a half-finished cancel, run it again.** Every step can be repeated.
- **Race:** a running setup makes the cancel wait its turn: it is refused at once. If both still meet, the database picks one winner.
- **Main trade-off:** the cancelled tenant's leftover rows, including the invited admin's email address, stay until D23 is built.
- **Also deleted:** the accounts of anyone who signed in during the failed setup. Otherwise those people could never sign in to the corrected one.

## 2. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1 · state** | `tenants` gains a final state, `abandoned`. ADR-016 D3's trigger allows one more move, `provisioning→abandoned`, and none out of it. | `active→abandoned` fails with `42501` for every role, superusers included. |
| **D2 · route** | `POST /api/v1/operator/tenants/{tenant}/abandon`, with `{confirm_domain, reason_code, reference?}`. The **tenant id in the path** is the only way to name a tenant. `reason_code`: `wrong_details`, `customer_withdrew`, `duplicate`, `other`. `reference` is as in ADR-016 D4. No `If-Match` or `Idempotency-Key`: repeating it is safe, and there is one possible starting state. Command: `nava-operator tenant abandon <id>`. | Moving operators to their own realm changes their ids, so the old request key no longer finds the tenant. Not ADR-016's `PUT …/state`: that is one database write, while this also calls Keycloak and can half-finish. |
| **D3 · confirm** | `confirm_domain` must be one of the tenant's domains. Checked only while the tenant is `provisioning`. | Catches a wrong id. A repeat has no domain left to match. |
| **D4 · steps** | The steps in section 3, every time, in that order. Keycloak is touched only after `abandoned` has committed. | No Keycloak object of a tenant that could still go live is ever deleted. |
| **D5 · old key** | The same operator and key now get **409 `onboarding_abandoned`**, "Use a new key". `Begin` checks this **before** it compares `onboarding_request_hash`, so any body gets that answer. The corrected request uses a new key and becomes a new tenant. | Without this check, today's `Begin` treats any state but `active` as "resume" and would recreate the organization. |
| **D6 · race** | The cancel takes the setup's per-tenant lock **without waiting**. Lock busy: 409 `tenant_busy`, nothing changed. See section 4. | A cancel never runs alongside a healthy setup. |
| **D7 · accounts** | Accounts linked to this tenant's IdP are deleted. If any of them is a service account, has a link to another IdP, or is in another tenant's group or organization, stop **before deleting anything in Keycloak**: 409 `abandon_conflict`, for a person to look at. | An account left behind holds its email address, and Keycloak refuses to create a second one, so the corrected setup's admin could not sign in. Nothing the platform does creates such a shared account. |
| **D8 · audit** | Two `platform_audit_log` entries, written with the changes they record, by the **operator** (`OperatorActor`, source `system`): `state_change` with the reason and reference, then `update` listing the freed domains. Keycloak deletions are logged (tenant id and counts, no emails). | Today's `ReleaseDomains` records the wrong actor (`onboarding`) and no domains. |
| **D9 · database** | Section 5. `ReleaseDomains` is reused, but only for an `abandoned` tenant. | Today's rule frees domains while `provisioning`, so a retry could resume a tenant that owns no domain. |
| **D10 · list** | `GET …/tenants` shows `abandoned` tenants and can filter on them. Its rows gain `cleanup_pending`: true when the tenant is `abandoned` and still has domains. `PUT …/state` on one is 409, as for `provisioning`. | The operator sees which cancels need repeating. |

**Scope:** only tenants that never became `active`. Removing a live tenant stays with D23.

## 3. Steps

```mermaid
flowchart TD
  L{"Lock free?"} -->|no| B["409 tenant_busy"]
  L -->|yes| S{"State?"}
  S -->|"active or suspended"| R["409 tenant_not_abandonable"]
  S -->|"no such tenant"| N["404"]
  S -->|"provisioning"| T1["1. Database: mark abandoned, delete binding, audit"]
  S -->|"abandoned (a repeat)"| T2["1. Database: delete binding if one is there"]
  T1 --> K["2. Keycloak: disable IdP, delete accounts, organization, IdP, groups"]
  T2 --> K
  K -->|"any call fails"| F["503 abandon_incomplete: run it again"]
  K --> D["3. Database: free domains, audit"]
  D --> OK["200"]
```

| Step | What goes | Detail |
|---|---|---|
| **1** | Binding | One transaction with the state change. Group sync lists tenants by binding, so it stops visiting this one. A tenant cancelled before it was bound has none. |
| **2a** | — | Find the organization by exact alias `t-<tenant id>`. Run D7's check. Then disable the IdP, so nobody new signs in. |
| **2b** | Accounts | Those linked to the tenant's IdP, plus the organization's members. |
| **2c** | Organization | By id. This is what frees the domain in Keycloak. |
| **2d** | IdP | After the accounts: deleting it first would erase the links used to find them. Refuse (409 `abandon_conflict`, checked in 2a) if it is linked to any other organization. |
| **2e** | Group `/t/<tenant id>` | Its subgroups go with it. |
| **2f** | — | Read all of them again. Only Keycloak's own "not found" counts; a proxy's 404 does not (TICK-1113). |
| **3** | Domains | Only after 2f. Remaining domain rows therefore mean "not finished". |

**Already-missing objects are not errors.** This also covers the setup stuck on `onboarding_conflict` (TICK-242): names come from the tenant id, not from the stored binding.

**Kept:** the `tenants` row, seeded types and access rules, groups, the audit chain and the pending invite. No one can reach them: the API accepts only `active` tenants.

## 4. Race: cancel against a running setup

| Situation | What happens | Winner |
|---|---|---|
| Setup is running | Cancel: 409 `tenant_busy`, nothing changed | Setup. If it fails, cancel again; if it finishes, the tenant is live and cancel answers 409 `tenant_not_abandonable` |
| Cancel is running, a retry arrives | The retry waits for the lock, then gets 409 `onboarding_abandoned` | Cancel |
| Two cancels | The second gets 409 `tenant_busy` | The first |
| The setup's database connection drops, so it loses the lock but keeps running | Both want to change the same `tenants` row from `provisioning`. PostgreSQL lets one through; the other changes no row | **Whichever commits first.** If cancel wins, the setup can never go live. If setup wins, the cancel stops before Keycloak |

**The gap that remains:** in the last row, a setup that lost may still create an organization or a binding after the cancel cleaned up. The tenant stays dead, but the domain can be taken in Keycloak again: a new setup would get `domain_claimed` with no tenant shown as owning it. **Repeating the cancel fixes it**, because a repeat always runs every step. The runbook says so.

## 5. Database changes

One migration, after ADR-016's (TICK-1489). All policies are `TO nava_onboard`, and "own tenant" means `app.tenant_id`.

| Object | Change |
|---|---|
| `tenants_state_check`, ADR-016's trigger | Add `abandoned`; add `provisioning→abandoned` |
| `tenants_abandon` (new policy) | UPDATE, own tenant, from `provisioning` to `abandoned` |
| `email_domain_release` | Own tenant, state `abandoned` (was `provisioning`) |
| `binding_release`, `binding_onboard_select` (new) | DELETE: own tenant and `abandoned`. SELECT: own tenant, column `tenant_id` only |
| Grants | `tenant_identity_binding`: DELETE, SELECT `(tenant_id)` |
| Audit | `tenant_identity_binding`'s commit check also fires on DELETE (amends A3-11) |

Catalogue pins, `db/grants.yaml`, `db/audited-tables.yaml` and the isolation registry change with it. Roll forward only.

**Roll out** to every `nava-onboard` before the first cancel: an old one would resume an abandoned tenant (D5).

**Code:** `Store` gains `TryLock`, `Abandon` and the reworked `ReleaseDomains`; the identity port gains `RemoveTenant(ctx, tenantID)`, implemented in `internal/identity/keycloak` with the onboarding account. No new Keycloak permission: it already holds `manage-realm`, `manage-identity-providers` and `manage-users`.

## 6. Why a live tenant, or another tenant's domain, cannot be touched

| Layer | What it stops | Proven by |
|---|---|---|
| Trigger (D1) | Any live tenant becoming `abandoned` | CI-1 |
| RLS | Deleting a domain or binding of a tenant that is not `abandoned`, or of any other tenant. `app.tenant_id` is set from the path, so this layer assumes an authenticated operator | CI-2 |
| Order (D4) | A Keycloak delete before the state commits | CI-3 |
| Names from the id | Every Keycloak object is found by the tenant's own UUID, never by domain or by anything in the request body | CI-4 |
| Account check (D7) | Deleting a person who also belongs elsewhere | CI-5 |

## 7. Invariants (ADR-001)

| # | Effect |
|---|---|
| I1 tenants apart | Holds: section 6. No policy reads across tenants. |
| I2 tenant from a verified source | The operator supplies the tenant id, as in ADR-016 D4. ADR-001-E3 let `nava_onboard` read its own row on the condition that the caller cannot choose the tenant. **The Security & Multi-Tenancy Reviewer should confirm** that operator routes are an acceptable exception. |
| I3 least privilege | `nava_onboard` gains one DELETE and one column, both limited to its own tenant. |
| I7 nothing twice | Every step is repeatable; a finished cancel repeated writes nothing. |

I4 to I6, I8 and I9 are unchanged.

## 8. Acceptance tests

| # | Test | Catches |
|---|---|---|
| CI-1 | All 16 state pairs, as `nava_onboard` and as superuser: only ADR-016's three and `provisioning→abandoned` succeed | A way to cancel a live tenant |
| CI-2 | With an active tenant, a provisioning one and an abandoned one: as `nava_onboard`, deleting domains or bindings succeeds only for the abandoned tenant, in its own context | Cross-tenant or early release |
| CI-3 | Fail step 1's commit: no Keycloak write was sent | Cleaning up a setup that can still finish |
| CI-4 | Real Keycloak, a live neighbour tenant: after a cancel, every object and account of the neighbour is unchanged and its user still signs in | Deleting the wrong object |
| CI-5 | An account also in another tenant's group: 409 `abandon_conflict`, nothing in Keycloak deleted | Deleting a shared account |
| CI-6 | Stop setup after each of its steps, cancel, set up again with the same domain, a new key and the same admin: active, and the admin signs in. Once with the admin having signed in during the failed setup | Any leftover that blocks the customer |
| CI-7 | Fail the cancel at each Keycloak call: 503, domains still claimed. Repeat: 200 | A domain freed too soon, a cancel that cannot resume |
| CI-8 | Race: each row of section 4, then a repeat that clears the late organization | Two winners |
| CI-9 | The old key, with the same body and a corrected one: 409 `onboarding_abandoned`, no Keycloak call | Reviving a cancelled setup |
| CI-10 | Audit: two entries, the operator as actor, freed domains listed; a repeat adds none | Missing or false records |

**API test scenarios** (each also: 401 no token; 403 tenant token; 501 on `nava-core`)

| Operation | Scenarios |
|---|---|
| `POST …/{tenant}/abandon` | 200; 200 repeat, writes nothing; 404; 409 `tenant_not_abandonable` for active and for suspended; 409 `tenant_busy`; 409 `abandon_conflict`; 422 bad reason or reference, wrong domain, **another tenant's domain**; 503 `abandon_incomplete`. Every refusal but `abandon_conflict` and 503 writes nothing; those two leave the tenant `abandoned` with its domains claimed |
| `POST /tenants` | 409 `onboarding_abandoned`; 201 for a freed domain |
| `GET /tenants`, `GET …/{tenant}` | `abandoned` shown and filtered; `cleanup_pending` both ways |
| `PUT …/{tenant}/state` | 409 on `abandoned` |

## 9. Options rejected

| Option | Why |
|---|---|
| Delete the tenant row and everything under it | The old key derives the same tenant id, so a retry would recreate it. It also needs delete rights on about ten tables, which is D23's design. |
| Return the tenant to the start, keeping its id | The fixed request key and the corrected details conflict, and Keycloak leftovers would be adopted. |
| Let a corrected request overwrite the old one | Breaks the request key's promise: one key, one request. |
| Free the domain first | The next setup passes our check, then Keycloak refuses the domain. |
| Wait for the lock | Holds the operator's call open for as long as a setup runs. |
| Make the running setup stop | It must be signalled between Keycloak calls. Refusing the cancel needs nothing new. |
| A Temporal workflow for cleanup | Durable retry for something an operator does rarely. Running the command again is enough. |
| Cancel stale setups automatically | Deletes accounts without a person deciding. |

## 10. Risks accepted

| # | Residual | Owner | Revisit when |
|---|---|---|---|
| R1 | Leftover rows stay, including the invited admin's email in `pending_invite` and seeded data. | Solution Architect | D23 is designed, or a person asks for erasure |
| R2 | The audit-sealing job keeps running for a cancelled tenant. | Technical Lead | Cancelled tenants become common |
| R3 | A cancel cannot be undone. The operator sets the customer up again. | CTO | A wrong cancel happens |
| R4 | Section 4's gap: a late organization holds a domain until the cancel is repeated. | Technical Lead | It is seen once |

## 11. Not verified

| # | Assumption | Check |
|---|---|---|
| V1 | Keycloak 26.8.1 `GET /users?idpAlias=` returns every account linked to an IdP | Spike (TA). If not, use organization members only |
| V2 | Deleting an organization frees its domain at once, and may delete its members itself | Spike (TA). If it deletes members, 2b still runs first, so D7's check is unaffected |
| V3 | Disabling an IdP stops a sign-in already halfway through | Spike (TA). If not, list accounts again after 2d |
| V4 | The onboarding account's roles cover every call in step 2 | Spike (TA) |

## 12. Open questions

| # | Question | Who | Recommendation |
|---|---|---|---|
| Q1 | When does it ship? | TL | After S67: it uses S63's trigger and S67's reason fields |
| Q2 | Is an operator-supplied tenant id acceptable under ADR-001-E3? (section 7, I2) | Security & Multi-Tenancy Reviewer | Yes: ADR-016 D4 already does it |

No question needs the human.

## Competitive Gate (ADR-008)

N/A. Operator tooling; nothing tenants use changes.
