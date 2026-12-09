# ADR-013-E3 Technical Architect critique, round 1 (TICK-1442, 2026-12-09 15:05)

**Technical Architect critique, ADR-013-E3 (PR #1193): APPROVE, with two text fixes to land before the verdict.**

E3-1 to E3-4 match the build. Option A is the right choice. Two sentences claim more for the onboarding account than its role grants give it. I give the exact replacement text below. Neither fix changes the decision.

I read `TICK-1369/s46-console-foundation` at 66b4df9d0, PR #1193 at 893aa7f89, and the Keycloak image `26.8.1` (`deploy/compose/keycloak/Dockerfile`).

## Findings

| # | Mechanism | Verdict | Evidence | Known / Inferred |
|---|---|---|---|---|
| T1 | E3-1: create goes through the registration service and sets S256 and `nava.registered` | **confirmed sound** | `hostclient.go:71-76` builds `want` with `pkce.code.challenge.method: S256` and `nava.registered: true`. `hostclient.go:137` POSTs to `/clients-registrations/default`. | Known |
| T2 | E3-2: adopt never writes, and refuses without S256 → 409 | **confirmed sound** | `hostclient.go:98-99`: a missing marker or `!sameHostClient` returns `ErrClientConflict`. `sameHostClient` (`:199-207`) checks the field list in the erratum, S256 included. `operator_embedding.go:90-91` maps it to `embedding_client_exists`. No PUT exists anywhere in `hostclient.go`. | Known |
| T3 | E3-2: "The onboarding account keeps **exactly** `create-client` and `view-clients`" | **non-blocking (text is wrong)** | `realm-nava.json` gives `service-account-nava-onboarding` the roles `manage-realm, manage-identity-providers, create-client, view-clients, manage-users` (TICK-822 added `manage-users`). Those two are its only **client** rights, not its only rights. | Known |
| T4 | The I1 row ("cannot read or edit clients that serve other tenants") and Option B ("`manage-clients` lets the account **read** and edit every client") | **non-blocking (text is wrong)** | `view-clients` already reads every client. EnsureHostClient's own adopt path does `GET /clients?clientId=` (`hostclient.go:93`). In Keycloak, `GET /clients/{id}/client-secret` checks `auth.clients().requireView(client)` (`services/.../admin/ClientResource.java`, `getClientSecret`, tag 26.4.0, about line 347), so `view-clients` also returns confidential client secrets. `manage-clients` adds **editing**, and editing is the only real difference between A and B. | Known at 26.4.0 source. Inferred unchanged at 26.8.1. |
| T5 | E3-3: step 5 sets S256 only on marked public clients, step 4 on `nava-web`, idempotent | **confirmed sound** | `realm-upgrade.mjs:118` skips anything that is not `nava-web` and not (`publicClient` and `nava.registered=true`). `:119` skips a client that already has S256. `:128` prints `no changes`. It pages 100 at a time and edits only the `attributes` map and, on `nava-web` only, `directAccessGrantsEnabled`. | Known |
| T6 | CI-C12 `TestHostClientsRequirePKCE` | **confirmed sound** | The test first asserts that the marked pre-step client accepts a flow without a verifier ("already requires PKCE" fails it), then calls `runUpgrade`, then expects a refusal. It also checks that the unmarked `foreign` client is unchanged. The test fails if the step is a no-op. | Known |
| T7 | E3-4: two `sessionStorage` keys, no token | **confirmed sound** | `session.ts:22-24` `STORAGE_ALLOWLIST = [nava.oidc.pending, nava.reloaded-build]`. Pending storage is in `sessionStorage` only (`:348-350`). `code`/`state` are stripped from the URL with `replaceState` (`:345`). `guards-negative.spec.ts:56-79` goes red on a JWT under an off-list key, on extra fields in the pending record, on the record in `localStorage`, and on a JWT cookie. | Known |
| T8 | Residual row 2: "for a marked client, running the tool and retrying succeeds" | **non-blocking (nit)** | Step 5 changes only PKCE. A marked client whose redirect URIs, scopes or grants differ from the new request still gets 409 after the tool runs (`sameHostClient`). Add "if the rest of its configuration matches the request". The diagram's dotted edge back to the shape check is already correct. | Known |
| T9 | E3-4: pending record "(verifier, state, nonce)" | **nit** | It also holds `expires`. The guard rejects any other field (`guards-negative.spec.ts:77`). | Known |

## Replacement text (for PR #1193)

- **E3-2, last sentence:** "The onboarding account's only client rights are `create-client` and `view-clients` (TICK-814). It is never granted `manage-clients`, so it can create and read clients but never edit one."
- **Option B, verdict:** "Rejected. `manage-clients` adds the right to **edit** every client in the realm, including `nava-web` and the API clients whose mappers our tokens depend on. A leaked onboarding credential could then rewrite any tenant's sign-in client. That is an I1 and I5 regression in exchange for automating a one-time upgrade step."
- **Invariant row I1:** "Holds, and is the reason for the choice: the onboarding account cannot **edit** clients that serve other tenants."
- **Residual row 2:** after "running the tool and retrying succeeds", add "when the rest of its configuration matches the request".

## Your question 2: is anything else in D3 or CI-C12 stale?

No. The rest of D3 matches the build. That covers the `nava-web` S256 and password-grant setting, tokens kept in memory, and `code`/`state` stripped from the URL. The CI-C12 line ("PKCE required and password grant off") and the corrected Consequences bullet match the test.

## Your question 1: the residual, from the mechanism side

The decision belongs to Security. I agree that with no install before M1 the window is empty in practice.

The upgrade note, though, depends on the operator remembering to run the tool. A mechanical detector needs no new credential: the onboarding account already holds `view-clients`. At start-up, nava-core could list clients with `nava.registered=true` and S256 missing, then log at error level and set a gauge. This only reads, so it is not Option C. I propose it as a **non-blocking follow-up**, not an E3 condition.

## For the Security check (I did not act on this)

T4 means a leaked onboarding credential can already read the secrets of `nava-platform` and `nava-groupsync` (`view-clients`). With `manage-realm` it can also, per Keycloak's admin model, change client-registration policies, authentication flows and realm keys. This came in with TICK-814/822 and E3 does not change it. It does mean the "create-only" framing understates what the account can already do.

- **Spike to settle it:** as `nava-onboarding` on 26.8.1, call `GET /admin/realms/nava/clients/{nava-platform id}/client-secret` and `PUT /admin/realms/nava/components/{allowed-client-scopes policy id}`.
- **Pass/fail:** 403 on both means the concern is void. A 200 on either means it belongs to Security as a separate issue. It is not an E3 blocker.
