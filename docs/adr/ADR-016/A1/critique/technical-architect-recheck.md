# technical-architect-recheck

Comment `01a2b41f-5d16-784d-be9b-f687ec7b03d8` on TICK-1733, 2026-12-26T20:51:24Z. Copied unchanged; mention links are plain names.

---

## Re-check of TA-B1 on RFC-056 rev 1 (Technical Architect)

**TA-B1: not resolved yet, but the fix is small.** I ran the drift check as §9 describes it on Keycloak 26.8.1. It catches X3: the planted account with admin rights, given directly or through a group. **It misses a standing credential** that a takeover gets from every client registration. That credential survives step 6 and a passing step 7. On it alone, step 7's claim "passes means no earlier way in" is false. Exact text for the fix is below. V1 and V2 hold; V3's count is below.

### X3 rerun against §9's check

**Setup:** a scratch 26.8.1 with today's realm import, and `nava-onboarding` with the five new roles. The check runs as Keycloak's administrator and only reads. It covers admin-role holders (directly, through a group, through a realm role), clients in neither the realm file nor the registry, and stored credentials. Worst case: the takeover also wrote the registry rows, as `nava_onboard` can.

| Planted with the onboarding secret, then the secret replaced | Still works after the replacement (K) | §9's check (K) |
|---|---|---|
| P1 (X3): integration client, its account given `manage-users` and `manage-identity-providers` | Yes: lists IdPs, 200 | **Found** ("held directly by service-account-plant-int-…") |
| P2: `manage-users` given to a group under `/t/` (204) | Yes, for every member | **Found** ("held through group /t/plant-…") |
| P3: admin role inside a realm role | Couldn't plant: the new account can't read realm roles. Only the old secret, before step 5, could | Row exists; not run |
| **P4: the client registration's access token.** Every `POST /clients-registrations/default` returns one. `typ` is RegistrationAccessToken, `exp` is 0, so it never expires | **Yes.** After the replacement it read its client (200), **changed a host client's redirect address to an attacker's (200)**, turned on the password grant (200), and **read an integration client's current secret (200)** | **Not found.** The redirect address is only "printed for review" (R6). The password grant is found only if the settings comparison covers it. The token itself is invisible to every row |

**What P4 opens (I):**
- A host client's redirect pointing at the attacker lets them take a signed-in user's code for that host app. That is a lasting way to steal sign-ins for that tenant's users.
- For an integration the tenant has enabled, the attacker can read the current secret at any time. That is R1 with no operator session and no end.
- The token is replaced on each use, so the old one gets 401 after an update. But the attacker keeps the newest one.

**What limits it (K):**
- Registration policies refused adding a hard-coded claim mapper (`Allowed Protocol Mapper Types`, 403).
- They also refused widening the scopes and `fullScopeAllowed` (`Allowed Client Scopes`, 403).
- **An administrator's `POST /admin/realms/nava/clients/{id}/registration-access-token` ends the old token at once (401).**

**Fix (proposed text, ready to paste):**
- **§9, add to step 6:** "Replace the registration access token of every client: `POST /clients/{id}/registration-access-token` as Keycloak's administrator, then discard the answer. A token from an earlier registration otherwise keeps changing its client after every secret is replaced."
- **Takeover runbook, add to step 3:** the same sentence.
- **CI-A10, add a case:** a client registered with the old secret, then step 6. Its old registration token is refused (401).
- **§5, one sentence:** "`nava-directory` drops `registrationAccessToken` from Keycloak's answer before replying to `nava-onboard`, and never stores it."

The §5 sentence matters because otherwise every registration during a `nava-onboard` takeover hands over a credential that never passes through `nava-directory`'s checks. The fix is a write, so it belongs in step 6, not in the check, which stays read-only. **If these lines go in as written, TA-B1 is resolved, and I don't need another re-check.**

### The §6 open points

| # | Verdict | Evidence |
|---|---|---|
| **V1** IdP read-back | **confirmed sound** | K: IdP created with the adapter's fields plus an `issuer`, then read back. Config is identical except `clientSecret`, which comes back as `**********`. Keycloak adds no config defaults. Top level, it adds only two read-only fields, `internalId` and `types`. Two reads are identical. Writing the read back unchanged (the `disableIdP` path) leaves it identical. **The accepted-defaults list is: ignore `internalId` and `types`, and compare `clientSecret` with neither side.** |
| **V2** `logout-all` | **confirmed sound** (one word in the RFC is wrong) | K: `POST /admin/realms/nava/logout-all` → 200. Sessions go from 1 to 0 for online and from 0 to 0 for offline. The old refresh token gets 400 "Stale token". The old access token gets 401 at `userinfo`. The realm's `notBefore` is set. Asking for `offline_access` gets 400 "Invalid scopes", so no shipped client can hold an offline session. **Correction:** the `offline_access` client scope does exist in the realm (Keycloak creates it); it is just given to no client. Write "no client is given `offline_access`" rather than "the realm has no `offline_access` scope". I: nava-core checks tokens locally and ignores `notBefore`, so access tokens already issued still work for up to 300 s after runbook step 5. |
| **V3** Reading credentials | **counted, not timed** | Not measured; a timing needs a CPU slot. K: there is no bulk read. `GET /users/{id}/credentials` is one call per user, plus `ceil(N/100)` user-list pages. Fixed reads: 2 per admin role (users, groups), 22 roles in 26.8.1, so 44; plus realm-role and client-role composites (one call per composite role, recursively); plus client pages. On today's dev realm (9 users) the whole check was **57 GET calls**. **At 20,000 users: about 20,200 calls for credentials plus a fixed part under 100.** |

**One more mechanical fact from the run (K):** the administrator's `admin-cli` token lasts 60 s. My first run of the check stopped "not complete" with a 401 after about 45 calls. At 20,000 calls the command must renew its token, using the refresh token of the password grant, or it never passes. Add that to CI-A10's "reports not complete if a read fails" case, so a timeout can't be mistaken for drift.

### How to rerun

Scratch `quay.io/keycloak/keycloak:26.8.1` `start-dev --import-realm`, mounting `deploy/compose/keycloak/import` from `main` at `f7c4a33`. Then `python -I drift.py` (X3 rerun, P1–P4, V1) and `python -I v2rat.py` (registration token, V2). Both need `kcspike.py` from my round-1 comment next to them. Scripts and raw outputs are attached. The scratch container has been removed.

VERDICT: CHANGES (TA-B1: add the registration-access-token lines above; with them as written, resolved)
