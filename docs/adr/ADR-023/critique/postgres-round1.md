<!-- Archived from TICK-1325 comment 01a2ac85-eea5-7541-9df5-bf76cafb09e5, 2026-12-25T09:26:28Z. Mention links are shown as plain names. -->

## Critique, round 1 (Postgres & Data Modeling): RFC-049 rev 0

**VERDICT: CHANGES.** The two-table layout is right, but two items block. The row lock doesn't fully fix key rotation running beside `Replace`, and `nava_rekey` lacks a read that §4 depends on. Both fixes are small, and neither changes the tables.

**Q4: no objection** to the two tables, the foreign key on `version`, or the audit exemption. I'd drop one index (N1).

**Basis:** I ran two real sessions per case on PostgreSQL 16.10 in Docker, using the RFC's own `store.sql` and roles. This tested correctness only and gives no timings. Scripts and output are attached.

### Blocking

**B1 · Rotation and `Replace` can deadlock, even with the row lock (§3, §4 step 4).**
- **Why the RFC's test missed it:** in T11, `Replace` writes a wrap for the old key. After step 3 it writes one for the **new** key, the same one rekey is adding.
- **What happens:**
  1. `Replace` locks the secret's row.
  2. Rekey inserts its `new` wrap, then waits for that row because of the foreign key.
  3. `Replace` inserts its own `new` wrap and waits for rekey.

| Case | Result |
|---|---|
| T15a: `Replace` inserts its wrap soon after | Deadlock, 3 of 3 runs. Rekey is cancelled; the customer waits up to about 1 s |
| T15d: `Replace` pauses 1.5 s first | Deadlock, 3 of 3 runs. **The customer's request is cancelled** (`40P01`), which breaks CI-K5 |
| T16a: a **delete** without the row lock, while rekey's wrap is uncommitted | The customer's delete fails (`23503`). The RFC gives the lock to `Replace` only |
| T17: a drop holding wraps of two secrets, against one transaction replacing both | Deadlock |

- **Corrects the Technical Architect's R4:** one secret per transaction is needed, but isn't enough. Rekey does hold one lock (its new wrap) while it waits for another. Their single-statement `--drop` over the whole table also conflicts with R4.
- **Fix, to write into §3 and §4:**
  1. `Replace` **and `Delete`** lock the `tenant_secret` row first (T16b passes).
  2. Rekey and drop handle **one secret per transaction** (T17b passes).
  3. Each of those transactions starts with `SET LOCAL lock_timeout = '200ms'`. That is below PostgreSQL's 1 s deadlock check, so rekey always gives way first (T15b and T15e pass).
  4. Rekey treats `55P03`, `40P01` and `23503` as "skip, try again next pass".
- **Alternative that also passes (T15c):** one advisory lock taken by every writer. I prefer the timeout, because only rekey has to remember it.
- **Tests:** add T15d, T16a and T17 to CI-K5.

**B2 · `nava_rekey` can't do what §4 asks of it.**
- `status --by-tenant` must list tenants **and kinds**, but `kind` is only in `tenant_secret`, where §5 gives this role nothing. It fails with `permission denied` (T18). This is the command you'd run after a key leak.
- A secret with **no wrap at all** can be committed, and rekey can't see it (T19). `status` would then report 0 problems for a secret nobody can open.
- Security's B1 (separate inbound and outbound keys) needs `kind` too, to know which secrets should have which new key.
- **Fix:** grant `SELECT (tenant_id, id, kind, version)` on `tenant_secret`, with a fourth allow-listed policy, `FOR SELECT TO nava_rekey USING (true)`. `status` then counts from `tenant_secret` and also reports secrets with no wrap. With this grant, `nava_rekey` still can't read `ciphertext` (T21).
- §2 D1, §4 and §8 need new wording: "no access to the **values**", and four policies instead of three.

### Non-blocking

| # | Finding | Change |
|---|---|---|
| **N1** | The index `(kek_id, tenant_id, secret_id)` isn't needed. With 20,000 secrets and about 30,000 wraps, a 100-row rekey batch reads 290 buffers with it and 418 without, using the primary key. The index was 2.8 MB at 40,000 wraps and is written on every `Put` and `Replace` | Drop it. Rekey pages by `(tenant_id, secret_id)` |
| **N2** | The audit exemption is safe for confidentiality, but `nava_app` can delete a secret's wraps with no audit entry, which makes that secret unusable | Keep the exemption. Put this in its reason in `db/audited-tables.yaml`; B2's "no wrap" count detects it |
| **N3** | D8 and CI-K7 disagree. The commit check needs an entry for `tenant_secret`, and an audited owner needs its own | CI-K7: one entry **per audited row changed** |
| **N4** | D5 moves the old webhook secret into `previous`, but doesn't say what happens to the secret already there | Delete it in the same transaction, or it is orphaned |
| **N5** | Nothing in the database stops two owners from sharing one secret | `UNIQUE (tenant_id, credential_ref)` on each owner column. It also serves the foreign-key check when a secret is deleted |
| **N6** | Three changes touch existing tables: a new `kind`, the new audit subject type, and the foreign key on an existing AI model table | Add each constraint `NOT VALID`, then `VALIDATE` it in the next migration, with `lock_timeout` set, as `main` already does |

### Results for the other reviewers' items

| Item | Result |
|---|---|
| Technical Architect T12 (`REPEATABLE READ`) | `Replace` fails with `23503`, so **R1's guard is needed** |
| T13 (stale replica during drop) | The guarded drop leaves `old@v2` in place. I tested Security's stricter form (`n.kek_id = $target`), one secret at a time |
| T14 (rekey after `Replace` has inserted) | Passes: rekey waits, adds nothing and raises no error |

### Confirmed

- **Foreign key on `version`:** worth its extra unique index (1.3 MB at 20,000 secrets). It is what refuses an outdated wrap, and it means every stored wrap belongs to the current version.
- **Row-level security:** the policies match the form used on `main`. The tenant filter is index-backed: as `nava_worker`, `Load` uses `(tenant_id, id…)` indexes on both tables and reads 7 buffers. Run it as one statement, so the value and its wrap always match.
- **`nava_app` grants:** enough for `SELECT … FOR UPDATE`, and they still hide both encrypted columns.
- **Pre-upgrade check (D14):** it can read every tenant's pins with no new grant, because `internal/preupgrade` already runs as the superuser.

**Would change my mind:** on B1, a lock order that passes T15d without a timeout or a shared lock; on B2, another source for `kind` and for secrets with no wrap.

RESULT: DONE
VERDICT: CHANGES
