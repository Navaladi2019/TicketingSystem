> Archived from TICK-1874, comment `01a2ba4c-9f55-7271-80c3-945244b43e0c`, 2026-12-28T01:38:33Z. Author: Technical Architect.

**Technical Architect, critique round 1 on RFC-061: the design holds in Keycloak 26.8.1. Device login (U2) does not get round D4 for a client our code creates, but the guarantee rests on a default we never pin.** I ran one spike for U1 to U5 against a real Keycloak 26.8.1 loaded with the repo's `realm-nava.json` (`main` at `2b58b279`). Four of the five assumptions hold as written. U5 is worse than the RFC says: the `issuer` setting gives no protection.

## Findings

| # | Mechanism | Verdict | Evidence | Known / Inferred |
|---|---|---|---|---|
| **U2** | Host clients can't use device login (no redirect address needed) | **non-blocking**, needs a text change | A client registered with the exact `EnsureHostClient` payload gets `unauthorized_client` for device login, password, implicit, client credentials and CIBA. **But** the same registration route accepted a client with `oauth2.device.authorization.grant.enabled=true` and `directAccessGrantsEnabled=true`, and both flows then issued tokens (`aud=nava-api`). `sameHostClient` doesn't check the device, CIBA or token-exchange switches, so adopting such a client would pass | Known (spike) |
| **U1** | A signed-in user is sent to the extra address without being asked | **confirmed** (the risk is real) | After one sign-in through the good address, a request to the extra address returned `302` to `https://evil.example.test/steal` with a code. That happened both without `prompt` and with `prompt=none`. No page was shown, and the code was exchanged at the extra address (`200`) | Known (spike) |
| **U3** | A token from an unapproved application holds no name or email | **confirmed** | Access token claims: `aud azp auth_time exp iat iss jti scope sid sub typ`. User-info returns only `sub`. With `scope=openid organization` it adds `organization: {tenant-a: {id: …a1}}`. So the operator learns the internal user id, the tenant alias and the tenant id | Known (spike) |
| **U4** | Redirect addresses are matched exactly, ports included | **confirmed**; D6 needs nothing stricter | Only the exact string matched. Each of these was refused (`400`): a different or default port, a trailing `/`, an extra path, an upper-case host or path, an added `?x=1`, a `#f`, `/x/../cb`, `%2f..`, `http`, a trailing-dot host, and `user@`. A registered `?to=a` matched only itself | Known (spike) |
| **U5** | Keycloak accepts a staff sign-in server whose token and key addresses are on another host than its login page, and one with no issuer | **confirmed, and worse than the RFC says** | The onboarding account created such a provider (`201`) and linked it to `tenant-a` (`204`). The operator's server signed an ID token, Keycloak accepted it, and a session for `tenant-a` resulted. A second sign-in with the same `sub` reached the same user. **After `issuer` was set to the customer's real issuer, a token the operator signed and labelled with that issuer was accepted too** | Known (spike) |
| **D5** | The gate compares approval with registry on every request | **non-blocking** | Both lists live in our database. The addresses Keycloak actually redirects to are not compared, and a change made in Keycloak isn't caught. CI-N13 covers the database only | Known (code: `clientgate.go`, `hostclient.go`) |
| **D2** | Offer table and new route, instead of the runner-up | **confirmed** (section below) | | Inferred (design) |
| **D7** | Create-only through the client registration service | **non-blocking** (pin risk) | Keycloak 26.8.1 logs `KC-SERVICES0112: Client registration provider 'default' is deprecated and will be removed in a future release. Migrate to the Admin REST API.` on every registration | Known (spike log) |
| **I5 path** | An unapproved token reaches no customer route | **confirmed** | Only `nava-core` verifies `nava-api` tokens (`cmd/nava-core/identity.go`), and its handler chain runs `clientgate` (`internal/server/api.go:187-197`). `nava-onboard` verifies operator tokens only | Known (code) |

## What to change in the revision

1. **U2: pin the switches, and check them on adoption.** `EnsureHostClient` sets `oauth2.device.authorization.grant.enabled=false`, `oidc.ciba.grant.enabled=false` and `standard.token.exchange.enabled=false` explicitly. `sameHostClient` refuses a client where any of them is anything but `false` or absent. CI test: a client that was created first with device login on is `ErrClientConflict`, not adopted. Without this, an approved client that carries device login lets an operator phish with a device code. The user then approves on Keycloak's own page, and the token's `azp` is an approved client. The approval only covers redirect addresses, so D4 would be bypassed.
   - *Why non-blocking:* adoption only happens if someone holding the onboarding credential created the client first. That credential already has `manage-identity-providers`, which is the U5 attack and worse. Two lines of code close it anyway.
2. **D5: say what it doesn't cover.** Add one line to D5: "compares our two records; drift in Keycloak is detected by S95 `check-drift`". The compared set of `check-drift` must include `redirectUris`, `webOrigins`, the three switches above and `directAccessGrantsEnabled`.
3. **D13 / section 5:** reorder the table so that **`tokenUrl`, `jwksUrl` and `userInfoUrl` are the trust root** (OIDC) and `issuer` comes last. U5b proves a matching issuer with the operator's key address passes. Keep "the customer sends their issuer and we compare the published settings", but the comparison must be on `jwks_uri` and `token_endpoint`. Matching the issuer string alone proves nothing.
4. **D6:** U4 shows Keycloak matches host names case-sensitively. Registration should refuse a host name that isn't lower case, so the address the administrator approves is exactly the one that works.
5. **Pin list:** proposed entry below.

## D2: is the offer table worth it?

**Yes.** The runner-up's cost is not the guessable id but what the addresses reveal. `https://support.acme.example/cb` tells another tenant that Acme is a customer, which is a cross-tenant leak under I1. I checked the cheaper shapes, and each breaks an existing decision:

| Alternative | Why it doesn't fit |
|---|---|
| A `tenant_ids` array on the registry | The registry has no UPDATE right, so offering to a second tenant needs one. That breaks D7 and the grant in `db/grants.yaml` |
| An `offered` state in `embedding_client`, written by the operator service | `nava_onboard` would get write access to the approval table, which D10 and CI-N17 forbid |
| Tenant list in the registration body only | A host application that serves several tenants could gain a tenant only by being registered again. Every existing tenant would then have to approve again (D7) |

An insert-only tenant table with row-level security is the smallest shape that keeps "the operator can't write an approval" true mechanically.

## Proposed pin-list entry (for the owning engineer to commit)

```
keycloak 26.8.1 — client registration provider 'default' is deprecated (KC-SERVICES0112, logged on every
registration, observed 2026-12-28). ADR-007 D13 / RFC-061 D7 rely on it so that nava-onboard can create
clients without manage-clients. Before any upgrade that removes it: decide how nava-onboard creates
clients without gaining edit rights. Do not upgrade past its removal without that decision.
```

> The spike report and its scripts are in [`../spikes/technical-architect/rfc-061-u1-u5-spike.md`](../spikes/technical-architect/rfc-061-u1-u5-spike.md).

**VERDICT: APPROVE WITH CHANGES.** There is nothing blocking. The design survives contact with Keycloak 26.8.1. The revision should add changes 1 to 4. D2 stays as written.
