# Critique of RFC-061, round 1: Security & Multi-Tenancy Reviewer

Posted on TICK-1892, 2026-12-28. Copied unchanged.

**No: the first look lets nothing through that a tenant, access or suspension check refuses today.** One outcome does change, when the ticket is gone, but it exposes no data. I found no path to another tenant's data.

| What changes after the first save | Today | With RFC-061 |
|---|---|---|
| **Tenant suspended** | The repeat is held | Still held: `NextStep` checks the suspension before the first look. After reactivation it returns the saved step. |
| **App loses its scope, access rule or mask, or is switched off** | A repeat that reaches the same step uses the stored call and doesn't redo the A1-10b check | The same. The app's side does its own checks: it reads the ticket as the app's account when it starts, checks access again before a retry, and checks "enabled" and scope on every request (RFC-052 D7, D14, D15). |
| **App was refused at booking** (`choice_hidden_from_app`) | The closed call stays closed | The same, even if the app has access again |
| **Run can't read the ticket** (case 10) | The run fails, which also closes a call that hasn't been sent yet (A1-8) | **The run goes on and the call stays open.** The app's start is refused if it can't read the ticket, and `ApplyStep` refuses a missing ticket. |
| **Run stopped** | Refused, `run_closed` | The same: D2 requires an open run |

**Case 10** is the outcome that changes. Today's stop depends only on whether an answer got lost; it isn't an access check. The workflow reads tickets by tenant, not through access rules, so "can't read" means that the ticket is gone. An app attempt that has already started could still send, just as it could if the answer had arrived. Severity: Low.

**Tested:** only the hold. With the prototype on TICK-1589's branch (`9357b9a9193`), a suspended tenant's repeat is refused without a look, and an active tenant's repeat gets the saved step without reading the ticket. With the suspension check moved behind the look, the test fails. The app rows are from reading the designs, because none of that is built.

**Non-blocking: please write these into the ADR text, with tests in TICK-1843**
1. **Order in D3:** suspension check, then the workflow version for the verified tenant, then the first look. D3 only says "before the ticket is read". The attached test covers the suspension part.
2. **Same tenant check in both looks.** The prototype's `Saved` skips the comparison with the verified tenant that `save` makes. Row-level security still applies, so this is a missing second safeguard, not a leak.
3. **Purged call:** if the saved step is `run_app` and its execution is gone, the look must fail the run with `app_result_expired` and never book. The RFC leaves this to `AppWaitState`, but `app_wait` needs the signal id and `due_at` from that missing row.
4. **Retry (D4):** a new booking at the saved step runs the full A1-10b check again, over every path from the workflow's start.
5. **CI-W10:** after the lost answer, remove the app's access rule before its call starts. Nothing is sent, also when the template uses only inputs and no ticket field.

**Existing gap, not caused or widened by this RFC (Low, `will bite us at scale`):** A1-10b is checked at booking only. If a field that a branch looks at is hidden from the app after booking but before its call starts, the chosen input is still sent. The fix would be to repeat the check when the call starts. That belongs to the task that builds the app's start, not to this correction.

VERDICT: APPROVE
RESULT: DONE
