---
type: adr
id: ADR-033
title: "Files on tickets: through our API, checked for viruses first, kept in our own file store, with limits that reveal nothing"
status: ACCEPTED
date: 2027-01-01
accepted: 2027-01-01 (Solution Architect verdict, TICK-1998, PR #1677)
issue: TICK-1998
rfc: "RFC-067 final text (docs/adr/ADR-033/rfc/RFC-067-ticket-attachments.md; rev 0 and rev 1 in rfc/rev-0/ and rfc/rev-1/)"
supersedes: none
amends: "ADR-001 A.2 and A.3 (workflow nava.file_scan; rights of nava_purge); ADR-004 (audit subject attachment; action read for downloads); ADR-017 (five operations for outside users); ADR-022 D4, D9, D13, D16 (files in export, deletion and proof)"
evidence: "docs/adr/ADR-033/spikes/; docs/adr/ADR-033/critique/"
deciders: "Solution Architect (author); Security & Multi-Tenancy Reviewer (round 1 CHANGES, re-check APPROVE); Technical Architect and Postgres & Data Modeling Specialist (round 1 CHANGES; re-check CHANGES, each with the text that resolves it; own store: APPROVE); Security on the own store (CHANGES, with two texts that resolve it); CTO (took all these texts as written)"
---

# ADR-033: Files on tickets

**Status: ACCEPTED, 2027-01-01,** by the Solution Architect, after the comprehension check. All reviewers' blocking points are resolved by texts they supplied and the CTO adopted. Those texts are quoted word for word below, in quotation marks. Nothing is built yet.

> **Erratum [ADR-033-E1](ADR-033-E1-what-the-plan-check-settled.md) (PROPOSED 2027-01-01).** Once accepted, it wins over this text and RFC-067 on: what cleanup may read under a hold (D14, D15), answers for old uploads, the tenant's own switch, what a missing store check closes, failed uploads, the bucket's name, and encrypted archives.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1 to I9 ("Invariants", below).

**What changes:** people can attach files to a ticket, or to a comment on it. Each file is checked for viruses before anyone can open it.
**Why:** tickets need screenshots, contracts and identity documents. Today the product can't store a file.
**What you'll see when it's done:** you add a file to a ticket and it shows "Being checked", then a download button. A customer never sees, or sees counted, a file on a staff-only note. A file in which the check finds a virus can't be opened by anyone.

**Codes used below**
- **Store** = the program that keeps the files; it speaks **S3**, the common protocol for file storage. **Versity** = Versity S3 Gateway, the store we ship. **Port** = the one interface through which our code reaches a store; **adapter** = the code behind it that speaks to one kind of store. **Installation** = one running copy of our product; its **owner** is us, or a client who runs it on its own machines. **Object** = one file in the store; its **object name** is the path it is stored under. A **store key** = a login for the store. **Block** = 1 MiB of a file. **Scanner** = ClamAV, an open-source virus checker. **EICAR** = a harmless test string that every virus checker must detect. **Zip64** = the ZIP format for large archives.
- **`nava-core`** = our API. **`nava-worker`** = runs background steps for **Temporal**, our workflow engine. **`nava-purge`** = deletes expired rows every hour; its `reconcile` command compares the store with the database. **`nava-offboard`** = the command that removes a tenant ([ADR-022](ADR-022-tenant-offboarding.md), not built yet). **`files-init`** = a one-time job that sets up the store. **Outbox** = our table of work to hand to Temporal.
- **Tenant** = one customer organisation. **Outside user** = a tenant's own customer ([ADR-017](ADR-017-outside-users.md)). **Group** = staff, or outside users: their limits are kept apart. **Internal** = visible only to staff with the right `internal`. **Legal hold** = an order to keep a tenant's data; users must not notice it.
- **`file_objects`**, **`attachment_uploads`**, **`attachments`** = the three new tables: what is in the store, uploads not finished yet, and what people see. **Reservation** = the two rows made before any byte is sent, one in `attachment_uploads` and one in `file_objects` with the state `reserved`. When the upload finishes, the first is replaced by a row in `attachments`, whose state is `scanning`, then `ready` or `blocked`. A retry gets a new `file_objects` row.
- **D*n*** = a decision here. **R*n*** = a risk and **CI-*n*** = a test, both numbered as in the RFC. **SP-F2** = an open measurement; a **`Design spike`** is one whose result could change the design, and a **CPU slot** is machine time the product's owner allots for it. **The epic** = TICK-25, the original plan for files.

**What is normative.** This file holds the decisions. For everything it leaves out (columns, rights, error codes, settings, tests), the final text of [RFC-067](ADR-033/rfc/RFC-067-ticket-attachments.md) is binding. If the two differ, this file wins.

## Decision

| # | Decision |
|---|---|
| **D1 · through the API** | `nava-core` streams files in both directions. Access is checked when an upload is reserved, starts and finishes, and at the start of every download. No signed links. The store we ship has no public address; for its own store, the owner must see to that. |
| **D2 · two-step upload** | `POST` reserves name, size and visibility. `PUT …/content` sends the bytes. |
| **D3 · store** | Port and adapter. The port is the Go interface `files.Store` in `internal/files`; no other code talks to a store. The first and only adapter is `internal/files/s3store`, for stores that speak S3. **The store is chosen per installation, by configuration.** We ship Versity 1.12.0 as the default; an owner can use its own S3-compatible store without a code change. See "Using another store" and "How the default store runs". |
| **D4 · object names** | `t/<tenant id>/<random id>`, built from the transaction's tenant, never taken from a request or stored as text. Every attempt gets a new id. |
| **D4a · checked blocks** | The upload saves one SHA-256 per block (`block_hashes`, `NOT NULL`). A download checks each block before sending it, and the first before any header. |
| **D5 · database first** | The `file_objects` row is committed before the object is written and deleted after the object is gone. |
| **D6 · who may attach** | Whoever may add a comment of that visibility. Outside users: public files only. |
| **D7 · who sees it** | List, count, download, `PUT` and `DELETE` check visibility first, with one function. Everything a person may not see is the same 404. Attachments don't appear in the ticket's history in the first version. |
| **D8 · files on comments** | Only the comment's author may attach, within 1 hour. A foreign key forces the file to have the comment's visibility. |
| **D9 · scan first** | The Temporal workflow `nava.file_scan` checks the blocks, opens ZIP archives itself, and sends the file and every member to ClamAV. Only if all are clean does the file open. Anything else stays closed. See "Opening archives". |
| **D10 · scanner down** | Uploads are still accepted. The scan is retried for 7 days, then the file is blocked. |
| **D11 · limits apart** | 25 MiB per file. Counted **per group**: files per ticket (50, **and per visibility**: staff can add 50 public and 50 internal ones, outside users another 50 public ones), storage (10 GiB for staff, 2 GiB for outside users), how many requests may wait to reserve an upload, and how many uploads and downloads run at once. An outside user is accepted only if a full 25 MiB is left, whatever size they ask for. |
| **D11a · daily limit** | What is uploaded in a day is limited per group, and deleting gives nothing back. See "Daily limit". |
| **D12 · safe download** | Always sent as an attachment with a neutral type. Our pages never open a downloaded file as a page. |
| **D13 · logged** | Every download writes one audit entry before its first byte. If that fails, nothing is sent. |
| **D14 · legal hold** | `nava-purge` deletes only if it can read the tenant's row and finds `tenants.legal_hold` false. If it can't read the row, it deletes nothing. Deleted files stop counting toward storage at once, with or without a hold. |
| **D15 · tenant removal** | `nava-offboard` exports the files, deletes everything under the tenant's prefix, and can't report success until the store's listing is empty and the store's settings show that deleting really deletes. See "Removing a tenant's files". |
| **D16 · ticket untouched** | No new ticket version, no event, no added step when a ticket is saved. |

### Opening archives (D9)

ClamAV alone calls EICAR in a Zip64 archive clean. So the worker opens archives, in memory and without using disk:

> "Before any ZIP is opened, the file or a member, the worker walks its central directory headers itself, starting at the directory offset, and allocates nothing per entry. It refuses the archive at the 1,001st header, or if the headers don't end exactly at the end record. The end record's count is not trusted. Only then is `archive/zip` called."
>
> "The object is read into a buffer of exactly `size_bytes` (`make` plus `io.ReadFull`), never `io.ReadAll` or `bytes.Buffer`."
>
> "CI-29 uses the worst cases for memory, not the largest files: 25 MiB with 257,003 entries, the same archive nested one level, and an end record that understates the entries by 65,536. Each ends `blocked/archive_rejected`, with the worker's heap within 300 MiB."

Three additions, found while writing this down:
- **The directory may be 1 MiB at most.** 135 entries with very long names made `archive/zip` allocate 33.8 MiB, so a limit on the number isn't enough.
- **A member gets a buffer of the size it claims,** at most 25 MiB. If it unpacks to another size, the archive is refused.
- **3 scans at once per worker, not 4.** One scan can need about 82 MiB, so four would pass 300 MiB.

Further limits: 100 MiB in all members together, 3 levels, and 100:1 compression for members above 1 MiB.

### Daily limit (D11a)

| | Staff | Outside users |
|---|---|---|
| Per day (UTC) | 10 GiB per tenant | 2 GiB per tenant, and 500 MiB per person |

These are starting values, kept as settings in the existing table `tenant_limits`. They come on top of the storage limit, where deleting does make room.

- **Why:** under a legal hold, deleted files stay on a disk that all tenants share. Without this limit, uploading and deleting again and again would fill it.
- **The count** is the sum of `charged_bytes` (size times attempts) over `attachments`, deleted rows included, and `attachment_uploads`, expired rows included, created in the current UTC day. It is read under a database lock per tenant and group, with an index on `(tenant_id, created_at)` on both tables.
- **An upload that stored its file but never finished counts too.** Its row is committed before the file is written and stays until the day is over. `nava-purge` never removes a row that still counts. So the answers are the same with and without a hold.
- **Deleting a ticket or comment gives nothing back,** because neither can be deleted: no database role has that right. A later design that allows it must keep the day's count.
- **A full day** answers 422 `attachment_daily_limit_reached`.

### When a reservation ends

- **Starting and finishing an upload both require `state = 'reserved' AND expires_at > now()`.** With the state alone, an old reservation would still work under a hold and fail without one.
- **Only `reserved` rows expire.** Finishing clears `expires_at`, so a stored file always counts toward the storage limit.
- These are the states of a `file_objects` row: `reserved`, then `stored`, and at the end `doomed`.
- **Exactly one wins.** Purge first changes an expired row to `doomed`, which means "to be deleted". An upload must change exactly one `reserved` row to finish; otherwise everything rolls back.

### Using another store (D3)

"S3-compatible" isn't enough by itself. The store must meet every line below.

| The store must | Because |
|---|---|
| Use TLS with a certificate we can verify | Files cross the network. The adapter refuses an address without `https` |
| Refuse to write over an existing file when asked to (`If-None-Match: *`), also with 20 writers at once | A retry must never replace a file |
| Offer separate store keys: one that writes and reads but can't delete or list, one that only reads, one that deletes and lists but can't read, and one for tenant removal that reads, lists and deletes | One stolen key must not open everything |
| Return exactly the bytes written, up to 25 MiB, and keep nothing of a broken upload | The block check would refuse the file |
| Show every write and delete in the listing at once, also beyond 1,000 files | Tenant removal proves deletion with an empty listing |
| Really delete, and report each refused delete. "The bucket's versioning status is empty, never `Enabled` or `Suspended`. If the store lists versions, a deleted object leaves none and no delete marker. The store has no object lock configuration." | Otherwise "deleted" files stay |
| List and cancel unfinished multipart uploads. The purge and removal keys need `s3:ListBucketMultipartUploads` and `s3:AbortMultipartUpload` for it | They don't show in the normal listing |

**One test suite decides.** It is the package `internal/files/storetest`, and it runs against whatever store is configured.

- **In CI** it runs against Versity, which must pass. For each rule, a deliberately broken store must fail.
- **At an installation** the one-shot command `nava-files check` runs the same suite with the installation's four store keys. "`nava-files check` runs once on the operator's machine, or inside `files-init`. No running service gets its keys."
- **It tests the rights where they matter.** "Runs under `check/<run id>/` and under `t/00000000-0000-0000-0000-000000000000/`, which no tenant uses. None of the four keys can change the bucket's policy, access list, versioning, lock or expiry rules."
- **Its files stay apart.** "`nava-purge`, `reconcile` and tenant removal list and delete only under `t/`. `check/` belongs to `nava-files check`, which clears its own test files there at the start and end of every run." It clears its files under `t/00000000-…/` at the same moments.
- **A pass is required.** The command writes a record into the store, `check/<fingerprint>`. The fingerprint covers adapter, address, bucket and suite version. `nava-core` reads the record at start and every 5 minutes. Without `passed`, new uploads are refused with 501. Files already stored can still be downloaded and deleted.
- **How the record changes.** "The record holds a result: `running`, `failed` or `passed`. A run first overwrites it with `running` using `nava-core`'s key, and reads it back. It ends with `passed` only if every rule passed, otherwise with `failed`. `nava-core` accepts only `passed`. Nothing depends on deleting the record. If it can't be overwritten, the command fails and tells the owner to switch attachments off."
- **The record guards against a wrong setup, not an attacker.** Whoever holds `nava-core`'s key can write it, but that gains nothing new, because `nava-core` enforces the gate itself.
- **Run it again** after every change or upgrade of the store. If the command asks for attachments to be switched off, that means the deployment setting under "Changing the store later". **We can't detect an upgrade, so this is the owner's duty.** Our own upgrade needs a new run only when the suite's version changed.

**What the owner of another store takes over.** The suite can't see these:
- the files themselves: whoever controls that store can read them (R5), and a lost disk is the owner's loss (R8);
- backups, encrypted and kept no longer than `offboard.backup_retention`, because the report on a removed tenant states when they expire;
- disk safety: a confirmed write must survive a power cut, and the disk must not fill up;
- updates, encryption of the disk, and no access from the internet;
- creating the bucket, the store keys and their rights (we supply the policy as a template), and replacing keys;
- no hidden trash or copies that outlive a delete;
- running `nava-purge reconcile` after a crash or restore.

**Changing the store later** doesn't move files. The owner switches new uploads off, with a deployment setting of `nava-core` that answers them with 501 while stored files still open. The owner then copies the files under the same object names with a tool of its own ("Don't copy `check/`", or the old pass comes along), changes the configuration and runs the check; `reconcile` then reports any that are missing.

**This isn't [ADR-023](ADR-023-adapters-and-secrets.md)'s adapter catalogue.** There each tenant chooses an adapter and brings a secret. Here the installation has one store, and its keys are deployment settings.

### How the default store runs (D3)

- **`--fsync` is on.** Without it, Versity confirms a write before the file is safely on disk.
- **`nava-purge reconcile` runs after every unclean restart of the store,** and after a restore. An alert reports the restart, and Operations starts the command as its runbook step; running it once too often does no harm. `--fsync` doesn't cover deletes, so a deleted file can come back after a power cut. For a tenant on hold it runs once the hold ends.
- **"`reconcile` after an unclean restart also covers removed tenants."** See "Removing a tenant's files".
- **The admin API is only on a local socket.** `files-init` mounts the socket's volume, runs as root and sends signed calls over it with its own small client, because Versity's command-line tool can't use a socket.
- **Four narrow store keys,** for `nava-core` (write, read), the worker (read), `nava-purge` (delete, list) and `nava-offboard` (all three). The administrator's key is used only by `files-init`. Tenant isolation between users never depends on the store: it comes from the database's tenant filter, D4 and D4a.

### Removing a tenant's files (D15)

> "Before the first delete and again just before the final transaction, `nava-offboard` reads the bucket's versioning and lock settings. It continues only if versioning was never turned on (`Suspended` counts as on) and there is no lock. Otherwise it stops and names the setting. An answer that the store doesn't support the feature counts as off; 'access denied' or any other error stops it. The report says: 'Files: N objects deleted, the store's listing is empty, versioning and lock were off at <time>.' For a store we didn't deliver, it adds: 'We can't see a trash, snapshots or copies inside this store. Its owner is responsible for them.'"

- **Rights for this:** the removal key may read both settings (`s3:GetBucketVersioning`, `s3:GetBucketObjectLockConfiguration`) and list versions (`s3:ListBucketVersions`). Our policy template grants that, and CI-14 tests it.
- **These answers count as "off":** an empty versioning status, `VersioningNotConfigured`, `ObjectLockConfigurationNotFoundError` and `NotImplemented`. Versity gives the first three.
- **What proves that a tenant was removed:** its row in `tenants`, which [ADR-022](ADR-022-tenant-offboarding.md) D8 keeps for good, says `state = 'deleted'`. Only the removal's last transaction can set that, never under a hold, and nobody can change it afterwards (ADR-022 D1). For such a tenant, `reconcile` deletes whatever is left under its prefix.
- **A missing row is never enough.** If `reconcile` finds files for a tenant that has no row, or can't read the row, it deletes nothing and reports them. It also leaves tenants in `closing` and `deleting` alone: those belong to `nava-offboard`. So D14 and ADR-022 stay as they are.

### Order of work

1. Tables, then store and scanner, then the worker, then the API, then a tenant's administrator can switch attachments on. Without a configured store the routes answer 501. Without a passed store check, only new uploads answer 501.
2. **The adapter and its test suite come with the store,** before anything uses them.
3. **SP-F2, a `Design spike`, before the routes that carry content are built.** It uses a throwaway version of them that streams and checks blocks as decided here. It asks whether 32 transfers at once slow down the creation of tickets (limit: 50 ms p95). It needs a CPU slot from the owner.
4. **If SP-F2 fails, only the deployment changes, and SP-F2 runs again:** `…/attachments/{aid}/content` goes to a second deployment of the same program, split by path. Its 4 database connections come from `nava-core`'s 20, so our total stays at 247, all that the database allows.
5. If this ships before ADR-022, its migration adds `tenants.legal_hold`. **No tenant with files may be removed until the removal step exists.**

## Consequences

- Two new services to run: the store and a scanner that needs about 4 GiB of memory, about $30 a month per installation at the prices in `docs/quality/cost-model-x4.md`.
- The epic's "signed, short-lived URLs" is replaced by D1.
- Password-protected files, and mail files (EML, MSG), are refused in the first version.
- **Left out of the first version:** adapters for stores that don't speak S3, such as Azure Blob (each needs a new adapter that passes the suite, and no other change), and **a bucket per tenant**. The latter would add stored keys per tenant, outgoing connections to addresses that tenants choose, and a security review. It would be a separate amendment.
- Exported reports and mail attachments can use the same store later. Each needs its own table and access rule.

## API test scenarios

Base: `/api/v1/records/{entity}/{id}/attachments`. For every operation: another tenant's ids, an unreadable ticket and an internal file without the right are the same 404; 401; 501 when switched off; invalid input writes nothing.

| Operation | Scenarios |
|---|---|
| `POST /` | 201; 501 without a passed store check; 403; 422 for name, size, type, comment, and each limit (ticket, storage, day); 429; 503. The same `Idempotency-Key` twice: one reservation |
| `PUT /{aid}/content` | 200; 409 in progress or expired; 422 wrong size or type; 429; 503. Sent twice: one file, one scan, one audit entry |
| `GET /` | 200 with only what the caller may see, also in the count |
| `GET /{aid}/content` | 200 and one audit entry; 409 not ready; 429; 503 with 0 bytes if the first block is wrong or the audit entry fails |
| `DELETE /{aid}` | 204; 403 for a file the caller can see but not delete. Repeated with the same `Idempotency-Key`: 204, one audit entry |

**Tests added after the first review** (CI-1 to CI-29 are in the RFC, section 11):

| Test | Case |
|---|---|
| **CI-12** | Upload and delete in a loop, uploads that store their file and never finish, and repeated attempts all stop at the daily limit, with the same answers with and without a hold |
| **CI-19** | 20 internal files on a ticket: each group can still add exactly 50 public ones |
| **CI-25** | Purge against a finishing upload, in both orders; start and finish after expiry, also under a hold |
| **CI-14** | The store test suite passes against Versity, and each broken store fails its rule. "A store that passed and then refuses deletes: the next run fails, and new uploads get 501. Versioning turned on after a pass: tenant removal stops." The removal key can read the versioning and lock settings. No test file is left under `check/` or `t/00000000-…/`. Without a pass record, or with one for another address, bucket or suite version: 501 for new uploads, and stored files still open |
| **CI-24** | A file that comes back: deleted for a tenant whose row says `deleted`; kept and reported for a tenant without a row, in `closing` or `deleting`, or on hold |
| **CI-29** | The memory cases above, and as many of the largest allowed archives as the worker takes at once |

## Invariants

All hold. Details: RFC section 8.

- **I1 to I3** (tenant wall, verified tenant, least rights): forced row security and the tenant in every table key. No new database role.
- **I4, I5** (one write path, one access layer): the ticket isn't written; the checks for comments are reused.
- **I6, I7** (outbox, safe to repeat): the scan starts through the outbox; every step can run twice.
- **I8, I9** (tenant code, chains): apps and AI have no route, and no event is sent.

## Risks and residuals

| # | Residual | Rating | Owner | Revisit trigger |
|---|---|---|---|---|
| **R1** | The scanner misses new malware. "Clean" means "nothing known found", and the screen says so | Medium † | Security & Multi-Tenancy Reviewer | An infected file gets through |
| **R5** | Whoever controls the store can read every tenant's files there. With an owner's store, that is the owner | Medium † | Security & Multi-Tenancy Reviewer | First tenant with regulated data |
| **R8** | The store we ship keeps no copies on other machines: a lost disk loses what was written since the last backup, as for the database today. With its own store, the owner carries this risk | Accepted (CTO) | Technical Lead | TICK-1732 (backups), before the first production tenant |
| **R17** | An owner's store passes the check and behaves differently later, for example after an upgrade. Wrong bytes are still caught by D4a; lost files and deletes that don't delete are not. Files could be lost, or stay after we report them deleted, but no tenant sees another's | Medium | Technical Lead | The first installation with its own store, or a removal stopped by the check in "Removing a tenant's files" |
| **R10** | Malware in a Zip64 archive inside a PDF or an old office file is checked only by ClamAV | Medium † | Security & Multi-Tenancy Reviewer | ClamAV fixes Zip64, or a report |
| **R13** | Under a hold, a tenant's deleted files add up to 12 GiB a day to the shared disk | Accepted (CTO) | Operations | The disk is 70% full: add disk or lower that tenant's limits |
| **R14** | Near a limit, an outside user can work out the total size of other customers' files. Not whose they are, and nothing about staff | Low | Security & Multi-Tenancy Reviewer | A tenant objects |
| **R15** | A few outside users (five, at 500 MiB each) can use up the day's 2 GiB for the tenant's other customers, until 00:00 UTC. Staff aren't affected | Accepted (CTO) | Product Manager | A tenant reports it |

† the author's rating. R2 to R4, R6, R7, R9, R11, R12 and R16 are in the RFC, section 10.

## Evidence

| Checked | Result |
|---|---|
| The store returns another tenant's file | Without D4a 26,181,632 bytes of it reach the person, with it 0 |
| Versity and SeaweedFS, functions only | Both pass. SeaweedFS has more to attack: in its usual form anyone on its network could read every file |
| Purge under a hold | The held tenant kept all its files. If purge can't read the hold, nothing is deleted |
| Daily limit, small model | The loop, unfinished uploads and repeated attempts stop at the limit, with the same answers with and without a hold |
| Header check, small program | Refuses the archives that cost too much memory, without allocating per entry |

**Still untested:**
- **The daily limit and the archive header check in the real program.** Nothing is built, and uploads at the same time weren't tried against the daily limit.
- **Any store but Versity.** SeaweedFS passed the earlier checks by hand, not this suite, which isn't built. By hand, Versity 1.12.0 met all seven requirements ([review](ADR-033/critique/technical-architect-own-store.md)).
- **The separate limits** for staff and outside users, and the worker's memory as a whole.
- **`--fsync` across a real power cut.** A trace shows that it flushes writes. No planned test cuts the power.
- **Speed:** SP-F2, and the cost of the daily sum.

## Rejected options

| Option | Why |
|---|---|
| Signed links to the store | Access is checked when the link is made, not when it is used, and a link can be passed on |
| SeaweedFS | Runner-up. Keeps copies, but is safe only as four containers and had 19 critical advisories in 2026 |
| MinIO, named in the epic | Archived, no more security fixes |
| Files in PostgreSQL | One tenant's 10 GiB would nearly double the database |
| A cloud provider's store | A new paid vendor: the owner's decision, if production moves to a cloud |
| ClamAV alone | Misses EICAR in Zip64 archives |
| "Any S3-compatible store", without a check | Stores differ. In Garage, for example, we found no key that can write but not delete |
| One limit for everyone | A refusal would tell a customer that staff files exist |
| Only hourly limits, or an alert, against a full disk | They slow it down but don't stop it |
| Counting the day from `file_objects` | Purge removes those rows only without a hold, so the count would reveal it |

More in the RFC, section 4.

**Dissent:** none.

## Competitive Gate (ADR-008)

[ADR-008](ADR-008-competitive-gate.md) asks whether a decision makes us measurably better than Salesforce, ServiceNow or Freshworks, and whether it repeats one of their known problems.

**Result:** PASS with accepted risk CP-SF-02 (platform limits)
1. **Axis moved:** none. Attachments are expected of any ticket product.
2. **Pain points:** avoids none claimed. Risks repeating CP-SF-02. Of the five points a limit must meet, four hold: the tenant wall needs it on shared machines, it is published, it is the same for every price tier, and it refuses before any side effect. The fifth, sized from a measurement, is **open**. Accepted until then. Owner: Solution Architect. Revisit when SP-F2 has run, or when a tenant hits a limit.
3. **Measured by:** SP-F2 (planned).
4. **Parity:** I1 to I9 unchanged.
