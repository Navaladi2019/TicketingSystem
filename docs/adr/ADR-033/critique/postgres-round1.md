# Postgres & Data Modeling Specialist, round 1

> Copied from TICK-1998, comment `01a2cf3f-4e6e-7bfd-a6be-c60e055dde57`, 2027-01-01. Attached scripts and output are in [`../spikes/`](../spikes/README.md).

**Postgres critique, round 1: changes needed.** The new tables keep tenants apart, and the removal order works. Three problems block; each has a small fix.

**Your questions**

| Question | Ruling |
|---|---|
| **Q3 · extra key on `comments`** | **Keep it.** It adds 167 bytes of log (25%) and about 110 bytes of index per comment, and nothing to ticket saves. The database then refuses a public file on an internal note |
| **Q3 · quota as a sum under a lock** | **Right, with conditions.** Lock and sum must be two statements: as one, two uploads reached 120 against a limit of 100. Also limit files per tenant, starting at 50,000, because the sum reads every row (5.1 ms at 20,000 files) |
| **Can the quota lock hold up ticket saves?** | **Not directly, but yes through the connections:** P2 |
| **Tenant isolation** | Holds. Rows naming another tenant's ticket, comment or id were all refused |
| **Removal order** | Holds. One more index cuts the attachment check for 5,000 deleted comments from 2,770 to 113 ms |

**Blocking, all three reproduced**

| # | Problem | Fix |
|---|---|---|
| **P1 · a new file can be lost** | If an upload finishes just as its hour runs out, the hourly cleanup can delete the stored file while the ticket still shows it | The cleanup first marks the file as its own, which needs one more database right. An upload that finds its file marked attaches nothing |
| **P2 · ticket saves can stop for everyone** | Uploads waiting for the quota lock each hold one of the 20 connections all tenants share. With 19 waiting behind a stalled one, another tenant couldn't connect | At most 2 reservations per tenant at once per process, checked before taking a connection. Wait at most 500 ms, then answer 429 |
| **P3 · a legal hold can be ignored** | The cleanup has no right to read the hold. If that right is added without a matching row rule, a "no hold found" check lets it delete held files | Require a tenant that is confirmed as not on hold, the form ADR-022 already uses. If anything is missing, nothing is deleted |

**For the Solution Architect:** under a legal hold, deleting files never frees quota, so users could notice the hold, which D14 rules out. The critique has a fix (N1), the missing rights and indexes, and three tests to add.

**For Security:** B1's hashes and B2's separate quota both fit these tables. The key you wanted stays in the database.

**How tested:** a small model of the tables on PostgreSQL 16.10 (2 CPUs, 20 tenants, up to 20,000 files), not the full schema. Times are single runs, not benchmarks. I tested the fixes for P1 and P3, except P1's new expiry time for each upload attempt. For P2 I tested only that not waiting for the lock keeps connections free, not the limits themselves.

VERDICT: CHANGES
RESULT: DONE

---

## Attached critique

## Critique round 1: Postgres & Data Modeling Specialist (RFC-067 rev 0)

Checked against `main` at `fe750b639`.

**In short:** the tables keep tenants apart and the visibility key is worth its cost. Three items block: purge can delete a file that has just been uploaded (P1), waiting for the quota lock can stop ticket saves for every tenant (P2), and purge can't read the legal hold, where the obvious fix deletes held files (P3).

**How tested:** PostgreSQL 16.10 in Docker, limited to 2 CPUs of an i7-1260P, 256 MB shared buffers. 20 tenants; the largest has 5,000 tickets, 20,000 comments and up to 20,000 files. This is a small model of the RFC's tables with forced RLS, queried as non-owner roles. It isn't the full migrated schema, and has no audit triggers. Times are single runs on small data, not benchmarks. Scripts and full output: `RFC-067-postgres-evidence.txt`.

### Rulings on Q3

**Visibility key on `comments`: keep it, as proposed.**

| | Without | With |
|---|---|---|
| Write-ahead log per comment (200-byte body, audit entry not included) | 663 bytes | 830 bytes (**+167, 25%**) |
| Index size per comment | – | 110 bytes as inserted, 81 rebuilt |

