---
type: adr-erratum
id: ADR-033-E1
title: "Erratum E1 to ADR-033: what cleanup may read under a legal hold, and what the switches refuse"
status: PROPOSED
date: 2027-01-01
issue: TICK-2040
rfc: "none (settled in the plan check, PLAN-033 Q1 to Q10, on TICK-2015)"
supersedes: none
amends: "[[ADR-033-ticket-attachments]] D14, D15, \"Using another store\", \"Changing the store later\", \"Order of work\" and the API test scenarios; RFC-067 D17, sections 3, 4.3, 5 and 6; [[ADR-022-tenant-offboarding]] D2, for one read policy; PLAN-022 D-22-17"
evidence: "docs/adr/ADR-033/E1/spikes/README.md"
deciders: "Solution Architect (author); reviews by the Security & Multi-Tenancy Reviewer, the Postgres & Data Modeling Specialist and the Technical Architect are open"
---

# ADR-033 erratum E1: what the plan check settled

**Status: PROPOSED, 2027-01-01.** Three reviews are open. Nothing is built yet.

**What changes:** nine details in the design for files on tickets. Most are about the hourly cleanup of deleted files, about customers whose data must be kept because of a legal dispute, and about what people are told while uploads are switched off.
**Why:** checking the delivery plan showed that the design left these open or said something else. Its text wins over the task texts. Followed word for word, it could let a repair command delete files that must be kept as evidence, or let a user notice that a company's data is being kept.
**What you'll see when it's done:** nothing yet, because files on tickets aren't built. In the finished product, files that must be kept survive every cleanup and repair, and users get the same answers whether or not a company's data is being kept.

**Codes used below**
- **ADR-033** = the design for files on tickets; **RFC-067** = its binding details; **PLAN-033** = its delivery plan. **ADR-022** = the design for removing a tenant; **PLAN-022** = its plan; **S64** = the story that builds it. **D*n*** = a decision in one of them, **D-22-17** = one in PLAN-022. **CI-*n*** = a test in RFC-067. **E1-*n*** = a decision here. **TICK-*n*** = a task.
- **Tenant** = one customer company. **Hold** = `tenants.legal_hold`, an order to keep a tenant's data; users must not notice it. **Allowed states** = `provisioning`, `active`, `suspended`, `abandoned`; `closing`, `deleting` and `deleted` are the **closed** ones.
- **`nava-core`** = our API. **`nava-purge`** = the hourly cleanup, with the database role `nava_purge`; **`reconcile`** = its command that compares the file store with the database. **`nava-offboard`** = the command that removes a tenant.
- **`file_objects`** = the table of what is in the store; `doomed` = to be deleted. **`attachment_uploads`** = uploads not finished. **Claim** = the step that marks an upload as running, before any byte is stored. **Charged** = counted toward the day's limit.
- **Policy** = the rule by which PostgreSQL decides which rows a role sees or changes; `USING (true)` shows every row. **Right** = the permission to use a table or column at all.
- **Gate** = the check that the store has passed its test suite. **`NAVA_ENV`** = the setting that says which environment a program belongs to: `dev`, `ci`, `staging` or `production`.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1 to I9: all hold. For I1 (tenants apart), E1-1 widens what one background role may read, and nothing that it may change.

## Decision

