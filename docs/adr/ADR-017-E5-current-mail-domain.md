---
type: adr-erratum
id: ADR-017-E5
title: "Erratum E5 to ADR-017: company sign-in keeps a person's saved email address up to date, so switches act on the domain they use now, and switching a connection off is never refused because its issuer is shared"
status: ACCEPTED
date: 2026-12-27
issue: TICK-1836
rfc: none (corrects docs/adr/ADR-017/rfc/RFC-039-outside-users.md)
supersedes: none
amends: "[[ADR-017-outside-users]] D4, D13 and Annex; [[ADR-017-E3-company-sign-in-steps]] E3-4 step 4, E3-8; RFC-039 §3 (grants), §8 (edge case \"Email changed\")"
source: "The whole-story security review of S71 (PR #1503), AR-TICK-1506-01, 2026-12-26"
---

# ADR-017 erratum E5: the mail domain a person uses now

**Status: ACCEPTED** on 2026-12-27 by the Solution Architect. The Technical Architect found nothing blocking. The Security & Multi-Tenancy Reviewer asked for three changes and approves with them in; all are. No dissent.

> **Invariants source.** The project description is empty, so the check against the project is incomplete. Checked against [[ADR-001-platform-blueprint]] §1, I1 to I9: none changes.

## In plain words

- **What changes:** each time someone signs in through their company, we save the email address the company gives us, in place of the one we had. Until now we kept the first one for good. A second, smaller fix: whoever runs the installation can switch off a link to a company's sign-in system even if we have since listed that system as one that serves many organisations, as Google's does.
- **Why:** an organisation can cut off everyone at an email domain (the part after the @). We looked at the domain from a person's first sign-in, so someone whose address had changed could stay signed in for up to 8 hours after their new domain was cut off. They could also be locked out because of a domain they no longer use. The second fix is about a safety check: we refuse a link that would let strangers in through a system many organisations share. It also ran when someone only wanted to switch the link off, which would have been refused.
- **What you'll see when it's done:** Ana first signed in as `ana@old.com` and now signs in as `ana@new.com`. Cut off `new.com`, and her next click signs her out. Cut off `old.com`, and nothing happens to her.
- **Codes used below:** D-numbers and RR-numbers are those of [[ADR-017-outside-users]]: D3 = identities are never linked by email, D4 = what the sign-in service may touch, D11 = company sign-in, D13 = the customer company and its off switch, RR1 = the accepted risk that someone who leaves a company keeps access for up to 8 hours if only that company's system knows, RR5 = the risk of a compromised sign-in service. E3-*n* = rules of [[ADR-017-E3-company-sign-in-steps]]; E5-*n* = this erratum's. *Tenant* = an organisation that uses our product. *Operator* = whoever runs the installation. *Customer company* = a tenant's record of one company it serves, with its email domains. *Connection* = the link between a tenant's support page and one company's sign-in system; the *tenant's own connection* has no customer company, so it accepts any email domain. *Issuer* = the address that names a sign-in system; a *shared* one serves many organisations, and the list of those is in the code, in `internal/sharedissuer`. *Switched off* = a customer company is disabled, for everyone at its domains; *blocked* = a domain the tenant refuses for everyone; *removed* = a domain no longer belongs to its customer company, so its people need approval again. *Personal invitation* = one to that exact address; it keeps a person approved when their domain is removed. *Pinned* = a test compares the policy with the text agreed here. *The review* = the whole-story security review of S71. *Pending* = waiting for an administrator's approval. `nava-portal` = our sign-in service, `nava_portal` = its database role. `nava-core` = our existing API, `nava_app` = its role. `principals` = the table of people; `external_identity` = how each outside user signs in. S71 = the company sign-in story, S73 = email notices. CI-X*n* = tests, AR- = a row in `docs/security/accepted-risks.md`. [RFC-039](ADR-017/rfc/RFC-039-outside-users.md) = the proposal behind ADR-017.

## The rules

| # | Corrects | Rule |
|---|---|---|
| **E5-1** | E3-4 step 4, RFC-039 §8 | **An accepted company sign-in saves the address in the ID token, if it changed.** For a person we already know, `nava-portal` sets `principals.email` and `external_identity.email_domain`, both or neither, if either differs. |
| **E5-2** | D13 | **Only the saved domain counts, and there is only one.** Every rule about domains reads it, for all of the person's open sessions. The earlier domain is forgotten. |
| **E5-3** | D4, Annex, RFC-039 §3 | **`nava_portal` may update those two columns and nothing else in those tables,** under two new pinned policies. |
| **E5-4** | E3-8 | **`PUT /operator/external-connections/{id}` checks for a shared issuer only when it leaves the connection enabled.** |

