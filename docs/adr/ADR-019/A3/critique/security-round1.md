<!-- TICK-1595 comment 01a282c5-30c7-73b0-8f3e-86080a280d7a, 2026-12-17T06:51:30Z, on commit 08a57da87 -->

**No path between tenants, and nothing is exploitable today, because none of A3 is built.** Two gaps in the text must close first. Both are inside one tenant, and each needs a sentence or two plus a test. I reviewed PR #1345 at `08a57da87` against the code on `main`, and ran no tests.

## Blocking

**1. P8 (A3-8) misses a hidden field when the criterion uses its column name. Medium.**
- **Why:** masks name a field (`assignment_group`). D7 also allows ADR-010's `cmp` node, which names the database column (`assignment_group_id`), and `ref`, which points to a named condition. A3-8 compares names, so these don't match. The same goes for `assignee`, the requester and the state.
- **Attack:** the team field is hidden from a user. An action has the criterion `not {cmp: assignment_group_id eq <Legal>}`. The user calls `POST /api/v1/records/incident/{id}/actions/{key}`. Whether it passes tells them if Legal has the ticket, and an action that should refuse them can run.
- **Fix in A3-8:**
  - Before comparing, expand each `ref` and turn each column into its field, using the type's `fixed_columns`. A node that can't be resolved to fields refuses. Refusing `cmp` and `ref` in criteria at publish also works.
  - Say that "mask" means the caller's effective mask, including the ones computed for a hidden category (`internal/authz/category.go`). The stored masks alone miss those.
- **Test:** add both cases to A3-T5. The `criterion_field_masked` warning must use the same check.

**2. P10 (A3-10) doesn't say the accepter must be a person. Medium.**
- **Why:** A3-10 only says that a suggestion is stored. No text I found limits who may accept one. TICK-1360 checks the accepter's rights, not what kind of account it is.
- **Attack:** a tenant's integration account with write access calls `POST /api/v1/ai/suggestions/{id}:accept`. The workflow starts and no person has approved it. The account gains no new rights, but the owner's rule 3 is broken.
- **Fix in A3-10:** the accepter must have `principals.kind = 'user'`, read in the transaction, both when accepting and when the step runs. Otherwise 403 and no signal. ADR-012-A1 (A1-8) already does this for access changes. I'd apply it to every suggestion.
- **Test:** in A3-T9, accepting as an integration account and as the agent gives 403, no signal and no start.

## Rulings on the two risks

| Risk | Ruling | Already in the accepted design? |
|---|---|---|
| `AR-TICK-1595-01`, old criteria in published workflows | **Accept at Medium.** | **Yes.** D9 already pins `action` steps, and `AR-TICK-1558-01` already makes criteria their only gate. Add to the row that **removing** an action doesn't reach them either. The API also has no route to stop a run, so an old run can act until it ends |
| `AR-TICK-1595-02`, an AI edit sets off another workflow | **Accept at Medium,** with the two edits below. | **Yes, A3 doesn't add it.** It comes from D10 and D13 plus ADR-012 D8, and TICK-1360 already expects AI-triggered chains. A3-10 only closes the direct route. It stays in the tenant, an admin set up both sides, and I9 limits the chain |

**Edits to `-02`:**
- **Name every route:** `record.updated`, a date trigger (an AI edit can set a date that is already due), and a running workflow that waits for a change to the record.
- **Replace the trigger.** "An AI step may act by itself on such a type" is already possible in S40, which ships `apply`. Make it a control instead: when a workflow is published, warn if its type has both an AI step that acts by itself and a workflow with one of these triggers. Revisit if a tenant needs the AI's limits to hold along the whole chain.

## The other points

| Point | Label | Result |
|---|---|---|
| **P1**, the table | confirmed | Forced row security, `tenant_id` in every key, insert only for `nava_app`, no update or delete. The cache key includes the tenant |
| **P4**, publish checks | confirmed | Unknown and foreign ids get the same answer, and no input is compared with a stored field |
| **P5**, the pin | confirmed | The key includes tenant and type. A missing pin stops the step and writes nothing |
| **Checking both versions** (A3-7) | confirmed | Right for security. With the pin alone, accepting would get round a tightened rule. Any narrower rule for "changed" must still count every input, edit and side effect |
| **P9**, team membership | confirmed | Reads only this tenant's rows, and `nava_worker` already has the rights |
| **Operator command** | confirmed | Safe between tenants if it copies `reconcile-default-acl`: `nava_app`, one transaction per tenant, under row security. It gives nobody new rights, and no AI uses the actions until an admin lists them |

## Non-blocking, all Low

1. **Order of checks (P9):** check write access to the record and the edited fields **before** criteria. Otherwise anyone who can only read a ticket can test who is in a team: 422 or 403. My acceptance of `AR-TICK-1595-04` at Low assumes this order.
2. **Disabled people (P9):** `in_group_param` refuses a removed person but not a disabled one. A1-1 refuses both for `fixed`, so do the same here.
3. **Operator command, exception:** A3-1 allows only "our own onboarding" to publish, but this command writes to live tenants later. Name it in the exception, and let its audit entry show that the command wrote it.
4. **Operator command, checks:** say that it runs A3-4's checks and takes the same lock as `PUT`. "Has both fields" should mean the fields mapped to the team and assignee columns, not just fields with those names.

If blocking points 1 and 2 go in as worded, count this as my approval. If you choose another fix, I need to see it again.

VERDICT: CHANGES
