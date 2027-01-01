# Security & Multi-Tenancy Reviewer, round 1

> Copied from TICK-1998, comment `01a2cf38-a402-7001-b90e-c150005c5131`, 2027-01-01. Attached scripts and output are in [`../spikes/`](../spikes/README.md).

**Security critique, round 1: changes needed.** Requests can't cross tenants, but a compromised store could send one tenant's file to another through our API. Nothing is built, so nothing is exploitable today.

**Your questions**

| Question | Ruling |
|---|---|
| **Q1 · signed links** | Rejected. Downloads go through our API, as proposed |
| **Q2 · log each download** | **Yes**, overruling the proposal. After a stolen account, a tenant must know which identity documents were opened. One audit entry before the first byte, never shown in the ticket's history |
| **Q5 · password-protected files** | Refusing them is right, because we can't scan them. The message must say why |

**Blocking**

| # | Problem | Fix |
|---|---|---|
| **B1 · High** | If the store returns tenant B's file for tenant A's request, the RFC notices only at the end. In my test model, 26,181,632 of 26,214,400 bytes had already reached A | Save a hash per 1 MiB block and check each block before sending it: 0 bytes reached A. The scan must check the same hashes |
| **B2 · Medium** | The limits reveal internal files. A customer who sees 10 files but is refused after adding 30 knows staff hold 10 more. The tenant quota also shows the size of staff uploads | Count the 50-file limit separately for public and internal files. Give outside users their own quota, counted only from their files |
| **B3 · Medium** | The RFC doesn't say how files appear in a ticket's history, which customers can read. Names of internal files could show there | Use the same visibility check as the file list, or leave files out of history in the first version |

B2 and B3 are leaks within one tenant.

**For the other reviewers**
- **Postgres:** B1 adds up to 800 bytes of hashes per file, and B2 adds a column to `file_objects` and changes the quota sum. I want the database to keep enforcing that a file has its comment's visibility; the form of that key is yours.
- **Technical Architect:** please add to SP-F3 a PDF that opens without a password but restricts printing. Contracts often use this, and ClamAV may refuse it.

The critique file also has six non-blocking points and eight tests to add. I tested B1 with a small model, not with a real store. The other findings come from reading the RFC and the code.

VERDICT: CHANGES
RESULT: DONE

---

## Attached critique

## Critique round 1: Security & Multi-Tenancy Reviewer (RFC-067 rev 0)

Checked against `main` at `fe750b639`. Nothing of this design is built, so nothing is exploitable today.

**In short:** the request path keeps tenants apart. Three items block: a compromised store can send tenant B's file to tenant A through our API (B1), the limits reveal internal files (B2), and the ticket's history isn't covered (B3). Each has a small fix.

### Rulings

| Question | Ruling |
|---|---|
| **Q1 · signed links** | **D1 confirmed, signed links rejected.** A link checks access when made, not when used, and can be forwarded. It would also give the store a public address. R6 (a started download runs on for up to 10 minutes) is accepted |
| **Q2 · log downloads** | **Yes, overruling the proposal.** After a stolen staff account, a tenant must be able to say which identity documents were opened. Rules below |
| **Q5 · password-protected files** | **Refusing them is right.** We can't scan them, so "clean" would be false. Two conditions below |

**Q2 rules**
- One audit entry per `GET …/content` that passes its checks, **committed before the first byte**, as the audit export does (ADR-004 R19). If it can't be written, no bytes are sent.
- It holds the attachment id, ticket id and person. No file name. Previews count, because they return the whole file.
- It appears in the tenant's audit log only, **never in the ticket's history**. History is capped and refuses to load past the cap (`internal/audit/read/read.go`, `recordEntries`), so download entries could make it unreadable.
- ADR-004 R2's action list needs a value for this. The Solution Architect picks it.
- Ticket reads stay unlogged. Files differ: they are whole documents that leave the product.

**Q5 conditions**
- The person sees "password-protected files can't be checked", not "infected".
- SP-F3 also tests a PDF that opens without a password but restricts printing. Contracts and bank documents often use this. If ClamAV refuses it, record that in R7.

### Blocking

**B1 `blocking` · A compromised store can send B's file to A through our API.** Severity: High. Status: will bite us if the store is compromised.
- **Attack:** a person in tenant A downloads their own file, `GET /api/v1/records/incident/<A's ticket>/attachments/<A's file>/content`. The store answers with B's object. All our access checks pass, because the request is legitimate.
- **Why rev 0 fails:** §3 compares `sha256` at the end, then cuts the connection. By then the bytes have gone.
- **Proof:** `store-swap_test.go` models both designs with a 25 MiB file.

| Design | Status sent | Bytes of B's file that reached A |
|---|---|---|
| Rev 0: hash checked at the end | 200 | **26,181,632 of 26,214,400** |
| Hash checked per 1 MiB block, before sending | 503 | **0** |

- **Fix:** during upload, save one SHA-256 per 1 MiB block on the `attachments` row (at most 25, 800 bytes). On download, read a block, check it, then send it. Check the first block before sending headers. Cost: 1 MiB of memory per transfer.
- **The scanner needs it too:** `nava-worker` must check the bytes it scanned against the same hashes before writing `ready`. Otherwise the store can show the scanner a harmless file. Rev 0 doesn't say it checks.
- **Not fixed by this:** whoever controls the store can still read the files there directly (R5). R5 should say so.
- **Would change my mind:** encryption per file, with the key in the row and tenant and object id bound in. It also fixes this and closes R5, at more cost. I don't require it.

