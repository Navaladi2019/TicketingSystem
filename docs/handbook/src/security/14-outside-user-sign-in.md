---
title: "14. Outside-user sign-in: address, code and session"
section: security
status: in-progress
sources: [docs/architecture/portal-session.md, docs/adr/ADR-017-outside-users.md, docs/adr/ADR-017-E1-product-review-fixes.md, docs/adr/ADR-017-E2-cleanup-audit-admin.md, internal/platform/portalsession/portalsession.go, internal/platform/portalsession/store.go, internal/portalcookie/portalcookie.go, internal/portalhost, internal/portal/portal.go, internal/portal/store.go, internal/portal/puzzle.go, internal/server/outside_refusals.go, internal/server/records_list.go, docs/security/accepted-risks.md]
adrs: [ADR-017, ADR-017-E1, ADR-017-E2, ADR-001]
invariants: [I1, I2, I3]
stories: [S69, S70]
tables: [portal_address, external_session, external_identity, external_challenge, external_bot_proof]
packages: [internal/platform/portalsession, internal/portal, internal/portalcookie, internal/portalhost]
tests: [TestRefusedBeforeAnyQuery, TestTwoSessionCookiesAreRefused, TestOneAnswerForEveryRefusedSession, TestPathsOnAPortalAddress, TestWhoMayNameAPortalAddress, TestRefusal, TestCookieCeiling, TestParseRefuses, TestPortalSessionNeverCrossesTenants, TestPortalSessionIsRecheckedOnEveryRequest, TestPortalAndStaffAddressesStayApart, TestStaffSignInIsTheSameWithPortalAddresses, TestPortalSessionSurvivesADatabaseFailure, TestAnswersSayNothingAboutTheAddress, TestWrongCodeCostsATryForEveryAddress, TestBotProof, TestFiveTries, TestWhereACodeWorks, TestOneAddressAtTwoTenants, TestLogoutNeverCrossesTenants, TestWritesNeedThisOrigin, TestSettingsChangedAfterTheCode, TestRemovedDomainRacingAFirstSignIn, TestBlockingADomainEndsItsSessions, TestTICK1534IdentityNeverPointsAtStaff, TestTICK1534OutsideUsersJoinNoGroup, TestTICK1536SessionCap, TestExternalRefusalsNameNoHiddenField, TestExternalListTellsNoHiddenNameFromUnknown, TestExternalCreateTellsNoHiddenNameFromUnknown, TestSignInLog, TestQueueLogsAFailureWithoutTheAddress]
---

Built by [S70](../stories/s70.md) ([ADR-017](../adr/adr-017.md) D3 to D7, D10 and D18). What an outside user may do once signed in is on [ACL and field masks](09-acl-masks-read.md#outside-users-s69).

## Boundary

An outside user acts in **one tenant, as themselves, on that tenant's support address**. A session of tenant A is worth nothing at tenant B. No answer tells a visitor whether an email address is known. Nothing here can produce a staff caller.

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
  K -- yes --> Q[("One query: session, address, tenant,<br/>settings, identity, company, person")]
  Q -- any check fails --> U
  Q -- database down --> E["503, the session stays"]
  Q -- ok --> T["The same path as staff:<br/>operation gate, rate limit, handler"]
```

- **Cheap checks first.** A flood of forged cookies runs no query.
- **Nothing is cached.** Disabling a person, a company, a method, a domain or the tenant holds from the next request.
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
| Slip in while the administrator removes the domain | One waits for the other; nobody stays active by accident | `TestRemovedDomainRacingAFirstSignIn` |
| Turn an outside user into staff, or put them in a group or org unit | Refused by the database | `TestTICK1534IdentityNeverPointsAtStaff`, `TestTICK1534OutsideUsersJoinNoGroup` |
| Learn a hidden field's name from a refusal, a filter or a sort | One error for hidden and unknown alike | `TestExternalRefusalsNameNoHiddenField`, `TestExternalListTellsNoHiddenNameFromUnknown`, `TestExternalCreateTellsNoHiddenNameFromUnknown` |
| Find addresses, codes or cookies in the logs | None are written | `TestSignInLog`, `TestQueueLogsAFailureWithoutTheAddress` |

Staff sign-in is unchanged, with support addresses on or off (`TestStaffSignInIsTheSameWithPortalAddresses`).

## Fixture that turns it red

PR #1433 lists deliberate breaks of the session check and the address rules, each with the test that failed: for example, with the recheck always passing, `TestRefusal` reports `retired: the session holds`. The breaks are not committed.

## Accepted risks

<!-- gen:accepted-risks ids=AR-TICK-176-02,AR-TICK-176-03,AR-TICK-176-05,AR-TICK-176-06,AR-TICK-176-08,AR-TICK-176-09,AR-TICK-176-10,AR-TICK-1517-01,AR-TICK-1536-01 -->

One tenant's flood can also delay or drop another tenant's codes, because the mail queue is shared. The Security & Multi-Tenancy Reviewer rated it Low ([decision](../../../delivery/decisions/2026-12-24-s70-shared-mail-queue.md)).

## Related

- [Tenant resolution](02-tenant-resolution.md), the same question for staff.
- [Host apps](11-host-apps.md#s69-the-reserved-client-id-nava-portal), for the reserved client id.
- [Run the support page](../operations/support-portal.md), for the proxy and the keys.