- **Who pays:** comment inserts only. Ticket saves don't write `comments`.
- **What it buys:** the database refused an internal comment with a public file, a comment of another ticket, and another tenant's comment. A check in code would have to be repeated by every later writer.
- **Narrower form rejected:** `(tenant_id, id, visibility)` is 63 bytes as inserted, but no longer proves the comment is on the same ticket.
- **Build:** `CREATE UNIQUE INDEX CONCURRENTLY` in a migration of its own. A foreign key can use that index directly; no constraint is needed on `comments`.
- **Also put this key on `attachment_uploads`.** Otherwise a wrong `comment_id` is found only after the file was sent.

**Quota as a sum under a lock: right, with four conditions.** No counter table now.

1. **Lock and sum are two statements,** in a READ COMMITTED transaction. In one statement the sum uses a snapshot from before the lock. With a limit of 100 and two reservations of 60, one statement stored **120**; two statements stored **60**.
2. **Waiting is bounded:** P2.
3. **The number of files per tenant is limited too.** The sum reads every row, and 10 GiB of 1 KiB files is 10 million rows. Start at 50,000 files per tenant, counted in the same query, changeable by the operator.

| Files | Pages read | Time |
|---|---|---|
| 2,000 | 41 | 0.55 ms |
| 20,000 | 336 | 5.1 ms |

4. **No index for the sum.** With an index covering `size_bytes` (41 bytes per row), PostgreSQL still chose the same plan at 20,000 files.

**Look again** when a tenant needs more than 50,000 files: then a counter row per tenant, updated in the same transaction. 50,000 wasn't measured.

**Security's B2** fits: a fixed column on `file_objects` saying whether an outside user uploaded it, and two sums under the same lock. Outside users are checked against their own part only.

### Blocking

**P1 `blocking` · Purge can delete a file that has just been uploaded.**
- **Scenario:** a reservation passes its hour while the upload is finishing. Purge lists it as expired and deletes the object. The upload commits. Purge's row delete then matches nothing, because the row is now `stored`.
- **Result, reproduced:** the person sees `contract.pdf` on the ticket, and the object is gone. No error appears until the scan or a download.
- **Why rev 0 can't avoid it:** purge has SELECT and DELETE only, so it can't claim a row first. `UPDATE` and `SELECT … FOR UPDATE` were both refused with "permission denied".
- **Fix:**
  1. Purge gets `UPDATE (state)`, with a policy that allows only expired `reserved` → `doomed`. It commits that, then deletes the object, then the row. Its DELETE policy covers `doomed` only.
  2. Finishing an upload updates `WHERE state = 'reserved'` and **must match one row**. If not, everything rolls back and nothing is attached.
  3. Each attempt sets its object's `expires_at` to `attempt_until`, 11 minutes after it starts. An upload started in minute 59 otherwise outlives its reservation, and the store could receive the object after purge deleted it. That object would have no row.
- **Fix tested (1 and 2):** in both orders exactly one side won, and purge couldn't touch a `stored` row. Point 3 wasn't tested.

**P2 `blocking` · Waiting for the quota lock can stop ticket saves for every tenant.**
- **The lock itself doesn't touch tickets.** Ticket saves never take it. With a reservation's transaction open, an update of the same ticket finished in 1.4 ms.
- **The waiting does.** Each waiting reservation holds a database connection. `nava-core`'s main pool has 20 for all tenants (`docs/budgets.md`), and the platform sets no lock time limit (`internal/tenancy/locktimeout.go`).
- **Scenario, reproduced with a limit of 20 connections:** one transaction of tenant 1 holds the lock for 6 s and 19 more reservations wait. All 20 connections are taken, and tenant 2 can't connect to save a ticket. In production it would queue for a connection instead.
- **Likelihood:** low in normal use, because the lock is held for milliseconds. One stalled transaction is enough.
- **Fix:** at most 2 reservations per tenant at once in each `nava-core` process, **checked before taking a connection**. The lock wait is limited to 500 ms with the existing `QueueUnderLockTimeout`. Beyond either, 429 with `Retry-After`. Both numbers are starting values. §5's "transfers at once" doesn't cover this, because it counts `PUT` and not `POST`.
- **One wait remains:** the daily date sweep locks tickets with `FOR UPDATE` and waits for a reservation on the same ticket. Short once the above holds; accepted.

