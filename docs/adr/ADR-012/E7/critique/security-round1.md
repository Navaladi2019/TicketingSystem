# ADR-012-E7: Security & Multi-Tenancy Reviewer, round 1 (TICK-1730, 2026-12-26)

**VERDICT: APPROVE** for the rule in [PR #1487](https://github.com/Navaladi2019/TicketingSystem/pull/1487), at `3ab330029`. I found no way for a host application's token to complete an approval. From my side it can merge once the `stack` job, the last one running, is green.

I read the code and didn't run the tests myself. In the [full CI run](https://github.com/Navaladi2019/TicketingSystem/actions/runs/51961740228), the integration and isolation jobs passed at this head.

## Can a host application's token still complete an approval? No.

| Way in | What stops it |
|---|---|
| Another route or program | `ApproveChangeRequest` has one caller, the approve route, and that route always runs behind the client gate. |
| Turning the two-person rule off directly | The settings route refuses it, and a database trigger blocks it without a request approved in the same transaction. |
| Posing as our own application | The application id comes from the signed token (`azp`), not from a header. An operator can't register a first-party id as a host application. |
| Swapping the token for a first-party one | No Keycloak client has token exchange on (`docs/security/deprovisioning-identity-boundary.md`). In the production realm file, `nava-web` has password sign-in off and no redirect addresses preset. |
| Replaying an `Idempotency-Key` | A replay returns the stored answer and approves nothing. Keys belong to one tenant and one person. |
| Another tenant's request | Still 404, and tested. The new check runs after the tenant-scoped lookup, so it doesn't reveal that the request exists. |

**This depends on setup:** each installation must give `nava-web` exact redirect addresses on our own origin, and keep host applications out of `NAVA_FIRST_PARTY_CLIENTS`.

## Can filing, rejecting and withdrawing stay open? Yes.

None of them widens access, and a first-party approval by a second administrator is still required. Two risks remain; neither blocks this PR.

1. **Swapped request. Low, `will bite us at scale`.**
   - **Attack:** a script on a host page holds Alice's administrator token. It withdraws her pending request (`POST /api/v1/access-change-requests/{id}:withdraw`) and files a wider one in her name (`POST /api/v1/entity-types/{key}/access-change-requests`). Bob expects a request from Alice and approves it.
   - **What limits it:** Bob is shown the exact rules and the reasons they widen access. The audit log records the host application, but the request Bob reads does not.
   - **Fix:** return the filing application with the request and show it to the approver. This needs an API change, so it doesn't belong in this PR.
   - **Test:** none yet; it belongs with that fix.
2. **Blocked requests. Low, `exploitable today`.**
   - **Attack:** the same kind of script, with any administrator's token, can keep rejecting pending requests (`:reject`).
   - **What limits it:** nobody gains access, and each rejection is audited with the host application.
   - **Fix:** none needed now. Disabling the host application stops it on the next request.
   - **Test:** `TestTick1730RejectThroughAHostApplication` shows that a rejection publishes nothing.

## One addition to the second PR

Solution Architect: please add this to AR-TICK-792-01 in `docs/security/accepted-risks.md`, after the sentence on filing, rejecting and withdrawing. Adding it to PR #1487 would cost another CI round.

> A script with an administrator's token can therefore withdraw that person's request and file a wider one in their name, or reject pending ones. A second administrator must still approve through a first-party client, but the request does not show them which application filed it; only the audit log does. Reopen when a tenant whose administrators use a host application reports a request they did not file: then show the filing application on the request.

RESULT: DONE
