<!-- Archived from TICK-703, comment 01a2ad52-2890-7a14-9a5c-ffb1d72726a1, 2026-12-25T13:09:32Z -->

## Critique — round 1 (Postgres & Data Modeling)

**VERDICT: CHANGES.** There is one blocking item, fixed by one extra `UPDATE`. The two tables, the `principals` change and the lookup plan hold. My main recommendation is non-blocking: **put the tenant id in the token, as the portal session does, and D5 is no longer needed.**

I read the code at `main` `dd6ddcd` and ran a functional spike on a throwaway PostgreSQL 16.10. It used cut-down tables, not the real migrations, and no PgBouncer. No benchmark was run. SQL, plans and output are attached.

### Blocking

**DM-1 · Issuing or revoking a key has no lock and no enforced audit entry (§5, §6).**
- **The limit fails.** "At most 2 live tokens per installation" is a count, and nothing serializes it. With 1 live token, two concurrent issues both read 1 and both insert: **3 live keys**.
- **The audit check doesn't fire.** §6 puts the commit check on `app_installation` only. Issue, rotate and revoke change only `scoped_token`, so a handler that forgets the audit entry still commits.
- **The check can't go on `scoped_token`.** CI-A3 requires that trigger to fire on DELETE too (`internal/db/audited/check.go:32`), and `nava_purge` deletes these rows without audit entries.
- **Fix:** every issue, rotate and revoke first runs `UPDATE app_installation SET version = version + 1` in the same transaction. That takes the row lock and triggers the audit check. List `scoped_token` as `exempt` with that reason.
- **Tested:** with the installation row locked before the count (`SELECT … FOR UPDATE`), the second request read 2 and was refused. I did not test the audit half.
- The limit of 50 installations has the same race. Use a per-tenant advisory lock, as `externalaccess/store.go:65` does.

### Recommended: drop D5 (DM-2, non-blocking)

ADR-017 D5 already solved this for portal sessions. The cookie carries `<tenant_id>.<secret>`; the id only says whose rows to look in, and **the row found there gives the tenant**. The same works here: `nava_app_<label>_<tenant id>_<secret>_<checksum>`.

| | D5 as drafted | Tenant id in the token |
|---|---|---|
| Policies outside the tenant rule | One more for `nava_app` | **None for the lookup** |
| Key on the hash | Global `UNIQUE (token_hash)`, an exception to I1 | `UNIQUE (tenant_id, token_hash)` |
| Database work per request | A lookup, then a second transaction under the tenant | **One statement in one tenant transaction** |
| Review findings that no longer apply | – | Security N1; Technical Architect TA-1, TA-3 and TA-11 |
| A's token relabelled as B's | – | 0 rows, so 401 (tested) |

- **Cost:** the key shows the tenant's UUID to its holder, as the portal cookie does. The label stays, for the router only.
- **Would change my mind:** a Security objection to that UUID, or to this reading of I2. Security reviewed D5, not this, so it needs their check.

### Per-request lookup under RLS

Run as `nava_app` with FORCE RLS on the token, installation and principal tables. Data: 200 tenants, 22,990 tokens, 1,045 installations, 21,045 principals, one tenant 10 times larger than the rest. Container limited to 1 CPU.

| Variant | Plan | Buffers |
|---|---|---|
| D5, query has `WHERE token_hash = $1` | Index Scan on the hash key | 4 |
| D5 with N1 and N4 (no predicate possible) | BitmapOr of a `tenant_id` index and the hash key | 4 |
| The same, 2 tenants with 20,000 tokens each | Same plan, no sequential scan | 4 |
| **Tenant id in the token: token, tenant, installation and principal in one join** | Index Scan on `(tenant_id, token_hash)`, then one-row joins | **12 for the whole check** |

