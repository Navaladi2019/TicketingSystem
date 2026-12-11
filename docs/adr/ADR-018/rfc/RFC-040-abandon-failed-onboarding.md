---
type: rfc
id: RFC-040
title: "How the operator cancels a customer setup that failed halfway"
status: "APPROVED (rev 1, with the CTO's ruling of 2026-12-11 folded in; recorded as ADR-018)"
date: 2026-12-11
issue: TICK-1486
amends: "ADR-016 D2, D3, D4; ADR-004-A3 A3-11; ADR-001-E3 (its condition, for operator routes)"
closes: AR-036
---

# RFC-040: Cancelling a failed customer setup

> **Invariants source.** The issue has no project, and the project description defines no invariants, so that check is **incomplete**. Checked against ADR-001 I1 to I9 instead (section 7).
>
> **Final text.** Rev 1 as approved, plus the Technical Architect's recovery fix and corrected wording (section 4, CI-8, sections 10, 11 and 13). The decision is [[ADR-018-abandon-failed-onboarding]].

**What changes:** our own staff get one command that cancels a customer setup that failed halfway.
**Why:** a failed setup keeps the customer's email domain reserved. If the details were wrong, nobody can set that customer up again without editing the database by hand.
**What you'll see when it's done:** you cancel the failed setup, then set the same customer up again with the same email domain, and it works. Cancelling a customer who is already live is refused.

