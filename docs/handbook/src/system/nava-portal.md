---
title: "nava-portal"
section: system
status: in-progress
sources: [compose.yaml, cmd/nava-portal/main.go, internal/portal/portal.go, internal/portal/store.go, internal/portal/puzzle.go, internal/portal/code.go, internal/portal/role.go, internal/mail/mail.go, internal/mail/smtp/smtp.go, internal/portalbundle/portalbundle.go, internal/platform/config/portal_service.go, internal/platform/config/portal.go, internal/portalcookie/portalcookie.go, internal/portalhost, api/portal.openapi.yaml, deploy/compose/compose.portal.yaml, docs/operator/support-portal.md, portal/src/App.tsx, portal/src/solver.ts, sdk/ts/src/portal.ts, internal/portal/company.go, internal/portal/company_store.go, internal/portal/oidc, docs/architecture/company-sign-in.md, internal/portal/guest.go, internal/guestcode/guestcode.go, docs/architecture/guest-tickets.md, portal/src/screens/GuestRaise.tsx, portal/src/screens/TicketCode.tsx]
adrs: [ADR-017, ADR-017-E1, ADR-017-E2, ADR-017-E3, ADR-017-E4, ADR-017-E5]
stories: [S70, S71, S72]
tables: [portal_address, external_access_settings, external_identity, external_invitation, external_challenge, external_code_day, external_bot_proof, external_session, external_consent, external_customer_domain, external_connection, external_login_state]
packages: [cmd/nava-portal, internal/portal, internal/portalbundle, internal/mail, internal/portalcookie, internal/portalhost, internal/portal/oidc, internal/sharedissuer, internal/guestcode]
invariants: [I2, I3]
tests: [TestConfigHasOnlyItsFields, TestAddressesThatAreNoPortalLookAlike, TestNetworkCeiling, TestDailyCap, TestAddressLimits, TestFiveTries, TestWhereACodeWorks, TestConsent, TestWrongRoleServesNobody, TestQueueIsBounded, TestMailFollowsTheReply, TestSendRefusesARelayWithoutTLS, TestEmbeddedServes, TestSignInLog, TestTICK1534GrantsAreExactlyThese, TestCompanySignIn, TestSignInSavesTheAddress, TestAddressThatCannotBeSavedFailsTheSignIn, TestCompaniesArePublicOnly, TestCallbackTakesTenSeconds, TestSettingsAreShared, TestSlowCompanyHoldsNobodyUp, TestSessionLength, TestCompanyOnlyDomainGetsNoCode, TestSecretNamedPipe, TestStartGuest, TestLookUpGuest, TestGuestPuzzleIsSpent, TestGuestLookupLimitOfANetwork, TestGuestLookupLimitOfATenant, TestALookupNeverOutlivesItsCode, TestCodeKeyNeverPrints]
---