| # | Decision | Corrects |
|---|---|---|
| **E1-1 · a hold limits changing, not reading** | The policy by which `nava_purge` reads `file_objects` is `USING (true)`, with the right to read only `tenant_id`, `id`, `state` and `expires_at`. **Every policy by which it changes or deletes, on all three tables, keeps RFC-067's positive rule:** the tenant's row is visible, not on hold, and in an allowed state. Its read policy on `attachment_uploads` keeps that rule too. **Each cleanup query repeats the positive rule.** Otherwise a held tenant's rows fill the batch of 1,000 and nobody's files are cleaned. It must ask "is this tenant allowed?", never "is it not on hold?": the file leaves the store before its row is deleted, so the database's refusal would come too late. | RFC-067 §3, "The legal hold rule is positive"; ADR-022 D2, which adds the state filter to every `*_purge_select` policy: not to this one |
| **E1-2 · `reconcile` checks that it can see** | Without the right, PostgreSQL gives an error. Without the **policy**, or with a narrower one, it returns fewer rows and no error, and files would look as if they had no row. So for each batch, in one transaction, `reconcile` first reads the rows and then confirms in `pg_policies` that it was shown all of them: a permissive policy for reading `file_objects` with the condition `true` applies to `nava_purge`, and no restrictive one does. Otherwise it deletes nothing and exits with 1. In the same transaction it reads the tenant's hold and state again. Only then does it delete in the store. | RFC-067 §6, "Backups" and "Removed tenants" |
| **E1-3 · old uploads don't reveal a hold** | Cleanup removes an unfinished upload once it is expired and its UTC day is over, but not under a hold. So from that moment `PUT` answers the common 404, **whether or not the row is still there.** Before it, an expired one is 409 `attachment_upload_expired`. "Uploads per person and hour" counts those created in the last hour **and** in the current UTC day, for the same reason. | RFC-067 §3 and §5 |
| **E1-4 · what cleanup sees of a tenant** | `nava_purge` may read `id`, `state` and `legal_hold` of **every** tenant, closed ones too, and no other column. `reconcile` needs this to tell "closed" and "on hold" from "no row". It gets a policy of its own on `tenants`, apart from the relay's. Because that policy hides nothing, **every other purge policy names the allowed states itself,** except the one in E1-1. | PLAN-022 D-22-17 (1), which shows purge only the allowed states; RFC-067 §3 |
| **E1-5 · the tenant's own switch** | 501 is about the installation. With the **tenant's** switch off, `POST` and `PUT` are 422 `attachments_not_enabled`, and nothing is written. Files that are already there can still be listed, downloaded and deleted. The same holds for the separate switch for outside users. | ADR-033, "API test scenarios": "501 when switched off" |
| **E1-6 · the gate** | It closes `POST`, **`PUT`**, and **an administrator's switching on**. See "Order of the answers". Switching off always works. | ADR-033, "Using another store", "Order of work"; RFC-067 D17, which names only `POST` |
| **E1-7 · a failed attempt** | One rule for every failure after the claim: in one transaction the old object is `doomed`, and a new id of the same size is reserved and charged, until the upload's own expiry. If the day has no room, no id is reserved. That covers a dropped browser, wrong size or type, a store error, and a transfer that is too slow or too long. **Two failures end the upload instead:** the person lost access while sending, or the reservation expired. **If `nava-core` dies, or can't save this transaction,** RFC-067's rule stays: the attempt lapses after 11 minutes. A refusal before the claim changes nothing. | RFC-067 §3, failure table, which says this only for a dropped browser |
| **E1-8 · the bucket's name** | It ends in `-<NAVA_ENV>`, for example `nava-files-production`, in an owner's own store too. Every program that uses the store compares the ending with its own `NAVA_ENV` at start and refuses to use another bucket. A label inside the bucket wouldn't work: `nava-purge` may neither read content nor list outside `t/`. | RFC-067 §6, "The bucket carries the environment label", which doesn't say how |
| **E1-9 · encrypted archives** | An encrypted ZIP entry is `blocked` with the reason `encrypted`, as a password-protected PDF is. So the person reads "Password-protected files can't be checked". | RFC-067 §4.3, where the limits table says `archive_rejected` |

### Order of the answers (E1-5, E1-6)

The first line that applies decides. Lines 1 to 5 change nothing.

| | Condition | `POST` | `PUT` |
|---|---|---|---|
| 1 | No store configured | 501 | 501 |
| 2 | The caller may not see it | the common 404 | the common 404, also for another person's reservation |
| 3 | The file is already attached | – | **200 with the saved file.** Otherwise a lost answer couldn't be repeated once uploads are off |
| 4 | No pass record, or the owner switched uploads off | 501 | 501 |
| | The store can't be reached | 503 `file_store_unavailable` | 503 `file_store_unavailable` |
| 5 | The tenant's switch is off | 422 `attachments_not_enabled` | 422 `attachments_not_enabled` |
| 6 | Everything else | as RFC-067 §5 | length, then the claim |

- **An administrator who switches files on** gets 501 on lines 1 and 4, and 503 if the store can't be reached: then the check hasn't failed, the store is down.
- **`PUT` is closed too** because a late one would write to the old store while its files are being copied to a new one.
- **An upload that is already running isn't stopped** by a switch. So whoever changes the store switches uploads off on every `nava-core` and then **waits 11 minutes** before copying. This adds to "Changing the store later".

## Evidence

[Checks on PostgreSQL 16.10](ADR-033/E1/spikes/README.md), simplified tables, correctness only.

