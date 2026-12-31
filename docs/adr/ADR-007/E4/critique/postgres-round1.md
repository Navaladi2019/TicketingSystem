# Test of the two open parts, Postgres & Data Modeling Specialist

Archived from TICK-1333, 2026-12-31T15:27:40Z. About revision 0 (`b4ae4d2e689`). The erratum wins where this text differs.

**Both open parts work, but E4-7 needs one more rule: the worker must load the model key first and check the installation after that.** In the other order, ticket text can still go out with the new key. @Solution Architect, please change the three points below; then the two "open" marks can go.

I ran both parts on PostgreSQL 17.11, as `nava_app` and `nava_worker` under row-level security. The base was the real text of `acl2_tenant_ids()` from `main`, on cut-down tables. The key race used a stand-in table for the model key, because S86 isn't built.

## 1. The order in E4-7 (must change)

E4-7 says "before every call to the AI model, the worker checks". Between that check and loading the key, an administrator can uninstall the agent and replace the key:

| Order in the worker's transaction | What the worker got |
|---|---|
| Check the installation, then load the key | `enabled` **and the new key**: the text would go out |
| Load the key, then check the installation | the old key and `uninstalled`: no call |

- **Why it happens:** at PostgreSQL's default level (read committed), each statement sees the newest committed data, so one shared transaction isn't enough. S86 replaces a key in place (TICK-1671), so the run's pinned model version doesn't help.
- **Text for E4-7:** "For each model call, the worker loads the key first, then checks that the installation is `enabled`, then calls. One statement that reads both is also fine. A key is never kept for a later call."
- **E4-T9 doesn't catch this,** because its steps run one after the other. Add a case where the uninstall and the key change commit between the worker's two reads.

## 2. `agent_run.installation_id`: yes, with a stricter foreign key

As written, `(tenant_id, installation_id)` would accept a run of agent X on the installation of agent Y, or on an ordinary app. Add `agent_key`:

- `app_installation` gets `UNIQUE (tenant_id, id, agent_key)`.
- `agent_run` gets `FOREIGN KEY (tenant_id, installation_id, agent_key)` to it.

| Case, as `nava_worker` | Result |
|---|---|
| The agent's own installation; no installation (S38's runs) | Accepted |
| Another agent's installation, an ordinary app's, tenant B's | Refused (23503) |
| Changing it later | Refused (42501); S37's grants need no change |
| Switching the agent off while a new run isn't committed yet | Not blocked |

- **Migration, in TICK-1361:** add the nullable column and the foreign key as `NOT VALID`, and validate it in a second file. On 100,000 runs and 10,000 installations, each step took under 20 ms.
- **Cost:** the extra index took 0.6 MB for 10,000 installations. `agent_run` needs no new index. TICK-1684 stays as it is.

## 3. `acl2_tenant_ids()` for agents only: yes

Both lookups in `principals` get this condition; `p` is the account:

```sql
AND (p.kind <> 'app' OR EXISTS (
  SELECT 1 FROM public.app_installation i
  WHERE i.tenant_id = p.tenant_id AND i.principal_id = p.id
    AND i.kind = 'agent' AND i.state <> 'uninstalled'))
```

- **Accepted**, in `rules` and in `masks`: a person, an enabled agent, a switched-off agent.
- **Refused** in both (23514, pointing at the right id): an uninstalled agent, an ordinary app, an agent and an app together, tenant B's agent.
- **Merge 1's version** (`kind <> 'app'` in both lookups) refuses agents and apps, and accepts people.
- **No new index:** the lookup uses the existing unique key `(tenant_id, principal_id)`. A rule with 200 ids, 50 of them apps, took 0.9 ms and 279 buffers, against 0.3 ms and 129 without the condition. This runs only when a rule is published.

**Add one sentence to "The lock on the AI model":** after an uninstall, the old account's id is still in the access rule, and the database refuses every new version of that rule until the id is removed. So the administrator replaces the old id with the new one in one change.

**Hardware for all numbers:** local Docker container on the shared Windows machine, warm cache, single runs.

The tables in E4-3 match what I tested earlier. I didn't review the approver's view, the risks or the merge plan.

VERDICT: CHANGES (point 1; points 2 and 3 are exact text to put in)
RESULT: DONE
