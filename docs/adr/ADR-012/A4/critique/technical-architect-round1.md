# Critique of RFC-063 rev 0: Technical Architect

Posted on TICK-1974, 2026-12-31. Copied unchanged.

---

**RFC-063 rev 0: Technical Architect critique, round 1.** Each question has its own verdict. Sources: `main` at `f51646a`, plus S37 branch `TICK-1330/s37-ai-foundation` (the tables and the settings resolver are only there so far). No vendor calls. The only thing I ran was a 45-second pure-Python stats check, with the code at the end.

## Summary

| # | Question | Verdict | Fix needed in rev 1 |
|---|---|---|---|
| OQ1 | Can the eval run the real loop without a Temporal server? | **blocking** (wording only, cheap fix) | Yes: no separately run server is needed. But it needs a throwaway Postgres, which contradicts §3.5's "no database". |
| OQ2 | 90-day hard end, or only an alert? | **confirmed sound**, with one change | Keep the hard end. Renewals need their own counting rule. |
| K3 | Statistics, 3 tries, 200 tuning tickets | **blocking** (3 tries) / **confirmed sound** (bound math) / **non-blocking** (tuning power) | Per-ticket scoring results are published, so tries 2 and 3 have already seen the scoring set. |
| E4/E8 | Does (agent version, adapter, host, model name) identify what runs? | **blocking** ×2, **non-blocking** ×3 | "Agent version" is per tenant. "Host" is too coarse. Say plainly that it is a config match, not an attestation. |
| M3 | Is a decision port later only additive? | **non-blocking**: true for option B, false for option C | Narrow the claim. |

## OQ1: the real loop without a Temporal server

**Verdict: blocking**, because E3 and §3.5 contradict each other. The answer to the question itself is yes.

**Known**
- SP-0 already ran ADK (`go.temporal.io/googleadk v1.0.0`, `adk/v2 v2.8.0`, `go.temporal.io/sdk v1.49.0`) with real worker processes on a dev server that the Go test starts itself: `testsuite.StartDevServer` in `docs/adr/ADR-012/spikes/sp-0/harness_test.go:160`. No one runs a separate Temporal service. The eval can use the same harness.
- The production loop can't run without Postgres:
  - `nava.agent` is a child workflow with a claim-check converter that stores payloads in `agent_payload` (ADR-012 D1a).
  - Confirmations are read from `ai_suggestion` by an activity.
  - Turns and actions are insert-or-get rows in `agent_turn` and `agent_action`, under FORCE RLS with `app.tenant_id` (`db/migrations/20261231010300_agent_run.sql` on the S37 branch).
  - §3.5 says "no database, no tenant id". Under that rule E3 ("same code builds the prompt, the tools and the final request") can't hold, because every one of those activities would need a stub.

**Is comparing requests (CI-7) enough on its own? No.**
- *Known:* `model.ToolCall.ProviderData` must survive a jsonb round trip, or Gemini refuses the next turn (`internal/ai/model/model.go`). A stub loop that keeps it in memory never tests the claim-check → `agent_payload` → reload path that production uses.
- *Inferred:* tool results come from tool-executor activities that read the record. Stubbed tools give a different turn 2, so CI-7 would compare two stub paths with each other.

**Fix (proposed text for §3.5):**
> The real mode runs the production `nava.agent` worker against a Temporal dev server started by the test (`testsuite.StartDevServer`, as SP-0) and a throwaway PostgreSQL migrated with the real migrations. It holds one synthetic eval tenant, created by the runner and dropped with the database at the end. No production database or tenant is involved. Results are exported from that database's `agent_turn` and `agent_action`. CI-7 stays as a second guard.

I1 and I2 still hold, because the tenant and the database are throwaway. Load: about 900 runs that mostly wait on the vendor. *Inferred* to be light. The smoke run should measure it, and the slot rule applies if it isn't.

## OQ2: 90-day end, or an alert only

**Verdict: confirmed sound.** Keep the hard end.

