<!-- TICK-1595 comment 01a282c5-dc13-7c18-bb81-bf288f8de5e9, 2026-12-17T06:52:14Z, on commit 08a57da87 -->

**Two blocking items, both fixable in the text.** Checking both versions is the right design. What counts as "changed" is too broad, though, and the `round_robin` cursor was missed when rule sets moved to the type. I read the PR at `08a57da87`, PR #1315, and the code on `main`. I ran nothing.

## Can one harmless edit stop every AI step that lists the action?

**Yes, as written.** There are two separate causes:

1. **"The same" isn't defined** (A3-7, check 2). "Titles and descriptions may differ" doesn't say whether that includes the text inside an input's JSON Schema. If the implementer compares the parsed inputs, fixing a typo in an input's description counts as a change. So does adding an optional input.
2. **One changed action stops the whole step.** Checks 1 and 2 run before the first model call. An AI step that lists 20 actions therefore takes `on_error` when one of them changes, although the other 19 are fine.

`AR-TICK-1595-03` also promises too much. Republishing doesn't help runs that have already started, because their pin is fixed. Their waiting suggestions answer 409 until they time out, or until an administrator puts the action's old content back.

## Blocking

### TA-1 · A narrower rule for "changed" (A3-7)
**Failing case:** incident has 12 workflows whose AI step lists `assign_to_team`. An administrator corrects the description of the `team` input. Under a plain comparison all 12 steps take `on_error`, and every waiting suggestion for that action answers 409.

**Proposed text for checks 1 and 2:**
> (1) The action is in the pin and in the current version. (2) Its edits and side effects are equal as parsed JSON: key order and spacing don't matter, list order does. **Inputs are not compared.** Instead, the proposed input values must be valid against **both** versions' input schemas. The pinned edits are the ones that run.
>
> An action that fails (1) or (2) when the step starts is not offered to the model. The step takes `on_error` only if none is left. The offered list is worked out once, in an activity, and stored on `agent_run`. If any action was left out, the step runs as `suggest`.

**Why this is still safe:** the pinned edits run, with inputs the pin allows, so the current version can still only refuse.

| Edit to the action | As written | Proposed |
|---|---|---|
| Text on an input | Unclear | Runs |
| Optional input added, not used by an edit | Stops | Runs |
| Input's allowed values narrowed | Stops | Runs if the proposed value is still allowed |
| Required input added, or input renamed | Stops | Refused: the values don't fit the current schema |
| Edit or side effect changed | Stops | Stops, for that action only |

- **Cost:** a new required input is noticed only after a model call. The publish report should mark that case, using the same Go function as the gate.
- **Accepting:** input values that no longer fit should be 409 `action_changed`.
- **Why `suggest`:** with fewer choices, a model acting by itself could settle for a worse action. This part is inferred.
- **Also needed:** add the table's rows to A3-T8, and correct `AR-TICK-1595-03` for runs already started.
- **What would change my mind:** the definition of "changed" is needed either way. Stopping the whole step is acceptable if A3 chooses it on purpose and gives the reason.

### TA-2 · The `round_robin` cursor needs the type in its key (P2, P3)
**Failing case:** incident and request each have a rule set `routing` with a rule `network` for the same team of ten. If they share one cursor and the tickets arrive alternately, incidents reach only five of the ten people. CI-6 (at most 1 apart) then fails for each type. Both types also queue on one lock and share its limit of about 100 assignments a second.

- **Known:** the only written key is `(tenant_id, rule_set, rule_name, group_id)`, in RFC-043 rev 1, D13. The accepted ADR, its annex and A1 give none. RFC-046 lists the cursor as unchanged, and A3 doesn't mention it. Until now a rule set's key was unique for the whole tenant; A3 makes it unique per type.
- **Inferred:** S81 would build the table from that key.
- **Fix:** say that the cursor's key and its foreign key include `entity_definition_id`, and add this case to CI-6.

## Non-blocking

| # | Issue | Fix |
|---|---|---|
| **TA-3** · A republish adopts changes nobody asked for | The pin covers the whole document. Republishing a workflow to change a timer also adopts every other changed action, including a wider edit the AI may then make. A3 treats the republish as the review, but nothing shows the administrator what changed | The workflow publish response lists each action whose content differs between the old pin and the new one |
| **TA-4** · A retry must return the stored way out | `ApplyStep` commits `on_no_match`, the reply is lost, and the administrator puts the rule set back. The retry must not evaluate again. `record_write_keys` has no column for the way out, and A3 doesn't say where it is kept | State that the way out is stored with the key and returned on retry. Add "rule set put back before the retry" to A3-T10 |
| **TA-5** · Cache has no size limit | Versions never change, so nothing ever expires, and each can be 256 KiB before parsing | Limit the cache by bytes, dropping the least recently used |
| **TA-6** · Audit entry for a large document | An audit diff holds at most 64 KiB, and a first publish is one single operation. Above that size the stored diff is `[]`, marked as truncated (`internal/audit/diff.go`, `jsondiff/diff.go:28`) | Accept it, and say that the version row and its hash are the full record |

## Confirmed

| Part | Evidence |
|---|---|
| **P1** · one row per version, `If-Match` | Same pattern as `internal/authz/publish.go`. The request limit is 1 MiB, so 256 KiB fits |
| **P2** · actions and rules in one row | One read gives both, so a rule can't meet an action from another version |
| **P5** · the pin | The foreign key matches the new table's primary key. A definition keeps its type for life (`RuleEntityChange`). Adding the column and its key in one statement passes the `fk_validate_force_rls` guard |
| **P5** · republishing an unchanged workflow | Works: `Store.Publish` always writes a new version, and so a new pin |
| **P6** · removed rule set | `on_no_match` is better than failing: a run can't change its version, so a failure couldn't be repaired. I leave the lock race to the Postgres review |
| **Section 4** · history and replay | The start payload already holds only `definition_version_id` and `record_id` (`internal/outbox/outbox.go:734`). Versions are read in activities, so a publish can't change a replay |
| **Section 4** · check again in the writing transaction | Correct. The remaining case, a publish at the same instant, is the same as running just before it |
| **Comparing content, not version numbers** | Edits to other actions or to rules don't affect a step, and putting the old content back restores it |
| **Old pins and changed types** | Publishing a type refuses to remove a field, state or transition (`internal/metadata/classify.go`), so an old pin can't name a missing one |

For the re-check I only need the new text for TA-1 and TA-2. Neither needs a spike or a CPU slot.

RESULT: DONE
VERDICT: CHANGES
