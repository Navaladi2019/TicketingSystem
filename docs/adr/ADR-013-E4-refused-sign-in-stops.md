---
type: adr-erratum
id: ADR-013-E4
title: "Erratum E4 to ADR-013 D3: a session the API has never accepted ends on an error screen, not in another sign-in redirect"
status: ACCEPTED
accepted: 2026-12-10 (Solution Architect verdict, TICK-1453, PR #1214)
date: 2026-12-10
issue: TICK-1453
rfc: none (corrects one sentence; see docs/adr/ADR-013/E4/README.md)
supersedes: none
amends: "[[ADR-013-console-frontend-stack]] D3 ('A refresh failure, or a 401 after one retry, triggers a top-level sign-in redirect')"
source: "TICK-1453: on a stack with no seeded tenants, QA saw the console and Keycloak redirect to each other without end."
evidence: "docs/adr/ADR-013/E4/critique/ (both round 1 APPROVE). Code read at `TICK-1443/s57-drafts`: `console/src/api/query.ts` onError, `console/src/auth/session.ts` expire, endedBy and signOut, `sdk/ts/src/client.ts` authedFetch, `internal/platform/auth/auth.go` Middleware. Keycloak 26.8.1 source: `AuthenticationProcessor` DIFFERENT_USER_AUTHENTICATED."
deciders: "Solution Architect (author, verdict); Technical Architect (round 1 APPROVE); Security & Multi-Tenancy Reviewer (round 1 APPROVE); CTO (no tie-break needed)"
---

# ADR-013 erratum E4: a refused sign-in stops on an error screen

> **Status: ACCEPTED** on 2026-12-10 by the Solution Architect (TICK-1453, PR #1214). The Technical Architect and the Security & Multi-Tenancy Reviewer approved in round 1, and their wording notes are applied. Nothing was contested. The code is PR #1213.
>
> **Invariants source.** The project description lists no invariants, so this is checked against I1–I9 in [[ADR-001-platform-blueprint]] §1, as ADR-013-E1 to E3 were.

## In plain words

- **Background:** a user signs in at Keycloak, our login server, and gets *tokens* (short-lived passes). Our API then decides whether it accepts them. It answers `401` when it doesn't.
- **What was wrong:** ADR-013 decision D3 says a `401` always sends the user back to sign in. That works when a session has expired. If the API refuses the user altogether, for example because their customer isn't set up yet, Keycloak still remembers them, signs them straight back in, and the API refuses again. The browser loops forever.
- **What changes:** if the API has not accepted the user since they signed in, the console shows an error screen and stops.
- **What you'll see:** a message that sign-in worked but the platform did not accept it, with a button to sign in with another account.

## Options considered

| Option | Verdict |
|---|---|
| **A. Stop if the API has never accepted this sign-in** | **Chosen.** Needs one in-memory flag. An expired session still redirects. |
| B. Keep D3 as written | Rejected. It loops without end, in release builds too. |
| C. Count redirects and stop after N | Rejected. The count must survive a page load, so it needs a new browser-storage key (ADR-013-E3, rule E3-4, allows exactly two). |
| D. Never redirect on `401` | Rejected. Every expired session would need a click. |

For the button, sending Keycloak `prompt=login` ("ask for the password again") was rejected. Keycloak keeps the first user's session, and answers with an error page when a different user then signs in. Signing out first ends that session.

## Correction

D3's sentence "A refresh failure, or a 401 after one retry, triggers a top-level sign-in redirect" reads from this erratum on:

| # | Rule |
|---|---|
| **E4-1** | **Accepted session: redirect, as before.** A refresh failure, or a `401` after one retry, triggers a top-level sign-in redirect. |
| **E4-2** | **Never-accepted session: stop.** In either of those cases, if the session was never accepted, the console drops the access and refresh tokens, clears the query cache and shows the sign-in error screen. It does not redirect by itself. |
| **E4-3** | **"Accepted" means** the API has returned a `2xx` since this page's sign-in. The flag lives in memory only. A token refresh does not reset it. |
| **E4-4** | **The button signs out first.** It runs D3's logout (all tabs, then Keycloak), which leads to a fresh sign-in page. The ID token stays in memory only for that call. It is also dropped when another tab signs out, a new sign-in starts or the page closes. |
| **E4-5** | **Fixed text.** The screen does not show the API's error code or detail. |

```mermaid
flowchart LR
  F[401 after one retry, or refresh failure] --> Q{Any 2xx since this sign-in?}
  Q -- yes --> R[Redirect to sign-in]
  Q -- no --> S[Error screen, no redirect]
  S -- user clicks --> L[Sign out of Keycloak] --> N[Fresh sign-in page]
```

A user removed in mid-session gets one redirect (E4-1), then the error screen (E4-2).

## Tests (TICK-1453)

1. Sign-in succeeds and `/api/v1/me` always answers `401`: the error screen appears, with no further redirect.
2. The same, with the token refresh after the `401` also refused: the same result.
3. A `401` after a successful call, before or after a token refresh: one redirect.
4. The button sends Keycloak's logout request with the ID token, and the next page is a sign-in page. The unit test covers the request. The real-Keycloak suite (`console/e2e/session.spec.ts`) already proves that signing out leads to a sign-in page; the stub provider cannot.

## Competitive Gate (ADR-008)

**Result:** N/A. A correction to sign-in error handling. It moves no product axis.

## Invariant check (ADR-001 §1)

| Inv. | Result |
|---|---|
| I1 tenant isolation, I2 tenant from token | Hold. The server still decides; the flag grants nothing. |
| I5 least exposure | Holds. Tokens stay in memory, and the screen says nothing about why. |
| I3, I4, I6–I9 | Not engaged. |

## Residual risks accepted

| Risk | Rating | Owner | Why accepted |
|---|---|---|---|
| If some API routes accept a token and others always answer `401`, the loop returns. | Low | Solution Architect | Every tenant route uses one authentication middleware, so this would be a server bug. |
| A brief refusal right after sign-in shows the error screen where a retry might have worked. | Low | Frontend Engineer | A reload retries without signing anyone out. |
| The error screen's button signs out every tab, so unsaved work in another tab can be lost. | Low | Frontend Engineer | The user chose to sign out, and it is the same as signing out normally. |
