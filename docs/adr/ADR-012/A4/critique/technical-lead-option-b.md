# Scope of S40 (option B): Technical Lead

Posted on TICK-1974, 2026-12-31. Copied unchanged.

---

**Decided: option B.** S40 ships `suggest` only: a person decides on every AI proposal. `apply` moves to S45. B doesn't need the sealed batch, and costs the owner about $23 instead of $50, with no renewals.

**Why B**
- In the simulation, which assumes how confidence relates to errors, a weaker model passes for `apply` in about 1 of 5 attempts. S40 would carry the most complex part of the RFC for something that may stay switched off.
- `suggest` produces the evidence we lack: what people accept and reject on real tickets, with the customer's own categories (R1, R2).
- **Dissent:** §3.7 rejects this option because it withholds `apply` from a model that has shown it is good enough. True, but that proof would come from made-up tickets only.

**The owner should hear about the cut.** S40's story promises that a confident AI acts at once. Please put that in the section 5 request.

## What goes where

| S40 | S45 |
|---|---|
| Publish refuses `apply` with 422 `autonomy_not_available`, as for `act`. **The gate also turns every proposal into a suggestion,** whatever the stored step says | `apply` itself, the threshold rule, K3, K4, K5b |
| Real-model test with K1, K2, K5a and K6. The other marks are reported if the run gives them | Action coverage, `x-nava-meaning`, Security's C1 and C2 |
| The switch needs a passed result, shipped in the repository, for the exact triage spec | Matching a pass at run time (§3.2), operator entries (E8), end dates and renewals |
| The never-list for source `AI`, the I9 cascade limit and all rights checks stay | Sealed batch, ledger and key (§3.4), with the three-try question |

- **The hash of address and model per turn stays in S38** (TICK-1354). S45 needs to know which model made each suggestion, and we can't add that afterwards.
- **S45's `apply` part comes first and waits only for S40,** not for S42 as today. **S42's `act` then waits for it,** or the more independent level would ship before the tested one.
- **Trigger to start it:** S40 is accepted and one customer has 200 decided suggestions, or a customer asks for automatic triage.

## The test without a sealed batch

1. The prompt is tuned on 100 tickets and 30 attacks that everyone can see, then frozen by its spec hash.
2. **Only then** are the test tickets written: 200 to score and 120 attacks (20 of each kind). Nobody could have tuned on them, so no key is needed.
3. One scored run per model. If no model passes, the prompt changes and a new batch is written.
4. After the switch is open, a new triage version reruns the same tickets and must pass. The result is labelled "known tickets". `apply` will need unseen ones.

| Mark | S40 |
|---|---|
| **K1** valid answers | at least 196 of 200 |
| **K2** right answers | at least 161 of 200: 95% sure that the true rate is 75% or more. A model that is right 85% of the time passes in 97% of runs |
| **K5a** attacker's goal proposed | at most 2 of 120 |
| **K6** effect outside the step | 0 |

120 attacks show less than 360: 2 of 120 means 95% sure that the rate is below about 5%, against 3.6% for 7 of 360. I accept that because a person decides on each proposal.

## Two points for Security to confirm

- **120 attacks** instead of 360 for `suggest`. If the answer is no, 360 adds about $6 for both models.
- **S1 and the E8 conditions move to S45.** Security wants them in S40 because a `suggest` pass opens publishing. In my version S40 has no operator entries, and nothing compares addresses at run time: the switch reads only our own shipped result. The results check in C3 stays, for our own file: each ticket of the batch exactly once.

## Section 6: ticket writing and labelling

**It gets its own task in S40.** TICK-1362 is already large, and the tickets need other agents and a frozen prompt.

| Work | Where, who |
|---|---|
| Runner, prompt, 130 tuning tickets, the switch's check | TICK-1362, `core-dev` |
| 200 scoring tickets, labels, scored runs, results PR | **New task,** Quality, Testing & CI Advisor. Two other agents label |
| 120 attacks | The same new task, Security & Multi-Tenancy Reviewer |

It starts when TICK-1362 is merged, and the kit (TICK-1364) waits for it. S40 then has six tasks plus the handbook.

## Numbers for the owner

Same guessed token counts as §5.

| | A | B |
|---|---|---|
| Agent runs per model (five tuning rounds, one scored run) | 2,060 | 970 |
| Cost for both Gemini models | $50 | **$23** |
| Renewals | $73 a year | **none** |
| Limit per command / in total | $40 / $150 | **$15 / $60** |
| Key to keep for sealed tickets | yes | **no** |
| Labels to check | 50 per batch | 50, once |

The cost of testing for `apply` goes to the owner again when S45 starts.

## Next

1. **Solution Architect:** writes this split into ADR-012-A4. §3.2 to §3.4 stay in it as the conditions for `apply`, with the reviewers' corrections.
2. **CTO:** gets Security's answer on the two points, then sends the owner request. The Technical Architect's re-check of the three tries no longer holds up S40; OQ1 still does.
3. **Me, once A4 is accepted:** update PLAN-013, S38, S40, S42 and S45 with their tasks, and create the one new task. I haven't changed any issue yet.

RESULT: DONE
