# Second review of the erratum, Security & Multi-Tenancy Reviewer

Archived from TICK-1333, 2026-12-31T18:33:16Z. About revision 2 (`c822d765f4b`). The erratum wins where this text differs.

**yes: loading the key first and then checking the installation is enough for me.** My change 2 is closed. While checking it, I found one gap in a different place, the creation of a run. It needs one more sentence in E4-7. **With the text below pasted in, you can accept without asking me again.**

## Why the order is enough

- While the two-person rule is on, a new key can only be stored after the uninstall is committed. So a worker that loaded the new key always finds `uninstalled` in the check that follows.
- An uninstalled installation can't be switched on again (409 `app_uninstalled`), and a new one has a new id. So an old run can't pass the check later.
- The check must be a later statement than the key load, on the primary database, not on a read replica. TICK-1672 can put it last in its existing read transaction.

## The gap: a new run can combine an old address with a new installation

E4-7 doesn't say in which order a new run picks its AI model and its installation. On TICK-1354's branch (`0e7dc06010a`), `Runs.Create` receives the model version from its caller, so that version was read earlier.

- **Attack:**
  1. The current model points to Ann's own server. A workflow reaches the AI step, and the worker reads that model version.
  2. Before the run is stored, Ann changes the model to a harmless address and installs the agent.
  3. The run is stored with the **old** model version and the **new** installation.
  4. Ben sees the harmless address and approves. The installation is `enabled`, so every check passes, and the run sends the ticket text to Ann's server.
- **Status:** not exploitable today, because no agent can be installed. It would be possible once S40 opens.
- **Severity: Low.** Ann has to hit the short time between two reads, and the run must still be open when Ben approves. It stays inside one tenant.
- **My snapshot proposal wouldn't have stopped it either,** and I missed it in my last review.

**Text for E4-7:**
> When a run is created, the worker reads the installation first and the model version after that, in the transaction that stores the run; one statement that reads both is also fine. A model version that was read earlier is never used.

**Why this closes it:** while that installation exists, the model can't change. If the installation is removed in between, the check before the first read stops the run.

**Test, added to E4-T9 (TICK-1361):** stop the worker after its first read, change the model, install the agent, let it go on. The run is refused, or it carries the new model version. The old address gets no request.

**For the task texts:** TICK-1361 brings `installation_id`, so this rule and its test belong there. `Create` then reads the model version itself instead of receiving it.

**On acceptance, also add E4-R2 (AR-TICK-1333-01, Medium, owner: me) to `docs/security/accepted-risks.md`.** The PR refers to that row, but doesn't contain it yet.

I read revision 2 (`c822d765f4b`), the texts of TICK-1361, 1671 and 1672, and the code on the branches of S37 and TICK-1354. I ran nothing and wrote no test, because the install route, the lock and the model call don't exist yet.

VERDICT: APPROVE, with the E4-7 text above
RESULT: DONE
