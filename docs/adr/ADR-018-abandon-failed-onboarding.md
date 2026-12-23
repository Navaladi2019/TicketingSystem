---
type: adr
id: ADR-018
title: "How the operator cancels a customer setup that failed halfway"
status: ACCEPTED
date: 2026-12-11
issue: TICK-1486
rfc: RFC-040 rev 1 (docs/adr/ADR-018/rfc/RFC-040-abandon-failed-onboarding.md)
supersedes: none
amends: "ADR-016 D2, D3 and D4; ADR-004-A3 A3-11; ADR-001-E3's condition (D11)"
---

# ADR-018: Cancelling a failed customer setup

**Status: ACCEPTED, 2026-12-11**, by the Solution Architect. Round 1: the Technical Architect, the Security & Multi-Tenancy Reviewer and the Postgres & Data Modeling Specialist each returned CHANGES, four blocking items in all. All were accepted. Re-check: the Technical Architect and Postgres approved; Security still objected to one check (D6, check 4), and the **CTO ruled it resolved** on the Technical Architect's [spike](ADR-018/spikes/keycloak/rfc040-recheck-spikes.txt.md).

> **Corrected by [erratum E1](ADR-018-E1-organization-search-by-name-and-domain.md)** (ACCEPTED, 2026-12-23). Steps 0, 2a and 2g: Keycloak's search matches an organization's name or domain, never its alias. Adds R7.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001 I1–I9 instead. Touched: I1, I2 (D11), I3 (D9) and I7 (D4). The others are unchanged.

**What changes:** our own staff get one command that cancels a customer setup that failed halfway.
**Why:** a failed setup keeps the customer's email domain reserved. If the details were wrong, nobody can set that customer up again without editing the database by hand.
**What you'll see when it's done:** you cancel the failed setup, then set the same customer up again with the same email domain, and it works. Cancelling a customer who is already live is refused.

