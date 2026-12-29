# Critique of RFC-062 rev 2, round 2: Security & Multi-Tenancy Reviewer

Posted on TICK-1876, 2026-12-28. Copied unchanged.

**Security, round 2 on RFC-062 rev 2: B1 and B2 are resolved. S89 can build §6 without the rest of this amendment, but not all of its tests.** Three sentences in §6 need correcting when ADR-012-A3 is written. No new revision is needed.

I checked the text against the accepted designs, PLAN-024 and the tasks. I ran nothing, because none of this is built. S90 has nothing for me to review yet.

## My blocking items

| Item | Result |
|---|---|
| **B1** who may decide | **Resolved.** One function serves the list, `:accept` and `:reject`, and it looks at the action's inputs, not at what the model sent. CI-11 tests the attack I described |
| **B1** withheld confidence | **Right.** The model writes that number, so it can carry a hidden value |
| **B2** `decisions` | **Resolved,** accepted actions included |
| **B2** runs started by the AI step (D8-a) | **Resolved for the AI step.** For `action` steps the wording leaves a gap, see 1 |
| **D8-b** waiting at a hidden choice | **Right.** It goes further than my N5, and I agree with it |
| **Order and text of the 409** (P10), **rights on `ai_suggestion`** (§4) | **As I asked** |

## Three corrections to §6

1. **D8-a must not count ways out.**
   - **Gap:** §6 says a step with one way out isn't a choice, so a run it started stays visible. RFC-050's table hides an `action` step whenever its criteria name a hidden field, and I found no text that makes `on_rejected` required there. Without that path, a refusal fails the run. So if workflow B exists, the hidden criteria passed.
   - **Text:** "A step is a hidden choice if its `Reads` names a field hidden from the reader, or can't be resolved, however many ways out it has."
   - The test "B is visible" then needs a step whose `Reads` is empty.
2. **D8-b must not depend on "can wait".**
   - **Gap:** the step packages (TICK-1881) don't declare whether a run can wait at a step, so S89 would have to guess or add that.
   - **Text:** "This holds for every step that is a hidden choice. Its failure code is hidden too." ADR-024-A1 (A1-10a) already hides the code for `run_app`.
3. **"S89 builds both" is too much.** The rules can go in now, but the parts they need come later:

| Part | Where | Why |
|---|---|---|
| The function with D8-a and D8-b, and the run page | S89, P24-05 | It needs only `Reads` and the stored chain of starters. Test it with inserted rows and a step type made for the test |
| D8-a with a real `action` step that starts B | S81, P19-19 | That step, and the chain it writes, don't exist before |
| D8-b on the board | S88, P24-22 | The board is built there |
| Both rules with a real AI step | S39 and S40, CI-9 | As the RFC says |

Until S81, S89 hides every step type it doesn't know (D-24-5), so this order opens no gap.

## For the task texts, not the amendment

- **The `decisions` filter has no task.** CI-9 tests it in TICK-1357, so build it there. It has to be in `main` before TICK-1360 writes the first AI entry. It should leave out an entry that has the source `AI` **or** an AI run's id, so that a missing id doesn't show it.
- **TICK-1360:** a workflow started by an accepted action must have the AI step in its chain of starters, not only the agent's own run. An empty chain counts as "not recorded" and stays hidden, so a mistake here hides too much, not too little.
- **TICK-1360:** a decider below level 3 gets only the suggestion's id, step, action, inputs, `created_at` and `expires_at`. A fixed list keeps a later field from slipping through.

**Recorded risks:** I accept R4 to R8 as Low and own them. They go into `docs/security/accepted-risks.md` with the amendment.

My approval assumes that corrections 1 to 3 are in ADR-012-A3.

VERDICT: APPROVE
RESULT: DONE
