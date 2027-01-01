---
type: rfc
id: RFC-067
title: "How files attached to tickets are stored, checked and deleted"
status: "FINAL TEXT (rev 1 with the CTO's rulings after the re-check)"
date: 2027-01-01
issue: TICK-1998
author: Solution Architect
reviewers: "Technical Architect; Security & Multi-Tenancy Reviewer; Postgres & Data Modeling Specialist"
code: "main at 347af55b"
---

# RFC-067: files attached to tickets

> **Invariants: check incomplete.** The project description is empty. I checked against I1–I9 in [[ADR-001-platform-blueprint]] instead (§8).
> **Final text.** Rev 1 plus the rulings after the re-check. What changed and why: §13. The decision is [[ADR-033-ticket-attachments]]; if the two differ, the ADR wins.
> **Erratum [[ADR-033-E1-what-the-plan-check-settled]] (PROPOSED 2027-01-01).** Once accepted, it corrects D17 and sections 3, 4.3, 5 and 6.

**What changes:** people can attach files to a ticket, or to a comment on it. Each file is checked for viruses before anyone can open it.
**Why:** tickets need screenshots, contracts and identity documents. Today the product can't store a file.
**What you'll see when it's done:** you add a file to a ticket and it shows "Being checked", then a download button. A customer never sees, or sees counted, a file on a staff-only note. An infected file can't be opened by anyone.
**Codes used below:**
- **Store** = the program that keeps the files; it speaks **S3**, the common protocol for file storage. **Object** = one file in the store. **Scanner** = ClamAV, an open-source virus checker; **`clamd`** is its server program.
- **`nava-core`** = our API. **`nava-worker`** = runs background steps for **Temporal**, our workflow engine. **`nava-purge`** = deletes expired rows every hour. **`nava-offboard`** = the designed, not yet built, command that removes a tenant. `nava_app`, `nava_worker`, `nava_purge`, `nava_offboard` = their database roles.
- **Tenant** = one customer organisation. **Outside user** = a tenant's own customer. **Internal note** = a comment only staff with the right `internal` see. **RLS** = the database's own tenant filter. **Outbox** = our table of work to hand to Temporal.
- **ADR-004** audit log. **ADR-007-A2** widget. **ADR-011** inbound mail. **ADR-017** outside users. **ADR-021** moving tenants between copies of the platform. **ADR-022** tenant removal. **ADR-027** encrypted connections. **ADR-028** environments. **ADR-029** support access.
- **Block** = 1 MiB of a file. **Staff**, **outside user** = the two groups whose limits are kept apart. **EICAR** = a harmless test string that every virus checker must detect. **Zip64** = the ZIP format for large archives.
- **D*n*** decisions, **R*n*** risks, **CI-*n*** tests, **SP-F*n*** spikes, **Q*n*** questions, all in this file.

## 1. Summary

- **Download and upload go through our API, and access is checked on every request.** No signed links. They can't meet the security condition (§4.1).
- **Store: Versity S3 Gateway by default, behind a small S3 interface.** An installation can use its own S3-compatible store instead. Apache-2.0, one process that writes to a plain folder, no paid vendor. SeaweedFS is the runner-up. MinIO, which the epic names, is archived and gets no security fixes.
- **Every 1 MiB block is checked before it is sent.** If the store returns another file, by fault or attack, none of it reaches the person.
- **Scanner: ClamAV, plus our own opening of ZIP archives,** because ClamAV misses malware in some of them. If the scanner is down, files wait and stay closed.
- **Limits are kept separate for staff and outside users,** so a customer can't work out that an internal file exists, and can't block staff.
- **The database records every object before it is written and until after it is deleted.** So a crash leaves nothing untracked.
- **The ticket isn't touched:** no new version, no conflict on open pages, and no added step when a ticket is saved.
- **Main cost:** a store without copies on other machines (R8), and a scanner that needs about 4 GiB of memory.
- **SP-F2 doesn't hold up the decision** (§9). It needs a CPU slot from the owner before the content routes are built.

## 2. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1 · through the API** | `nava-core` streams files in both directions. The store has no public address. Access is checked when an upload is reserved, when its content starts, when it finishes, and at the start of every download | A right removed a second ago must count. A link that works by itself can be forwarded |
| **D2 · two-step upload** | `POST` reserves (name, size, visibility). `PUT …/content` sends the raw bytes. The reservation is bound to tenant, ticket and person; no upload token exists, the normal sign-in is used | Refuses too large, wrong type and over quota before any byte is sent. File names stay out of URLs and logs |
| **D3 · store** | **Port and adapter.** The port is `files.Store` in `internal/files`; the first adapter is `internal/files/s3store`. Chosen per installation, by configuration (§4.2 "Another store"). Operations: put, get, head, delete, list by prefix, and list and cancel unfinished uploads (purge and removal only). Default: **Versity**. We never start a multipart upload, sign a link, or use versioning or expiry rules | A smaller contract is easier to replace. Versioning would keep "deleted" files |
| **D4 · object key** | `t/<tenant id>/<random object id>`. Built from the transaction's tenant and the row's id, **never stored as text and never taken from a request**. Each attempt gets a new id, written with `If-None-Match: *` | A row can't point at another tenant's object. A retry can't overwrite a file |
| **D4a · checked blocks** | The upload saves one SHA-256 per block on the `attachments` row. A download reads a block, checks it, then sends it. The first block is checked before any header is sent | A store that is broken into can't send tenant B's file to tenant A |
| **D5 · three tables** | `file_objects` (what exists in the store), `attachment_uploads` (reservations), `attachments` (what people see). §3 | Later users of the store share the first table only |
| **D6 · who may attach** | Whoever may add a comment of that visibility: the same check, `AddComment`'s. An internal file needs `internal`. Outside users: public only, own or shared tickets as in ADR-017 and ADR-017-A1 | One rule, one function, no second access model |
| **D7 · who sees it** | List, count, download, `PUT` and `DELETE` use one function, **first**. Another person's reservation is "missing". Missing, other tenant's, unreadable ticket, and internal without the right all get `getRecord`'s 404, byte for byte. The count covers only what the caller sees | No hint that an internal file exists |
| **D7a · not in the ticket's history** | Attachments don't appear in `getRecordHistory` in the first version, for anyone. The file list shows who added a file and when; the audit log has the rest | History is readable by customers. It is also capped at 500 entries and refuses to load beyond that |
| **D8 · files on comments** | `comment_id` is optional. Only the comment's author may attach, within 1 hour. The file takes the comment's visibility, enforced by a foreign key (§3) | An internal note's file can't be made public by mistake |
| **D9 · scan first** | New Temporal workflow `nava.file_scan`, id `t:<tenant id>:…`, started through the outbox in the transaction that finishes the upload. The worker checks the blocks, opens ZIP archives itself, and sends the file and every member to ClamAV. Only if all are clean is the file `ready`. **Anything else stays closed.** §4.3 | Fails closed. ClamAV calls malware in Zip64 archives clean (tested) |
| **D10 · scanner down** | Uploads are still accepted. The scan retries for 7 days, at most 5 minutes apart. An alert fires after 15 minutes. After 7 days the file is `blocked`, reason `scan_unavailable` | A scanner restart doesn't lose anyone's file |
| **D11 · limits** | 25 MiB per file. Files per ticket, storage and simultaneous uploads are counted **separately for staff and for outside users**. Types from a fixed list. §5 | An outside user's answers don't depend on staff files, and neither group can block the other |
| **D11a · daily limit** | What a tenant uploads in one day (UTC) is limited too, per group: 10 GiB for staff; 2 GiB for outside users together and 500 MiB for each. **Deleting a file, or not finishing it, doesn't give the day's amount back.** §3 "Daily limit" | Under a legal hold deleted files stay on a disk that all tenants share. Without this, one tenant could fill it |
| **D12 · safe download** | Always `application/octet-stream`, `Content-Disposition: attachment`, `nosniff`, `Content-Security-Policy: sandbox`, `no-store`. §5 for previews | An uploaded page can't run as ours |
| **D13 · delete** | The uploader may delete their own file while they can read it. Staff with `write` on the ticket may delete any file they can see. It disappears at once; the object goes at the next purge run, hourly | A file on the wrong ticket must be removable. Comments can't be deleted today; files can |
| **D13a · downloads are logged** | One audit entry per download: action `read`, subject `attachment`, with ids and person, no file name. **Committed after the first block is checked and before any byte is sent.** If it can't be written: 503, no bytes. Previews count | After a stolen account, a tenant can say which documents were opened |
| **D14 · legal hold** | While `tenants.legal_hold` is set, purge keeps every object of that tenant. **A deleted file stops counting toward the limits at once, with or without a hold.** Users notice nothing | A hold that only stops tenant removal would let users destroy evidence |
| **D15 · tenant removal** | `nava-offboard` exports the files, deletes every object under the tenant's prefix, and can't report success until a listing is empty. §6 | Today's removal design has no step for files |
| **D16 · ticket untouched** | No change to the ticket's row, `version` or `updated_at`, and no `record.changed` event, exactly as comments | Open pages get no conflict. Ticket save has 2.8 ms of its 50 ms left (`docs/budgets.md`) |
| **D17 · off by default** | Without a configured store, the routes answer `501`. Without a passed store check, `POST` does; files already stored can still be downloaded and deleted. A tenant administrator switches attachments on, separately for outside users | No half-working button |

