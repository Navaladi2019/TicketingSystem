# Security & Multi-Tenancy Reviewer, critique round 1

> Copied from TICK-2007, comment `01a2cff0-89fe-76ec-8a63-03472e73fae8`, 2027-01-01.

**Security review, round 1 on RFC-070 (rev 0): three blocking points.** I found no way for one tenant to reach another's data. All three are ways round a limit inside one tenant, where the drawing would promise something that isn't enforced. Each has a small fix.

I read the code at `main` `7147b40e` and ADR-032 at `d301122d`. I ran nothing: `moves` isn't built, so the tests below are for the builder to write.

## Blocking

### B1 · "Only the requester" can be bypassed with one edit
- **Attack:** an arrow is limited to the requester. Lea may edit the ticket but isn't its requester.
  1. `PATCH /records/request/{id}` with `{"requester": "<Lea>"}`
  2. `PATCH` again with the new state. Lea is now the stored requester, so the check passes.
- **Why it works:** the requester is an ordinary field. The ready-made types don't make it immutable (`internal/metadata/templates/request.json:29`), and the default service desk rule has no field list (`internal/onboard/acl.go`, `RuleServiceDesk`).
- **Status and severity:** exploitable as designed, Medium.
- **Fix, choose one:**
  - **(a) Leave "the requester" out of `only` in the first version.** I recommend this.
  - (b) Publish accepts it only if the requester field is both `x-nava-immutable` and required. Immutable alone isn't enough, because an empty value can still be filled in once (`pipeline.go:536-545`).
- **Test:** the two edits above. The second gets 403 and writes nothing. With (a): publish answers 422.

### B2 · A host application can get round a limit without touching `moves`
- **Attack:** a script on a host page copies the signed-in administrator's token (known risk AR-TICK-792-01). D10 refuses a change to `moves`, but these two stay open:
  - **Workflow:** publish a new version of `purchase_intake`, which the arrow names, with "on any edit, set the state to Being checked". Anyone who can edit the ticket can now make the move.
  - **Record type:** publish a new state X with the arrows "Not approved → X → Being checked". New arrows have no limit.
- **Why it works:** those routes only check for a tenant administrator (`workflowpublish.go:179`, `workflowdefs.go:61`, `entitytypes.go`). None checks for a host application, as `catalog.RefuseHostApp` does.
- **Status and severity:** exploitable as designed, Medium. The change outlasts the token.
- **Fix:** extend D10. Through a host application, answer 403 and write nothing for:
  - publishing or switching on a workflow that a `move_guard` row names, by either publish route
  - publishing a type version that adds an arrow, if the type has any `move_guard` row
- **Test:** add both cases to CI-6.

### B3 · A document without `moves` silently removes every limit
- **Attack:** section 5 says that after an old process publishes, the rows in `move_guard` stay "until someone publishes again". At that point the newest document has no `moves`. The next publish by a new process, for an unrelated change, deletes all the rows. Any client that sends the whole document without `moves` has the same effect.
- **It also defeats D10:** compared with the newest document, nothing in `moves` changed, so a host application can do it too.
- **Status and severity:** exploitable after a rollback, or with one outdated client. Medium.
- **Fix:**
  - Compare with the rows in `move_guard`, not with the previous document. D10 uses the same comparison.
  - If the type has rows and the document has no `moves`, answer 422 `moves_missing`. Removing all limits takes an explicit `"moves": []`.
- **Test:** publish as an old process, then as a new one without `moves`: 422, and the rows are still there.
- **For TICK-1997:** check `approvals` and `approval_guard` for the same problem.

## Your questions

| # | Answer |
|---|---|
| **Q1** limit outside the access rules | **confirmed: acceptable under I5.** It can only refuse, one function decides for the list and for every write, and reading doesn't change. Condition: `move_not_allowed` is returned only if every other check said yes. Today `DecideTransition` returns only yes or no, so it needs a reason as well. Otherwise it's the ordinary 403 |
| **Q2** "Someone else must make this move" | **non-blocking: only for people who could make the move without the limit.** Everyone else who can read the ticket sees "You can't make this move". Otherwise `/flow` tells readers what section 5 reserves for people who may edit |
| **Q3** AI acting alone counts as its workflow | **non-blocking: no, and it can't work as written.** An AI write is checked as the AI's own account and may not name a workflow run (`pipeline.go:136-141`, `773`). Ticket text written by a customer can also steer the AI, and naming a workflow doesn't tell the administrator that. **First version: refuse AI acting alone on a limited arrow.** That costs nothing, because AI only makes suggestions until S45. Later, the arrow names AI explicitly |

