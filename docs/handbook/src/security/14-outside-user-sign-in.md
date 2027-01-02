---
title: "14. Outside-user sign-in: address, code, company, guest and session"
section: security
status: in-progress
sources: [docs/architecture/portal-session.md, docs/adr/ADR-017-outside-users.md, docs/adr/ADR-017-E1-product-review-fixes.md, docs/adr/ADR-017-E2-cleanup-audit-admin.md, internal/platform/portalsession/portalsession.go, internal/platform/portalsession/store.go, internal/portalcookie/portalcookie.go, internal/portalhost, internal/portal/portal.go, internal/portal/store.go, internal/portal/puzzle.go, internal/server/outside_refusals.go, internal/server/records_list.go, docs/security/accepted-risks.md, docs/adr/ADR-017-E3-company-sign-in-steps.md, docs/architecture/company-sign-in.md, internal/portal/company.go, internal/portal/oidc, internal/sharedissuer, docs/architecture/guest-tickets.md, internal/guestcode/guestcode.go, internal/guestticket/guestticket.go, internal/portal/guest.go, internal/server/guest_codes.go]
adrs: [ADR-017, ADR-017-E1, ADR-017-E2, ADR-001, ADR-017-E3, ADR-017-E4, ADR-017-E5]
invariants: [I1, I2, I3]
stories: [S69, S70, S71, S72]
tables: [portal_address, external_session, external_identity, external_challenge, external_bot_proof, external_connection, external_login_state]
packages: [internal/platform/portalsession, internal/portal, internal/portalcookie, internal/portalhost, internal/portal/oidc, internal/sharedissuer, internal/guestcode, internal/guestticket]
tests: [TestClaimLimits, TestAClaimThatMovesNothingSaysNothing, TestRefusedGuestCodesLookAlike, TestGuestPuzzleIsSpent, TestGuestLookupLimitOfANetwork, TestGuestLookupLimitOfATenant, TestGuestNeverCrossesTenants, TestGuestRaisesOneTicketUnderConcurrency, TestGuestSeesOnlyTheTicketTheyRaised, TestGuestSessionEndsWithItsTicket, TestGuestSessionIsRecheckedOnEveryRequest, TestStaffReplaceAndCancelAGuestCode, TestStaffGuestCodeRefusals, TestAReplacedCodeIsShownOnce, TestALookupNeverOutlivesItsCode, TestClaimMovesTheGuestsTicket, TestClaimRefusals, TestTwoClaimsOfOneCode, TestAClaimAgainstAReplace, TestOnlyAGuestMayBeUnused, TestGuestLog, TestCodeKeyNeverPrints, TestTICK1724WorkerReadsTheMethodOnly, TestCurrentDomainDecides, TestNewAddressRacingASwitch, TestRefusedBeforeAnyQuery, TestTwoSessionCookiesAreRefused, TestOneAnswerForEveryRefusedSession, TestPathsOnAPortalAddress, TestWhoMayNameAPortalAddress, TestRefusal, TestCookieCeiling, TestParseRefuses, TestPortalSessionNeverCrossesTenants, TestPortalSessionIsRecheckedOnEveryRequest, TestPortalAndStaffAddressesStayApart, TestStaffSignInIsTheSameWithPortalAddresses, TestPortalSessionSurvivesADatabaseFailure, TestAnswersSayNothingAboutTheAddress, TestWrongCodeCostsATryForEveryAddress, TestBotProof, TestFiveTries, TestWhereACodeWorks, TestOneAddressAtTwoTenants, TestLogoutNeverCrossesTenants, TestWritesNeedThisOrigin, TestSettingsChangedAfterTheCode, TestRemovedDomainRacingAFirstSignIn, TestRemovedDomainClearsASignInThatWentFirst, TestBlockingADomainEndsItsSessions, TestTICK1534IdentityNeverPointsAtStaff, TestTICK1534OutsideUsersJoinNoGroup, TestTICK1536SessionCap, TestExternalRefusalsNameNoHiddenField, TestExternalListTellsNoHiddenNameFromUnknown, TestExternalCreateTellsNoHiddenNameFromUnknown, TestSignInLog, TestQueueLogsAFailureWithoutTheAddress, TestMixUp, TestCallbackRefusals, TestTwoCallbacksAtOnce, TestIDTokenRefused, TestCompanyConsent, TestTypedAddress, TestSharedIssuer, TestOneAddressThroughCompanies, TestSwitchesRacingASignIn, TestDisabledConnectionEndsItsSessions, TestCompanySignInOnlyEndsEmailedCodeSessions, TestCustomerOffCutsOffEveryoneAtItsDomains, TestCompanyOffEndsItsSignInSessionsAfterADomainRemoval, TestCompaniesArePublicOnly, TestSecretOfAnotherTenant, TestSecretNamedPipe, TestCompanySignInLog, TestUnusableConnections]
---

