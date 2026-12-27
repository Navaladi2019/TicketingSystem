# technical-architect-round1

Comment `01a2b3e9-bc36-7cd2-afa6-9cabc655b262` on TICK-1733, 2026-12-26T19:52:49Z. Copied unchanged; mention links are plain names.

---

## Critique round 1 on RFC-056 (Technical Architect)

**Short version:** all nine Keycloak claims hold on 26.8.1. U6 is worse than the RFC assumed: rewriting a live IdP makes a working false sign-in. `nava-directory` earns its place against options B and D. **One blocking item, in the upgrade (§9):** a new secret does not undo what an earlier takeover planted. I showed an account made with the onboarding secret still resets passwords after that secret is replaced.

### Findings

| # | Mechanism | Verdict | Evidence (K = Known, I = Inferred) |
|---|---|---|---|
| U1 | All adapter calls work with `manage-organizations` in place of `manage-realm` | **confirmed sound** | K: 42 of 42 admin routes the adapter uses pass with the swapped roles: org create/read/delete, IdP create/read/disable/delete, IdP mapper, org-IdP link, host and integration registration, service-account lookup, org member add, groups, membership, user reads, disable and logout, and the removal reads and deletes. Baseline with today's roles: the same. |
| U2 | Without `manage-realm`, keys, registration policy, flows and realm settings answer 403 | **confirmed sound** | K: 403 for: `POST /components` (rsa-generated key, imported rsa key, `max-clients` registration policy), `DELETE` of a registration policy, `POST /authentication/flows`, realm `PUT` (browser flow, `registrationAllowed`), `PUT /events/config`, `GET /keys`, `PUT` of `nava-web`'s redirect URIs, `POST /client-scopes`. Also 403: admin `POST /clients` with only `create-client`, so client creation goes only through the registration endpoint and its policies. |
| U3 | `nava-onboarding` can make every call `nava-platform` makes | **confirmed sound** | K: every runtime route in U1 passed with the `nava-onboarding` token. In compose, only `nava-onboard` uses `nava-platform` (`compose.yaml:614`), so disabling it in step 5 breaks no other service. One adapter route, `GET /organizations/members/{id}/organizations`, gets 403 with `nava-platform` even today. That is `PlaceInvitee`'s `nava-groupsync` route, and it passes with the swapped `nava-onboarding`. |
| U4 | `manage-organizations` exists in an upgraded realm | **confirmed sound** | K: I imported `testdata/realm-nava-pre-s23.json` on **26.1.3** (the pin floor). There the role is **absent**: only `view-organizations` exists. Then I started 26.8.1 on the same database. The log shows `migrated realm nava to 26.8.0`, the role exists, and `realm-admin` includes it. So `realm-upgrade` only needs to assign the role. Keep a "refuse if absent" check anyway. |
| U5 | Removing a role takes effect at once | **confirmed sound** | K: one token, `manage-realm` held: `POST /components` 201. Role removed, **same token**: 403. Keycloak checks admin roles live, not from the token, so §9 step 5 needs no 5-minute wait. |
| U6 | `manage-identity-providers` alone makes a false sign-in through a live IdP | **confirmed: worse than assumed** | K: with the swapped roles, `GET` then `PUT /identity-provider/instances/idp-tenant-a` (alias kept). New client ID, secret, auth, token and JWKS URLs, and issuer all point at a login the attacker runs. A browser sign-in to `nava-web` with `kc_idp_hint=idp-tenant-a`, as the attacker's user (a different email, same external subject), returns a code. The token has `sub` = alice's Keycloak id, `email` alice@tenant-a.test, `organization` {tenant-a: 00000000-…a1}, `idp` idp-tenant-a, `aud` nava-api, `azp` nava-web, the nava issuer. I: `Resolve` would accept it. It checks issuer, the org binding, that the `idp` is in the binding's aliases, that the principal is synced, the federated links, and enabled. Every input equals a real sign-in. I did not run it through nava-core. |
| U7 | With FGAP, managing a group's members lets you reset a member's password | **confirmed sound** (option B fails) | K: scratch realm, FGAP v2 on. With only `manage-membership` and `manage-members` on group g1, the account can't add users to g1 (403) and can't reset a non-member (403). It **can** reset a member's password (204). Add `Users: manage-group-membership`, which binding an integration account needs: it then puts any user into g1 (204) and resets their password (204). FGAP v2's resource types are Clients, Groups, Organizations, Roles, Users. **No IdP type**, so B can't scope U6 at all. |
| U8 | A replaced secret ends at once; issued tokens live up to 5 minutes | **confirmed sound** | K: token lifetime `exp - iat` = 300 s, no `sid`. After the secret is replaced, a token request with the old secret gets 401 and with the new one 200. **The old access token still gets 200** from the admin API. Also K: disabling a client kills its live tokens at once (401), so step 5's disable of `nava-platform` takes effect immediately. |
| U9 | `manage-users` can't map admin roles or impersonate | **confirmed, with a gap** | K: 403 for mapping `manage-realm`, `realm-admin` and `impersonation` (roles it doesn't hold), and for `POST /users/{id}/impersonation`. **But 204 for mapping a role it holds** (`manage-users`) to a customer user, and for mapping the realm role `tenant-admin`. Password reset: 204 (R2, as the RFC says). See B1. |
| §9 | Upgrade order | **blocking** (B1), otherwise sound | See below. |
| §10 | `nava-directory` vs. B and D | **confirmed sound**, with a different reason for D | See below. |

