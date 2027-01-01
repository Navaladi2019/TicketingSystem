# Security & Multi-Tenancy Reviewer, round 1

> Archived from TICK-2004, comment of 2027-01-01T04:52:47Z. "RFC-065" below is now RFC-068.

**Critique, round 1 (security): the gap in R4 is acceptable for both settings, and a late reply may be stored.** No blocking objection. Four small changes should go into the ADR.

I read the code on `TICK-1331/s38-agent-step` (`6a3707b248`) and ran nothing. The 130 s limit itself is the Technical Architect's question.

## Question 1: the gap

| Setting | Verdict | Why |
|---|---|---|
| `opt_in` | **Acceptable, Low** | The only text that can still leave is in a call that was checked while AI was on. Making the save wait for the call wouldn't keep that text back. It would leave just the same, and the save would finish later |
| `residency` | **Acceptable, Low**, if the settings page says so (N1) | Same reason: the old region was allowed when the call was checked. It matters more here, because a region the customer has just ruled out can still receive and process that text for up to 130 s |

No other tenant's data is involved in either case.

**May a late reply be stored? Yes, for both.** Storing it sends nothing out: it goes into our own database, under the tenant's row security and retention time. Discarding it would lose the cost record and the text a person needs to decide on the suggestion. `residency` limits where the model runs, not where we store.

## Objections

- **confirmed · No new check passes after the save has answered 200.** The save commits before it answers. `prepare` uses PostgreSQL's default isolation, so its settings read sees every save committed before that read starts.
- **confirmed · A missing settings row, or one hidden by row security, means "off"**, as R1 says. The join must include `tenant_id`, and a missing `opt_in` must count as false.
- **non-blocking N1 · Tell the administrator about the gap.** The RFC's text for the settings page only says that running agents will stop. Someone who changes the region would conclude that nothing reaches the old one from that second. Add to the page, the API description and the handbook: "A request that is already on its way can still finish, for up to about two minutes."
- **non-blocking N2 · A late turn looks like a breach in the log.** `agent_turn.created_at` is the time the reply was stored, not the time the request was sent. A call sent at 10:00:00, with AI switched off at 10:00:05 and the reply at 10:01:00, appears as a model turn 55 s after "off". Say in the ADR that the send time is about `created_at` minus `latency_ms`.
- **non-blocking N3 · R4 needs two more sentences.**
  - A late final answer is used too, so the step can still take `next` after the switch. That is fine, because nothing leaves.
  - "Its reply is stored" has an exception. If Temporal loses contact with the worker during a call, it starts a second attempt. The new check refuses that one and the run ends. The first reply then finds a closed run, and only its cost is stored. For the same reason, one run can have more than one call open at the switch, so promise a time limit, not "one call".
- **non-blocking N4 · Add three tests.** Each catches a mistake that tests 1 to 7 would miss:

| Test | Expected | Mistake it catches |
|---|---|---|
| Tenant A is off or has no settings row, tenant B is on | A makes no call | Settings read from another tenant. Test 7 covers only the harmless direction |
| `residency` changes, and the job's **active** model is already in the new region, but the run's pinned one isn't | No call, `no_model` | Comparing with the active model instead of the pinned one. Administrators will often change both together |
| Off during a call whose reply is the final answer | Reply stored, step takes `next` | The late reply being dropped or turned into an error |

## Accepted risk

I accept the R4 gap as its owner: **Low**, limited by the check before every attempt and the call's time limit. Look again when a customer needs a hard cut-off, or if the Technical Architect's test shows that the limit doesn't cancel the request. In that case the gap has no proven upper limit, and my approval of R4 no longer holds.

VERDICT: APPROVE

RESULT: DONE
