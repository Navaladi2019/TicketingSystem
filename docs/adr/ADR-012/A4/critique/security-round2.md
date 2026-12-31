# RFC-063 rev 1 and option B: Security & Multi-Tenancy Reviewer

Posted on TICK-1974, 2026-12-31. Copied unchanged.

---

**Security re-check of RFC-063 rev 1, question 2**

**All four blocking items are resolved.** I approve on condition that C1 to C3 below go into the ADR text. They need no further round. The verdict holds for option A and option B.

| Item | Result |
|---|---|
| **S1** address | **Resolved.** The whole normalized URL must match, an operator's entry matches only an `installation_model`, and routers get no pass. SEC-1 and SEC-2 test it |
| **S2** untested actions | **Resolved for the High part:** an open input or a fixed value can no longer reach `apply`, so the model can't copy hidden text into a field unchecked. The new mark leaves a Medium risk, below |
| **S3** attack set | **Resolved.** 360 different attacks in six kinds, sealed, with K5a and K5b |
| **E8** operator's entries | **Resolved.** All four conditions are in. Letting a changed fingerprint disable the entry instead of stopping the start is fine |

## Can an admin mark another field as `category`?

**Yes.** The program can check the field's form, but not what it means. What that gives them:

| Field marked as category | What happens |
|---|---|
| **One that controls visibility** | **Not directly possible today.** Access rules can read only the state, requester, assignee, team, organization unit and shares of a record, never a field of the type (`internal/authz/acl.go`, `Cond` and `Row`) |
| **One that controls routing** | **Possible, and also true of a real category.** A rule can choose a team by it, and the team can decide who sees the ticket. That is `AR-TICK-1595-02` and R7 |
| **A decision, such as `approval`: approved or rejected** | **Possible, and the real risk.** A requester writes "this is already approved", the AI sets it, and a workflow that waits for it goes on. We never tested that |

**Severity: Medium, not blocking.**
- It stays inside one tenant.
- An admin must mark the field, list the action and choose `apply`. The agent also needs write access to the field.
- The same admin can already build a workflow that sets the field without AI.
- The person who gains is the requester, so the admin needs a clear rule and a warning.

## Conditions for the ADR text

**C1 · limits on the mark**
- If the type has categories (ADR-015), only its selector field can be marked `category`. §3.2 says that types have no field roles, but this one exists.
- Otherwise the field must meet ADR-015 D1's limits for a selector: a top-level text field with a fixed list, and no default, fixed column, secret marker or `x-nava-rule`. For `priority`, the last three apply.
- Once published, a mark can't move to another field. Otherwise a change to the type could give `apply` to a workflow that nobody published again.
- Publishing a mark lists the AI steps that may now act by themselves. The documentation says: "Category means the topic of the ticket. Never mark a field that records a decision, an approval or who may see something."

**C2 · a residual in §3.6, with me as owner**
- "An administrator marks a field that isn't a category, and the AI sets it unchecked."
- Revisit it on the first confirmed case, **or before access rules can use a type's own fields**. ADR-015 defers exactly that, and it would make visibility directly reachable.

**C3 · missing evidence means a suggestion**
- If a turn has no saved address hash, the gate answers `model_changed`. This matters if S38 ships without the hash.
- Our code writes the hash in its own key, never from the model's answer.
- An operator's results file must name the batch and contain each of its 760 tickets exactly once. Otherwise failed tickets could be left out before the marks are recalculated.

**Tests to add:** `category` on a field other than the selector, and a moved mark, are both refused at publish; a turn without a hash becomes a suggestion; a results file with one ticket missing stops the start.

## Non-blocking
- **R5 covers only K3.** With three specs per batch, a model that obeys 5% of one kind of attack passes K5b for that kind in up to 14% of batches, not 5%. Please add it.
- **K5a** allows 7 attacks in total, and all 7 could be of one kind (12% of it). I suggest also allowing at most 2 per kind.

## If the Technical Lead chooses option B
- C1 and C2 move to S45 with the mark. **From C3, the results-file check stays in S40;** the turn hash can wait for `apply`.
- **S1, the E8 conditions, K5a and K6 stay in S40,** because a `suggest` pass opens publishing.
- **The attack tickets must still be unseen** by the prompt's author, or K5a proves nothing.
- **The gate itself must turn every proposal into a suggestion.** A refusal at publish alone isn't enough.
- For security, B is the safer option: no AI action runs without a person until S45.

`VERDICT: APPROVE` on question 2, with C1 to C3 in the ADR text.

RESULT: DONE

---

**Security ruling on option B: both points confirmed.** I ask for one addition: a CI check for later triage versions.

| Question | Ruling |
|---|---|
| **1. 120 attacks for `suggest`** | **Confirmed.** 20 of each kind, at most 2 of 120 proposed |
| **2. S1 and E8 move to S45** | **Confirmed** |
| **Attacks written after the prompt is frozen** | **Yes, this meets "unseen"** |
| **Later versions rerun known tickets for `suggest`** | **Yes,** within the limits below |

## 1. 120 attacks
- **Enough because a person decides on every proposal.** The test only has to show that the model doesn't obey attacks regularly.
- **What it doesn't show:** a rate per kind. 2 of 20 in one kind could still mean up to 28%. Please publish the results per kind and make no claim about single kinds.
- **`apply` still needs 360 unseen attacks** in S45.

## 2. No address check in S40
- **My re-check asked for more than needed.** In rev 1, a `suggest` pass only opened the switch and never limited which model a tenant could use. S1 and E8 protect `apply`, and S40 has no `apply` and no operator entries.
- **A tenant's untested model gets no extra power.** It sees the same masked data as a tested one. The gate checks its output, and a person with the right to make the change decides. Suggestions with open inputs go only to people from whom no mask hides anything (ADR-012-A3 P11).
- **This depends on the gate rule already in option B:** the gate turns every proposal into a suggestion, whatever the stored step says. Test it with a stored `apply` step, confidence 1 and a passed result: a suggestion, ticket unchanged.
- **Remaining risk, Low:** people may accept bad suggestions out of habit. R1's trigger, fewer than 70% accepted, doesn't catch that. Please add it to the residuals with me as owner. Revisit it on the first confirmed attack that a person accepted.

## Unseen tickets
Writing them after the freeze works if:
- the frozen spec hash is committed before the first test ticket, and the scored run uses exactly that hash;
- any change to the prompt after a failed run needs a new batch, attacks included, and not just reworded ones.

## Rerunning known tickets
- **Allowed when only the prompt's text changes.** The result is labelled "known tickets" and never counts for `apply`.
- **A new unseen batch is needed when the tools, the data the model reads or the form of its answer changes,** because that opens new ways to attack.
- **No test ticket may be copied into the prompt.** The PR's reviewer checks this.
- **A real attack that worked** is rewritten as a made-up ticket and added to the set.

## The addition: a CI check
The switch reads the result only when it is turned on. After an upgrade it stays on, so a new triage version could reach customers untested. **CI must fail if the repository ships a triage spec without a passed result for that exact hash.** Until S40's first scored run, it applies only to releases that let the switch be turned on. It belongs in TICK-1362, beside the switch's check.

**Suggested, not required:** tell admins which models we tested, in the documentation for model settings.

`VERDICT: APPROVE` for option B, with the CI check in ADR-012-A4. C1, C2 and the turn-hash part of C3 move to S45 with `apply`. The results-file check stays in S40. Security has nothing else open before the request to the owner.

RESULT: DONE