Built by [S70](../stories/s70.md) ([ADR-017](../adr/adr-017.md) D3 to D7, D10 and D18) and, for [company sign-in](#through-a-company-s71), [S71](../stories/s71.md) (D11, [E3](../adr/adr-017-e3.md)). [Guests](#guests-s72) are [S72](../stories/s72.md) (D12, [E4](../adr/adr-017-e4.md)). What an outside user may do once signed in is on [ACL and field masks](09-acl-masks-read.md#outside-users-s69).

## Boundary

An outside user acts in **one tenant, as themselves, on that tenant's support address**. A session of tenant A is worth nothing at tenant B. No answer tells a visitor whether an email address is known. One answer depends on the address's **domain**: whether it signs in through a company (accepted, AR-TICK-176-04). Nothing here can produce a staff caller.

## Enforcement point

**Before sign-in** ([nava-portal](../system/nava-portal.md)) the address chooses the tenant, through `portal_address`. Security's conditions for that:

- the host comes only from our own proxy (`NAVA_TRUSTED_PROXIES`), and `X-Forwarded-Host` is ignored;
- a host belongs to one tenant for ever, also after it is retired;
- the one read across tenants, `portal_address_lookup`, shows live hosts and their tenant ids, nothing else;
- every other statement runs in that tenant's transaction, as `nava_portal`.

**After sign-in** (`internal/platform/portalsession` in `nava-core`) the **session row** gives the tenant. The address can only cause a refusal.

```mermaid
flowchart TD
  R[Request] --> H{Host under the<br/>portal domain?}
  H -- no --> B["Staff: bearer token only,<br/>the cookie is ignored"]
  H -- yes --> P{"Trusted proxy,<br/>a path served here?"}
  P -- no --> N[404]
  P -- yes --> F{"Cookie alone, own<br/>Origin on a write?"}
  F -- no --> Y[401 or 403]
  F -- yes --> K{Signature good?}
  K -- no --> U[401]
  K -- yes --> Q[("One query: session, address, tenant,<br/>settings, identity, company, connection, person")]
  Q -- any check fails --> U
  Q -- database down --> E["503, the session stays"]
  Q -- ok --> T["The same path as staff:<br/>operation gate, rate limit, handler"]
```

- **Cheap checks first.** A flood of forged cookies runs no query.
- **Nothing is cached.** Disabling a person, a company, a connection, a method, a domain or the tenant holds from the next request.
- **The cookie** is `<tenant id>.<secret>.<signature>`, named `__Host-nava_portal`: `Secure`, `HttpOnly`, and bound to one host. The database holds a hash of the secret. The signing key alone opens no session.
- **One 401 for every reason.** The reason is only in the log.

## Proving tests

| Attack | Result | Test |
|---|---|---|
| Use tenant A's session on tenant B's address | 401 | `TestPortalSessionNeverCrossesTenants`; the kit's step 5 |
| Forge, change or respell a cookie; send two | 401, no query | `TestRefusedBeforeAnyQuery`, `TestParseRefuses`, `TestTwoSessionCookiesAreRefused` |
| Send a staff token on a support address, or the cookie on a staff address | Refused; ignored | `TestPortalAndStaffAddressesStayApart` |
| Reach an operator route through a support address, also with an encoded `..` | 404 | `TestPathsOnAPortalAddress` |
| Name a support address from outside the proxy | 404 | `TestWhoMayNameAPortalAddress` |
| Write from another site's page | 403 `origin_not_allowed` | `TestWritesNeedThisOrigin`, `TestRefusedBeforeAnyQuery` |
| Keep working after being disabled, blocked or switched off | 401 on the next request | `TestPortalSessionIsRecheckedOnEveryRequest`, `TestRefusal`, `TestBlockingADomainEndsItsSessions` |
| Find out who is a customer, from an answer, a refusal or a used-up try | The same answer and the same writes for every address | `TestAnswersSayNothingAboutTheAddress`, `TestWrongCodeCostsATryForEveryAddress` |
| Guess a code | 5 tries, counted even when sent at once | `TestFiveTries` |
| Use a code in another browser, at another tenant or for a `+tag` of the address | 401 `code_refused` | `TestWhereACodeWorks`, `TestOneAddressAtTwoTenants` |
| Solve one puzzle and use it twice, or at every tenant | 403 `bot_proof_refused` | `TestBotProof` |
| Sign in with a code sent before the rules changed | The rules are checked again | `TestSettingsChangedAfterTheCode` |
| Slip in while the administrator removes the domain | One waits for the other; nobody stays active or keeps the company by accident | `TestRemovedDomainRacingAFirstSignIn`, `TestRemovedDomainClearsASignInThatWentFirst` |
| Turn an outside user into staff, or put them in a group or org unit | Refused by the database | `TestTICK1534IdentityNeverPointsAtStaff`, `TestTICK1534OutsideUsersJoinNoGroup` |
| Learn a hidden field's name from a refusal, a filter or a sort | One error for hidden and unknown alike | `TestExternalRefusalsNameNoHiddenField`, `TestExternalListTellsNoHiddenNameFromUnknown`, `TestExternalCreateTellsNoHiddenNameFromUnknown` |
| Find addresses, codes or cookies in the logs | None are written | `TestSignInLog`, `TestQueueLogsAFailureWithoutTheAddress` |

Staff sign-in is unchanged, with support addresses on or off (`TestStaffSignInIsTheSameWithPortalAddresses`).

## Through a company (S71)

The company says who the person is. `nava-portal` believes it only for that company's own people, at the one tenant the operator connected.

| Attack | Result | Test |
|---|---|---|
| One connected company signs in as another's employee | Each connection has its own return address, and an attempt works only at the connection it began at. The company's answer goes nowhere | `TestMixUp` |
| Use an answer twice, late, or in another browser | "We couldn't sign you in"; the company is not asked | `TestCallbackRefusals`, `TestTwoCallbacksAtOnce` |
| Forge or alter the company's signed answer, or use one meant for another service | Refused | `TestIDTokenRefused` |
| Bring in an address outside the accepted domains | Refused, and no person, identity, consent or session is written | `TestCallbackRefusals`; the kit's point 2 |
| Keep a personal Google account at a former work address | Google must also say that the company manages the account | `TestSharedIssuer` |
| Be taken for the person with the same address at another company | Never linked by email: two people | `TestOneAddressThroughCompanies` |
| Skip the tenant's consent text with a crafted link | Refused at the start, and checked again on return | `TestCompanyConsent` |
| Use another tenant's connection, or find out that it exists | The same page as an unknown one | `TestUnusableConnections` |
| Learn from a typed address whether a person is known | The answer depends on the domain only | `TestTypedAddress` |
| Stay signed in after the connection or the company is switched off, or by code after `sso_only` | 401 on the next request | `TestDisabledConnectionEndsItsSessions`, `TestCustomerOffCutsOffEveryoneAtItsDomains`, `TestCompanyOffEndsItsSignInSessionsAfterADomainRemoval`, `TestCompanySignInOnlyEndsEmailedCodeSessions` |
| Stay signed in at a blocked or switched-off domain because the first sign-in was at another | Each company sign-in saves the current address, and only that one counts ([E5](../adr/adr-017-e5.md)): 401 on the next request, in every browser | `TestCurrentDomainDecides`, `TestNewAddressRacingASwitch` |
| Slip in while a switch is turned | The rules are read again under the same lock | `TestSwitchesRacingASignIn` |
| Point us at an address inside our network | Refused | `TestCompaniesArePublicOnly` |
| Get one tenant's client secret sent to another tenant's company | The tenant's folder must be a real folder, and no link may lead out of it | `TestSecretOfAnotherTenant`, `TestSecretNamedPipe` |
| Find an address, a token or the company's own error text in the log | None is written: only ids, a reason from a fixed list and sometimes our own `cause` | `TestCompanySignInLog` |

Turning on `sso_only` does not stop a company sign-in that is under way: the person is signed in and stays so ([decision](../../../delivery/decisions/2026-12-25-s71-sso-only-during-sign-in.md)).

## Guests (S72)

A guest proves nothing about who they are. The code is the only key to their ticket: whoever has it can read the ticket and reply. So a code must be hard to guess, open one ticket, and stop when staff say so.

| Attack | Result | Test |
|---|---|---|
| Guess a code on the support page | 60 random bits; each try costs a new puzzle; 10 tries an hour from one network and 1,000 at one tenant, per process | `TestGuestPuzzleIsSpent`, `TestGuestLookupLimitOfANetwork`, `TestGuestLookupLimitOfATenant` |
| Guess a code by claiming, as a signed-in customer | No puzzle; a separate 10 an hour from one network and 1,000 at one tenant, per process. One 404 for every code that moves nothing | `TestClaimLimits`, `TestAClaimThatMovesNothingSaysNothing` |
| Learn from a refusal whether a code ever existed | One 401 for wrong, unused, replaced, claimed and another tenant's codes | `TestRefusedGuestCodesLookAlike` |
| Use a code at another tenant | Refused | `TestGuestNeverCrossesTenants`; the kit |
| Raise a second ticket, or two at once | 409; one ticket | `TestGuestRaisesOneTicketUnderConcurrency` |
| Read another ticket that staff put in the guest's name | 404, and not in the list | `TestGuestSeesOnlyTheTicketTheyRaised` |
| Staff who can't open a guest's ticket get a code to it through another ticket | 409 `not_a_guest_ticket` | `TestStaffGuestCodeRefusals` |
| Keep using a code, or its open session, after staff replaced or cancelled it | 401, also for a lookup at the same moment | `TestStaffReplaceAndCancelAGuestCode`, `TestALookupNeverOutlivesItsCode` |
| Keep a session after the ticket ended, was given away or was claimed | 401 at the next request | `TestGuestSessionEndsWithItsTicket`, `TestGuestSessionIsRecheckedOnEveryRequest`, `TestClaimMovesTheGuestsTicket` |
| Claim one ticket twice, or while staff replace its code | One takes effect | `TestTwoClaimsOfOneCode`, `TestAClaimAgainstAReplace` |
| Get a new code from a repeated request, a log, an audit entry or the database | It is in the first answer only. We keep an HMAC | `TestAReplacedCodeIsShownOnce`, `TestGuestLog`, `TestCodeKeyNeverPrints` |
| Read the hashes through the workflow engine's database role | It can't read that column | `TestTICK1724WorkerReadsTheMethodOnly` |

In the browser, the support page and the console keep a code in memory only: never in the address, browser storage or the query cache.

## Fixture that turns it red

PR #1433 lists deliberate breaks of the session check and the address rules, each with the test that failed: for example, with the recheck always passing, `TestRefusal` reports `retired: the session holds`. The breaks are not committed. PR #1461 lists 26 more for company sign-in: with the connection check removed, `TestMixUp` reports `B's token address got 1 requests`. For guests, PRs #1519, #1521 and #1657 list theirs: with the second read of a lookup removed, `TestALookupNeverOutlivesItsCode` finds a session left.

## Accepted risks

<!-- gen:accepted-risks ids=AR-TICK-176-01,AR-TICK-176-02,AR-TICK-176-03,AR-TICK-176-04,AR-TICK-176-05,AR-TICK-176-06,AR-TICK-176-08,AR-TICK-176-09,AR-TICK-176-10,AR-TICK-1517-01,AR-TICK-1536-01,AR-TICK-1640-01,AR-TICK-176-07,AR-TICK-1517-02,AR-TICK-1637-01,AR-TICK-1637-02,AR-TICK-1725-01,AR-TICK-1727-01,AR-TICK-1727-02,AR-TICK-1727-03 -->

One tenant's flood can also delay or drop another tenant's codes, because the mail queue is shared. The Security & Multi-Tenancy Reviewer rated it Low ([decision](../../../delivery/decisions/2026-12-24-s70-shared-mail-queue.md)).

## Related

- [Tenant resolution](02-tenant-resolution.md), the same question for staff.
- [Host apps](11-host-apps.md#s69-the-reserved-client-id-nava-portal), for the reserved client id.
- [Run the support page](../operations/support-portal.md), for the proxy and the keys.
