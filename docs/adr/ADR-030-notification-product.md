---
type: adr
id: ADR-030
title: "Notifications are a separate product: one Go service and one PostgreSQL database that any application can call"
status: ACCEPTED
accepted: 2026-12-26 (Solution Architect verdict, TICK-478, PR #1482)
date: 2026-12-26
issue: TICK-478
rfc: RFC-055 rev 1 (docs/adr/ADR-030/rfc/RFC-055-notification-product.md; rev 0 in rfc/rev-0/; reviewed under the number RFC-053)
supersedes: none
amends: "ADR-022 D9, D12, D13, D14 and the restore runbook, through ADR-022-A2 (same PR). Needed later, not in this PR: ADR-013 D2 (the console calls the product's inbox), before the platform shows the inbox"
deciders: "vknavaladi (a separate product, usable anywhere; no GitHub pipelines, tests in InstaBox only); Solution Architect (author); Technical Architect, Security & Multi-Tenancy Reviewer, Postgres & Data Modeling Specialist (each round 1 CHANGES, re-check APPROVE); CTO (one encryption key per installation in R1; SP-1 before the scheduler, the lease rule, 5xx only from MAIL onwards, the merge rule)"
---

# ADR-030: notifications are a separate product

**Status: ACCEPTED, 2026-12-26,** by the Solution Architect, after the comprehension check. All three reviewers approved RFC-055 rev 1. Security and Postgres then reviewed this text, and their wording is included. No tie-break is open. Nothing is built yet.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9 instead: all hold.

> **Erratum [ADR-030-E1](ADR-030-E1-what-the-plan-check-settled.md) (PROPOSED 2026-12-27).** Once accepted, it wins over this text on: who creates applications and keys (D4), texts shared by all tenants (D4, D11), what "two valid at once" counts (D5), who adds an encryption key's row (D16), a person's `link`, the sending cap with its 429 (and a mark for it in SP-1), and mail without TLS (D14, D17).

## In plain words

- **What changes:** sending notifications becomes a product of its own. Any application can hand it a message for a person. It sends the email, shows the message in an inbox on that application's pages, and respects what the person has muted. Our ticket platform is its first customer.
- **Why:** the owner wants to use it anywhere. Built inside the ticket platform, that isn't possible.
- **What you'll see when it's done:** a small example application, with none of our ticket code, installs the product and sends one message. Its user gets one email and one inbox entry. Later, ticket notifications go the same way.
- **Codes used below:**
  - **The product** = the notification product, which has no name yet. **Platform** = our ticket platform. **Host** = any application that uses the product. **Tenant** = one customer of a host. **Topic** = a kind of notification, such as `ticket.updated`. **Template** = the text of a topic with gaps; the **data** fills them. **Channel** = email or inbox. **Delivery** = one message to one person on one channel. **Digest** = several notifications in one message. **Event** = one thing that happened in the host; it becomes one **notification** for each person who is told. **Handover** = a host giving an event and its people to the product. **Subscriber** = such a person, as the product stores them. **Disabled** = a person or tenant switched off by the host, which can be undone; **erased** can't. **Subject** = the thing a notification is about, such as one ticket. **Recall** = the host deletes everything about one subject. **Novu** = an existing open-source notification product, which we used as a reference.
  - **R1, R2** = the product's first and second release. **S73** = the platform story that emails customers about their tickets (tasks TICK-1734 to TICK-1736).
  - **RLS** = the database refuses rows of other tenants; *forced* = even the table's owner is refused. **TLS** = an encrypted connection. **SMTP** = the standard way to hand mail to a mail server; `MAIL` is the command that starts one message. **Lease** = a time-limited claim on a piece of work. **Attempt** = a counter that rises with every claim. **Key** = a secret text with which a host's server signs in. **Scope** = what a key may do. **p95** = 95 of 100 are at least this fast.
  - **D*n*** = a decision here, numbered as in the RFC. **P*n*** = a ground rule of the product. **NR*n*** = a risk. **SP-1** = the speed test. **CI-N*n*** = a test in RFC-055 section 10; the name stays, but these tests run in InstaBox, except those of the platform's side, such as CI-N13. CI-N16 to CI-N22 are defined below. **InstaBox** = a service that lends a fresh machine in the cloud for a test run (instabox.sh). **I1–I9** = the platform's ground rules in ADR-001. **Outbox** = the platform's table of follow-up work, saved together with the change that caused it. **`nava-worker`** and **`nava-core`** = the platform's background and API services. **`nava-offboard`** = its command that deletes a departed customer. **Competitive Gate** = the check of each decision against our product goals ([ADR-008](ADR-008-competitive-gate.md)).

**What is normative.** This file, plus these parts of [RFC-055](ADR-030/rfc/RFC-055-notification-product.md): 4a (roles), 5 (sending), 6 (content), 7 (the platform's side), 8 (API, releases) and 10 (tests). Where they differ, this file wins.

## Decision

| # | Decision |
|---|---|
| **D1 · own repository** | The private repository `github.com/Navaladi2019/NotificationSystem`, with its own Go module and releases. **It has no workflow files; all tests, unit tests included, run in InstaBox only.** The rules are in "Tests and merging" below. No shared package in either direction. The checks fail on platform code, platform words, and any licence outside MIT, BSD, Apache-2.0 and ISC until a person approves it. No Novu name, logo or text except in licence notices, and nothing from Novu's `enterprise` folder. |
| **D2 · one program, one database** | One image with `serve`, `work` and `migrate`. PostgreSQL 16 or later. No Temporal, Redis, MongoDB or Keycloak. |
| **D3 · PostgreSQL is the scheduler** | A delivery row has a due time. Workers claim due rows, a few per tenant per round, by the database's clock. **Whenever `lease_until` is set, `due_at` is set to the same time**, so one index finds due work and lapsed leases. SP-1 can reopen this decision. |
| **D4 · two levels of ownership** | A host application owns tenants; a tenant owns the rest. Every tenant row carries `app_id` and `tenant_id` in its keys, foreign keys and policy, under forced RLS. Narrow roles (RFC section 4a, plus `notify_rekey` from D16). The browser role sees one person's rows. A missing application or tenant is an error. |
| **D5 · servers use a key** | Stored as a hash; two valid at once, revoked at once. Scopes `send`, `token`, `manage`, `template`, `erase`, `tenant_delete`. `send` can't create browser tokens; `token` can do nothing else. |
| **D6 · browsers use a 10-minute token** | For one person, stored as a hash, never in a URL. It ends at once when the person is erased or disabled. |
| **D7 · no shared content** | Each recipient's data is handed over in their own entry. The host has already applied their rights. |
| **D8 · once per event, person and channel** | Unique on event and person, then on notification and channel. A delivery has its own id, so R2's digests change no key. A repeated handover adds only new people. |
| **D9 · an unclear send is never repeated** | No setting changes that. The rule and the outcomes are below. |
| **D10 · short plans** | Channels, a delay, "only if still unread", and in R2 a digest. No branches, scripts or builder. |
| **D11 · preferences and templates** | Rows of the product, checked at sending. A `required` topic can't be muted. Templates only insert values. |
| **D12 · content and deletes** | Retention as in RFC section 6. The delete rules are below. |
| **D13 · `accepted`, never `delivered`** | SMTP says only that the mail server took the mail. |
| **D14 · one mail account per installation in R1** | Read from a file, never through the API. **Before the product is hosted for a second company,** each application needs its own mail account and allowed senders, its own encryption key (D16), and fair turns per application, not only per tenant. |
| **D15 · no Novu adapter** | A host that runs Novu doesn't need this product. |
| **D16 · stored content is encrypted** | Texts, the data for templates, and mail addresses are encrypted before they are saved. The key is a file outside the database. Rules below. |
| **D17 · secret topics** | A topic can be marked `secret`, for one-time codes and reset links. Email only, 10 minutes by default and 60 at most, no delay, no digest. Its content is deleted in the transaction that ends the delivery. **Passwords are never sent by mail.** Rules below. |

### Tests and merging (D1)

- **One command** in the repository runs every check: lint, licences, platform and Novu words, unit tests, isolation, the CI-N tests and the example host, on PostgreSQL 16 and the newest supported version. It doesn't depend on InstaBox, so the test tool can be changed later.
- **Merge rule.** The PR records the commit, the command and the result of an InstaBox run on its latest commit. The reviewer checks that the commit matches. **No run, or a run on an older commit, means no merge.**
- **Test boxes hold made-up data only,** never real customer data or production keys.
- This holds for the product only. The platform keeps its GitHub checks, and tests of the platform's side, such as CI-N13, run there.

### Sending (D9)

Directly before the step that can't be undone, the worker runs this. **If it changes 0 rows or fails, the worker closes the connection without ending the message,** and the mail server discards it. After 0 rows the worker doesn't own the delivery any more and writes nothing else to it. A delivery that was cancelled ends as `cancelled`, never as `waiting`; the scheduler does that when the lease runs out.

```sql
UPDATE delivery SET state = 'committing',
  lease_until = clock_timestamp() + interval '11 minutes', due_at = clock_timestamp() + interval '11 minutes'
WHERE app_id = $1 AND tenant_id = $2 AND id = $3
  AND state = 'claimed' AND attempt = $4 AND lease_until > clock_timestamp() AND cancelled_at IS NULL
```

| What happened | Outcome | Next state |
|---|---|---|
| Network or TLS error before the message was ended, any 4xx, or the statement above failed with a database error | `retry` | `waiting`, with a growing gap |
| **5xx before `MAIL`: greeting, `EHLO`, `STARTTLS`, sign-in** | **`retry`** | **`waiting`, with a growing gap, and an alert** |
| 5xx from `MAIL` onwards, the answer to the finished message included | `refused` | `failed` |
| 2xx to the finished message | `accepted` | `accepted` |
| No answer after the message was ended, or the lease ran out in `committing` (the worker died) | `unknown` | `unknown`, counted, never sent again |

**The second row replaces RFC section 5** ("5xx at any step is final"). An error before `MAIL` is about the connection or the account, not about this mail. If it were final, one wrong password would drop every waiting mail. Retries stop at the topic's expiry, 24 hours by default.

### Encryption (D16)

- **Method.** AES-256-GCM. Each stored value gets its own key, derived with HKDF-SHA256 from the master key and 32 random bytes; these and a random nonce are saved beside the value. So the number of values under one master key isn't limited by GCM's rule for random nonces. Everything is in Go's standard library.
- **Bound to its place.** The encryption covers the format version, the key's id, the kind of value, application, tenant and row. **Texts, template data and secrets** also cover their person, an address also its version. A value copied to another row, person or tenant doesn't open.
- **What is encrypted:** inbox texts, the data handed over for a mail, the data of secret topics, and **mail addresses**. Nothing searches by address, so encrypting them costs only that support can't look one up in the database. Rendered mails are never stored.
- **What isn't, and why:** the host's ids, event ids, topic names, language, time zone, states and times, because the product looks things up or sorts by them. Templates are the same for everyone and hold no person's data. The host's guide says: no personal data and no secrets in ids or templates.
- **Where the key is.** A key is 32 random bytes made by `notify key new`. Anything else is refused, passphrases included. The key file is one that, of the running services, only `serve` and `work` can read; its path is a setting. `serve` needs it to lock what is handed over and to show the inbox, `work` to send. `migrate` never gets it. It is never in the database, an environment variable, the API, a log or a backup. The install guide has two offline copies kept apart from the database backups.
- **A missing or wrong key stops the program at start.** The database keeps a small check value for each key id in use, and `serve` and `work` compare it. A single value that doesn't open under its own key means damage or tampering: its delivery ends as `failed`, with an alert, and nothing is sent.
- **The database knows the keys.** The table `encryption_key` has one row per key: its id, its check value and an optional application. Every encrypted value's key id is a foreign key to it. Ids are never used again.
- **Replacing the key.** (1) Add the new key to every file and restart. (2) Make it current everywhere. (3) `notify rekey` encrypts the rows under the old key again, one row per transaction. **It locks the row before it reads it,** so it can't bring back what an erase has just emptied. (4) `notify rekey --finish` deletes the old key's row. **The database refuses this while any value uses that key, and refuses any later write under it.** (5) Only then is the old key removed from the files. An offline copy is kept until the last backup made under it has expired. After a leak, do this at once; it can't protect copies that were already stolen.
- **A value whose key id a program doesn't have** isn't damage: the delivery goes back to `waiting`, with an alert. Only a value that fails to open under its own key ends as `failed`.
- **One more role, `notify_rekey`,** used only by that command, on the operator's host, with a key file that is there only while the command runs. It lists tenant ids, then works inside one tenant at a time. It can change only the encrypted value and its key id, and delete a row of `encryption_key`. **It has no right on `secret_content`:** secrets under the old key are gone within 75 minutes. If `work` is stopped for longer, they stay, and `--finish` is refused until they are gone.
- **R1 uses one key per installation.** A hosted service needs one per application before it serves a second company; the format allows it without encrypting existing rows again.
- **Left to the first task:** which role adds a new key's row to `encryption_key`. The row must be there before step 2, or the database refuses every write under the new key. Security reviews that grant in the pull request.

### Secret topics (D17)

- **`secret` is set when the topic is created and can't be changed.** Such a topic is always `required`, because a muted person must still get their code.
- **Refused with 422:** any channel but email, a delay, "only if still unread", a digest, an expiry above 60 minutes, and **a template that inserts any value into the subject line.** An error names the rule, never the value.
- **A secret is sent only to the address in its own handover.** Each person's entry must carry it, or the answer is 422. It is encrypted together with the data in `secret_content`, used for that delivery only, and never compared with or saved as the person's stored address. So nobody can redirect a code by changing the stored address.
- **Expiry counts from the handover.** An event older than the topic's expiry is refused, so a late retry doesn't send an old code.
- **Its content has a table of its own,** `secret_content`, one row per delivery. The API's role can add it, and delete it for an erase or a recall, but can't read it back. **A trigger on the delivery deletes the row whenever the delivery ends,** in the same transaction and with the caller's own rights (`SECURITY INVOKER`), so no code path can forget it. This holds for every end state: `accepted`, `failed`, `unknown`, `expired`, `skipped`, `cancelled`. The scheduler's role gets one narrow right for this: it may delete the content of a delivery that it ends in that same transaction. It can't read the content.
- **How long it can exist:** until the expiry plus at most about 13 minutes, if a mail server stops answering at the last moment. A purge removes anything older than 15 minutes past its expiry and raises an alert, because that means a bug or a stopped `work`. While `work` is stopped, content stays, encrypted.
- **A repeated handover** finds the send record, answers `exists`, and stores and sends nothing, also after the content is gone. No hash of the content is kept, because a six-digit code can be guessed from one. **A new code needs a new event id.**
- **Never shown:** not in the inbox, any API answer, a log, a metric, an error or a digest, nor in a trace. A crash is logged by its type and place only, and `serve` and `work` switch off memory dumps. Of the mail server's answer only the number is logged, never the text.
- **Sent only over verified TLS** (1.2 or later, with the certificate and the server's name checked). A private certificate authority can be given as a file. Otherwise nothing is sent: the outcome is `retry` with an alert, until the topic's expiry. There is no setting to turn this off.
- **After a restore,** `notify after-restore` ends every waiting secret as `expired` and deletes its content before `work` can start.
- **The host's guide says:** protect your own queue and logs, because they also hold the code until it is handed over; hand secrets over by HTTPS, mark every topic that carries one as `secret`, make each code work once and expire soon, and **never send a password; send a reset link.** The product can't recognise a password or an unmarked secret.
- **What we can't protect:** a delivered mail can be read in the person's mailbox, and we don't control how the mail server passes it on.

**The platform's own sign-in codes stay in the platform** and never go through the product.

### Deletes that stay deleted (D12)

- **Locks.** Everyone locks in the same order: **tenant, subject, people by id, deliveries by id, then texts.** Nobody goes back to an earlier step in the same transaction.
  - **Handover, and every other write for a person** (address, preferences, token): a shared lock on the tenant. A handover also takes one on the subject and on each person's row. The state of each is checked in a later statement. New notifications are inserted in the order of the people.
  - **Delete:** the exclusive lock on what it deletes, and a shared lock on the tenant if that is something smaller. It locks the deliveries it cancels by id before it changes them.
  - **Tenant and subject locks are advisory locks,** on application and tenant, and on application, tenant and the subject's hash. A subject has no row until it is recalled. On a tenant's row, later handovers could overtake a waiting delete. A person is locked by their own row.
  - **Claiming, expiry, lapsed leases and purging** lock only rows that are free (`FOR UPDATE SKIP LOCKED`) and never wait. **Saving `committing` and finishing** lock their one delivery and, after it, its text. None of these locks a tenant, subject or person.
  - **No transaction stays open while the worker talks to the mail server.** `committing` is committed before the message is ended.
  - **A tenant delete holds its exclusive lock only while it sets the state to deleted.** The rows then go in batches.
- **CI-N11 gets three more cases:** a recall and an erase at once on the same deliveries, an erase during the scheduler's round, and an address update during a tenant delete.
- **Erasing a person removes** their address, the host's id for them, language, time zone, inbox texts, the data of their email notifications, preferences and browser tokens. Waiting mail is cancelled, and a claimed one can no longer be sent. **What stays:** the row with a hash of the host's id and the state `erased`, until the tenant is deleted, and the send record (event, channel, state, times), for 90 days.
- **The host's guide says: don't use mail addresses as ids.** Someone who steals the database could test guessed addresses against the hash. For random ids that is harmless.
- **A legal hold blocks deletes, not expiry.** The platform's part, with the check directly before a tenant delete, is [ADR-022-A2](ADR-022-A2-delete-in-the-notification-product.md).

### Ground rules of the product

- **P1** Every table is under forced RLS. **P2** Application, tenant and person come from the key or token, and are looked up under the application.
- **P3** No shared content between recipients. **P4** A notification is in at most one message per channel, and a message is ended again only after the mail server has clearly said that it didn't take it.
- **P5** No secret, address or text in logs. **P8** Texts, template data and addresses are stored only encrypted, and the key is never in the database or a backup. A secret's content never outlives its delivery. **P6** No knowledge of any host.
- **P7** No running role is a superuser, has `BYPASSRLS`, owns an object or is a member of a role. No `SECURITY DEFINER` function. All grants come from one file.

### Tests added for D16 and D17

| # | Test | Catches |
|---|---|---|
| CI-N16 | Send a known code, and search every table, a database dump, all logs, traces, metrics and every API answer for it, as plain text and as base64: while it waits, while it is sent, afterwards, after `serve` and `work` are killed, and after a forced crash while it is being sent. The same for an ordinary text and an address. The dump doesn't contain the key | A leak, or a key in a backup |
| CI-N17 | For **every** end state: the content is gone in the same transaction, also when the code only sets the end state. Killed just before the commit: delivery and content are both still there | Content that outlives its delivery |
| CI-N18 | A value copied to another row, person, kind or tenant doesn't open and isn't sent. A missing or wrong key: the program doesn't start | Swapped texts; silent loss |
| CI-N19 | A mail server without TLS, with a wrong or expired certificate, or with another name: no secret is sent, and its content is gone after the expiry | A code sent in the clear |
| CI-N20 | `notify rekey` during sending and erasing: every value opens afterwards, and an erased address doesn't return. Removing a key still in use: the program doesn't start. Also: an erase between read and write; a `serve` still on the old key during `--finish`; a program that doesn't have the new key yet | A lost or revived value |
| CI-N21 | Every rule of D17 that answers 422. A repeat after the end sends nothing; a new event id sends once | A secret in a digest, inbox or subject |
| CI-N22 | The stored address is changed before, during and after the handover of a secret: the mail goes to the address in the handover | A stolen sending key that takes over accounts |
| CI-N15 (more) | After `after-restore`, no waiting secret is sent and none is stored | An old code sent again |

## SP-1: one speed test before the scheduler is built

Label `Design spike`. It blocks the scheduler story, not this ADR. It runs in InstaBox and **needs the owner's go-ahead**: a box with 4 CPUs and 8 GB, at most 2 hours, PostgreSQL 16, with the real roles and policies and encrypted content. **The report states the size of the box,** because the marks depend on it.

- **Order:** the 1,000-tenant cases run first, because they decide D3. Then 10,000 tenants, then the inbox and deletes, then digests (R2 only).
- **Data:** 9 million finished and 1 million waiting deliveries, half of them in one tenant.
- **One poll means the whole round:** claiming, expiry and lapsed leases.
- **Noisy tenant:** 1,000 tenants, one with 1 million mails waiting. The other 999 start with none; their mails **arrive during the run**, 20 a second in total. 4 workers, each sending up to 10 mails at once, against a mail server that answers in 50 ms.
- **Compared:** the due index, and a small table with each tenant's next due time.

| Mark (a proposal until measured) | Limit | Can reopen D3? |
|---|---|---|
| One poll, at 1,000 **and** at 10,000 tenants | p95 at most 50 ms | Yes, if missed at 1,000 |
| Claimed and finished, 4 workers, without the mail server, at 1,000 **and** at 10,000 tenants | at least 100 mails a second | Yes, if missed at 1,000 |
| Quiet tenants' mail, from due to claimed, at 1,000 tenants | p95 at most 5 s | Yes |
| One inbox page | p95 at most 50 ms | **No.** It changes R1's indexes |

| Result on the three claiming marks | Then |
|---|---|
| The index passes at both sizes | Build with the index |
| The index misses somewhere, the table passes at both sizes | R1 gets the table; D3 stands |
| The index misses at 1,000; the table passes there but misses at 10,000 | R1 gets the table, D3 stands, and installs get a published limit |
| The index passes at 1,000; both miss at 10,000 | Build with the index, D3 stands, and installs get a published limit |
| **Both miss a mark at 1,000** | **D3 is reopened** |

## Context it rests on

- The platform has no way to notify anyone today. `internal/mail` sends sign-in codes only, and its queue loses messages when the process stops.
- **S73 doesn't wait.** It sends three fixed emails with the platform's own code. Its outbox row carries version 1, "sent by the platform". After the move, new rows carry version 2, "sent by the product". So a retry across the switch can't send twice. S73 keeps its own lease and attempt counter (CTO).
- The first ticket notices carry the number, what happened and a link. No field values.
- Checked, correctness only: [spikes](ADR-030/spikes/README.md). **No speed has been measured.**

## Consequences

- A second product to build, run, patch and release. In return, a second application needs none of our stack.
- **Order of work:** repository, database, roles and sign-in; SP-1; events, scheduler and SMTP; inbox and preferences; deletes, example host, first release; then the platform's move. The Technical Lead sizes it.
- **R1:** SMTP and an inbox, preferences, delay, deletes, and an example host that the test command runs as a second customer. No paid vendor. **R2:** digests and HTML mail.
- **Before coding starts,** the agents need access to InstaBox: the repository exists and is empty, but InstaBox isn't signed in. The product's code is copied to InstaBox's servers for each run. A paid plan would be the owner's decision.
- **Not checked yet:** that a default box can run the whole command, with two versions of PostgreSQL and a test mail server. The first task finds out.
- **Handbook:** a page for this ADR, the offboarding and restore pages, and later the notification pages.

## API test scenarios

All under `/v1`. **For every operation:** 401 without a key or token; 403 for a missing scope; 404 for another application's tenant, the same answer as for an unknown id (exception: `DELETE /tenants/{t}` treats it as unknown in the caller's own application, so the answer still reveals nothing); invalid input is 422 and writes nothing; a repeat writes once. Every scope is tried against every operation (CI-N4).

| Operation | Further scenarios |
|---|---|
| `PUT`, `GET /tenants/{t}` | Create, suspend and resume 200; 410 when deleted |
| `GET /tenants` | Ids and states of the key's own application, in pages; `tenant_delete` only. A key limited to one tenant gets 403 |
| `DELETE /tenants/{t}`, `GET /deletions/{id}` | Carries the expected application id, 412 if it differs. **An unknown tenant also gets 202,** and its marker is saved, so a later `PUT` gets 410. A key limited to another tenant gets 404 and saves nothing. 202, then "finished, 0 left"; a repeat returns the same deletion; `tenant_delete` only; at the same moment as a handover, in both orders |
| `PUT`, `DELETE /tenants/{t}/subscribers/{s}` | An older version changes nothing; 410 when the tenant is deleted, also at the same moment; after an erase the answer is `erased` and nothing is stored; the delete removes everything on the list above; no answer contains the address |
| `POST /tenants/{t}/events` | 202 with an answer per person (`created`, `exists`, `erased`, `recalled`, `unknown_person`); 409 suspended; 410 deleted; 422 unknown topic, older than 30 days, over 100 people or 16 KiB each. **Secret topic:** 422 for an event older than its expiry, or for a person's entry without an address; a repeat after the end gives `exists` and stores nothing; no answer or error repeats the data |
| `GET /tenants/{t}/events/{e}` | State per person and channel; no address, no text |
| `DELETE /tenants/{t}/subjects/{ref}` | 202; a later handover gets `recalled`; both orders |
| `PUT /topics/{key}`, `PUT /tenants/{t}/topics/{key}/template` | A new version; 422 for an unknown channel or a template that does more than insert values. **Secret topic:** 422 for every rule under D17; changing `secret` later is 409 |
| `POST /tenants/{t}/subscribers/{s}/tokens` | 201; `token` scope only; refused for an erased or disabled person |
| `GET /inbox`, `POST /inbox/{id}:read`, `POST /inbox:read-all`, `GET`, `PUT /inbox/preferences` | Own rows only, also without the `WHERE`; another person's entry 404; 401 after 10 minutes, an erase or a disable; muting a `required` topic 422 |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| NR1 | A stolen `send` key can send false notices to every tenant of the platform and change addresses. It can't open inboxes. It can't redirect a secret (D17). Limited by a cap per application, a log line per change, and revocation | Security & Multi-Tenancy Reviewer | A host that runs one process per tenant |
| NR2 | An `unknown` mail may never have arrived. Customers on the support page have email only, so they could miss one | Solution Architect | More than 1 in 10,000 mails |
| NR3 | A second product to run and patch | Technical Lead | No second host a year after R1 |
| NR4 | Ticket numbers and links sit in a second database for up to 90 days | Security & Multi-Tenancy Reviewer | Field values are requested |
| NR5 | A leaver keeps the inbox for up to 10 minutes, unless the platform also disables them | Solution Architect | A customer needs less |
| NR6 | We write our own scheduler, and its speed is unmeasured | Technical Architect | SP-1 misses a mark |
| NR8 | During a legal hold, the proof that a notice was sent still expires after 90 days | Security & Multi-Tenancy Reviewer | Field values are handed over, or a hold needs that proof |
| NR9 | If an operator skips the restore guide, erased people return and old mail goes out again | Technical Lead | First restore |
| NR10 | The hash of an erased person stays until the tenant is deleted | Security & Multi-Tenancy Reviewer | A regulator or customer objects |
| NR11 | While the mail server refuses our sign-in, every mail waits. If nobody acts on the alert within the topic's expiry, those mails are never sent | Technical Lead | First such outage |
| NR12 | Nothing automatic blocks a merge without tests. Only the reviewer does, by the merge rule | Technical Lead | An untested commit is merged |
| NR13 | Whoever has the key **and** the database, or an old backup, can read the texts and addresses stored in it. So can whoever controls a running `serve` or `work`. The role of `serve` can't read a stored secret back; if `serve` and `work` run as one process, that protection is gone | Security & Multi-Tenancy Reviewer | A second host shares an installation, or a customer asks for a key of its own |
| NR14 | A delivered mail can be read in the mailbox and on the mail servers behind ours. A bounced mail may return the full text to the sender's mailbox | Security & Multi-Tenancy Reviewer | A host needs to send something that must stay secret after delivery |
| NR15 | A host that doesn't mark a topic as `secret`, or mails a password, gets ordinary handling: encrypted, but kept for 7 days after sending | Solution Architect | First such case |
| NR16 | If every copy of the key is lost, stored texts and addresses can't be read again. Hosts must send the addresses again | Technical Lead | First loss, or a failed test of the offline copy |
| NR17 | A deleted secret remains, encrypted, in PostgreSQL's change log and backups until they expire. By then the code no longer works, if the host follows the guide | Security & Multi-Tenancy Reviewer | A host sends secrets that stay valid for days |

NR7 in the RFC isn't a design risk and is left out.

## Rejected options

| Option | Why |
|---|---|
| A module in the platform | It can't run anywhere else |
| A module in this repository, moved out later (runner-up) | Less setup, but history would have to be cut out, and platform packages are one import away |
| Embedding Novu | MongoDB, Redis and several services; tenants outside our wall |
| Temporal as the engine | Every installation would have to run it, for a short wait and one send |
| River, a Go job library on PostgreSQL | State and content in two tables with different protection; digests only in its paid version |
| One shared payload per event | People may see different fields |
| Sending unclear mail again, always or as an option | Two mails for one event (P4, I7) |
| Forgetting an erased person completely | A late handover would bring them back |
| A lock on the tenant's row | Later handovers overtake a waiting delete, so a busy tenant could hold up its own delete |
| Keeping secrets only in memory | `serve` and `work` are separate processes, and a restart would lose the code |
| Encryption of the whole disk or database only | A stolen dump or backup, or a read-only database login, still shows every text |
| Encryption inside PostgreSQL (`pgcrypto`) | The key would travel to the database and can end up in its logs |
| A key service from a vendor | A new vendor, and every installation would need it |
| A public key for `serve`, so that it can't open anything (runner-up) | `serve` must open inbox texts anyway. For secrets it already can't read the stored rows |
| GitHub pipelines for the product (RFC rev 1) | The owner decided against them |
| 5xx final at any step (RFC rev 1) | One wrong password would drop all waiting mail |

**Dissent:** none open. The Technical Architect wanted the speed test before R2, the Postgres specialist before the scheduler is built. The CTO decided for the second.

## Competitive Gate (ADR-008)

**Result:** PASS
1. **Axis moved:** none.
2. **Pain points:** avoids none in the register. Risks repeating none.
3. **Measured by:** not applicable, no claim is made. SP-1 checks the design against its own marks.
4. **Parity:** I1–I9 unchanged.