### B1 (blocking): step 6's new secrets do not end an earlier takeover

**Mechanism.** Any holder of `manage-users` can give a role it holds to any account. The registration endpoint can make new confidential clients.

**Failing scenario.** All in K, file `extras.py` X3:
1. With the `nava-onboarding` secret, register an integration client: 201.
2. Give its service account `manage-users` and `manage-identity-providers`: 204.
3. Replace `nava-onboarding`'s secret, as §9 step 6 does.
4. The new client's own token still lists IdPs (200) and resets alice's password (204).

Today's service also holds `manage-realm`, so an earlier takeover could also have:
- left a signing key (U5 shows `POST /components` 201),
- changed flows or registration policies,
- rewritten an IdP (U6).

None of this ends when the secret changes. D9's stated aim ("old copies stop working") is only half met. The same applies to the future R2 response: "replace `nava-directory`'s secret" does not contain a takeover.

**Fix (proposed text for §9, new step 5a, run before step 6; `realm-upgrade --audit-drift`, safe to repeat, exits non-zero on any finding):**
- Holders of each `realm-management` role must be exactly the expected service accounts. Use `GET /clients/{realm-management}/roles/{role}/users` for every role, plus users with a `tenant-admin` realm role mapping.
- `KeyProvider` components must equal the shipped list.
- Every client with `nava.registered=true` must be in `embedding_client_registry`.
- Each tenant IdP's URLs, client ID and issuer must match what setup recorded.
- Flows, flow bindings, registration policies and required actions must match the realm file.
- Run it again after step 6.

The same check belongs in CI-A3, and as a periodic job alerting under D8, because `nava-directory` (R2) and `nava-groupsync` (R3) both keep `manage-users`. **Add to the AR-030 text:** "…and can create accounts holding the same rights, which outlive a replaced secret; the drift check detects them." To change my mind: show a Keycloak setting that stops a `manage-users` holder from granting roles it holds.

### Upgrade order (§9): the rest holds

