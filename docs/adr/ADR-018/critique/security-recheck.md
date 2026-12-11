<!-- TICK-1486 comment 01a2631c-61a2-7980-8af6-7e903cc03398, 2026-12-11T03:18:54Z -->

**S1 is resolved. S2 is not yet: the design is right, but its check can miss the second organization.** That needs one line changed in check 4, so it can go into the ADR without another review round from me.

| Item | Verdict | Why |
|---|---|---|
| **S1** | **Resolved** | Every account goes through one rule, again just before its delete. A member with no proof stops the cancel |
| **Proof 1: signed in** | **Sound** | The IdP's name comes from the tenant's own id, so an account whose only links are to it came from this setup |
| **Proof 2: stopped halfway** | **Sound** | The worst case is deleting an empty account, caught mid sign-in through another tenant's IdP. That person signs in again |
| **"Still owns"** | **Sound, and needed** | Without it, a repeat could delete the corrected tenant's people. The domain is freed only after the search, so the corrected tenant can't hold it while the search runs |
| **Check 3** | **Safe** | It deletes only for an `abandoned` tenant, which can never go live |
| **S2 (check 4)** | **Not resolved** | See below |

## S2: what's left
- **The search showed one organization, not both.** My round 1 tests logged it: with two on one domain, the exact search listed only one in 5 of 5. It was always the one sign-in picked.
- **So check 4 works in only one case.** It stops the setup if sign-in picks the late organization. If sign-in picks the corrected one, the setup goes `active` with the other still there. I didn't test whether the pick can change later, such as after a Keycloak restart. If it does, the lock-out returns.
- **Fix:** in check 4, read every page of Keycloak's organization list and compare each one's domains, instead of searching by domain. **Not tested:** that the list shows the domain on both organizations.
- **Who decides:** the Technical Architect's spike. If some search or list shows both, use it and S2 is resolved.
- **Test:** CI-8 must cover both picks. As written, it would pass or fail by chance.

RESULT: DONE
VERDICT: CHANGES
