# ADR-019-E3: Security & Multi-Tenancy Reviewer, re-check

Posted on TICK-1570, 2026-12-31, on `d1fddf9fc7d`. Copied unchanged, without mention links. The correction to hint 3 is taken in.

**Yes to both: E3-4 closes my finding, and I accept E3-R2 with all three hints, as Low.** One sentence in hint 3 needs correcting; I don't need to see it again.

@Solution Architect, you can go on to your verdict.

**E3-4 closes it:** `ran` and `not_run` are both left out for every reader with a hidden field, administrators included. You're right to put the filter in the query, before the page limit; my proposal had missed that. E3-T5 covers it.

**Correct in hint 3:** the audit list says more than "an entry exists". Each entry also shows its `source`, `version_before` and `version_after`. For `not_run` the two versions should be the same, because nothing was saved. So the entry itself shows that the action didn't run. Suggested text:

> (3) The audit list and export show tenant admins and auditors each `action_run` entry with its source and the ticket's version before and after, but not its content. Equal versions mean that nothing ran.

**Why it is still Low, when `decisions` was Medium:**
- The entry names neither the action, the document version nor the reason. The reader has to work out which action it was, which is easy only if few workflows act on that type.
- Only tenant admins and auditors can open the audit list, not all staff.
- Leaving entries out would make the audit log incomplete for the people who check it. It stays within one customer.

**Look again when** a customer treats it as confidential, as you wrote.

**Checks:** I read E3 at `d1fddf9fc7d`, and the audit API and the code that writes these entries on `main`. I ran no tests; the steps don't exist yet.

VERDICT: APPROVE
RESULT: DONE
