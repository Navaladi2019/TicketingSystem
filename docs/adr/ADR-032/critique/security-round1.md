# Security & Multi-Tenancy Reviewer, round 1

> Copied from TICK-1997, comment `01a2cf42-a222-7061-bfcc-1efc336f6d85`, 2027-01-01.

## Critique, round 1: security

**The design needs one revision.** I found no way for one tenant to reach another tenant's approvals or tickets. Inside a tenant, though, one person can get a ticket approved alone, and there are four other gaps. All five are `blocking`, and each fix is small. The gate's place (D1) is right.

Checked by reading RFC-066 and the code at `fe750b63`; nothing was run. Approvals aren't built, so nothing is exploitable today and there is no code to write a failing test against. The tests below belong in section 10.

### Your two questions
- **R3 is self-approval, not an acceptable risk.** See B1.
- **D3: check the opener again at the last approval.** See B2.

### Blocking

**B1 · One person can ask and approve (D6, R3). High.**
- **Attack 1:** Mallory is in Finance, and Finance needs one approval. Mallory creates a purchase request with `requester` set to Bob. A workflow asks for approval. Mallory isn't the requester, and a workflow's request has no opener, so Mallory approves.
- **Attack 2:** Bob raised the ticket. Mallory changes the amount, which starts the workflow, and then approves.
- **Attack 3:** Mallory asks through an integration account (a program's login), then approves as themselves. ADR-012-E1 closed this same gap for access changes.
- **Why it works:** `requester` is an ordinary field that a writer can set or change (`internal/records/pipeline/acl_under_integration_test.go:572`, `internal/server/externalaccess_integration_test.go:1204`).
- **Fix:** the approver may not be any of these people, or share an email or login with them:
  - the requester or the opener;
  - `records.created_by`, which is stored and never changes;
  - for a workflow's request, the person whose change started the run, and the person behind its latest wake-up.
- **Also:** a human opener must be `kind = 'user'`. A retry keeps the original run's people and adds whoever retried. Asking again after an edit keeps them too.
- **What is missing:** a run stores the origin of its cause, but not the person (`internal/outbox/outbox.go:227`). Store the person with it. If a person caused the run but isn't known, leave by `on_error`. A run started by a date has no such person.
- **Test:** the three attacks, a retry by someone else, and asking again after an edit.

**B2 · The ticket moves on a right the opener no longer has (D3). Medium.**
- **Attack:** Alice asks on Monday. On Tuesday Alice is disabled, or loses the right to make the move. On Friday the last approval moves the ticket. Nobody who may make the move today asked for it.
- **Fix:** at the last approval, under the ticket's lock, check that the opener is enabled and run `DecideTransition` for them. If either fails: 409 `opener_cannot_move`, nothing is written, and the request counts as dead (D7), so someone else can ask.
- **Watch out:** `authz.PrincipalOf` leaves out deleted users but not disabled ones (`internal/authz/explain.go:117`), so `enabled` needs its own check.
- **Cost:** reassigning the ticket can take the opener's right away, and then someone must ask again. A workflow's request has no opener to check.
- **Test:** the opener disabled, removed from the team, and deleted, each before the last approval.

**B3 · An approver can approve content they didn't see (D5). Medium.**
- **Attack:** a request is opened at 10,000. The opener changes the amount to 100, and the approver's page loads the ticket then. The opener changes it back to 10,000. The approver clicks, the hash matches, and 10,000 is approved.
- **Why it works:** section 4 says approvers "judged exactly that content", but the approve call doesn't say which version they saw.
- **Fix:** `:approve` requires `If-Match` with the ticket's version: 428 if missing, 412 if old. Keep the hash, because it covers the time between asking and deciding.
- **Test:** the sequence above answers 412 and writes no decision.

**B4 · A stolen host-page token can remove the rule (D2, D6). Medium.**
- **Attack:** a script on a host application's page copies an administrator's token. D6 stops it from approving. It can still publish the actions document without `approvals`, and then move the ticket.
- **Why it works:** that route checks only that the caller is an administrator (`internal/server/entityactions.go:174`). Approving access changes does refuse host applications (`internal/authz/twoperson.go:156`).
- **Fix:** refuse a publish that changes `approvals` in any way when it comes through a host application: 403, nothing written.
- **Test:** the same administrator through a host application (403) and through our own application (200).

**B5 · Reusing the existing "same person" check would block every customer ticket (D6). Medium, availability.**
- **Failure:** a customer raises a ticket. Customers are stored without login links (`internal/portal/store.go:203`), and the existing check treats missing links as shared (`internal/authz/twoperson.go:211`). Nobody could ever approve that ticket.
- **Fix:** say what is compared for each kind of account. For a customer, compare email only, and refuse if it is missing or equal. That still stops an employee who raises a ticket as a customer with the same address. Between staff, keep the existing strict check. An integration account has no login links to compare.
- **Also:** `not_enough_approvers` must count with these same rules, or requests will open that nobody can finish.
- **Test:** a customer's ticket is approved by staff, and refused for staff with the customer's address.

### Section 15

| # | Answer |
|---|---|
| **Q1** | **Yes, with the notice.** Also store on the decision that fields were hidden from the approver, so an audit can tell. Publish should warn when a stage's team can't see a field of that type |
| **Q2** | **No second administrator in this version**, once B4 is fixed. The handbook must say that approvals don't protect against the tenant's own administrators. R1 stays with me |
| **Q3** | **Yes, with conditions.** The gate must read the proof from the row and not trust its caller, as `approval.verify` does (`internal/authz/twoperson.go:65`): same ticket, from-state, to-state and next version, closed in this transaction by this approver. Only the approver's own right-to-write checks are skipped. The data is the state and nothing else |

### Non-blocking, for the ADR

| # | Point |
|---|---|
| N1 | The pipeline also fills in new default values during a save, so the approved move can change more than the state. Refuse the move, or show those values to the approver |
| N2 | `move_refused` must not name fields hidden from the approver. Today's errors name the field (`internal/server/records.go:534`) |
| N3 | The count in the menu must use the same access rules as the list, or it reveals tickets the person can't read |
| N4 | On approve, refuse and withdraw, answer 404 for an unreadable ticket before any answer about the request's state |
| N5 | Put the limits in the row-security policies too: both roles insert only `pending`, and `nava_worker` can't write `approved` or `refused` |
| N6 | Someone added to the team after the request was opened can approve it. Acceptable, because it is also how an absent approver is replaced. Show the joining date in the history |
| N7 | R6 (an approver learns that something hidden changed) is Low. Accepted |

### Confirmed
- **D1:** ordinary edits, transitions and workflow writes all pass the edge check in `Pipeline.update`, so a gate there holds them.
- **D4:** one decision per person and request, enforced by the key.
- **Section 7:** the tenant is in every key and foreign key, and row security is forced. `workflow_ref_id` has no foreign key, which is safe as long as it is read under row security and a missing run counts as ended.
- **CI-9** covers the cross-tenant cases. Add the list, its count and `:withdraw`.

**What would change my mind:** for B1, a rule that already stops a ticket's creator or the run's starter from approving. For B3, a version in the approve call that I missed.

VERDICT: CHANGES (B1 to B5)
RESULT: DONE
