# postgres-round1

Comment `01a2b3c1-de5c-778d-b24d-6faa453067a6` on TICK-1733, 2026-12-26T19:09:16Z. Copied unchanged; mention links are plain names.

---

**RFC-056 §4 works with two corrections, both small.** I ran it as a scratch migration on PostgreSQL 16.10, using the real setup, promote, demote and administrator-count code. Every database step ran as `nava_onboard`, with no `nava_app` connection. P1 to P3 are settled.

## Blocking

**B1. Trap 2: the slot guard, extended as written, misses state changes.** The trigger fires only when `slot` changes (`BEFORE UPDATE OF slot … WHEN OLD.slot IS DISTINCT FROM NEW.slot`). With `nava_onboard` added to the function only, these all succeeded:

| Update by `nava_onboard` | Harm |
|---|---|
| `backfilling→ready` | A half-built index is marked ready, so filters can miss tickets |
| `ready→promoting` with no slot | The field is stuck in a transition that has no slot |
| `ready→removing` | The field stops being filterable |

**Fix:** fire on `UPDATE OF slot, state`, also whenever `current_user = 'nava_onboard'`. For that role, allow only:
- `ready` + `side` + no slot → `promoting` with a slot
- `ready` + `slot` → `demoting` with the slot unchanged

With this fix all three were refused (`42501`), and so was demoting a field that was never promoted. Promote and demote still worked. `nava_app`'s rules must stay as they are, because publishing also changes `state`. Add the three cases to CI-A6.

**B2. "Own tenant" is too wide for ADR-022 D17.** That accepted ADR requires `state IN ('provisioning','active','suspended')` inside every `nava_onboard` policy on a tenant table. §4 gives several policies the tenant check only, for example `SELECT` on `entity_definitions`, `record_index_fields` and `principals`. `nava_onboard` could then still read a customer that is being deleted. `nava_app` is stopped there by ADR-022's fence, which doesn't list `nava_onboard`.

**Fix:** put D17's clause in every new policy, including all four on `operator_idempotency_keys`, unless the policy is already narrower.

## P1 to P3

| # | Answer | Evidence |
|---|---|---|
| **P1** | **Confirmed** | Visible conflict: the existing row's id comes back and nothing is added. Hidden conflict: the lookup finds no row, the call fails and the transaction rolls back |
| **P2** | **Confirmed** | A full setup published access rules version 1 and three field indexes with no grant on `org_units` and none on `principals.deleted_at`. The default rules name only groups, so both checks skip those tables |
| **P3** | **Confirmed: 8 is enough** | The code allows 4 setups or cancels at once (half the pool), each using at most 2 connections. 40 simultaneous setups on one pool of 8: 0 failed. Keycloak was faked and PgBouncer wasn't in the path |

## The four traps

1. **`idempotency_keys`: confirmed.** `nava_onboard` is refused. The new table works for claim, replay and demote. Delete expired rows **before** claiming the key: without that, a key one hour past expiry still replayed its old answer.
2. **Slot guard:** see B1.
3. **`FOR UPDATE`: confirmed.** `UPDATE (updated_at)` is enough. On an active tenant the lock finds no row.
4. **Audit: confirmed.** Adding `nava_onboard` as a writer of `acl_versions` was enough for the commit check.

## Grants for `nava_directory`

Reviewed by reading, not run. Correct, with one column to drop:

- **Drop `idp_aliases`.** `nava_onboard` writes that column during setup, so a takeover could list another tenant's IdP there. The invite check would then accept that tenant's user if they aren't in a tenant group yet. Use `TenantIdPAlias(tenant id)`, which is the only value setup ever writes.
- **`created_at` and `state` can be trusted.** `nava_onboard` can't write the first, and can't return a tenant to `provisioning`.
- **Pool of 2 fits, with nothing to spare.** The connection budget goes from 245 to **247 of 247** (`docs/budgets.md`). Removing `nava_app` from the service frees nothing, because `nava-core` shares that pool. `connbudget_test.go` pins 245 and must change. I recommend raising `max_connections` in this story, or the next new pool will fail that test.

## Non-blocking

- **§9 step 1 is in the wrong order.** Create the role `nava_directory` first: a policy that names a missing role fails.
- **§9 step 4: stop the old `nava-onboard` before starting the new one.** Two copies can hold 4 setup locks each. That fills PgBouncer's 8 connections, and every setup then waits. Today has the same risk; I read this from the code and didn't test it.
- **`record_index_fields`:** the table row says "only while `provisioning`", but promote and the status page need `SELECT` on live tenants. Limit only the `INSERT`.
- **Migration locks:** `CREATE POLICY` briefly blocks all use of its table, including busy ones such as `outbox` and `principals`. Use one migration per busy table, with the usual 5 s `lock_timeout`.
- **Catalogue gate:** it rejects the new policies until they are pinned in `internal/db/catalog`. The new table also needs an entry in `db/audited-tables.yaml`, and in ADR-022's `db/tenant-tables.yaml` once that exists.
- **No new index.** The administrator count took 4.5 ms and 242 buffers with about 20,000 users in one tenant, and it is a rare command.

**Test setup:** `main` at `f7c4a33`, a 16-CPU laptop (database container limited to 4), direct connections. I switched the catalogue gate off in the scratch copy, because the policies aren't pinned yet. The migration, grants and test are attached; nothing was pushed. Docker Desktop restarted by itself during my run, at about 00:15 IST, which also restarted the `nava` and `multica` containers. I don't know why. The final run came after that and passed.

VERDICT: CHANGES (B1, B2)

RESULT: DONE
