# security-recheck

Comment `01a2b424-e781-7264-82cb-e62cd3df7e11` on TICK-1733, 2026-12-26T20:57:27Z. Copied unchanged; mention links are plain names.

---

**Security re-check of RFC-056 rev 1.** SEC-B1 and SEC-B2 are resolved. TA-B1's fix still has two gaps on my side. **If the four texts below go in as written, I approve and need no further re-check.**

| Item | Result |
|---|---|
| **SEC-B1** support sessions | **Resolved.** The risk text and CI-A1 both cover a live support grant |
| **SEC-B2** groups added after enabling | **Resolved.** Once the tenant has an `embedding_client` row, bind can only confirm groups. `nava_app` can't delete that row, so the block can't be reset. The bind-and-enable race gives an attacker nothing beyond binding just before, which is TICK-1835 |
| **TA-B1**, first IdP record for existing tenants | **Not resolved:** gap 1 |
| **TA-B1**, R5 and R6 at Medium | R5 acceptable with an earlier trigger. **R6 not yet:** gap 2, and text 4 |

## Gap 1: the first IdP record can store the attacker's settings (Medium)

**Scenario:** the command prints the genuine settings and the customer confirms them. Before `--record-idp` runs, someone holding the old secret (until step 7's wait ends), or a later takeover of `nava-directory`, rewrites the IdP. As described, nothing ties what is stored to what was confirmed. The rewritten settings become the trusted record, and every later check passes.

**Text 1, §9 "Tenants that exist before the upgrade":**
> The command prints the settings with a fingerprint. `--record-idp` requires that fingerprint, reads the IdP again, and refuses if it differs. The first record is made only after step 7's 5-minute wait. The customer reads the client ID, issuer, addresses and certificates **from their own login system**, through a contact we already had, not one taken from the platform. The operator compares them with ours. The same applies when a customer changes its IdP later.

**Text 2, takeover runbook step 6:**
> For every tenant set up, or whose IdP was recorded, during the suspected period, confirm the IdP settings with the customer again. That record may be the attacker's own.

## Gap 2: a token made before the upgrade can outlive all of it (High until fixed)

R6's list of what the check can't see leaves this out. I ran it on Keycloak 26.8.1 with today's `nava-onboarding` secret:

| Step | Result |
|---|---|
| Set the realm's token and session lifetimes to 10 years | 204, because the account has `manage-realm` today |
| Sign in as alice | Token valid for **315,360,000 s (10 years)** |
| Put the lifetimes back | 204; all three are back at their shipped values |
| Remove `manage-realm`, replace the secret, run `logout-all` | All succeed; the old secret gets 401 |
| Give the token to our real resolver (`keycloak.Adapter.Resolve`) | **Accepted for tenant A** |
| Replace the realm's RS256 signing key, then try again | **Refused:** `invalid_token: kid` |

- **Why the check misses it:** the settings are back to normal, and the token isn't stored anywhere in Keycloak. Our resolver checks tokens offline and has no maximum lifetime.
- **Who can do it:** only someone who took over the service, or its secret, **before** step 5. The new account can't change realm settings (U2). So replacing the keys once, in the upgrade, closes it.

**Text 3, §9 step 6:**
> Replace all four generated keys of the realm `nava` and delete the old ones. Then restart `nava-core` and every other service that checks `nava` tokens, because they cache the old key. Everyone signs in again. A token signed before this step stops working, whatever its lifetime.

Add to CI-A10: a 10-year token made with the old rights is refused after step 6. As a second layer, I suggest the resolver also refuses tokens whose `exp - iat` is far above the realm's setting. That can be its own task.

## R5 and R6

**Text 4, §11 and the drift check table:**
> **R5 and R6 trigger:** *before* the first production customer goes live. **Host-client redirect addresses:** a finding unless they are in the expected-items file, not only printed.

- **R5 is acceptable at Medium** with that trigger. There is no production customer today, and the check runs in every upgrade of this kind and after any suspicion.
- **R6 is acceptable at Medium** once texts 3 and 4 are in. The Technical Architect's re-check showed a leftover registration token can point a host client at an attacker. Ending that token doesn't undo an address already changed, so a passing check must not hide it.
- **The rest of R6 is fine.** Changed groups and same-company links need an attacker who already has an account that can sign in at that customer, and runbook step 6 has the customer confirm its administrators. Our own database rows stay a stated limit.
- **AR-030 and AR-TICK-1479-01 stay Medium after step 7,** with these texts in.

I agree with the Technical Architect's registration-token fix. It and text 3 both belong in step 6 and don't overlap.

**How I tested:** scratch Keycloak 26.8.1 with today's development realm import. Alice signed in through the development client `nava-test` with her password; an attacker in production would use a reset password or a rewritten IdP (U6). The resolver was the real code with a stubbed database that returned an active tenant and an enabled user. I replaced only the RS256 key; that the other three keys end refresh tokens and emailed action links is from how Keycloak signs them, not tested. Script and test are attached; nothing was pushed, and my scratch containers are removed.

VERDICT: CHANGES (TA-B1: texts 1 to 4; SEC-B1 and SEC-B2 resolved)
RESULT: DONE
