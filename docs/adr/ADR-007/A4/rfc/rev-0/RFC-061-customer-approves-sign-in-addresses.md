---
type: rfc
id: RFC-061
title: "How a customer sees and approves the sign-in addresses our staff set up for them"
status: DRAFT (rev 0, before critique round 1)
date: 2026-12-28
issue: TICK-1874
author: Solution Architect
would_become: "ADR-007-A4 (amends ADR-007 D2, D13; ADR-007-A3 A3-6, A3-7, A3-11, CI-N6; ADR-017 D11; ADR-017-E3 E3-1, E3-6, E3-8; ADR-016-A1, the grants on tenant_idp_settings)"
---

# RFC-061: How a customer sees and approves the sign-in addresses our staff set up

> **The project description defines no invariants**, so that check is **incomplete**. Checked against ADR-001 I1 to I9 instead (section 10).
> **Number:** RFC-059 belongs to PR #1532 and RFC-060 to ADR-024-E2. I found no RFC-061 on `main` or in any pull request.

**What changes:** when our staff set up a web address that takes part in signing in a customer's users, the customer's administrator sees that exact address. For websites that show our pages, and for company sign-in on the support page, nothing works until the administrator has approved it. For the customer's own staff sign-in, the customer checks every address with us before going live.
**Why:** our staff can add an address of their own that the customer never sees. They could collect a user's sign-in there and read that user's tickets, with no approval and no read log.
**What you'll see when it's done:** an administrator opens a list of websites and company sign-ins, each with its full addresses and an approve button. Until they approve one, every sign-in through it is refused. If an address they don't recognise was added, they see it before anything is switched on.

