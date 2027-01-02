# Security & Multi-Tenancy Reviewer, re-check

> Copied from TICK-1997, comment `01a2cf62-b825-714c-8371-cef427fc3d6c`, 2027-01-01.

## Re-check, round 2: security

**Two of my five items are resolved. Three have a fault in the fix itself.** Each needs a sentence or two, and the exact text is below. I found no way for one tenant to reach another tenant's data.

Checked by reading rev 1, its check script and the code at `fe750b63`. I ran nothing.

| Item | Result |
|---|---|
| **SEC-B1** one person asks and approves | **Not resolved:** an earlier wake-up is forgotten |
| **SEC-B2** the opener lost the right | **Not resolved:** the right to read isn't checked |
| **SEC-B3** approving unseen content | **Resolved** |
| **SEC-B4** host-page token removes the rule | **Resolved** |
| **SEC-B5** customer tickets blocked | **Not resolved for workflows:** the worker may not read the data the check needs |

### SEC-B1: only the latest wake-up counts
I asked for "the latest wake-up" in round 1. That was too narrow.

- **Failing case:** Bob's ticket starts a run that waits for a change. Mallory, in Finance, sets the amount to 10,000, which wakes the run. The run waits for a second change, and Carol corrects a typo. Then the run asks Finance for approval. The list holds Bob and Carol, so Mallory can approve their own amount.
- **Same fault, other direction:** a run that had an AI or app step just before `request_approval` always leaves by `on_error`. The result of an app step wakes the run with a signal (ADR-024-A1-5), every such signal writes a `workflow_cause` row (`internal/outbox/outbox.go:110`), and section 5 stores "anything else" as not known.

**Text for section 5:**
> For a workflow's request, the people in **every** `workflow_cause` row of the run are excluded, not only the first and the latest. Another run's change, and a retry, copy the people from all rows of that earlier run. If any row is NULL, or the run's start row is gone, the step leaves by `on_error`.
>
> A signal that only reports a result (an approval request that closed or was replaced, an app step, an AI step that no person decided) stores an empty list. If a person accepted or rejected an AI suggestion, that person is stored.

This also removes the side effect the RFC mentions, where the last approver of the first step can't decide in the second. The index for the lookup exists (`workflow_cause_ref_newest`).
**Test (CI-5):** the case above; an app step right before the approval; two approval steps in one run.

### SEC-B2: the opener may no longer see the ticket
- **Failing case:** a transition rule lets all staff submit tickets. Alice asks for approval. The ticket is then reassigned to a confidential team, which doesn't void the request (D5), and Alice can't read it any more. The last approval still moves it in Alice's name.
- **Why:** `DecideTransition` assumes its caller has already checked reading (`internal/records/pipeline/transition.go:22`). ADR-010-A6-5 requires both. My round 1 text left this out too.

**Text for D3:**
> … a person, enabled, not deleted, **`CanRead` and** `DecideTransition` both say yes, on the ticket's current row with the opener's own shares.

**Test (CI-11):** add "the opener can't read the ticket any more".

### SEC-B5: the worker can't run the shared condition
- **Failing case:** a workflow asks for approval. `NextStep` runs as `nava_worker` and must check `not_enough_approvers`. That needs `enabled`, `email` and `federated_links`, but the worker may read only `tenant_id`, `id`, `deleted_at` and `kind` of `principals` (`db/grants.yaml:494`). PostgreSQL refuses the query, so no workflow could ever open a request. Nothing leaks.
- **My ruling:** grant the three columns. Row security already limits the worker to one tenant.

**Text for sections 7 and 8:**
> `nava_worker` may also read `principals.enabled`, `email` and `federated_links`, for the "same person" condition only. Never `keycloak_user_id`. These values don't go into Temporal, logs or errors.

Also write in section 5 that emails are compared without case and surrounding spaces, for every kind of account, as today's check does.
**Test (CI-15):** run the condition as `nava_app` and as `nava_worker`.

### Q7: yes
An integration account without an email counts as "not the same person". The account itself stays excluded. R3 stays open as a **Medium** risk, and I own it. One condition: the request shows approvers when an integration account created the ticket or is behind the run.

### Tenant isolation of the new parts

| Part | Result |
|---|---|
| **The trigger's proof** | **Holds.** Both lookups name the tenant and run under row security. Only `nava_app` and `nava_worker` can change a ticket's state, and both can read the two tables. The row ties the approval to one ticket, move, version and transaction |
| **`approval_excluded`** | **Holds.** The tenant is in the key and in both foreign keys. Nobody can change or remove a row |
| **`approval_guard`** | **Holds.** The ADR must say that its foreign key includes `tenant_id` |
| **`workflow_cause.people`** | **Holds.** An array can't have a foreign key, but copying a foreign id into `approval_excluded` fails on that table's key. Read it only by tenant and run |

- The ADR's table should state forced row security for `approval_excluded` and `approval_guard` too. Today only section 9 says it.
- "The row can't be forged" is too strong: code running as `nava_app` could still write `approved`. The trigger protects against old code, not against wrong new code. CI-4 and the test on who may set the field cover the rest.

### The CTO's ruling on `on_error`
**No gap.** If a person's request is already open, the workflow's step stops and the ticket doesn't move. Someone who may make the move could use this to delay a workflow, but not to get an approval.

### What happens next
**No third round is needed for these.** If the Solution Architect puts the three texts into the ADR as written, I count SEC-B1, SEC-B2 and SEC-B5 as resolved. If one of them is changed or rejected, it goes to the tie-break ladder.

VERDICT: CHANGES (SEC-B1, SEC-B2, SEC-B5; the text above resolves them)
RESULT: DONE
