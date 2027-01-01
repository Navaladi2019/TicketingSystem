---
type: rfc
id: RFC-067
title: "How files attached to tickets are stored, checked and deleted"
status: DRAFT (rev 0, for critique round 1)
date: 2027-01-01
issue: TICK-1998
author: Solution Architect
reviewers: "Technical Architect; Security & Multi-Tenancy Reviewer; Postgres & Data Modeling Specialist"
code: "main at 347af55b"
---

# RFC-067: files attached to tickets

> **Invariants: check incomplete.** The project description is empty. I checked against I1–I9 in [[ADR-001-platform-blueprint]] instead (§8).
> **Number assumed.** RFC-065 is used on TICK-1994. I left 066 for TICK-1997, which is being written at the same time.

**What changes:** people can attach files to a ticket, or to a comment on it. Each file is checked for viruses before anyone can open it.
**Why:** tickets need screenshots, contracts and identity documents. Today the product can't store a file.
**What you'll see when it's done:** you add a file to a ticket and it shows "Being checked", then a download button. A customer never sees, or sees counted, a file on a staff-only note. An infected file can't be opened by anyone.
**Codes used below:**
- **Store** = the program that keeps the files; it speaks **S3**, the common protocol for file storage. **Object** = one file in the store. **Scanner** = ClamAV, an open-source virus checker; **`clamd`** is its server program.
- **`nava-core`** = our API. **`nava-worker`** = runs background steps for **Temporal**, our workflow engine. **`nava-purge`** = deletes expired rows every hour. **`nava-offboard`** = the designed, not yet built, command that removes a tenant. `nava_app`, `nava_worker`, `nava_purge`, `nava_offboard` = their database roles.
- **Tenant** = one customer organisation. **Outside user** = a tenant's own customer. **Internal note** = a comment only staff with the right `internal` see. **RLS** = the database's own tenant filter. **Outbox** = our table of work to hand to Temporal.
- **ADR-004** audit log. **ADR-007-A2** widget. **ADR-011** inbound mail. **ADR-017** outside users. **ADR-021** moving tenants between copies of the platform. **ADR-022** tenant removal. **ADR-027** encrypted connections. **ADR-028** environments. **ADR-029** support access.
- **D*n*** decisions, **R*n*** risks, **CI-*n*** tests, **SP-F*n*** spikes, **Q*n*** questions, all in this file.

## 1. Summary

