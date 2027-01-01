# Technical Architect, round 1 (TICK-1357, 2027-01-01, PR #1683)

**Critique of ADR-012-E10 ([PR #1683](https://github.com/Navaladi2019/TicketingSystem/pull/1683), `e1495cd3f8`): one blocking finding, which a one-clause change in E10-3 fixes.** The order of checks gives a 403 to people who aren't deciders, in a retried run, even though the AI run view hides that run from them under the accepted E9-1. **The publish warning can know that a field is hidden from somebody, but not from whom.** That is enough for a warning, but E10 should say what the warning can't see. Everything else holds.

Checked against `ae2926c698` (`internal/workflow/visibility`, `internal/workflowdefs/check.go`) and the texts of A3, E9 and E10. The suggestions API isn't built, so everything here is from the design and the source.

## Findings

| # | Mechanism | Verdict | Evidence | Known / Inferred |
|---|---|---|---|---|
| 1 | E10-3: 404 before 403 and 409 | **blocking** (text), fix in A | See "The order of answers" | Known (texts of E9-1, E10-2, E10-3) |
| 2 | E10-1: judged from the copies on `agent_run`; an empty copy means nobody decides | **confirmed sound** | The same inputs as the run view. `Of` sets `RunHidden` for an unrecorded chain (`visibility.go:70-72`), and `judge` hides everything for a nil version (`:104-106`) | Known (source) |
| 3 | E10-4: publish uses `OfDefinition` with `MaskOfAnyone` | **confirmed sound** for "hidden from somebody", **non-blocking** for what it can't see (B) | See "Can the publish warning know from whom a field is hidden?" | Known (source) |
| 4 | E10-5: counts, badges and notifications use the list's function | **confirmed sound** as a rule. TICK-1360 must test it (C) | A count taken after the filter shows nothing. E10-T1 only tests the list today | Inferred |
| 5 | "Writes nothing" on the 404 | **non-blocking** (C) | ADR-019-E3 E3-4 writes a `not_run` entry for refused *actions*. The accept path must write no audit entry, outbox row or signal before the step-2 check. The stored reply under an `Idempotency-Key` is harmless: it holds only the same 404 | Inferred (the handler isn't built) |

## The order of answers (E10-3)

E10-2 makes one exception to E9-1, and only for **deciders**. But E10-3 checks only `StepHidden` and `RunHidden` at step 2, and E9-1's test ("a retry, and `AnyHiddenChoice`") isn't in it. Take a retried run whose AI step isn't a hidden step, and a person who can read the ticket and has a hidden field, but **doesn't have the right to make the change**:

| Call | Answer by E10-3 | What E9-1 (ACCEPTED) says about this run, for this person |
|---|---|---|
| `GET /ai/runs/{id}` | 404 | Level 1 |
| `POST /ai/suggestions/{id}:accept` | **403**: passes steps 1 and 2, fails step 3 | — |
| The same for a closed suggestion | **403** (step 3 comes before 409) | — |

So the 403 tells that the retried run reached the AI step. That is exactly the bit that E9-1 hides. E10-R1 accepts this bit for deciders, who need it in order to decide. For a non-decider, nothing is gained by it, and the group it reaches is everyone who can read the ticket. The ids are UUIDs, so somebody has to learn the id first. But an id can reach a person in other ways than the list, for example in a link, a notification they once got, or a log. The cost is one clause:

**A. E10-3, step 3, proposed text:**
> 3. Not a decider for another reason: **403 only if the AI run would be at level 2 or 3 for this person in the AI run view (E9-1 included, without the check of `ai.runs.read`); otherwise 404.** E10-2 lets a decider through; it gives nobody else a 403.

Add to E10-T2: "a person with a hidden field and without the right to the change, in a retried run whose AI step isn't hidden: 404, the same body as for an unknown id, also for a closed suggestion".

Steps 1, 2, 4 and 5 are in the right order. 409 comes after 403, so only deciders learn that a suggestion is closed, and they can see that anyway, because it drops out of their list.

## Can the publish warning know from whom a field is hidden?

**Known (source):** it can't know who. It can know that a field is hidden from somebody, which is what the warning needs.

- `MaskOfAnyone` hides a field if any entry in `pol.Masks` names it (`internal/workflow/visibility/mask.go:42-54`). The caller adds the computed category masks first, as the existing draft check does (`internal/workflowdefs/check.go:533-543`). So "hidden from somebody" is decided from the type's policy, without looking at any person.
- **It doesn't know whether that somebody can decide.** Who may decide depends on the people and their rights, not on the definition. So the warning can't tell apart "a few deciders lose the suggestion" from "nobody can decide, so it always times out". "May find few deciders" is the right wording for that. The check must not claim more.
- **What it can't see at all** (B):
  1. **Masks added after publishing.** The check runs at publish only. A mask added later changes who decides without any warning. E10-1 still hides correctly, because it judges at read time.
  2. **A workflow started by a hidden step of another workflow** (`RunHidden` through the chain, one of E10-T1's cases). Any other workflow's write can start this one, so it isn't known at publish.
  3. **Outside users.** `MaskOf` hides everything that isn't on their list (`mask.go:32-34`). `MaskOfAnyone` doesn't model that list. This matters only if an outside user can ever be a decider, which A3's rights don't allow today.
- **Side effect, correct but worth a sentence:** an AI step reads every field. With any mask on the type, every step behind an earlier AI step counts as hidden. So a second AI step behind a first one is always warned about once the type has a mask. That is right, because it is hidden from every reader with a mask.

**B. E10-4, add:**
> The warning is decided from the type's masks when the workflow is published. It doesn't name people, can't tell whether anyone is left to decide, and doesn't cover a start by another workflow's hidden step or a mask added later. E10-1 decides at read time and covers all of these.

## Smaller points for TICK-1360's tests (C)
- E10-T1: also assert that no audit entry, no signal and no `outbox` row is written, and that the count or badge of waiting suggestions doesn't include the suggestion (E10-5).
- E10-T4: include a row with only `is_retry` NULL, so that the empty-copy check covers the new column and not only the version and the chain.

## Confirmed sound
E10-1 (same function and copies as the run view; an empty copy means nobody decides), E10-2's reasoning (without it, nobody with a hidden field could decide in any retried run, because the AI step reads every field), E10-5 as a rule, and the rejected options.

**Not run:** nothing needed a spike. Each point above can be settled from the source or the texts. The API doesn't exist yet.

VERDICT: CHANGES REQUESTED (A is blocking; B and C are text and tests. I don't need a second round if A goes in as written)
