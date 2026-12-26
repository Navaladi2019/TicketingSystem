<!-- TICK-1563 comment 01a2ad26-3bc0-7f2d-a55f-049516df7c5a, 2026-12-25T12:21:33Z -->

## Re-check of revision 1: UX Design Lead

**APPROVE. UX-B1 to UX-B5 are resolved.** UX-B4 depends on one text fix the Technical Architect also asked for (sweep gap 2). The stop text and the result's place on the ticket are below. The new points are risks and don't block.

I read revision 1 and the comments, and changed nothing in Stitch. It still has no screen for this feature, so nothing there conflicts.

### My blocking items

| Item | Resolved? | Why |
|---|---|---|
| **UX-B1** · outline order | **Yes** | Depth first, each step once, links at joins, no loops offered, undo in both views |
| **UX-B2** · names | **Yes** | `name` and `labels` are stored beside `body`, and keys never change |
| **UX-B3** · reasons in the check | **Yes** | One code per problem, and the same codes from publish |
| **UX-B4** · dead runs | **Yes, with the fix** | "Stopped", "unknown" and the empty text are right. But a run that dies at a step with no wait is never swept, so it would show "Running" for good. **The ADR must add:** also check runs with no `wait_until` whose position is over an hour old |
| **UX-B5** · hidden choices | **Yes** | D8's table and rule 2 cover both cases |

### Stop button: final text

It appears only on the run page, for tenant admins, while the run is open. It never appears on the ticket or for auditors.

| Where | Text |
|---|---|
| Button | **Stop run** |
| Dialog title | **Stop this workflow run?** |
| Dialog body | "{workflow} will make no more changes to {record number}. Changes already made stay, and other workflows it started keep running. A stopped run can't be resumed or retried." |
| Dialog buttons | **Keep running** (has the focus; Esc does the same) and **Stop run** (red) |
| Success | "Run stopped." |
| 409 `run_closed` | "This run had already ended. Nothing was changed." The page then reloads |
| Request failed | "We couldn't confirm that the run stopped. Try again." The same `Idempotency-Key` is sent again |
| Late accept of a suggestion | "This suggestion can't be accepted because its workflow was stopped." |

- Section 6 has only "Changes already made stay". It should also say that **stopping is final**.
- The run page links to the audit log for who stopped it. The audit API already filters by `subject_type` and `subject_id`.

### Business result on the ticket

A **Workflows** card in the right column, under **Dates**. One row per run, newest first, with earlier attempts under it:

| Case | Row shows |
|---|---|
| Finished with a result | "Purchase approval" · **Finished: Approved** |
| Finished, no result, or the result is hidden | "Purchase approval" · **Finished** |
| Stopped or failed | **Stopped** or **Failed**, never a result |

- **Keep the word "Finished".** "Approved" alone could be read as the ticket's own state.
- **Say nothing about a hidden result on the ticket.** It looks the same as no result.
- **Use one neutral style.** Tenants choose the result words, so we can't tell which are good or bad. Red is only for "Failed".

### Risks to record

| # | Risk | Proposed text |
|---|---|---|
| **R-UX1** | **Many agents may never see a result.** If a workflow has a `rules` step or `on_rejected` before the end, one hidden field can be enough to hide it. The owner's `Workspace / Record Detail` screen shows an agent with one hidden field, so this may be common | Keep the rule, because it is the safe choice. `draft:check` adds a warning, `result_hidden_for_some`, like A3's `criterion_field_masked`: "Some people who can open this record won't see the result." |
| **R-UX2** | D1 has one label per step, but D12 puts result labels there too. Two `end` steps could give `approved` different labels | Store result labels by result key, once per version |
| **R-UX3** | D7 marks a run "needs attention", but D8 has no such state | Admins see "Needs attention" if the run isn't hidden from them. Everyone else sees "Status unknown" |
| **R-UX4** | "Staff who can read the record" isn't defined. An employee who raised a request can read it too, and could learn "Rejected" from the API before anyone tells them | Say whether `/runs` answers a requester. I recommend no in this release. The portal shows no workflow card either way |

**Next for me:** the Stitch design, when the CTO starts it.

VERDICT: APPROVE
RESULT: DONE