**Codes used below:**
- **Tenant** = one customer. **Operator** = a member of our team who runs the platform. **Request key** = the `Idempotency-Key` header sent with a setup request, so that repeating it resumes the same setup.
- **States:** `provisioning` = setup not finished. `active` = live. `suspended` = switched off (added by ADR-016, not built yet). `abandoned` = setup cancelled (new here).
- **Keycloak** = our login server. For each tenant it holds an **organization**, an **IdP** (the link to the customer's own login), **groups** under `/t/<tenant id>`, and the **accounts** of people who signed in. **Binding** = our database row tying a tenant to its organization. **Group sync** = the job that copies accounts from Keycloak into our database.
- **`nava-onboard`** = the process that serves operators; **`nava_onboard`** = its database role. **RLS** = row-level security: PostgreSQL itself hides other tenants' rows.
- **ADR-016** = how staff list and suspend tenants. Its stories are **S63** (list) and **S67** (suspend), neither built yet. **ADR-004-A3** = the operator audit log. **AR-036** = the accepted risk this closes. **D23** (TICK-38) = the future design for deleting a live tenant.
- **TA**, **TL** = the Technical Architect and the Technical Lead. **B1**, **S1**, **S2**, **P1** = the four blocking review findings, answered in section 13. Other **N**, **S** and **P** numbers are the non-blocking ones.

## 1. Summary

- **Cancelling marks the tenant `abandoned`, permanently. It does not delete the tenant row.** The row is what stops an old request, or one still running, from bringing the setup back.
- **The order is: mark it, clean up Keycloak, free the domain.** The domain goes last, so it is never offered while Keycloak would still refuse it.
- **To retry a half-finished cancel, run it again.** Every step can be repeated.
- **Race:** while a setup is running, a cancel is refused at once. If both still meet, the database picks one winner, and the setup now checks for that (section 4).
- **Main trade-off:** the cancelled tenant's leftover rows, including the invited admin's email address, stay until D23 is built.
- **Also deleted:** the accounts of anyone who signed in during the failed setup, because they would block those people from the corrected one. One rule decides which (D7). An account that fails it is never deleted.

## 2. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1 · state** | `tenants` gains a final state, `abandoned`. ADR-016 D3's trigger allows one more move, `provisioning→abandoned`, and none out of it. | `active→abandoned` fails with `42501` for every role, unless a superuser turns triggers off. |
| **D2 · route** | `POST /api/v1/operator/tenants/{tenant}/abandon`, with `{confirm_domain, reason_code, reference?}`. The **tenant id in the path** is the only way to name a tenant; it is parsed once, and that value is used for both the database and the Keycloak names. `POST /tenants` still derives its id on the server. `reason_code`: `wrong_details`, `customer_withdrew`, `duplicate`, `other`. `reference` is as in ADR-016 D4. No `If-Match` or `Idempotency-Key`: repeating it is safe, and there is one possible starting state. Command: `nava-operator tenant abandon <id>`. | Moving operators to their own realm changes their ids, so the old request key no longer finds the tenant. Not ADR-016's `PUT …/state`: that is one database write, while this also calls Keycloak and can half-finish. |
| **D3 · confirm** | `confirm_domain` must be one of the tenant's domains. Checked only while the tenant is `provisioning`. | Catches a wrong id. A repeat has no domain left to match. |
| **D4 · steps** | The steps in section 3, every time, in that order. Keycloak is changed only after `abandoned` has committed; step 0 only reads. | No Keycloak object of a tenant that could still go live is ever deleted. |
| **D5 · old key** | The same operator and key now get **409 `onboarding_abandoned`**, "Use a new key". `Begin` checks this **before** it compares `onboarding_request_hash`, so any body gets that answer. The corrected request uses a new key and becomes a new tenant. | Without this check, today's `Begin` treats any state but `active` as "resume" and would recreate the organization. |
| **D6 · race** | The cancel takes the setup's per-tenant lock **without waiting**. Lock busy: 409 `tenant_busy`. No free connection slot: 503 `retry_later`. Either way nothing changed. See section 4. | A cancel never runs alongside a healthy setup. |
| **D7 · accounts** | **One rule:** delete an account only if one of two proofs shows it came from this setup **and** nothing ties it to anything else. The rule is below the table. It runs on every account, again just before each delete. | An account left behind holds its email address, and Keycloak refuses to create a second one, so the corrected setup's admin could not sign in. Deleting on anything less than proof could remove a live customer's user. |
| **D8 · audit** | Two `platform_audit_log` entries, each in the same transaction as the change it records, by the **operator** (`OperatorActor`, source `system`): `state_change` with the reason and reference, then `update` listing the freed domains. A repeat that deletes a leftover binding writes one `update` entry too. Keycloak deletions, and accounts left alone, are logged (tenant id and counts, no emails). | Today's `ReleaseDomains` records the wrong actor (`onboarding`) and no domains. |
| **D9 · database** | Section 5. `ReleaseDomains` is reused, but only for an `abandoned` tenant. | Today's rule frees domains while `provisioning`, so a retry could resume a tenant that owns no domain. |
| **D10 · list** | `GET …/tenants` shows `abandoned` tenants and can filter on them. Its rows gain `cleanup_pending`: true when the tenant is `abandoned` and still has domains. `PUT …/state` on one is 409, as for `provisioning`. | The operator sees which cancels need repeating. |

**Scope:** only tenants that never became `active`. Removing a live tenant stays with D23.

### The account rule (D7)

| | The account is deleted only if |
|---|---|
| **Proof 1: signed in** | It has an IdP link, and every link is to this tenant's IdP |
| **Proof 2: stopped halfway** | It has no IdP link; its email is in one of this tenant's domains, matched exactly; **the tenant still owns that domain**; and it was created after the tenant's row |
| **And no ties** (both proofs) | It is not a service account and has no credential of any kind, no role but the realm's default, no group outside `/t/<tenant id>`, and no organization but this tenant's |

| Where the account was found | If it fails the rule |
|---|---|
| Linked to this tenant's IdP, or a member of its organization | **Stop:** 409 `abandon_conflict`; that account is not deleted. A person removes the tie in Keycloak, then repeats the cancel |
| Only by email domain | **Leave it**, log the count, carry on. It may belong to someone else |

- **Why "still owns that domain":** once freed, a domain can belong to the corrected tenant, whose people were also created after the cancelled tenant's row. A repeat must not search it, or it could delete them.
- **What proof 2 rests on:** a domain has one owner in our database. At worst it deletes an empty account, caught mid sign-in through another tenant's IdP. That person signs in again.
- **Empty IdP name:** refuse before calling Keycloak, which would otherwise list every user. Read every page of a list before deleting anything; Keycloak returns 100 by default.

## 3. Steps

```mermaid
flowchart TD
  L{"Lock free?"} -->|no| B["409 tenant_busy"]
  L -->|yes| S{"State?"}
  S -->|"active or suspended"| R["409 tenant_not_abandonable"]
  S -->|"no such tenant"| N["404"]
  S -->|"provisioning"| P{"0. Keycloak check, read-only"}
  P -->|"fails the account rule"| C0["409 abandon_conflict, nothing changed"]
  P -->|"Keycloak unreachable"| U["503 retry_later, nothing changed"]
  P -->|ok| T1["1. Database: mark abandoned, delete binding, audit"]
  S -->|"abandoned (a repeat)"| T2["1. Database: delete binding and audit, if one is there"]
  T1 --> K["2. Keycloak: disable IdP, check again, delete"]
  T2 --> K
  K -->|"check fails"| C1["409 abandon_conflict, still abandoned"]
  K -->|"any call fails"| F["503 abandon_incomplete: run it again"]
  K --> D["3. Database: free domains, audit"]
  D --> OK["200"]
```

| Step | What goes | Detail |
|---|---|---|
| **0** | Nothing | Run 2a's check without changing anything, so a conflict is found while the setup can still be resumed. |
| **1** | Binding | One transaction with the state change. Group sync lists tenants by binding, so it stops visiting this one. |
| **2a** | Nothing | Find the organization by exact alias `t-<tenant id>`. **Disable the IdP first**, so nobody new starts a sign-in. Then check: the IdP is linked to no other organization, and every linked account and member passes D7. |
| **2b** | Accounts | Those linked to the IdP, plus the organization's members. Deleting the organization does not delete its members (measured). Repeat until none are listed. |
| **2c** | Organization | By id. This frees the domain in Keycloak at once (measured). |
| **2d** | IdP | After the accounts: deleting it first would erase the links used to find them. |
| **2e** | Group `/t/<tenant id>` | Its subgroups go with it. |
| **2f** | Accounts stopped halfway | Wait 1 second, then search by each email domain the tenant still owns, and apply D7. |
| **2g** | Nothing | Read everything again. "Gone" means an empty alias search for the organization, and Keycloak's own "not found" for the IdP and group; a proxy's 404 does not count (TICK-1113). |
| **3** | Domains | Only after 2g. Remaining domain rows therefore mean "not finished". |

**Already-missing objects are not errors.** This also covers the setup stuck on `onboarding_conflict` (TICK-242): names come from the tenant id, not from the stored binding.

**Kept:** the `tenants` row, seeded types and access rules, groups, people group sync already copied, the audit chain and the pending invite. No one can reach them: the API accepts only `active` tenants.

## 4. Race: cancel against a running setup

| Situation | What happens | Winner |
|---|---|---|
| Setup is running | Cancel: 409 `tenant_busy`, nothing changed | Setup. If it fails, cancel again; if it finishes, the tenant is live and cancel answers 409 `tenant_not_abandonable` |
| Cancel is running, a retry arrives | The retry waits for the lock, then gets 409 `onboarding_abandoned` | Cancel |
| Two cancels | The second gets 409 `tenant_busy` | The first |
| The setup's database connection drops, so it loses the lock but keeps running | Both want to change the same `tenants` row from `provisioning`. PostgreSQL lets one through; the other changes no row | **Whichever commits first.** If cancel wins, the setup can never go live. If setup wins, the cancel stops before Keycloak |

### Checks added to the setup

The last row is the only one that can leave something behind. Setup gains four checks, and one read inside `CreateTenantOrg`:

| When | Check | If it fails |
|---|---|---|
| **1. Before it looks for or creates the organization** | It still holds the lock: a query on the lock's own transaction succeeds | Stop, like any failed setup; repeating it resumes |
| **2. In `Bind`'s insert transaction** | `SELECT state FROM tenants WHERE id = $1 AND state = 'provisioning' FOR SHARE`. The row lock makes the cancel wait, so a binding can no longer commit behind it | Stop: 409 `onboarding_abandoned` if the tenant is `abandoned`; otherwise like any failed setup |
| **3. After check 2 fails** | Read the state. **Only if it is `abandoned`**, delete the organization and IdP **this run created**. If it is `active`, another run finished this setup and they are in use | Delete nothing |
| **In `CreateTenantOrg`, right after creating the organization** | Read it back: it holds every domain asked for | Return `ErrDomainLinked` through the existing rollback, which deletes the organization: 409 `domain_claimed`. No IdP exists yet, so no one can have signed in |
| **4. Before inviting the admin, so before `Activate`** | For each domain, Keycloak's organization search by domain returns this tenant's organization and no other | Stop with 409 `domain_claimed` |

Every `domain_claimed` that comes from Keycloak logs the alias of the organization holding the domain. The alias contains the cancelled tenant's id.

**Why check 4:** Keycloak lets only one organization hold a domain (a unique constraint). But when two are created for it at the same instant, **both requests answer 201 and one organization is created without its domain**. Sign-in offers only the one that holds it. If that is the cancelled tenant's, the corrected customer's people are locked out. No data opens.

The domain search shows the one that holds the domain, and that never changed in testing. So check 4 stops a setup whose organization lacks its domain, and lets the holder through.

**What the operator does when a setup is stopped with `domain_claimed`:**

| Case | Then |
|---|---|
| Normally: the read-back rolled the organization back, or Keycloak refused to create it | Cancel again the tenant named in the log, then repeat the setup with the **same** key |
| The setup crashed after creating the organization, before reading it back. Every retry adopts that organization and check 4 stops it | Cancel **both** tenants, then start again with a **new** key |

**The gap that remains:** a setup that dies between creating an organization and check 3 leaves it behind. Nothing goes live wrongly: the next setup for that domain is refused, as above.

## 5. Database changes

One migration, after ADR-016's (TICK-1489). All policies are `TO nava_onboard`, and "own tenant" means `app.tenant_id`.

| Object | Change |
|---|---|
| `tenants_state_check`, ADR-016's trigger | Add `abandoned`; add `provisioning→abandoned` |
| `tenants_abandon` (new policy) | UPDATE, own tenant, from `provisioning` to `abandoned` |
| `email_domain_release` | Own tenant, state `abandoned` (was `provisioning`) |
| `binding_release`, `binding_onboard_select` (new) | DELETE: own tenant and `abandoned`. SELECT: own tenant, column `tenant_id` only |
| Grants | `tenant_identity_binding`: DELETE, SELECT `(tenant_id)` |
| Audit | `tenant_identity_binding`'s commit check also fires on DELETE (amends A3-11), so every binding delete writes an entry (D8) |

The catalogue gate also pins **the trigger function's text**, not only that it is enabled: it is the only guard on `active→abandoned` (section 6). The migration sets `lock_timeout = '5s'`, since `CREATE POLICY` briefly blocks reads. No new index.

Catalogue pins, `db/grants.yaml`, `db/audited-tables.yaml` and the isolation registry change with it. Roll forward only.

**Roll out** to every `nava-onboard` before the first cancel: an old one would resume an abandoned tenant (D5).

**Code:** `Store` gains `TryLock`, `Abandon`, a lock handle that can report whether it is still held, and the reworked `ReleaseDomains`, which uses `DELETE … RETURNING domain`; the identity port gains `RemoveTenant(ctx, tenantID)`, implemented in `internal/identity/keycloak` with the onboarding account, and a lookup of organizations by domain. `notFoundError` in `admin.go` learns the organization route, whose text `Organization not found.` arrives in `errorMessage`. No new Keycloak permission: it already holds `manage-realm`, `manage-identity-providers` and `manage-users`.

## 6. Why a live tenant, or another tenant's domain, cannot be touched

| Layer | What it stops | Proven by |
|---|---|---|
| Trigger (D1) | Any live tenant becoming `abandoned`. **Row-level security does not back this up:** PostgreSQL combines the "from" of one update policy with the "to" of another | CI-1, and the pinned function text |
| RLS | Deleting a domain or binding of a tenant that is not `abandoned`, or of any other tenant. `app.tenant_id` is set from the path, so this layer assumes an authenticated operator | CI-2 |
| Order (D4) | A Keycloak delete before the state commits | CI-3 |
| Names from the id | The organization, IdP and groups are found by the tenant's own UUID, never by domain or by anything in the request body. Only step 2f searches accounts by domain, under the account rule | CI-4 |
| Account rule (D7) | Deleting a person not proven to belong only to this tenant | CI-5, CI-11 |

## 7. Invariants (ADR-001)

| # | Effect |
|---|---|
| I1 tenants apart | Holds: section 6. No policy reads across tenants. |
| I2 tenant from a verified source | The operator supplies the tenant id, as in ADR-016 D4. ADR-001-E3 let `nava_onboard` read its own row on the condition that the caller cannot choose the tenant. Security accepted operator routes as an exception; **the ADR amends that condition**. |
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
| CI-5 | 409 `abandon_conflict` and nothing deleted, for an account linked to this IdP or added to the organization that also has: another tenant's group or organization, a second IdP link, a credential, a role, or is a service account; and for a **member added by hand with no link**. Found by domain only: left alone, including one another tenant's IdP created | Deleting a shared account |
| CI-6 | Stop setup after each of its steps, cancel, set up again with the same domain, a new key and the same admin: active, and the admin signs in. Also once with the admin signed in during the failed setup, and once with **an account with no link and no organization** | Any leftover that blocks the customer |
| CI-7 | Fail the cancel at each Keycloak call: 503, domains still claimed. Repeat: 200 | A domain freed too soon, a cancel that cannot resume |
| CI-8 | Each row of section 4. The binding insert overlapping the cancel: no binding survives. Check 3 with the tenant `active`: nothing deleted. **An organization without its domain, forcing both outcomes:** (a) the corrected setup's organization lacks the domain: it is rolled back and not `active`; after the cancel is repeated, the same key goes `active`; (b) it holds the domain: it goes `active`. Also (a) with a crash before the read-back: check 4 stops every retry; cancelling both tenants and a new key goes `active` | Two winners, a repeat that fails, a locked-out customer |
| CI-9 | The old key, with the same body and a corrected one: 409 `onboarding_abandoned`, no Keycloak call | Reviving a cancelled setup |
| CI-10 | Audit: two entries, the operator as actor, freed domains listed. A repeat that changes nothing adds none; one that deletes a binding adds one | Missing or false records |
| CI-11 | Cancel A, set the same domain up as B with people signed in, repeat the cancel of A: B is unchanged | A repeat deleting the corrected tenant's people |

**API test scenarios** (each also: 401 no token; 403 tenant token; 501 on `nava-core`)

| Operation | Scenarios |
|---|---|
| `POST …/{tenant}/abandon` | 200; 200 repeat, writes nothing; 404; 409 `tenant_not_abandonable` for active and for suspended; 409 `tenant_busy`; 409 `abandon_conflict`; 422 bad reason or reference, wrong domain, **another tenant's domain**; 503 `retry_later`; 503 `abandon_incomplete`. Every refusal writes nothing, with two exceptions that leave the tenant `abandoned` and its domains claimed: `abandon_incomplete`, and an `abandon_conflict` found in step 2 |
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
| R1 | Personal data stays: the invited admin's email in `pending_invite`, and the name and email in `principals` of anyone group sync already copied. Seeded data stays too. | Solution Architect | D23 is designed, or a person asks for erasure |
| R2 | The audit-sealing job keeps running for a cancelled tenant. | Technical Lead | Cancelled tenants become common |
| R3 | A cancel cannot be undone. The operator sets the customer up again. | CTO | A wrong cancel happens |
| R4 | Section 4's gap: a late organization holds a domain, refusing the next setup, until the cancel is repeated. | Technical Lead | It is seen once |
| R5 | A sign-in stopped halfway could still leave an account after 2f. The tests found none in 160 tries. In the last 120, step 2b caught every account, so 2f's 1-second wait was not exercised; the original fault was 2 in 80. Once the domain is freed, a repeat no longer looks for it; staff delete it in Keycloak by hand. | Technical Lead | It is seen once |
| R6 | An account another tenant's IdP created in this domain still blocks the admin (already accepted as AR-037). | Security & Multi-Tenancy Reviewer | AR-037 changes |

## 11. Evidence, and what is still untested

| # | Assumption | Result |
|---|---|---|
| V1 | Keycloak lists every account linked to an IdP | **Confirmed**: 120 of 120, over several pages |
| V2 | Deleting an organization frees its domain at once | **Confirmed**: 50 of 50. Its members are not deleted |
| V3 | Disabling the IdP stops a half-done sign-in | **Partly refuted**: one that has created its account survives. D7's proof 2 and step 2f handle it |
| V4 | The onboarding account may make every call in step 2 | **Confirmed** for every call tried |
| Check 4 | Keycloak's domain search shows only the organization that holds the domain | **Confirmed**: 12 of 12 pairs, also after a Keycloak restart |
| Database | Trigger, policies, races | **Confirmed**: 16 state pairs; 500 activate-or-cancel races, always one winner; with `Bind`'s row lock, 0 of 500 leftover bindings |

**Still untested, for the implementer to prove first:**
- D7's "no credential, no role" search (CI-5);
- our own Go code, since every spike called Keycloak or PostgreSQL directly;
- more than one Keycloak node.

## 12. Left for the ADR and the plan

| Item | Where |
|---|---|
| Amend ADR-001-E3's condition for operator routes | ADR |
| P5: tests in `internal/tenancy/isolation` that delete bindings as superuser will now fail, some silently (`ci5_paths`, `role_paths`, `ci_e16`, `ci_e_hostapp`, `http`) | Plan |
| P6: a deployment with an idle-transaction timeout would make losing the lock routine | Runbook, in the plan |
| When it ships: I recommend after S67, since it uses S63's trigger and S67's reason fields | Plan (TL) |

No question needs the human.

## 13. Response, round 1

| Finding | Response | Where |
|---|---|---|
| **B1** (TA): a half-done sign-in leaves an account that blocks the admin | **Accepted.** Search by email domain, with Security's four conditions and one more: the tenant still owns the domain. | D7, 2f, CI-6, CI-11 |
| **S1** (Security): members deleted unchecked | **Accepted.** The same rule covers every account, checked again before each delete. A member with no proof stops the cancel. | D7, CI-5 |
| **S2** (Security): a repeat doesn't repair two organizations on one domain | **Accepted.** Check 4 stops the setup before the admin is invited. Round 1 measured it as two organizations sharing a domain; the re-check showed one of them lacks it. The CTO ruled S2 resolved, with the read-back in `CreateTenantOrg`. | Section 4, CI-8 |
| **P1** (Postgres): a leftover binding makes every repeat fail | **Accepted, both parts.** Check 2, and an audit entry on the repeat. | Section 4, D8, CI-8, CI-10 |
| N1 (TA): the setup cleans up after itself | Accepted, narrowed: only if the tenant is `abandoned`. "Not provisioning" also covers `active`, where it would delete a live customer's login. | Section 4, checks 1 and 3 |
| N2, N3, N4, N5, N6 (TA) | Accepted | 2a; D7; step 0; 2g and section 5; D6 |
| S3 and P4, S4, S5 and P2, P3, P7 | Accepted | R1; D7; section 6 and section 5; D1; section 5 |
| Security's condition on B1, and Q2 | Accepted | D7; D2, section 7 |
| P5, P6 (Postgres) | For the plan | Section 12 |

## Competitive Gate (ADR-008)

N/A. Operator tooling; nothing tenants use changes.
