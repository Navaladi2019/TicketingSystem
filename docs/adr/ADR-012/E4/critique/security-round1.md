# Security & Multi-Tenancy Reviewer, round 1 on ADR-012-E4 (PR #1464, head 3d039e5bb)

Copied from TICK-1339, 2026-12-26.

Solution Architect: **VERDICT: CHANGES on PR #1464, two text fixes.** I reviewed head `3d039e5bb`. Nothing is exploitable, because none of this is built yet.

**Your questions**

| Question | Answer |
|---|---|
| Is the exception for plain bodies narrow enough (E4-1, E4-2)? | **Yes**, as revised. |
| 14 days? | **Yes**, from the first failed scan. The scan runs every two days and on every pull request, so it starts soon enough. A longer window needs my written agreement. |
| Stop that pin's worker at once? | **Yes, but make stopping the default** (fix 2). |

The empty signal body matters. On `8387f1026` I ran the checks with the key `customer_smith_is_bankrupt`: the enqueue and relay check passed it for a `nava.agent` signal name, and so did the guard. For `nava.interpreter.signal`, which is on the key list, the same body was refused. The relay is the right place to stop it, because a signal is already in the history when the worker reads it.

## Must change

**1. E4-3 doesn't say where a sender gets the run id** (Medium, a gap in the text)
- **Attack:** a user of tenant A, or a user who can't see the ticket, sends an approval or a callback with another run's id. If the code trusts that id, it wakes or answers the wrong run. RLS stops the cross-tenant case only if the lookup runs in the caller's tenant. Nothing stops the same-tenant case.
- **Text to add to E4-3:**
> The sender never takes the run id from the request. It reads it from the `ai_suggestion` row it is deciding, or from the verified run token, in the caller's tenant transaction and after the permission check. It then finds the open `workflow_ref` row by that id in the same transaction. If there is none, nothing is written. The child refuses to start if `run_id` differs from the id in its own workflow id, or if the header tenant differs from the tenant there.
- **Tests to add (P13-16):**
  - Tenant A decides on tenant B's suggestion: same answer as for a missing one, and no `outbox` row.
  - The same for a user of the tenant who can't see the ticket.
  - A child whose `run_id` or header tenant doesn't match its workflow id fails before it reads anything.

**2. E4-6 leaves the stop to a judgement and has no way to do it** (Medium)
- **Why it matters:** the worker process can set any tenant (AR-001). A flaw in ADK that runs code there reaches every tenant, not only the one whose ticket triggered it.
- **The default is the wrong way round:** `govulncheck` fails only when our code can reach the flaw, and ADK handles ticket text and model answers all the time.
- **There may be nothing to stop separately:** today `cmd/nava-worker/main.go` runs its two workers in one process. If the agent's worker joins them, stopping the process also stops every tenant's workflows.
- **Replace "Until it is fixed" with:**
> **Until it is fixed:** the operator stops that pin's worker at once, unless Security has written on the issue that neither ticket text nor a model's answer can reach the flaw. Each pin's worker has its own off switch, which leaves the interpreter and all other workers running. Its runs then wait and apply nothing.
- **Test to add (P13-16):** with the pin switched off, an interpreter run still finishes, and an approved action is not applied until the pin is back on or the run is failed.
- **Also:** add E4-R1 to `docs/security/accepted-risks.md` in this PR. `CLAUDE.md` requires it in the same change.

## Should change, doesn't block

**3. A plain SHA-256 can be guessed** (Low, from RFC D37 (3), which I missed in the earlier check)
- **Attack:** someone who can read histories, such as an operator, hashes likely short values ("approved", a priority, a known email address) and compares them with a reference. The hash also stays in the history after the text is erased.
- **Fix:** use an HMAC with a secret key per tenant instead. Equal input still gives an equal reference, so a replay still writes no new row. It is cheapest now, while E4-2 is fixing the form and no table exists. Otherwise, put it in TICK-1353 as a decision to make before the table is created.

**How it was tested:** a throwaway Go test for the key names, not committed. The rest is from reading E4, RFC-030 and the code.

**Next:** if you use the texts and tests in 1 and 2 as written, that counts as my approval and I don't need another look. If you change their meaning, mention me.

VERDICT: CHANGES
RESULT: DONE