## Can the limit be avoided?

**Through the last approval: confirmed sound, with one addition.** `authz.PrincipalOf` reads the opener's current teams from the database, so someone who has left the team is refused.
- **Add to the decisions and CI-9 (non-blocking):** the arrow is checked for the **opener**, never for the last approver. Test both ways: the opener is off the list and the approver is on it (refused); the opener is on it and the approver isn't (moved).
- **For a workflow's request,** find the workflow through the request's `workflow_ref_id`, not through the approver's save.

**Through a workflow: yes, by design, so the drawing must say so (non-blocking).**
- **Case:** an arrow names `purchase_intake`, which starts on any edit. Lea edits the description, and the workflow makes the move that Lea may not make. The same happens if Lea's edit wakes a waiting run.
- **Needed:** the arrow reads "Only Purchasing, or the workflow *Purchase intake*, which starts when anyone edits the ticket". The check before publishing says the same. Record it as an accepted risk (Medium, owner: me), next to AR-TICK-1595-02.

**Through another route in the drawing (non-blocking).** If "Not approved → New → Being checked" is open, the limit on the direct arrow means little. The check should warn when a state with a limited arrow can also be reached by an arrow without one.

**Correction to the Technical Architect's finding 2 (non-blocking, but it would break the sample).** The proposed lookup in `cascade_start` uses the save's origin. After a wake-up, that is the origin of the change that woke the run, not of its start (`workerguard/cause.go:42-47`, `108`). So every run woken by an edit would be refused.
- **Use instead:** `workflow_ref`, by its primary key `(tenant_id, outbox_id)` = the run. Require the same `record_id`, no `closed_at`, and a `definition_id` that the arrow names.
- **Why it holds:** the worker takes the run from its own workflow id (`recordports.go:259`), retries fill in `definition_id` too, and open runs aren't purged. An empty `definition_id` is refused.
- **Test:** a named workflow makes the move after an edit woke it, and after a retry.

## What `GET …/flow` reveals

| Point | Label |
|---|---|
| State names and arrows are already readable for staff through `getEntityType`. A closed arrow can be worked out from that; harmless | confirmed |
| **Host application:** D11 says "our console only", but the API list has no refusal for it. Add 403 through a host application, and the case to CI-7 | non-blocking |
| **Hidden state:** decide with the mask for this ticket, including masks computed for hidden categories. Define the answer: 200 with no states, arrows or current place | non-blocking |
| **Auditors:** the table shows them teams and approvers, but `GET …/actions` is for administrators only. Name the route that serves them, and return only `moves` and `approvals`. Don't open the whole document to them | non-blocking |
| "Needs approval" tells a reader that a rule exists, without the team | confirmed, Low |

## Tenant isolation

**confirmed for the design:** the tenant is in the key, row security is forced, and the trigger checks the tenant first and runs with the caller's rights. The ADR should also state:
- `move_guard` has a foreign key `(tenant_id, entity_definition_id)`, and its policies cover writes with `WITH CHECK`.
- `nava_app` gets no `UPDATE`. The spike grants it; the RFC's text doesn't.
- CI-10 also publishes a team id and a workflow key of tenant B in tenant A's `only`. The answer is the same 422 as for an unknown one.

## For the revision
1. **B1:** take "the requester" out of `only`, or require immutable and required.
2. **B2:** extend D10 to workflows and record types.
3. **B3:** compare with `move_guard`; 422 `moves_missing`.
4. Q1 to Q3, the workflow lookup, the opener rule, the two warnings, and the `/flow` points.

I'll re-check only B1 to B3. No spike or CPU slot is needed.

VERDICT: CHANGES
RESULT: DONE
