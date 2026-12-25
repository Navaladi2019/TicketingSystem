<!-- Archived from TICK-704 comment 01a2af4c-1175-7af4-bd0f-44924568adc2, 2026-12-25T22:22:07Z. Mention links are shown as plain names. A note on a stale lock file in the shared repository cache is left out. -->

## Critique — round 1 (Postgres & Data Modeling)

**The two-table shape holds. Two points are blocking, both with small fixes.** The purge needs one index on `created_at`; without it, every hourly run reads the whole table.

I read `main` at `30adf313` and ran a functional spike on PostgreSQL 16.10 (container with 1 CPU and 1 GB, on a shared laptop). It used cut-down tables with forced row-level security and our database roles, not the real migrations or PgBouncer. It isn't a load test. SQL and output are attached.

### Blocking

**DM-1 · The call record doesn't say which connection was called (D5, D6).**
- **Cause:** the primary key, the `operation` column and the D5 key all leave the connection out, and the RFC doesn't define what `request_hash` covers.
- **Failing case:** an app has connections `jira-eu` and `jira-us`, both with an operation `create_issue`. One run calls both with `call_key = 'ticket-42'` and the same body. The second call finds the first one's row, returns `201, replayed: true`, and is never sent.
- **Fix:**
  1. Add `connection_id` to the row and to the D5 key. It needs no foreign key.
  2. Define `request_hash` as SHA-256 over connection id, operation, and the values and body the app supplied. Leave out the built URL, so an admin's edit between retries doesn't look like a different request.
  3. Keep the primary key as it is. The same `call_key` on another connection then gives `call_key_reused`, which is visible and sends nothing.

**DM-2 · Creating a connection while the app is uninstalled leaves the connection and its key behind (D1, CI-C10).**
- **Cause:** uninstall keeps the `app_installation` row, so the foreign key still passes.
- **Tested:** the create read `enabled`, uninstall committed, then the create committed. Result: state `uninstalled`, **1 connection left**. With the installation row locked first: **0 left**.
- The limit of 10 connections per installation is also a count that nothing serializes.
- **Fix:** every connection write starts with `SELECT state, scopes … FROM app_installation … FOR NO KEY UPDATE`, then checks and counts.
- **This is also the lock that Security's B2 asks for.** It conflicts with ADR-025 D15's `UPDATE`, so the two serialize. It needs no `version` bump on the installation, so its `ETag` doesn't change and it needs no second audit entry.
- **Test:** add this case to CI-C10 with two real transactions.

### How the purge finds old rows

DM-3, **non-blocking, but it belongs in the DDL:** add a plain index on `(created_at)`, as `external_challenge` has. It doesn't lead with `tenant_id`, because the purge covers all tenants.

Data: 500,000 rows, 200 tenants, half the rows in one tenant, 2,967 rows past 7 days. Run as `nava_purge`:

| Purge batch | Without the index | With it |
|---|---|---|
| Last batch of a run, nothing left to delete | Seq Scan, 9,616 buffers | Index Scan, 69 buffers |
| Full batch of 1,000 | 5,020 buffers | 1,094 buffers |

- **Cost:** 11 MB, on top of 75 MB of table and 54 MB of primary key, and one more index entry per insert. Storing the result adds none: all 19,995 test updates were heap-only (HOT) at the default fillfactor.
- **Size:** about 290 bytes a row with both indexes. One tenant at 120 calls a minute for 7 days is 1.2 million rows, about 350 MB, per worker process (C3).
- **`confirmed`:** with the age check inside both policies, `nava_purge` saw and deleted only old rows, even with no `WHERE` clause.
- **Policy text:** `USING (created_at < now() - interval '168 hours')` in both. "7 days" can be an hour shorter across a clock change. When ADR-022's story lands, both also gain its tenant-state clause (D2).

### Grants

DM-4, **non-blocking:** "reads and writes" is too loose for the catalogue gate.

| Role | Grant |
|---|---|
| `nava_app` on `app_connection` | SELECT, INSERT, DELETE. UPDATE on named columns only, never `tenant_id`, `id`, `installation_id` or `connection_key`, so no bug can move a key to another app |
| `nava_worker` on `app_connection_call` | SELECT. INSERT **without `created_at`**, so the database clock starts the 7 days. UPDATE on the result columns only |
| `nava_purge` on `app_connection_call` | DELETE. SELECT on the four key columns and `created_at` only |
| `nava_worker` on `app_installation` | **Missing from the RFC:** SELECT `(tenant_id, id, state)`, for D1's `enabled` check |
| `nava_worker` on `tenant_secret` | **Missing:** its policy lists the outbound kinds, so it must gain `connection`. Otherwise every load returns "not found" |

### Table details

| # | Label | Finding | Change |
|---|---|---|---|
| **DM-5** | non-blocking | `call_key` has no length limit. A 6,400-byte random key failed with a raw index error (maximum 2,704 bytes) | `CHECK (octet_length(call_key) BETWEEN 1 AND 128)`, and refuse it earlier with `invalid_parameter` |
| **DM-6** | non-blocking | The row keeps only the HTTP status. A call that failed with `response_too_large` would replay as a plain 201 | Add `outcome`, our closed code, and replay it. CHECK that `done` always has an outcome |
| **DM-7** | non-blocking | `pg_column_size` measures compressed size: 500,009 bytes of JSON counted as 5,745 | Write the 64 KiB limit as `octet_length(operations::text) <= 65536`, as `audit_log` does |
| **DM-8** | non-blocking | `access_change_request` also changes, but the RFC lists only two tables | List action `connection`, the connection id and version, the definition **itself** (the approver must see it, so a hash isn't enough), and what Security's B2 adds |
| **DM-9** | non-blocking | ADR-022 D16 fails CI for an unlisted tenant table | `app_connection`: exported without `credential_ref`, `delete: rows`, `external: [secrets]`. `app_connection_call`: `export: none`, `delete: rows` |

### What the other reviews' fixes need from the tables

- **Technical Architect N1 (call never sent):** use a state `not_sent`, not a delete, because the worker has no DELETE grant. A retry must claim the row with `UPDATE … SET state = 'started' WHERE state = 'not_sent'` and send only if it changed one row.
- **Technical Architect N3 (`keep` values):** the row would then hold tenant content. That ends its audit exemption's stated reason, and the export decision in DM-9 needs another look. I'd record the limitation instead.
- **Security N1 (clear the key):** the RFC's CHECK forbids it. Change it to "scheme `none` has no credential", and treat a missing one under any other scheme as "key needed".
- **Security B3 (suspend after a hit):** the worker needs UPDATE on one `suspended_at` column of `app_connection`. That table is audited, so the worker must write an audit entry in the same transaction.

### Confirmed

- **Keys:** every unique key and foreign key leads with `tenant_id`. The two unique keys on `app_connection` also cover both foreign keys, so **it needs no further index**.
- **At most once:** two overlapping inserts of the same call left one row. The second waited, then inserted nothing.
- **Lookup:** the worker finds a call by primary key in 4 buffers under row-level security.
- **No foreign key from the call row to the connection** is right, for the RFC's reason.

**For the re-check I need only DM-1 and DM-2 resolved.**

RESULT: DONE
VERDICT: CHANGES
