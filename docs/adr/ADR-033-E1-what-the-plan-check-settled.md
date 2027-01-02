---
type: adr-erratum
id: ADR-033-E1
title: "Erratum E1 to ADR-033: what cleanup may read under a legal hold, and what the switches refuse"
status: ACCEPTED
accepted: 2027-01-02
date: 2027-01-01
revised: 2027-01-02
issue: TICK-2040
rfc: "none (settled in the plan check, PLAN-033 Q1 to Q10, on TICK-2015)"
supersedes: none
amends: "[[ADR-033-ticket-attachments]] D14, D15, \"Using another store\", \"Changing the store later\", \"Order of work\" and the API test scenarios; RFC-067 D17, sections 3, 4.2, 4.3, 5 and 6; [[ADR-022-tenant-offboarding]] D2, for one read policy; PLAN-022 D-22-17"
evidence: "docs/adr/ADR-033/E1/spikes/README.md"
deciders: "Solution Architect (author); reviewed 2027-01-01 by the Security & Multi-Tenancy Reviewer, the Postgres & Data Modeling Specialist and the Technical Architect, each with changes; revised 2027-01-02 and approved by the first two; accepted by the Solution Architect after the comprehension check"
---

# ADR-033 erratum E1: what the plan check settled

**Status: ACCEPTED, 2027-01-02,** by the Solution Architect, after three reviews, one revision and the comprehension check. Nothing is built yet.

