<!-- Archived from TICK-1738 comment 01a2b278-2cc7-79ec-98ba-c89cf32c705d, 2026-12-26T13:09:09Z. Mention links are shown as plain names. -->

**Security critique, round 1 of RFC-056: one blocking item.** I found no way for one customer to reach another customer's data. The blocking item lets one admin, acting alone, send ticket content that is hidden from them to an outside system. The fix is two checks. Nothing is built yet.

I reviewed the text against ADR-001, ADR-023, ADR-023-A1, ADR-024 with E1, ADR-025, ADR-026 and RFC-052, and read today's interpreter code. I ran no tests, because there is no app step to attack.

## Blocking

**SEC-B1 · The workflow's choices can carry hidden values out, past the app's own rights (S10, S4, R4). High, inside one customer.**

S10 says a field can go out only if the app has `records:read`, a rule names the app, and its mask shows the field. That holds for the template. It doesn't hold for the **path** the workflow took:
- The interpreter reads the record before field masks (`internal/workflow/recordports`, `Reader.Read`).
- The author can put a different input on each branch.

**Attack, no second admin at any point:**
1. An admin who can't see HR cases installs an app with **no `records:*` scope**. One admin may do that. Because the app has no such scope, D4 and A1-9 don't ask for a second admin for its version or its connection either.
2. Its `request` handler sends only `$input: code`, with `enum: ["a", "b", …]`, to the admin's own server. The RFC never says that a workflow handler needs `records:read`.
3. They publish a workflow on HR cases: a `branch` on `/diagnosis`, with a different `code` in each `run_app` step.
4. Each new HR case sends its diagnosis out as a letter. A branch may have 50 cases, and a workflow may have 10 app steps.

With an approved app, the same trick sends a field that is masked **for the app**. ADR-026 D7 already stops this for events: a handler doesn't start if its `when` names a field hidden from the app. The workflow step goes around that rule. R4 covers only whether the app runs, and I don't accept it as written.

**Fix:**
1. **`on.workflow` needs `records:read`**, as subscribing to events does (D6). The app then has `records_ever`, so its connections and later versions need the second admin.
2. **Treat the app as a reader under ADR-024 D8.** When booking, `NextStep` checks as the app's account that it can read the record, and that no choice on **any** path from the definition's start to this step is hidden from it. That includes the trigger and the chain of starters.
   - Use D8's existing function, so the answer depends on the definition and the mask, never on a value.
   - Ways out of **another** app's step count as hidden if any field of the type is hidden from this app. Earlier steps of the same installation don't count.
   - If the check fails: `on_failed`, with a fixed code such as `choice_hidden_from_app`, and nothing is sent. `draft:check` warns with the same function.

**Tests:** add both attacks to CI-W6. (a) An app without `records:read` can't offer a workflow handler. (b) Two records that differ only in a field hidden from the app: the outside system receives nothing for either, and the way out is the same.

**What remains, and I accept as owner:** a first workflow copies a hidden value into a field the app may see, and a second workflow sends it. It needs an app that a second admin approved for these records, and it leaves an audited change on the ticket. Please reword R4 to this and extend `AR-TICK-1563-02`. Medium.

## Your questions

| Question | Answer |
|---|---|
| **Q2 · no second admin to publish** | **Yes, once SEC-B1 is fixed.** What can go out is then set by the approved app. The approver must see every `enum` value, because each may name a destination |
| **Q2 · is S10a enough?** | **For the ticket, yes. For other records the app read, no,** but I accept that. A result can say something about an HR case to someone who sees only the incident. The app could write the same into the ticket, so this opens nothing new. Add it as a risk with me as owner, and tell the approver: "Results are shown to everyone who can read all fields of the ticket" |
| **Q3 · is a form tenant code?** | **No, it may run in `nava-worker`**, on the conditions below. It has no loops, conditions or expressions, so it isn't a general-purpose engine in the sense of D9 |

**Conditions for Q3, to write into S2:**
1. **One pass, on parsed JSON.** Values are placed in the parsed template and encoded once. The result is never read as a template again, so a ticket titled `{"$setting": "x"}` stays text. No `text/template` or similar library.
2. **Names are fixed.** Connection, operation, object keys and `save` paths are literals in the manifest, never filled from a field, setting or input.
3. **Limits** on template size, depth and number of parts, and on the finished body. Joining long fields can otherwise grow it.
4. **The answer:** the search for the key (A1-7) comes before parsing. `save` takes plain JSON pointers to single values, with a length limit, and the write pipeline validates them. A crash in the parser ends only that execution.
5. **Same door:** every read, call and write passes D14's checks, as requests from code do. It runs only in the app deployment (`nava-app-tq`).
6. **Replace what the slot did.** See SEC-N1.

## Non-blocking

| # | Point | Fix |
|---|---|---|
| **SEC-N1** · Medium | "No engine slot" also removes two protections. **Retry:** ADR-026 makes a retry wait while the earlier attempt's slot is live. Without a slot, a retry during a slow Jira answer sees `started` and takes `on_unknown`, although the answer is about to arrive. Nothing is sent twice. **Fairness:** D16's share per customer no longer applies, so one customer's import can fill the shared workers and delay others | Give these executions a lease of their own, and a limit per customer that is claimed in the database. Test both |
| **SEC-N2** · Medium | S10a hides "what follows" the step. The step's **own** way out, failure code and `may_have_sent` aren't named, though CI-W6 expects identical pages | Name all three in S10a. The 409 reason for Retry must be left out for the same readers |
| **SEC-N3** · Medium | PostgreSQL joins policies with OR. If the "standard tenant policy" on `app_execution` also covers UPDATE for `nava_app`, it cancels the limits of `app_execution_app_stop` | Say that this is the only UPDATE policy for `nava_app` on the table. CI-W9 already tests the effect |
| **SEC-N4** · Low | Nothing enforces that `acted` "never goes back" | A trigger, as for `records_ever` |
| **SEC-N5** · Low | S8 says "nothing more is sent" after a stop. A `keyed` or `repeatable` call that had already passed its check can still go out (ADR-026 R7) | Say so in S8 |
| **SEC-N6** · Low | For `app_off` it isn't said whether a row is stored. Without one, S9's last row would refuse the retry that section 3 promises | Insert the execution already closed, with `acted = false`. The same for SEC-B1's code |
| **SEC-N7** · Low | `workflow_app_use` lists no foreign keys | Include `tenant_id` in those to the installation and the definition version |

## Confirmed

- **Tenant isolation:** the tenant comes from the run's verified header and our own rows. The unique key, both indexes and the new table start with `tenant_id`. The signal carries only an id.
- **Not pinning the app version** is right for security: a replaced version stops being used, and a new one needs D4's approval.
- **Never refusing to switch an app off** is right.
- **Retry** can't repeat a call that may have gone out, given S9's table and `acted`.

**What would change my mind on SEC-B1:** a second admin for every publish of a workflow with an app step, later edits of its branches included. That is safe too, but slower for authors.

RESULT: DONE for this critique.
VERDICT: CHANGES
