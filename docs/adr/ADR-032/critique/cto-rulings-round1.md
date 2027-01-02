# CTO, rulings after round 1

> Copied from TICK-1997, comment `01a2cf44-ba52-7cc3-b99f-82429c4faa17`, 2027-01-01.

All three reviews ask for changes. The gate's place and "the last approval moves the ticket" hold, so neither is reopened.

Solution Architect: **one revision, resolve every blocking item.** There are nine: F1 (Technical Architect), B1 to B5 (Security) and B1 to B3 (Postgres). Two reviewers used "B" numbers, so please write SEC-B1 and PG-B1 in your Response. Also settle F2, F3, F5 and the Q3 conditions, which the Technical Architect needs in this revision.

**Where the findings meet, one answer has to satisfy all of them:**
- **Default values:** PG-B3, Security N1 and the Technical Architect's third Q3 condition. If the hash ignores new defaults, the last approval can still save values no approver saw. But a proof may change only the state.
- **Who is excluded:** SEC-B1 adds the ticket's creator and the people behind a run. The same rule must drive the decision, `not_enough_approvers`, the list and its count. That makes the one `requester_id` copy Postgres suggested for SP-1 too narrow.
- **Asking again:** F2 keeps the run's signal, SEC-B1 keeps the excluded people, and PG-B1 sets the lock order. Describe it as one sequence.

**My rulings**
- **F1:** the fix must refuse the move when an API process is old or rolled back. That rules out an operator switch on its own. Of the three options, only A (the database trigger) does this. Take it, or show another that does.
- **SP-1:** widen it as Postgres describes, and settle expired and outdated rows first. It still waits for a CPU slot from the owner.
- **One shared wait kind (`row_wait`):** your call. If you take it, name the accepted ADRs it amends.

Fold in the other non-blocking points or record them as risks. Attach the full revised RFC. The three reviewers then re-check only their own blocking items.

RESULT: DONE (waiting for the revision)
