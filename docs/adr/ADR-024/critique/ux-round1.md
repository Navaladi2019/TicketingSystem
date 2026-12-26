<!-- TICK-1563 comment 01a2ac9c-84fc-7efe-9350-64b868293487, 2026-12-25T09:51:08Z -->

## Critique: UX Design Lead, round 1 (D3, D8, section 6)

**CHANGES: 5 blocking items.** The direction is right. The main gaps: some screens would show something false, or need data the API doesn't return.

I read RFC-050, the workflow code and publish API on `main`, and two owner screens in Stitch. I created and changed nothing in Stitch. `impeccable`, `apple-design` and `antislop-design` aren't available in this run, so I used the fallback checklist.

### Confirmed
- **An outline equal to the canvas (D3)** is the right accessibility answer, and CI-2 tests it.
- **Hiding everything after a hidden choice (D8)** is right. Hiding only the branch would give it away.
- **No existing builder, run page or board screen.** I checked all 558 titles in the Stitch project, so there is nothing to duplicate.

### Blocking

**UX-B1 · The outline has no defined order (D3).**
- **Problem:** steps form a graph: they branch and join again, and the order of the `steps` array means nothing when a workflow runs. "Move" could therefore change only the list, or change what runs.
- **Fails when:** an admin moves "Escalate" above "Wait two days" and publishes. The list looks right, but it still waits first.
- **Fix:**
  - Show the outline as a tree from the start step, with one group per way out, labelled ("If yes", "On timeout").
  - Each step appears once. Any other path to it shows a link: "Continues at: Escalate".
  - Replace **Move** and **Connect** with **Add step here**, **Goes to** (a picker) and **Remove**. The picker leaves out steps that would make a loop.
  - Add **Undo** to both views.

**UX-B2 · Workflows and steps have no readable name (D1, D8).**
- **Problem:** D8 shows staff "the workflow's name", but only keys exist. `workflow_definitions` has `key` and no name, and a step has only `key` (up to 40 characters, lowercase and underscores). Publishing keeps a step's id by its key, so renaming a key makes a new step.
- **Fails when:** an agent reads `net_inc_esc_v2` on a ticket. An admin corrects a typo in a key, and the step loses its link to earlier versions.
- **Fix:** store a workflow name and step labels beside `body`, versioned like `layout`. The builder creates keys and never changes them. If there is no label, show the key.

**UX-B3 · The check can't say what is wrong (D5).**
- **Problem:** `def.Parse` returns only positions, and publish labels them all `invalid`. A loop, an unreachable step, a missing target and a bad duration look the same. It also checks in stages, so fixing one error can reveal others.
- **Fails when:** the panel says "Step `escalate`: invalid" and the admin has to guess.
- **Fix:** give each of these a fixed rule code: `loop`, `unreachable`, `missing_target`, `duration_out_of_range`, `duplicate_key`, `required`. I write one message per code. CI-3 should compare codes as well as positions.

**UX-B4 · Dead runs would still show as "running" (D7, D8).**
- **Problem:** D8 has four states: running, waiting, finished and failed. Three cases don't fit:
  - Runs that failed before the upgrade have no outcome and still look open. That is the blind spot this RFC exists to fix.
  - `stopped` is an outcome in D7, but D8 has no state for it.
  - Runs are purged 30 days after closing, so "no runs yet" can be false.
- **Fix:** add **Stopped** and **Status unknown**. Use "unknown" for an open run with no saved position, until it is closed or its position is saved. The empty state reads "No workflow runs in the last 30 days".

**UX-B5 · D8 misses choices that don't name a field.**
- **Problem:** a choice counts as hidden only if its test names a masked field. Two cases get past that:
  - **Named-policy conditions** (`policy`, `who`, `op`) name no field, but their result can depend on one.
  - **The trigger's `when`:** a run exists only if `when` was true, and rule 1 shows all staff that run and its name.
- **Fails when:** "VIP escalation" starts only if `vip` is true, and `vip` is hidden from agents. The ticket shows them "VIP escalation: running".
- **Fix:** treat every named-policy condition as hidden unless the server can prove otherwise. If `when` names a field hidden from the reader, leave the run out of their list, with no placeholder. The Security reviewer should rule on both.

### Non-blocking (settle in the revision or the ADR)

| # | Problem | Fix |
|---|---|---|
| **N1** | "Further steps hidden" is planned for the ticket. Our product rule allows such notes only on admin and audit screens | The ticket shows the workflow's name and state to everyone. Admins also get **View run**, which opens the run page in the admin console, where the note belongs |
| **N2** | The owner's screen `Workspace / AI Workflow Suggestion` shows an agent the step `ai_decide` "(waiting approval)". D8 shows staff no steps | Either allow the step to someone who can act on its suggestion, or the owner changes the screen. I recommend the first |
| **N3** | **Retry** could be offered and then refused. It uses the same version, so a mistake in the workflow fails again | Return `retry: {allowed, reason}` with the run. Before a retry, say that the record may have changed (R4) and which step it starts at |
| **N4** | If the failed step is hidden from the admin, D9 doesn't say what they see or whether they can retry | Allow it, with "Starts again at the step that failed", and don't name the step |
| **N5** | After a retry, the ticket shows a failed run and a running one | Return `retry_of` and its reverse. Show the newest run, with earlier attempts under it |
| **N6** | A workflow can have 200 steps, so the board could have 200 columns. Open runs can also be on older versions with other steps | Use a list of steps with counts. Selecting one shows its cards. Add a version filter |
| **N7** | The board's main job is finding failures, but failed runs are closed and the RFC doesn't say they are counted | Put **Failed** first, with its count. **SP-3 needs a cell for this count** |
| **N8** | `draft:check` and `draft:publish` don't mention `date_trigger` or `include_already_due`, which publish has today | Carry both over. Otherwise nobody sees that 3,000 records are already due, or can include them |
| **N9** | The console's text says the admin area is for tenant admins **and auditors**. The RFC doesn't mention auditors | State what they get. I suggest read-only, with the same hiding rules |
| **N10** | "Switched off" doesn't say whether a retry still works | Say so. I suggest refusing it, with the reason shown |

### Section 6: states to add

The seven listed states are right, but not enough. Every screen also needs loading, load error and no access.

| Screen | Add |
|---|---|
| **Workflow list** | Empty; draft only; switched off; has failed runs |
| **Builder** | New and empty; unsaved, saving, saved; **draft changed by someone else (412)**; old version, read-only; discard draft; no actions on this record type; step limit reached |
| **Check and publish** | Checking; errors; warnings only; ready; actions that will change; records already due; published. "Something changed" needs two versions: `version_changed` and `actions_changed` |
| **Ticket** | Running, waiting, finished, failed, stopped, unknown; several runs; retried. For staff, failed reads: "This workflow stopped because of an error. A tenant admin can see why." |
| **Run page** | Waiting until (with time zone); failed at a hidden step; held while the organisation is suspended; retry confirm, started, already retried; link to an AI run |
| **Board** | No open runs; no failed runs; capped count ("10,000+"); step not in the current version |

On narrow screens the builder opens in the outline. The run page is a list, not a drawing, so it needs no second accessible view.

### What would change my mind
- **B1:** a written rule for what Move does at a join.
- **B2:** a stored name I missed.
- **B3:** a reason code already returned for each case.
- **B4:** proof that every old failed run is closed before the screen ships.
- **B5:** a Security ruling that these hints are acceptable.

**Next for me:** the Stitch design, once the revision settles B1 to B5.

VERDICT: CHANGES
RESULT: DONE