### E5-1: when the address is saved

- **Where:** `signInCompany` in `internal/portal/company_store.go`, after every refusal (connection, domain, person, consent) and before the session is written. It is the same transaction, under the locks already held: `externalaccess.LockShared` and the one per person.
- **Who:** `active` and `pending` people, so an administrator approves the address in use now. Someone new is written as today.
- **A refused sign-in still writes nothing** (D11).
- **Same address, no write.** `nava-portal` reads the saved address and domain with the person, under the per-person lock, and updates only what differs. A person whose address didn't change notices nothing.
- **Each update must change exactly one row.** Otherwise the sign-in fails with 500 and writes nothing. PostgreSQL changes 0 rows without an error when a policy is missing or wrong, and the person would then get a session under the old domain, unnoticed.
- **Emailed-code and guest identities never change.** There the address is the identity (D3), or there is none.
- **A token with no usable address is refused** (`domain`), as today. **Two people may have the same address:** `principals.email` isn't unique, and nothing is looked up or linked by it (D3).
- **The person stays the same.** The identity is found by connection and subject, as today. Their state, customer company and tickets don't change.
- **No `audit_log` entry,** as at the first sign-in: `nava_portal` can't write one, and the company's system is the source. `nava-portal` logs that the address changed, with tenant, connection and principal id, never an address. The reasons for `principals` and `external_identity` in `db/audited-tables.yaml` say so.
- **It still proves nothing.** RFC-039 §8 stands: an address from a company's system isn't used for notices until a code has proved it. S73 must keep to that.

### E5-2: what it does for Ana

Ana signs in through the tenant's own connection, first as `ana@old.com`, later as `ana@new.com`.

| Then this happens | Today | With E5 |
|---|---|---|
| The customer company that owns `new.com` is switched off | Her session runs on, up to 8 hours | 401 on her next request, in every browser |
| The tenant blocks `new.com` | The same | The same as the row above |
| `new.com` is removed from its customer company | Nothing | If she signed in as `ana@new.com` before the removal: sessions end, and she is pending, unless she has a personal invitation (RFC-039 §5). If only after it: nothing, because a removal acts once, on the people saved at the domain at that moment |
| `old.com`'s customer company is switched off, or `old.com` is blocked | **She is locked out:** signing in succeeds, then her first request gets 401, every time | Nothing |
| `old.com` is removed | Signed out and pending | Nothing |

The lockout in the fourth row wasn't in the review. Sign-in checks the token's domain, but the session check reads the saved one.

**No reader changes.** `checkSQL` in `internal/platform/portalsession/store.go`, `endBlockedSessions` in `putsettings.go` and `removedDomainSQL` in `customers.go` already read the saved domain. `removedDomainSQL` also matches invitations by `principals.email`, which is why both columns move together.

### E5-3: the migration

| Table | New policy | For, to | Predicate (`T` = the standard tenant predicate) | Grant |
|---|---|---|---|---|
| `external_identity` | `external_identity_address_update` | UPDATE, `nava_portal` | using and check `T AND method = 'oidc'` | UPDATE (`email_domain`) |
| `principals` | `principals_external_address_update` | UPDATE, `nava_portal` | using and check `T AND kind = 'external' AND` the condition below, in both | UPDATE (`email`) |

```sql
EXISTS (SELECT 1 FROM external_identity i
        WHERE i.tenant_id = principals.tenant_id AND i.principal_id = principals.id AND i.method = 'oidc')
```

- **The condition keeps E5-1's limit in the database:** the saved address of someone who uses an emailed code, or of a guest, can't be changed. It guards against a bug in our code, not against a compromised `nava-portal`, which can add identities itself. Each person has one identity, found through the index `external_identity_principal`.
- The migration holds the policies; the grants go in `db/grants.yaml`. Both policies are pinned in `PinnedTenantPolicies()`. No column, index or rewrite. Creating a policy takes a short exclusive lock on each table, so the migration sets `lock_timeout` as its neighbours do.
- **Order:** migration first, then `nava-portal`. Without either the grants or the policies, a sign-in whose address changed fails with 500. The older `nava-portal` runs unchanged on the new schema.
- **No backfill.** We don't know anyone's current address until they sign in. A company session lasts 8 hours at most, so 8 hours after the upgrade every open one was started with its address saved. Someone who hasn't signed in since keeps the old domain, and can still go to pending if it is removed.