**Codes used below:**
- **Tenant** = one customer. **Operator** = a member of our team who runs the platform. **Request key** = the `Idempotency-Key` header sent with a setup request; repeating it resumes the same setup; its **request hash** (`onboarding_request_hash`) detects a changed body. **The admin** = the customer's first administrator, whom setup invites.
- **Setup's lock** = a PostgreSQL advisory lock, one per tenant, that lets one setup run at a time. Setup holds it in a transaction left open on its own database connection, so **losing that connection loses the lock** while the setup keeps running. Each running setup also takes one of a fixed number of **connection slots**.
- **`app.tenant_id`** = the database setting, set by our code for each transaction, that tells row-level security which tenant's rows to show.
- **States:** `provisioning` = setup not finished. `active` = live. `suspended` = switched off (ADR-016, not built yet). `abandoned` = setup cancelled (new).
- **Keycloak** = our login server. For each tenant it holds an **organization**, an **IdP** (the link to the customer's own login), **groups** under `/t/<tenant id>`, and the **accounts** of people who signed in. **Binding** = our database row tying a tenant to its organization. **Group sync** = the job that copies accounts into our database.
- **`nava-onboard`** = the process that serves operators; **`nava_onboard`** = its database role; **`nava-core`** = the API customers use; **`nava-operator`** = the operators' command-line tool. **Audit sealing** = the recurring job that makes a tenant's own audit log tamper-evident. **`Begin`, `CreateTenantOrg`, `Bind`, `Activate`** = setup's steps in `internal/onboard`, in that order. **RLS** = row-level security: PostgreSQL itself hides other tenants' rows. **Catalogue gate** = the check, after every migration, that the database's roles and policies are as listed.
- **ADR-016** = how staff list and suspend tenants; its stories are **S63** (list) and **S67** (suspend). **ADR-004-A3** = the operator audit log; **A3-11** lists the tables it watches. **ADR-001-E3** = what `nava_onboard` may read. **I1** tenants kept apart, **I2** the tenant comes from a verified source, **I3** least privilege, **I7** nothing happens twice. **D23** (TICK-38) = the future design for deleting a live tenant. **AR-…** = rows in the [accepted-risks register](../security/accepted-risks.md): **AR-036** = a failed setup cannot be removed; **AR-037** = another customer's login can take an email address first. **CI-…** = acceptance tests.

## Decision

| # | Decision |
|---|---|
| **D1 · state** | `tenants` gains a final state, `abandoned`. ADR-016 D3's trigger also allows `provisioning→abandoned`, and nothing out of it. The tenant row is kept: it stops an old request, or one still running, from reviving the setup. Only tenants that never became `active`; a live one is D23's. |
| **D2 · route** | `POST /api/v1/operator/tenants/{tenant}/abandon`, body `{confirm_domain, reason_code, reference?}`. The tenant id in the path is the only way to name a tenant. `reason_code`: `wrong_details`, `customer_withdrew`, `duplicate`, `other`; `reference` as in ADR-016 D4. No `If-Match` or `Idempotency-Key`: repeating is safe. Command: `nava-operator tenant abandon <id>`. |
| **D3 · confirm** | `confirm_domain` must be one of the tenant's domains, checked only while it is `provisioning`. |
| **D4 · steps** | The steps below, every time, in that order. To retry a half-finished cancel, run it again. |
| **D5 · old key** | The old request key gets **409 `onboarding_abandoned`**, whatever the body: `Begin` checks the state before `onboarding_request_hash`. The corrected request uses a new key and becomes a new tenant. |
| **D6 · race** | The cancel takes setup's per-tenant lock without waiting. Lock busy: 409 `tenant_busy`. No free connection slot: 503 `retry_later`. If a setup loses its lock and both still meet, whichever commits first wins. Setup gains the checks below. |
| **D7 · accounts** | A cancel deletes an account only under the rule below, checked again just before each delete. |
| **D8 · audit** | Two `platform_audit_log` entries by the operator, each in the transaction it records: `state_change` with the reason, then `update` listing the freed domains. A repeat that deletes a leftover binding adds one `update`; one that changes nothing adds none. Keycloak deletions are logged: tenant id and counts, no emails. |
| **D9 · database** | One migration after ADR-016's, for `nava_onboard`, own tenant only: UPDATE `provisioning→abandoned`; domains deleted only when `abandoned` (today: `provisioning`); bindings deleted only when `abandoned`, with SELECT on `tenant_id`. The audit check also fires when a binding is deleted (amends A3-11). The catalogue gate pins **the trigger function's text**: RLS does not back it up. A row may be updated if it passes the "before" test of any update policy and the "after" test of any other, so suspend's "before" (`active`) plus cancel's "after" (`abandoned`) would let a live tenant be cancelled. `lock_timeout = '5s'`. Roll forward only. |
| **D10 · list** | ADR-016's list shows and filters `abandoned`, and adds `cleanup_pending`: the tenant is `abandoned` and still has domains. ADR-016 D4's `PUT …/state` on one is 409. |
| **D11 · ADR-001-E3** | Its condition, that a caller never chooses `app.tenant_id`, becomes: **only an operator route may take the tenant id from its request, after the operator token is verified.** It parses the id once, and uses that value for the database and for Keycloak names. `POST /tenants` still derives its id on the server. No route reachable by a tenant may do this. |

### Steps (D4)

| Step | What happens |
|---|---|
| **0** | While `provisioning`: 2a's checks, changing nothing. A conflict here leaves the setup resumable. |
| **1** | Database: mark `abandoned` and delete the binding. A repeat deletes any late binding. Keycloak is changed only after this commits. |
| **2a** | Keycloak: find the organization: search for the exact text `t-<tenant id>`, then for each email domain the tenant still owns. Only one whose **alias** is exactly `t-<tenant id>` is the tenant's; one holding the domain under another alias is left alone ([E1](ADR-018-E1-organization-search-by-name-and-domain.md)). Disable the IdP, then check it is linked to no other organization, and that every account linked to it, and every organization member, passes D7. |
| **2b** | Delete those accounts until none are listed. Read every page first; Keycloak returns 100 by default. |
| **2c–2e** | Delete the organization, then the IdP, then the group. |
| **2f** | Wait 1 second. Search accounts by each email domain the tenant **still owns**, and delete those that pass D7. |
| **2g** | Confirm all are gone: 2a's searches return no organization with the tenant's alias, and Keycloak's own "not found" for the IdP and group. A proxy's 404 does not count. |
| **3** | Database: free the domains. Last, so a domain is never offered while Keycloak still holds it. |

Something already missing is not an error. A failure before step 1 changes nothing. After it, the answer is 503 `abandon_incomplete`, or 409 `abandon_conflict` from 2a.

### The account rule (D7)

Delete an account only if **one proof** holds and it has **no tie elsewhere**:

| | Requires |
|---|---|
| **Proof 1: signed in** | It has an IdP link, and every link is to this tenant's IdP |
| **Proof 2: stopped halfway** | No IdP link; its email is in a domain the tenant still owns, matched exactly; created after the tenant's row |
| **No tie elsewhere** | Not a service account; no credential; no role but the default; no group outside `/t/<tenant id>`; no other organization |

If it fails: an account linked to the IdP, or a member of the organization, stops the cancel with 409 `abandon_conflict`, and the log names its Keycloak id. An operator removes the tie in Keycloak's admin console (takes the account out of the organization, or of the other group), then repeats the cancel. One found only by its domain is left alone and counted in the log. Refuse an empty IdP name: Keycloak would list every user.

**"Still owns" matters:** once freed, the domain can belong to the corrected tenant, and a repeat would delete its people.

### Checks added to setup (D6)

| When | Check | If it fails |
|---|---|---|
| Before finding or creating the organization | A query on the lock's own transaction succeeds, so the lock is still held | Stop; repeating resumes |
| In `CreateTenantOrg`, right after creating the organization | **Read it back: it holds every domain asked for** | `ErrDomainLinked`, through the existing rollback, which deletes it: 409 `domain_claimed` |
| In `Bind`'s transaction | `SELECT state FROM tenants WHERE id = $1 AND state = 'provisioning' FOR SHARE` | Stop. **Only if the tenant is `abandoned`**: 409 `onboarding_abandoned`, and delete the organization and IdP this run created. If `active`, another run is using them |
| Before inviting the admin ("check 4") | Keycloak's search by each domain returns this tenant's organization and no other | 409 `domain_claimed` |

**Why:** when two organizations are created for one domain at the same instant, Keycloak answers 201 to both but creates one **without its domain**. Sign-in would then offer only the cancelled tenant's IdP. A `domain_claimed` from Keycloak logs the alias of the organization holding the domain, which contains its tenant's id.

**Runbook**

| `domain_claimed`, and | Then |
|---|---|
| The log names a cancelled tenant (the usual case) | Cancel that tenant again, then repeat the setup with the **same** key |
| It comes back after that. The new setup crashed before the read-back, and each repeat reuses its organization, which has no domain | Cancel the new tenant too, then set up with a **new** key |

## Consequences

- **Order:** after S67 (it uses S63's trigger and S67's reason fields); the plan confirms it. Upgrade every `nava-onboard` before the first cancel: an old one would resume an abandoned tenant.
- **Keycloak:** no new permission. `notFoundError` in `admin.go` learns `Organization not found.`, which arrives in `errorMessage`.
- **Plan:** tests that delete bindings as superuser in `internal/tenancy/isolation` (`ci5_paths`, `role_paths`, `ci_e16`, `ci_e_hostapp`, `http`) must also write an audit entry. Some ignore the error today, so they would pass while leaving rows behind; make them check it. The runbook says not to set PostgreSQL's idle-transaction timeout for `nava_onboard`: the lock's transaction sits idle, so the timeout would end it.
- **Closes AR-036** when built.

## Acceptance tests

CI-1 to CI-11 are in [RFC-040 §8](ADR-018/rfc/RFC-040-abandon-failed-onboarding.md#8-acceptance-tests). Those that guard isolation: CI-1 (all 16 state pairs), CI-2 (only an abandoned tenant's own rows), CI-4 (a live neighbour is untouched), CI-5 (no account tied elsewhere is deleted) and CI-11 (a repeat never touches the corrected tenant's people).

**CI-8 forces an organization without its domain, both ways:** (a) the corrected setup's lacks it: rolled back, not `active`, and after the cancel is repeated the same key goes `active`; (b) it holds it: `active`. Also (a) with a crash before the read-back.

## API test scenarios

All paths start `/api/v1/operator`. Every row also tests 401 with no token, 403 with a tenant token, and 501 on `nava-core`.

| Operation | Scenarios |
|---|---|
| `POST /tenants/{tenant}/abandon` | 200; 200 repeat, writes nothing; 404; 409 `tenant_not_abandonable` (active, suspended), `tenant_busy`, `abandon_conflict`; 422 bad reason or reference, wrong domain, **another tenant's domain**; 503 `retry_later`, `abandon_incomplete`. Refusals write nothing, except `abandon_incomplete` and a conflict in step 2, which leave it `abandoned` with its domains claimed |
| `POST /tenants` | 409 `onboarding_abandoned`, same body and corrected; 409 `domain_claimed`; 201 for a freed domain |
| `GET /tenants`, `GET /tenants/{tenant}` | `abandoned` shown and filtered; `cleanup_pending` both ways |
| `PUT /tenants/{tenant}/state` | 409 on `abandoned` |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| R1 (`AR-TICK-1486-01`) | Personal data stays: the invited admin's email, and the name and email of anyone group sync copied. | Solution Architect | D23 is designed, or someone asks for erasure |
| R2 (`AR-TICK-1486-02`) | The audit-sealing job keeps running for a cancelled tenant. | Technical Lead | Cancelled tenants become common |
| R3 (`AR-TICK-1486-03`) | A cancel cannot be undone, and one operator can do it. | CTO | A wrong cancel happens |
| R4 (`AR-TICK-1486-04`) | A setup that lost its lock, then crashed, can leave an organization holding the domain. The next setup is refused until the cancel is repeated. | Technical Lead | It is seen once |
| R5 (`AR-TICK-1486-05`) | A sign-in stopped halfway may still leave an account (none in 160 tries), which blocks that person. A repeat can't find it once the domain is freed; staff delete it in Keycloak. | Technical Lead | It is seen once |
| R6 (AR-037) | An account another tenant's IdP created in this domain still blocks the admin. | Security & Multi-Tenancy Reviewer | AR-037 changes |
| R7 (`AR-TICK-1632-01`) | A renamed organization is missed on a repeat after the domains were freed, or if its IdP is gone and its domains were also removed in Keycloak ([E1](ADR-018-E1-organization-search-by-name-and-domain.md#known-limits)). | Solution Architect | It is seen once |

## Rejected options

| Option | Why |
|---|---|
| Delete the tenant row and everything under it | The old key gives the same tenant id, so a retry would recreate it. Needs delete rights on about ten tables: D23. |
| Let the corrected request overwrite the old one | Breaks "one key, one request", and adopts Keycloak leftovers. |
| Free the domain first | The next setup passes our check, then Keycloak refuses the domain. |
| Leave accounts in place | Their emails block the same people from the corrected setup (measured). |
| Wait for the lock, or stop the running setup | Refusing at once is enough. |
| A workflow, or cancelling automatically | Rare and manual. Automatic would delete accounts without a person deciding. |

**Dissent:** Security's re-check held that check 4 could miss a second organization holding the domain. The spike then showed only one can hold it, and the CTO ruled the objection resolved.

## Competitive Gate (ADR-008)

**Result:** N/A. Operator tooling: no axis, limit, API, configuration surface or upgrade path that tenants use changes. Parity: I1–I9 unchanged.
