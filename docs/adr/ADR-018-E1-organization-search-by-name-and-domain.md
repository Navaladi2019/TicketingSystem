---
type: adr-erratum
id: ADR-018-E1
title: "Erratum E1 to ADR-018: Keycloak's organization search matches name and domain, never the alias (steps 0, 2a, 2g)"
status: ACCEPTED
accepted: 2026-12-23 (Solution Architect verdict, TICK-1632, PR #1423)
date: 2026-12-23
issue: TICK-1632
rfc: none (corrects how two steps search; source is the Security & Multi-Tenancy Reviewer's finding on TICK-1523, PR #1422)
supersedes: none
amends: "[[ADR-018-abandon-failed-onboarding]] D4 steps 0, 2a and 2g, and its risks (adds R7); [[ADR-022-tenant-offboarding]] D9 step 3 and D11 (which reuse those steps, and now also look the organization up by its saved id)"
deciders: "Solution Architect (author, verdict); Technical Architect (round 1 APPROVE)"
---

# ADR-018 erratum E1: finding a tenant's Keycloak organization

**What changes:** when our staff cancel a failed customer setup, or later delete a customer, the clean-up also looks for the customer's entry in our login system by the customer's email domains (the part of an address after the @), not only by its name.
**Why:** if someone renamed that entry by hand, the old search could miss it. The clean-up could then report success while the entry still held the customer's email domain, and the customer's next setup would be refused.
**What you'll see when it's done:** cancelling a failed setup removes its login-system entry even if someone renamed it, and the same customer can then be set up again. Two rare exceptions are listed under "Known limits".
**Codes used below:**
- **Tenant** = one customer. **Keycloak** = our login server. For each tenant it holds an **organization** (the entry above, with a name, an alias, email domains and members), an **IdP** (the link to the customer's own login), a **group**, and the **accounts** of people who signed in. **Alias** = the organization's fixed identifier, `t-<tenant id>`.
- **[ADR-018](ADR-018-abandon-failed-onboarding.md)** = how staff cancel a failed setup. Its steps: **0** = check, changing nothing; **1** = mark the setup cancelled in our database; **2a** = find and check; **2b–2f** = delete; **2g** = confirm all is gone; **3** = **free the domains**, that is, delete the tenant's rows in our table `tenant_email_domain`, so a new setup may use them. **[ADR-022](ADR-022-tenant-offboarding.md)** = how a live tenant is deleted. Its **D9** lists the delete job's steps, of which step 3 is Keycloak, and **D11** is the Keycloak rule, which reuses 2a–2g.
- **R…** = rows in an ADR's risk table; **AR-…** = rows in the [accepted-risks register](../security/accepted-risks.md). **I1** = tenants are kept apart, **I7** = nothing happens twice ([ADR-001](ADR-001-platform-blueprint.md)). **PR #1422** (task TICK-1523) = the code for steps 0 and 2a–2g.

> **Status: ACCEPTED**, rev 1 (2026-12-23), by the Solution Architect. The Technical Architect approved in round 1.
>
> **Rev 1, from that critique.** Taken: deleting a live tenant also looks the organization up by its saved id (E1-5), and ADR-022 D9 says which step deletes which table. Not taken: a third known limit, for a domain re-added in other letter case (see "Evidence").
>
> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001 I1–I9: I1 holds because only an exact alias match is ever changed (E1-2), and I7 because a repeat runs the same searches and treats "already gone" as success. The others are unchanged.

## What was wrong

ADR-018 said to "find the organization by exact alias" (2a) and that "an empty alias search" proves it is gone (2g). Keycloak has no such search. In 26.8.1, `GET /organizations?search=<text>&exact=true` matches an organization's **name or domain, never its alias**.

The steps worked only because setup gives the organization the same text as name and alias. They failed when someone with Keycloak admin access had renamed it:

| The tenant's IdP | Result of the old search |
|---|---|
| Still linked to the renamed organization | The cancel stops with a conflict, because the IdP looks linked to someone else's organization. Safe, but an operator must sort it out in Keycloak's admin console |
| Already gone | **The cancel reports success. The domain is freed while the organization still holds it,** and Keycloak refuses the next setup. Reproduced on a real Keycloak |

No other tenant's data could be reached in either case, because the alias was always compared before anything was deleted.

## Correction

| # | Rule |
|---|---|
| **E1-1 · search** | Steps 0, 2a and 2g search with `exact=true` for the text `t-<tenant id>`, then for **each email domain the tenant still owns**. They read every page. |
| **E1-2 · match** | Only an organization whose **alias is exactly `t-<tenant id>`** is the tenant's. One that holds the domain under another alias is not: it is never changed or deleted, and does not count as "still there". The clean-up then finishes, and the next setup for that domain gets ADR-018's 409 `domain_claimed`, whose log names the alias of the organization holding it. |
| **E1-3 · gone** | In 2g, the organization is gone when none of these searches returns one with that alias. A failed search is an error, never "gone": the cancel answers 503 `abandon_incomplete`, the domains stay reserved, and the operator runs it again. The IdP and group checks are unchanged. |
| **E1-4 · domains last** | Domains are freed only after 2a–2g, searching by those domains, have succeeded. ADR-018 step 3 already says so; E1-1 now depends on it. |
| **E1-5 · deleting a live tenant** | ADR-022's job **first reads the organization by its saved id**: `GET /organizations/{id}`, with the `org_id` setup stored in `tenant_identity_binding` (the row that ties a tenant to its organization) for our Keycloak. If its alias is the tenant's, that is the organization. If the alias is another one, the job stops and names the id: our record is wrong, and a person must look. If there is no saved id, or Keycloak says "not found", it runs E1-1's searches with every domain in `tenant_email_domain`. Step 2g repeats both. The job deletes no row of either table until its Keycloak step has succeeded. |

E1-1 to E1-3 are what `findTenantOrgID` and its callers in `internal/identity/keycloak/removetenant.go` do (PR #1422, merged into story S75's branch). Two parts are not built yet: the cancel itself, which frees the domains (E1-4, the rest of S75), and ADR-022's job (E1-5, TICK-1610).

## Known limits

Both apply to cancelling a failed setup only. Deleting a live tenant finds a renamed organization by its saved id.

| # | A renamed organization is still missed when | Why that is accepted |
|---|---|---|
| L1 | A cancel is repeated after the domains were freed: there is no domain left to search by | They are freed only after a removal that searched by them succeeded (E1-4) |
| L2 | Its IdP is gone **and** someone also took the tenant's domains off the organization | It needs three manual changes by a Keycloak administrator: rename, remove the IdP, remove the domains. The organization no longer holds the domain, so the next setup works. The organization and its members stay in Keycloak, although the cancel says they are gone |

Recorded as ADR-018 R7 (`AR-TICK-1632-01`).

## Other code that searches this way

`FindTenantOrg` (resuming a setup) and `TenantOrgID` (creating an integration account, the sign-in a customer's own software uses) also search only by the text `t-<tenant id>`, and compare the alias. They need no change: for a renamed organization they find nothing, and the operation is then refused, not wrongly completed. Resuming gets "already exists" if the IdP is there, or Keycloak's refusal of a domain already in use; the integration account gets "not found".

## Options considered

| Option | Verdict |
|---|---|
| **Search by name, then by each owned domain; compare the alias** | **Chosen.** One more read per domain. The domain is what a leftover organization would block, so it is the right thing to look for. |
| Search by name only, as before | Rejected. Reports success with the domain still held. |
| Treat any organization holding the domain as the tenant's | Rejected. It could delete another tenant's organization (I1). |
| List every organization and compare aliases | Rejected. It closes L1 and L2, but reads every tenant's organization on each cancel, and the cost grows with the number of customers. |
| Look up the organization id saved in our database | **Chosen for ADR-022 only** (Technical Architect's proposal). Its report tells a customer their data was erased, so it must not be wrong about the organization's members. One more read. Not possible for ADR-018: a setup that failed early never saved the id, and step 1 deletes it. |

## Evidence

From PR #1422 (TICK-1523), as reported there; the live tests ran on Keycloak 26.8.1.

| Test | Before the fix | After |
|---|---|---|
| Live: organization renamed, IdP already gone | Reported success; organization and account left behind | Both removed |
| Unit: renamed organization still there at 2g | Reported success | Error |
| Unit: organization renamed, with and without its IdP | Not removed | Removed |
| Live and unit: domain held under another alias | Left unchanged | Left unchanged |

The unit tests' stand-in for Keycloak used to match on alias, which the real one never does, so no unit test could catch this. It now matches name and domain only.

That the alias is fixed was read in Keycloak 26.8.1's source, not tested: `OrganizationAdapter.setAlias` refuses any change with "Cannot change the alias". E1-2 rests on this.

**Letter case is not a gap.** Keycloak's exact search does match case, but the same source trims and lowercases every domain before storing it (`OrganizationDomainModel`'s constructor), and our table allows lowercase only. A domain re-added as `Example.com` is stored as `example.com`, and the search finds it.

## Consequences

- **No new code** beyond PR #1422. No API, database or permission change.
- **TICK-1610** (ADR-022's delete job) carries E1-1 to E1-5 and tests with a renamed organization.
- **Handbook:** the ADR-018 and ADR-022 pages need a line on this erratum (Technical Lead).

## Competitive Gate (ADR-008)

The check that a decision does not leave us behind competitors ([ADR-008](ADR-008-competitive-gate.md)).

**Result:** N/A. It corrects an internal clean-up step; nothing a customer can compare changes.