- **`confirmed`:** every variant uses an index. `byteaeq` and `uuid_eq` are leakproof, so RLS does not block the index.
- **If D5 stays, N4 has a side effect.** Without SELECT on `token_hash`, the query can't name the hash, so only the policy filters it. If a tenant is set by mistake, it returns that tenant's whole token list (111 rows in my test). Fail unless exactly one row comes back.
- DM-2 needs SELECT on `token_hash`, so it can't be combined with N4. `external_session` already grants this.

### Q5: one table or two

**Use `scoped_token` for `api` only in v1, and don't promise the other audiences a place in it.** Keep one token format, one resolver and one scope gate; the token's prefix tells the resolver which table to read.

- **Cleanup:** a unique hash rules out partitioning by expiry. PostgreSQL refuses it: "must include all partitioning columns". Short-lived rows could then only be removed by row-by-row DELETE.
- **Volume (estimate):** a row took about 350 bytes with its indexes. At an assumed 50 invocations a second, kept 24 hours after expiry, that is 4.3 million rows and about 1.5 GB, sharing a table with a few keys per app.
- **Privilege:** the worker would need INSERT on the table that holds 90-day keys, with only a policy to stop it. A separate table needs no such grant.
- **Splitting later is cheap:** short-lived tokens expire, so there is nothing to migrate.

So `audience` gets `CHECK (audience = 'api')`, `installation_id` becomes `NOT NULL`, and ADR-012 keeps the table name `agent_run_token`. U3 then decides only Epic 13's own storage.

### `principals` and policies

| # | Finding | Change |
|---|---|---|
| **DM-3** | I agree with TA-5: group sync would **not** disable apps, because it reads only rows with a Keycloak id. Today's policy does show it app rows (50 visible, 0 in its query) | Keep the policy change, correct the reason. CI-P7 would pass without the change, so also assert that `nava_groupsync` sees 0 app rows |
| **DM-4** | `nava_app` has no INSERT on `principals` today, and `synced_at` is NOT NULL | Grant INSERT on `tenant_id, id, kind, enabled, display_name, synced_at` only. New INSERT and UPDATE policies with `kind = 'app'` |
| **DM-5** | `GET /principals` hides a disabled principal unless `deleted_at` is set, and labels every non-external kind `user` (`internal/server/principals.go:29`). An uninstalled app would lose its name; a live one would look like a person | Uninstall sets `deleted_at`, which needs a column grant. That also makes publish refuse rules naming the removed app. Add the label `app` |
| **DM-6** | §1 and D5 count one new allow-list entry. The purge needs two more (SELECT and DELETE for `nava_purge`) | List all of them for the CTO's sign-off: three with D5, two with DM-2 |

**`confirmed`:** the new `principals` checks can go online: add them `NOT VALID`, then validate in a second migration, as `20261221170000` and `20261221170100` did. The group-sync policy must ship no later than the first app row.

### Table details for rev 1

- **Missing index:** `(tenant_id, installation_id)` on `scoped_token`, for listing and counting an installation's tokens. For the largest tenant (1,100 tokens) it cut the read from 148 to 27 buffers.
- **Security N2 `confirmed`:** the three-column foreign key refused a user's principal on an app's installation. It needs `UNIQUE (tenant_id, id, principal_id)` on `app_installation`.
- **90-day check:** write `interval '2160 hours'`. "90 days" can be an hour longer across a clock change, as `20261224110000` notes for sessions.
- **Rotation:** say which column ends the old key. I suggest shortening `expires_at` and keeping `revoked_at` for revokes. The handler must never lengthen `expires_at`.
- **`last_used_at` (Security N3):** update it at most once an hour, and leave it unindexed.
- **Purge `confirmed`:** it uses the `(expires_at)` index.

**Index set with DM-2:** the primary key, `(tenant_id, token_hash)`, `(tenant_id, installation_id)` and `(expires_at)`. Each token insert therefore writes four index entries, which is negligible at a few keys per app.

**For the re-check I need only DM-1 resolved.**

RESULT: DONE
VERDICT: CHANGES