**B2 `blocking` · The limits reveal internal files.** Severity: Medium, within one tenant.
- **Files per ticket:** an outside user sees 10 files on their ticket and reserves more. `attachment_limit_reached` comes after 30 instead of 40, so staff hold 10 internal files. Repeating this shows when one is added. Staff without `internal` can do the same. That breaks D7.
- **Tenant quota:** near the limit, an outside user varies `size_bytes` until `attachment_quota_exceeded` stops. That gives the tenant's free space to the byte, and then the size of each file staff add.
- **Also:** 8 tickets with 50 files of 25 MiB fill the tenant's 10 GiB. One outside user could stop staff from attaching anything.
- **Fix:**
  1. Count the 50 per visibility: 50 public and, separately, 50 internal.
  2. Give outside users their own part of the quota, counted **only from files outside users uploaded**. `file_objects` needs a column for that. Keep staff usage out of that check.
  3. `limits` in the list answer shows fixed limits, never what is left or used. Tenant usage is for tenant administrators only.
- **Accepted:** staff can learn the tenant's total from the quota error. It points to no ticket.

**B3 `blocking` · The ticket's history isn't covered.** Severity: Medium, within one tenant.
- The RFC adds the audit subject `attachment` but never mentions `getRecordHistory`, which outside users can call. The create entry holds the file name and visibility.
- Today's code hides unknown subjects, so nothing leaks until someone adds attachments to history. The obvious change, filtering by ticket only, would show "passport-fraud-check.pdf" on an internal note to the customer.
- **Fix:** state that history gets attachment ids from the same function as the list, through `historyRelated` (`internal/server/records_comments.go`), as comments do. Create, scan result and delete entries all follow that rule. Or state that attachments don't appear in history in the first version.
- **Deleted files:** the name is set to NULL on the row but stays in the create entry. Say whether history still shows it. Removing it for good is an ADR-004 erasure.
- Support staff can read history (ADR-029), so "No change" for ADR-029 holds only if this is decided.

### Non-blocking, for the ADR

| # | Point | Change |
|---|---|---|
| **N1** | D7 names list, count and download only | `PUT` and `DELETE` use the same function **first**. Another person's reservation gets the common 404, never 403 or 409. The 403 on `DELETE` is only for a file the caller can see |
| **N2** | `comment_id` of an internal note, sent by someone who can't see it | The same 422 for missing, other tenant's, other ticket's, unseen, someone else's or too old. Check it in code, so no database error shows |
| **N3** | Removal and `reconcile` delete what the store lists | Refuse any listed key that doesn't start with exactly `t/<tenant id>/`, and stop. Refuse an empty tenant id. Otherwise a store fault in A's removal deletes B's files |
| **N4** | 4 outside users with 3 slow transfers each can hold all 10 of a tenant's slots | Outside users get at most half, as with the request rate (ADR-017 D16). Cut transfers that stay below a minimum speed |
| **N5** | One tenant's queue of slow archives delays scans for all | Limit scans running at once per tenant. Record as a risk at scale |
| **N6** | `clamd` opens hostile files from every tenant | Read-only container, not root, no store login, memory limit. Record as a risk: a compromised `clamd` can call files clean and see files while they are scanned |

### Confirmed

- **Cross-tenant requests:** the tenant comes only from the sign-in, the key is built from the transaction's tenant and the row id, and tables have forced RLS with `tenant_id` in every foreign key. Another tenant's id gives the common 404.
- **A bad row can't point at another tenant's object** (D4).
- **Visibility key on `comments`:** comments can't be edited (`nava_app` has SELECT and INSERT only), so a file's visibility can't drift from its comment. I want the database key kept, whatever its index costs; the Postgres reviewer rules on its shape.
- **Store rights per program:** the split is right. SP-F1 must prove it. `nava-core` can read every tenant's files if taken over (R3); accepted, as with its database login.
- **Download headers** (D12) and the ban on opening a file as a page.
- **Fails closed:** every scan result except clean.

### Tests to add to §11

| # | Must show |
|---|---|
| **CI-17** | The store returns B's object for A's key: 503, zero bytes of B's file, alert. Swapped in a later block: no byte of that block is sent |
| **CI-18** | The store gives the scanner other bytes than were uploaded: never `ready` |
| **CI-19** | 20 internal files on a ticket: an outside user and staff without `internal` can still add exactly 50 public ones. Every answer matches a ticket with no internal files |
| **CI-20** | Staff uploads don't change any quota answer an outside user gets |
| **CI-21** | History for the same two callers: no entry, name or count of an internal file, including after scan and delete |
| **CI-22** | A download writes one audit entry before the first byte. If that write fails: no bytes. Ticket history is unchanged |
| **CI-23** | `comment_id` in all six N2 cases: identical 422 |
| **CI-24** | A listing that contains B's key during A's removal: stops, B's object is still there |

I write these once the code exists.

**VERDICT: CHANGES** (B1, B2, B3)
