<!-- TICK-1486 comment 01a26303-06ef-7c0f-b6b4-8398930b249f, 2026-12-11T02:51:12Z -->

**RFC-040 needs one change before it can go ahead: a cancel can leave behind a login account that stops the customer's admin from signing in after the corrected setup (B1).** Everything else holds or has a small fix. I ran all four Keycloak spikes and the CTO's extra test on Keycloak 26.8.1 with PostgreSQL 16.10.

## Blocking

**B1. A sign-in that is halfway through can leave an account no cancel will ever find (V3, step 2).**
- **Scenario:** the admin is mid sign-in when the cancel runs. Keycloak has created the account but not yet linked it to the IdP. Deleting the organization and IdP strips its remaining ties.
- **Known:** 2 of 80 timed races left such an account, with no IdP link and no organization. Signing in to the corrected setup then failed: `409 User with email … already exists`.
- **The RFC's fallback doesn't work.** Both leftovers came from the 40 runs that listed accounts again after 2d: by then there is no link or membership to find them by. Repeating the cancel can't find them either, yet it returns 200.
- **Fix:** in 2f, before step 3 frees the domains, also search accounts by the tenant's email domains. Delete those with no IdP link, group, organization, password or role. Leave any other account alone and log it.
- **Evidence for the fix:** 0 of 40 left behind when I listed accounts until none were left, then ran this search after 1 s. At a 2-in-80 rate, 40 runs can't prove it. That run didn't check passwords or roles.
- **Also needed:** `nava_onboard` must be able to read the tenant's own domains. CI-6 should add an account with no link and no organization.

## CTO's question: can a setup that lost its lock re-take the domain in Keycloak?

| Corrected setup's progress | Result |
|---|---|
| Organization already exists | **No.** Keycloak answers 400 "already linked" |
| Domain claimed in our database, organization not created yet | **Yes.** The corrected setup gets `domain_claimed`; repeating the cancel clears it |
| Both create the organization at the same moment | **Sometimes both succeed:** 3 of 100 simultaneous attempts. Keycloak doesn't reliably enforce one organization per domain |

In the last case, finding the customer by email domain offered only one of the two IdPs, the same one each time. It may be the cancelled one, and nobody gets an error. Sign-ins that name the IdP (`kc_idp_hint`) were unaffected. *Inferred:* no data is exposed, because the cancelled tenant can't become active.

## Non-blocking

| # | Issue | Fix |
|---|---|---|
| N1 | Section 4's gap leaves a late organization until someone repeats the cancel, and the last case above gives no sign that it's needed | If `Bind` finds the tenant no longer `provisioning`, the setup deletes the organization and IdP it just created. Also check the lock is still held before `CreateTenantOrg` |
| N2 | D7's check (2a) runs before the IdP is disabled, so someone who signs in between is deleted unchecked | Disable the IdP first, then check |
| N3 | D7 doesn't stop for a local account with a password or a role, such as an operator added to the organization. Our sign-in flow marks every member `UNMANAGED`, so membership type can't tell them apart | Also answer `abandon_conflict` for accounts with a password or a non-default role |
| N4 | `abandon_conflict` is found only after `abandoned` has committed, so the setup can't be resumed | Run the same check read-only before step 1 too |
| N5 | Our adapter doesn't recognise Keycloak's "not found" for organizations: the text is in `errorMessage`, and `notFoundError` in `admin.go` has no such route | Accept exactly `Organization not found.` there. In 2f, "gone" means the alias search returns an empty list |
| N6 | `PGStore.Lock` also waits for a free pool slot | `TryLock` must not wait for the slot either |

## Spike results (section 11)

| # | Verdict | Measured |
|---|---|---|
| V1 | **confirmed sound** | `idpAlias` found all 120 linked accounts; alias prefixes and wildcards match nothing. **It returns 100 by default, so list every page before deleting** |
| V2 | **confirmed sound** | The domain was free at once, 50 of 50. Deleting the organization does **not** delete its members, so 2b is required |
| V3 | **refuted in part** | A sign-in that hasn't created its account yet is stopped (404 or 500). One that has can leave it behind: B1 |
| V4 | **confirmed sound** | The onboarding account can make every call in step 2 that I tried; none was refused |

**Also confirmed:** deleting the old account lets the same admin sign in to the corrected setup, and keeping it blocks them (CI-6). From the code, `Activate` only moves a `provisioning` tenant, and `CreateTenantOrg`'s rollback runs while the lock is held.

## How it was run
- **Pass criteria:** the four assumptions as section 11 states them; for B1, no leftover account.
- **Setup:** throwaway containers with our `realm-nava.json` from `main` `3007fc1d1`. I replaced the stand-in company realm with a blank one, because ours rejected the `openid email profile` scopes when imported alone.
- **Not tested:** our Go code, since the spike calls Keycloak's API directly; more than one Keycloak node.
- **Rerun:** split the attachment at its `#####` lines. Run `up.sh` from the folder holding the `TicketingSystem` checkout, then `fix.py`, then each test, with `clean.py` in between.

RESULT: DONE
VERDICT: CHANGES