**P3 `blocking` · Purge can't read the legal hold, and the obvious fix deletes held files.**
- `nava_purge` has no right on `tenants` today (`db/grants.yaml`), so D14's policy stops purge with "permission denied for table tenants".
- **The trap:** add the right but not a policy on `tenants`, and write the rule as "no hold exists". Purge sees no tenant rows, so it finds no hold. **Reproduced: purge saw the held tenant's file as deletable.**
- **Fix:** the rule must require a tenant that is allowed: `EXISTS (… tenants t WHERE t.id = tenant_id AND NOT t.legal_hold AND t.state IN ('provisioning','active','suspended','abandoned'))`. This is ADR-022 D2's form. Without a policy it shows nothing; with one, only files that aren't held. Both tested.
- **Also:** purge needs SELECT on `tenants (id, state, legal_hold)` and a pinned policy there. It reads the hold again directly before each object delete, as ADR-022-A2 does, because the database can't stop a delete in the store.
- **Test:** CI-12 must also run with the `tenants` policy removed, and purge must then delete nothing.

### Non-blocking, for the ADR

| # | Point | Change |
|---|---|---|
| **N1** | **A hold becomes visible.** The quota counts deleted files until purge removes them. Under a hold that is never, so a full tenant deletes files and gets no space back. D14 says users notice nothing | Save `doomed_at`, and stop counting a deleted file 2 hours after it. The operator gets an alert on the real stored size |
| **N2** | The rights are incomplete. ADR-001 A.3 lists purge only | Also list `nava_worker`: UPDATE of the scan columns on `attachments` and of `state` on `file_objects`. And `nava_app`: UPDATE of named columns only, never `visibility`, `record_id`, `comment_id` or `object_id` |
| **N3** | Three indexes are missing | `attachment_uploads (tenant_id, record_id)` for the 50-file limit: 3 pages instead of 35 at 2,000 rows. `file_objects (expires_at) WHERE state <> 'stored'` for purge: 2 pages instead of 336; doomed rows need an `expires_at` too. `attachments (tenant_id, comment_id) WHERE comment_id IS NOT NULL` for removal, below |
| **N4** | The 50-file limit has the same race as the quota | Count attachments and open reservations under the same lock |
| **N5** | `file_objects` names no foreign key | `tenant_id` references `tenants` |
| **N6** | Security's B1 hashes | One `bytea` of at most 800 bytes on `attachments`, with a CHECK on its length. The list query must not read it |

### Tenant removal

- **Order holds.** `attachments` and `attachment_uploads` come before `comments`, `records` and `principals`; `file_objects` only before `tenants`. ADR-022 D9 computes this from the foreign keys. Comments first was refused by the database.
- **Objects before rows is right.** Purge must not run on that tenant meanwhile: P3's state list ensures it.
- **The scan's workflow id must start with `t:<tenant id>:`.** ADR-022 D10 finds running workflows by that prefix. The RFC doesn't say so.
- **Speed:** each deleted comment or ticket makes PostgreSQL look for attachments. Right after the attachments were deleted, those lookups read the dead rows.

| Deleting 5,000 | Time in the attachment check |
|---|---|
| Comments, as in rev 0 | 2,770 ms |
| Comments, with N3's index on `comment_id` | **113 ms** |
| Tickets, as in rev 0 | 2,731 ms |

For tickets, making `attachments_record` a full index instead of a partial one should help in the same way. I didn't test that. It belongs to ADR-022 R8's budget and doesn't block.

### Confirmed

- **Tenant isolation:** as tenant 1, rows naming tenant 2's ticket, comment or `tenant_id` were all refused. The first two by foreign keys, the last by RLS.
- **List and count:** served by `attachments_record`, 8 pages for a ticket with 5 files among 20,000.
- **No foreign key on `object_id`:** right, because the object's row goes first.
- **Ticket row untouched (D16):** a reservation takes only a shared key lock on it.
- **Online migration:** the tables are new and empty. Their foreign keys lock `records`, `principals` and `comments` briefly, within the migrations' 5 s limit. No existing table is rewritten.

### Tests to add to §11

| # | Must show |
|---|---|
| **CI-25** | Purge and a finishing upload, in both orders: either the file and its object exist, or neither does |
| **CI-26** | 30 reservations of tenant A while its quota lock is held: tenant B's ticket save succeeds, and A's extra requests get 429 |
| **CI-27** | A foreign-key or RLS refusal for each of the five wrong-row cases tested here, on the real schema |

**VERDICT: CHANGES** (P1, P2, P3)
