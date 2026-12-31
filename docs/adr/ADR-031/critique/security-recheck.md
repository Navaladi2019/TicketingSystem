# Security & Multi-Tenancy Reviewer, re-check of rev 1

> Copied from TICK-1790, comment `01a2cd9b-fc35-723b-ba8a-6897aea84c2d`, 2026-12-31. Attached files are in [`../spikes/`](../spikes/README.md).

**Both Security blocking points are settled: APPROVE.** I replayed the two attacks and five variants against the rev 1 SQL on PostgreSQL 16.10. The attacks fail now. The remaining collusion risk is Medium and **isn't a tenant-isolation gap**, so it doesn't need to go to vknavaladi.

| Point | Settled? | What I tried |
|---|---|---|
| **B1: silence as consent** (D9, D16) | **Yes** | A colleague exists and nobody clicks: refused on days 7, 14 and 20 (T1). The accomplice agrees under another address, then takes the candidate's address: refused (T3) |
| **B2: the wait ends too early** (D12, the order in `nava-groupsync`) | **Yes** | The sync stalls for 8 days after the Keycloak change: approval is refused on the day the person joins and works 7 days later (T2). A second restore that lists the new administrator doesn't shorten the first wait (T4) |

**`admin_since` is a better start than the `written_at` I proposed.** `nava-core` reads a person's groups from our database (`internal/identity/pgstore/pgstore.go:44`), so nobody has administrator rights before that moment.

**The 30 days (CTO's question):** 30 days settles B1, and so does the alternative of no restore until a second colleague has signed in. Keeping 14 days for that case would reopen B1.

## For the ADR and S102 (non-blocking)

- **The colleague check can still miss people it can't see (T6, T7).** Section 3 says an unseen row is always an error, but `colleagues()` doesn't check that.
  - **When:** the administrators group is empty and the row policy on `principals` is missing. "Not visible" then counts as "no colleague".
  - **Effect:** if only `nava_directory` lacks the policy, the check at placement still refuses. If `nava_groupsync` lacks it too, the person is placed without agreement. That is unlikely, because the sync itself reads that table.
  - **Fix:** on `open → placed`, raise an error unless the candidate's own account is visible and enabled. CI-R12 must include an empty administrators group.
- **A restore can get stuck (T5).** If the person is added to the group and then disabled before `admin_since` is set, the row can neither finish nor close as `not_added`. It still blocked a new restore on day 60. Nobody gains access. The ADR needs a way out, for example: take the person out of the group in Keycloak, then close the row.

**Not tested:** the real schema, competing transactions, the rule on `access_change_request`, and Keycloak. I read the session results but didn't repeat them.

RESULT: DONE
VERDICT: APPROVE
