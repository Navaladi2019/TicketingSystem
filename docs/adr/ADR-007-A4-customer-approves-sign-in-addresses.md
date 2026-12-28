---
type: adr-amendment
id: ADR-007-A4
title: "Amendment A4 to ADR-007: a customer approves every sign-in address our staff set up for it"
status: ACCEPTED
date: 2026-12-28
issue: TICK-1874
rfc: "RFC-061 rev 1 (docs/adr/ADR-007/A4/rfc/RFC-061-customer-approves-sign-in-addresses.md; rev 0 in rfc/rev-0/). ADR-024-E3 came from a different RFC-061: both were numbered at the same time"
supersedes: none
amends: "[[ADR-007-embedding-widget-and-sdk]] D2, D13; [[ADR-007-A3-operators-create-no-ticket-sign-in]] A3-6, A3-7, A3-11, CI-N6; [[ADR-017-outside-users]] D11; [[ADR-017-E3-company-sign-in-steps]] E3-1, E3-6, E3-8; [[ADR-016-A1-operator-service-least-access]] A1-10 (who reads tenant_idp_settings) and what the drift check compares"
evidence: "docs/adr/ADR-007/A4/spikes/ (Keycloak 26.8.1, PostgreSQL 16.10); docs/adr/ADR-007/A4/critique/"
deciders: "Solution Architect (author); Technical Architect, Postgres & Data Modeling Specialist, Security & Multi-Tenancy Reviewer (round 1, then APPROVE on the re-check); CTO (rulings on device login, on covering every Keycloak client, and on comparing the token and key addresses)"
---

# ADR-007 amendment A4: a customer approves every sign-in address our staff set up for it

**Status: ACCEPTED, 2026-12-28**, by the Solution Architect, after the comprehension check. The Technical Architect, the Postgres & Data Modeling Specialist and Security approve. Nothing is built yet. It amends [ADR-007](ADR-007-embedding-widget-and-sdk.md), which decides how a customer's website shows our pages.

> **Corrected by [ADR-007-E3](ADR-007-E3-a4-saml-answer-issuer.md)** (PROPOSED, 2026-12-28): for SAML, the handover check also compares `idpEntityId`, the name of the system that issues the sign-in answer. Changed below in the table, the point after it, and R6.

**What changes:** when our staff set up a web address that takes part in signing in a customer's users, the customer's administrator sees that exact address. For a customer's website that shows our ticket pages, and for the button on the support page with which people sign in through their own company, nothing works until the administrator has approved it. For the customer's own staff sign-in, the customer checks every address with us before going live.
**Why:** our staff can add an address of their own that the customer never sees. A user's sign-in can then be sent to that address, and whoever receives it can read what that user can read. The customer never approved that address, and gets no list of what was read.
**What you'll see when it's done:** an administrator opens a list of websites and company sign-ins, each with its full addresses and an approve button. Until they approve one, nobody can read or change a ticket through it, even after signing in.

> **This stops things that work today.** When this version is installed, every website that shows our pages and every company sign-in stops. Company sign-ins need the administrator's approval. Websites must first be registered again by our staff, with their addresses, because we never stored them; then the administrator approves them. No production installation exists, so no live customer is affected.

