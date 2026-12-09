---
type: adr-erratum
id: ADR-013-E3
title: "Erratum E3 to ADR-013 D3 and CI-C3: EnsureHostClient refuses a host client without PKCE S256 and tools/realm-upgrade reconciles it; the console storage allowlist holds two keys"
status: PROPOSED
date: 2026-12-09
issue: TICK-1442
rfc: none (records a design Security already accepted in the PR #1173 review; ruled on TICK-1380, handbook review of PR #1192)
supersedes: none
amends: "[[ADR-013-console-frontend-stack]] D3 (the `EnsureHostClient` sentence), Consequences ('Realm change' bullet), Tests (CI-C3 storage allowlist)"
source: "TICK-1380 (S46 handbook review, PR #1192): the handbook described the built behaviour, ADR-013 D3 described another. Code read at `TICK-1369/s46-console-foundation` 66b4df9d0."
evidence: "`internal/identity/keycloak/hostclient.go` (EnsureHostClient, registrationRoute comment), `tools/realm-upgrade/realm-upgrade.mjs` steps 4 and 5, `internal/identitystack/console_signin_test.go` TestHostClientsRequirePKCE (CI-C12), `console/src/auth/session.ts` STORAGE_ALLOWLIST, `console/e2e/guards-negative.spec.ts` (CI-C3 negative test), `docs/operator/onboarding.md` upgrade note."
deciders: "Solution Architect (author, verdict); Technical Architect (critique); Security & Multi-Tenancy Reviewer (security check, residual owner); CTO (tie-break if contested)"
---

# ADR-013 erratum E3: older partner sign-in clients get PKCE from the upgrade tool, not from the platform

> **Status: PROPOSED** on 2026-12-09 (TICK-1442). Docs only: no code changes, and nothing in S46 is rebuilt. Critique: Technical Architect, plus a Security check. No RFC round, because this records a design Security already accepted in the PR #1173 review.
>
> **Invariants source.** The project description is empty. This erratum is checked against I1–I9 in [[ADR-001-platform-blueprint]] §1, as ADR-013-E1 and E2 were.

## In plain words

- **Background:** a *host app* is a customer's own web application that embeds our ticket widget. Each one gets its own *sign-in client*: an entry in our login server (Keycloak) that lists which web addresses may sign users in. After sign-in, the login server hands the browser a one-time code, which the app swaps for *tokens* (the short-lived passes that prove who the user is). **PKCE** is a check that stops someone who steals that code from swapping it; **S256** is the hashed form of the check, the only one we allow. ADR-013 requires it on every browser sign-in client.
- **What was wrong:** ADR-013 says that when the platform finds a host app's sign-in client already in place, it switches PKCE on. The code does not do that. It **refuses** to take over a client that lacks PKCE, and the operator's upgrade tool (`tools/realm-upgrade`) switches PKCE on for the older clients instead.
- **Why the built version is right:** switching PKCE on means *editing* a client. The account the platform uses to register host apps may *create* clients and look them up, never edit them (decided in the security review of the host-app registration work, TICK-814). Giving it edit rights so it could match the ADR text would let a stolen platform password change the sign-in settings of every client in the login server (its *realm*), including the console's own and those of the API. So the text changes, not the code.
- **The same correction for browser storage:** ADR-013 says the console may keep exactly one entry in the browser tab's temporary storage (a flag that stops the page from reloading itself over and over after a new release). The build stores two: that guard, and a one-time sign-in record that must survive the redirect to the login page. Neither holds a token.
- **What you'll see:** nothing changes on screen. An operator upgrading a stack to the console release (S46) or later must run the upgrade tool. Today the operator upgrade note asks for it only when upgrading from before S23; the handbook update after acceptance widens it. Until the tool runs, host apps whose sign-in client was registered before S46 can still sign in without PKCE.
- **Codes used below:**
  - **D3**: ADR-013's sign-in and session decision.
  - **M1**: the first milestone release. There is no production install before it.
  - **`nava-web`**: the console's own sign-in client. **`nava-core`**: the platform's main server process. **API clients**: the Keycloak clients that define the audience and claims of our API tokens.
  - **Public client**: a sign-in client with no secret, as every browser app has.
  - **E3-1 … E3-4**: the corrected rules in this erratum.
  - **`EnsureHostClient`**: the platform function that creates a host app's sign-in client when an operator registers a host app.
  - **Onboarding account**: the Keycloak service account `nava-onboarding` that `EnsureHostClient` uses. It holds create-only rights.
  - **`nava.registered`**: a marker attribute the platform puts on every host client it creates; the upgrade tool only touches clients carrying it.
  - **S46**: the story that built the console (TICK-1369). **S23**: the story that built host-app registration (TICK-814).
  - **CI-C3**: the console test that fails if the browser stores anything off a fixed list. **CI-C12**: the test that a host client refuses a sign-in without PKCE.
  - **I1–I9**: the platform invariants in ADR-001 §1.
  - **AR register**: `docs/security/accepted-risks.md`, the index of knowingly accepted risks.
  - **Security check**: the Security & Multi-Tenancy Reviewer's review of this erratum on TICK-1442.

## What was wrong

| Where in ADR-013 | ADR-013 says | As built (`TICK-1369/s46-console-foundation` 66b4df9d0) |
|---|---|---|
| D3 | "`EnsureHostClient` sets S256 on every public host client it creates or adopts." | It sets S256 on clients it **creates**. It **adopts** an existing client only if that client carries `nava.registered` and already matches the requested shape (`sameHostClient`: enabled, public, standard flow on; password, implicit and service-account flows off; S256; the same redirect URIs, web origins, default and optional scopes). Otherwise it returns `ErrClientConflict`, which the operator route answers as `409 embedding_client_exists` (`internal/identity/keycloak/hostclient.go`). It never edits a client. |
| Consequences, "Realm change" | Host clients registered before this change "are reconciled to PKCE S256, and CI-C12 covers one pre-existing client." | They are reconciled by `tools/realm-upgrade` step 5, which an operator runs. It sets S256 on every public client carrying `nava.registered` and leaves every other client alone. CI-C12 (`TestHostClientsRequirePKCE`) covers one pre-existing marked client after the step and one unmarked client that the step must not touch. |
| Tests, CI-C3 | "storage allowlist (M1: the build-id reload guard only)" | Two keys, both in `sessionStorage`: `nava.reloaded-build` (the build-id reload guard, RFC-031 D4) and `nava.oidc.pending` (the single-use PKCE pending record: verifier, state, nonce), cleared when the sign-in redirect returns. `STORAGE_ALLOWLIST` in `console/src/auth/session.ts`. No token is ever stored. |

## Options considered

| Option | Verdict |
|---|---|
| **A. Correct the text to the build: refuse on adopt, reconcile with the operator tool** | **Chosen.** The onboarding account keeps create-only rights, which is the TICK-814 security decision and what Security accepted in the PR #1173 review. The operator tool already runs with realm-admin rights for the S23 upgrade, so step 5 adds no new credential. |
| B. Change the code to match the text: give the onboarding account `manage-clients` so `EnsureHostClient` can set S256 on adopt | Rejected. `manage-clients` lets the account read and edit every client in the realm, including `nava-web` and the API clients whose secrets and mappers our tokens depend on. A leaked onboarding credential would then reach every tenant's sign-in. That is an I1 and I5 regression in exchange for automating a one-time upgrade step. |
| C. Reconcile from nava-core at start-up with a separate admin credential | Rejected. Puts a realm-admin secret into the always-running core process for a step that runs once per upgrade. Same blast radius as B, held longer. |
| D. Keep the text and treat the build as a deviation | Rejected. A reader of D3 would "fix" the code back towards option B. The ADR must describe what ships. |

## Correction

D3's `EnsureHostClient` sentence, the Consequences "Realm change" bullet and the CI-C3 line read from this erratum on. Everything else in ADR-013, E1 and E2 is unchanged.

| # | Rule |
|---|---|
| **E3-1** | **Create sets S256.** `EnsureHostClient` creates a host client through the client registration service (`/realms/{realm}/clients-registrations/default`) with `pkce.code.challenge.method: S256` and `nava.registered: true`. |
| **E3-2** | **Adopt never edits.** If the `clientId` exists, `EnsureHostClient` adopts it only when it carries `nava.registered: true` and matches the requested shape, S256 included (fields as in the table above). Any other existing client, including a marked client without S256, gets `ErrClientConflict` (`409 embedding_client_exists`). The onboarding account keeps exactly `create-client` and `view-clients` (TICK-814); it is never granted `manage-clients`. |
| **E3-3** | **The operator tool reconciles older clients.** `tools/realm-upgrade` step 5 sets S256 on every public client carrying `nava.registered` and changes nothing else on it. Step 4 does the same for `nava-web` and turns its password grant off. Clients without the marker are never touched. The tool is idempotent; on a realm that needs nothing it prints `no changes`. **Running it is a required step when upgrading any stack to S46 or later**, not only from before S23. |
| **E3-4** | **Storage allowlist (CI-C3).** The console may write exactly two `sessionStorage` keys and nothing to `localStorage`, IndexedDB, cookies or the URL: `nava.reloaded-build` and `nava.oidc.pending`. The pending record is written just before the sign-in redirect and removed when the redirect returns. No key ever holds a token; CI-C3 also fails on a JWT-shaped value under an allowed key and on the pending record in `localStorage` (`console/e2e/guards-negative.spec.ts`). |

```mermaid
flowchart LR
  OP[Operator registers a host app] --> E{clientId exists?}
  E -- no --> C[EnsureHostClient creates it with S256 + nava.registered]
  E -- yes --> M{marked and same shape, S256 included?}
  M -- yes --> A[adopt, no write]
  M -- no --> X[409 ErrClientConflict, nothing written]
  U[Operator upgrades the stack] --> R[tools/realm-upgrade step 5: S256 on every marked public client]
  R -. a refused marked client can now be adopted .-> M
```

## Tests (as built, no change)

- **CI-C12** `TestHostClientsRequirePKCE` (`internal/identitystack/console_signin_test.go`): a client created by `EnsureHostClient` refuses a code flow without a verifier; a marked client created before the step accepts one, and refuses it after `runUpgrade`; an unmarked client is unchanged by the step.
- **CI-C3** console guard suite plus its negative test (`console/e2e/guards-negative.spec.ts`): goes red on an off-list key, a JWT-shaped value, and the pending record in `localStorage`.

## Competitive Gate (ADR-008)

**Result:** N/A. The erratum aligns the record with shipped behaviour. It moves no product axis.

## Delivery

No code, no plan. The tests below already exist and are green on the S46 branch; nothing new is written. After ACCEPTED, the Technical Lead updates the handbook in the S46 handbook work: the drift note on `adr/adr-013.md`, the "Open" item on `stories/s46.md`, the decision-log entry `2026-12-09-s46-ensurehostclient-drift.md`, and the operator upgrade note (`docs/operator/onboarding.md` and `operations/host-backends`), which must say the tool is run when upgrading to S46 (E3-3), not only from before S23.

## Invariant check (ADR-001 §1)

| Inv. | Result |
|---|---|
| I1 tenant isolation | Holds, and is the reason for the choice: the onboarding account cannot read or edit clients that serve other tenants. |
| I2 tenant from token | Not engaged. |
| I3 grants from manifests | Holds. The onboarding account's roles stay as `realm-nava.json` gives them. |
| I4 versioned writes | Not engaged. |
| I5 least exposure | Holds. No credential gains rights; the pending record holds no token. |
| I6–I9 | Not engaged. |

## Residual risks accepted

| Risk | Rating | Owner | Why accepted |
|---|---|---|---|
| Between upgrading to S46 and running `tools/realm-upgrade`, host clients registered before S46 accept a code flow without PKCE. | Low before M1 | Security & Multi-Tenancy Reviewer | There is no production install before M1, so no live client is in that state. The upgrade note makes the step required (E3-3), and the tool is idempotent. Whether this also needs an `AR-` row in the AR register is decided in the Security check; the author expects the upgrade note alone. If Security asks for a row, it is added to this PR before the verdict. |
| An operator re-registers a host app whose old client lacks S256 before running the tool, and gets `409`. | Low | Operator | Fails closed with nothing written. For a marked client, running the tool and retrying succeeds. A client without the marker was not made by the platform and is never adopted: the operator registers the host app under a new `clientId`. |