**What changes:** nine details in the design for files on tickets. Most are about the hourly cleanup of deleted files, about customers whose data must be kept because of a legal dispute, and about what people are told while uploads are switched off.
**Why:** checking the delivery plan showed that the design left these open or said something else. The design wins over the task texts. Followed word for word, the design could let the repair command (a program that looks for files our records don't know, and deletes them) delete files that must be kept as evidence, or let a user notice that a company's data is being kept.
**What you'll see when it's done:** nothing yet, because files on tickets aren't built. In the finished product, files that must be kept survive every cleanup and repair, and users get the same answers whether or not a company's data is being kept.

**Codes used below**
- **ADR-033** = the design for files on tickets; **RFC-067** = its binding details; **PLAN-033** = its delivery plan. **ADR-022** = the design for removing a tenant; **PLAN-022** = its plan; **S64** = the story that builds it. **D*n*** = a decision in one of them, **D-22-17** = one in PLAN-022. **CI-*n*** = a test in RFC-067. **E1-*n*** = a decision here. **TICK-*n*** = a task.
- **Tenant** = one customer company. **Hold** = `tenants.legal_hold`, an order to keep a tenant's data; users must not notice it. **Allowed states** = `provisioning`, `active`, `suspended`, `abandoned`; `closing`, `deleting` and `deleted` are the **closed** ones.
- **`nava-core`** = our API. **`nava-purge`** = the hourly cleanup, with the database role `nava_purge`; **`reconcile`** = its command that compares the file store with the database. **`nava-offboard`** = the command that removes a tenant. **Relay** = the program that passes events on from our outbox table. **Owner** = whoever runs an installation (in the risk table: who watches the risk).
- **`file_objects`** = the table of what is in the store; its states are `reserved` (announced, not finished), `stored`, and `doomed` (to be deleted). **`attachment_uploads`** = uploads not finished; **`attachments`** = finished files on tickets. **Reservation** = what `POST` creates: one upload with one `reserved` object, for about an hour. **Claim** = the step that marks an upload as running, before any byte is stored; an **attempt** is what follows, and `attempt_until` is when it ends at the latest. **Charged** = counted toward the day's limit.
- **Policy** = the rule by which PostgreSQL decides which rows a role sees or changes; `USING (true)` shows every row. A **permissive** one shows rows, a **restrictive** one hides rows that another one shows; `pg_policies` lists them. **Right** = the permission to use a table or column at all.
- **Gate** = the check that the store has passed its test suite. `nava-core` reads the result, the **pass record**, from the store. **`NAVA_ENV`** = the setting that says which environment a program belongs to: `dev`, `ci`, `staging` or `production`.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1 to I9: all hold. For I1 (tenants apart), E1-1 widens what one background role may read, and nothing that it may change.

## Decision

| # | Decision | Corrects |
|---|---|---|
| **E1-1 · a hold limits changing, not reading** | The policy by which `nava_purge` reads `file_objects` is `USING (true)`, with the right to read only `tenant_id`, `id`, `state` and `expires_at`. **Every policy by which it changes or deletes, on `file_objects` and `attachment_uploads`, keeps RFC-067's positive rule** (it has no right at all on `attachments`)**:** the tenant's row is visible, not on hold, and in an allowed state. Its read policy on `attachment_uploads` keeps that rule too. **Each cleanup query repeats the positive rule.** Otherwise a held tenant's rows fill the batch of 1,000 and nobody's files are cleaned. It must ask "is this tenant allowed?", never "is it not on hold?": the file leaves the store before its row is deleted, so the database's refusal would come too late. **The query for `doomed` rows doesn't read through held tenants' rows either:** it is written as a `LATERAL` query per allowed tenant, with an index on `(tenant_id, expires_at) WHERE state = 'doomed'`. An upload that succeeds writes nothing to that index. RFC-067's index `file_objects (expires_at)` is narrowed from `state <> 'stored'` to `state = 'reserved'`, so no row is in both. **One tenant can't hold up the others:** each batch continues after the last tenant handled, so files that the store refuses don't fill the next one. | RFC-067 §3, indexes and "The legal hold rule is positive"; ADR-022 D2, which adds the state filter to every `*_purge_select` policy: not to this one |
| **E1-2 · `reconcile` checks that it can see** | Without the right, PostgreSQL gives an error. Without the **policy**, or with a narrower one, it returns fewer rows and no error, and files would look as if they had no row. So before each batch, `reconcile` makes sure that it was shown every row. Otherwise it deletes nothing and exits with 1. The steps are under "How `reconcile` checks". | RFC-067 §6, "Backups" and "Removed tenants" |
| **E1-3 · old uploads don't reveal a hold** | Cleanup removes an unfinished upload once it is expired and its UTC day is over, but not under a hold. So from that moment `PUT` answers the common 404, **whether or not the row is still there.** Before it, an expired one is 409 `attachment_upload_expired`. `PUT` decides both with the database's `now()`, in the statement that reads the upload. **Cleanup waits one minute longer, both times.** It treats a reservation or an upload as expired only one minute after its `expires_at`, also when it marks a file `doomed`, and a day as over only from 00:01 UTC. Otherwise a request that began just before either moment could still find different rows with and without a hold. "Uploads per person and hour" counts those created in the last hour **and** in the current UTC day, for the same reason. | RFC-067 §3 and §5 |
| **E1-4 · what cleanup sees of a tenant** | `nava_purge` may read `id`, `state` and `legal_hold` of **every** tenant, closed ones too, and no other column. `reconcile` needs this to tell "closed" and "on hold" from "no row". It gets a policy of its own on `tenants`, apart from the relay's. Because that policy hides nothing, **every other purge policy names the allowed states itself,** except the one in E1-1. | PLAN-022 D-22-17 (1), which shows purge only the allowed states; RFC-067 §3 |
| **E1-5 · the tenant's own switch** | 501 is about the installation. With the **tenant's** switch off, `POST` and `PUT` are 422 `attachments_not_enabled`, and nothing is written. Files that are already there can still be listed, downloaded and deleted. The same holds for the separate switch for outside users. | ADR-033, "API test scenarios": "501 when switched off" |
| **E1-6 · the gate** | It closes `POST`, **`PUT`**, and **an administrator's switching on**. See "Order of the answers". Switching off always works. **`nava-core` reads the pass record every 30 s,** not every 5 minutes, and that read also tells whether the store can be reached; no answer within 5 s counts as no. No request asks the store just to find out. | ADR-033, "Using another store", "Order of work"; RFC-067 D17, which names only `POST`, and §4.2 (5 minutes) |
| **E1-7 · a failed attempt** | One rule for every failure after the claim: the person can try again, and it is charged again, **at most 10 attempts per upload and only on the upload's own UTC day.** See "When an attempt fails". | RFC-067 §3, failure table, which says this only for a dropped browser |
| **E1-8 · the bucket's name** | It ends in `-<NAVA_ENV>`, for example `nava-files-production`, in an owner's own store too. Every program that uses the store compares the ending with its own `NAVA_ENV` at start and refuses to use another bucket. A label inside the bucket wouldn't work: `nava-purge` may neither read content nor list outside `t/`. | RFC-067 §6, "The bucket carries the environment label", which doesn't say how |
| **E1-9 · encrypted archives** | An encrypted ZIP entry is `blocked` with the reason `encrypted`, as a password-protected PDF is. So the person reads "Password-protected files can't be checked". | RFC-067 §4.3, where the limits table says `archive_rejected` |

### How `reconcile` checks (E1-2)

For each batch, in one transaction that is `READ COMMITTED`:

1. It reads the rows with a plain `SELECT`, never with `FOR UPDATE` or `FOR SHARE`. With those, PostgreSQL also applies the policy for changes and hides held tenants.
2. **Then, in a statement of its own,** it reads `pg_policies` for `file_objects`, for `SELECT` and `ALL`. It goes on only if a permissive policy names `nava_purge` itself with the condition `true`, and there is **no** restrictive policy, whichever role it names. So one for `PUBLIC`, or for a role that `nava_purge` belongs to, stops it too.
3. It reads the tenant's hold and state again, after the first look at the start of that tenant. On hold, `closing` or `deleting`: it deletes nothing more of this tenant and goes on with the next. If the row can't be read, it deletes nothing and reports the files.

Only after that does it delete in the store. Under `REPEATABLE READ`, steps 2 and 3 would show an older state than the one that decided which rows were visible. So the isolation level is part of the rule.

**What stays:** a hold set after step 3 comes too late for that one batch, as RFC-067 accepts for cleanup. The batch holds only objects older than 24 hours without a row.

### When an attempt fails (E1-7)

- **The rule:** in one transaction the old object is `doomed`, and a new id of the same size is reserved and charged, until the upload's own expiry. It covers a dropped browser, wrong size or type, a store error, and a transfer that is too slow or too long.
- **Five cases end the upload instead,** without a new id or a charge:
  1. the person lost access while sending;
  2. the reservation expired;
  3. the day has no room;
  4. **the upload's UTC day is over when the attempt fails.** The charge would go to a day that nobody counts any more, and checking that day's room would reveal a hold;
  5. it was the **10th attempt**. `attachment_uploads` gets a column `attempts`, which starts at 1, with a CHECK of 1 to 10; `nava_app` may UPDATE it. `charged_bytes / size_bytes` would give the same number, but not for an empty file.
- **Ending** sets the upload's `expires_at` to the database's `now()`. So the next `PUT` is 409 `attachment_upload_expired` on the same day and 404 after it (E1-3).
- **An attempt that runs past midnight can still finish.** "Day" and "expired" are decided with `now()` of the transaction that records the failure, which also sums the day.
- **If `nava-core` dies, or can't save this transaction,** RFC-067's rule stays: the attempt lapses after 11 minutes.
- A refusal before the claim changes nothing.

### Order of the answers (E1-5, E1-6)

The first line that applies decides. Lines 1 to 6 change nothing.

| | Condition | `POST` | `PUT` |
|---|---|---|---|
| 1 | No store configured | 501 | 501 |
| 2 | The caller may not see it | the common 404 | the common 404, also for another person's reservation, **and for an upload that is expired and whose UTC day is over** |
| 3 | The file is already attached | – | **200 with the saved file.** Otherwise a lost answer couldn't be repeated once uploads are off |
| 4 | No pass record, or the owner switched uploads off | 501 | 501 |
| 5 | The last read of the pass record couldn't reach the store | 503 `file_store_unavailable` | 503 `file_store_unavailable` |
| 6 | The tenant's switch is off | 422 `attachments_not_enabled` | 422 `attachments_not_enabled` |
| 7 | Everything else | as RFC-067 §5 | length, then the claim, which also gives the two 409s (`attachment_upload_expired`, `attachment_upload_in_progress`). If the store fails now, 503 as well, but the attempt counts (E1-7) |

- **An administrator who switches files on** gets 501 on lines 1 and 4, and 503 on line 5: then the check hasn't failed, the store is down.
- **`PUT` is closed too** because a late one would write to the old store while its files are being copied to a new one.
- **An upload that is already running isn't stopped** by a switch. So before files are copied to a new store, two steps, in this order. This adds to "Changing the store later":
  1. The owner switches uploads off (`NAVA_FILES_UPLOADS_OFF`) and restarts **every** `nava-core`, so that none runs with the old setting.
  2. **`nava-purge uploads-idle` ends with 0.** It looks for `file_objects` rows of any tenant that are `reserved` with `expires_at > now()`. If there are any, it ends with 3 and says when the last one expires; if its read policy fails the check of E1-2, with 1. Every attempt has such a row, and so has every upload that could still be claimed. It needs no further right. The wait is at most about 70 minutes: an hour for the reservation and 11 minutes for a last attempt.

  The owner copies with a tool of its own, which we can't make refuse. So starting only after the 0 stays the owner's duty.

## Evidence

[Checks on PostgreSQL 16.10](ADR-033/E1/spikes/README.md), simplified tables, correctness only.

| Rule | Without it | With it |
|---|---|---|
| E1-1, tenant rule in the query | 1,001 `doomed` rows of a held tenant: the batch deletes 0 rows, and another tenant's file waits | The other tenant's file is cleaned, the held tenant's stay |
| E1-1, asked positively | If the policy on `tenants` is missing, "not on hold" finds all 1,003 files | Finds 0 |
| E1-2, the policy's condition | A dropped policy shows 0 rows. **A narrowed one exists, and a held tenant still looks empty** | Both are recognised. Once the transaction has read the table, the policy can't change until it ends |
| E1-4 | – | Three columns of every tenant; any other column is an error |
| E1-2, `READ COMMITTED` | Under `REPEATABLE READ`, a policy narrowed by someone else hides a tenant, and `pg_policies` still says `true` | The narrowed condition shows, and the check stops |
| E1-2, plain `SELECT` | `FOR SHARE` hides the held tenant, although the read policy is `true` | Every tenant is seen |
| E1-2, no restrictive policy for any role | One for a role that `nava_purge` belongs to hides a tenant, and a search for the name `nava_purge` doesn't find it | Stops, also for `PUBLIC` |
| E1-7, only on its own day | Security's check: 20 of 20 retries after midnight accepted, where 4 uploads fit the limit. Or, counted on the old day, accepted without a hold and refused with one | No new id, with and without a hold |
| E1-7, 10 attempts | No limit | 20 failures give 9 new ids, also for an empty file |
| E1-1, index by tenant | 100,000 `doomed` rows of a held tenant: all are read to find the 1 allowed one (723 pages) | None is read (2,005 pages for 1,000 tenants, however many rows are held). The Postgres specialist's check: with the rule written as `EXISTS`, PostgreSQL still takes the index by age, so the query must be `LATERAL` |
| E1-3, the extra minute | Security's model: cleanup right at an expiry or at 00:00 gives different answers with and without a hold | 0 cases differ |

**Not verified:** E1-5, E1-6, E1-8 and E1-9 are reasoned, not run, E1-3 was only modelled, and no file store took part. E1-7's database rule ran, its transfers didn't. Their tests come with the code.

## Tests

Added to those in ADR-033 and RFC-067.

| # | Test | Task |
|---|---|---|
| 1 | The rights and policies of E1-1 and E1-4 on the real tables, pinned by the catalogue check; no right on `attachments`. Under a hold, `nava_purge` sees every `file_objects` row and changes none. An 11th attempt is refused by the CHECK | TICK-2026 |
| 2 | 1,001 `doomed` rows of held tenant A: B's deleted file is cleaned in the same run. The same with A in `closing`, once S64 is built. **Plan, no speed test:** `EXPLAIN (ANALYZE, BUFFERS)` of the query with 1,000,000 `doomed` rows of A and one of B: the scans of `file_objects` read fewer than 10,000 rows in total (`actual rows` × `loops`, plus rows removed by a filter). **More than one batch of A's files that the store refuses,** A not on hold: B's file is still cleaned in the same run | TICK-2031 |
| 3 | `tenants` policy missing: **no object leaves the store,** in cleanup and in `reconcile` | TICK-2031 |
| 4 | `reconcile` with the read policy on `file_objects` dropped, narrowed to open tenants, narrowed between the transaction's first query and the reading of the rows, or joined by a restrictive one for `nava_purge`, for another role or for `PUBLIC`: each exit 1, nothing deleted. The transaction is `READ COMMITTED` even if the database's default is another level | TICK-2031 |
| 5 | `PUT` to an abandoned upload before and after midnight UTC, and uploads per hour across midnight; each with and without a hold, with and without a cleanup run: the same answers. **`PUT` after midnight also with the tenant's switch off, uploads off, no pass record, and the store down: always 404.** Cleanup at 00:00:30 removes no upload of the day before, and cleanup 30 seconds after an expiry changes nothing | TICK-2029, TICK-2030, TICK-2031 |
| 6 | Every line of "Order of the answers"; a repeated `PUT` of an attached file is 200 with uploads off, without a pass record, and with the tenant's switch off. With a store that hangs, `POST` still answers, without a call to the store | TICK-2023, TICK-2029, TICK-2030 |
| 7 | Each failure after the claim: a second `PUT` with the right file succeeds and is charged again. In each of the five ending cases no new id exists and nothing is charged. **Reserved at 23:59, failed after 00:00:** the same answers with and without a hold; the same upload can finish after 00:00 if it doesn't fail | TICK-2030 |
| 8 | A bucket with another ending: the program refuses it | TICK-2022, TICK-2023 |
| 9 | An encrypted ZIP entry ends `blocked`, `encrypted` | TICK-2027 |
| 10 | `nava-purge uploads-idle`: 3 with a running attempt or an open reservation, also of a held tenant; 0 once all have expired; 1 with a narrowed read policy | TICK-2031 |

**API scenarios changed** (base `/api/v1/records/{entity}/{id}/attachments`)

| Operation | Scenarios |
|---|---|
| `POST /` | Also 422 `attachments_not_enabled`, and 503 when the store can't be reached; both write nothing |
| `PUT /{aid}/content` | Also 501 without a pass record or with uploads off; 422 `attachments_not_enabled`; 404 for an expired upload whose day is over; 200 for a repeated one in all these cases |
| `GET /`, `GET /{aid}/content`, `DELETE /{aid}` | 200, 200 and 204 with the tenant's switch off. 501 only without a configured store |
| Switching files on | 501 without a pass record; 503 when the store can't be reached; both write nothing |

**For tasks already written,** these points are new or different. The Solution Architect has put them into the tasks with the verdict.

| Task | Change |
|---|---|
| TICK-2023 | The gate reads the pass record every 30 s (E1-6) |
| TICK-2024 | The guide says `uploads-idle` instead of "wait 11 minutes" (E1-6) |
| TICK-2026 | Column `attempts` with its CHECK, and the right for `nava_app` to UPDATE it (E1-7); the index for `doomed` rows, and the older index narrowed to `reserved` (E1-1) |
| TICK-2029 | 503 comes from the gate, never from a call to the store (E1-6) |
| TICK-2030 | The old upload's 404 comes before the gate and the tenant's switch (E1-3); five ending cases instead of two (E1-7) |
| TICK-2031 | The full check of E1-2, not only that the policy exists; the positive question, the `LATERAL` query, and no tenant that holds up the others (E1-1); cleanup one minute after an expiry and from 00:01 UTC (E1-3); `uploads-idle` (E1-6). "A hold set while `reconcile` runs: nothing more is deleted" holds for a hold set before step 3 |
| TICK-1605 (S64) | Leaves `file_objects`' read policy without the state filter (E1-1) and purge out of the relay's policy on `tenants` (E1-4). Adds no restrictive policy to `file_objects`, or `reconcile` stops (E1-2) |

## Risks and residuals

| # | Residual | Rating | Owner | Revisit trigger |
|---|---|---|---|---|
| **E1-R1** | Around 00:00 UTC a person can reserve up to twice the hourly number of uploads, because the count starts again. The daily limit still caps the bytes | Low † | Solution Architect | The daily limit is raised or removed |
| **E1-R2** | Whoever takes over `nava-purge` can read, for every tenant, whether it is on hold or closed, and the ids and states of its files. Not names, sizes or content. Its store key can already list and delete files | Low † | Security & Multi-Tenancy Reviewer | `nava_purge` gets a further column of `tenants` or `file_objects` |

† confirmed by the Security & Multi-Tenancy Reviewer on 2027-01-02.

## Rejected options

| Option | Why |
|---|---|
| Hide held tenants from purge completely | `reconcile` would take their files for files without a row and delete evidence |
| `reconcile` checks only that the policy exists | A narrowed policy passes that check and hides the same rows |
| Remove expired uploads under a hold too | They can point at objects that the hold keeps, and RFC-067's hold rule would get an exception for deleting |
| Always 404 as soon as an upload has expired | It would need no rule about the day, but the person wouldn't learn that they only have to start again |
| 501 for the tenant's switch too | The screen couldn't tell "your administrator can switch this on" from "this installation has no file store" |
| `charged_bytes / size_bytes` as the count of attempts | An empty file has no such number, so its attempts would have no limit |
| "Wait 11 minutes" before copying to a new store | People have to remember it, and a `nava-core` that hasn't seen the switch yet can still start an attempt |
| `POST` asks the store whether it is up | Every `POST` would wait for the store, and a slow store would hold up all of them |
| Cleanup by age only, past held tenants' rows | Cheaper up to about 300,000 held rows, by our figures ("Evidence", last E1-1 line). But it grows for as long as a hold lasts, and every batch reads them again |
| A label object in the bucket | `nava-purge` can't read content, and its key would have to be widened |

**Dissent:** none. The Postgres & Data Modeling Specialist found the query by age acceptable without a new index; the Technical Architect asked for one that leaves held rows out. E1-1 follows the second, with an index that only `doomed` rows enter.

## Competitive Gate (ADR-008)

**Result:** N/A. The erratum corrects details of ADR-033 and adds no capability; that ADR's result stands.