## 3. Domain model

Three areas, with one owner each:

| Area | Owns | Lives in |
|---|---|---|
| **Attachments** | Who may add, see and remove a file | `internal/attachments`, called by `nava-core` |
| **File store** | Objects, quota, deletion | `internal/files`, used by all four programs |
| **Scanning** | Clean or not | `nava.file_scan` in `nava-worker`; `clamd` in its own container |

### Tables

All three are tenant tables: `tenant_id` leads every key, RLS is enabled and forced, and every foreign key includes `tenant_id`.

| Table | Columns | Rules |
|---|---|---|
| **`file_objects`** | `tenant_id`, `id`, `purpose` (`attachment`), `size_bytes`, `outside_principal_id` (NULL = uploaded by staff), `state` (`reserved`, `stored`, `doomed`), `expires_at` | Key `(tenant_id, id)`; `tenant_id` references `tenants`. **The row is committed before the object is written and deleted after the object is gone.** Exempt from audit: no file name or content |
| **`attachment_uploads`** | `tenant_id`, `id`, `object_id`, `record_id`, `comment_id`, `visibility`, `file_name`, `media_type`, `size_bytes`, `created_by`, `created_at`, `attempt_until`, `expires_at`, `charged_bytes` | Usable for about 1 hour. Deleted when the upload finishes, otherwise by purge **once its day is over**. Exempt from audit: nothing has been attached yet |
| **`attachments`** | `tenant_id`, `id` (the upload's id), `object_id`, `record_id`, `comment_id`, `visibility`, `file_name`, `media_type`, `size_bytes`, `sha256`, `block_hashes`, `state` (`scanning`, `ready`, `blocked`), `block_reason`, `scanner_version`, `scanned_at`, `uploaded_by`, `created_at` (copied from the upload), `charged_bytes`, `deleted_at`, `deleted_by` | Audited, subject `attachment`: create, scan result, delete. On delete, `file_name` becomes NULL |

- **`block_hashes`:** one `bytea`, `NOT NULL`, 32 bytes per block, at most 800. A CHECK ties its length to `size_bytes`. The list query doesn't read it.
- **Visibility follows the comment.** `attachments` and `attachment_uploads` both reference a new unique index on `comments (tenant_id, record_id, id, visibility)`, built `CONCURRENTLY` in its own migration. With no comment, `comment_id` is NULL and PostgreSQL skips the check. Cost: 167 bytes of log per comment.
- **No foreign key from `object_id`:** the object's row goes when the object goes, and the `attachments` row stays.

| Index | For |
|---|---|
| `attachments (tenant_id, record_id, created_at, id)`, full | List, count, limit per ticket, and the ticket lookups during tenant removal |
| `attachments (tenant_id, comment_id) WHERE comment_id IS NOT NULL` | Comment lookups during tenant removal |
| `attachments (tenant_id, created_at)` and `attachment_uploads (tenant_id, created_at)` | Daily limit |
| `attachment_uploads (tenant_id, record_id)` | Limit per ticket |
| `file_objects (expires_at) WHERE state <> 'stored'` | Purge |

**Rights**

| Role | Gets |
|---|---|
| `nava_app` | SELECT and INSERT on all three. UPDATE only of `state` and `expires_at` on `file_objects`; `object_id`, `attempt_until`, `expires_at` and `charged_bytes` on `attachment_uploads`; `deleted_at`, `deleted_by` and `file_name` on `attachments`. DELETE on `attachment_uploads`. Never `visibility`, `record_id`, `comment_id` or `block_hashes`, and never `created_at` or `charged_bytes` on `attachments` |
| `nava_worker` | SELECT on `attachments` and `file_objects`. UPDATE of the scan columns on `attachments`, and of `state` and `expires_at` on `file_objects` |
| `nava_purge` | Below |

### Reserving: limits without side effects

1. **Before taking a database connection,** the request takes a slot. Staff and outside users have separate slots: 2 per tenant and 4 per `nava-core` process, for each group. It waits for a slot at most 500 ms, then gets 429 with `Retry-After`.
2. It takes an advisory lock for **(tenant, group)**, waiting at most 500 ms (`QueueUnderLockTimeout`), else 429.
3. **In a second statement** (`READ COMMITTED`), it sums and counts that group's rows, sums what the group uploaded today (below), and counts that group's files and open reservations on the ticket **per visibility** (the group comes from the uploader's `principals.kind`). **`doomed` rows, and `reserved` rows past `expires_at`, don't count; `stored` rows always do.** So nothing depends on when purge runs or whether a hold stops it.
4. It inserts the reservation and commits.

- **At most 8 of the 20 shared connections** can wait here. All `nava-core` processes share those 20, so with more than one process the per-process slots are divided to keep the total at 8. A start-up check enforces it. Ticket saves never take this lock.
- **An outside user's answer depends only on outside users' uploads.** Staff use other slots, another lock and another sum. So a 429 or a full quota says nothing about staff. The sum may read staff rows too, depending on the query plan, so the time taken could differ slightly. At 5.1 ms for 20,000 files, one file is far too small to notice (Security: accepted).
- **No measuring by trial.** An outside user is accepted only if their group has a full 25 MiB left, whatever size they ask for. So trying sizes doesn't work. Someone who fills the rest themselves can still work out the total of other customers' files (**R14**).

### Daily limit: what deleting doesn't give back

- **What counts:** the sum of `charged_bytes` over the group's `attachments` rows, deleted ones included, and its `attachment_uploads` rows, expired ones included, with `created_at` in the current UTC day. It is read under the same lock. A full day answers 422 `attachment_daily_limit_reached` until 00:00 UTC.
- **`charged_bytes` is the file's size times the number of attempts.** An attempt may have left an object in the store, so each new attempt adds the size again, under the lock and only if the day still has room. Otherwise the upload ends.
- **Uploads that never finish count as well.** Their row stays until the day is over, whether purge runs or not, and it is committed before the object is written. So no object can exist that wasn't counted.
- **The hold stays hidden.** Purge never removes a row that still counts. So the sum, and every answer, is the same with and without a hold.
- **The day is the day of the reservation.** `created_at` is set once and copied when the upload finishes. An upload that finishes after midnight doesn't count twice.
- **Deleting a ticket or comment can't give it back,** because nobody can delete one: no role has a DELETE right on `records` or `comments` (`db/migrations/20261104110000_…`, `20261201120200_…`), and the foreign keys would refuse it. Only the removal of a whole tenant deletes these rows. **A later design that deletes tickets must keep the day's count.**
- **Outside users:** as with storage, they are accepted only if a full 25 MiB is left, in the pool and for the person.

### Cleaning up: who owns a file

Purge and a finishing upload can meet. The row decides, and exactly one of them wins.

| Step | Rule |
|---|---|
| **Attempt starts** | Only `WHERE state = 'reserved' AND expires_at > now()`; otherwise 409 `attachment_upload_expired`. Sets the object's `expires_at` and the upload's `attempt_until` to 11 minutes from now; the upload's own expiry moves with it if that is later |
| **Upload finishes** | `UPDATE file_objects … SET state = 'stored', expires_at = NULL WHERE state = 'reserved' AND expires_at > now()` **must change exactly one row**. Otherwise everything rolls back: 409 `attachment_upload_expired`, nothing attached |
| **Purge, step 1** | Changes expired `reserved` rows to `doomed` and commits. It has UPDATE on `state` only, under a policy that allows only this change |
| **Purge, step 2** | For each `doomed` row, reads the hold again, deletes the object, then the row. Its DELETE policy covers `doomed` only |
| **Purge, step 3** | Deletes `attachment_uploads` rows that are expired **and** whose UTC day is over |

**The legal hold rule is positive.** Every purge policy on these tables requires a tenant that is allowed, in ADR-022's form:

`EXISTS (SELECT 1 FROM tenants t WHERE t.id = tenant_id AND NOT t.legal_hold AND t.state IN ('provisioning','active','suspended','abandoned'))`

Purge gets SELECT on `tenants (id, state, legal_hold)` and a pinned policy there. **If the right or the policy is missing, purge deletes nothing.** The database can't stop a delete in the store, so a hold set during that one delete comes too late for that one object, as in ADR-022-A2.

### States

```mermaid
stateDiagram-v2
  [*] --> Reserved: POST
  Reserved --> Expired: not finished in time
  Reserved --> Scanning: PUT finished
  Scanning --> Ready: clean
  Scanning --> Blocked: anything else
  Ready --> Deleted: user deletes
  Scanning --> Deleted: user deletes
  Blocked --> Deleted: user deletes
  Expired --> [*]: purge removes object and rows
  Deleted --> [*]: purge removes object
```

A blocked file's object is doomed at once, except after a hash mismatch: that one is kept for investigation. The row stays, so people see what happened.

### Upload and scan

```mermaid
sequenceDiagram
  participant B as Browser
  participant C as nava-core
  participant DB as PostgreSQL
  participant S as Store
  participant W as nava-worker
  participant V as clamd
  B->>C: POST attachments (name, size, visibility)
  C->>DB: check rights and limits, then reserve
  C-->>B: 201 with id
  B->>C: PUT content
  C->>DB: check rights, claim the attempt, commit
  C->>S: stream bytes, hashing each block
  C->>DB: check rights, insert attachment, audit entry, outbox row
  C-->>B: 200 scanning
  W->>S: read object once, into memory
  W->>DB: read the block hashes
  W->>W: check every block, then open archives
  W->>V: stream the file and each member
  V-->>W: clean for each
  W->>DB: ready, with audit entry
```

**No database connection is held while bytes move.** This matters: the connection budget is exactly full, 247 of 247 (`docs/budgets.md`, "Connection sizing"). This design adds no pool and no role. A download adds one short write, the audit entry.

### What happens when something fails

| Failure | Result |
|---|---|
| Browser drops during `PUT` | In one transaction the old object is doomed and a new id reserved, of the same size, until the upload's own expiry. A retry uses it. The size is charged again; if the day has no room for it, no new id is reserved and the next `PUT` gets 409 `attachment_upload_expired` |
| `nava-core` dies during `PUT` | The attempt lapses after 11 minutes. A `PUT` then gets 409 `attachment_upload_expired` and the person starts again. Purge removes the object if there is one |
| Answer to `PUT` is lost | The same `PUT` again returns 200 with the saved file, without reading the body (I7) |
| Two `PUT`s at once | The second gets 409 `attachment_upload_in_progress` |
| Fewer, or more, bytes than reserved | 422 `attachment_size_mismatch`, nothing attached |
| Store down | `POST` and `PUT` give 503 `file_store_unavailable`. Tickets and comments work as usual; `/readyz` doesn't depend on the store |
| Scan result written twice | The update applies only `WHERE state = 'scanning'` |
| The store returns wrong bytes on download | First block: 503 `file_store_unavailable`, 0 bytes sent. A later block: the connection is cut before that block. An alert fires |
| The store returns wrong bytes to the scanner | `blocked`, reason `content_mismatch`; an alert fires |
| `DeleteObjects` answers 200 but refuses a key inside | Counts as a failure; the row stays and the next run tries again |

## 4. Options considered

### 4.1 Download path

The condition (`docs/adr/ADR-007/A2/critique/security-round1.md`, § D6): only through the API, ticket and visibility checked on every download, no long-lived link.

| Option | Meets it? | Result |
|---|---|---|
| **A. Stream through `nava-core`** | Yes | **Chosen** |
| **B. Signed store link, 60 s or less** | **No.** The check happens when the link is made, not when it is used. AWS calls these links bearer tokens: whoever holds one can use it, and S3 checks the signer's rights, not the user's. One link can't be withdrawn without withdrawing the key that signed it. It would also give the store a public address | Rejected |
| **C. One-time link to our own API, checked again on use** | Could, if it also required the sign-in | Not needed: every client can send its sign-in (below). Kept for a client that can't |

**How each client downloads.** The portal has a session cookie, so a plain request works. The console and the widget hold a token in memory and a plain link can't carry it, so they fetch the file and save it from memory. That is acceptable at 25 MiB and is one reason for the limit.

**This replaces the epic's wording** ("signed, short-lived URLs"). TICK-25 needs the same correction. **Security confirmed this in round 1.**

### 4.2 Store

SP-F1 ran both free candidates at a fixed version (critique, Technical Architect). Both passed every check on keys, conditional writes, broken uploads, deletes and streaming over TLS. **They differ in how much there is to attack and to run.**

| Option | Paid? | For | Against | Result |
|---|---|---|---|---|
| **Versity S3 Gateway** 1.12.0 | No | Apache-2.0. One process over a plain folder. 12 advisories in 2026; the one critical is in LDAP, which we don't use. 30 MiB of memory during one upload | No copies on other machines | **Chosen** (CTO ruling) |
| **SeaweedFS** 4.60 | No | Apache-2.0. Keeps copies on several machines | 58 advisories in 2026, 19 critical. In its usual form, **any program on its network could list, write and delete every file without a key**. Safe only as four containers | **Runner-up**, in the four-container form only |
| **Garage** | No | Made for self-hosting | No bucket policies; we found no way to allow writing without deleting. AGPL, which counted against Zitadel in ADR-001 because we ship on-premise | Rejected |
| **MinIO** | Community edition free | Named in the epic | **Archived.** Last community release October 2025, no more fixes | Rejected |
| **Files in PostgreSQL** | No | Nothing new to run. RLS, backup and removal come free | Every byte also goes through the write-ahead log and every database backup. Our cost model puts 500 seats at 11.4 GiB of data, so **one tenant using its 10 GiB would nearly double the database** | Rejected |
| **A cloud provider's S3 service** | **Yes** | Nothing to run; copies included | New vendor. Where production runs isn't decided (ADR-028) | **Owner's decision** if production goes to a cloud. Same interface, so configuration only |

**How Versity, the default, must run.** Each line has a test (CI-14) or a check of the compose file.

- **Network `files`**, joined only by the programs in the table below. Only the S3 port answers there. The admin API moves to a local socket (`--admin-port`).
- **`--fsync` on.** By default Versity confirms a write before it is safely on disk, so a power cut could lose a file the ticket shows. This is from its source at v1.12.0; SP-F1 ran without it.
- **TLS with our own certificate authority** (ADR-027), in compose too: without TLS the client library refuses to stream.
- **Extended file attributes.** Versity keeps its data about objects there, so the disk and the backup tool must preserve them.
- **How `files-init` reaches the admin socket:** it mounts the socket's volume, runs as root (the socket is `root 0755`), and sends calls signed with SigV4 over the Unix socket from its own small client. The `versitygw admin` command can't be used: it refuses `unix:` addresses.
- **After every unclean restart of the store, `nava-purge reconcile` runs** for every tenant that isn't on hold. An alert reports the restart; Operations starts the command as its runbook step. Running it once too often does no harm. `--fsync` flushes writes but not deletes, so a deleted object can come back without its row after a power cut. For a tenant on hold it runs once the hold ends.
- **Keys are narrowed by a bucket policy** that `files-init` writes. That limits our programs. **Tenant isolation never depends on the store:** it comes from RLS, D4 and D4a.

| Program | May do | Why not more |
|---|---|---|
| `nava-core` | Put, get | It faces users. It can't delete or list. It can overwrite (R3) |
| `nava-worker` | Get | Only scans |
| `nava-purge` | Delete, list, list and cancel unfinished uploads | Never reads content |
| `nava-offboard` | As purge, and get | One-shot; key on the operator's machine only |
| `files-init` (one-shot) | Administrator | Creates the bucket, keys and policy. No running service holds this key |

**Another store.** Added after the owner's question on TICK-1998. ADR-033, "Using another store", has the requirements, the gate and the duties of the store's owner. Details:

- **Configuration,** the same for all programs: adapter (`s3`), address (`https` only), region, bucket, path or host style, certificate authority. Each program also gets its own key. None of it can be set by a tenant. One more setting of `nava-core` switches new uploads off for the whole installation: they answer 501, and stored files still open.
- **Rights for the check:** every program key has the same rights under `check/` as under `t/`. The suite clears its files, under `check/<run id>/` and `t/00000000-…/`, at the start and end of every run. "`nava-files check` runs once on the operator's machine, or inside `files-init`. No running service gets its keys."
- **The record** is `check/<fingerprint>`. "The record holds a result: `running`, `failed` or `passed`. A run first overwrites it with `running` using `nava-core`'s key, and reads it back. It ends with `passed` only if every rule passed, otherwise with `failed`. `nava-core` accepts only `passed`. Nothing depends on deleting the record. If it can't be overwritten, the command fails and tells the owner to switch attachments off." `nava-core` reads it at start and every 5 minutes.
- **The record isn't a security control.** It guards against a wrong setup. Whoever holds `nava-core`'s key or controls the store can forge it, but gains nothing new: `nava-core` enforces the gate itself.
- **The policy template** also grants the removal key `s3:GetBucketVersioning`, `s3:GetBucketObjectLockConfiguration` and `s3:ListBucketVersions`, and the purge and removal keys `s3:ListBucketMultipartUploads` and `s3:AbortMultipartUpload`.
- **These answers count as "off":** an empty versioning status, `VersioningNotConfigured`, `ObjectLockConfigurationNotFoundError` and `NotImplemented`. Versity gives the first three. `Suspended`, 'access denied' and any other error don't.
- **Moving to another store:** "Don't copy `check/`."

| Suite | Must show |
|---|---|
| **ST-1** | Connects with TLS and a verified certificate. Unsigned requests and wrong keys are refused |
| **ST-2** | `If-None-Match: *` on an existing key is refused and the file unchanged. Of 20 writes at once to one key, exactly one wins |
| **ST-3** | Each of the four keys can do what its row in the table above says, and is denied everything else there. "Runs under `check/<run id>/` and under `t/00000000-0000-0000-0000-000000000000/`, which no tenant uses. None of the four keys can change the bucket's policy, access list, versioning, lock or expiry rules." |
| **ST-4** | 0 bytes, 1 byte, and 25 MiB come back exactly. A broken upload shows nothing, through head or the listing |
| **ST-5** | A write and a delete show in the very next listing. 1,001 files are listed completely. Listing `a/` doesn't return `ab/` |
| **ST-6** | After a delete, get and head say "missing". A second delete succeeds. A refused key in a batch is reported. "The bucket's versioning status is empty, never `Enabled` or `Suspended`. If the store lists versions, a deleted object leaves none and no delete marker. The store has no object lock configuration." Read with the removal key; the answers that count as "off" are listed above |
| **ST-7** | An unfinished multipart upload is listed and can be cancelled with the purge key |

### 4.3 Scanning

| Option | Result |
|---|---|
| **ClamAV from a Temporal workflow, with our own archive check** | **Chosen.** Free, files stay on our machines, retries are built in |
| ClamAV alone | Rejected: EICAR in a Zip64 archive came back clean, on both versions and with every alert on |
| ClamAV during the upload request | Simpler, but every scanner restart fails uploads, and the person waits |
| A paid scanning service | New vendor, and customer files would leave production, which ADR-028 D10 forbids |
| A separate polling service | New role and connections; the budget is full |

**How one file is scanned.** The worker reads the object from the store **once**, into memory, and never again.

1. **Check.** Every block is compared with `block_hashes`. A difference ends in `blocked`, `content_mismatch`. Nothing is opened before this passes.
2. **Walk the directory first.** *"Before any ZIP is opened, the file or a member, the worker walks its central directory headers itself, starting at the directory offset, and allocates nothing per entry. It refuses the archive at the 1,001st header, or if the headers don't end exactly at the end record. The end record's count is not trusted. Only then is `archive/zip` called."* (Technical Architect.) It also refuses a directory above 1 MiB, because a few entries with very long names cost as much memory as many short ones.
3. **Open.** Any file or member that looks like a ZIP, by its content and not its name, is opened with Go's `archive/zip`. This covers ZIP, DOCX, XLSX, PPTX, ODT, ODS and ODP. Content that looks like a ZIP but can't be opened, or sits in a file of another type, is refused.
4. **Scan.** The whole file, then each member, goes to ClamAV as a separate stream. All must answer `OK`.
5. **Save.** `ready`, only `WHERE state = 'scanning'` and the same `object_id`.

**Why the scanned bytes are the sent bytes:** both are checked against the same saved hashes, made from what the person uploaded. The scan uses only the checked copy in memory, and members are unpacked from that copy. An object can't change between the two without failing a check.

**Buffers.** *"The object is read into a buffer of exactly `size_bytes` (`make` plus `io.ReadFull`), never `io.ReadAll` or `bytes.Buffer`."* (Technical Architect.) A member is read the same way, into a buffer of the size it claims, at most 25 MiB. If it unpacks to any other size, the archive is refused.

**Limits on unpacking** (starting values). Sizes are counted while unpacking; what the archive claims isn't trusted. Passing any limit ends in `blocked`, `archive_rejected`.

| Limit | Value |
|---|---|
| Disk | **None used** |
| Memory per scan | **About 82 MiB**: at each of 3 levels one file or member of up to 25 MiB, and about 2.2 MiB for the opened directory |
| Directory of one archive | 1 MiB |
| Scans at once | 3 per worker process, 2 per tenant: about 246 MiB, within the limit of 300 MiB. If CI-29 fails, this number goes down and nothing else changes |
| One member, unpacked | 25 MiB |
| All members together, all levels | 100 MiB and 1,000 entries |
| Levels | 3, the file itself included |
| Compression | 100:1 for members above 1 MiB. Small, repetitive office parts pass that ratio honestly |
| Refused outright | Encrypted entries, broken archives, a wrong checksum, methods other than stored and deflate |
| Time | 5 minutes per attempt. After 3 timeouts: `blocked`, `scan_timeout` |

- **Mail files (EML, MSG) leave the type list.** They can carry a ZIP that only ClamAV would open, which is the same gap. This is inferred, not tested. The same holds for a file embedded in a PDF or an old-style office object (**R10**).
- **ClamAV's answer:** `OK` is clean. `FOUND` is `blocked`. "Size limit exceeded" is `blocked`, `over_limit`. Any other answer is `blocked`, `scan_error`. Only no answer at all, such as a refused connection, is tried again. After a failed send the worker still reads the reply, because ClamAV answers and then hangs up.
- **Version:** ClamAV **1.5.5**, pinned by digest; 1.4.7 is the known fallback. New signatures stopped being tested for false alarms on 1.4 in October 2025.
- **Isolation:** `clamd` has no sign-in of its own, so it gets a network shared only with `nava-worker`, and no internet. Its container is read-only, not root, and has no store key. A separate container downloads the signatures into a shared volume.
- **Settings that matter:** `AlertExceedsMax yes`, `AlertEncrypted yes`, and stream and file limits of 30 MiB. Without `AlertEncrypted`, protected files pass as clean.
- **Proof it works:** every 5 minutes the worker scans EICAR. If it isn't detected, scanning stops and an alert fires. Signatures older than 48 hours alert; older than 7 days stop scanning. A fresh image already carries older ones, so **the signature download must finish before the first scan**.
- **Password-protected files:** the person sees "Password-protected files can't be checked", not "infected". A PDF that opens without a password but can't be printed is accepted (tested).

## 5. API and limits

Base: `/api/v1/records/{entity}/{id}/attachments`. All five are marked for outside users.

| Operation | Success | Specific refusals |
|---|---|---|
| `POST /` `{file_name, size_bytes, visibility, comment_id?}`, `Idempotency-Key` | 201, upload id | 403 `forbidden`; 422 `attachment_too_large`, `attachment_type_not_allowed`, `attachment_name_invalid`, `attachment_comment_invalid`, `attachment_limit_reached`, `attachment_quota_exceeded`, `attachment_daily_limit_reached`, `attachments_not_enabled`; 429; 503 `file_store_unavailable` |
| `PUT /{aid}/content`, raw bytes, `Content-Length` required | 200, attachment | 409 `attachment_upload_in_progress`, `attachment_upload_expired`; 422 `attachment_size_mismatch`, `attachment_type_not_allowed`; 429; 503 |
| `GET /` | 200: items, count, `may_attach`, fixed limits. **Never what is used or left** | |
| `GET /{aid}/content` | 200, bytes | 409 `attachment_not_ready` with its state and reason; 429; 503 |
| `DELETE /{aid}`, `Idempotency-Key` | 204 | 403 `forbidden`, only for a file the caller can see |

Every operation also has 401, the common 404 (D7), 500 and 501.

**`attachment_comment_invalid`** is one identical answer for a comment that is missing, another tenant's, on another ticket, not visible to the caller, someone else's, or older than an hour. The code checks this; no database error shows.

**Code that must change for the content route.** Two places read a whole body into memory with a 1 MiB cap: `StrictBody` (`internal/platform/apihttp/apihttp.go:123`) and the idempotency middleware (`internal/platform/idempotency/idempotency.go:292`). Both get an explicit list of streaming routes, with a test that the list holds exactly one. That route needs no `Idempotency-Key`: the upload id does the same job. The request validator must skip this body too. Sign-in, outside-user gate, client gate and rate limit stay in front, in the same order.

**Time limit:** 10 minutes per transfer, set for that request only. It must stay below the 16 minutes that ADR-022-A1 allows, or tenant removal could miss a late write. The same constants test covers it. `nava-core`'s normal limits are 15 s to read and 30 s to write.

| Limit | Staff | Outside users | Changed by |
|---|---|---|---|
| File size | 25 MiB, the mail gateway's limit too (ADR-011) | Same | Tenant may lower |
| Files per ticket | 50 public, and 50 internal | 50 | Fixed |
| Storage | 10 GiB per tenant | 2 GiB per tenant, on top; 500 MiB per person | Operator, in `tenant_limits` |
| **Uploaded per day (UTC), not given back by deleting** | 10 GiB per tenant | 2 GiB per tenant; 500 MiB per person | Operator, in `tenant_limits` |
| Files stored | 50,000 per tenant | 10,000 per tenant | Operator |
| Reservations at once | 2 per tenant, 4 per process | 2 per tenant, 4 per process | Operator |
| Uploads per person | 100 an hour | 20 an hour | Operator |
| Transfers at once | 3 per person, 10 per tenant, 22 per process | 3 per person, 5 per tenant, 10 per process | Operator |
| Slowest transfer | Cut below 50 KiB/s over 30 s | Same | Fixed |

- **Types:** PDF, PNG, JPEG, GIF, WebP, TXT, CSV, LOG, JSON, DOCX, XLSX, PPTX, ODT, ODS, ODP, ZIP. A tenant may remove types, not add.
- **All of these are starting values, not measurements.** The sum took 5.1 ms at 20,000 files on a small model; 50,000 wasn't measured, and neither was the daily sum. A tenant that needs more files gets a counter row instead of a sum.
- **Usage** is shown to tenant administrators only, without deleted files. The operator gets an alert when the store's disk is 70% full, with the tenants that use most. The action is to add disk or lower that tenant's limits.
- **Type check:** the ending must be on the list and the first bytes must fit it. The browser's own statement is ignored. HTML, SVG, scripts, programs and macro files aren't on the list.
- **Names:** at most 255 bytes; no path, control or text-direction characters. Shown as text. Never in a key, log line, metric or error.
- **Previews:** only PNG, JPEG, GIF and WebP, and only inside an `<img>`. **The console and widget must never open a downloaded file as a page:** a file held in memory belongs to our own address, so a script in it would run as the user. Lint enforces this. A preview is a whole download, so it is logged.

## 6. Existing parts this changes

| Part | Change |
|---|---|
| **ADR-001** | A.2: the Temporal server allows the workflow `nava.file_scan`, started by the relay only. Policy PR with Security review. A.3: `nava_purge` gets the rights and policies in §3, added to the pinned policy list, and a pinned SELECT policy on `tenants` |
| **ADR-004** | New audit subject `attachment`. The scan result is written as a system actor. The action `read` is now also used for downloads (D13a), domain `audit`, allowed for the subject `attachment` |
| **ADR-007-A2** | A2-9 is satisfied once the API ships. The widget may then add the `attachment` part and the event `nava-attached`, with ids only |
| **ADR-011** | Risk IR13's trigger fires. Mail files stay out of the first version |
| **ADR-017** | Five more operations for outside users. The uploader is shown by the same name rules as a comment's author |
| **ADR-021** | Moving a tenant must also copy its objects, before the pause. To design when moves are planned |
| **ADR-022** | Below |
| **ADR-027, 028** | The store gets a certificate. The bucket carries the environment label, and programs refuse a wrong one. A practice copy of the database gets no store login |
| **ADR-029** | No change: the routes aren't open to support staff, and history shows no attachments (D7a) |
| **Compose, pins, budgets** | Store, scanner, signature updater, init job; image pins with reasons; the limits above |

### Tenant removal (ADR-022)

| Step | Addition |
|---|---|
| **Export (D4)** | The ZIP gains `files/<attachment id>` for each clean file, with name and `sha256` in the manifest. Blocked and unscanned files are listed with the reason, not included |
| **Delete (D9)**, after runs have ended, before rows | "Before the first delete and again just before the final transaction, `nava-offboard` reads the bucket's versioning and lock settings. It continues only if versioning was never turned on (`Suspended` counts as on) and there is no lock. Otherwise it stops and names the setting. An answer that the store doesn't support the feature counts as off; 'access denied' or any other error stops it. The report says: 'Files: N objects deleted, the store's listing is empty, versioning and lock were off at <time>.' For a store we didn't deliver, it adds: 'We can't see a trash, snapshots or copies inside this store. Its owner is responsible for them.'" Read the legal hold, then delete up to 1,000 objects under `t/<tenant>/` and cancel unfinished uploads there; repeat. Done when two listings of both are empty. It uses the listing, not our rows, so an untracked object goes too. **A listed key that doesn't start with exactly `t/<tenant id>/` stops the job,** and an empty tenant id is refused |
| **Proof (D13)** | The final transaction also requires empty listings of objects and of unfinished uploads, and the second reading of the versioning and lock settings above. The report adds objects and bytes deleted, and the sentences quoted above |
| **Table list (D16)** | `attachments`: `export: rows`, `delete: rows`. `file_objects`, `attachment_uploads`: `export: none`, `delete: rows`. Order, from the foreign keys: attachments and uploads before comments, tickets and people; `file_objects` before people and the tenant. `external:` gains the value `files` |

**Backups.** The store needs its own backup, encrypted and kept no longer than `offboard.backup_retention`. TICK-1732 designs it. After a restore, and after every unclean restart of the store, `nava-purge reconcile --tenant <id>` compares the listing with the rows: it deletes objects older than 24 hours that have no row, and reports rows whose object is missing. It has the same key check as removal, and refuses a tenant on hold.

**Removed tenants.** "`reconcile` after an unclean restart also covers removed tenants." The proof of removal is the `tenants` row that ADR-022 D8 keeps, with `state = 'deleted'`. Only the removal's final transaction sets it, and it can't change afterwards (ADR-022 D1). Without a row, or if the row can't be read, `reconcile` deletes nothing and reports the files. In `closing` and `deleting` it doesn't touch the tenant.

**Erasing one person** in a live tenant: that job (deferred in ADR-022) must also doom the files that person uploaded.

### Existing tickets, running workflows, rollout

- **Tickets:** no backfill. Existing ones start with no files.
- **Running workflows:** unaffected. No workflow can react to a file in the first version.
- **Order:** (1) tables, and the new key on `comments` built without blocking writes; (2) store and scanner, with signatures downloaded; (3) Temporal server and `nava-worker`, which must know the new workflow first; (4) `nava-core`; (5) switch on per tenant.
- **Suspended tenants:** the scan step follows the existing hold rules (`internal/workflow/interp/hold.go`).
- **Undo:** switch it off. Files stay stored.
- **ADR-022 isn't built.** If attachments ship first, their migration adds the column `tenants.legal_hold` as ADR-022 D12 defines it, default false, so the purge rule in §3 never has a weaker form. S64 then adds the command that sets it, and the removal step. **No tenant may be removed while it has files and the step is missing.**

## 7. Later users of the store

None needs a different store design. Each adds a `purpose` and its own table and access rule.

| User | What it will need |
|---|---|
| **Exported reports** | An expiry on `file_objects`. Access for the requester only, checked again on download. May need more than 25 MiB |
| **Files in mail** (ADR-011) | Our mail service writes the object; then the same scan. Also a mail cap above 1 MiB |
| **App code** (ADR-026) | Nothing now: versions are at most 256 KiB and live in the database |

**Left out of the first version:** these three, adapters for stores that don't speak S3, a bucket per tenant, moving files to another store, apps and workflows reading files, support staff access, searching inside files, thumbnails, replacing a file, resuming an upload, scanning old files again.

## 8. Invariants (ADR-001)

| | Result |
|---|---|
| **I1** tenant wall | Held. RLS on all three tables; key built from the transaction's tenant (D4); blocks checked before sending (D4a). New pinned policies for purge |
| **I2** tenant source | Held. Never read from a key, listing or header. Purge takes it from the row; `nava-offboard` and `reconcile` from the operator, as today |
| **I3** least privilege | Held. No new database role. Four separate store keys |
| **I4** one write path | Held for `attachments`. The ticket isn't written, so there is no version to check |
| **I5** one access layer | Held. `AddComment`'s and the comment list's checks are reused |
| **I6** outbox only | Held. Objects are read only in an activity |
| **I7** idempotent | Held. See the failure table and "Cleaning up" in §3 |
| **I8** tenant code | Held. Apps and AI have no route |
| **I9** chains | Not touched: no event |

## 9. Speed

| What | Budget | Status |
|---|---|---|
| Create a ticket, 8 at once | p95 ≤ 50 ms, unchanged | **`verify-by-spike` SP-F2** |
| List a ticket's files | p95 ≤ 50 ms | Unmeasured; ≤ 50 rows from one index |
| Reserve an upload | p95 ≤ 50 ms | Unmeasured; the sum alone took 5.1 ms at 20,000 files |
| Scan | Report only | Unmeasured |

| Spike | Result |
|---|---|
| **SP-F1 · store** | **Done**, functional only. Both stores pass. Repeat with `--fsync` when the store is built |
| **SP-F3 · scanner** | **Done**, functional only. Led to our own archive check |
| **SP-F2 · shared process** (`Design spike`) | **Open.** Needs a CPU slot from the owner |

**SP-F2 runs on a throwaway version of the content routes. It passes if**, with 32 transfers of 25 MiB running and every downloaded block checked, ticket create stays within p95 ≤ 50 ms. It also reports `nava-core`'s memory; the blocks alone need at least 32 MiB.

**The decision doesn't wait for SP-F2, on two conditions:**

1. **If it fails, only the deployment changes.** The content routes move to a second deployment of the same program. **Traffic is split by path at the entry point:** `…/attachments/{aid}/content` goes there, everything else stays. **Its database connections come from `nava-core`'s existing share of 20:** same login and same PgBouncer entry, with its own pool capped at 4 and `nava-core`'s lowered by 4. The total stays 247. API, tables, rules and store don't change.
2. **The story that builds the content routes lists SP-F2 under "Depends on"** and doesn't start before it has run.

## 10. Risks

| # | Risk | Owner | Look again when |
|---|---|---|---|
| **R1** | ClamAV misses new malware. "Clean" means "nothing known found", and the screen must say so | Security Reviewer | An infected file gets through |
| **R2** | A file clean on Monday may be known as bad on Friday. `scanner_version` is saved so files can be scanned again later | Security Reviewer | First such report |
| **R3** | Someone who takes over `nava-core` can read **and replace** every tenant's files, as with its database login today. It can't delete or list them. A replaced file fails the block check | Solution Architect | Tenants need their own keys |
| **R4** | Versity gets a security hole. Contained by network, TLS, narrow keys and block checks | Technical Lead | Any advisory on its S3 port |
| **R5** | Files aren't encrypted by us; disk encryption is the host's job, as for the database. **Whoever controls the store can read every file there.** Block checks don't prevent that | Security Reviewer | First tenant with regulated data |
| **R6** | A download that has started runs on for up to 10 minutes after access is removed | Solution Architect | A customer needs less |
| **R7** | Password-protected files are refused, and some people send contracts that way | Product Manager | Customers complain |
| **R8** | **Accepted (CTO): the store keeps no copies on other machines.** A lost disk loses the files written since its last backup, the same risk the database carries today | Technical Lead | TICK-1732 (backups), which must be settled before the first production tenant |
| **R9** | `nava-offboard`'s store key reaches every tenant's files | Security Reviewer | A further use of that key. Second use: `nava-files check`, accepted by Security |
| **R10** | Malware hidden in a Zip64 archive inside a PDF or an old-style office object is checked only by ClamAV, which may miss it | Security Reviewer | ClamAV fixes Zip64, or a report |
| **R11** | Someone who takes over `clamd` can call files clean and see files while they are scanned | Security Reviewer | An advisory on `clamd` |
| **R12** | One tenant's slow archives can delay other tenants' scans: two tenants can fill a worker's 3 places | Technical Lead | Scans wait over 15 minutes |
| **R13** | Under a legal hold, deleted files keep using disk beyond the tenant's storage limit: **at most 12 GiB more per tenant and day**, for as long as the hold lasts (10 GiB from staff, 2 GiB from outside users) | Operations | The store's disk is 70% full. Add disk or lower that tenant's limits |
| **R14** | An outside user can learn that all of the tenant's customers together have filled their 2 GiB, or the day's 2 GiB. By filling the rest themselves they can work out the **total size** of other customers' files, but not whose they are, and nothing about staff. Security: Low | Security Reviewer | A tenant objects |
| **R15** | **Accepted (CTO): a few outside users can use up the day's 2 GiB** for the tenant's other customers, until 00:00 UTC. At 500 MiB each it takes five. Staff aren't affected, and the limits are settings | Product Manager | A tenant reports it |
| **R17** | An owner's store passes the check and behaves differently later. Wrong bytes are caught by D4a; lost files and deletes that don't delete are not. Files could be lost, or stay after we report them deleted, but no tenant sees another's. Security: Medium | Technical Lead | The first installation with its own store, or a removal stopped by the versioning or lock check |
| **R16** | A deleted file can be back on the store's disk after a power cut, until `reconcile` runs. No user can reach it, because its row is gone | Technical Lead | `reconcile` finds one |

**Running cost**, from the prices in `docs/quality/cost-model-x4.md`: the scanner at 1 vCPU and 4 GiB is about **$30 a month** per installation. The store's load is unmeasured; disk is $0.10 per GiB a month, so a full 10 GiB tenant costs about $1 per copy.

## 11. Tests

Each operation also gets an HTTP-to-PostgreSQL test for every status it documents.

| # | Must show |
|---|---|
| **CI-1** | Tenant B's token with tenant A's ids, on all five operations: the common 404, byte for byte; nothing written |
| **CI-2** | An outside user, and staff without `internal`, on a ticket with an internal file: not in the list, not in the count, 404 on download. **A version of the code without the filter must fail this test** |
| **CI-3** | Access removed between `POST` and `PUT`, during `PUT`, and between two downloads: refused each time, nothing attached |
| **CI-4** | `scanning` and `blocked` files: 409, no bytes. EICAR, encrypted ZIP, ZIP nested too deeply, **Zip64 EICAR from three producers, the 2 GiB bomb, a member over 25 MiB, a wrong checksum, and a ZIP inside a file of another type** all end `blocked`. A PDF that only restricts printing ends `ready` |
| **CI-5** | Scanner stopped: upload accepted, download refused; scanner back: `ready`, with exactly one audit entry for the result. A stream over the limit ends `blocked`, `over_limit`, not a retry |
| **CI-6** | `nava-core` killed at each step of `PUT`: after purge, no object without a row and no row without an object |
| **CI-7** | The same `POST` twice: one reservation. The same `PUT` twice: one file, one audit entry, one scan |
| **CI-8** | Invalid name, size, type, visibility or comment: 422, and no row or object |
| **CI-9** | 20 reservations at once against the last 30 MiB of quota, and against the last place on a ticket: never exceeded. Tenant B unaffected |
| **CI-10** | An internal comment with a public file is refused by the database itself |
| **CI-11** | Ticket `version` and `updated_at` are the same before and after; an open edit still saves |
| **CI-12** | Delete under a legal hold: gone for users, still in the store. Hold cleared: gone after purge. **Run again without the `tenants` policy, and without the right: nothing is deleted.** A full tenant that deletes a file can upload again at once, with and without a hold, and sees the same answers. So can one with abandoned uploads. **Uploading and deleting again and again stops at the daily limit, and so do uploads that store their object and never finish, and repeated attempts of one upload. Every answer is the same with and without a hold** |
| **CI-13** | Tenant A removed: empty listing, B's files unchanged. An object without a row is removed too. A hold set halfway stops it. An unfinished multipart upload blocks the proof until cancelled |
| **CI-14** | `nava-core`'s key gets "denied" on delete and list; the worker's on put; purge's on get. A refused key inside `DeleteObjects` counts as a failure. An overwrite is detected on download. From the `files` network only the S3 port answers. **The suite ST-1 to ST-7 passes against Versity, and for each rule a broken store fails. Without a pass record, or with one for another address, bucket or suite version, `POST` answers 501 and stored files still open. "A store that passed and then refuses deletes: the next run fails, and new uploads get 501. Versioning turned on after a pass: tenant removal stops." The removal key can read the versioning and lock settings. No test file is left under `check/` or `t/00000000-…/`** |
| **CI-15** | No database connection is in use while bytes are streaming, up or down |
| **CI-16** | HTML renamed to `.png`: refused. All download headers of D12 present |
| **CI-17** | The store returns B's object for A's key: 503, zero bytes of B's file, an alert. Swapped in a later block: no byte of that block is sent |
| **CI-18** | The store gives the scanner other bytes than were uploaded: never `ready`. The worker reads the object once per attempt |
| **CI-19** | 20 internal files on a ticket: an outside user and staff without `internal` can each still add exactly 50 public ones. Every answer matches a ticket without internal files. Staff at 50 internal files can still add public ones |
| **CI-20** | Staff uploads don't change any quota answer an outside user gets. Near the limit, every `size_bytes` gets the same answer |
| **CI-21** | Ticket history is the same, byte for byte, before and after an attachment is created, scanned, downloaded and deleted |
| **CI-22** | A download writes one audit entry before the first byte. If that write fails: 503, no bytes |
| **CI-23** | `comment_id` in all six cases of §5: identical 422 |
| **CI-24** | A listing with B's key during A's removal, and during `reconcile`: stops, and B's object is still there. **After an unclean restart, a file that came back is deleted for a tenant whose row says `deleted`; it is kept and reported for a tenant without a row, in `closing` or `deleting`, or on hold** |
| **CI-25** | Purge and a finishing upload, in both orders, and an upload started in minute 59: either the file and its object exist, or neither does. **Starting or finishing an upload after its expiry is refused, also under a hold, where purge hasn't touched the row. A finished file still counts toward the storage limit after 12 minutes** |
| **CI-26** | 30 reservations of tenant A while its lock is held: tenant B's ticket save succeeds, and A's extra requests get 429 |
| **CI-27** | On the real schema, the database refuses another tenant's ticket, comment and `tenant_id`, a comment of another ticket, and a public file on an internal comment |
| **CI-28** | Staff hold all their slots, transfers and their lock: an outside user's `POST`, `PUT` and `GET` succeed as on an idle system. The reverse for staff |
| **CI-29** | *"CI-29 uses the worst cases for memory, not the largest files: 25 MiB with 257,003 entries, the same archive nested one level, and an end record that understates the entries by 65,536. Each ends `blocked/archive_rejected`, with the worker's heap within 300 MiB."* (Technical Architect.) Also: 25 MiB with 135 entries and very long names, a member that unpacks to another size than it claims, and as many of the largest **allowed** archives at once as the worker takes. Nothing is written to disk |

## 12. Questions

None open for the reviewers. Q1 to Q5 were answered in round 1: no signed links; log downloads; keep the key on `comments` and the sum under a lock; ClamAV 1.5.5; refuse protected files.

**For the owner:** nothing now. A CPU slot is needed later for SP-F2, and a vendor decision only if production moves to a cloud store.

## 13. Response

### After the re-check

Security approved rev 1. The Technical Architect and the Postgres specialist each left one item open and supplied the fix. **The CTO adopted both; there was no second revision.**

| Point | In this text |
|---|---|
| **TA-1**, memory of the worker | The Technical Architect's three lines, as written: §4.3, CI-29. **Added by me:** a directory of at most 1 MiB, because 135 entries with long names made `archive/zip` allocate 33.8 MiB; the same buffer rule for members; and 3 scans at once instead of 4, because 4 would pass 300 MiB |
| **N1**, disk under a hold | The daily limit, its values, the indexes, R13 and CI-12: D11a, §3 |
| **N1**, the CTO's gap: uploads that never finish | They count. Their row stays until the day is over, and each attempt is charged: §3 "Daily limit" |
| **N1**, deleting a ticket or comment | Gives nothing back, because neither can be deleted: §3 "Daily limit" |
| **Outside users share 2 GiB a day** | Accepted risk R15 |
| The owner's question: can a client use its own store? | Yes, per installation: D3, §4.2 "Another store", CI-14, R17. Security's S1 to S6 and the Technical Architect's two sentences on it are in as written: §4.2, §6, R9, CI-14, CI-24 |
| Security, four corrections | Count per visibility, `block_hashes NOT NULL`, R14, the time taken: §3, §10 |
| Postgres, two rules on expiry | §3 "Reserving" and "Cleaning up", CI-25 |
| Technical Architect, two notes on Versity | §4.2, §6 "Backups", R16 |

*The tables below answer round 1 and describe rev 1.*

### Blocking items

| # | Answer | Where |
|---|---|---|
| **B1** store can send B's file to A | **Accepted.** One hash per 1 MiB block, checked before sending and before scanning | D4a, §3, §4.3, CI-17, CI-18 |
| **B2** limits reveal internal files | **Accepted, and extended.** Separate limits for staff and outside users, including slots, lock and transfers. An outside user's answer no longer depends on the size asked for, which would also have revealed other customers' uploads | D11, §3 "Reserving", §5, CI-19, CI-20, CI-28 |
| **B3** ticket history | **Accepted:** attachments don't appear in history in the first version | D7a, CI-21 |
| **P1** purge deletes a new file | **Accepted**, all three parts | §3 "Cleaning up", CI-25 |
| **P2** waiting uploads stop ticket saves | **Accepted, and extended.** Your limit of 2 per tenant, now per group, plus 4 per process and group: without that, ten busy tenants could still take all 20 connections | §3 "Reserving", CI-26 |
| **P3** legal hold ignored | **Accepted:** the rule requires a tenant confirmed as not on hold | §3 "Cleaning up", CI-12 |
| **N1 (Postgres)** hold becomes visible | **Accepted, with another fix.** Deleted and abandoned files stop counting at once, whether purge has run or not. With the proposed 2 hours, space would return at the next hourly purge without a hold, but only after 2 hours with one, so a careful user could still tell. The hourly upload limit now stops people from storing far more than allowed by deleting and uploading again | D14, §5, R13, CI-12 |
| **TA-1** malware in Zip64 | **Accepted**, with two changes. The 100:1 limit applies above 1 MiB. Mail files leave the type list, because they can hide the same archive | D9, §4.3, R10, CI-4, CI-29 |
| **TA-2** SeaweedFS can't be contained | **Accepted.** Versity is the default | §4.2, R8, CI-14 |

**On the CTO's ruling for Versity:** I see no reason against it. One finding changes how it runs: it doesn't flush a file to disk before confirming it unless `--fsync` is set. That is now required.

### Other points

| # | Point | Answer |
|---|---|---|
| Security N1 | `PUT` and `DELETE` check visibility first | Accepted: D7, §5 |
| Security N2 | One answer for every bad `comment_id` | Accepted: §5 |
| Security N3 | Check listed keys before deleting | Accepted: §6 |
| Security N4 | Outside users can hold all transfer places | Accepted: separate places, and a minimum speed |
| Security N5 | One tenant's scans delay others | Accepted: 2 per tenant, and R12 |
| Security N6 | `clamd` opens hostile files | Accepted: §4.3, R11 |
| Postgres N2 | Rights incomplete | Accepted: §3 |
| Postgres N3 | Three indexes missing | Accepted, and the ticket index is now a full one |
| Postgres N4 | Limit per ticket has the same race | Accepted: same lock, CI-9 |
| Postgres N5 | `tenant_id` references `tenants` | Accepted |
| Postgres N6 | Hashes as one `bytea` with a length check | Accepted |
| Postgres, removal | Scan id must start with `t:<tenant id>:` | Accepted: D9 |
| TA-3 | Unfinished multipart uploads are invisible | Accepted: rights, proof, and lint forbids the library's multipart uploader |
| TA-4 | `nava-core`'s key can overwrite | Accepted: R3, CI-14 |
| TA-5 | Batch delete hides refusals | Accepted: §3, CI-14 |
| TA-6 | SeaweedFS's rights model | Deferred. Trigger: SeaweedFS is chosen after all |
| TA-7 | Oversized stream read as "scanner down" | Accepted: §4.3, CI-5 |
| TA-8 | Versity's admin API on the S3 port | Accepted: §4.2. That it leaves the S3 port is untested until CI-14 |
| TA-9 | Connections of a second deployment | Accepted: §9 |
| TA-17 | New image has old signatures | Accepted: §4.3, rollout step 2 |

**Dissent:** none. I proposed not to log downloads; Security overruled that, and the CTO confirmed it.

## Competitive Gate (ADR-008)

**Result:** PASS with accepted risk CP-SF-02, as recorded in the ADR
1. **Axis moved:** none. Attachments are expected of any ticket product.
2. **Pain points:** avoids none claimed. Limits against the five-point test for CP-SF-02: published, equal for all tiers and refused before any side effect. The fifth point, sized from a measurement, is **open**: SP-F2 covers transfers only.
3. **Measured by:** SP-F2 (planned).
4. **Parity:** I1–I9 held (§8).

## Sources

- Code: paths as cited, at `347af55b`. Designs: `docs/adr/`.
- [S3 presigned URLs](https://docs.aws.amazon.com/AmazonS3/latest/userguide/using-presigned-url.html), [S3 conditional writes](https://docs.aws.amazon.com/AmazonS3/latest/userguide/conditional-writes.html)
- [SeaweedFS](https://github.com/seaweedfs/seaweedfs) and its [advisories](https://github.com/seaweedfs/seaweedfs/security/advisories), [Versity S3 Gateway](https://github.com/versity/versitygw), [MinIO](https://github.com/minio/minio), [Garage S3 support](https://garagehq.deuxfleurs.fr/documentation/reference-manual/s3-compatibility/)
- ClamAV: [Docker and memory](https://docs.clamav.net/manual/Installing/Docker.html), [support dates](https://docs.clamav.net/faq/faq-eol.html), [clamd protocol](https://docs.clamav.net/manual/Usage/ClamdProtocol.html), [a case of large files recorded as clean](https://github.com/digirati-co-uk/digital-preservation/issues/371)
- Round 1: the three critiques on TICK-1998, with the code and output of SP-F1 and SP-F3, `store-swap_test.go` and the Postgres evidence.
- `--fsync`: `backend/posix/posix.go` and `cmd/internal/gwcli/posix.go` in Versity v1.12.0.
- After the re-check: `daily_limit.sql` and `zip_walk.go`, with their output, in `docs/adr/ADR-033/spikes/solution-architect/`.
- **Not tested:** the daily limit and the archive header check in the real program (both were tried in a small model), uploads at the same time against the daily limit, the separate limits, the worker's memory as a whole, and `--fsync` across a real power cut. The first four are tested when built. **No planned test cuts the power.**