- **Download and upload go through our API, and access is checked on every request.** No signed links. They can't meet the security condition (§4.1).
- **Store: SeaweedFS, on our own machines, behind a small S3 interface.** Apache-2.0, no paid vendor. MinIO, which the epic names, is archived and gets no security fixes.
- **Scanner: ClamAV, run by a Temporal workflow.** If it is down, files wait and stay closed. Nothing is lost, and saving tickets isn't affected.
- **The database records every object before it is written and until after it is deleted.** So a crash leaves nothing untracked.
- **The ticket isn't touched:** no new version, no conflict on open pages, and no added step when a ticket is saved.
- **Main cost:** two new things to run, a store and a scanner. The scanner needs about 4 GiB of memory.
- **Two checks can still change this design:** SP-F1 (the store's rights and behaviour) and SP-F2 (whether file traffic slows ticket requests). SP-F2 needs a CPU slot from the owner.

## 2. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1 · through the API** | `nava-core` streams files in both directions. The store has no public address. Access is checked when an upload is reserved, when its content starts, when it finishes, and at the start of every download | A right removed a second ago must count. A link that works by itself can be forwarded |
| **D2 · two-step upload** | `POST` reserves (name, size, visibility). `PUT …/content` sends the raw bytes. The reservation is bound to tenant, ticket and person; no upload token exists, the normal sign-in is used | Refuses too large, wrong type and over quota before any byte is sent. File names stay out of URLs and logs |
| **D3 · store** | One S3 interface, `internal/files`, with five calls: put, get, head, delete, list by prefix. Default: SeaweedFS. No multipart, signed links, versioning or expiry rules in the store | A smaller contract is easier to replace. Versioning would keep "deleted" files |
| **D4 · object key** | `t/<tenant id>/<random object id>`. Built from the transaction's tenant and the row's id, **never stored as text and never taken from a request**. Each attempt gets a new id, written with `If-None-Match: *` | A row can't point at another tenant's object. A retry can't overwrite a file |
| **D5 · three tables** | `file_objects` (what exists in the store), `attachment_uploads` (reservations), `attachments` (what people see). §3 | Later users of the store share the first table only |
| **D6 · who may attach** | Whoever may add a comment of that visibility: the same check, `AddComment`'s. An internal file needs `internal`. Outside users: public only, own or shared tickets as in ADR-017 and ADR-017-A1 | One rule, one function, no second access model |
| **D7 · who sees it** | List, count and download use one function. Missing, other tenant's, unreadable ticket, and internal without the right all get `getRecord`'s 404, byte for byte. The count covers only what the caller sees | No hint that an internal file exists |
| **D8 · files on comments** | `comment_id` is optional. Only the comment's author may attach, within 1 hour. The file takes the comment's visibility, enforced by a foreign key (§3) | An internal note's file can't be made public by mistake |
| **D9 · scan first** | New Temporal workflow `nava.file_scan`, started through the outbox in the transaction that finishes the upload. Only a clean result makes a file downloadable. **Anything else stays closed:** infected, password-protected, too deeply nested, over a scanner limit, or an unknown answer | Fails closed. By default ClamAV passes over content above its limits without an alert |
| **D10 · scanner down** | Uploads are still accepted. The scan retries for 7 days, at most 5 minutes apart. An alert fires after 15 minutes. After 7 days the file is `blocked`, reason `scan_unavailable` | A scanner restart doesn't lose anyone's file |
| **D11 · limits** | 25 MiB per file, 50 files per ticket, 10 GiB per tenant (operator may change it). Types from a fixed list. §5 | One tenant can't fill the disk for the others |
| **D12 · safe download** | Always `application/octet-stream`, `Content-Disposition: attachment`, `nosniff`, `Content-Security-Policy: sandbox`, `no-store`. §5 for previews | An uploaded page can't run as ours |
| **D13 · delete** | The uploader may delete their own file while they can read it. Staff with `write` on the ticket may delete any file they can see. It disappears at once; the object goes at the next purge run, hourly | A file on the wrong ticket must be removable. Comments can't be deleted today; files can |
| **D14 · legal hold** | While `tenants.legal_hold` is set, purge keeps every object of that tenant. Users notice nothing | A hold that only stops tenant removal would let users destroy evidence |
| **D15 · tenant removal** | `nava-offboard` exports the files, deletes every object under the tenant's prefix, and can't report success until a listing is empty. §6 | Today's removal design has no step for files |
| **D16 · ticket untouched** | No change to the ticket's row, `version` or `updated_at`, and no `record.changed` event, exactly as comments | Open pages get no conflict. Ticket save has 2.8 ms of its 50 ms left (`docs/budgets.md`) |
| **D17 · off by default** | Without a configured store, the routes answer `501`. A tenant administrator switches attachments on, separately for outside users | No half-working button |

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
| **`file_objects`** | `tenant_id`, `id`, `purpose` (`attachment`), `size_bytes`, `state` (`reserved`, `stored`, `doomed`), `expires_at` | Key `(tenant_id, id)`. **The row is committed before the object is written and deleted after the object is gone.** Quota = the sum of `size_bytes`, whatever the state. Exempt from audit: it holds no tenant content |
| **`attachment_uploads`** | `tenant_id`, `id`, `object_id`, `record_id`, `comment_id`, `visibility`, `file_name`, `media_type`, `size_bytes`, `created_by`, `attempt_until`, `expires_at` | Lives at most 1 hour. Exempt from audit: nothing has been attached yet |
| **`attachments`** | `tenant_id`, `id` (the upload's id), `object_id`, `record_id`, `comment_id`, `visibility`, `file_name`, `media_type`, `size_bytes`, `sha256`, `state` (`scanning`, `ready`, `blocked`), `block_reason`, `scanner_version`, `scanned_at`, `uploaded_by`, `created_at`, `deleted_at`, `deleted_by` | Audited, subject `attachment`: create, scan result, delete. On delete, `file_name` becomes NULL |

- **No foreign key from `object_id`:** the object's row goes when the object goes, and the `attachments` row stays.
- **Index:** `attachments (tenant_id, record_id, created_at, id) WHERE deleted_at IS NULL` serves the list, the count and the limit per ticket.
- **Visibility follows the comment:** `attachments (tenant_id, record_id, comment_id, visibility)` references a new unique key on `comments (tenant_id, record_id, id, visibility)`. With no comment, `comment_id` is NULL and PostgreSQL skips the check. Cost: one more index on each comment insert (**Q3**).
- **Quota:** the reservation takes a transaction-level advisory lock for the tenant, sums `file_objects`, then inserts. No counter can drift from what is stored. The sum's cost at 100,000 files is **unmeasured** (**Q3**).

### States

```mermaid
stateDiagram-v2
  [*] --> Reserved: POST
  Reserved --> Expired: not finished in 1 hour
  Reserved --> Scanning: PUT finished
  Scanning --> Ready: clean
  Scanning --> Blocked: anything else
  Ready --> Deleted: user deletes
  Scanning --> Deleted: user deletes
  Blocked --> Deleted: user deletes
  Expired --> [*]: purge removes object and rows
  Deleted --> [*]: purge removes object
```

A blocked file's object is doomed at once. Its row stays, so people see what happened.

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
  C->>DB: check rights, limits, quota, then reserve
  C-->>B: 201 with id
  B->>C: PUT content
  C->>DB: check rights, claim the attempt, commit
  C->>S: stream bytes, counting and hashing
  C->>DB: check rights, insert attachment, audit entry, outbox row
  C-->>B: 200 scanning
  W->>S: read object
  W->>V: stream it
  V-->>W: clean
  W->>DB: ready, with audit entry
```

**No database connection is held while bytes move.** This matters: the connection budget is exactly full, 247 of 247 (`docs/budgets.md`, "Connection sizing"). This design adds no pool and no role.

### What happens when something fails

| Failure | Result |
|---|---|
| Browser drops during `PUT` | Attempt released. A retry gets a new object id; the old object is doomed |
| `nava-core` dies during `PUT` | The attempt lapses after 11 minutes, the reservation after 1 hour. Purge removes the object if there is one |
| Answer to `PUT` is lost | The same `PUT` again returns 200 with the saved file, without reading the body (I7) |
| Two `PUT`s at once | The second gets 409 `attachment_upload_in_progress` |
| Fewer, or more, bytes than reserved | 422 `attachment_size_mismatch`, nothing attached |
| Store down | `POST` and `PUT` give 503 `file_store_unavailable`. Tickets and comments work as usual; `/readyz` doesn't depend on the store |
| Scan result written twice | The update applies only `WHERE state = 'scanning'` |
| Stored bytes don't match `sha256` on download | The connection is cut before the end, and an alert fires |

## 4. Options considered

### 4.1 Download path

The condition (`docs/adr/ADR-007/A2/critique/security-round1.md`, § D6): only through the API, ticket and visibility checked on every download, no long-lived link.

| Option | Meets it? | Result |
|---|---|---|
| **A. Stream through `nava-core`** | Yes | **Chosen** |
| **B. Signed store link, 60 s or less** | **No.** The check happens when the link is made, not when it is used. AWS calls these links bearer tokens: whoever holds one can use it, and S3 checks the signer's rights, not the user's. One link can't be withdrawn without withdrawing the key that signed it. It would also give the store a public address | Rejected |
| **C. One-time link to our own API, checked again on use** | Could, if it also required the sign-in | Not needed: every client can send its sign-in (below). Kept for a client that can't |

**How each client downloads.** The portal has a session cookie, so a plain request works. The console and the widget hold a token in memory and a plain link can't carry it, so they fetch the file and save it from memory. That is acceptable at 25 MiB and is one reason for the limit.

**This replaces the epic's wording** ("signed, short-lived URLs"). TICK-25 needs the same correction. **Security rules on this in round 1 (Q1).**

### 4.2 Store

Licences and project status were read from GitHub on 2027-01-01.

| Option | Paid? | For | Against | Result |
|---|---|---|---|---|
| **SeaweedFS** | No | Apache-2.0. Active (4.60 on 2026-12-31). Documents rights per key, conditional writes and replication | Large surface. **At least 20 security advisories since November 2026, 4 of them critical.** Most are in internal ports and features we don't use; one lets a key with write rights change bucket settings, so SP-F1 tests that | **Recommended**, if SP-F1 passes |
| **Versity S3 Gateway** | No | Apache-2.0, active (v1.12.0). Serves a plain folder over S3, so less to attack and easy to back up | Copies and failover depend on the disk beneath it | **Runner-up**, tested in the same spike |
| **Garage** | No | Made for self-hosting | No bucket policies; we found no way to allow writing without deleting. AGPL, which counted against Zitadel in ADR-001 because we ship on-premise | Rejected |
| **MinIO** | Community edition free | Named in the epic | **Archived.** Last community release October 2025, no more fixes | Rejected |
| **Files in PostgreSQL** | No | Nothing new to run. RLS, backup and removal come free | Every byte also goes through the write-ahead log and every database backup. Our cost model puts 500 seats at 11.4 GiB of data, so **one tenant using its 10 GiB would nearly double the database** | Rejected |
| **A cloud provider's S3 service** | **Yes** | Nothing to run; copies included | New vendor. Where production runs isn't decided (ADR-028) | **Owner's decision** if production goes to a cloud. Same interface, so configuration only |

**How we contain SeaweedFS:**
- Its own network, `files`, joined only by the four programs that need it, and only its S3 port is reachable from them. Its internal ports are not.
- Encrypted connection with our own certificate authority (ADR-027).
- No temporary credentials, no anonymous access, no bucket policy as a safeguard.
- **Tenant isolation never depends on the store.** It comes from RLS and D4.

| Program | May do | Why not more |
|---|---|---|
| `nava-core` | Put, get | It faces users. It can't delete or list |
| `nava-worker` | Get | Only scans |
| `nava-purge` | Delete, list | Never reads content |
| `nava-offboard` | Get, delete, list | One-shot; key on the operator's machine only |
| `files-init` (one-shot) | Administrator | Creates the bucket and keys. No running service holds this key |

### 4.3 Scanning

| Option | Result |
|---|---|
| **ClamAV from a Temporal workflow** | **Chosen.** Free, files stay on our machines, retries are built in |
| ClamAV during the upload request | Simpler, but every scanner restart fails uploads, and the person waits |
| A paid scanning service | New vendor, and customer files would leave production, which ADR-028 D10 forbids |
| A separate polling service | New role and connections; the budget is full |

- **Version:** ClamAV 1.4 LTS, now 1.4.7. Its fixes end on 2027-08-15, so move to the next LTS before then. 1.5 is the alternative; the Technical Architect picks the pin.
- **Isolation:** `clamd` has no sign-in of its own, so it gets a network shared only with `nava-worker`, and no internet. A separate container downloads the signatures into a shared volume.
- **Settings that matter:** `AlertExceedsMax yes`, `AlertEncrypted yes`, stream and file limits above 25 MiB.
- **Proof it works:** every 5 minutes the worker scans the EICAR test string, a harmless file all scanners must detect. If it isn't detected, scanning stops and an alert fires. Signatures older than 48 hours alert; older than 7 days stop scanning.

## 5. API and limits

Base: `/api/v1/records/{entity}/{id}/attachments`. All five are marked for outside users.

| Operation | Success | Specific refusals |
|---|---|---|
| `POST /` `{file_name, size_bytes, visibility, comment_id?}`, `Idempotency-Key` | 201, upload id | 403 `forbidden`; 422 `attachment_too_large`, `attachment_type_not_allowed`, `attachment_name_invalid`, `attachment_limit_reached`, `attachment_quota_exceeded`, `attachments_not_enabled`; 503 `file_store_unavailable` |
| `PUT /{aid}/content`, raw bytes, `Content-Length` required | 200, attachment | 409 `attachment_upload_in_progress`; 422 `attachment_size_mismatch`, `attachment_type_not_allowed`; 429; 503 |
| `GET /` | 200: items, count, `may_attach`, limits | |
| `GET /{aid}/content` | 200, bytes | 409 `attachment_not_ready` with its state; 429; 503 |
| `DELETE /{aid}`, `Idempotency-Key` | 204 | 403 `forbidden` |

Every operation also has 401, the common 404 (D7), 500 and 501.

**Code that must change for the content route.** Two places read a whole body into memory with a 1 MiB cap: `StrictBody` (`internal/platform/apihttp/apihttp.go:123`) and the idempotency middleware (`internal/platform/idempotency/idempotency.go:292`). Both get an explicit list of streaming routes, with a test that the list holds exactly one. That route needs no `Idempotency-Key`: the upload id does the same job. The request validator must skip this body too. Sign-in, outside-user gate, client gate and rate limit stay in front, in the same order.

**Time limit:** 10 minutes per transfer, set for that request only. It must stay below the 16 minutes that ADR-022-A1 allows, or tenant removal could miss a late write. The same constants test covers it. `nava-core`'s normal limits are 15 s to read and 30 s to write.

| Limit | Value | Changed by |
|---|---|---|
| File size | 25 MiB, the mail gateway's limit too (ADR-011) | Tenant may lower |
| Files per ticket | 50 | Fixed |
| Storage per tenant | 10 GiB | Operator, in `tenant_limits` |
| Transfers at once | 3 per person, 10 per tenant, 32 per `nava-core` process, then 429 | Operator |
| Types | PDF, PNG, JPEG, GIF, WebP, TXT, CSV, LOG, JSON, DOCX, XLSX, PPTX, ODT, ODS, ODP, ZIP, EML, MSG | Tenant may remove types, not add |

**All of these are starting values, not measurements.**

- **Type check:** the ending must be on the list and the first bytes must fit it. The browser's own statement is ignored. HTML, SVG, scripts, programs and macro files aren't on the list.
- **Names:** at most 255 bytes; no path, control or text-direction characters. Shown as text. Never in a key, log line, metric or error.
- **Previews:** only PNG, JPEG, GIF and WebP, and only inside an `<img>`. **The console and widget must never open a downloaded file as a page:** a file held in memory belongs to our own address, so a script in it would run as the user. Lint enforces this.

## 6. Existing parts this changes

| Part | Change |
|---|---|
| **ADR-001** | A.2: the Temporal server allows the workflow `nava.file_scan`, started by the relay only. Policy PR with Security review. A.3: `nava_purge` gets SELECT and DELETE on expired or doomed `file_objects` and on expired `attachment_uploads`, added to the pinned policy list. For D14 that policy also reads the tenant's `legal_hold` |
| **ADR-004** | New audit subject `attachment`. The scan result is written as a system actor. Downloads aren't logged, as with all reads today (**Q2**) |
| **ADR-007-A2** | A2-9 is satisfied once the API ships. The widget may then add the `attachment` part and the event `nava-attached`, with ids only |
| **ADR-011** | Risk IR13's trigger fires. Mail files stay out of the first version |
| **ADR-017** | Five more operations for outside users. The uploader is shown by the same name rules as a comment's author |
| **ADR-021** | Moving a tenant must also copy its objects, before the pause. To design when moves are planned |
| **ADR-022** | Below |
| **ADR-027, 028** | The store gets a certificate. The bucket carries the environment label, and programs refuse a wrong one. A practice copy of the database gets no store login |
| **ADR-029** | No change: the routes aren't open to support staff |
| **Compose, pins, budgets** | Store, scanner, signature updater, init job; image pins with reasons; the limits above |

### Tenant removal (ADR-022)

| Step | Addition |
|---|---|
| **Export (D4)** | The ZIP gains `files/<attachment id>` for each clean file, with name and `sha256` in the manifest. Blocked and unscanned files are listed with the reason, not included |
| **Delete (D9)**, after runs have ended, before rows | Read the legal hold, then delete up to 1,000 objects under `t/<tenant>/`; repeat. Done when two listings are empty. It uses the listing, not our rows, so an untracked object goes too |
| **Proof (D13)** | The final transaction also requires an empty listing. The report adds objects and bytes deleted |
| **Table list (D16)** | `attachments`: `export: rows`, `delete: rows`. `file_objects`, `attachment_uploads`: `export: none`, `delete: rows`. `external:` gains the value `files` |

**Backups.** The store needs its own backup, encrypted and kept no longer than `offboard.backup_retention`. TICK-1732 designs it. After a restore, `nava-purge reconcile --tenant <id>` compares the listing with the rows: it deletes objects older than 24 hours that have no row, and reports rows whose object is missing.

**Erasing one person** in a live tenant: that job (deferred in ADR-022) must also doom the files that person uploaded.

### Existing tickets, running workflows, rollout

- **Tickets:** no backfill. Existing ones start with no files.
- **Running workflows:** unaffected. No workflow can react to a file in the first version.
- **Order:** (1) tables, and the new key on `comments` built without blocking writes; (2) store and scanner; (3) Temporal server and `nava-worker`, which must know the new workflow first; (4) `nava-core`; (5) switch on per tenant.
- **Suspended tenants:** the scan step follows the existing hold rules (`internal/workflow/interp/hold.go`).
- **Undo:** switch it off. Files stay stored.
- **ADR-022 isn't built.** `legal_hold` comes with S64. Whichever of the two ships second adds the purge filter and the removal step. **No tenant may be removed while it has files and the step is missing.**

## 7. Later users of the store

None needs a different store design. Each adds a `purpose` and its own table and access rule.

| User | What it will need |
|---|---|
| **Exported reports** | An expiry on `file_objects`. Access for the requester only, checked again on download. May need more than 25 MiB |
| **Files in mail** (ADR-011) | Our mail service writes the object; then the same scan. Also a mail cap above 1 MiB |
| **App code** (ADR-026) | Nothing now: versions are at most 256 KiB and live in the database |

**Left out of the first version:** these three, apps and workflows reading files, support staff access, searching inside files, thumbnails, replacing a file, resuming an upload, scanning old files again.

## 8. Invariants (ADR-001)

| | Result |
|---|---|
| **I1** tenant wall | Held. RLS on all three tables; key built from the transaction's tenant (D4). Two new pinned purge policies |
| **I2** tenant source | Held. Never read from a key, listing or header. Purge takes it from the row; `nava-offboard` and `reconcile` from the operator, as today |
| **I3** least privilege | Held. No new database role. Four separate store keys |
| **I4** one write path | Held for `attachments`. The ticket isn't written, so there is no version to check |
| **I5** one access layer | Held. `AddComment`'s and the comment list's checks are reused |
| **I6** outbox only | Held. Objects are read only in an activity |
| **I7** idempotent | Held. See the failure table in §3 |
| **I8** tenant code | Held. Apps and AI have no route |
| **I9** chains | Not touched: no event |

## 9. Speed

| What | Budget | Status |
|---|---|---|
| Create a ticket, 8 at once | p95 ≤ 50 ms, unchanged | **`verify-by-spike` SP-F2** |
| List a ticket's files | p95 ≤ 50 ms | Unmeasured; ≤ 50 rows from one index |
| Reserve an upload | p95 ≤ 50 ms | Unmeasured; depends on the quota sum |
| Scan | Report only | Unmeasured |

| Spike | Question | If it fails | CPU slot? |
|---|---|---|---|
| **SP-F1 · store** | For SeaweedFS and Versity: can one key put and get but not delete, list or change bucket settings? Does `If-None-Match: *` refuse an existing key? Does a broken upload leave no object? Does a deleted object stay deleted? Can it stream a body without holding it in memory, over TLS? | SeaweedFS fails: take Versity. Both fail on rights: accept a wider key and record the risk, or revisit §4.2 | No |
| **SP-F2 · shared process** (`Design spike`) | With 32 transfers of 25 MiB running, does ticket create stay within 50 ms, and by how much does memory grow? | The content routes move to a **second deployment of the same program**. API, tables and rules stay | **Yes, owner** |
| **SP-F3 · scanner** | Are EICAR, a password-protected ZIP, a ZIP bomb and an oversized file all refused? What happens during a signature reload? | Change settings or version | No |

SP-F1 and SP-F3 should run before acceptance. SP-F2 runs before the stories that build the content routes.

## 10. Risks

| # | Risk | Owner | Look again when |
|---|---|---|---|
| **R1** | ClamAV misses new malware. "Clean" means "nothing known found", and the screen must say so | Security Reviewer | An infected file gets through |
| **R2** | A file clean on Monday may be known as bad on Friday. `scanner_version` is saved so files can be scanned again later | Security Reviewer | First such report |
| **R3** | Someone who takes over `nava-core` can read every tenant's files if they know the ids, as with its database login today. It can't delete or list them | Solution Architect | Tenants need their own keys |
| **R4** | SeaweedFS has more security holes. Contained by network, TLS and narrow keys | Technical Lead | Any advisory on its S3 port |
| **R5** | Files aren't encrypted by us; disk encryption is the host's job, as for the database | Security Reviewer | First tenant with regulated data |
| **R6** | A download that has started runs on for up to 10 minutes after access is removed | Solution Architect | A customer needs less |
| **R7** | Password-protected files are refused, and some people send contracts that way | Product Manager | Customers complain |
| **R8** | A single store machine loses files written since its last backup | Technical Lead | Before the first production tenant (TICK-1732) |
| **R9** | `nava-offboard`'s store key reaches every tenant's files | Security Reviewer | A second use of that key |

**Running cost**, from the prices in `docs/quality/cost-model-x4.md`: the scanner at 1 vCPU and 4 GiB is about **$30 a month** per installation. The store's size is unmeasured; disk is $0.10 per GiB a month, so a full 10 GiB tenant costs about $1 per copy.

## 11. Tests

Each operation also gets an HTTP-to-PostgreSQL test for every status it documents.

| # | Must show |
|---|---|
| **CI-1** | Tenant B's token with tenant A's ids, on all five operations: the common 404, byte for byte; nothing written |
| **CI-2** | An outside user, and staff without `internal`, on a ticket with an internal file: not in the list, not in the count, 404 on download. **A version of the code without the filter must fail this test** |
| **CI-3** | Access removed between `POST` and `PUT`, during `PUT`, and between two downloads: refused each time, nothing attached |
| **CI-4** | `scanning` and `blocked` files: 409, no bytes. EICAR, encrypted ZIP, nested ZIP and an over-limit file all end `blocked` |
| **CI-5** | Scanner stopped: upload accepted, download refused; scanner back: `ready`, with exactly one audit entry for the result |
| **CI-6** | `nava-core` killed at each step of `PUT`: after purge, no object without a row and no row without an object |
| **CI-7** | The same `POST` twice: one reservation. The same `PUT` twice: one file, one audit entry, one scan |
| **CI-8** | Invalid name, size, type, visibility or comment: 422, and no row or object |
| **CI-9** | 20 reservations at once against the last 30 MiB of quota: never exceeded. Tenant B unaffected |
| **CI-10** | An internal comment with a public file is refused by the database itself |
| **CI-11** | Ticket `version` and `updated_at` are the same before and after; an open edit still saves |
| **CI-12** | Delete under a legal hold: gone for users, still in the store. Hold cleared: gone after purge |
| **CI-13** | Tenant A removed: empty listing, B's files unchanged. An object without a row is removed too. A hold set halfway stops it |
| **CI-14** | `nava-core`'s key gets "denied" on delete and list; the worker's on put; purge's on get |
| **CI-15** | No database connection is in use while bytes are streaming, up or down |
| **CI-16** | HTML renamed to `.png`: refused. All download headers of D12 present |

## 12. Questions

| # | Question | For |
|---|---|---|
| **Q1** | Do you confirm D1, and the rejection of signed links in §4.1? | Security |
| **Q2** | Should each download write an audit entry? I propose **no**, like other reads. Identity documents may justify it | Security |
| **Q3** | Is the unique key on `comments` worth its cost, or is a check in code enough? Is a sum under a lock right for the quota? | Postgres |
| **Q4** | Can SP-F1 and SP-F3 run in round 1? Which ClamAV line do we pin? | Technical Architect |
| **Q5** | Is refusing password-protected files acceptable (R7)? | Security |

**For the owner:** nothing now. A CPU slot is needed later for SP-F2, and a vendor decision only if production moves to a cloud store.

## Competitive Gate (ADR-008)

**Result:** PASS
1. **Axis moved:** none. Attachments are expected of any ticket product.
2. **Pain points:** avoids none claimed. Limits against the five-point test for CP-SF-02: published, equal for all tiers and refused before any side effect. The fifth point, sized from a measurement, is **open** until SP-F2.
3. **Measured by:** SP-F2 (planned).
4. **Parity:** I1–I9 held (§8).

## Sources

- Code: paths as cited, at `347af55b`. Designs: `docs/adr/`.
- [S3 presigned URLs](https://docs.aws.amazon.com/AmazonS3/latest/userguide/using-presigned-url.html), [S3 conditional writes](https://docs.aws.amazon.com/AmazonS3/latest/userguide/conditional-writes.html)
- [SeaweedFS](https://github.com/seaweedfs/seaweedfs) and its [advisories](https://github.com/seaweedfs/seaweedfs/security/advisories), [Versity S3 Gateway](https://github.com/versity/versitygw), [MinIO](https://github.com/minio/minio), [Garage S3 support](https://garagehq.deuxfleurs.fr/documentation/reference-manual/s3-compatibility/)
- ClamAV: [Docker and memory](https://docs.clamav.net/manual/Installing/Docker.html), [support dates](https://docs.clamav.net/faq/faq-eol.html), [clamd protocol](https://docs.clamav.net/manual/Usage/ClamdProtocol.html), [a case of large files recorded as clean](https://github.com/digirati-co-uk/digital-preservation/issues/371)
- **Read but not run:** every statement about SeaweedFS, Versity and ClamAV behaviour comes from documentation. SP-F1 and SP-F3 test them.
