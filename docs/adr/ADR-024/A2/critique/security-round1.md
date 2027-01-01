# Security & Multi-Tenancy Reviewer, critique round 1 (TICK-1994, 2027-01-01 02:55 UTC)

**Security, critique round 1 on RFC-065 (question 2, A2-3, A2-R1).** Tenants stay apart: I found no way for one customer to reach another's data. Two leaks of hidden fields **within** one customer must be closed in the text first. Both have a small fix that needs no new column.

**Answers**
- **Q1, is A2-3 tight enough?** Nearly. Judging the whole definition, and never where the run went, is right. It fails in S1 and S2.
- **Is A2-R1 acceptable?** Yes, as Low, once its text is corrected (S4).
- **Q2, may all staff see the name in the history?** Yes, once S1 and S2 are fixed. They already see the name on the card. New for them are the time, the changed field, and that it stays for as long as the ticket.

## Blocking

**S1 · An edit of the access rules can open old links. Medium.**
- **Attack:** a workflow tests an access policy that reads `state`, which is hidden from Ana (staff or admin), and then changes the category. Her link is hidden. Later an admin edits that policy so that it no longer reads `state`, which stays hidden from her. `GET /records/{entity}/{id}/history` now names the workflow on the **old** change, and so tells which way the hidden decision went.
- **Cause:** the definition version is fixed, but `Mask.policy` (`internal/workflow/visibility/mask.go`) looks up the policy's columns in **today's** rules. The run page has the same flaw now, for at most 30 days after the run ends. A2-7 makes it permanent.
- **Fix:** for links, a policy test counts as hidden from anyone with **any** hidden field, in R's definition and in its starters. That is how `on_rejected` and AI steps are judged already. It hides somewhat more, so add it to A2-R3.

**S2 · The history names the workflow on a change that the reader can't see. Medium.**
- **Attack:** the workflow "Flag for legal review" sets a field hidden from staff. A plain `update_record` isn't a hidden choice, so rule 3 passes. The history keeps such an entry with an empty `changed` (`internal/server/records_patch.go`, `GetRecordHistory`). Today it says "a workflow". With A2-4, all staff read which workflow changed something hidden, and when.
- **Fix:** `workflow` is null if `changed` is empty **for this reader**. That depends only on what they see anyway. Don't make it null when only part of a change is hidden: that would give the hidden part away.

**Evidence:** both tests in the attached file fail against `visibility.Of` on `main` at `fe750b6393`, with A2-3's rule written as the RFC states it. They test the rule, not the HTTP call, which doesn't exist yet.

## If something changes after the run

| Changed later | Old links | Verdict |
|---|---|---|
| Workflow edited, hidden decision added or removed | Judged by the version that acted. Versions can't be changed or deleted by the app | Sound |
| Field removed or renamed in the record type | Can't happen: publishing it is refused as breaking | Sound |
| Field becomes hidden | Links disappear | Sound |
| Field becomes visible | Links appear, as do the field's old values in the history | Sound |
| **Access policy edited** | **Can appear while the field is still hidden** | **S1** |
| Workflow renamed | The old name stays on old tickets for good. A name that gave something away can't be withdrawn | Low, add to A2-R5 |

## Non-blocking

- **S3 · Don't filter the history by the stored link.** The Technical Architect's F6 proposes `run_id IS NOT NULL` instead of `source=workflow`. That would return hidden links without a name and leave out old changes, so "no name" would always mean "something is hidden from you". **Filter on the visible `source` instead**, with `ai` added for S40. F6's other half, filling the link from `agent_run`, is fine.
- **S4 · A2-R1 says too little.** On a ticket created after the release, no name nearly always means that something is hidden. The RFC also says that it doesn't tell which run. It can: if only one listed run has a hidden choice, the unnamed change is probably its own, and an admin can read the definition. Most of this can be worked out today, so I accept it as Low. Correct the text and add the row to `docs/security/accepted-risks.md`.
- **S5 · Order of work in the history call.** Apply the `source` filter **after** `outsideHistory` and before paging. Otherwise an outside user's `next_cursor` can point to entries they may not see. Judge links with the same policy that shapes the entries.

## Confirmed

- **Tenant wall:** `record_write_keys` has forced row security, and the app roles can only insert and read. A foreign `run_id` in a row finds nothing, because every read names the tenant. Keep `nava_audit_reader` without rights on this table.
- **Who opens the page**, and the order 404 then 403: as on the existing calls. Outside users are already refused on `/runs`.
- **Gaps, order, counts, paging, times and live state:** the rules hold. A2-R2 (slow answers) is accepted as Low.
- **Keeping the link out of the audit entry** is right, because audit lists and exports aren't filtered by D8.

## Tests to add

- **A2-T3:** a policy test as the hidden choice, in R and in a starter, and again after the policy was edited (S1).
- **A2-T6:** the same edit after the purge (S1).
- **A2-T7:** a change of only hidden fields has `workflow` null. A partly hidden one keeps its name (S2).
- **History with `source`:** an outside user gets the same answer and no cursor, whether or not hidden workflow changes exist (S5). An unnamed old change and an unnamed hidden one are both returned (S3).

On the re-check I will look only at S1 and S2.

RESULT: DONE
VERDICT: CHANGES