- When a pass ends, the step falls back to `suggest`, and `agent_action.gate = pass_expired` records it. That is safe and easy to see. An alert alone would let a model that changed behind a floating name keep acting with no evidence.
- *Known:* the adapter sends no `temperature` or reasoning setting (`internal/ai/model/openaicompat/wire.go:9-17` sends only `model`, `messages`, `tools`, `response_format`, `max_tokens`). A vendor can change its defaults without renaming the model. The calendar end is our only cover for that, which supports a hard end.
- **Change needed:** a 90-day renewal reruns the same scoring set. Under §3.3 it would count as a try and use up the 3-try cap in 270 days. Proposed rule:
> A renewal is a rerun with an unchanged agent spec, request fingerprint (E4 below) and threshold. It does not count as a try. A failed renewal ends the pass at once. Any change in between makes it a new try under §3.3.

The expiry check reads the clock inside the gate activity and saves its result once (CI-3, CI-5), so I6 and I7 hold.

## K3: statistics

**Bound math: confirmed sound.** *Known*, recomputed with exact binomials:

| n at or above threshold | most wrong allowed | P(pass) at a true rate of 1% / 2% / 3% / 5% |
|---|---|---|
| 100 | 1 | 0.736 / 0.403 / 0.195 / 0.037 |
| 200 | 4 | 0.948 / 0.629 / 0.281 / 0.026 |
| 300 | 8 | 0.996 / 0.849 / 0.454 / 0.034 |
| 400 | 12 | 1.000 / 0.938 / 0.576 / 0.036 |

- The RFC's table is correct. The highest P(pass) at exactly 5% over n = 100…400 is 0.0499 (at n = 234), so the 95% claim holds for any n.
- CI-9 holds: the upper bound for 200 answers with 4 wrong is 4.52% (pass), and with 5 wrong it is 5.18% (fail). 99 answers with 0 wrong fail only because of the n ≥ 100 rule; their bound is 2.98%. The test should name that reason.
- K2 holds: the lower bound for 315 of 400 is 75.1%. A model right 85% of the time passes with probability 1.000, at 80% with 0.756, at 75% with 0.045.

**Three tries: blocking.** R5's "about 4% → about 10%" assumes independent, blind tries. Three times 3.6% gives 10.3% at n = 400. That is a *lower* limit here, because the tries aren't blind:
- §3.5 publishes one line per scoring ticket (label, answer, confidence) in the repository.
- E9 requires a new pass after any change to the prompt or tools.
- So after a failed try 1, whoever writes the prompt for try 2 can read exactly which scoring tickets failed. The scoring set then becomes tuning data, and "95% sure" no longer holds for tries 2 and 3. Nothing in the design stops this mechanically.

Proposed replacement for the last paragraph of §3.3:
> A scoring set is single-use per agent spec. It may be reused only (a) for another model with the same agent spec hash and the same threshold rule, or (b) for a renewal (§OQ2). Any change to the spec, prompt, tools or threshold after a scored run on set H needs a new scoring set. Each pass entry records the scoring-set hash. A CI check rejects a pass whose scoring-set hash was already scored with a different spec hash of the same agent. The 3-try cap counts per (spec, model), not across all models. Different models don't inflate each other's error, but reruns of one model do.