The sign-in service of [outside users](../stories/s70.md), and the support page they use. It proves who someone is, with an emailed code or through [their company's sign-in](#company-sign-in-s71), and starts a session. It also starts [guests](#guests-s72), who prove nothing and get a secret code. It cannot read a ticket: after sign-in the browser calls [nava-core](nava-core.md#portal-addresses-s70) on the same address.

| | |
|---|---|
| Network | `internal` |
| Listeners | `:8082` for the reverse proxy only (`NAVA_PORTAL_ADDR`), `:9090` admin |
| Host port | none. The development overlay adds a proxy on `127.0.0.1:18083` |
| DB role | `nava_portal` through PgBouncer, 5 connections |
| Talks to | pgbouncer; the operator's SMTP relay; the sign-in systems of connected companies (public addresses only, ports 443 and 8443); otel-collector |
| Introduced by | S70, TICK-1536 |

```mermaid
flowchart LR
  b["Customer's browser<br/>acme.portal.example.com"] --> p["Operator's reverse proxy"]
  p -->|"/portal, /portal/…"| n["nava-portal :8082"]
  p -->|"everything else"| c["nava-core :8080"]
  n -->|nava_portal| d[("PostgreSQL")]
  c -->|nava_app| d
  n -->|SMTP| m["mail relay"]
  n -->|https| i["a company's sign-in system"]
```

## What it serves

The contract is `api/portal.openapi.yaml`, apart from the main API's.

| Operation | Route | What it does |
|---|---|---|
| `getPortalConfig` | `GET /portal/config` | What the page shows: tenant name, support contact, links, consent text, banner and which methods are on. Never the accepted domains |
| `getPortalPuzzle` | `GET /portal/puzzle` | A small calculation for the browser, against bots |
| `requestPortalCode` | `POST /portal/code` | Asks for a code. The answer is 202 for every address, except that a domain that signs in through a company gets 200 with the connection's id |
| `verifyPortalCode` | `POST /portal/code/verify` | `signed_in` with a session cookie, or `pending` with none |
| `startPortalCompanySignIn`, `continuePortalCompanySignIn` | `GET`, `POST /portal/sso/start` | Sends the browser to the company; the `POST` follows the consent page |
| `finishPortalCompanySignIn` | `GET /portal/sso/callback/{connection_id}` | Checks the company's answer and signs the person in |
| `startPortalGuest` | `POST /portal/guest` | Makes a guest, shows their code once and starts a session (S72) |
| `lookUpPortalGuest` | `POST /portal/guest/lookup` | Takes a guest's code and starts a session (S72) |
| `logoutPortal` | `POST /portal/logout` | Ends the session |

Every other `GET` under `/portal/` is the page itself, built from `portal/` and embedded in the image. It loads nothing from another address (`internal/portalbundle`).

**Checks on every request, in order:** the host is a support address and the peer is a trusted proxy (else 404); the network is under its limit (429); the database role is confirmed (500); a write carries this address as its `Origin` (403). Then, for these operations, the tenant must have a live address, be active and have outside access on. Otherwise the answer is one identical 404, and the page says it isn't available.

## The puzzle

The browser looks for a value whose SHA-256, together with the puzzle, starts with 18 zero bits (`NAVA_PORTAL_PUZZLE_BITS`). A puzzle:

- lives 5 minutes, by the database's clock;
- works once. Its hash is stored, so a second solution of the same puzzle is a replay;
- works at one tenant. The signature covers the tenant.

## The code

| Rule | Value |
|---|---|
| Form | 8 characters from 32, with no look-alikes. Case, spaces and hyphens don't matter |
| Life | 10 minutes, one use, 5 tries |
| Where it works | Only in the browser that asked, at that tenant, for that exact address |
| What we store | An HMAC of the code, never the code |
| Session | At most 168 hours, or 8 for a company sign-in (`TestSessionLength`), and 12 idle hours. The database holds only a hash of the cookie's secret |

The first sign-in creates the person: an external `principals` row and an `external_identity`. Two first sign-ins at once make one person.

## Company sign-in (S71)

[S71](../stories/s71.md), [ADR-017-E3](../adr/adr-017-e3.md). The operator connects a company's OpenID Connect system to one tenant ([how](../operations/support-portal.md#connect-a-companys-sign-in-system-s71)). The steps are drawn in [the story](../stories/s71.md#flow); the code is explained in [`docs/architecture/company-sign-in.md`](../../../architecture/company-sign-in.md).

| Rule | Value |
|---|---|
| An attempt | 10 minutes, one use, in the browser that began it, at the connection it began at |
| Who is let in | For a customer company's connection, addresses at its accepted domains; with Google, its `hd` claim must also name one of them. For the tenant's own, the connection states whether new people are let in at once. If not, the tenant's registration setting decides: open lets them in, approval makes them wait, invite-only refuses them |
| Time for a company to answer | 5 seconds a call, 10 for the whole return |
| The company's settings and keys | Kept up to an hour; a failure is remembered for 30 seconds |
| `sso_only` | No emailed code works at that company's domains |
| Client secrets | Files only this service reads. The database holds the name |

- **A slow company holds up nobody else.** No database connection is held during a call to it (`TestSlowCompanyHoldsNobodyUp`).
- **It reaches public addresses only,** so a company's settings can't point it at our own network (`TestCompaniesArePublicOnly`).
- **The person's current address is saved at every accepted sign-in,** if it changed, together with its domain ([E5](../adr/adr-017-e5.md)). The switches on a mail domain read the saved one. If it can't be saved, the sign-in fails with 500 and nobody is signed in (`TestAddressThatCannotBeSavedFailsTheSignIn`). The log says that it changed, never the address.
- **The rules are read again when the person comes back,** under the lock an administrator's change takes. A switch turned meanwhile counts.

## Guests (S72)

[S72](../stories/s72.md), [ADR-017](../adr/adr-017.md) D12. Someone with no email address raises one ticket and comes back to it with a code. How the code, the ticket and the session fit together is explained in [`docs/architecture/guest-tickets.md`](../../../architecture/guest-tickets.md).

| Rule | Value |
|---|---|
| The code | 12 characters from 32, without I, L, O and U. Case, spaces and dashes don't matter; O is read as 0, and I and L as 1 |
| What we store | An HMAC of the code, made with `NAVA_PORTAL_CODE_KEY` and the tenant's id, never the code |
| When it starts to work | When the guest's ticket is saved |
| Session | 1 hour, after the start and after each lookup |
| A refused code | The same 401 `code_refused` for every reason. The puzzle is used up, so each guess costs a new one (`TestGuestPuzzleIsSpent`) |

- **This service can't read tickets,** so it also gives a session for a code whose ticket has ended. [nava-core](nava-core.md#guests-s72) refuses that session at its first request.
- **No session outlives its code.** A lookup reads the guest again after it has added the session, in case staff replaced the code at that moment (`TestALookupNeverOutlivesItsCode`).
- **While a tenant has guests off,** both operations answer 404.

## Limits

| Limit | Value | Past it |
|---|---|---|
| Requests from one network | 20 a second, per process | 429 |
| Lookups of a guest's code, right or wrong (S72) | 10 an hour from one network, 1,000 an hour at one tenant, per process | 429. The puzzle isn't used up |
| Codes to one address (a `+tag` doesn't count) | one a minute, ten in 24 hours | the same 202, no mail |
| Codes a tenant sends to people it doesn't know yet, including those waiting for approval | 2,000 a UTC day; a tenant can lower it | the same 202, no mail. Known and invited people still get theirs |

## Mail

`internal/mail` is a port with one SMTP adapter. A mail is queued **after** the visitor has the answer, so a slow relay can't show who is known. The queue holds 1,000 mails and has 4 senders, per process and shared by all tenants. A failed mail is not retried, and queued mails are lost when the process stops: the visitor asks again after a minute.

`nava_mail_messages_total{result}` counts `sent`, `failed` and `dropped`. What to do about each: [Run the support page](../operations/support-portal.md#what-to-watch).

## The page

`portal/` is a separate small app: sign in, enter code, waiting for approval, not available, my tickets, raise, and ticket. S71 adds consent, sending you, finishing, could not sign in and page unreachable. S72 adds the guest's form, keep your code, enter ticket code, and claim a ticket. The page keeps a guest's code in memory only, and shows it after the ticket is saved. It uses `@nava/ui`, `@nava/forms-core` and `@nava/sdk`, and shares its form code with the console through [`@nava/ui/forms`](design-system.md#forms-shared-by-the-console-and-the-support-page-s70). It has no Keycloak code and never holds a token: the browser keeps the session in a cookie that scripts can't read ([SDK cookie mode](../operations/sdk.md#cookie-mode-and-the-sign-in-client-s70)). Its screens were built from the Stitch designs of TICK-1631, TICK-1635 (company sign-in) and TICK-1637 (guests; ids in PR #1687).

## Boundary it enforces

**I3.** `nava_portal` sees outside users only, never staff, tickets, comments or audit (`TestTICK1534GrantsAreExactlyThese`). With any other database role the service answers nobody (`TestWrongRoleServesNobody`).

**I2.** The address chooses the tenant **only** for the steps before sign-in. After that, the session row does. See [Outside-user sign-in](../security/14-outside-user-sign-in.md).

**What is left:** someone who takes over `nava-portal` can act as any outside user of any tenant, never as staff, and can read every connected company's client secret (AR-TICK-176-05, High, accepted).

[Back to the system map](index.md)