| Rule | Without it | With it |
|---|---|---|
| E1-1, tenant rule in the query | 1,001 `doomed` rows of a held tenant: the batch deletes 0 rows, and another tenant's file waits | The other tenant's file is cleaned, the held tenant's stay |
| E1-1, asked positively | If the policy on `tenants` is missing, "not on hold" finds all 1,003 files | Finds 0 |
| E1-2, the policy's condition | A dropped policy shows 0 rows. **A narrowed one exists, and a held tenant still looks empty** | Both are recognised. Once the transaction has read the table, the policy can't change until it ends |
| E1-4 | – | Three columns of every tenant; any other column is an error |

**Not verified:** E1-3 and E1-5 to E1-9 are reasoned, not run, and no file store took part. Their tests come with the code.

## Tests

Added to those in ADR-033 and RFC-067.

| # | Test | Task |
|---|---|---|
| 1 | The rights and policies of E1-1 and E1-4 on the real tables, pinned by the catalogue check. Under a hold, `nava_purge` sees every `file_objects` row and changes none | TICK-2026 |
| 2 | 1,001 `doomed` rows of held tenant A: B's deleted file is cleaned in the same run. The same with A in `closing`, once S64 is built | TICK-2031 |
| 3 | `tenants` policy missing: **no object leaves the store,** in cleanup and in `reconcile` | TICK-2031 |
| 4 | `reconcile` with the read policy on `file_objects` dropped, narrowed to open tenants, or joined by a restrictive one: exit 1, nothing deleted | TICK-2031 |
| 5 | `PUT` to an abandoned upload before and after midnight UTC, and uploads per hour across midnight; each with and without a hold, with and without a cleanup run: the same answers | TICK-2029, TICK-2030 |
| 6 | Every line of "Order of the answers"; a repeated `PUT` of an attached file is 200 with uploads off, without a pass record, and with the tenant's switch off | TICK-2029, TICK-2030 |
| 7 | Each failure after the claim: a second `PUT` with the right file succeeds and is charged again. After lost access or expiry no new id exists | TICK-2030 |
| 8 | A bucket with another ending: the program refuses it | TICK-2022, TICK-2023 |
| 9 | An encrypted ZIP entry ends `blocked`, `encrypted` | TICK-2027 |

**API scenarios changed** (base `/api/v1/records/{entity}/{id}/attachments`)

| Operation | Scenarios |
|---|---|
| `POST /` | Also 422 `attachments_not_enabled`, and 503 when the store can't be reached; both write nothing |
| `PUT /{aid}/content` | Also 501 without a pass record or with uploads off; 422 `attachments_not_enabled`; 404 for an expired upload whose day is over; 200 for a repeated one in all these cases |
| `GET /`, `GET /{aid}/content`, `DELETE /{aid}` | 200, 200 and 204 with the tenant's switch off. 501 only without a configured store |
| Switching files on | 501 without a pass record; 503 when the store can't be reached; both write nothing |

**For tasks already written:** they follow E1 except on two points. TICK-2031 must check the policy's condition and not only that it exists (E1-2), and ask the positive question in its queries (E1-1). TICK-1605 (S64) must leave `file_objects`' read policy without the state filter (E1-1) and purge out of the relay's policy on `tenants` (E1-4).

## Risks and residuals

| # | Residual | Rating | Owner | Revisit trigger |
|---|---|---|---|---|
| **E1-R1** | Around 00:00 UTC a person can reserve up to twice the hourly number of uploads, because the count starts again. The daily limit still caps the bytes | Low † | Solution Architect | The daily limit is raised or removed |
| **E1-R2** | Whoever takes over `nava-purge` can read, for every tenant, whether it is on hold or closed, and the ids and states of its files. Not names, sizes or content. Its store key can already list and delete files | Low † | Security & Multi-Tenancy Reviewer | `nava_purge` gets a further column of `tenants` or `file_objects` |

† the author's rating, open for Security's review.

## Rejected options

| Option | Why |
|---|---|
| Hide held tenants from purge completely | `reconcile` would take their files for files without a row and delete evidence |
| `reconcile` checks only that the policy exists | A narrowed policy passes that check and hides the same rows |
| Remove expired uploads under a hold too | They can point at objects that the hold keeps, and RFC-067's hold rule would get an exception for deleting |
| Always 404 as soon as an upload has expired | It would need no rule about the day, but the person wouldn't learn that they only have to start again |
| 501 for the tenant's switch too | The screen couldn't tell "your administrator can switch this on" from "this installation has no file store" |
| A label object in the bucket | `nava-purge` can't read content, and its key would have to be widened |

**Dissent:** none so far.

## Competitive Gate (ADR-008)

**Result:** N/A. The erratum corrects details of ADR-033 and adds no capability; that ADR's result stands.