**Codes used below**
- **Tenant** = one customer. **Operator** = one of our staff. **Administrator** = the tenant's own administrator.
- **Host application** = a customer's website that shows our pages to its signed-in users (`kind: browser`). It can serve several tenants. **Redirect address** = where the sign-in system sends a user back to after signing in. **Origin** = the first part of a web address: `https://`, the host name and the port.
- **Keycloak** = our sign-in system for tenants' staff. **Registry** = table `embedding_client_registry`, one row per registered host application. **Enable** = the administrator's row in `embedding_client`. **Client gate** = the check of both on every request (`internal/platform/clientgate`).
- **Company connection** = a link between a tenant's support page and one company's sign-in server (`external_connection`). **Issuer** = the address that names such a server. **`sso_only`** = the operator's switch "people at this company can't use an emailed code".
- **Staff sign-in server** = the tenant's own login system for its staff, entered at setup (`identity_provider`).
- **`nava-core`** = the API customers use, database role **`nava_app`**. **`nava-onboard`** = the service operators use, role **`nava_onboard`**. **`nava-portal`** = the sign-in service of the support page, role **`nava_portal`**.
- **ADR-007-A3** = operators can't create a program's sign-in; its **A3-6** lists two open routes, **A3-7** has a test mark every operator route, **A3-11** is the handover check, **CI-N6** tests A3-7. **ADR-016-A1** = less access for the operator service; **S95** (TICK-1731) builds it. **ADR-017** = the support page; **ADR-017-E3** = its company sign-in; **ADR-017-A1** (PR #1532, not accepted) = named managers read their company's tickets.
- **S101** (TICK-1774) = staff access with a read log. **TICK-1897** plans ADR-007-A3. **AR-…** = rows in the accepted risks register. **CI-…** = tests. **U1…** = facts I haven't verified (section 9).

## 1. Summary

- **Both open routes of ADR-007-A3 close.** An operator can still register an address, but it reaches nothing until the administrator has approved its exact value. The check runs on every request.
- **Addresses never change after registration.** A new address is a new registration, and the administrator approves it like the first.
- **Everything that exists today stops** until it is approved. Host applications must be registered again, because we never stored their addresses.
- **The staff sign-in server gets no approve button.** Whoever controls that server can sign in as the administrator and press the button. The handover check of ADR-007-A3 is the right control, because it runs outside our product.
- **But that check compares one address, and that isn't enough.** An operator can enter the customer's real login page and put their own server in another field (section 5). It must compare every address.
- **Rating proposed for the staff sign-in server: High** until the tenant has passed the check. Security has the final word.
- **Main cost:** one more approval step for each host application and company connection, two new operations for administrators, one for operators, and one administrator screen.

## 2. What happens today

Read in the code on `main` (`2b58b279`). I ran no tests.

| Fact | Where |
|---|---|
| The redirect addresses go to Keycloak only. The registry, the operators' log and the administrator's answers don't have them | `internal/server/operator_embedding.go`; `internal/audit/platform/detail.go` |
| One registered application can have 20 redirect addresses on unrelated hosts | `validateRegistration` |
| **A token doesn't say through which address it was obtained,** and the client gate sees only the application's id | `clientgate.go` |
| Nobody can change an application's addresses through our services. The operator service may only create clients in Keycloak, and has no UPDATE on the registry | `hostclient.go`; `db/grants.yaml` |
| An administrator can't list host applications. They must know the id, and any tenant may enable any registered application | `api/paths/embedding-clients.yaml` |
| The administrator's list of company connections leaves out the issuer, and `nava_app` can't read it | `db/grants.yaml`; ADR-017-E3 E3-8 |
| A connection works as soon as the operator saves it. Its issuer can't change once someone has signed in through it | `internal/externalaccess/connections.go` |
| The staff sign-in server has separate settings for the login page, the token address, the key address and the issuer. **The issuer is optional, and nothing compares them with each other** | `internal/onboard/idp.go`, `requiredConfigKeys` |
| No route changes a staff sign-in server after setup | `api/paths/operator.yaml` |

**What follows from the third row:** we can't refuse one bad address and let the others work. The whole application must be refused until every one of its addresses is approved.

## 3. Decisions

### Host applications (question 1)

| # | Decision | What it prevents |
|---|---|---|
| **D1 · stored** | The registry gains `redirect_uris` and `web_origins`, sorted and without duplicates, written in the same transaction as the row. The operators' log entry carries them too. A `CHECK` requires at least one redirect address on every active `browser` row. | An address only Keycloak knows |
| **D2 · offered to a tenant** | An operator offers an application to a named tenant: `PUT /operator/embedding-clients/{client_id}/tenants/{tenant_id}`, stored in the tenant table `embedding_client_offer`. An administrator can see and enable only what was offered to their tenant. Anything else answers the same 404 as an unknown id. | One customer reading another customer's web addresses by guessing an id |
| **D3 · shown** | New `GET /embedding-clients`: every offered application, with its name, all redirect addresses and web origins in full, its state, and whether it is approved. | Approving blind |
| **D4 · approved** | To enable, the `PUT` must pass both rules below. Otherwise 422, and nothing is written. Disabling never needs them. | An address that slipped in unseen |
| **D5 · checked on every request** | The client gate also compares the approved lists with the registry's. Missing or different means `403 client_not_enabled`, as for an application that isn't enabled. | A later feature or a manual change that alters an address |
| **D6 · stricter addresses** | Registration refuses a redirect address with a query string, a host name that isn't plain ASCII, or an origin an administrator couldn't list (`ValidOrigin`). | `https://real.example/go?to=https://evil.example`; look-alike letters |

**The two rules of D4:**
1. **The administrator sends back the full lists** (`confirm.redirect_uris`, `confirm.web_origins`), and they must equal the registry's. This catches a second address on the same host, for example two sites on one shared hosting service.
2. **The origin of every redirect address and every web origin is in `allowed_origins`,** which the administrator types. This is Security's recommendation. It catches an unknown host even if the administrator approves without reading.

**The screen must not fill in `allowed_origins` from the registered addresses.** Then rule 2 would check nothing.

### Changes and existing applications (questions 2 and 3)

| # | Decision | What it prevents |
|---|---|---|
| **D7 · no changes** | Redirect addresses never change. For a new one, the operator registers a new application id and offers it, an administrator approves it, and the website switches to the new id. The old one works until the administrator disables it. | A quiet change after approval. It also keeps the right to edit Keycloak clients away from our services |
| **D8 · existing ones stop** | One migration retires every active `browser` row, because their addresses were never recorded. The application is registered again under a new id. | An address nobody has seen staying in use |

D8 uses the migration ADR-007-A3 has already tested, with its own log actor `migration:adr-007-a4`. As there, the old clients are then deleted in Keycloak by hand. No production installation exists (ADR-007-A3). **If one does before this is built,** a one-time command that reads the addresses from Keycloak would avoid the new ids; the administrator would still have to approve.

### Company connections (question 4, first server)

| # | Decision | What it prevents |
|---|---|---|
| **D9 · shown** | `GET /external-connections` adds the issuer, the client id and whether it is approved. `nava_app` may read those two columns. | A server the administrator can't see |
| **D10 · approved** | New `PUT /external-connections/{id}/approval` with the issuer, the client id and `approved` or `withdrawn`. It is stored in a new tenant table, `external_connection_approval`, which `nava_onboard` can read but not write. | An operator approving their own server |
| **D11 · unusable until then** | A connection can be used only if the approved issuer and client id equal the current ones. This applies to the button, the typed address, the start, the callback **and every request of an existing session**. | A sign-in through an unapproved server. A changed issuer needs a new approval by itself |
| **D12 · existing ones stop too** | No connection is approved by the upgrade. | As D8 |

- **`sso_only` keeps blocking emailed codes while a connection waits for approval.** Otherwise the upgrade would let people round their company's sign-in. So the operator should switch it on only after the approval, and the screen says when people are locked out.
- **The administrator may not know the other company's issuer.** The screen asks them to compare it with what that company sent them.

### Staff sign-in server (question 4, second server)

| # | Decision | What it prevents |
|---|---|---|
| **D13 · handover check, for every address** | Reuse A3-11's check, but compare **every setting in section 5**, not one address. ADR-016-A1's runbook already compares them all this way for older tenants (`--record-idp`); this extends that to every new tenant. | A real login page with someone else's keys behind it |
| **D14 · shown, not approved** | New `GET /settings/staff-sign-in`, for administrators, shows those settings from `tenant_idp_settings`. The page says the check is done with us, outside the product. | A setting the customer can never look up |

### For all of them

| # | Decision | What it prevents |
|---|---|---|
| **D15 · our own console only** | The two approving calls (D4, D10) refuse a token issued to a host application, with `403 client_not_allowed`, as ADR-029 D3 does. | One stolen administrator token approving the next address |
| **D16 · recorded** | Each approval and withdrawal writes one entry in the tenant's audit log, with the addresses. | An approval nobody can trace |

```mermaid
sequenceDiagram
  participant O as Operator
  participant N as nava-onboard
  participant A as Administrator
  participant C as nava-core
  participant U as User
  O->>N: register the application with its redirect addresses
  N->>N: create it in Keycloak, store the addresses
  O->>N: offer it to the tenant
  U->>C: request with a token from this application
  C-->>U: 403 client_not_enabled
  A->>C: list the applications, with every address
  A->>C: enable, sending the same addresses and own origins
  C->>C: compare with the registry, then save and log
  U->>C: request with a token from this application
  C-->>U: 200
```

## 4. Is an unapproved application harmless?

For tickets, yes: the client gate refuses its tokens on every customer route. It still exists in Keycloak, for every tenant's staff. So an operator can send someone a sign-in link and receive a token that no route accepts but that can be read. From its scopes, I expect it to hold an internal user id and the tenant's id, and no name or email (**U3**).

## 5. Why the staff sign-in server is different

**The attack.** At setup, an operator enters the customer's real login page as `authorizationUrl`, and their own server as `tokenUrl` and `jwksUrl`. Staff see the login page they know. The operator's server passes the exchange on to the real one, but can sign any identity it likes. From then on it can sign in as any staff member, administrators included. I read this from which settings are accepted; nobody has run it (**U5**).

**Why no approve button.** The administrator reaches our console through that same server. Whoever controls it can sign in as the administrator, approve the server, and also approve everything in D4 and D10.

**Why the handover check works.** The answer comes from the customer's own system, through a contact we already had, and somebody other than the person who did the setup compares it.

| Type | What must match the customer's own system |
|---|---|
| **OpenID Connect** | `authorizationUrl`, `tokenUrl`, `jwksUrl`, `userInfoUrl`, `logoutUrl`, `metadataDescriptorUrl`, `issuer`, `clientId` |
| **SAML** | `entityId`, `singleSignOnServiceUrl`, `singleLogoutServiceUrl`, `metadataDescriptorUrl`, the fingerprint of every `signingCertificate`, `principalType` and `principalAttribute` |

- **An empty setting is compared too.** A missing `issuer` is a finding, because it is the one that names the server.
- **For OpenID Connect the customer can send one thing:** their issuer. We read that server's published settings and compare each address.
- **Compare what Keycloak has now,** not what the operator typed. After S95, `check-drift` proves that both are the same.

**Rating: High, proposed.** The register uses High when one failed precondition is enough, and Medium when it takes more.

| | Host application | Staff sign-in server |
|---|---|---|
| Must the administrator do something? | Yes, enable it | No |
| Must a user do something unusual? | Yes, open a link | No |
| Whose access? | One user at a time | Any staff member, administrators included |
| For how long? | Up to 10 hours | Until someone notices |
| Would the customer see it? | No | No. The log shows their own staff |
| **Rating** | Medium | **High** until the check has passed, then Low |

**What keeps it from being worse:** it stays within one tenant, only the person doing the setup can plant it, and a live tenant's server can't be changed through our services.

**For TICK-1897, now:** the plan should use the list above, and record who compared, when, and against which version of the settings. I recommend that no tenant goes live with real data before the check has passed. What happens if a customer doesn't answer stays with that plan.

## 6. What changes in ADR-007-A3

| Route | Mark today (A3-7) | Mark after this | Status |
|---|---|---|---|
| `registerEmbeddingClient` | `open:TICK-1874` | `confirmed` | **Closed** by D1 to D8 |
| `createExternalConnection`, `putExternalConnection` | `open:TICK-1874` | `confirmed` | **Closed** by D9 to D12 |
| `onboardTenant` | `none`, I assume; A3-6 covers live tenants only | `handover` | **Not closed by code.** Checked by people |
| The new offer route | | `none` | It shows an application and gives no access |

- **`confirmed`** = an operator can set it, but it reaches nothing until the administrator has approved its exact value.
- **`open` is no longer an allowed mark.** CI-N6 then fails if one is left, and also if a route marked `confirmed` has no test that a sign-in is refused before approval. It lists `handover` routes as "checked by people", never as passed.
- **A3-6's exception list** becomes: support access, and values the administrator has approved.
- **AR-TICK-1835-03** closes on an installation when this has shipped there. AR-TICK-1835-01 part (b) gets the rating from section 5.

## 7. Database and API

| Table | Change | Rights |
|---|---|---|
| `embedding_client_registry` | `redirect_uris text[]`, `web_origins text[]`; the `CHECK` of D1 | `nava_onboard` inserts, `nava_app` reads. Nobody updates |
| `embedding_client` | `confirmed_redirect_uris text[]`, `confirmed_web_origins text[]`; `CHECK (state <> 'enabled' OR both are set)`, `NOT VALID`, because rows for retired applications stay | `nava_app` writes. `nava_onboard` has no rights, as today |
| `embedding_client_offer` (new) | `(tenant_id, client_id)` as key, `offered_by`, `offered_at`; row-level security | `nava_onboard` inserts and reads, `nava_app` reads |
| `external_connection_approval` (new) | `(tenant_id, connection_id)` as key, `issuer`, `client_id`, `state`, `decided_by`, `decided_at`; row-level security | `nava_app` writes. `nava_onboard` and `nava_portal` read |
| `tenant_idp_settings` (from S95) | No change to the table | `nava_app` reads its own tenant's rows. The table holds no client secret |

- **A missing approval must read as "no".** In SQL, comparing with NULL gives NULL, so the gate must treat that as refused. The tests cover it.
- **The new tables** also go into `db/tenant-tables.yaml`, for export and deletion when a tenant leaves.

**API test scenarios**

| Operation | Scenarios |
|---|---|
| `POST /operator/embedding-clients` | 201 stores the addresses. 400 for each case of D6, with nothing in Keycloak or the database. Same key again: one row. Existing id: 409 |
| `PUT /operator/embedding-clients/{client_id}/tenants/{tenant_id}` (new) | 204; again: 204 and one row. 404 unknown or retired application, unknown tenant. A customer's token is refused |
| `GET /embedding-clients` (new) | 200 with the tenant's own offers only. 403 for anyone but an administrator |
| `PUT /embedding-clients/{client_id}` | 200. 422 `embedding_client_invalid` for a missing, short, long or different list and for an unlisted origin, nothing written. Disabling needs no lists. 404 when not offered. 403 `client_not_allowed` through a host application. Today's 412 and 428 stay |
| `GET /external-connections` | 200 with issuer, client id and approval. Never the secret's name |
| `PUT /external-connections/{id}/approval` (new) | 200; again: 200 and one log entry. 409 `connection_changed` when the values aren't the current ones, nothing written. 404 another tenant's id. 403 as above |
| `GET /settings/staff-sign-in` (new) | 200 with the settings of section 5, never a secret. 404 when none is recorded. 403 for anyone but an administrator |

## 8. Tests

| # | Test |
|---|---|
| **CI-N11** | **A token obtained through an address the administrator never saw is refused.** Real Keycloak: register an application with one good and one extra address, sign in through the extra one, call `nava-core`: 403. Repeat after an approval that leaves out the extra address: the approval is 422, and the token is still 403 |
| **CI-N12** | Each rule of D4 alone: an extra address on an unknown host, and one on a host the administrator listed |
| **CI-N13** | The gate refuses when the approved lists are missing, empty or different from the registry, written directly in the database |
| **CI-N14** | Upgrade: an enabled application and a used connection both stop on the next request, with tokens and sessions from before |
| **CI-N15** | Tenant B can't see or enable an application offered to tenant A, and can't tell it from an unknown id |
| **CI-N16** | Company connection, before approval: no button, a typed address leads nowhere, start and callback are refused. After approval it works. After withdrawal, or a new issuer, a live session gets 401 on its next request |
| **CI-N17** | As `nava_onboard`: writing an approval in either table is `42501`; so is changing a stored address |
| **CI-N18** | An administrator's token from a host application can't approve anything |
| **CI-N6, changed** | Section 6 |

CI-N11 also goes into S101's acceptance kit.

## 9. Not verified

| # | Assumption | How to check | If it's wrong |
|---|---|---|---|
| **U1** | **Keycloak sends a signed-in user to the extra address without asking them.** These clients are registered without a consent step | Spike by the Technical Architect, Keycloak 26.8.1, with `prompt` left out and with `prompt=none` | The rating of the first route drops. The design stays |
| **U2** | A registered client can't use a sign-in that needs no redirect address (device login). We don't set that switch, and `sameHostClient` doesn't check it | Same spike: read the created client, then try it | We set it off explicitly and check it. **Otherwise D4 has a way round** |
| **U3** | A token from an unapproved application holds no name or email | Same spike: decode it, call Keycloak's user-info address | A new Low or Medium residual |
| **U4** | Keycloak matches these redirect addresses exactly, ports included | Same spike | D6 gets stricter |
| **U5** | Keycloak accepts a staff sign-in server whose token and key addresses belong to another host than its login page, and one with no issuer | Same spike, with two test servers | The rating in section 5 may drop. The full comparison stays |
| **U6** | Comparing two short lists in the gate, and one more join in the support page's session check, cost no noticeable time | Postgres specialist: read the plans | Compare a stored hash instead |

## 10. Invariants (ADR-001)

| Invariant | Effect |
|---|---|
| I1 tenant wall | Holds. Offers and approvals are tenant rows with row-level security. D2 also stops one tenant reading another's web addresses |
| I2 tenant from a verified source | Holds. The approving tenant comes from the token |
| I3 least rights | Stronger. An operator's setting reaches tickets only after the tenant approves it |
| I4 one write path, I7 safe to repeat | Hold. Each approval commits with its log entry; a repeat writes nothing new |
| I5 one authorization layer | Holds. The client gate and the session check are the only places that decide |
| I8 contracts | **One break:** enabling needs new fields. A caller that leaves them out gets 422 |
| I6 workflows, I9 chains | Not touched |

## 11. Fit with other work

- **ADR-017-A1 (PR #1532): its text needs no change.** A manager who signed in through the company's connection loses company reading when the approval is withdrawn, because the session ends first. Two things to plan for: both change the session check (`checkSQL`), so they can't be built at the same time, and both add a pointer in ADR-017.
- **ADR-017-A1 also raises the stakes.** Whoever controls a company's sign-in server could then sign in as a named manager and read colleagues' tickets, not only one person's. **I propose Medium for that route once ADR-017-A1 ships.** So D9 to D12 should be built before company sharing is switched on for anyone.
- **ADR-007-A3 is built first.** Both change the registration route and the registry. Its test CI-E5 will use a `browser` client, which will then need an offer and an approval.
- **D14 needs S95,** which creates `tenant_idp_settings`. The rest doesn't.
- **ADR-016-A1:** adding redirect addresses to the reviewed expected-items file stays. It is a second record that the operator service can't write.
- **All of it is built before S101 is accepted.**

## 12. Options considered

| Option | Why it lost |
|---|---|
| **Only check origins** (Security's recommendation alone) | It misses a second address on the same host. Kept as rule 2 of D4 |
| **Only send the lists back** | An administrator who clicks through approves everything. Kept as rule 1 of D4 |
| **Show the addresses to any administrator who knows the application's id**, without offers (runner-up) | One route and one table less. But an id is easy to guess, and the addresses would show who else is a customer |
| **Turn on Keycloak's consent page** | It names the application, not the address, and asks the user, who can't judge it. After one yes it may not ask again |
| **Allow edits, with a new approval each time** | Our service would need the right to edit every client in Keycloak, which was refused in TICK-814's security review |
| **Let existing applications run on and ask later** | The unseen address stays in use until someone answers |
| **An approve button for the staff sign-in server** | Whoever controls the server can press it |
| **Administrators enter the addresses themselves** | Better in the long run. But they'd need a way to create clients in Keycloak, which ADR-007 leaves out of version 1. Look at it again if registrations become frequent |

## 13. Risks we would accept

| # | Residual | Rating | Owner | Look again when |
|---|---|---|---|---|
| **R1** | An administrator approves without reading. For host applications rule 2 still protects them; for a company connection nothing does | Low, Medium with ADR-017-A1 | Security & Multi-Tenancy Reviewer | First wrong approval |
| **R2** | A page on an approved address passes the sign-in on to another site. We can't see that | Low | Solution Architect | First case |
| **R3** | The staff sign-in server depends on people doing the handover check | High until it has passed for a tenant, then Low | Security & Multi-Tenancy Reviewer | A tenant goes live without it |
| **R4** | An operator who is an administrator during setup can approve their own addresses. The handover check covers this (A3-11, item 3) | Medium, part of AR-TICK-1835-01 | Security & Multi-Tenancy Reviewer | As R3 |
| **R5** | An operator offers an application to the wrong tenant, which then sees its addresses. There is no way to take an offer back | Low | Solution Architect | First case |

## 14. Questions for the reviewers

| # | For | Question |
|---|---|---|
| **Q1** | Technical Architect | U1 to U5, in one spike |
| **Q2** | Security | Do you agree with High for the staff sign-in server, and Medium for company connections once ADR-017-A1 ships? |
| **Q3** | Security | Is `sso_only` right to keep blocking emailed codes before approval? |
| **Q4** | Postgres | `nava_app` can read the addresses of every registered application, and only our code limits them to offered ones. Is that enough, or should the full lists sit in the offer row, with only a hash in the registry? |
| **Q5** | Postgres | An approval's log entry uses the connection as its subject, whose version belongs to the operator. Does that fit the audit rules, or does the approval need its own subject? |
