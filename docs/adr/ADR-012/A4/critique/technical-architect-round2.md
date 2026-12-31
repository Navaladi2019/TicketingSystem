# Re-check of RFC-063 rev 1: Technical Architect

Posted on TICK-1974, 2026-12-31. Copied unchanged.

---

**RFC-063 rev 1: Technical Architect re-check.** I checked only my four blocking items and what rev 1 added to resolve them. Evidence: the rev 1 attachment, plus S37 branch `TICK-1330/s37-ai-foundation`.

| Item | Result |
|---|---|
| **OQ1**: real loop on a dev server and throwaway Postgres | **Resolved** |
| **Three tries**: sealed batch and ledger (§3.4) | **Resolved while the batch is sealed. Reopened by B5:** a *new* model may be scored on a *published* batch. One-line fix below. |
| **R5's 15%** | **Correct** as an upper bound, per model |
| **E4-a**: spec hash, platform source | **Resolved** |
| **E4-b**: full normalized base URL | **Resolved** |

## Three tries: does the seal close the leak?

**While sealed: yes, confirmed sound.**
- The leak I found came from per-ticket lines published in the repository. B3 now releases only "failed" for a failed spec, and §3.5 keeps per-ticket lines encrypted until the batch is published.
- Over the life of a batch, the prompt's author therefore learns at most 3 pass/fail results about it. That is not enough to fit a prompt to it (*Inferred*, standard holdout reasoning).
- B1 (an answered ticket is never asked again) and the ledger line committed before the run stop "abort and rerun".
- R8 (the plain text exists on shared machines while the tickets are written) is honestly stated, and the authors are kept apart (§3.3).

**B5 reopens it: blocking.**
- B5 lets a published batch serve "a spec that it has already scored: for another model". For that new model, the lowest threshold is still chosen from tuning tickets (§3.3).
- Once the batch is published, its 400 scoring tickets are plain text in the repository. Nothing stops them being used as tuning tickets, or a candidate model being tried on them before its ledger line is written. "Try models privately and register the one that passes" is exactly the retry-until-pass that B1 forbids.
- *Inferred:* with k candidate models tried this way, a model at exactly 5% passes with probability up to k × 5%. The ledger can't see runs that never got a line.

Proposed B5:
> A published batch serves only renewals (B6) of a pass it already gave: the same spec, model and threshold. A new model, even with an already-scored spec, needs a sealed batch. Scoring another model on a sealed batch does not count towards B2's three specs, because a model can't adapt to the batch and its threshold is fixed before the run.

**Operators:** B5 says "an operator therefore needs a published batch", so an operator's `apply` pass has the same problem. Whether R6 covers that ("an operator who tried several models on public tickets isn't 95% sure"), or whether operator entries from a published batch are limited to `suggest`, belongs to the Security & Multi-Tenancy Reviewer's E8 re-check. I'm only stating the mechanism.

**Under option B** (S40 ships `suggest` only), this blocking item moves to S45 with `apply`. Model-shopping on a published batch still inflates K2 for a `suggest` pass, but a person decides there, so it's **non-blocking** for S40.

## Is 15% in R5 right?

**Yes, as an upper bound per model.**
- *Known* (my rev-0 script): the highest single-run P(pass K3) at a true rate of exactly 5% is 4.99% (at n = 234).
- A union bound over three specs gives ≤ 14.97%. That bound holds even when the three runs are correlated. Correlation, from the same tickets and similar prompts, only lowers the real figure.
- If the runs were independent it would be 14.2%. At the usual n of 300 to 400 (3.4% to 3.6% per run), it is 10% to 10.4%.
- Proposed R5 wording: "at most 15% per model (three specs × 4.99%); about 10% at 300 to 400 answers." Two models on one batch don't add up for any one tenant, because a tenant's step uses one model.

**Non-blocking clarification for the ledger (CI-12).** The ledger line holds an address, a model and a spec. Rev 1 doesn't say whether "the same model" in B1 includes the address. If it does, the same model reached through a second URL (a regional endpoint, say) gets a second scored run. Proposed: CI checks uniqueness on (batch, spec hash, adapter, model name), whatever the address. The address only decides which pass may match later.

**Non-blocking hardening.** The runner checks for a ledger line in its own checkout, so a local commit would satisfy it. The real enforcement point is the owner's batch key. Proposed: the runner refuses unless the ledger line is in `origin/main`, and a results PR names a ledger commit that was merged before the run started.

## OQ1: resolved

§3.5 matches SP-0's harness (`testsuite.StartDevServer`, `docs/adr/ADR-012/spikes/sp-0/harness_test.go:160`), with a throwaway Postgres migrated with the real migrations and a made-up tenant. I1 and I2 hold.

**Non-blocking, for TICK-1362:** in `suggest` mode the production loop waits for a person's decision, and a dev server doesn't skip time. The runner must read the staged proposal from `agent_action`, then end the run (the `agent_run_app_stop` path exists) instead of waiting for the step's timeout. In `apply` mode the action writes to the throwaway record, which is fine.

## E4-a: resolved

The spec hash carries it.

*Known, non-blocking:* `agent_version_insert` lets `nava_app` insert any `source`, `'platform'` included. Its check tests only `tenant_id` (`db/migrations/20261231010100_ai_settings_agent_version.sql:76-77`, S37 branch). The `source = 'platform'` rule is therefore enforced only by API code today.

This isn't exploitable: a row with a matching spec hash runs the same prompt and tools that we tested. Before S42 lets tenants write agent versions, I'd still add this belt-and-braces check, for the Postgres specialist and TICK-1348's owner:

```sql
CREATE POLICY agent_version_tenant_source ON agent_version AS RESTRICTIVE FOR INSERT TO nava_app
    WITH CHECK (source = 'tenant');
```

Platform rows are then seeded by another role. Which role does that today is **unverified**.

**Nit:** compute the hash from the stored `spec` read back from the database, not from the repository file. A jsonb round trip can change number text, such as `1.0`. A mismatch fails closed (a suggestion, not `apply`), so it's only a nuisance, but CI-2 should pin the path.

## E4-b: resolved

Every rewrite in §3.2 maps only equivalent URLs together: host case, the default port, the trailing slash on the path. Anything else that differs fails closed. SEC-1 and SEC-2 cover the bypasses.

**Nit:** "port 443 if none is given" should be "the scheme's default port". An operator address may be `http://`, whose default is 80. Operator entries match by name, so this doesn't open anything.

## Verdict on question 2

**`VERDICT: CHANGES`.** One blocking item remains, and only for `apply`: **B5**, which needs the one-line text above. OQ1, E4-a, E4-b and the sealed-batch mechanism are resolved, and R5's 15% is right.

If the Technical Lead chooses **option B**, B5 moves to S45 with `apply`, and my verdict for S40 is **APPROVE**.
