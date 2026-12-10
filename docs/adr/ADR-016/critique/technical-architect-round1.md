<!-- TICK-1479 comment 01a260ae-facb-7ca5-afe8-a741e8c8daf6, 2026-12-10T16:00:09Z -->

## Critique: round 1

**The main design holds, but two decisions need changes: operator sign-in (D12) and holding workflows (D6).** Both have small fixes that I tested.

### Blocking

**B1 · D12: a customer's company login gets around the one-time code (V1).**
- Keycloak 26.8.1 accepts the per-client flow, and it works for password sign-in. But the operator's sign-in page also offers every customer's company login (its identity provider, or IdP). Keycloak then skips the rest of the flow.
- **Measured:** `carol@tenant-a.test` signed in through Tenant A's IdP and got a token for `nava-operator-api`, with no one-time code and no role check. Hiding the button doesn't help: a hand-built URL still worked.
- **Impact:** CI-12 fails. Our API would still refuse Carol, who has no operator role. But if an operator's account is linked to a customer IdP, that IdP can sign in as the operator. I measured that too: the token carried `nava-operator`. Nothing we ship creates such a link.
- **Fix:** use the RFC's fallback, a separate operator realm with no IdPs. Tested: no IdP links, customer sessions are unaffected, and a non-operator is refused.
- **Section 10 understates the cost.** "Changes `NAVA_OPERATORS` only" is wrong. It also needs:
  - the new issuer in `nava-onboard`'s trusted list (`keycloak.New` refuses an operator from any other); `nava-core` should not trust it
  - a second realm file for development and production, with `nava-operator-cli` moved into it
  - stuck onboardings finished first: operators get new Keycloak ids, and `onboard.TenantID` derives the tenant id from the operator's id, so a retry after the move would start a second tenant

**B2 · D6: as written, suspending fails the workflows it should hold.**
- The worker guard rewrites any error type not on its list to `nava.Opaque` (`internal/workerguard/results.go`, `failureTypeAllowed`). The interpreter never sees `tenant_suspended`, so the run fails for good.
- **Measured** with the real guard: the workflow failed at its first step after suspension, with 0 polls and 0 writes.
- **Fix:** D6 must add the type to the guard's list, as a constant with fixed text. `await_tenant_active` must return it too, as retryable. Otherwise each held workflow raises a guard alert at every poll: 284 in a 24-hour hold.
- **With the fix:** held for 24 hours, then completed, 1 write, 0 alerts.

### Your three questions

| # | Verdict | Result |
|---|---|---|
| V1 | **blocking** | Accepted by Keycloak, but can be bypassed (B1) |
| V2 | **confirmed sound** | All 8 recorded histories replay with the D6 change, once B2 is fixed |
| V3 | **non-blocking** | Widget and SDK are fine: they show the server's 403. **The console is misleading:** it says "This account has no access here" and offers only another account. No decision assigns that change; add it to S63 |

### Non-blocking

| # | Finding | Proposed change |
|---|---|---|
| N1 | The realm has no brute-force lock: 30 wrong codes, then the right one worked | Turn it on in the operator realm. Tested: it locks |
| N2 | `nava-operator-cli` still gets a token with the password alone (R5) | Require the code there too. Tested in the new realm: password alone is refused. This could close R5; Security decides |
| N3 | An operator with no authenticator sets one up at first sign-in, so a stolen password is enough | Set it up when the account is created. Security decides |
| N4 | Keycloak won't accept the same code twice, so a page reload can mean waiting up to 30 s | Add to D12's stated cost |
| N5 | An older worker doesn't hold, and can't replay a workflow that was held (inferred) | Deploy all workers before enabling the suspend route; add a held run to the recorded histories |
| N6 | The middleware turns an unknown resolver error into a 500 | D5 must name the new error in `auth.go` and in the identity contract test |
| N7 | `nava_onboard` can't read `tenant_email_domain.domain`, which D8 checks | Say which role does the check; same for reading `state_version` (D9) |
| N8 | PgBouncer rejects startup settings it doesn't know (inferred) | Set D1's read-only default with `ALTER ROLE` |

**Confirmed sound (code read):** D5's check runs on every request with no cache. `ApplyStep` is safe to repeat. D10's commit check already refuses a state change with no audit entry.

**Not checked:** polling load with many held workflows. At one poll per 5 minutes, 10,000 of them is about 33 a second (calculated).

<details><summary>Spike report: setup, results, how to rerun</summary>

**Setup:** main @ `9c73b72a0`; Keycloak 26.8.1 (`start-dev`, H2); the repo's `realm-nava.json` plus the D12 client and flow, Organizations on; Temporal SDK 1.49.0 test environment; Go 1.27.4; Windows 11 laptop.

**V1 hypothesis:** no `nava-operator-web` token is issued without a one-time code, without PKCE, to a non-operator, or silently from a customer session. **Pass:** all four hold. **Result: fails** on the first and third.

| Case | Result |
|---|---|
| Password + code | token, correct audience and role |
| No PKCE / wrong code / `prompt=none` | refused (each) |
| Non-operator by password | refused |
| Live customer session, then operator page | sign-in form shown, never silent |
| Same, then operator completes sign-in | HTTP 400 "already authenticated as different user"; gone in a separate realm |
| **Customer IdP, not an operator** | **token**: `aud=nava-operator-api`, no role |
| **Customer IdP linked to an operator** (link added through the admin API) | **token**: `roles=[nava-operator]` |

**V2 hypothesis:** D6 holds a suspended run, completes it once, and recorded histories replay. **Pass:** completes after reactivation, 1 write, replay green.

| Variant | Outcome | Polls | Writes | Alerts |
|---|---|---|---|---|
| D6 as written | **run failed** | 0 | 0 | 1 |
| Type on guard list | completed at 24h03m | 285 | 1 | 0 |
| Same, but poll returns a plain error | completed at 24h03m | 285 | 1 | 284 |

The test environment stops at 10 attempts if none is set, so CI-6 must set a number.

**Rerun:** scripts and tests are in the attached `rfc-038-spike-code.txt`. Core of the D6 prototype, replacing both `ExecuteActivity` calls:

```go
func holdable(ctx workflow.Context, name string, ref StepRef, out any) error {
	for {
		err := workflow.ExecuteActivity(ctx, name, ref).Get(ctx, out)
		var app *temporal.ApplicationError
		if !errors.As(err, &app) || app.Type() != "tenant_suspended" {
			return err
		}
		w := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
			StartToCloseTimeout: activityStartToClose,
			RetryPolicy: &temporal.RetryPolicy{InitialInterval: time.Second, BackoffCoefficient: 2,
				MaximumInterval: 5 * time.Minute, MaximumAttempts: 1 << 30}})
		if err := workflow.ExecuteActivity(w, "await_tenant_active").Get(ctx, nil); err != nil {
			return err
		}
	}
}
```

Core of the V1 bypass, from a fresh browser on the operator sign-in page:

```text
GET /realms/nava/broker/idp-tenant-a/login?client_id=nava-operator-web&tab_id=…&client_data=…&session_code=…
(values copied from the page's form) → sign in at the customer IdP → callback with a code → token
```
</details>

RESULT: DONE
VERDICT: CHANGES