**Codes used below**
- **Tenant** = one customer. **Operator** = one of our staff. **Administrator** = the tenant's own administrator.
- **Host application** = a customer's website that shows our pages to its signed-in users (`kind: browser`); it can serve several tenants, and each one approves it for itself. **Redirect address** = where the sign-in system sends a user back to after signing in. **Origin** = the start of a web address: `https://`, host name, port.
- **Keycloak** = our sign-in system for tenants' staff; a **client** is one program registered in it, and `nava-web` is our own web app's. **Realm file** = the settings Keycloak is installed with. **Registry** = table `embedding_client_registry`, one row per registered host application. **Enable** = the administrator switches an application on for their tenant, which is a row in `embedding_client`. **Client gate** = the check on every request that the application is in the registry and enabled. All three exist today, but none of them holds or shows the addresses. **Support page** = the page where people outside the tenant, such as its customers, ask for help.
- **Company connection** = a link between a tenant's support page and one company's sign-in server (`external_connection`). **Issuer** = the address that names such a server. **`sso_only`** = the operator's switch "people at this company can't use an emailed code". **`admits_new_people`** = the operator's switch "people we don't know yet may sign in", which exists only on the tenant's own sign-in, not on a customer company's.
- **Staff sign-in server** = the tenant's login system for its own staff, entered at setup (`identity_provider`). **Handover check** = what the customer confirms before going live ([A3-11](ADR-007-A3-operators-create-no-ticket-sign-in.md)).
- **Device login** and **CIBA** = two ways to sign in that use no redirect address; **token exchange** = swapping one token for another. **Drift check** = the command of [ADR-016-A1](ADR-016-A1-operator-service-least-access.md) that compares Keycloak with our records. **Hash** = a short fingerprint of the address lists.
- **`nava-core`** = the API customers use; **`nava_app`** = its database role. **`nava-onboard`** = the service operators use; **`nava_onboard`** = its role. **`nava-portal`** = the support page's sign-in service; **`nava_portal`** = its role.
- **S95** (TICK-1731) builds ADR-016-A1. **S101** (TICK-1774) = staff access that the customer approves and sees in a log. **TICK-1897** plans ADR-007-A3. **ADR-017-A1** (PR #1532, not accepted) = named managers read their company's tickets. **CI-…** = tests. **AR-…** = rows in the [accepted risks register](../security/accepted-risks.md).

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1 to I9 ("Invariants", below).

## Decision

**A token doesn't say through which address it was obtained.** So we can't refuse one bad address and let the others work: for each tenant, a host application is refused as a whole until that tenant has approved all its addresses. One tenant's missing approval doesn't affect another.

### Host applications

| # | Decision |
|---|---|
| **A4-1 · stored** | The registry keeps every redirect address and web origin, with a hash the database computes from them. `nava_app` may read only the hash. |
| **A4-2 · offered** | An operator offers an application to a named tenant. The offer holds the full lists under row-level security, and the database refuses one that differs from the registry. An administrator sees and enables only what was offered to their tenant; anything else is the same 404 as an unknown id. |
| **A4-3 · shown** | An administrator lists the offered applications with every address in full, the state, and who approved it and when. |
| **A4-4 · approved** | Enabling needs both: (1) the administrator sends back the full lists, equal to the offer's; (2) the origin of every one is in `allowed_origins`, which the administrator types. **The screen must not fill in `allowed_origins`,** or the second rule checks nothing. Disabling needs neither, and erases the approval. |
| **A4-5 · every request** | The client gate also compares the approved hash with the registry's. Missing or different: `403 client_not_enabled`. It compares two of our own records; a change made by hand in Keycloak is found by the drift check (A4-16). |
| **A4-6 · stricter addresses** | Registration refuses a redirect address with a query string, a host name that isn't lower-case ASCII, or an origin an administrator couldn't list. At most 512 characters for a redirect address, 255 for an origin. |
| **A4-7 · no changes** | Addresses never change. A new one means a new application id, offered and approved like the first. |
| **A4-8 · existing ones stop** | One migration retires every active `browser` row. |

### Company connections

| # | Decision |
|---|---|
| **A4-9 · shown and approved** | The administrator's list adds the issuer, the client id, and who approved it and when. They approve or withdraw the exact values in a new table that `nava_onboard` can read but not write. |
| **A4-10 · unusable until then** | A connection works only while the approved issuer and client id equal the current ones: for the button, the typed address, the start, the callback **and every request of an existing session**. The upgrade approves none. |
| **A4-11 · `sso_only`** | An operator's `POST` or `PUT` is 422 if it would leave a connection enabled with `sso_only` on while its current issuer and client id aren't approved. Only a connection already in that state may stay in it, with the same issuer and client id. Switching off always works. A connection that has it on **keeps blocking emailed codes** while it waits for approval or after a withdrawal. |
| **A4-12 · `admits_new_people`** | On the tenant's own sign-in, this setting is part of the approval. It counts as on only if both the operator's setting and the approval say so; otherwise the tenant's registration setting decides (E3-8). Switching it on later doesn't stop the connection. **A customer company's connection has no such setting:** its new people get in once the connection is approved. |

### Staff sign-in server

| # | Decision |
|---|---|
| **A4-13 · handover check** | The check of A3-11 compares **every setting** below, in the order below, not one address. |
| **A4-14 · shown, not approved** | Administrators can read those settings in our console. There is **no approve button**: whoever controls that server can sign in as the administrator and press it. |

### All of them

| # | Decision |
|---|---|
| **A4-15 · no sign-in without a redirect address** | Creating a host client sets device login, CIBA and token exchange to off, and a client with one of them on is never adopted. **Both realm files are changed to set all three to off explicitly for every client, `nava-web` included; today they are off only by Keycloak's default.** Tokens of `nava-web` skip the client gate, so one obtained by device login would go round this whole design. |
| **A4-16 · drift check** | It also compares every host client with the registry: `redirectUris`, `webOrigins`, `directAccessGrantsEnabled` and the three switches. For every other client it reports device login or CIBA that is on. |
| **A4-17 · our own console only** | Approving refuses a token issued to a host application: `403 client_not_allowed`. |
| **A4-18 · recorded** | Each approval and withdrawal writes one entry with the full addresses in the tenant's log; for connections under a subject type of its own, `external_connection_approval`. An offer goes into the operators' log. The database refuses each of them without its entry. **`nava_onboard` can't write an approval entry once a tenant is no longer being set up.** During setup it can; that gives no access, and step 3 below replaces every approval made then. |

```mermaid
sequenceDiagram
  participant O as Operator
  participant N as nava-onboard
  participant A as Administrator
  participant C as nava-core
  participant U as User
  O->>N: register the application, then offer it to the tenant
  U->>C: request with a token from this application
  C-->>U: 403 client_not_enabled
  A->>C: list the applications, with every address
  A->>C: enable, sending the same addresses and own origins
  C->>C: compare with the offer, then save the hash and log
  U->>C: request with a token from this application
  C-->>U: 200
```

## The handover check

**Why one address isn't enough.** At setup, an operator can enter the customer's real login page and put their own server in the token and key fields. In the spike, such a server signed in to a test customer. It still worked with the customer's real issuer entered.

| Type | Decides who can sign in: compare first | Compare as well |
|---|---|---|
| **OpenID Connect** | `tokenUrl`, `jwksUrl`, `userInfoUrl`, `clientId` | `authorizationUrl`, `logoutUrl`, `metadataDescriptorUrl`, `issuer` |
| **SAML** | `idpEntityId`, the fingerprint of every `signingCertificate`, `metadataDescriptorUrl`, `principalType`, `principalAttribute` | `entityId`, `singleSignOnServiceUrl`, `singleLogoutServiceUrl` |
| **Both** | email domains, the first administrator's address, unused invitations | |

- **For OpenID Connect, the customer sends its issuer and client id** from its own system. We read the settings published by **the issuer it sent, never the one we stored**, and compare each address. The client id is needed because some providers, Google for example, use the same addresses for all customers.
- **For SAML, two names look alike.** `entityId` is our own name, as the customer's system knows us. **`idpEntityId` is the name of the customer's system,** and must equal the `entityID` in the metadata file the customer sent. If it is missing, Keycloak doesn't check who issued a sign-in answer, so **empty is never accepted**. No SAML customer goes live until the value is in Keycloak and the whole check has passed with it ([ADR-007-E3](ADR-007-E3-a4-saml-answer-issuer.md), which also covers a name that several customers of one provider share).
- **An empty setting is compared too.** Compare what Keycloak has now, not what the operator typed.
- **Somebody other than the person who did the setup compares,** through a contact we already had.

**In this order:**
1. Remove every administrator who isn't the customer's, and every unused invitation it doesn't recognise.
2. Compare the staff sign-in server. If anything differs, stop until it is fixed.
3. **One of the customer's own administrators disables every host application and withdraws every company connection,** then approves again those it wants, from the full addresses. Otherwise an approval that an operator gave during setup would live on.
4. The app keys, as in A3-11.

Steps 1, 2 and 4 are planned in TICK-1897. Step 3 belongs to this ADR's plan. **No tenant goes live with real data before the check has passed.**

## What changes in ADR-007-A3

| Route | Mark until this is built | Mark afterwards |
|---|---|---|
| `registerEmbeddingClient` | `open:TICK-1874` | `confirmed` |
| `createExternalConnection`, `putExternalConnection` | `open:TICK-1874`, both | `confirmed` |
| `onboardTenant` | as A3-7 | `handover` |
| The offer route (new) | | `none` |

- **Correction to A3-6:** the `PUT` is open too, not only the `POST`. It can change the server until someone has signed in through it.
- **`confirmed`** = an operator can set it, but it reaches nothing until the administrator has approved its exact value. This is A3-6's second exception, beside support access.
- **CI-N6:** `open` is no longer allowed. A `confirmed` route without a test that sign-in is refused before approval fails. `handover` routes are listed as "checked by people", never as passed.

## Database and API

| Table | Change | Rights |
|---|---|---|
| `embedding_client_registry` | `redirect_uris`, `web_origins` (`text[]`); `addresses_sha256`, generated; unique `(client_id, addresses_sha256)`; `CHECK (kind <> 'browser' OR state <> 'active' OR COALESCE(cardinality(redirect_uris), 0) >= 1)` | `nava_onboard` inserts and reads; `nava_app` reads the hash, never the lists; the drift check's role `nava_drift` reads the lists. Nobody updates |
| `embedding_client_offer` (new) | Key `(tenant_id, client_id)`; both lists `NOT NULL`, the same generated hash, `offered_by`, `offered_at`; foreign key `(client_id, addresses_sha256)` to the registry | `nava_onboard` inserts and reads, `nava_app` reads |
| `embedding_client` | `confirmed_sha256`, `confirmed_by`, `confirmed_at`; `CHECK (state <> 'enabled' OR all three are set)`, left `NOT VALID` because rows for retired applications stay | `nava_app` writes; `nava_onboard` has no rights |
| `external_connection_approval` (new) | Key `(tenant_id, connection_id)`; `issuer`, `client_id`, `admits_new_people`, `state`, `version`, `decided_by`, `decided_at` | `nava_app` writes; `nava_onboard` and `nava_portal` read |
| `external_connection`, `tenant_idp_settings` (S95) | None | `nava_app` also reads `issuer` and `client_id` of the first, and its own tenant's rows of the second, which holds no client secret |

- **Both new tables have forced row-level security.**
- **A `CHECK` on both address tables refuses a NULL, an empty entry and a line break inside an entry.** Without it, two different lists could have the same hash (tested).
- **`nava_onboard` needs `EXECUTE` on the hash function,** because the database computes the hash as the role that inserts the row.
- **A missing approval must read as "no":** both checks use `(…) IS NOT TRUE` to refuse.
- **Audit at commit:** the three `confirmed_*` columns join `embedding_client`'s trigger and `db/audited-tables.yaml`; the new tables get entries there and in `db/grants.yaml`. `db/tenant-tables.yaml` follows when ADR-021 creates it.
- **Four queries gain the approval:** `connectionSQL`, `domainConnectionSQL`, `buttonsSQL`, `checkSQL`. The `sso_only` joins in `checkSQL` and `visitorSQL` stay as they are.
- **Approvals and operators' changes to connections take the same outside-access lock.**

**API test scenarios.** Every operation also has: each documented status, invalid input writes nothing, another tenant's id is refused. Paths are below `/api/v1`.

| Operation | Scenarios |
|---|---|
| `POST /operator/embedding-clients` | 201 stores the addresses. 400 for each case of A4-6, nothing in Keycloak or the database. Same key again: one row. 409 for an existing id, or a Keycloak client with one of A4-15's switches on |
| `PUT /operator/embedding-clients/{client_id}/tenants/{tenant_id}` (new) | 204; again: 204, one row, one log entry. 404 unknown or retired application, unknown tenant. A customer's token is refused |
| `GET /embedding-clients` (new) | 200 with the tenant's own offers only. 403 for anyone but an administrator |
| `PUT /embedding-clients/{client_id}` | 200. 422 `embedding_client_invalid` when a list is missing or different or an origin isn't listed. Disabling needs no lists. 404 when not offered. 403 `client_not_allowed`. Today's 412 and 428 stay |
| `GET /external-connections` | 200 with issuer, client id, approval, who and when. Never the secret's name |
| `PUT /external-connections/{id}/approval` (new) | 200; again: 200, one log entry. 409 `connection_changed` when the values aren't the current ones. 404. 403 `client_not_allowed` |
| `POST`, `PUT /operator/external-connections` | 422 `invalid_external_connection`, pointer `/sso_only`, for A4-11. Other changes and switching off work. Today's scenarios stay |
| `GET /settings/staff-sign-in` (new) | 200, never a secret. 404 when none is recorded. 403 for anyone but an administrator |

## The upgrade

1. **Tell each affected administrator** the date, and what they will have to approve.
2. **Stop the old `nava-onboard`.** It would create Keycloak clients that the database then refuses.
3. **Migrate,** in the order ADR-007-A3 tested, with `migration:adr-007-a4` as the log actor: add the new `CHECK` as `NOT VALID`, retire and log the rows, validate. **This migration hasn't been run.**
4. **Start the new `nava-onboard`, `nava-core` and `nava-portal`.** Only then are connections without an approval refused.
5. **Delete the old clients in Keycloak by hand,** as in ADR-007-A3. Never delete a retired registry row.

**Rolling back** leaves the applications retired. But an older `nava-core` and `nava-portal` don't know approvals, so unapproved company connections would work again.

## Order of work

- **After ADR-007-A3 is built:** both change the registration route and the registry. CI-E5's `browser` client will then need an offer and an approval.
- **A4-14 and A4-16 need S95.** The rest doesn't.
- **Before S101 is accepted,** and before company sharing (ADR-017-A1) is switched on for anyone. ADR-017-A1's text needs no change. Both change `checkSQL`, so they aren't built at the same time.

## Tests

| # | Test |
|---|---|
| **CI-N11** | **A token obtained through an address the administrator never saw is refused.** Real Keycloak: register one good and one extra address, sign in through the extra one, call `nava-core`: 403. Approve without the extra address: 422, and the token is still 403. Also in S101's kit |
| **CI-N12** | Each rule of A4-4 alone: an extra address on an unknown host, and one on a host the administrator listed |
| **CI-N13** | The gate refuses when the approved hash is missing or differs from the registry's, written directly in the database |
| **CI-N14** | Upgrade: an enabled application and a used connection stop on the next request, with older tokens and sessions |
| **CI-N15** | Tenant B can't see or enable an application offered to tenant A, nor tell it from an unknown id |
| **CI-N16** | Connection before approval: no button, a typed address leads nowhere, start and callback refused. After approval it works. After a withdrawal or a new issuer, a live session gets 401 |
| **CI-N17** | **On an active tenant,** as `nava_onboard`: writing an approval, an audit entry for one, or a changed address is `42501`. An offer that differs from the registry is `23503`. A NULL, an empty entry or a line break inside one is `23514` |
| **CI-N18** | An administrator's token from a host application can't approve anything |
| **CI-N19** | Handover: administrator A approves an application with an extra address and is removed. B sees A as the approver, and every address. After B disables it, the old token gets 403, and enabling again needs the full lists. The same for a connection |
| **CI-N20** | A client created first with device login, CIBA or token exchange on isn't adopted (`ErrClientConflict`) |
| **CI-N21** | Every client in the realm, read from the running Keycloak: starting device login or CIBA is refused. **And the setting itself:** in both realm files, and on a host client our code has just created, all three switches are present and `false`. Missing fails |
| **CI-N22** | As `nava_app` for tenant A: the registry's lists are `42501`; tenant B's offers return no rows |
| **CI-N23** | A changed `confirmed_*` column, an approval or an offer without a log entry fails at commit |
| **CI-N24** | A4-11's 422. On the tenant's own sign-in, `admits_new_people` switched on after approval: an existing person signs in, a new one gets what the registration setting says. New people of a customer company get in once it is approved |
| **CI-N25** | Drift check: a redirect address or a switch changed by hand in Keycloak is reported |
| **CI-N6** | As changed above |

## Consequences

- **One more step** for each host application and company connection, and one new screen for administrators.
- **One contract breaks:** enabling a host application without the address lists is 422.
- **A website that changes its address needs a new application id.**
- **`sso_only` can lock people out** after the upgrade or a withdrawal, until the connection is approved. The screen says who.
- **An unapproved application still exists in Keycloak.** An operator can get a token from it that opens nothing, but can be read (R5).

## Invariants

| Invariant (ADR-001) | Effect |
|---|---|
| I1 tenant wall | Holds. Offers and approvals are tenant rows; no tenant can read another's addresses |
| I2 tenant from a verified source | Holds. The approving tenant comes from the token |
| I3 least rights | Stronger. An operator's setting reaches tickets only after the tenant approves it |
| I4 one write path, I7 safe to repeat | Hold. Each approval commits with its log entry; a repeat writes nothing new |
| I5 one authorization layer | Holds. The client gate and the session check decide |
| I8 contracts | One break, named above |
| I6 workflows, I9 chains | Not touched |

## Risks and residuals

**AR-TICK-1835-03 stays open on each installation until this has shipped there.** Both its routes are now Medium: Security raised company sign-in from Low.

**AR-TICK-1835-01, staff who set up a customer.** Its staff sign-in server is **High until the tenant has passed the handover check, then Low** (Security). Low needs all three: every setting compared, against what Keycloak has now, by someone other than the person who did the setup. An operator who approves their own addresses during setup is **Medium, then Low** after step 3.

| # | Residual | Rating | Owner | Revisit trigger |
|---|---|---|---|---|
| **R1** (AR-TICK-1874-01) | An administrator approves without reading. Rule 2 of A4-4 still protects host applications; nothing does for a company connection | Medium for connections, Low for applications | Security & Multi-Tenancy Reviewer | First wrong approval |
| **R2** (AR-TICK-1874-02) | A page on an approved address passes the sign-in on to another site. We can't see that | Low | Solution Architect | First case |
| **R3** (AR-TICK-1874-03) | An operator offers an application to the wrong tenant, which then sees its addresses. An offer can't be taken back | Low | Solution Architect | First case |
| **R4** (AR-TICK-1874-04) | Keycloak will remove the way we create clients without the right to edit them (it logs `KC-SERVICES0112`). A4-7 relies on it | Low | Technical Lead | **Before** any Keycloak upgrade that removes it |
| **R5** (AR-TICK-1874-05) | An unapproved application still tells an operator a user's internal id and tenant id, but no name or email | Low (Security) | Security & Multi-Tenancy Reviewer | The token gains a name or email |
| **R6** (AR-TICK-1934-01) | Setup can't store `idpEntityId`, so for a SAML customer only the handover check makes sure that it is set. If it is missed, and the customer's provider signs for several customers with one key, someone at another of them can sign in as this customer's staff ([ADR-007-E3](ADR-007-E3-a4-saml-answer-issuer.md)) | Medium (Security) | Security & Multi-Tenancy Reviewer | Open until setup requires the setting |

**Not tested:** the migration of A4-8; the staff sign-in attack through our own API as a whole, or with SAML; device login and CIBA for the confidential clients of the production realm file, and for `nava-api` and `broker` (CI-N21 covers them).

## Rejected options

| Option | Why |
|---|---|
| Only check origins | Misses a second address on the same host. Kept as rule 2 |
| Only send the lists back | An administrator who clicks through approves everything. Kept as rule 1 |
| No offers: show the addresses to any administrator who knows the id (runner-up) | Ids are easy to guess, and the addresses show who else is a customer. Three cheaper ways to store offers each break another decision ([critique](ADR-007/A4/critique/technical-architect-round1.md)) |
| Let `nava_app` read all lists and limit them in code | One forgotten join shows every customer's addresses (tested) |
| Keycloak's consent page | It names the application, not the address, and asks the user, who can't judge it |
| Allow edits with a new approval | Our service would need the right to edit every Keycloak client |
| Let existing applications run on and ask later | The unseen address stays in use until someone answers |
| An approve button for the staff sign-in server | Whoever controls the server can press it |
| No approval before the handover | The product would have to know that a handover happened, and a customer couldn't test its website during setup |

**Dissent:** none.

## Competitive Gate (ADR-008)

[ADR-008](ADR-008-competitive-gate.md) asks of every decision whether it makes us measurably better than Salesforce, ServiceNow or Freshworks, and whether it repeats one of their known problems.

**Result:** PASS
1. **Axis moved:** none. It adds one step for the customer's administrator.
2. **Pain points:** avoids none in the register, and risks repeating none.
3. **Measured by:** not applicable, because no claim is made.
4. **Parity:** security isn't traded away; I3 gets stronger.
