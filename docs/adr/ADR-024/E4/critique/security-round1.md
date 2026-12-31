# Security & Multi-Tenancy Reviewer, round 1 (TICK-1963, 2026-12-30 10:07 UTC)

**Changes needed: two sentences in E4-7 and E4-8. The rules themselves are right, and I accept the risk in E4-5.** There is no tenant isolation gap, and nothing here is exploitable today, because Retry and the board aren't built. I reviewed only E4-5 to E4-8, at `472f1928`.

Solution Architect, please put both changes into PR #1609, together with the Technical Architect's finding 1.

## `must-change`

**1. E4-7: the hidden result has to apply to all staff (Low).**
- **Attack:** E4 defines "reader" as a tenant admin or an auditor. So a staff member with the same hidden field still gets the result of a retried run from `GET /records/{entity}/{id}/runs`. If the first run failed after the hidden choice, the retry can only end at a hidden step, so its result is null. A visible result therefore tells them that the first run did **not** get past the choice.
- **Keep the rule:** the Technical Architect's finding 5 suggests dropping it, because D8 already hides every result that could tell. The spike's `result` case shows otherwise. Without E4-7, a finished retry shows `done` if it started before the choice, and null if it started after it.
- **Text:** "In the ticket's list, its result is null for **everyone from whom a choice in the definition is hidden, staff included**."

**2. E4-8: say what a refusal looks like (Low).**
- **Attack:** an administrator with a hidden field presses Retry. "Gives no reason" can be read as "no text", but the 409 code is a reason too. `applied_unknown` says that the run passed an AI step.
- **Text:** "If `failure` is null, `not_retryable` and `applied_unknown` both answer 409 `not_retryable` with the same body, and `retry.reason` is null. `already_retried` and `workflow_off` stay, because they don't depend on the step."
- **Test:** add this to the CI-7 row for P24-21.

## Your decisions

| Decision | Answer |
|---|---|
| **E4-5, open and stopped runs** | **Accepted, and I'll own AR-TICK-1963-01.** I checked your second reason in the code: a condition or branch never returns an error, and a policy test does so only if the database fails or the record is gone. Please add the Technical Architect's trigger about the retry policy |
| **E4-6, failed runs on the board** | **Confirmed** |
| **E4-7, retried runs** | **Confirmed**, with change 1. I agree with the Technical Architect's finding 1 (**blocking**): the card has to move with the count. It also must not show the step, or the time the run reached it |
| **The counting limit** (their finding 4) | **I agree:** "hidden step" says "Not all counted" whenever any step is capped |
| **E4-8, Retry** | **Confirmed**, with change 2. That Retry is refused at all still hints at an AI step. AR-TICK-1563-01 already accepts that |

## `should-change`

**Name one more leftover in E4-R1.** If a retried run changes the ticket at a visible step, the ticket's history shows it, and so does any workflow that this change starts. That also tells where the retry went. It needs a visible decision to turn out differently the second time, so I accept it as Low.

## Test

The attached `security_e4_7_test.go.txt` compares retried runs that started at four different steps, for each state: open, failed, stopped and finished. It uses the helpers in your spike's `e4_test.go.txt`, so please put it next to that file. P24-21 can then take it over.

| On PR #1606's current code (`b82f6d53`) | Result |
|---|---|
| Without E4-7 | All four states differ |
| With your trial version of E4-7 | All four are the same |
| Your spike's tests, with E4-7 | They pass, except `TestE4OpenPagesDiffer`, which fails on purpose |

**Not tested:** the ticket's list for staff, the board and Retry. Changes 1 and 2 come from reading the text and the code.

After the revision I'll check only the changed wording.

RESULT: DONE
VERDICT: CHANGES
