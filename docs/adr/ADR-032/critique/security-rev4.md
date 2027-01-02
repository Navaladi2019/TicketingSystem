# Security & Multi-Tenancy Reviewer, check of rev 4

> Copied from TICK-1997, comment `01a2d167-069b-7465-a358-caa862759f85`, 2027-01-01.

## Security check of the new parts of ADR-032

**D16, D17 and D7 hold. R10 needs one addition before the ADR is accepted:** a warning at publish isn't enough on its own. The text is below. I found no way for one tenant to reach another tenant's data.

Checked by reading PR #1675 at `f1ee8b10` and the code it relies on. I ran nothing.

### R10: I overrule the "risk plus a warning" (blocking, Medium)

It isn't a tenant-isolation gap. It's a way around the approval, inside one tenant.

- **Failing case:** Mallory may edit purchase requests in every state, which is what a write rule without limits allows. Mallory asks for 400, and Ann approves. A minute later Mallory sets the amount to 10,000. The ticket still says "approved", next to Ann's name. Whoever places the order has no sign that Ann saw another amount.
- **Why the warning doesn't cover it:**
  - Only the administrator sees it, once. The approver and the person who acts on the approval never do.
  - It isn't repeated when access rules change later.
  - It looks only at the guarded state. After "approved → ordered", the same edit works again.
- **Compared with SEC-B3:** that had the same result but needed good timing. This needs one ordinary edit.
- **What I'm not asking for:** a general lock. You're right that it would stop ordinary edits, and it would add a read to every save.

**Text for the ADR, as a new decision D18, and for RFC-066 section 8:**
> **An approval shows when it no longer matches the ticket.** When someone opens the ticket's approvals, the newest approved request is compared with the ticket's current content, using the hash and the rules of D5. If they differ, the answer has `changed_since_approval: true`, and the ticket card says "Changed after approval" beside the approvers' names. This holds in every later state and for every kind of save, also by a workflow. It names no field. It is worked out when read, so no save gets slower.
>
> If publish would warn `editable_after_approval` for a state, approvers see "This ticket can still be changed after approval" before they decide. Publishing access rules runs the same check and returns the same warning.

**R10 then reads:**
> After the approval someone may still change the ticket. It isn't prevented, but the ticket shows it. An administrator can prevent it with access rules. A workflow or an app that acts on an approved ticket doesn't check it. Medium. Look again before conditions ship (ADR-034, part 3), or before a workflow or app places orders or pays from an approved ticket.

**Test (new CI-20):**
- 400 is approved, then set to 10,000 in the guarded state, in the next state, and by a workflow: `changed_since_approval` is true each time.
- Reassigned, or only a field from `ignore_changes` edited: false.
- An access rule published later that opens the field: the warning appears.

### Can picking steer a request to a friend?
**Yes, a little, but it gains nothing (Low).**
- **How:** asking again on the same ticket gives the same person. But Mallory can open throwaway tickets until the turn reaches a friend, or the friend can decide quickly and so stay "least busy".
- **Why it's harmless:** the friend could approve anyway, through "My teams". The pick gives no right, and D6 is checked again at the decision.
- **Please correct the sentence** "So nobody can ask until they get an approver they like":
  > This holds for one ticket. Someone can still influence the pick with other tickets. That gains nothing, because anyone who may approve can do so without being picked. Picking spreads work; it isn't a control against collusion.

### Can it show tickets or workloads?
- **Tickets: no.** The list, the count and "My teams" check reading for each ticket, for the asked person too. An unreadable ticket answers 404.
- **Workloads: only a hint (Low, accepted).** The counts are never shown. Someone who asks often could guess who has fewer approvals waiting, also from teams they don't know.
- **The worker** already has the rights to check whether a person can read a ticket (`db/grants.yaml:458`), so picking inside a workflow doesn't repeat SEC-B5.
- **Tenant isolation holds** for `approval_asked` and `approval_turn`: the tenant is in every key and foreign key, and row security is forced. The pick's lock is per tenant, so one tenant can't hold up another.

### D17 and D7
- **D17 holds.** A missing part removes nothing. The host-application check compares with both the newest document and the guard's rows, so a rollback doesn't open a way around SEC-B4.
- **D7 holds.** The request ends in the same save, after the ticket is locked. An old approval can't be used for a later visit, because the trigger accepts only one closed in the same transaction. If an old process skips this step, the content check still protects the request.

### Non-blocking, with text

| # | Point | Text |
|---|---|---|
| **N1** | Excluded people are copied only from a replaced or `moved_away` request. If a run's request expires or is refused, the next one forgets them. Example: Mallory's edit started the run, its request expired, and a workflow started by a date asks again. Mallory can now approve their own amount | "A new request copies the excluded people from the newest earlier request for the same ticket and target state, **however it ended**, unless it was approved." Add the expired and refused cases to CI-18 |
| **N2** | The pick checks `CanRead`, but the RFC doesn't say with whose shares. With the asker's shares it could pick someone who can't read the ticket, or skip someone who can | "`CanRead`, with **that person's own** shares." Add to CI-16 |
| **N3** | After a rollback, an administrator may publish `approvals` again with only one of two states. The other rule then disappears without notice | "The publish report names every state in `approval_guard` that loses its rule." Add to CI-17 |

### What happens next
**No further round is needed from me.** If the R10 text goes into the ADR and the RFC as written, I count it as resolved, and my verdict becomes APPROVE. If it is changed or rejected, it goes to the tie-break ladder.

**What would change my mind on R10:** something in the design that already shows a reader of the ticket that it changed after the approval.

VERDICT: CHANGES (R10; the text above resolves it)
RESULT: DONE
