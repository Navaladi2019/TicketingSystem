<!-- TICK-1563 comment 01a2aca1-2b74-761e-ac58-3eb5cf5fe022, 2026-12-25T09:56:13Z -->

**Security critique of RFC-050, round 1 (Q5).** I found no way for one tenant to reach another tenant's data. D8 still leaks hidden fields inside a tenant in four ways, and D9's loop-limit exception needs a tighter guard. All five fixes are changes to the RFC text.

| Q5 | Answer |
|---|---|
| Is D8 enough? | **No:** B1 to B4 |
| Is R5 acceptable? | **Yes, as a Low risk**, with the change in N1 |
| Is D9's loop-limit exception acceptable? | **Yes, if B5 is added** |

Nothing here is exploitable today, because none of it is built. I read the RFC and `main` @ `b55cd56b`, and ran nothing.

## Blocking

**B1 · A retried run shows the branch D8 hid. Medium.**
- **Attack:** an admin can't read `salary`. Run 1 passes a condition on `/salary`, then fails at `notify_director`, so its page says "further steps hidden". The admin retries it. Run 2 **starts** at `notify_director` and has made no hidden choice, so D8 rule 2 shows every step.
- **Fix:** decide visibility from the definition, not from what the run logged. A step is hidden if any path from the definition's `start` to it passes a hidden choice. The board uses the same function.
- **Test:** extend CI-8 with a retry of a run that failed after a hidden choice. No step, time or code may appear.

**B2 · The trigger is a hidden choice too. Medium.**
- **Attack:** the workflow "Misconduct review" has `when: category = misconduct`, and staff can't read `category`. D8 rule 1 shows them the workflow's name on the record, which tells them the value. A `date.due` trigger on a hidden date leaks the same way.
- **Fix:** if `when` or the trigger's date field names a field hidden from the reader, leave the run out of the record's list, the board and its counts. `GET /workflow-runs/{id}` answers 404. The publish route already withholds its due count for a masked trigger field (`internal/workflowdefs/workflowdefs.go:371`).
- **Test:** two records that differ only in the hidden field give the same `/runs` answer.

**B3 · "Names a hidden field" misses three cases. Medium.**
- **Policy conditions:** a `condition` can test a named access policy (`policy`, `who`, `op`) and name no field. The policy itself may read a hidden one. The access explainer already refuses this case, because each answer gives away one bit (`ReadsMaskedField`, `internal/authz/explain.go:292`).
- **Pointers:** workflow conditions use JSON Pointers such as `/salary/amount`, while masks use top-level names such as `salary`. A3-8's plain name comparison would never match.
- **`rules` steps:** they run the document that is current at that moment. If it is edited later, checking today's version can uncover an old branch.
- **Fix:** treat a policy condition as hidden unless every field it can read is readable. Decode the pointer and compare its first part. Judge a `rules` step by the version stored in `action_run`. If anything can't be resolved, hide it.
- **Test:** one CI-8 case for each.

**B4 · One run's page and the retry don't require read access to the record. Medium.**
- **Attack:** D8 rule 4 limits only counts and cards. Section 5 lists `GET /workflow-runs/{id}` and `:retry` as "tenant admin", and admins can be denied records. An admin who has a run id, for example from before they lost access, still sees the run and can make the system write to that record.
- **Fix:** both routes check that the caller can read the record, in the same transaction and before any other answer. If not, they return the same 404 as for an unknown run.
- **Test:** an unreadable record, an unknown id and another tenant's id give identical answers, and nothing is written.

**B5 · Nothing enforces "a person starts each retry". Medium (I9).**
- **Attack:** the admin check looks only at group membership, not at the kind of account (`internal/authz/admin.go:49`). An integration account in the admin group could retry every failure automatically. Each new run can be retried too, so "once per run" doesn't stop it, and each retry resets the loop limit.
- **Fix, all four parts:**
  1. Require `principals.kind = 'user'`, read in the transaction, as A3-10 does. Otherwise 403.
  2. Add a separate `ClaimRetryStart` that takes the failed run. In the transaction it checks that the run failed, belongs to this record and hasn't been retried. `ClaimRootStart` stays for the date sweep only, and its guard test stays as it is.
  3. Refuse with 409 `not_retryable` if the run failed **because of** the loop limit. Otherwise the button restarts the loop that the limit stopped, with up to 8 more writes per click.
  4. Write an audit entry with the person, both run ids and the old origin, because the new origin breaks the link between them.
- **Test:** an integration account in the admin group gets 403 and starts nothing. A run stopped by the loop limit gets 409. A guard test allows `ClaimRetryStart` only in the retry route.

## Non-blocking

| # | Point | Proposed text |
|---|---|---|
| N1 | **R5.** Staff can't read definitions, so a state tells them little. An admin who writes workflows can already learn more: workflows read unmasked data and write as the system, so one can copy a hidden value into a visible field. That gap exists today and I found no accepted-risk row that names it | Accept R5 as Low. If a definition has **any** choice hidden from the reader, show "waiting" as "running" for all its runs. Also hide the end time and `wait_until`. Add rows for R5 and for the existing gap to `accepted-risks.md` |
| N2 | A retry reuses the old pin, so it can run an action's old, looser criteria up to 30 days after the run closed. This widens `AR-TICK-1595-01`. The RFC also doesn't say if a switched-off workflow can be retried | Refuse the retry if the workflow is switched off. Warn if a newer version exists. Update that risk row |
| N3 | An action can start a second workflow on the same record. Seeing that run reveals the hidden branch that started it. AI child runs have their own row and the same problem | Hide a run if the step that started it is hidden from the reader |
| N4 | D9 relies on the "primary key of `record_write_keys`". Since TICK-626 that is a unique index per account. D9 still holds, because workflow writes have no account and the index treats empty values as equal | Correct the text. State that a retry must write as the same account as the first run |
| N5 | `draft:check` counts open runs, including those on records the admin can't read | Accept it, as in `AR-TICK-1580-01`, and add a row |
| N6 | The content of board cards isn't defined | Apply the reader's mask to every card field, title included |

## Confirmed in the design

- **Tenant separation (I1):** forced row security, tenant-first keys, and run lookup inside the tenant transaction. `workflow_step_log` also needs a foreign key on `(tenant_id, run_id)`, and the worker's `DELETE` or `UPDATE` policy needs the usual tenant test. Add both to the isolation suite.
- **Outside users:** a route not marked `x-nava-external` answers 403 right after sign-in (`internal/server/external_gate.go`).
- **Stored data:** the position and the log hold only ids and fixed codes, never field values.
- **Fields hidden only for some categories:** counting them as always hidden is the safe choice.
- **A late write from the old run:** the shared write key lets only one of the two writes win.

**To approve,** I need B1 to B5 in the revised text, with their tests added to CI-7, CI-8 and CI-9.

VERDICT: CHANGES

RESULT: DONE