**200 tuning tickets: non-blocking.** Safety holds because the threshold is fixed before scoring. The cost is in how often a run can pass. I simulated it with an *assumed* confidence-to-error curve (*Inferred*: the shape is a guess, the direction isn't), taking the lowest of 9 confidence levels that meets the rule on 200 tuning tickets, then scoring on 400:

| Rule on the tuning set | No threshold found | Chosen threshold truly above 5% | Scoring run passes |
|---|---|---|---|
| point estimate ≤ 5% | 0.6% | **33.6%** | **13.5%** |
| exact upper bound ≤ 5% | **71.6%** | 3.1% | 27.6% |

- The point-estimate rule often picks a threshold that is too low (winner's curse), and K3 rightly fails it. That uses up tries, which feeds the leak above.
- 200 tickets are too few for a conservative choice.

Proposed text: "the lowest threshold is chosen with a written rule: the lowest level whose tuning-set point estimate is ≤ 2.5%." Or make the tuning set 400. The pass marks stay as they are.

**Also Inferred, non-blocking:**
- One agent writes all the tickets from one guide, so errors cluster and the binomial treats them as more independent than they are. Report K3 per category list (8 and 25) next to the total.
- Self-reported confidence comes in a few discrete values (0.9, 0.95…), so a small threshold change can flip 100 or more answers. Publish the histogram with the pass.

## E4 and E8: what identifies the model that actually runs

**E4-a, blocking: "agent version" is not a global identity.** *Known:* `agent_version` has PK `(tenant_id, agent_key, version)`, `source IN ('platform','tenant')` and `spec jsonb` (`db/migrations/20261231010100_ai_settings_agent_version.sql`, S37 branch). "Triage v3" in tenant A and tenant B are different rows, and a tenant-written version (S42) can share the key and number. Proposed: a pass binds to `source = 'platform'` plus the SHA-256 of the canonical `spec`, never to the version number. The tenant-escalation side of this belongs to the Security review. I'm only reporting the identity fact.

**E4-b, blocking: "host" matches too much.**
- *Known:* `model.ModelRef.BaseURL` is the full API root, path included, and the installation `address` is a full URL (`internal/ai/settings/installation.go`).
- *Inferred, needs the vendor docs cited in rev 1:* path-routed gateways put many accounts and upstream vendors behind one host. Cloudflare AI Gateway, for example, uses `/v1/<account>/<gateway>/<provider>`. A pass for one gateway path would match any other path on the same host.
- Proposed: key on the normalized base URL (scheme, lower-case host, port, path without a trailing slash).

**E4-c, non-blocking: our own code is part of what runs, and the key doesn't cover it.** A release can change `openaicompat/wire.go` or the ADK pin, which builds the conversation, without changing any key field. Proposed: add a `request_fingerprint` to each pass. It is the SHA-256 of the canonical request that CI-7 already builds for a fixed probe ticket, plus `agent_run.loop_pin`. A CI check fails when the build's fingerprint differs from a compiled-in pass, which forces a renewal or an explicit carry-over PR. That enforces it mechanically instead of relying on people remembering.

**E4-d, non-blocking: installation models aren't pinned by the run.**
- *Known:* a tenant row with `installation_model` stores a name. `Installation.Resolve` maps it to an address and model from `NAVA_AI_CONFIG_FILE` each time it is called (`internal/ai/settings/resolve.go`). `agent_run` keeps only `model_config_id`/`_version`.
- So "the model version that the run pinned at its start" (§3.1) doesn't pin the address or model for installation models. If the file changes and a worker restarts mid-run, the gate could judge a different identity than the turns used.
- Proposed CI-11: "the installation file changes between turn 1 and the gate; the gate uses the identity resolved at run start." It is *Inferred* that the loop may resolve more than once, so the test settles it.

**E4-e, non-blocking: an operator controls the host, so nothing proves what runs. Rev 1 should say so.**
- The operator controls DNS, the worker's trust store, the egress proxy and the name → address mapping. Any of these can send a repository pass's vendor host to other weights.
- A response's `model` field comes from the same server, and we don't read it today: `wireResponse` has only `choices` and `usage`.
- So E4 is a **config match against honest configuration, not an attestation.** That is acceptable only because the operator is inside the trust boundary, which E8 already assumes by letting them add entries.
- Proposed residual R6: "a pass shows what we tested, not what an operator serves." Also: store the response's `model` and `system_fingerprint` (when present) in `agent_turn.content`, so R3 drift can be seen. This adds no column.
- Model routers (one name, several upstream providers) can't be identified by any key. Refuse repository passes for router base URLs.

**Confirmed sound:**
- E6 and E7 (the higher threshold wins; the fallback is `suggest`, never a failure).
- CI-5's insert-or-get of the gate result in `agent_action`. `gate` is free text, `policy` is CHECKed (S37 migration). Suggestion: write the pass id into `gate` (for example `apply_pass:<id>`) so an audit can tell which pass allowed an action.

## M3: is adding a decision port later only additive?

**Verdict: non-blocking.** It is true for option B and false for option C.

**Known, holds:**
- `adapter` has a single-value CHECK. Adding a value is a small migration.
- `Roles()` is code (`internal/ai/settings/installation.go`), and the unique `ai_model_config_active_role` index is per (tenant, role), so a new role is additive.
- `price_output_micros >= 0` and `tokens_out >= 0` allow a free output.
- `agent_turn.content` is jsonb.

**Not additive:**
1. *Known:* `agent_run` holds exactly one `(model_config_id, model_config_version)`. Option C (a decision model first, then chat) needs a second model per run, so a column or a child run. It also needs a pass and threshold for a *pair* of models, which E4 and E7 don't describe.
2. *Inferred:* under ADK (ADR-012-E4 E4-5), a model is an ADK chat model. A `Decide` call can't sit behind the triage agent inside the loop. It would have to be a separate activity in its own step kind (`ai_classify`). That fits option B but not "decision model inside triage".
3. *Inferred:* `agent_turn` rows are hash-chained (`content_hash`, `prev_hash`, `hash`). A new content shape is additive only if the chain code hashes any canonical jsonb. That needs checking when it is reopened, not now.

Proposed M3 text:
> Additive for option B as its own step kind and activity: one CHECK value, one role, no new column. Option C is not additive: it needs a second model per run on `agent_run` and a pass for a pair of models, so reopening C reopens E4.

M1, M2 and M4 are unaffected.

## For rev 1, in short

1. §3.5: dev server plus throwaway Postgres (OQ1).
2. §3.3: a scoring set is single-use per spec, with a CI check, and the try cap counts per (spec, model) (K3).
3. E4: spec hash instead of version number, normalized base URL instead of host, a request fingerprint, CI-11, residual R6 (E4-a to E4-e).
4. Renewal rule (OQ2), threshold-choice rule (K3), and narrowed M3 text.

No spike is needed. Each point can be settled by editing the text plus the CI tests named above.

<details>
<summary>Stats check (pure Python 3.13, no packages, about 45 s on a laptop). Rerun with <code>python -I k3.py</code></summary>

```python
from math import comb
import random
def cdf(k,n,p): return sum(comb(n,i)*p**i*(1-p)**(n-i) for i in range(k+1)) if k>=0 else 0.0
def sf(k,n,p): return 1-cdf(k,n,p)
def ub(k,n,a=0.05):  # one-sided exact upper bound
    if k>=n: return 1.0
    lo,hi=0.0,1.0
    for _ in range(60):
        m=(lo+hi)/2
        if cdf(k,n,m)>a: lo=m
        else: hi=m
    return hi
def lb(k,n,a=0.05):
    if k==0: return 0.0
    lo,hi=0.0,1.0
    for _ in range(60):
        m=(lo+hi)/2
        if sf(k-1,n,m)<a: lo=m
        else: hi=m
    return lo
def kmax(n,lim=0.05):
    k=-1
    while ub(k+1,n)<=lim: k+=1
    return k
for n in [59,99,100,150,200,300,400]:
    k=kmax(n); print(n,k,[round(cdf(k,n,p),3) for p in (.01,.02,.03,.04,.05)])
print(ub(4,200),ub(5,200),ub(0,99),lb(315,400),sf(314,400,.85),sf(314,400,.80),sf(314,400,.75))
print(max((cdf(kmax(n),n,.05),n) for n in range(100,401)))
for n in [100,200,300,400]:
    p=cdf(kmax(n),n,.05); print(n,p,1-(1-p)**3)
# threshold choice on 200 tuning tickets (assumed confidence->error curve), scored on 400
random.seed(1)
levels=[.6,.7,.8,.85,.9,.93,.95,.97,.99]; share=[.05,.07,.10,.10,.15,.13,.15,.13,.12]
err=[.35,.25,.15,.10,.07,.05,.035,.02,.01]
def true_rate(i): s=sum(share[i:]); return sum(share[j]*err[j] for j in range(i,len(levels)))/s
def draw(n):
    return [(lv, random.random()<err[lv]) for lv in random.choices(range(len(levels)),weights=share,k=n)]
for rule in ("point<=5%","ub<=5%"):
    T=4000; picks=[]; passes=0; none=0
    for _ in range(T):
        tune=draw(200); pick=None
        for i in range(len(levels)):
            sel=[w for lv,w in tune if lv>=i]
            if not sel: continue
            k=sum(sel); n=len(sel)
            if (k/n<=0.05) if rule=="point<=5%" else (ub(k,n)<=0.05): pick=i; break
        if pick is None: none+=1; continue
        picks.append(true_rate(pick))
        sc=[w for lv,w in draw(400) if lv>=pick]; n=len(sc); k=sum(sc)
        passes+=(n>=100 and k<=kmax(n))
    print(rule, none/T, sum(p>0.05 for p in picks)/len(picks), passes/len(picks))
```

Raw output (excerpt): `point<=5%: no threshold 0.006; picked threshold truly >5%: 0.336; scoring pass rate 0.135` and `ub<=5%: no threshold 0.716; picked threshold truly >5%: 0.031; scoring pass rate 0.276`.
</details>
