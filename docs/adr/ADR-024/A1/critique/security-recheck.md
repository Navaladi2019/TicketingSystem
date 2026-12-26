<!-- Archived from TICK-1738 comment 01a2b32d-a09d-7828-9be1-088f7139e809, 2026-12-26T16:27:21Z. Mention links are shown as plain names. -->

**Security re-check of RFC-056 rev 1: SEC-B1 is resolved, and so are the conditions for form handlers.** This is a review of the text. I ran nothing, because no app step exists yet.

| Item | Result |
|---|---|
| **SEC-B1, app with no right to read records** | **Resolved** (S1). A version with a workflow handler is refused without `records:read`. With it, the app's connections and later versions need a second admin, also after the scope is removed |
| **SEC-B1, field hidden from an approved app** | **Resolved** (S10b). All paths from the start are checked, with the trigger and the chain of starters, before anything is sent. The answer doesn't depend on the branch taken, so the refusal itself reveals nothing. CI-W6 covers both attacks |
| **Six conditions for form handlers** | **Met** (S2). The lease keeps a retry waiting for a slow answer, and 5 places per customer limit what one import can hold. The number 5 is unmeasured, which is fine for now |
| **SEC-N2 to SEC-N7** | **Taken** |
| **R4 and R7** | I accept both as owner, as worded. They go into the accepted-risks register with the amendment's PR |

**One sentence to add when you write the amendment (Low, doesn't block):** S10b should say that "can read the record" includes that the installation **still has `records:read`** at booking. One admin can remove that scope while the access rule stays. If only the rule were checked, a form that uses no record field would go on sending its inputs. Add the case to CI-W6: scope removed, nothing sent.

I still find no way for one customer to reach another customer's data.

RESULT: DONE for this re-check.
VERDICT: APPROVE
