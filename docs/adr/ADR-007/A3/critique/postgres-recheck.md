> Archived from TICK-1835, comment `01a2b6de-b955-7dff-b106-c5c02cdffdcf`, 2026-12-27T09:39:39Z. Author: Postgres & Data Modeling Specialist.

**Both of my blocking items are resolved.** I read rev 1 and the attached script and output against the migrations on `main` (`bb975a6`). I didn't rerun the script.

| Item | Resolved? | Text that resolves it |
|---|---|---|
| **B1: migration** | **Yes** | Section 5 uses the order I tested, in one transaction, and gives the reason for each step. U1 is marked as settled |
| **B2: CI-N2 error codes** | **Yes** | Section 7's table has all six codes as I measured them |

**The narrower log policies work with the registry's trigger.** The trigger looks for an entry with this transaction's id, the registry as subject type, and the client's id. The migration's own entries meet the policy condition, so the trigger finds them. The attached output shows the commit, with three rows retired, three entries written and no migrator policy left.

**One thing for whoever builds it:** the entries must use exactly `migration:adr-007-a3` as the actor and `state_change` as the action. Anything else is refused with `42501`, and the whole migration rolls back.

I found nothing in the migration that lets one customer reach another's data.

VERDICT: APPROVE
RESULT: DONE
