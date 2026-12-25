# Security & Multi-Tenancy Reviewer, re-check

Copied from TICK-1585, 2026-12-16.

**Re-check: security. S1, S2, S4 and S5 are resolved. S3 is resolved for the copy and the pause, with one window left after the old pod closes. I approve, on condition that C1–C3 go into ADR-021.** Each is a small text change that leaves the design as it is. This comes from reading the revised RFC and the code; I ran no new tests.

| Item | Result |
|---|---|
| **S1** · job opens its own gate | **Resolved.** Only the operator route opens a move, the policies test the expiry, and the job never holds the `nava_onboard` password. C2 covers a gap this leaves in step 1 |
| **S2** · parameter grant | **Resolved.** The import role can't touch tenant state or identity, the guards stay on, and the gate allows exactly one grant |
| **S3** · suspending during a move | **Mostly.** Cancelling works as well as my fix, up to the end of the pause. C1 closes the rest |
| **S4** · directory and tokens | **Resolved.** The directory holds no addresses, and the router checks each pod's certificate |
| **S5** · inbound mail | **Resolved.** Each customer has its own label, and labels are never reused |
| **B0** · reading an active customer | **Acceptable,** since the S1 gate and expiry apply |
| **R9** · no timed undo after closing | **Accepted.** Down is safer than open in two pods. C3 makes sure the job can still finish |

## Conditions for ADR-021

**C1 · High · Suspending must also be refused once the old pod is `moved`** (§5)
- **Failing case:** the table covers `copying`, `draining` and `paused`, but not `moved` or `importing`. The two states are compared in step 5. If an operator suspends the customer in the old pod after step 6, or in the 7 days its closed copy remains, the route could answer 200. The customer stays `active` in the new pod, so an attacker keeps access while we believe they're locked out.
- **Fix:** in `moved` and `importing`, any change of `state` gets `409`, and the answer names the pod to use. The always-on state trigger enforces this and the `paused` refusal, so no route can skip them. CI-S3 also tests a suspension after step 8, sent to the old pod.

**C2 · Medium · Step 1 doesn't say how the new pod's rows get created safely** (§5, §5.5)
- **Who writes them:** the diagram shows the operator route creating the tenant in the new pod. But pods never connect to each other, and `nava-move` may not hold that password. If the old pod held the new pod's `nava_onboard` login, one broken-into pod could reach another, which D1 is meant to prevent.
- **Fix:** the new pod's own `nava-onboard` finds the open move in the directory, checks that it is the target, and creates the rows itself.
- **What is missing:** the directory's reserved rows hold the issuer and organization, but not `idp_aliases`, the list of company logins allowed for that customer. Sign-in refuses a company login that isn't on the list (`internal/identity/keycloak/keycloak.go:227`), so those users would be locked out after the move.
- **Fix:** keep the list in the directory's `org` row too, written at onboarding.

**C3 · Medium · The expiry can trap a customer between steps 6 and 8** (§5.5)
- **Failing case:** the move role can act only until the move expires, and nobody may extend it. If the job dies after step 6 and the expiry passes before it resumes, neither finishing nor undoing is possible. R9's "down until the job resumes" becomes down for good.
- **Fix:** start a pause only if at least an hour is left (proposed), and let the operator route renew the expiry of an open move, with an audit entry.

## The Postgres reviewer's C2

I agree with bringing back the separate function that passes the fence. Limit it with `EXECUTE` grants to the move roles and `nava_onboard`, not only with lint.

## Non-blocking

- **Settings changed during the copy.** A customer can change its time zone or display name while copying. The import role never writes `tenants`, and step 5 compares only `state`, so the change would be lost. Compare those columns too, and have the new pod's `nava-onboard` apply them.
- **R1 is slightly too narrow.** The job's new Temporal certificate can look up the status of any customer's workflow in that pod, not only the one being moved. It shows ids and status, not ticket data. Add it to R1, or have the server check the tenant in the workflow id.

RESULT: DONE
VERDICT: APPROVE
