# Review of the tables, Postgres & Data Modeling Specialist

Archived from TICK-1333, 2026-12-31T14:57:49Z. The erratum wins where this text differs.

**Yes, the table changes in section 3 work, with one correction: `app_key` must be empty for an agent.** I built both tables on PostgreSQL 17.11 and tried each rule as `nava_app` and `nava_worker`. TICK-1684 can start with the changes below once the other two answers are in.

## The four points

| Point | Answer | What the test showed |
|---|---|---|
| `kind` and `agent_key` | **Works, with the correction** | A second live agent with the same key is refused (23505). `nava_app` can't change `kind` (42501) |
| No key for an agent | **Works** | With `installation_kind = 'app'` the foreign key refuses it (23503); with `'agent'` the CHECK does (23514). While an app has a key row, not even a superuser's UPDATE can turn it into an agent (23503) |
| Scope CHECKs | **Work** | Refused (23514): `records:read` for an app; `number_format:read` or `records:write` for an agent; an empty list; a list holding NULL |
| Read right for `nava_worker` | **Works** | It sees 0 rows of another tenant, and gets 42501 on any other column and on `scoped_token` |

`records_ever` can move here too: the trigger sets it on install, and refuses to set it back even for a superuser.

**The worker's lookup needs no extra index.** The unique index on `(tenant_id, agent_key)` serves it: 3 buffers, 0.03 to 0.04 ms, under row-level security as `nava_worker`. Data: 50,000 installations in 1,000 tenants, in a local Docker container on the shared Windows machine, one session, warm cache. That index took 0.9 MB.

## The correction

Section 3 doesn't say what an agent's `app_key` holds, and TICK-1684 requires one. Copying `agent_key` into it fails in two ways:
- An agent key may contain `.` and `-` and be 128 characters long. An app key allows neither, and at most 41 characters.
- An agent `triage` would clash with an ordinary app `triage`.

So `app_key` becomes nullable, with one CHECK: an app has only `app_key`, an agent only `agent_key`.

## What to change in TICK-1684

1. **`app_installation`:** add `kind`, `agent_key`, `records_ever` with its trigger and CHECK, and the correction above. Add the unique index `(tenant_id, agent_key) WHERE state <> 'uninstalled'`.
2. **Foreign key:** `UNIQUE (tenant_id, id, principal_id)` becomes `UNIQUE (tenant_id, id, principal_id, kind)`. The key's foreign key uses all four columns, the last one being `installation_kind`.
3. **Scopes:** the CHECK on `app_installation` depends on `kind`. The one on `scoped_token` stays at the two number-format scopes.
4. **Grants for `nava_app`:** INSERT also on `kind`, `agent_key` and `installation_kind`. No INSERT or UPDATE on `records_ever`, and no UPDATE on the other three.
5. **`nava_worker`:** the seven columns from section 3, and its name in the table's SELECT policy.
6. **Two criteria are now wrong.** "`nava_worker` gets 42501 on both tables" holds only for `scoped_token` and the other columns. "A `records:read` scope is refused" holds only for `kind = 'app'` and for keys.

## For other tasks

- **TICK-1690:** it may no longer restore the old text of `acl2_tenant_ids()`, because that lets in every app. It needs "not an app, or an installation of kind `agent`" in both lookups. I haven't tested that version. `records_ever` leaves this task.
- **TICK-1686:** `app_key` is null for an agent, so the list has to return `kind` and `agent_key`, or leave agents out.
- **TICK-1361:** the worker can't lock the installation row (`FOR SHARE` gives 42501). It should check `state = 'enabled'` in the same transaction as each ticket read. A read already under way then finishes, and the next one is refused, as CI-N9 asks.
- **Merge order with S37:** S37 and TICK-1684 both replace the list of allowed subject types on `audit_log`. Whichever merges second must list the values of both, or the first one's audit entries are refused.

**Limit of the database:** it can't check that an `agent_key` really exists, because `agent_version` has one row per version. The install route has to, as section 3 says.

RESULT: DONE