### E5-4: switching a connection off

- A `PUT` whose result is disabled is never refused with `shared_issuer`, whatever else it changes. Nobody can sign in through a disabled connection.
- A `PUT` whose result is enabled is checked, as today, even if only the label changes.
- `POST` is always checked, as today, also when it adds a disabled connection.
- The other refusals of a `PUT` stay: 409, 412 and the other 422s.
- **Adding an issuer to the list doesn't switch off connections that already use it.** The PR that adds one must say so in its upgrade note, so that each operator looks for it in `GET /operator/external-connections` and switches off any connection E3-8 would refuse.

## Tests

All ship in this issue's one code PR, once S71 is in `main`. They run against PostgreSQL.

| # | Test |
|---|---|
| CI-X30 (E5-1, E5-2) | Each row of the table above, over HTTP, with two open sessions: one from each address. The `old.com` rows also sign in again and make a request: 200. Also: a pending person's address is updated and they stay pending. Same address: neither row is written (`xmin` unchanged). Refused for a blocked domain, or for an old consent version: neither row is written. The same subject at another tenant and on another connection keeps its address. The log line holds no address. With either new policy dropped, a sign-in with a changed address gets 500, and no session or changed row is left. |
| CI-X30 (E5-3) | As `nava_portal`: updating another tenant's row, a staff principal, the domain of an emailed-code identity, or the address of an emailed-code or guest person changes no row. Updating any other column of either table is refused. |
| CI-X9, extended | A sign-in as `ana@new.com` at the same moment as blocking `new.com`, or switching its company off: no working session is left, whichever commits first. |
| CI-X28, extended (E5-4) | With an issuer added to the list after the connection was made, with and without a customer company: `PUT` that disables it 200; `PUT` on the disabled one that leaves it disabled 200; `PUT` that enables it 422 `shared_issuer`, nothing written; `PUT` that changes only the label of an enabled one 422. A replayed disable writes one audit entry. |

The code PR also deletes AR-TICK-1506-01.

## Risks accepted

**RR18 (Low, owner Solution Architect):** we learn a new address only from an accepted sign-in. If a person's address moved to `new.com` and they haven't signed in since, or `new.com` was already blocked and they were refused, a session they already had still counts as `old.com`. It ends within 8 hours; disabling the person ends it at once. This is RR1's gap: only the company's system knows. Two sign-ins finishing within seconds of an address change can also save the older address, until the next sign-in. Revisit with RR1, when a customer needs less than 8 hours.

**RR19 (Low, owner Security & Multi-Tenancy Reviewer):** on the tenant's own connection, a domain switch is only as strong as that sign-in system's control over addresses. Someone who can edit their own address there can leave a blocked or switched-off domain and sign in again; if they do so before the domain is removed, they also avoid going to pending. Today they would stay out, but so would Ana, and we can't tell them apart. It stays inside one tenant, and a customer company's own connection accepts only that company's domains. Control: disable the person, or stop people editing their address in that system. Revisit when a tenant's own connection lets people edit their address.

**RR5 grows slightly.** A compromised `nava-portal` could now change the saved address of an outside user, and so keep a person out of reach of a domain switch. It could already act as any outside user. Disabling the person or their connection still works, because it can't change either.

## Rejected

| Option | Why |
|---|---|
| Store the token's domain on the session, and check it as well as the saved one (the review's proposal) | It fixes the first two rows for that session only: a session from before the address changed runs on. The saved domain would still count, so the lockout and the wrong "pending" stay. It also needs a new column, and changes to the session check and to both queries that end sessions. |
| Store it on the session, and check only that one | It fixes the lockout, but not the other browser. Removing a domain also moves people to pending, which is about the person, so the saved domain would still have to be right. |
| Update the domain, but not the address | An invitation for the old address would still protect them, and the administrator's list would show an address no longer in use. |
| Let a refused sign-in end the person's open sessions | A refusal would then write (D11), to close a gap of at most 8 hours that RR1 already accepts. |
| Skip the shared-issuer check on every `PUT` that doesn't change the issuer | A connection could then be switched back on with an issuer that lets strangers in. |

## Competitive Gate (ADR-008)

**Result:** N/A. E5 corrects who a switch reaches inside ADR-017 and adds no limit a tenant is sold. Parity: I1 to I9 unchanged.
