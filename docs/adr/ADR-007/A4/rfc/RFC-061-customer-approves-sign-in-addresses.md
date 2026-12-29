---
type: rfc
id: RFC-061
title: "How a customer sees and approves the sign-in addresses our staff set up for them"
status: REVISED (rev 1, after critique round 1)
date: 2026-12-28
issue: TICK-1874
author: Solution Architect
would_become: "ADR-007-A4 (amends ADR-007 D2, D13; ADR-007-A3 A3-6, A3-7, A3-11, CI-N6; ADR-017 D11; ADR-017-E3 E3-1, E3-6, E3-8; ADR-016-A1, the grants on tenant_idp_settings and what the drift check compares)"
---

# RFC-061: How a customer sees and approves the sign-in addresses our staff set up

> **Archived text, as the reviewers approved it.** [ADR-007-A4](../../../ADR-007-A4-customer-approves-sign-in-addresses.md) is the decision. It corrects four points of this text: line breaks in the address lists (section 7), audit entries during setup (D16), today's state of the three switches (D17), and `admits_new_people` for a customer company (section 3).

> **The project description defines no invariants**, so that check is **incomplete**. Checked against ADR-001 I1 to I9 instead (section 10).
> **Number:** RFC-059 belongs to PR #1532 and RFC-060 to ADR-024-E2. I found no RFC-061 on `main` or in any pull request.

**What changes:** when our staff set up a web address that takes part in signing in a customer's users, the customer's administrator sees that exact address. For websites that show our pages, and for company sign-in on the support page, nothing works until the administrator has approved it. For the customer's own staff sign-in, the customer checks every address with us before going live.
**Why:** our staff can add an address of their own that the customer never sees. They could collect a user's sign-in there and read that user's tickets, with no approval and no read log.
**What you'll see when it's done:** an administrator opens a list of websites and company sign-ins, each with its full addresses and an approve button. Until they approve one, every sign-in through it is refused. If an address they don't recognise was added, they see it before anything is switched on.

**New in rev 1** is listed item by item in the response at the end.

