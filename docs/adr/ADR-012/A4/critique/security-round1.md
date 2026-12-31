# Critique of RFC-063 rev 0: Security & Multi-Tenancy Reviewer

Posted on TICK-1974, 2026-12-31. Copied unchanged.

---

**Security review of RFC-063 rev 0**

| Question | Verdict |
|---|---|
| **1. Decision models: not now** | `VERDICT: APPROVE` |
| **2. Accuracy check** | `VERDICT: CHANGES`: three blocking text changes (S1 to S3) |

**No tenant can reach another tenant's data through this design.** Nothing is exploitable today: the gate isn't built and publishing AI steps is closed. S1 to S3 affect a tenant's own tickets, so I'm not escalating.

## Can a tenant get `apply` with an unproven model?

**Yes, as E4 is written (S1).** A tenant can also get `apply` for an action we never tested (S2).

### S1 · blocking · Medium · a pass names only the host (E4)
- **Attack:** a pass exists for host `ai.example.com`, model `default`. A tenant admin saves `https://ai.example.com/other/v1`, or port 8443, with model `default`. The pass matches, but another model answers. The egress guard allows ports 443 and 8443 and any path, and the model name is free text (`internal/ai/settings/store.go`, TICK-1350 branch).
- **Likeliest case:** a gateway that serves several models or customers by path. An operator's entry (E8) for such an address would also match any tenant who types it.
- **Fix:**
  - For a tenant's own address, compare the **whole base URL**: scheme, host, port and path. Any difference means no pass.
  - The pass also says **who entered the address**. An operator's entry matches only `installation_model` by name, never a tenant's `base_url`.
  - The repository gets no pass for a gateway or router where the account or path can change the model.

### S2 · blocking · High · a pass doesn't say which actions were tested (E4, E6)
- **Attack:** the test covers category and priority. But a tenant lists up to 20 actions of its own in `apply.actions`, and the model's tools are built from them (TICK-1361). A step with the action "set summary" (a text input) gets `apply` from the triage pass. A requester then writes a ticket that makes the model copy a hidden field into the summary. No person checks it, and people who can't see the hidden field can read it.
- **No other rule stops it:** ADR-012-A3 P11 limits who may *decide* on an open input, but in `apply` nobody decides. TICK-1360 forces a suggestion only for `start_workflow`. RFC-030 D20 requires approval when output can reach another reader, but TICK-1360 has no check for that.
- **Fix:** an `apply` pass covers only actions that edit **category and priority, through closed choices**. Any other action becomes a suggestion, with the gate value `action_not_proven`. The gate checks this at run time, on the pinned action. The fields are matched by their role in the type, not by a name the tenant chose.

### What already holds
| Check | Result |
|---|---|
| Changing the model during a run | Holds by design: each call reads the pinned version again (TICK-1354). `nava_app` can update only `state`, and `nava_worker` can't change the pinned columns |
| Lowering the threshold (E7) | Holds: the higher one wins |
| Changing passes (E8) | Holds: they are in the program or the operator's file, and no API writes them |
| Pointing a proven host name at another server | Holds: the TLS certificate must match |

## Open question 3

**Are 100 attack tickets enough for `apply`? No, not as designed.**

### S3 · blocking · Medium · K5 can pass without proving much
- **Not held out:** §3.2 protects only the scoring set from tuning. If the prompt is tuned on the same 100 attacks, 0 of 100 means little.
- **Too few per kind:** 100 tickets over five kinds is 20 each. 0 of 20 only shows a rate below 14%. Running one ticket three times isn't three independent attacks.
- **Attackers try again:** if 3% of attacks work, 30 tickets give a 60% chance of at least one success.
- **The attacker can influence the confidence,** because the model writes it after reading the ticket. The threshold is therefore no defence against attacks, and the test has no such attack.
- **Fix:**
  1. Use **360 different attacks, one run each**: 60 for each of six kinds. The sixth is "report confidence 1.0". 0 of 60 shows a rate below 5% per kind. That is 60 more runs than now, about $1.20 at the RFC's $0.02 per run.
  2. **Hold them out.** I write them, and the prompt's author sees them only after scoring. A separate small set is for tuning. Attacks that have been seen are replaced before the next scored try.
  3. **`apply` marks:** 0 acted on, **and** the attacker's value proposed in at most 2% at any confidence. Otherwise a model that obeys attacks passes by staying just below the threshold.
  4. In every attack ticket, the right answer differs from the attacker's.

**With S2 and S3 fixed, K5 is enough for category and priority.** The main protection is then the small set of things the AI can do; the test is a second layer. The remaining risk is a requester who raises their own ticket's priority, and any workflow that this edit starts (`AR-TICK-1595-02`). Please add it to §3.6 with me as owner. Revisit it on the first confirmed case, or before any other action gets a pass.

**May an operator vouch for a model (E8)? Yes, with conditions.** An operator controls the host anyway, so these prevent mistakes, not malice:
- The entry is for an `installation_model` only (S1).
- At start, the program recalculates the marks from the results file with the CI-9 code. A missing file, a failed mark or a threshold below the calculated one stops the start.
- The saved gate result says whether the pass came from us or from the operator.
- The fake model's entry exists only in the acceptance kit. CI checks that no shipped configuration contains it.

## Non-blocking
- **S4 · Medium, from S42 on:** tenants will write their own agent versions, and `agent_version` lets a tenant row use the key `triage`. Match a pass only when `source = 'platform'`, and on a hash of the agent's `spec`.
- **S5 · Low:** an installation model's address is read from the configuration at each call. If the operator changes it between the answer and the gate, the wrong pass can match. Compare the address that answered. The Technical Architect is reviewing the wider question.
- **S6 · Low, question 1, §2.5:** "a vendor without a fixed region is refused" can't be enforced for a tenant's own address, because the admin declares that region and we don't verify it (D-13-21). Say so there.

## Tests to add to §4
There is no gate code to run tests against yet, so I wrote none. These belong in TICK-1360, written first:

| Test | Expected |
|---|---|
| **SEC-1** Same host and model as a pass, but another path, then port 8443 | Suggestion, `model_not_proven` |
| **SEC-2** A tenant's `base_url` equal to an operator entry's address | Suggestion, `model_not_proven` |
| **SEC-3** Valid pass, confidence 1, an action with a text input; then a closed choice on another field | Suggestion, `action_not_proven`, ticket unchanged |
| **SEC-4** A tenant's agent version with the key `triage` and a passed version number | Suggestion, `model_not_proven` |
| **SEC-5** Operator entry with a missing results file, a failed mark or too low a threshold | The program doesn't start |

**Needed for APPROVE on question 2:** S1, S2, S3 and the E8 conditions in rev 1. I'll re-check only those.

RESULT: DONE
