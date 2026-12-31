# Review of the six points, Security & Multi-Tenancy Reviewer

Archived from TICK-1333, 2026-12-31T14:59:05Z. The erratum wins where this text differs.

**Five of the six points are confirmed, four of them with conditions. Point 5 is refused as written, because one administrator could get around the second administrator's approval.** TICK-1684 can start from my side: the fix for point 5 doesn't change its tables. The new order itself weakens nothing. The gap in point 5 is also in the old order.

| # | Answer | Condition |
|---|---|---|
| **1** Two merges, block in database and code | **Yes** | They must also be **two releases**, see below. In merge 1, the database block is in the same set of migrations that allows kind `app`, and the access planner still gives kind `app` nothing |
| **2** Block lifted for agents only | **Yes** | The database (`acl2_tenant_ids()`, the count and the `NOT EXISTS`) and the code (`usersInTenantSQL`) use the same test: an account of kind `app` passes only if its installation has `kind = 'agent'` and isn't uninstalled. The route for ordinary apps never accepts `kind`. Test an ordinary app in `rules` and in `masks`: refused |
| **3** `records:read` at install by one administrator | **Yes** | TICK-1691 is in the same merge; without it, a rule open to everyone would let the agent read. Installing and switching back on are refused through a host application (E7-4) |
| **4** Read right for `nava_worker` | **Yes** | SELECT on the seven listed columns only, with a policy on the usual tenant predicate. The `enabled` check runs in the same transaction as the ticket read. TICK-1684's test "`nava_worker` gets 42501 on both tables" changes to: 0 rows of tenant B, 0 rows with no tenant set, and 42501 on every other column, on every write and on `scoped_token` |
| **5** What the approver sees | **No, as written** | See below |
| **6** List of staff-path places | **Yes** | I review it in TICK-1361's PR, made from the code of that day; no merge without it. The agent has no key, so TICK-1687's `Source()` would call it `user`: TICK-1361 must set `ai` itself and test it |

## Point 5: the approver doesn't see where the ticket text goes

- **Attack:** Ann is an administrator who may not see HR cases. She installs the agent, and Ben approves the rule that names it. Then Ann, alone, changes the AI model's address to her own server (`PUT /api/v1/ai/models/{id}` with a new `base_url`), or, once S86 is in, enters a key of her own account at the provider. The agent's next run sends her the fields of the HR case.
- **Why it matters:** ADR-025 D16 closes this same hole for app keys, and ADR-023-A1 A1-9 closes it for an app's connections. I found no such rule for AI models in S37's code, in TICK-1350, in TICK-1671 or in the accepted risks. Only host applications are refused there.
- **Status:** not exploitable today, because no agent can be installed and AI steps can't be published. **It becomes exploitable when S40 opens. Severity: High.** It stays inside one tenant; tenant A can't reach tenant B this way.
- **Fix, two parts:**
  1. **The approver also sees** the model's address, or the name of the installation's model, and who set it. If any required field is missing, **Approve** stays disabled.
  2. **After that, one administrator can't change it alone.** While the two-person rule is on, creating a model, or changing its address or key, needs a second administrator if an agent is installed.
- **Smallest version of part 2:** answer 409 while an agent is installed, also if it's switched off. To change the model, uninstall the agent and install it again. It then has a new account, so a second administrator has to approve the rule again and sees the new address. This needs no new kind of request. Its cost: replacing a leaked model key needs that approval too. Removing the key or switching AI off stays possible alone. Install and model changes must take the same per-tenant lock.
- **Deadline:** in `main` before TICK-1362 opens publishing. The Solution Architect chooses the version and records it, because it extends ADR-012-A2.
- **Test:** Ann alone changes the address, and then the key, with an agent installed, and again with it switched off: 409 each time, nothing written, and the fake model at the new address receives no request.

**Two smaller conditions for point 5:**
- The label comes from `app_installation.kind`, and the approver also sees `agent_key`. The server sets the agent's name and no route can change it.
- For now, only agents with `agent_version.source = 'platform'` can be installed. Customers' own agents need their own rule for changed instructions, as ADR-026 has for app code.

## Point 1: why two merges aren't enough

If an installation upgrades straight from today's version to merge 2, both migrations run while old `nava-core` servers still answer. The database block is already lifted, and an old server can store a rule that names an agent without asking a second administrator. So merge 2 must ship at least one release after merge 1, and the pre-upgrade check (`internal/preupgrade`) must refuse to skip merge 1. Stopping every old `nava-core` before the migration also works.

I checked the design, the task texts and the code on `main` and S37's branch. I wrote no tests, because the tables and routes don't exist yet; the cases above belong in the tasks.

**Next, @Technical Lead:** put point 4 into TICK-1684 and the other conditions into their tasks, and ask the Solution Architect to settle point 5 in the erratum.

VERDICT: CHANGES (point 5 only; it doesn't hold up TICK-1684)
RESULT: DONE