**Codes used below**
- **Tenant** = one customer. **Operator** = one of our staff. **Administrator** = the tenant's own administrator.
- **Host application** = a customer's website that shows our pages to its signed-in users (`kind: browser`). It can serve several tenants. **Redirect address** = where the sign-in system sends a user back to after signing in. **Origin** = the first part of a web address: `https://`, the host name and the port.
- **Keycloak** = our sign-in system for tenants' staff. **Registry** = table `embedding_client_registry`, one row per registered host application. **Enable** = the administrator's row in `embedding_client`. **Client gate** = the check of both on every request (`internal/platform/clientgate`).
- **Company connection** = a link between a tenant's support page and one company's sign-in server (`external_connection`). **Issuer** = the address that names such a server. **`sso_only`** = the operator's switch "people at this company can't use an emailed code".
- **Staff sign-in server** = the tenant's own login system for its staff, entered at setup (`identity_provider`).
- **`nava-core`** = the API customers use, database role **`nava_app`**. **`nava-onboard`** = the service operators use, role **`nava_onboard`**. **`nava-portal`** = the sign-in service of the support page, role **`nava_portal`**.
- **ADR-007-A3** = operators can't create a program's sign-in; its **A3-6** lists two open routes, **A3-7** has a test mark every operator route, **A3-11** is the handover check, **CI-N6** tests A3-7. **ADR-016-A1** = less access for the operator service; **S95** (TICK-1731) builds it. **ADR-017** = the support page; **ADR-017-E3** = its company sign-in; **ADR-017-A1** (PR #1532, not accepted) = named managers read their company's tickets.
- **Hash** = a short fingerprint of the address lists; if one address differs, so does the hash. **Device login** and **CIBA** = two ways to sign in that use no redirect address. **Drift check** = ADR-016-A1's command that compares Keycloak with our records.
- **S101** (TICK-1774) = staff access with a read log. **TICK-1897** plans ADR-007-A3. **AR-…** = rows in the accepted risks register. **CI-…** = tests. **U1…** = facts that were unverified in rev 0 (results in section 9).

## 1. Summary

- **Both open routes of ADR-007-A3 close.** An operator can still register an address, but it reaches nothing until the administrator has approved its exact value. The check runs on every request.
- **Addresses never change after registration.** A new address is a new registration, and the administrator approves it like the first.
- **Everything that exists today stops** until it is approved. Host applications must be registered again, because we never stored their addresses.
- **The staff sign-in server gets no approve button.** Whoever controls that server can sign in as the administrator and press the button. The handover check of ADR-007-A3 is the right control, because it runs outside our product.
- **But that check compares one address, and that isn't enough.** In the Technical Architect's spike, a server with its own token and key addresses signed in to a test customer, even with the customer's real issuer entered (section 5). The check must compare every setting.
- **Approvals made during setup don't survive the handover.** One of the customer's own administrators withdraws them all and approves again.
- **Sign-in methods without a redirect address are switched off,** and a test checks that for every client in Keycloak.
- **Ratings, set by Security:** staff sign-in server High until the tenant has passed the check, then Low. Company sign-in and host applications Medium.
- **Main cost:** one more approval step for each host application and company connection, three new operations for administrators, one for operators, and one administrator screen.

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
| **D1 · stored** | The registry gains `redirect_uris` and `web_origins`, sorted and without duplicates, written in the same transaction as the row, and a hash the database computes from them. The operators' log entry carries the lists. A `CHECK` requires at least one redirect address on every active `browser` row. **`nava_app` may read only the hash.** | An address only Keycloak knows; one customer's query reading every customer's addresses |
| **D2 · offered to a tenant** | An operator offers an application to a named tenant: `PUT /operator/embedding-clients/{client_id}/tenants/{tenant_id}`, stored in the tenant table `embedding_client_offer` **with the full lists**. A foreign key on the id and the hash makes the database refuse an offer whose lists differ from the registry's. An administrator can see and enable only what was offered to their tenant. Anything else answers the same 404 as an unknown id. | One customer reading another customer's web addresses by guessing an id |
| **D3 · shown** | New `GET /embedding-clients`: every offered application, with its name, all redirect addresses and web origins in full, its state, whether it is approved, **and who approved it and when**. | Approving blind; an approval by someone who has left |
| **D4 · approved** | To enable, the `PUT` must pass both rules below. Otherwise 422, and nothing is written. Disabling never needs them, **and it erases the approval**. | An address that slipped in unseen |
| **D5 · checked on every request** | The client gate also compares the approved hash with the registry's. Missing or different means `403 client_not_enabled`, as for an application that isn't enabled. **It compares two of our own records. A change made by hand in Keycloak is found by the drift check, not here** (D18). | A later feature that alters a stored address |
| **D6 · stricter addresses** | Registration refuses a redirect address with a query string, a host name that isn't plain ASCII **in lower case**, or an origin an administrator couldn't list (`ValidOrigin`). It allows 512 characters for a redirect address and 255 for an origin. | `https://real.example/go?to=https://evil.example`; look-alike letters; an approved address that Keycloak then refuses because it compares capitals; a log entry too long to save |

**The two rules of D4:**
1. **The administrator sends back the full lists** (`confirm.redirect_uris`, `confirm.web_origins`), and they must equal the offer's. This catches a second address on the same host, for example two sites on one shared hosting service.
2. **The origin of every redirect address and every web origin is in `allowed_origins`,** which the administrator types. This is Security's recommendation. It catches an unknown host even if the administrator approves without reading.

**The screen must not fill in `allowed_origins` from the registered addresses.** Then rule 2 would check nothing.

### Changes and existing applications (questions 2 and 3)

| # | Decision | What it prevents |
|---|---|---|
| **D7 · no changes** | Redirect addresses never change. For a new one, the operator registers a new application id and offers it, an administrator approves it, and the website switches to the new id. The old one works until the administrator disables it. | A quiet change after approval. It also keeps the right to edit Keycloak clients away from our services |
| **D8 · existing ones stop** | One migration retires every active `browser` row, because their addresses were never recorded. The application is registered again under a new id. | An address nobody has seen staying in use |

D8 uses the order of the migration ADR-007-A3 has already tested, with its own log actor `migration:adr-007-a4`: the old `nava-onboard` is stopped, the new `CHECK` is added first as `NOT VALID`, then the rows are retired and logged, then it is validated. This one hasn't been run. As there, the old clients are then deleted in Keycloak by hand. No production installation exists (ADR-007-A3). **If one does before this is built,** a one-time command that reads the addresses from Keycloak would avoid the new ids; the administrator would still have to approve.

### Company connections (question 4, first server)

| # | Decision | What it prevents |
|---|---|---|
| **D9 · shown** | `GET /external-connections` adds the issuer, the client id, whether it is approved, **and by whom and when**. `nava_app` may read those two columns. | A server the administrator can't see |
| **D10 · approved** | New `PUT /external-connections/{id}/approval` with the issuer, the client id, `admits_new_people` and `approved` or `withdrawn`. It is stored in a new tenant table, `external_connection_approval`, which `nava_onboard` can read but not write. | An operator approving their own server |
| **D11 · unusable until then** | A connection can be used only if the approved issuer and client id equal the current ones. This applies to the button, the typed address, the start, the callback **and every request of an existing session**. | A sign-in through an unapproved server. A changed issuer needs a new approval by itself |
| **D12 · existing ones stop too** | No connection is approved by the upgrade. | As D8 |

- **New people (`admits_new_people`).** Someone new gets in only if both the operator's setting **and the approval** say yes. If the operator switches it on later, people who already sign in carry on, and strangers wait for a new approval.
- **`sso_only` can't be switched on before approval.** The operator's `POST` and `PUT` answer 422 `invalid_external_connection`, pointer `/sso_only`, if the result would be an enabled `sso_only` connection whose current issuer and client id aren't approved. Only a connection that was already in that state may stay in it, with the same issuer and client id. Switching off always works.
- **`sso_only` keeps blocking emailed codes** when a connection had it on at the upgrade, or when an administrator withdraws the approval. Otherwise people could get round their company's sign-in. The screen says who is locked out.
- **Both sides take the existing outside-access lock,** so an approval and an operator's change can't cross.
- **The administrator may not know the other company's issuer.** The screen asks them to compare it with what that company sent them.

### Staff sign-in server (question 4, second server)

| # | Decision | What it prevents |
|---|---|---|
| **D13 · handover check, for every address** | Reuse A3-11's check, but compare **every setting in section 5**, not one address, in the order given there. **Every approval made before the handover is withdrawn and made again** by one of the customer's own administrators. ADR-016-A1's runbook already compares them all this way for older tenants (`--record-idp`); this extends that to every new tenant. | A real login page with someone else's keys behind it; an address our staff approved for themselves during setup |
| **D14 · shown, not approved** | New `GET /settings/staff-sign-in`, for administrators, shows those settings from `tenant_idp_settings`. The page says the check is done with us, outside the product. | A setting the customer can never look up |

### For all of them

| # | Decision | What it prevents |
|---|---|---|
| **D15 · our own console only** | The two approving calls (D4, D10) refuse a token issued to a host application, with `403 client_not_allowed`, as ADR-029 D3 does. | One stolen administrator token approving the next address |
| **D16 · recorded** | Each approval and withdrawal writes one entry in the tenant's audit log, with the full addresses. For company connections it has a subject type of its own, `external_connection_approval`, which `nava_onboard` can't write. An offer goes into the operators' log, like a support address: subject `tenant`, with the application id. **The database refuses an approval or an offer without its entry.** | An approval nobody can trace; a forged entry that names the administrator |
| **D17 · no sign-in without a redirect address** | `EnsureHostClient` sets device login, CIBA and token exchange to off explicitly. `sameHostClient` refuses to adopt a client that has one of them on. **For every client in the realm, `nava-web` included,** a CI test proves that device login and CIBA are off; an existing test already covers token exchange. Both realm files set all three to off for `nava-web`. | An approved application, or our own web app, giving out a token through a code the user types in elsewhere |
| **D18 · drift check** | S95's drift check also compares every host client with the registry: `redirectUris`, `webOrigins`, `directAccessGrantsEnabled` and the three switches of D17. For every other client it reports device login or CIBA that is on. | A change made by hand in Keycloak |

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
  C->>C: compare with the offer, then save the hash and log
  U->>C: request with a token from this application
  C-->>U: 200
```

## 4. Is an unapproved application harmless?

For tickets, yes: the client gate refuses its tokens on every customer route, and no other service accepts them. It still exists in Keycloak, for every tenant's staff. So an operator can send someone a sign-in link and receive a token that no route accepts but that can be read. **The spike shows what it holds:** an internal user id and, if asked for, the tenant's id and its internal name (`t-<tenant id>`). No name and no email address (R7).

## 5. Why the staff sign-in server is different

**The attack, proven on Keycloak 26.8.1.** At setup, an operator enters the customer's real login page as `authorizationUrl`, and their own server as `tokenUrl` and `jwksUrl`. Keycloak accepts it. The operator's server can then sign any identity it likes, administrators included, and no member of staff has to do anything. **It still worked with the customer's real issuer entered,** because the issuer is only a text the operator's server repeats.

**Why no approve button.** The administrator reaches our console through that same server. Whoever controls it can sign in as the administrator, approve the server, and also approve everything in D4 and D10.

**Why the handover check works.** The answer comes from the customer's own system, through a contact we already had, and somebody other than the person who did the setup compares it.

### What is compared

| Type | Decides who can sign in: compare first | Compare as well |
|---|---|---|
| **OpenID Connect** | `tokenUrl`, `jwksUrl`, `userInfoUrl`, `clientId` | `authorizationUrl`, `logoutUrl`, `metadataDescriptorUrl`, `issuer` |
| **SAML** | the fingerprint of every `signingCertificate`, `metadataDescriptorUrl`, `principalType`, `principalAttribute` | `entityId`, `singleSignOnServiceUrl`, `singleLogoutServiceUrl` |
| **Both** | the tenant's email domains, the first administrator's address, invitations not used yet | |

- **For OpenID Connect the customer sends two things** from their own system: their issuer and the client id. We read the published settings **of the issuer they sent, never of the one we stored**, and compare each address: `token_endpoint`, `jwks_uri` and `userinfo_endpoint` first.
- **A matching issuer alone proves nothing** (tested). **The client id is needed too:** with Google, for example, the issuer and every address are the same for all customers.
- **An empty setting is compared too.** A missing `issuer` is a finding.
- **Compare what Keycloak has now,** not what the operator typed. After S95, the drift check proves that both are the same.

### In this order

1. Remove every administrator who isn't the customer's, and every unused invitation the customer doesn't recognise. An open invitation becomes an administrator at its first sign-in.
2. Compare the staff sign-in server. If anything differs, stop: until it is fixed, step 3 could be done by the wrong person.
3. **One of the customer's own administrators disables every host application and withdraws every company connection,** then approves again those they want, from the full addresses.
4. The rest of A3-11: app keys.

**Step 3 closes this gap:** an operator who is an administrator during setup registers the customer's real website with one extra address and approves it. Asked later whether the website is theirs, the customer would say yes.

### Rating: High until the check has passed, then Low (Security)

| | Host application | Staff sign-in server |
|---|---|---|
| Must the administrator do something? | Yes, enable it | No |
| Must a user do something unusual? | Yes, open a link | No |
| Whose access? | One user at a time | Any staff member, administrators included |
| For how long? | Up to 10 hours | Until someone notices |
| Would the customer see it? | No | No. The log shows their own staff |
| **Rating** | Medium | **High**, then **Low** |

**Low needs all three:** every setting was compared, against what Keycloak has now, by someone other than the person who did the setup.

**What keeps it from being worse:** it stays within one tenant, only the person doing the setup can plant it, and a live tenant's server can't be changed through our services.

**Steps 1, 2 and 4 belong to TICK-1897;** the CTO has passed them on. Step 3 belongs to the plan for this design, because those approvals don't exist before it is built. The CTO agrees that no tenant goes live with real data before the check has passed.

## 6. What changes in ADR-007-A3

| Route | Mark today (A3-7) | Mark after this | Status |
|---|---|---|---|
| `registerEmbeddingClient` | `open:TICK-1874` | `confirmed` | **Closed** by D1 to D8 |
| `createExternalConnection`, `putExternalConnection` | `open:TICK-1874`, both | `confirmed` | **Closed** by D9 to D12 |
| `onboardTenant` | `none`, I assume; A3-6 covers live tenants only | `handover` | **Not closed by code.** Checked by people |
| The new offer route | | `none` | It shows an application and gives no access |

- **This answers C1 on TICK-1897:** yes, the `PUT` is open today as well, because it can change the server until someone has signed in through it. Mark it `open:TICK-1874` in that plan. ADR-007-A3 names only the `POST`; ADR-007-A4 corrects that.
- **`confirmed`** = an operator can set it, but it reaches nothing until the administrator has approved its exact value.
- **`open` is no longer an allowed mark.** CI-N6 then fails if one is left, and also if a route marked `confirmed` has no test that a sign-in is refused before approval. It lists `handover` routes as "checked by people", never as passed.
- **A3-6's exception list** becomes: support access, and values the administrator has approved.
- **AR-TICK-1835-03** closes on an installation when this has shipped there. Until then its part (b), company sign-in, is **Medium** and no longer Low. AR-TICK-1835-01 part (b) gets the rating from section 5.

## 7. Database and API

| Table | Change | Rights |
|---|---|---|
| `embedding_client_registry` | `redirect_uris text[]`, `web_origins text[]`; `addresses_sha256`, generated by the database; a unique key on `(client_id, addresses_sha256)`; `CHECK (kind <> 'browser' OR state <> 'active' OR COALESCE(cardinality(redirect_uris), 0) >= 1)` | `nava_onboard` inserts and reads. **`nava_app` reads the hash, never the lists.** Nobody updates |
| `embedding_client_offer` (new) | `(tenant_id, client_id)` as key, both lists `NOT NULL`, the same generated hash, `offered_by`, `offered_at`; foreign key `(client_id, addresses_sha256)` to the registry; row-level security | `nava_onboard` inserts and reads, `nava_app` reads |
| `embedding_client` | `confirmed_sha256`, `confirmed_by`, `confirmed_at`; `CHECK (state <> 'enabled' OR all three are set)`, `NOT VALID`, because rows for retired applications stay | `nava_app` writes. `nava_onboard` has no rights, as today |
| `external_connection_approval` (new) | `(tenant_id, connection_id)` as key, `issuer`, `client_id`, `admits_new_people`, `state`, `version`, `decided_by`, `decided_at`; row-level security | `nava_app` writes. `nava_onboard` and `nava_portal` read |
| `external_connection` | None | `nava_app` also reads `issuer` and `client_id` |
| `tenant_idp_settings` (from S95) | None | `nava_app` reads its own tenant's rows. The table holds no client secret |

- **A missing approval must read as "no".** Comparing with NULL gives NULL in SQL, so both checks use `(…) IS NOT TRUE` to refuse.
- **No list may hold a NULL or empty entry** (a `CHECK` on both tables). The hash skips NULLs, so two different lists could otherwise share one hash.
- **Audit at commit:** the three `confirmed_*` columns join `embedding_client`'s trigger and `db/audited-tables.yaml`. The two new tables get their own entries there and in `db/grants.yaml`. `db/tenant-tables.yaml` follows when ADR-021 creates it.
- **Four queries gain the approval:** `connectionSQL`, `domainConnectionSQL`, `buttonsSQL` and `checkSQL`. **The `sso_only` joins in `checkSQL` and `visitorSQL` stay as they are,** or emailed codes would work again before approval.
- **Cost, from query plans:** the client gate reads 6 pages, as today. The support page's session check reads 30 instead of 27, all from memory. No timings were taken.

**API test scenarios**

| Operation | Scenarios |
|---|---|
| `POST /operator/embedding-clients` | 201 stores the addresses. 400 for each case of D6, too long and upper case included, with nothing in Keycloak or the database. Same key again: one row. Existing id, or a client in Keycloak with one of D17's switches on: 409 |
| `PUT /operator/embedding-clients/{client_id}/tenants/{tenant_id}` (new) | 204; again: 204, one row and one entry in the operators' log. 404 unknown or retired application, unknown tenant. A customer's token is refused |
| `GET /embedding-clients` (new) | 200 with the tenant's own offers only. 403 for anyone but an administrator |
| `PUT /embedding-clients/{client_id}` | 200. 422 `embedding_client_invalid` for a missing, short, long or different list and for an unlisted origin, nothing written. Disabling needs no lists. 404 when not offered. 403 `client_not_allowed` through a host application. Today's 412 and 428 stay |
| `GET /external-connections` | 200 with issuer, client id, approval, who and when. Never the secret's name |
| `POST` and `PUT /operator/external-connections` | `sso_only` on without approval: 422, nothing written. An unapproved connection that already has it on: other changes and switching off work. Today's scenarios stay |
| `PUT /external-connections/{id}/approval` (new) | 200; again: 200 and one log entry. 409 `connection_changed` when the values aren't the current ones, nothing written. 404 another tenant's id. 403 as above |
| `GET /settings/staff-sign-in` (new) | 200 with the settings of section 5, never a secret. 404 when none is recorded. 403 for anyone but an administrator |

## 8. Tests

| # | Test |
|---|---|
| **CI-N11** | **A token obtained through an address the administrator never saw is refused.** Real Keycloak: register an application with one good and one extra address, sign in through the extra one, call `nava-core`: 403. Repeat after an approval that leaves out the extra address: the approval is 422, and the token is still 403 |
| **CI-N12** | Each rule of D4 alone: an extra address on an unknown host, and one on a host the administrator listed |
| **CI-N13** | The gate refuses when the approved hash is missing or different from the registry's, written directly in the database |
| **CI-N14** | Upgrade: an enabled application and a used connection both stop on the next request, with tokens and sessions from before |
| **CI-N15** | Tenant B can't see or enable an application offered to tenant A, and can't tell it from an unknown id |
| **CI-N16** | Company connection, before approval: no button, a typed address leads nowhere, start and callback are refused. After approval it works. After withdrawal, or a new issuer, a live session gets 401 on its next request |
| **CI-N17** | As `nava_onboard`: writing an approval in either table is `42501`; so are changing a stored address **and writing an audit entry for an approval**. An offer with other addresses than the registry's is `23503` |
| **CI-N18** | An administrator's token from a host application can't approve anything |
| **CI-N19** | **Handover:** administrator A approves an application with an extra address and is removed. Administrator B sees A as the approver, and every address. After B disables it, the old token gets 403, and enabling again needs the full lists. The same for a company connection |
| **CI-N20** | A client created first with device login on, then registered through our route: `ErrClientConflict`, not adopted. The same for CIBA and token exchange |
| **CI-N21** | **Every client in the realm,** from both realm files and in a running Keycloak after a host application was registered: device login and CIBA are off, and starting either is refused. The test reads the list of clients, so a new one is covered by itself |
| **CI-N22** | As `nava_app` for tenant A: reading the registry's address lists is `42501`, and tenant B's offers return no rows |
| **CI-N23** | Changing any `confirmed_*` column, an approval or an offer without a log entry fails at commit |
| **CI-N24** | `sso_only` on without approval is 422. `admits_new_people` switched on after approval: an existing person signs in, a new one is refused until the next approval |
| **CI-N25** | Drift check: a redirect address or a switch changed by hand in Keycloak is reported |
| **CI-N6, changed** | Section 6 |

CI-N11 also goes into S101's acceptance kit.

## 9. What was checked

The Technical Architect ran U1 to U5 on Keycloak 26.8.1 with our realm file. The Postgres specialist ran U6 on PostgreSQL 16.10 with our migrations.

| # | Result |
|---|---|
| **U1** | **Confirmed.** A signed-in user was sent to the extra address with a code and saw no page |
| **U2** | **Holds for the clients our code creates,** but only by default. A client registered with device login on got tokens. D17 closes this |
| **U3** | **Confirmed.** No name and no email (section 4) |
| **U4** | **Confirmed.** Only an exact match works, capitals included |
| **U5** | **Confirmed, and worse than assumed.** The real issuer gives no protection (section 5) |
| **U6** | **Confirmed** from query plans (section 7) |

**Still not verified:** D8's migration; device login and CIBA for `nava-web` and the other clients (CI-N21 will show it; the realm files don't switch them on); the attack of section 5 run through `nava-core` as a whole, and with SAML.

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
- **ADR-017-A1 also raises the stakes.** Whoever controls a company's sign-in server could then sign in as a named manager and read colleagues' tickets, not only one person's. The rating stays Medium (Security), because that needs more steps. D9 to D12 should be built before company sharing is switched on for anyone.
- **ADR-007-A3 is built first.** Both change the registration route and the registry. Its test CI-E5 will use a `browser` client, which will then need an offer and an approval.
- **D14 and D18 need S95,** which creates `tenant_idp_settings` and the drift check. The rest doesn't.
- **ADR-016-A1:** adding redirect addresses to the reviewed expected-items file stays. It is a second record that the operator service can't write.
- **All of it is built before S101 is accepted.**

## 12. Options considered

| Option | Why it lost |
|---|---|
| **Only check origins** (Security's recommendation alone) | It misses a second address on the same host. Kept as rule 2 of D4 |
| **Only send the lists back** | An administrator who clicks through approves everything. Kept as rule 1 of D4 |
| **Show the addresses to any administrator who knows the application's id**, without offers (runner-up) | One route and one table less. But an id is easy to guess, and the addresses would show who else is a customer. The Technical Architect checked three cheaper ways to store offers; each breaks another decision |
| **Let `nava_app` read all address lists, and limit them in code** (rev 0) | One forgotten join would show every customer's addresses |
| **Allow no approval before the handover** | Our product would have to know that a handover happened, and a customer couldn't test their website during setup |
| **Turn on Keycloak's consent page** | It names the application, not the address, and asks the user, who can't judge it. After one yes it may not ask again |
| **Allow edits, with a new approval each time** | Our service would need the right to edit every client in Keycloak, which was refused in TICK-814's security review |
| **Let existing applications run on and ask later** | The unseen address stays in use until someone answers |
| **An approve button for the staff sign-in server** | Whoever controls the server can press it |
| **Administrators enter the addresses themselves** | Better in the long run. But they'd need a way to create clients in Keycloak, which ADR-007 leaves out of version 1. Look at it again if registrations become frequent |

## 13. Risks we would accept

| # | Residual | Rating | Owner | Look again when |
|---|---|---|---|---|
| **R1** | An administrator approves without reading. For host applications rule 2 still protects them; for a company connection nothing does | Low for host applications, **Medium** for company connections | Security & Multi-Tenancy Reviewer | First wrong approval |
| **R2** | A page on an approved address passes the sign-in on to another site. We can't see that | Low | Solution Architect | First case |
| **R3** | The staff sign-in server depends on people doing the handover check | High until it has passed for a tenant, then Low | Security & Multi-Tenancy Reviewer | A tenant goes live without it |
| **R4** | An operator who is an administrator during setup can approve their own addresses, until step 3 of the handover | Medium until the check has passed, then Low | Security & Multi-Tenancy Reviewer | As R3 |
| **R5** | An operator offers an application to the wrong tenant, which then sees its addresses. There is no way to take an offer back | Low | Solution Architect | First case |
| **R6** | Keycloak will remove the way we create clients without the right to edit them (it logs `KC-SERVICES0112`). D7 relies on it | Low | Technical Lead | **Before** any Keycloak upgrade that removes it |
| **R7** | An unapproved application still tells an operator a user's internal id and tenant id | Low, my proposal | Security & Multi-Tenancy Reviewer | The token gains a name or email |

**R6 also goes into the list of pinned versions,** with the Technical Architect's text. The plan names who adds it.

## 14. Response, round 1

**Every blocking item and every ruling is accepted.** Nothing is rejected. Two points are built slightly differently from the suggestion, marked ◆.

### Blocking items and CTO rulings

| Item | What changed | Where |
|---|---|---|
| **Postgres B1** · all addresses readable | The offer row holds the lists under row-level security. `nava_app` reads only a hash of the registry's lists. A foreign key keeps offer and registry equal, and the gate compares hashes. I added a `CHECK` against NULL or empty entries, because the hash skips NULLs | D1, D2, D5, §7, CI-N17, CI-N22 |
| **Postgres B2** · forged approval entry | Own subject type `external_connection_approval`, with the approval's own `version` | D16, §7, CI-N17 |
| **Postgres B3** · writes without an audit entry | `confirmed_*` joins the trigger and the list of audited columns. Offers go into the operators' log, subject `tenant` | D16, §7, CI-N23 |
| **Security B1** · setup approvals survive the handover | The customer's own administrator withdraws all of them and approves again, after the other administrators are removed. Lists show who approved and when. Disabling erases the approval, so enabling again needs the full lists | D3, D4, D9, D13, §5, R4, CI-N19 |
| **CTO** · device login | The three switches are set to off, and a client with one on isn't adopted | D17, CI-N20 |
| **CTO** · every Keycloak client | CI test over all clients in the realm, `nava-web` included. The drift check looks for it too | D17, D18, CI-N21 |
| **CTO** · section 5 and D13 | Token and key addresses are compared with what the customer's own issuer publishes, plus the client id the customer sends | D13, §5 |

### Non-blocking points

| Item | Answer |
|---|---|
| **Technical Architect 2** · D5 text, drift check | Adopted: D5, D18, CI-N25 |
| **Technical Architect 3** · order of the comparison | Adopted: §5 |
| **Technical Architect 4** · lower-case host names | Adopted: D6 |
| **Technical Architect 5** · pin list | Adopted: R6 |
| **Security** · `sso_only` before approval | Adopted ◆: also refused when an existing connection is enabled again, or changes its server, without approval. Otherwise the same lock-out is possible that way |
| **Security** · `admits_new_people` | Adopted ◆: part of the approval, but switching it on later doesn't stop the connection. Only new people wait, because the change doesn't concern those who already sign in |
| **Security** · D5 and manual changes | Adopted, as Technical Architect 2 |
| **Security** · additions to section 5 | Adopted: client id, issuer sent by the customer, email domains, first administrator, unused invitations |
| **Security** · ratings | Used as given: §5, §6, §11, R1, R3, R4 |
| **Postgres N1** · lengths | Adopted: D6 |
| **Postgres N2** · `CHECK` and NULL | Adopted: §7 |
| **Postgres N3** · migration order | Adopted: D8 |
| **Postgres N4** · four queries, `sso_only` joins unchanged | Adopted: §7 |
| **Postgres N5** · `db/tenant-tables.yaml` | Adopted: §7 |
| **Postgres** · lock during approval | Adopted: section 3, company connections |

### To re-check

| Reviewer | Only this |
|---|---|
| **Postgres** | B1 to B3 in D1, D2, D16 and §7 |
| **Security** | B1 in D13 and §5; the two ◆ answers; R7's rating |
| **Technical Architect** | D17 and D18 |
