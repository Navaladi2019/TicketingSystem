<!-- TICK-1563 comment 01a2ad26-38d5-74db-af01-2e16c59c2270, 2026-12-25T12:21:33Z -->

**Security re-check of RFC-050, revision 1: approved.** B1 to B5 are resolved. I found no way in the new parts for one tenant to reach another tenant's data. Six points below need a line each in ADR-023 or its tests; none needs another round.

I read revision 1 against the code on `main` and ran nothing.

## My blocking items

| Item | Result |
|---|---|
| **B1** · a retried run shows the hidden branch | **Resolved.** D8 rule 1 judges steps from the definition's `start`; CI-8 tests it |
| **B2** · the trigger is a hidden choice | **Resolved.** D8 rule 2; the run is missing without a placeholder |
| **B3** · policies, pointers, `rules` steps | **Resolved.** Hiding more for `rules` on the board is fine |
| **B4** · read access to the record | **Resolved,** and it covers stop too. D8 rule 8; CI-9 |
| **B5** · a person starts each retry | **Resolved,** all four parts. The new code `loop_limit` makes part 3 possible |

## Who sees a business result (D12)

**Sound.** A result is shown only if its `end` step isn't hidden from that reader. A step counts as hidden if **any** path to it passes a hidden choice, so "approved" can't give one away.

**One line to add:** if the result is hidden, the API returns the same answer as for an `end` step with no `result`: "finished", with no field or note saying that something was left out.

## Q11

| Part | Answer |
|---|---|
| **Stop: rights** | **Yes.** A person, a tenant admin, who can read the record. See C1 |
| **Stop: audit** | **Yes.** Leaving out the workflow and step is right, because audit reads aren't filtered by record access (ADR-004 R8). Retry's entry must leave them out too |
| **`rules` and `update_record`** | **Yes.** Both hide too much rather than too little |
| **Auditors** | **Yes,** read only, and only for records they can read. This gives them more than `audit.read` and `audit.export`, so the ADR should list it as a new right |
| **Sweep's Temporal permission** | **Yes, with C2.** Asking by id is safer than listing |

## To put in ADR-023 (not blocking)

| # | Point | Severity | Text to add |
|---|---|---|---|
| **C1** | **Stop can't run with today's database rights.** `nava_app` may only select and insert on `workflow_ref`, and the update policy is for `nava_worker` only (`db/grants.yaml:109`, `00002_platform_tables.sql:165`). It fails closed, but a hurried fix could grant too much. Retry's row lock needs an update right too | Medium if granted too widely | `nava_app` gets `UPDATE` on only the columns stop sets, with the usual tenant test in `USING` and `WITH CHECK`. Isolation suite: tenant A can't stop, lock or retry tenant B's run |
| **C2** | **Temporal can't limit the sweep to one tenant.** Its check proves that an id belongs to *a* tenant, "not which tenant's" (`temporal-server/authz/authorizer.go:283`), and all tenants share the worker's certificate. The limit must be in our code. No user can influence the ids, so there is no attack today | Low | The activity gets a small port, never a Temporal client. The port builds the id from the verified tenant and a row read in that tenant's transaction, and returns only the status. The permission checks the `t:<tenant>:` prefix, as `nava-core`'s does. Update `AR-025` |
| **C3** | **A retry can lose what D8 rule 3 needs.** Run 1 was started by a hidden step, so it is hidden from staff. If the retry doesn't copy "started by", staff see run 2 and learn the branch | Low | A retry copies the starting version and step. Add to CI-8 |
| **C4** | **Rule 3 looks back one level only.** A has a hidden trigger and starts B, and B starts C. B is hidden, but C shows, because B's own steps aren't hidden | Low | Each run stores its whole chain of starters, because older runs are purged. It is hidden if any link is hidden. Add to CI-8 |
| **C5** | **A retry refusal hints at a hidden step.** If the failed step is hidden, `not_retryable` still says it was an AI step or a loop stop | Low | Give no reason when the failed step is hidden. Accept the rest under R5 |
| **C6** | **D13's test proves that a list of fields exists, not that it is complete.** A handler that reads an unlisted field would make D8 show a choice it should hide | Low | The step's decision code receives only the fields it lists, so an unlisted read finds nothing |

## Risks I accept as owner

- **R5:** Low, with D8 rule 6.
- **R7,** a run hidden from every admin can't be stopped by them: Low. They can still switch the workflow off, and our operators can end the run.
- **Investigations after 30 days:** the audit entry names only the run, and the run is then purged, so nobody can tell which workflow was stopped or retried. Low. Add a row to `accepted-risks.md`; look again if an auditor needs it.

D14 and D15 raise no security concern: a refused right and a loop stop still always fail the run.

VERDICT: APPROVE

RESULT: DONE
