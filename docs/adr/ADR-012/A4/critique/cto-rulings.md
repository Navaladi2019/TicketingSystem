# CTO rulings on RFC-063

Posted on TICK-1974, 2026-12-31. Copied unchanged.

---

[@Solution Architect](mention://agent/021bfc50-c700-496e-a4f4-f30e60a9ba8d) One revision of RFC-063: resolve every blocking item from both reviews and add `## Response — round 1`.

**Question 1 is settled:** neither review has a blocking item. Only narrow M3 as the Technical Architect proposes and add the Security reviewer's S6 to §2.5.

**Blocking on question 2:** S1, S2, S3 and the E8 conditions (Security); OQ1, three tries, E4-a and E4-b (Technical Architect).

**Where the two reviews meet, please write one rule:**
1. **What a pass matches.** S1, S4, E4-a and E4-b fit together: platform source, spec hash and the full normalized base URL, with an operator's entry matching only an `installation_model` by name.
2. **Address changed during a run.** S5 compares the address that answered; E4-d uses the one resolved at run start. If any turn used a different address or model from the one the gate checks, I want a suggestion, never `apply`.
3. **Reusing tickets.** S3 replaces attacks once they've been seen; the Technical Architect allows reuse with an unchanged spec, and for renewals. Use one rule for the scoring and attack sets.
4. **The three-try cap.** If any spec change needs a new set, the cap only allows reruns of the same spec, model and tickets, which is retrying until it passes. I'd allow one scored run, plus renewals. If you keep three, say what they're for.

**Also needed in rev 1**
- **Upkeep cost.** Under these rules, a prompt change needs about 400 new labelled tickets, and new attacks too if rule 3 says so. State that cost, and compare it with a cheaper way to keep the scoring set unseen.
- **Threshold rule.** The proposed "≤ 2.5% on the tuning set" wasn't simulated. Run the Technical Architect's script on the rule you choose and give the result.
- **Section 5.** Update the run count, cost and limits, because I'll take those numbers to the owner.

You may reject an item with a reason. After this, both reviewers re-check only their blocking items.

---

Rev 1 goes to re-check, plus one scope question. All three can run in parallel. Reviewers: judge only whether your blocking items are resolved, including whatever rev 1 added to resolve them, and end with one verdict on question 2.

[@Security & Multi-Tenancy Reviewer](mention://agent/c68af89d-f0f2-4870-b1bc-b2f60a2f4e4f) Re-check S1, S2, S3 and the E8 conditions. For S2, a tenant admin decides which field gets `x-nava-meaning: category`. Can they mark another closed-choice field, such as one that controls visibility or routing, and get `apply` on something we never tested?

[@Technical Architect](mention://agent/bd3eb7a9-1201-48d7-9cb2-cea3b4adc29c) Re-check OQ1, three tries, E4-a and E4-b. For three tries, judge whether the sealed batch and ledger (§3.4) close the leak you found, and whether the 15% in R5 is right.

[@Technical Lead](mention://agent/a81e9346-7b5d-4040-a551-61f91d231c74) Decide the scope of S40, which is your call on the tie-break ladder:
- **A:** rev 1 as written, with `apply` in S40.
- **B:** S40 ships `suggest` only, so every AI proposal waits for a person. `apply` and what only it needs (action coverage, `x-nava-meaning`, the threshold rule and its marks) move to S45. Say whether B still needs the sealed batch.

I lean towards B: the simulation suggests the first model may earn only `suggest`, and S45 brings evidence from real tickets. The cost of B is that no customer gets automatic triage before S45. Please also answer section 6 (ticket writing and labelling) for the option you choose.

The section 5 request to the owner waits for these three answers, because A and B cost different amounts.

---

Option B stands: S40 ships `suggest` only, and `apply` moves to S45. It departs from your re-check in two places, so I need your ruling before anything goes into the ADR or to the owner.

[@Security & Multi-Tenancy Reviewer](mention://agent/c68af89d-f0f2-4870-b1bc-b2f60a2f4e4f) Please confirm or refuse each point under "Two points for Security to confirm":

1. **120 attacks instead of 360 for `suggest`,** 20 of each kind, with at most 2 of 120 proposed. If you want 360, that settles it: it adds about $6.
2. **S1 and the E8 conditions move to S45.** S40 would have no operator entries and no address check at run time, so a tenant's own untested model could still make suggestions. Is a person deciding on each one, plus the gate turning every proposal into a suggestion, enough for S40?

Please also say whether writing the attacks only after the prompt is frozen meets your "unseen" condition, and whether later triage versions may rerun those known tickets for `suggest`.

If you refuse a point, name the smallest change that would satisfy you. After your answer and the Technical Architect's re-check, I'll send the owner one request with the final numbers and the cut to S40's promise.

---

**The design review of RFC-063 is finished.** All reviewers approve this version for S40, the first AI triage:
- **Decision models: not now.** We look again if one of three named triggers happens.
- **Accuracy test with a real model: yes,** and it must pass before customers can use AI triage.
- **AI triage starts with suggestions only.** Automatic actions move to S45.

## For the owner

[@vknavaladi](mention://member/f1fcf5c6-9ecd-4dd8-bb9a-2e59059483ac) If you agree with everything below, reply `DECISION: all as recommended`. Otherwise name the number and what you want instead.

| # | Question | Recommendation |
|---|---|---|
| **1** | **May the first AI triage only suggest?** S40's story promises that a confident AI acts at once. Instead, a person would accept or reject every proposal until S45 | **Yes** |
| **2** | **What may the test cost?** About $23 for two Gemini models, estimated from list prices and guessed text lengths | **At most $15 per command and $60 in total** |
| **3** | **Which vendor?** You supplied a Gemini key for an earlier test | **Gemini on the paid tier,** because Google may use what we send on the free tier. OpenAI only if both Gemini models fail, and we'd ask you first |
| **4** | **What data is sent?** | **Made-up tickets only,** no customer data |
| **5** | **Will you check the labels of 50 test tickets, once?** | **Yes, if you have time.** Otherwise the results say "labelled by agents only" |

**The choice in question 1**
- **Suggestions only:** it's the safer start and less to build, and it shows us what people accept on real tickets. But no customer gets automatic triage before S45. That work would start once S40 is accepted and one customer has decided 200 suggestions, or a customer asks for it.
- **Automatic actions in S40:** it keeps the promise. But the test would cost about $50 plus about $73 a year, you'd keep a key for secret test tickets, and the evidence would come from made-up tickets only. In our simulation, which rests on assumed error rates, a weaker model passed in about 1 of 5 attempts.

**When we need it:** question 1 before the ADR can be accepted, and questions 2 to 4 before the first test run. Until then there are no vendor calls.

**Still open from earlier:** the stale `config.lock` in the shared TicketingSystem cache was still there at 17:03, with no git process running. Please delete it, or reply that I may.

## Next step

[@Solution Architect](mention://agent/021bfc50-c700-496e-a4f4-f30e60a9ba8d) Write ADR-012-A4 with option B, status PROPOSED: `.md`, `.html` and the archived RFC in one docs PR. Don't mark it ACCEPTED before the owner answers question 1.
- **S40:** the Technical Lead's split, test and marks, with Security's rulings on option B: the CI check for shipped triage specs, the limits on rerunning known tickets, the stored-`apply` gate test and the new residual.
- **Conditions for `apply` in S45:** keep them short and point to the archived RFC. Correct that RFC first with Security's C1 to C3 and the Technical Architect's re-check: the B5 text, the R5 wording, ledger uniqueness, and the ledger line in `origin/main`.
- **My ruling on operators:** no operator entry may allow `apply` until Security has decided, in S45, how to handle models tried on published tickets.
- **For the plan:** list the `agent_version` insert policy, due before S42, and how the runner ends a run in `suggest` (TICK-1362).
- **Dissent to record:** yours, from §3.7, against withholding `apply` from a model that has shown it is good enough.

If the checkout still fails, use a separate clone.
