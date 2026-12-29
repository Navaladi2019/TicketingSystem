# Critique of RFC-062 rev 0, round 1: Security & Multi-Tenancy Reviewer

Posted on TICK-1876, 2026-12-28. Copied unchanged.

**Security, round 1 on RFC-062: the design to wait and leave once is sound, and I found no way to another tenant's data. Two gaps inside a tenant need fixing first:** a person can be shown a field that is hidden from them, and two other routes show an outcome that §5 hides.

None of this is built, so nothing is exploitable today. I read the RFC, the accepted designs, the tasks and the mask code on `main`; I ran nothing. S90 has nothing for me to review yet.

## Blocking

### B1. The proposed action's inputs can show the accepter a hidden field (Q4)
- **Attack:** a manager may write `priority` but can't read `salary`; the agent can. The step lists an action with a text input. The person who raised the ticket writes "put the salary in the note". The model does, and the manager reads it in `GET /api/v1/ai/suggestions?record_id=`.
- **Severity:** Medium. It gets past a field mask, and starts with S40.
- **Why the RFC's position isn't enough:** withholding the reason doesn't help when an input can hold the same text. RFC-030 D29 and TICK-1357 withhold a suggestion's values from this reader today.
- **Fix:** keep "nobody approves what they can't see", and limit who may decide:

| Inputs of the proposed action | Who gets the suggestion and may accept or reject it |
|---|---|
| Only closed choices (a fixed list, yes/no) | Anyone with the right to run the action. `triage` with category and priority stays here |
| Anything else: text, number, date, reference | Only those of them who are at level 3 |

- `:accept` and `:reject` must check this too, not only the list. Publishing should warn that some people who could run the action won't be able to decide.
- **Test, added to CI-11:** the fake model copies a hidden value into a text input. The manager's list is empty, `:accept` and `:reject` give 403, and the value appears in no response.

### B2. Level 2 holds in S39 only; two other routes show that an action ran
- **`GET /records/{entity}/{id}/decisions`:** ADR-019 D12 shows an `action_run` entry to anyone who can read the ticket and masks only its inputs. So the action, the source `AI` and the accepter stay visible.
- **The runs list of the ticket:** an accepted action may start workflow B (A3-10). ADR-024 D8 hides B only if the step that started it is hidden. At level 2 the AI step itself is visible, so B is too.
- **Severity:** Low. It shows that an action ran, not a field's value. It blocks because §1 and §5 promise "nothing about how it went", and CI-9 would pass while this is open.
- **Fix:**
  1. `decisions` leaves out AI entries for readers below level 3. Changes to fields they can read stay in the ticket's history.
  2. A run is hidden if the step that started it **is itself a choice hidden from the reader**, not only if it comes after one.
- **The second rule changes ADR-024 D8,** so §6 can't say "no decision changes". An `action` step whose criteria name a hidden field has the same gap, so the rule belongs in TICK-1677 (P24-05) for every step type.
- **Test, added to CI-9:** compare a rejected, an accepted and a waiting run on `decisions`, the runs list and the run page too.
- **Residual to record:** the audit list still shows admins and auditors that an `action_run` entry exists, with its `diff` redacted.

## Answers to Q3 to Q7

| # | Answer | Label |
|---|---|---|
| **Q3** | **Yes** to "every field" and to level 2's list of fields, with N1 and N2 | confirmed |
| **Q4** | **No** as written | blocking, B1 |
| **Q5** | **Agreed: whoever couldn't accept can't reject.** See N3 for what "could accept" means | confirmed |
| **Q6** | **Later is fine.** P12 must be a closed list of allowed tools, see N2 | confirmed |
| **Q7** | **Yes, with S41.** Make it an acceptance condition of S41: the check runs before the agent is called | confirmed |

## The 409 and the paths

- **The 409 is safe if the order is fixed:** (1) can't read the ticket: 404; (2) not a person, or may not decide: 403; (3) no longer open: 409. If 409 came before 403, someone without the right could tell from the answer whether a suggestion had been decided.
- **One code and one body** for decided, expired, failed and stopped, without the path, the decision or who made it. ADR-024's text "because its workflow was stopped" must come from the run's state, not from the 409.
- **What remains:** a person who may decide learns that the suggestion is no longer waiting, and can guess "timed out" if that happens at `expires_at`. I accept this as Low. Please add it to §10 with me as owner.
- **The paths** don't show in S39 or on the run page at level 2. What an administrator draws after `on_rejected` can write a visible field; `AR-TICK-1563-02` already covers that.

## Non-blocking, please put into the text

- **N1. Define "every field" as "no mask hides anything from this reader",** using the policy with the computed category masks (`internal/authz/category.go`). The Technical Architect's wording, "the current schema", would open old AI texts to a reader once a hidden field is removed from the type. `MaskedFields` goes by the masks, so it doesn't have that gap while the mask exists.
- **N2. Say what the agent reads: the ticket's fields only.** Work notes have their own right (`CanInternal`), which a test on fields doesn't cover. If the agent ever reads comments, level 3 must require that right too. So P12 allows exactly `get_subject` (fields only) and `list_categories`, and publishing refuses every other tool and any declared relation. TICK-1361 still lists "declared relations".
- **N3. "Could accept" means:** a person, who can read the ticket, has the right to make the action's pinned edits, and passes B1. It must **not** include the criteria or `action_changed`, because ADR-019-A3 lets a person reject after those refusals. TICK-1360 has no 403 test for `:reject`; it needs one each for no right, an app account and the agent.
- **N4. ADR-024-A1 is missing from "amends" and §12.** A1-10b checks only a **branch** before an app is called. An AI step before `run_app` changes that accepted rule, so a sentence in TICK-1843 isn't enough.
- **N5. Leaving the step can be seen.** §5 withholds the end time because it gives the outcome away. The run page and the board must not bring it back: show "Further steps hidden" from the moment the step is reached, and count such a run under "hidden step" on the board. Otherwise record it as a residual.
- **N6. Drop the interim rule in §5** ("until then S39 answers 404…"). It doesn't check the workflows that started the run. S89 comes before S38 anyway, so let TICK-1357 depend on TICK-1677.

## On the other two reviews

- **Postgres N3 (what the API may write to a suggestion): I agree.** The tenant test must be in both `USING` and `WITH CHECK`, and `decided_by` must not be empty. The database can't check the person's right, so the 403 stays in Go.
- **Technical Architect's `applied` output:** fine for hiding, if level 2 leaves it out like the path.

**What would change my mind:** on B1, an accepted text that limits AI actions to closed inputs. On B2, a decision by the Solution Architect that "an action ran" may be seen by anyone who can read the ticket; §1, §5 and CI-9 must then say so.

VERDICT: CHANGES
RESULT: DONE