- **Step 2:** on 26.8.1 the role always exists (U4), so this is only the assignment.
- **Steps 3 and 4:** while both processes hold the secret, nothing changes. That's fine.
- **Step 5** works at once (U5, X1).
- **Step 6:** an old token works for up to 300 s (U8). The runbook should say "wait 5 minutes after step 6 before the drift check's second pass".
- **non-blocking:** step 1 says `nava_app` keeps `UPDATE (slot)` "until a later migration". Name that migration and its step, or the narrowing never happens.
- **non-blocking:** `internal/identitystack` pins `nava-platform` (`runtimeCreds`, `TestRuntimeAccountHasNoRealmOrIdPReach`). Those tests have to move to the new account set in the same task, or CI fails after step 5's realm-file change.

### Does `nava-directory` earn its place? Yes

- **Against A and B.** The secret is measured to forge a sign-in for any tenant through two routes, IdP rewrite (U6) and password reset (U9). It can also plant lasting accounts (X3). FGAP has no IdP type, and its group scope opens resets (U7). No narrowing inside `nava-onboard` removes a sign-in forgery from the process that serves the web page.
- **Against D: the rejection holds, but for a different reason than the RFC gives.** `nava-groupsync` already holds `manage-users`, so it can already forge a sign-in (R3). Adding IdP rights gives it little more in Keycloak. The real cost is the new inbound listener and operator-token check, on a process that writes every tenant's principals and groups in the database. One takeover would then reach both. Suggest that wording for §10 D.
- **What makes it worth it:** the takeover moves from "any tenant, any hour, no trace" to "only while an operator is signed in, a fixed set of calls, alerted". That depends on D5 being strict.
- **non-blocking:** D5 should require an `aud` that names `nava-directory` (an audience mapper on the operators' client). Then a token issued to another operators'-realm client, such as ADR-029's support console, isn't accepted. Add it to CI-A5.

### How to rerun

Scratch `quay.io/keycloak/keycloak:26.8.1` `start-dev --import-realm`, mounting `deploy/compose/keycloak/import` from `main` at `f7c4a33`. Then `python -I kcspike.py baseline|swapped|u2|u5|u8|u9`, `python -I u6.py`, `python -I u7.py`, `python -I extras.py`. For U4: `u4roles.py` against 26.1.3 with `realm-nava-pre-s23.json` imported, then against 26.8.1 on the same H2 volume (`KC_DB_USERNAME=sa`, `KC_DB_PASSWORD=password`).

These are functional tests only: Docker on Windows, 16 cores, no timings claimed. All scripts and raw outputs are attached. Scratch containers have been removed.

**Method note:** I did not run the `internal/identitystack` Go suite. The machine's shared Go module cache has a half-extracted `google.golang.org/protobuf@v1.36.12` (no `reflect/protoreflect`), so the package won't build. Instead I replayed each Keycloak call the adapter makes (routes and payloads from `internal/identity/keycloak/*.go`) over HTTP. That settles the rights questions. It does not prove the Go code paths; CI-A3, CI-A7 and CI-A8 do that. Whoever runs this machine should clear that module directory.

<details><summary>Core of the U6 spike (full file attached)</summary>

```python
# with nava-onboarding = create-client, manage-identity-providers, manage-organizations, manage-users, view-clients
idp = GET /admin/realms/nava/identity-provider/instances/idp-tenant-a
idp.config.update(clientId="evil-broker", clientSecret=..., authorizationUrl=<attacker>/auth,
                  tokenUrl=<attacker>/token, jwksUrl=<attacker>/certs, issuer=<attacker>)
PUT  /admin/realms/nava/identity-provider/instances/idp-tenant-a   -> 204
# browser: /realms/nava/protocol/openid-connect/auth?client_id=nava-web&kc_idp_hint=idp-tenant-a&PKCE...
#   303 -> 303 broker/login -> 200 attacker login form -> POST mallory creds -> 302 broker/endpoint -> 302 client?code=
# token: sub=<alice>, email=alice@tenant-a.test, organization={tenant-a:{id:...a1}}, idp=idp-tenant-a, aud=nava-api
```
</details>

VERDICT: CHANGES (B1 only; everything else is confirmed or non-blocking)
