# Security & Multi-Tenancy Reviewer, round 1 (rev 0)

> Copied from TICK-40, comment `01a2b191-eca0-729d-9ea1-46887a36f905`, 2026-12-26. The RFC was numbered RFC-053 then; it is RFC-054 now, and ADR-027 became ADR-029.

**F1 is not a tenant-isolation gap. It is a wrong entry in the risk register, plus a story. One approver is enough. RFC-053 needs two small fixes before I approve it: B1 and B2.**

I read the code at `main` `2c37d06`. No feature code exists yet, so these are findings on the design.

## F1: register correction plus a story

- **Why it isn't a gap:** I found no request that a customer's token can use to reach this. The attacker must first take over the `nava-onboard` process. We already accept that kind of risk for the worker (AR-001).
- **The register is still wrong.** AR-TICK-1479-01 says Low, and "names, domains and state". The process holds the `nava_app` password (`cmd/nava-onboard/main.go:192`), so a takeover reads and writes every tenant. It should be **High, needs a process takeover**, like AR-001. I own that entry and will correct it.
- **The RFC's fix is only half of it.** The same process holds the `nava-onboarding` Keycloak secret. AR-030 records that this secret can add a signing key, and so make valid tokens for any tenant. A narrower database role alone doesn't close that. The story must cover both.
- **§6 misses two uses of `nava_app`:** publishing the default access rules (`onboard.ACLStore`) and registering the first field indexes (`onboard.IndexStore`).
- **For the CTO:** the owner accepted AR-001, but has only seen this one rated Low. Please tell them about the new rating. RFC-053 doesn't need to wait for that.

## Blocking

**B1 · D10 doesn't say which grant columns can change after filing. Medium, design only.**
- **Attack:** a customer approves `config:read` for operator 1. A bug in `nava-onboard` then changes the approved row to `records:read` for operator 2. Consent now covers something nobody approved.
- **Shown:** I built D10 as written, with a table-wide update right because the RFC names none. That change succeeded (P2). `nava_app` could also move an approved grant 30 days ahead, and the `expires_at` CHECK still passed (P3).
- **Fix, tested (F1–F9 in the attachment):**
  - `nava_onboard` gets `UPDATE (state)` only, with a policy that allows only `pending` or `approved` → `withdrawn` or `ended`.
  - The trigger allows only D1's transitions, requires `decided_at = now()`, and freezes the request and decision columns.
- **Test:** add P2 and P3 to CI-S1.

**B2 · D3 lets another company's web page approve. Medium, design only.**
- **Attack:** an administrator uses our widget inside a host application. Any script on that page can read their token (AR-TICK-792-01) and call `POST /support-grants/{id}:approve`. The token is `kind = 'user'`, so D3's checks pass, and the client gate lets an enabled host client through on every route (`clientgate.go:178`). The customer's log then shows an approval the administrator never gave.
- **Fix:** approve only from a first-party client. Refuse when the client gate has set an embedding client.
- **Test:** add an administrator's token from an enabled host client to CI-S8: 403, and nothing written.
- **Already on `main`, from reading the code, not run:** the approver check for access changes (`checkApprover`, `internal/authz/twoperson.go`) doesn't look at the client either. It needs the same fix in its own task.

## Rulings

| Item | Ruling |
|---|---|
| **D3, one approver** | **Enough, once B2 is fixed.** Support never sees more than the approver can already open, so a second approver protects no extra data. This also holds with the two-person rule on |
| **D4, approver's view** | **Confirmed.** Unknown kinds are refused in `mayPlan` and `externalGate`. Many other checks only ask "is this an outside user?", so `support` is treated as staff there. That is safe only because the approver is staff, so keep `kind = 'user'` as a check on every request |
| **D10, consent in the database** | **Right approach, incomplete:** B1 |
| **R4, removed operator** | **Accepted, Low:** at most 60 minutes, read-only, approved types only, every read logged. **Condition:** the runbook disables the operator's Keycloak account, restarts `nava-onboard` (it reads `NAVA_OPERATORS` only at start), finds their sessions in the platform log and ends those grants |

## Non-blocking, to record in the ADR

1. **Our server logs would name the approver as the reader.** `logging.go:64` writes `principal_id` on every line, and under D4 that is the approver. For support requests, log the session id and operator instead.
2. **R2 is too narrow.** The `nava-platform` and `nava-onboarding` service accounts can also manage users in the customers' realm, not only people with admin rights there.
3. **An operator may still have an administrator account at the customer,** for example from setup work. They could approve a colleague's request, or their own. Refuse an approver whose email matches the operator's, and treat a missing email as a match, as `sharedEmail` does.
4. **Option A depends on the "restore an administrator" story.** Two dishonest operators could restore an administrator they control, who then approves. That story needs my review, a notice to the customer, and a waiting period before a restored administrator can approve support access.
5. **Add a CHECK for the 60-minute session limit.** D10 only stops a session outliving its grant.

**Not checked:** §9 items 2 and 3, and the lock in D7. Those are with the other two reviewers.

VERDICT: CHANGES (B1, B2)
RESULT: DONE
