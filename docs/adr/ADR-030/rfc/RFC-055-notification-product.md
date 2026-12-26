---
type: rfc
id: RFC-055
title: "Notifications as a separate product: one Go service and one PostgreSQL database that any application can call"
status: REVISED (rev 1, after critique round 1)
date: 2026-12-26
issue: TICK-478
becomes: ADR-030
would_amend: "ADR-022 D9, D13 (offboarding reaches the product); ADR-013 D2, D4 (the inbox in the console); ADR-001 A.3 (new read rights for nava_worker)"
main_read_at: b094b135e
---

# RFC-055: Notifications as a separate product

> **Archive note.** Written and reviewed as **RFC-053**, with ADR-027 as the expected number. The CTO gave those numbers to another issue, so this is **RFC-055** and became **[ADR-030](../../ADR-030-notification-product.md)**. Where the two differ, ADR-030 wins. Passages about commercial plans were left out here: whole passages are marked, and a few half-sentences were cut without a mark. The full text is on TICK-478. No technical decision was removed. Links and test numbers are unchanged.

> **Rev 1.** All eight blocking items and the CTO's five decisions are in; section 14 answers each point. The design hasn't changed: a separate product on PostgreSQL only. New: who may do what in the database (section 4a), deletes that stay deleted (section 6), the lease rule and the adapter contract (section 5), a separate key for browser tokens (D5), and one speed test **before** the scheduler is built (section 4).

**What changes:** sending notifications becomes a product of its own. Any application can hand it a message for a person. It sends the email, shows the message in an inbox on that application's pages, and respects what the person has muted. Our ticket platform is its first customer.
**Why:** the owner wants to use it anywhere. Built inside the ticket platform, that isn't possible.
**What you'll see when it's done:** a small example application, with none of our ticket code, installs the product, sends one message, and its user gets one email and one inbox entry. Later, ticket notifications go the same way.
**Codes used below:**
- **The product** = the notification product; it has no name yet (Q2). **Platform** = our ticket platform. **Host** = any application that uses the product; the platform is one. **S73** = the story that emails customers about their tickets, built in the platform. **R1, R2** = the product's first and second release.
- **Tenant** = one customer of a host, walled off from the others. **Subscriber** = a person who receives notifications. **Topic** = a kind of notification, such as `ticket.updated`. **Channel** = email, in-app and so on. **Delivery** = one message to one person on one channel. **Digest** = several notifications collected into one message.
- **Handover** = the platform giving a notification to the product. **Outbox** = the platform's table of follow-up work, saved together with the change that caused it. **Relay** = the process that sends that work on. **Temporal** = the engine that runs the platform's long processes. **`nava-core`**, **`nava-worker`**, **`nava-portal`** = the platform's API, background and support-page services. **`nava_worker`** = the background service's database role.
- **RLS** (row-level security) = the database refuses rows of other tenants; *forced* means that even the table's owner is refused. **Mask** = the ticket fields that a reader may not see. **SMTP** = the standard way to hand mail to a mail server. **Lease** = a time-limited claim on a piece of work. **Attempt number** = a counter that rises with every claim, so that a worker whose lease ran out can't change the row. **Scope** = what a key may do.
- **I1 to I9** = the platform's ground rules in ADR-001. **D*n*** = a decision here; decisions of other documents carry their name. **CI-N*n*** = a test here, **NR*n*** a risk, **Q*n*** a question. **SP-1** = the speed test. **SEC-**, **DB-**, **TA-** = points of the Security & Multi-Tenancy Reviewer, the Postgres & Data Modeling Specialist and the Technical Architect.

> **Invariants source.** The project description is empty, so that check is **incomplete**. The check against ADR-001 I1 to I9 is complete: the Technical Architect finished it. Section 9 has the result, and the product's own invariants P1 to P7.

## 1. Summary

- **One Go program and one PostgreSQL database.** No Temporal, Redis, MongoDB or Keycloak. That is all another company has to run.
- **Its own private repository from the first commit.**
- **The host decides who is told and what they may read.** It hands over a separate, already masked text for each person. The product knows nothing of tickets, roles or masks.
- **First release: SMTP email and an in-app inbox.** No paid vendor. Digests come in the second release, on tables that are ready for them. One speed test must pass before the scheduler is built.
- **S73 ships as planned,** on the platform's own mail code. Three small choices in S73 make the later move cheap (section 7).
- **Main trade-off:** more to build and run than a module in the platform: a second tenant wall, sign-in, release and install package.
- *[left out of this archive: commercial plans; full text on TICK-478]*

## 2. What exists, and what S73 needs

| S73 needs | On `main` today | Gap that S73 fills |
|---|---|---|
| Send a mail | `internal/mail` and `internal/mail/smtp`, used by `nava-portal` for sign-in codes | `nava-worker` has no mail settings. `mail.Queue` lives in memory and **loses its messages when the process stops**, so S73 must call `Sender` directly |
| "Staff replied publicly" as an event | **Nothing.** A comment writes the comment and an audit entry, but no outbox row (`internal/records/pipeline/comments.go`) | A new kind of outbox row, as `audit.seal` and `date.sweep` have |
| The customer's address | `principals.email`, `external_identity` | `nava_worker` can read neither. Column grants, reviewed by Security |
| "Your account is approved" (E1-8), "someone has registered" | The setting `registration_notice_group` exists; nothing sends | Two more notices |
| Sent once, also after a mail outage | Outbox and Temporal retries | Section 7, points 1 and 2 |

**The line between them:** S73 builds three fixed notices, email only, with no preferences, templates, inbox or digest. The product builds those. **Sign-in codes never move to the product:** they are secrets, live 10 minutes, and must work when the product is down.

**The issue's older text, checked against later ADRs:**

| Issue says | Now |
|---|---|
| Epic 17 must come first | Not for this. ADR-023 D19 says that mail is a setting of the installation, not a connector that each tenant switches on. The same fits the product: the operator installs it, no tenant chooses it |
| Provider webhooks use TICK-37's caller identity | They go to the product, not to the platform's `nava-inbound` (D13) |
| Epic 19: "a tenant edits a template" | Stays, but after the move (section 7) |

## 3. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1 · own private repository** | A new private repository with its own Go module, CI and releases. No shared Go package in either direction. The platform keeps a pinned copy of the product's OpenAPI file and generates its client from it. CI in the product fails on any import of platform code, and on the words `ticket`, `record`, `nava` and `novu` in its API, tables and docs (licence notices excepted). | A dependency that creeps back. |
| **D2 · one program, one database** | One container image with three commands: `serve` (API and inbox), `work` (sending) and `migrate`. A small site runs `serve` and `work` in one process. PostgreSQL 16 or later, in its own database with its own roles; it may share a server with the host's. | An install that needs our stack |
| **D3 · PostgreSQL is the scheduler** | A delivery row has a due time. Workers claim due rows, at most a few per tenant per round, always by the database's clock. Section 4 compares the options and says **which test result would reopen this decision**. | A second system to install, secure and back up |
| **D4 · two levels of ownership** | A **host application** owns **tenants**; a tenant owns everything else. **Every tenant row carries `app_id` and `tenant_id`**, both in its keys, its foreign keys and its policy, under forced RLS. The API sets the application from the key and finds the tenant under it. Browser requests use a database role of their own that also sees only one person's rows. Section 4a lists the roles. | One host reading another's tenants, one tenant another's, or one person another's, **even if a query forgets its `WHERE`** |
| **D5 · servers sign in with a key** | `Authorization: Bearer <key>`, 256 random bits, stored as a hash, two valid at once for rotation, revoked at once. Each key has one or more scopes: `send`, `token`, `manage`, `template`, `erase`, `tenant_delete`. **`send` can't create browser tokens, and `token` can do nothing else.** A key may be limited to one tenant (`tenant_id` in its row, checked by the database). | A sign-in server as a requirement. A stolen sending key that opens inboxes |
| **D6 · browsers get a short token** | The host's server asks for a token for one subscriber and passes it to its own page. It lasts 10 minutes, opens only that person's inbox and preferences, and is a row in the database, so erasing or disabling the subscriber ends it at once. Only its hash is stored, and it never goes into a URL. | A browser holding a server key. A link that works for ever: Novu has deprecated its signed subscriber id, which never expired, in favour of tokens |
| **D7 · each person's text is handed over separately** | An event has a topic and a list of recipients, **and the data sits in each recipient's entry**. There is no place for shared data, not even as an option. | One person's hidden field reaching another through a shared payload |
| **D8 · once per event, person and channel** | A **notification** is one event for one person: `UNIQUE (…, event_id, subscriber_id)`. A **delivery** is one message on one channel, **with an id of its own**; leases, logs and `Message-ID` use that id. In R1 it belongs to one notification: `UNIQUE (…, notification_id, channel)`. In R2 a digest is another kind of delivery with a table of its items, so no key changes. **A repeated handover may name other people**, because rights can change between two tries: known people are left as they are, new ones are added, and the answer says which. People are saved in a fixed order. | A retry that sends twice, or that gets stuck. Rebuilding every installation's table for R2. Two handovers that block each other |
| **D9 · an unclear send isn't repeated** | Section 5. A mail whose outcome is unknown is marked `unknown`, counted and never sent again. There is no setting to change that. | Two mails for one event (I7) |
| **D10 · a topic has a short plan, not a workflow** | A closed list: which channels, a delay, "only if still unread", and in R2 a digest window. No branches, no scripts, no builder. | A second workflow engine beside the host's own |
| **D11 · preferences and templates are the product's own rows** | People mute a topic or a channel. A topic can be marked `required`, which can't be muted. Checked when sending, not at handover. Templates are published as numbered versions with a text per language (exact language, then its base, then the default); the current version is used at sending. They only insert values: no code, no expressions. | A muted person still getting a delayed mail. Customer code running in our service |
| **D12 · what is stored, and for how long** | Section 6. | Content that outlives the person or the customer |
| **D13 · provider answers come to the product** | R1 has none: SMTP tells us only that the mail server accepted the mail, so the state is called `accepted`, **never `delivered`**. The first provider with callbacks brings a signed address per tenant in the product. | A promise that SMTP can't keep |
| **D14 · provider passwords** | R1: one SMTP account per installation, read from a file, never through the API. An account per tenant or application comes when a host asks, with encrypted storage designed as in ADR-023. | Customer passwords in clear text |
| **D15 · no Novu adapter** | Out. A host that runs Novu doesn't need this product. | Work that helps a competitor's customers stay |

## 4. The engine: three options

| | **PostgreSQL scheduler (chosen)** | Own Temporal workflows | River (Go job library on PostgreSQL) |
|---|---|---|---|
| **Whoever installs it must run** | PostgreSQL | PostgreSQL and a Temporal server. Ours needs a custom build with its own access rules (ADR-001 D22) | PostgreSQL |
| **Delay, "if unread"** | A due time and a check when claiming | A timer | A scheduled job |
| **Digest** | One open row per person, topic and key | One open workflow each, and a signal per event | Grouping is in the paid version only, as "Batching" |
| **Tenant wall** | The work item *is* the tenant's row, under RLS | A second store, with ids only, to protect | A second table of jobs, outside our RLS |
| **We must write** | Claiming, leases, back-off, fairness. The platform's relay (`internal/relay`) proves the pattern | Workflows, versions and replay tests | Fairness between tenants |
| **Licence** | PostgreSQL's | MIT | MPL-2.0; paid parts |

**Why it wins:** a notification is a short wait and one send, not a long process, so Temporal's strengths go unused while its cost lands on every installation. River is the runner-up; it loses because state and content would sit in two tables with different protection.
**Look again if** a topic's plan ever needs branches, or SP-1 fails as described below.

### What a digest costs (issue question 3)

Take *P* people who each get *E* events in one window.

| | Batching table (chosen) | One Temporal workflow per person |
|---|---|---|
| Content rows | P × E | P × E as well: content may not go into Temporal's history |
| Per event | One insert, one shared lock on the open batch row, in one transaction | One outbox row, one relay dispatch, one signal and a workflow task |
| Waiting | P rows with a due time in an index | P open workflows with timers |
| At the end | P claims, each reading E rows | P activities, each reading E rows |

The table does strictly less work per event, and nothing runs while a digest waits. **The scheduled workflow from the issue isn't needed:** the scheduler that sends delayed mail also closes digests.

**Adding takes a shared lock** (`SELECT … FOR SHARE`), as the Postgres specialist proposed, so events for the same person don't wait for each other. The batch row is written twice: to open and to close. Closing waits for adds in progress, then reads the items in a second statement. **Unverified:** whether a steady stream of adds can hold up closing (SP-1, part 3).

### The due index

`(app_id, tenant_id, due_at, id) WHERE finished_at IS NULL`. Tenants come first, or one tenant's 10,000 due mails hide another's single one. **Its weakness:** each poll reads about 4 pages for every tenant with anything waiting, even if nothing is due: 8,032 pages for 2,000 such tenants, against 21 without them (Postgres specialist's check). The fallback is a small table with each tenant's next due time.

### SP-1: one speed test before the scheduler is built

Label `Design spike`. It blocks the scheduler story, not the ADR. **One CPU slot: 4 cores, at most 2 hours**, PostgreSQL 16, with the roles and policies of section 4a. The CTO asks the owner for the slot when the harness is ready.

| Part | Data | Could change |
|---|---|---|
| **1. Claiming** | 9 million finished and 1 million waiting deliveries; 10, 1,000 and 10,000 tenants, one of them with half the rows; 1, 4 and 8 workers. **Noisy tenant:** 1,000 tenants, one with 1 million waiting and the others with 100 each, 4 workers, a mail server that answers in 50 ms. Tenant index against next-due table | R1's index or tables; D3 |
| **2. Inbox and deletes** | The same: inbox page, unread count, erasing one person, the 90-day delete while sending | R1's indexes |
| **3. Digest** | 100,000 open batches; 1 to 50 events per second for one person | R2 only |

| Pass marks (proposals until measured) | |
|---|---|
| One poll with 10,000 tenants waiting | at most 50 ms, 95th percentile |
| Claimed and finished, without the mail server | at least 100 mails per second |
| An inbox page | at most 50 ms, 95th percentile |
| Quiet tenants' mail, from due to claimed, while the noisy one drains | at most 5 s, 95th percentile |

| Result | Then |
|---|---|
| The index passes | Build as written |
| The index misses, the next-due table passes | R1 gets that table; D3 stands |
| Both pass at 1,000 tenants and miss at 10,000 | D3 stands for installs, with a published limit; solved before hosting |
| **Both miss a mark at 1,000 tenants** | **D3 is reopened** |

## 4a. Who may do what in the database

| Role | Used by | Sees | Policy |
|---|---|---|---|
| `notify_owner` | `migrate` only | Owns the tables; no running service has its password | Forced RLS applies to it too |
| `notify_api` | Server routes | Rows of one application and tenant | Both ids must match. Before the key is known: one `SELECT` policy on the key's hash |
| `notify_inbox` | Browser routes, on a port of their own | One person's inbox entries and preferences | As above, plus a **restrictive** policy on the person. Before the token is known: one `SELECT` policy on the token's hash |
| `notify_scheduler` | Claiming, expiry, lapsed leases | All tenants, **only** `app_id, tenant_id, id, state, due_at, expires_at, attempt, lease_until, cancelled_at, finished_at` of deliveries. No person, no channel, no text | Reads unfinished rows, and rows it finishes in the same transaction (PostgreSQL refuses the update otherwise); may set only `waiting`, `claimed`, `expired`, `unknown`, `cancelled`. **It can't mark a mail as accepted** |
| `notify_worker` | Checks, sends, finishes one claimed delivery | Rows of the application and tenant of that delivery | Both ids must match |
| `notify_purge` | Deleting expired rows | All tenants, only keys and expiry times | Paired `SELECT` and `DELETE` policies with the same expiry condition |

- **None of the running roles** is a superuser, has `BYPASSRLS`, owns anything or is a member of another role. **No `SECURITY DEFINER` function exists.** All grants come from one file, and a check after every migration compares it with the database.
- **Tables of an application** (keys, topics, tenants) are under forced RLS on `app_id`.
- **A missing application or tenant is an error,** not an empty result. Only the two hash lookups differ.
- **On a shared PostgreSQL server,** `CONNECT` is revoked from `PUBLIC` on both databases.

**Small ids:** application, tenant, person and delivery ids are numbers inside the database; the host's own ids are text, stored once. **The text of a notification has its own table with an expiry time,** so that expiry is a delete. No partitions in R1: D8's unique rule wouldn't hold across them.
**Growth** (Postgres specialist, indexes included, text not): 544 bytes per notification with one channel, 799 with two. 100,000 notifications a day for 90 days: about 4.9 or 7.2 GB.

## 5. Sending once

SMTP has no way to recognise a repeat. If the connection breaks after we end the message but before the server answers, nobody knows whether it was accepted.

```mermaid
stateDiagram-v2
  [*] --> waiting
  waiting --> claimed: due, lease of 2 minutes
  waiting --> expired: older than the topic allows
  waiting --> cancelled: person, subject or tenant deleted
  claimed --> skipped: muted, or already read
  claimed --> waiting: temporary failure, or lease ran out
  claimed --> failed: final refusal
  claimed --> cancelled: deleted meanwhile
  claimed --> committing: saved just before the final step
  committing --> accepted: server said yes
  committing --> waiting: server said not now
  committing --> failed: server said no
  committing --> unknown: no answer, or lease ran out
  accepted --> [*]
```

**One rule for the lease** (CTO). Just before the worker ends the message, it runs:

```sql
UPDATE delivery SET state = 'committing', lease_until = clock_timestamp() + interval '11 minutes'
WHERE app_id = $1 AND tenant_id = $2 AND id = $3
  AND state = 'claimed' AND attempt = $4 AND lease_until > clock_timestamp() AND cancelled_at IS NULL
```

**If this changes 0 rows or fails, the worker closes the connection without ending the message.** The mail server then throws it away (RFC 5321 §3.8). So a worker that lost its lease can never send.

- **Everything before the final step has 60 s,** well inside the 2-minute lease. The wait for the last reply is 10 minutes (RFC 5321 §4.5.3.2.6); today's platform code allows 20 s for everything.
- **When a lease runs out,** `claimed` goes back to `waiting`, and `committing` becomes `unknown`, never `waiting`. A deleted one that would go back to `waiting`, for any reason, becomes `cancelled` instead.
- **The scheduler role only claims, expires and handles lapsed leases.** Muted and already read are checked by the worker, after claiming, under the tenant's policy.
- **A suspended tenant's** delivery goes back to `waiting` for 5 minutes at a time and doesn't count as a failure.
- **All times** are the database's, never the worker's.

**The adapter contract.** `Send(ctx, message, beforeCommit) → outcome`. The adapter must call `beforeCommit` directly before the step that can't be undone, and stop if it returns an error. The message carries a stable `Message-ID` and date, made from the delivery's id and creation time. The outcome is one of four words, never an error text:

| What happened | Outcome | State |
|---|---|---|
| Before the final step: network or TLS error, 4xx, `beforeCommit` failed | `retry` | `waiting`, with a growing gap |
| 5xx at any step | `refused` | `failed` |
| After it: 2xx · 4xx · 5xx | `accepted` · `retry` · `refused` | `accepted` · `waiting` · `failed` |
| After it: time ran out, connection broke | `unknown` | `unknown` |

The conformance suite forces every row of this table, for every adapter. The Technical Architect checked against Go's `net/smtp` that no end of message leaves before `Close`, and that the replies can be told apart.

- **A mail outage** means retries until the topic's expiry, 24 hours by default. The inbox entry isn't affected.

## 6. Content: what is stored, and how it goes away

| Data | Kept | Then |
|---|---|---|
| Subscriber: the host's id, address, language, time zone | Until the host deletes the person | Emptied, except the marker below |
| Text of an inbox entry | 30 days; a host can set 1 to 90 | Deleted |
| Data of an email-only notification | 7 days after its last delivery ended | Deleted |
| Event id, person, channel, state, times | 90 days, so that repeats are recognised | Deleted |
| Addresses, subjects or texts in logs, metrics and errors | Never | |

- An event says when it happened. One older than 30 days is refused, so a repeat never arrives after its row was deleted.
- **Three deletes,** each safe to repeat: a **subject** (such as one ticket: cancels what is waiting and removes inbox entries), a **person**, and a **tenant**. The answer is 202 and a status that counts what is left. **A delete is finished only when no delivery of it is `claimed` or `committing`,** so at most about 11 minutes after a mail server stops answering. A claimed one can no longer be sent: the rule in section 5 sees `cancelled_at`.
- **What was deleted stays deleted:**

| Deleted | What remains | A late call gets |
|---|---|---|
| Person | The same row, with address and id emptied: a hash of the host's id, and the state `erased`. Kept until the tenant is deleted | `erased`, for that person only |
| Subject | A hash of its id and the time. Kept 90 days, longer than the 30-day limit for events | `recalled`, for that subject only |
| Tenant | Its id | `410 tenant_deleted` |

- The hash uses a random value of the tenant's own, so the same person has another hash elsewhere. It is still personal data in the legal sense until the tenant is deleted; a host should not use mail addresses as ids.
- **Why the person's own row and not a second table:** address updates and deletes then meet at one unique key, so neither can slip past the other, even for a person we haven't stored yet. Handover takes a shared lock on that row. Checked with two sessions: an erase first with a new address waiting, and a handover first with an erase waiting. CI-N11 covers the other orders.
- **`erased` and `recalled` count as done** for the platform: it doesn't try again.
- **Disabling** a person is something else: it can be undone, stops sending and ends tokens.
- **After restoring a backup,** erased people are back and old mail is waiting. The restore guide says: run `notify after-restore` first. It keeps `work` stopped, expires everything that was waiting, and stays that way until the operator confirms that later deletes were repeated. ADR-022's restore guide must include it.
- **A mail that was sent can't be recalled.** That is why the platform puts no ticket content in it (section 7).

| Platform process | What it must do |
|---|---|
| Erasing a person | Check for a legal hold, then delete the person in the product, and ask until it is finished |
| **Offboarding (ADR-022)** | New step after D9 step 2, when no run is left that could hand over: delete the tenant in the product, with a `tenant_delete` key that exists only on the operator's host, like `nava_offboard`'s password. D13 also requires "finished, 0 rows left" from the product. The backup period of D13 covers the product's database too |
| Suspending a tenant | Suspend it in the product: nothing is sent, tokens are refused, and waiting mail expires as usual |
| **Legal hold (ADR-022 D12)** | **A hold blocks deletes, not expiry.** The platform calls the product's deletes only from jobs that check the hold first, so none runs during a hold. The product's text still expires after 30 days. That is enough, because it holds only a number, an event and a link, and the platform keeps the ticket and its audit log. What is lost is the proof that a notice was sent, after 90 days (NR8). **It is not enough once field values are handed over** |
| Moving a tenant between pods (ADR-021) | One product per installation, shared by the pods as the mail server is. Unlike the mail server it stores content, so this is decided again before the first pod is built |

## 7. The platform's side

```mermaid
sequenceDiagram
  participant C as nava-core
  participant O as Outbox and relay
  participant W as nava-worker
  participant N as The product
  participant B as Browser
  C->>O: change and outbox row, one transaction
  O->>W: start the handover, ids only
  W->>W: tenant from the outbox row, pick people, check each one's rights
  W->>N: event id, topic, one entry per person
  N-->>W: 202, new or already known, per person
  N->>N: preferences, plan, send
  B->>C: ask for an inbox token
  C->>N: token for this person
  B->>N: read own inbox, through the platform's own address
```

- **Handover goes only through the outbox** (I6). The event id is the outbox row's id. The tenant comes from that row, never from a caller (I2).
- **The first notices carry the ticket number, what happened, and a link. No field values.** ADR-005 already forbids masked fields in a number. Rights can change between handover and reading, so any stored field value could be seen by someone who has just lost access. Field values need their own Security review; the product is ready for them (D7).
- **People without access are left out:** each recipient must pass the same read check as an API call, at handover.
- **"What happened" comes from a fixed list,** and each entry is sent only to people who may see that event: a customer never reads "internal note added". **The link** carries no token and opens a page that checks rights again.
- **The product's address and keys are settings of the installation,** each key in a file of its own:

| Held by | Scope | For |
|---|---|---|
| `nava-worker` | `send` | People, events, state. Later a second key, `template` |
| `nava-core` | `token` | Inbox tokens. Tenant and person come only from the checked sign-in, never from the request |
| `nava-onboard` | `manage` | Creating and suspending tenants, topics |
| The erasure job (`nava_erasure`, not built) | `erase` | People and subjects |
| The operator's host only | `tenant_delete` | Offboarding |

- **One `send` key for all tenants in R1.** `nava-worker` would have to hold every tenant's key anyway. To limit a stolen one: a cap on sends per application, a log line (ids only) for each changed address and each token, and revocation at once.
- **Handover gives up long before 30 days** (the relay's limit is 24 hours, the activity gets 7 days), so a retry never meets the "too old" answer.
- **Templates edited by a tenant admin** are saved and audited in the platform in one transaction (CR-AUDIT-1), then copied to the product through the outbox. The platform's copy is the original. So the audit log is complete, and an empty product can be filled again.
- **The inbox in the console** needs an amendment to ADR-013: D2 allows calls only through `@nava/sdk`. I propose that the platform's proxy serves the product under its own origin, so that D4's content policy stays as it is. The proxy forwards only `/v1/inbox`, to the browser port, and removes cookies.
- **ADR-019's next side effect, `notify`** (D-19-6), uses this handover.

### S73: three choices now, one move later

S73 doesn't wait. These are requests to task P17-20, all inside code it writes anyway:

| # | In S73 | Why |
|---|---|---|
| 1 | One interface, `Notify(event id, topic, person, number, link)`, with direct mail behind it | The move replaces what is behind it |
| 2 | One row per event, person and **channel** (always `email`), saved before sending, with the rule and contract of section 5. The row's id becomes the `Message-ID`; today `render` makes a new one for each try | "Arrives once" also holds after a crash |
| 3 | The outbox row's `kind_version` is 1, for "sent by the platform" | See below |

**Conditions from the Technical Architect,** without which choice 2 can't work on today's `mail.Sender`:
- `Send` gets the `beforeCommit` hook and the four outcomes. Today an error before and after the end of the message looks the same.
- Moving to `committing` uses section 5's statement. A second try can start while the first is still running.
- The activity's time limit is above 11 minutes; today's code allows 20 s for a mail.
- The new outbox kind carries its cause and depth, as `outbox.Entry` requires (I9).

**Cost of the move:** one adapter, three topics with their texts, and the subscriber list. S73's mail text and one table are thrown away; its event, recipient choice and rights stay.

**The switch can't send twice.** The path is fixed when the row is written: version 1 means direct mail, version 2 means the product. After the switch new rows get 2, and the worker finishes the 1s the old way. **The old path is removed only when no version 1 row is waiting or being retried.** A check of a setting at sending time would be wrong: a retry across the switch could go out both ways.

**Taken from the platform:** about 170 lines of `internal/mail/smtp`, copied and extended (section 5). From `internal/outbox` and `internal/relay`, ideas only. Both have the same owner, so copying needs no licence.

## 8. The product's API, releases and install

| Operation (`/v1`) | Key scope | Purpose |
|---|---|---|
| `PUT`, `GET /tenants/{t}` | `manage` | Create, suspend |
| `DELETE /tenants/{t}`, `GET /deletions/{id}` | `tenant_delete`; the scope that started it | Delete; how far a delete is |
| `PUT`, `DELETE /tenants/{t}/subscribers/{s}` | `send`; `erase` | Address, language, zone, with a version so that an older update can't win |
| `POST /tenants/{t}/events` | `send` | Hand over; at most 100 people per call, 16 KiB each; longer lists repeat the event id. The answer per person: `created`, `exists`, `erased`, `recalled` or `unknown_person` |
| `GET /tenants/{t}/events/{e}` | `send` | State per person and channel |
| `DELETE /tenants/{t}/subjects/{ref}` | `erase` | Recall |
| `PUT /topics/{key}` | `manage` | Plan |
| `PUT /tenants/{t}/topics/{key}/template` | `template` | Template |
| `POST /tenants/{t}/subscribers/{s}/tokens` | **`token`** | Browser token |
| `GET /inbox`, `POST /inbox/{id}:read`, `POST /inbox:read-all`, `GET`, `PUT /inbox/preferences` | Browser token | The person's own only; tenant and person come from the token |

- **Inbox component:** a React package. It takes an address and a function that returns a token. It asks for new entries every 30 s while the page is visible; live updates wait until someone needs them. It shows all text as text, never as HTML. Links must be `https` or relative; the API refuses others and the component ignores them.
- **Versions:** semantic versions for the product. `/v1` only grows. Image, OpenAPI file and React package are released together. An upgrade runs `migrate`, then the new image; one version back keeps working during the change.
- **Added to the platform's on-premise package:** one image, one database with six roles, a key file per service of section 7, one proxy route. No new kind of server.
- **Rules for Novu as a reference:** the issue's six rules go into every provider task.

*[left out of this archive: commercial plans; full text on TICK-478]*

### Licences and Novu

**Licences.** CI allows only MIT, BSD, Apache-2.0 and ISC, and fails on anything else until a person approves it. It writes `THIRD_PARTY_NOTICES` for each release. The planned direct dependencies, each read from its licence file:

| Part | Dependencies | Licence |
|---|---|---|
| Service | `pgx`, `goose`, `kin-openapi` | MIT |
| | `google/uuid`, `golang.org/x/text`, `golang.org/x/time` | BSD 3-clause |
| | `oapi-codegen` runtime and middleware, `otelpgx`, OpenTelemetry, Prometheus client | Apache-2.0 |
| **Inbox component** | **None at run time.** React is the host's own copy (peer dependency) | MIT |
| Database | PostgreSQL, installed by whoever runs the product | PostgreSQL licence: free use, copying and distribution, with its notice |

- **Not checked yet:** what these pull in themselves, and the base image. The CI check covers both before the first release.
- **The inbox component ships inside customers' applications,** so it needs its own check in CI (no run-time dependency at all) and its own licence text.
- **Ported Novu files: none in R1.** SMTP comes from our own code. The first ported file, if any, is listed in `THIRD_PARTY_NOTICES` with its commit. Nothing from Novu's `enterprise` folder.
- **No Novu name, logo or text** in the product, its API or its docs, except in such notices. CI-N2 checks it.

### The smallest first release that a second application can use

| R1 | Not in R1, and what brings it |
|---|---|
| Install, one command to create a host and its key | Dashboard, sign-up |
| Tenants, subscribers, topics, templates (plain text) | HTML mail: R2 |
| Email by SMTP, inbox API and React component | Other channels: next table |
| Preferences: mute a topic or channel; `required` topics | Quiet hours: a host asks |
| Delay and "email only if still unread" | **Digest: R2**, after SP-1 part 3 |
| State per delivery, the three deletes, retention | One-click unsubscribe: with the first optional mail that goes to a large list |
| **Example host in Node, run by CI** as the second customer | Tenant's own mail account: a host asks |

**Channels after that, in order:**

| Order | Channel | Trigger | Paid vendor? |
|---|---|---|---|
| 1 | Signed webhook to the host (rule for loops: section 9) | A host wants its own channel, or states without asking | No |
| 2 | Slack and Teams, by incoming webhook | A customer asks | No |
| 3 | Mail service with an API, such as SES or SendGrid | Someone needs `delivered` and `bounced` | **Yes, owner decides** |
| 4 | Browser and mobile push | A host has a mobile app or asks for browser push | Unverified |
| 5 | SMS, such as Twilio | A contract needs it | **Yes, per message, owner decides** |

No vendor is needed for R1 or R2, so I haven't collected prices.

**Suggested order of work:** (1) repository, database, roles, sign-in, tenant wall and its test suite; **then SP-1**; (2) events, scheduler, SMTP; (3) inbox and preferences; (4) deletes, example host, first release; then, in the platform, (5) the move of S73 and the inbox. The Technical Lead decides and sizes it. **Epic 19 becomes step 5 only.**

## 9. Invariants

| Platform | Effect |
|---|---|
| I1 tenant wall | Holds. No platform table is shared. The product has its own wall |
| I2 tenant source | Holds: the outbox row at handover, the signed-in user for a token |
| I3 least rights | `nava_worker` gets the columns it needs to address people. Security reviews the grant, in S73. The product has P7 |
| I4, I5 | Rights are checked in the platform before handover. No field values at first |
| I6 | Holds: ids only in Temporal; the text is built inside the activity |
| I7 | Holds, with the unclear sends of section 5 (NR2) |
| I8 | Holds: reached only through its API; templates can't run code |
| I9 | Holds in R1: the product never calls back. **Rule for the first channel or provider that does:** an event carries its cause and depth, every webhook repeats them, and the host applies I9 to whatever it writes because of a webhook |

**The product's own, proposed:**
- **P1** Every table is under forced RLS: tenant rows on `app_id` and `tenant_id`, application rows on `app_id`.
- **P2** Application and tenant come from the key and its own tenant row, or from the browser token. A person's rows are walled off from other browsers.
- **P3** No shared content between recipients.
- **P4** A notification is part of at most one message per channel, and a message is ended at most once.
- **P5** Secrets, addresses and texts never appear in logs.
- **P6** No knowledge of any host.
- **P7** No running role is a superuser, has `BYPASSRLS`, owns an object or is a member of a role. No `SECURITY DEFINER` function. All grants come from one file.

## 10. Tests that prove it

| # | Test | Catches |
|---|---|---|
| CI-N1 | Build, install and pass everything in an empty environment, with the example host only | A hidden dependency on the platform |
| CI-N2 | Import, word and licence checks of D1 and section 8, each with a fixture that must fail; the inbox package has no run-time dependency | Platform terms, or a licence that isn't on the list, creeping in |
| CI-N3 | For every table and route: application A against B's tenant, and tenant A against B. The same answer as for an unknown id. **Every query also runs without its `WHERE`.** An unlisted table, role or grant fails the suite | A gap in the wall |
| CI-N4 | A browser token of person A: B's inbox, also without the `WHERE`; any server route; after 10 minutes; after A was deleted or disabled. **Every scope against every operation** | Reading someone else's inbox; a key that can do too much |
| CI-N5 | The same event twice, at once, and with one person more: one mail each, the new person added. The same event twice at once with the people in opposite order: both succeed | Doubles, stuck retries |
| CI-N6 | Kill the worker before and after `committing`; mail server silent after the final step; **an answer after 9 minutes (fake clock) ends `accepted`**; a lapsed lease or an old attempt number can't end the message; every row of the outcome table | A lost or doubled mail |
| CI-N7 | Mail server down for an hour: one mail afterwards. Over the expiry: none | An outage losing or flooding |
| CI-N8 | Mute between handover and sending: nothing is sent. `required` still is | Late checks |
| CI-N9 | One tenant with 10,000 waiting mails doesn't stop another tenant's one mail (order only, no timing) | A noisy neighbour |
| CI-N10 | Marker text and address appear in no log, metric or error | Leaks |
| CI-N11 | Each delete twice. A late address and a late handover for an erased person, a recalled subject and a deleted tenant; each delete at the same moment as a handover, in both orders; a delete during a send. A scan finds nothing but the hashes | Data left behind, or coming back |
| CI-N12 | R2: adding while a digest closes, in both orders | An event lost when a digest closes |
| CI-N13 | Platform: a person without access is never handed over; the number is the only ticket data; a retry across the S73 switch sends once; the tenant and person of a token can't be set by the request; a customer never gets an internal event | Leaks and doubles at the seam |
| CI-N14 | A `javascript:` link is refused; HTML in a text is shown as text; line breaks in an address or subject don't reach the mail header | Code running in a host's page; forged mail |
| CI-N15 | After `after-restore`, nothing waiting is sent | Old mail sent again |

**API scenarios:** every operation with each documented status; CI runs on PostgreSQL 16 and the newest supported version. 401 without a key; 403 for a missing scope; 404 for another application's tenant; invalid input writes nothing; a repeat writes once. `POST …/events` also: 410 deleted tenant, 409 suspended tenant, 422 unknown topic, too old, too many people or too large.

## 11. Risks

| # | Risk | Owner | Look again when |
|---|---|---|---|
| NR1 | A stolen `send` key can send false notices to every tenant of the platform and change people's addresses, so that later mail goes to the attacker. It can't open inboxes. Limited by the cap, the log and revocation (section 7) | Security & Multi-Tenancy Reviewer | A host that runs one process per tenant; hosting |
| NR2 | An `unknown` mail may never have arrived. It is counted, and the inbox entry is there. **Customers on the support page have email only,** so they could miss one | Solution Architect | More than 1 in 10,000 mails |
| NR3 | A second product to run, patch and release | Technical Lead | No second host a year after R1 |
| NR4 | Ticket numbers and links sit in a second database for up to 90 days | Security & Multi-Tenancy Reviewer | Field values are requested |
| NR5 | A leaver keeps the inbox for up to 10 minutes, unless the platform also disables the subscriber | Solution Architect | A customer needs less |
| NR6 | We write our own scheduler | Technical Architect | SP-1 misses a mark |
| NR8 | Expiry goes on during a legal hold, so the proof that a notice was sent is gone after 90 days | Security & Multi-Tenancy Reviewer | Field values are handed over, or a hold needs that proof |
| NR9 | If an operator skips the restore guide, erased people return and old mail goes out again | Technical Lead | Before hosting: detect a restore automatically |
| NR10 | The hash of an erased person stays until the tenant is deleted | Security & Multi-Tenancy Reviewer | A regulator or customer objects |
| NR7 | *[left out of this archive: commercial plans; full text on TICK-478]* | Owner | |

**Not verified:** all speed claims, and the pass marks themselves; retries against real mail servers; whether mailboxes hide two mails with one `Message-ID`; the React package outside our console.

## 12. Rejected options

| Option | Why |
|---|---|
| A module in the platform on its workflow engine (this issue's first version) | The owner decided otherwise. It can't run anywhere else |
| A module in this repository first, moved out later | The runner-up: less setup. But history would have to be cut out, and `internal/` packages are one import away |
| Embedding Novu | MongoDB, Redis, file storage and several services; tenants outside our wall; roles, audit logs and translations only in its paid version |
| Temporal, or River | Section 4 |
| A shared Go library instead of a service | Only Go hosts could use it, and each would need its tables in its own database |
| The host's own sign-in tokens for the inbox | Every host has another sign-in system |
| One shared payload per event, as Novu has | Breaks D7: people may see different fields |
| Resending unclear mails, always or as a topic's choice | Two mails for one event, against P4 and I7. If a host needs it, that is an amendment, and never for the platform's topics |
| One key per tenant for the platform | `nava-worker` would hold them all |
| Not storing the hash of an erased person | A late handover would bring the person back |

## 13. Open questions

**The issue's questions, answered:** Novu adapter: out (D15). Provider order: section 8. Digests: batching table (section 4). Preferences: the product's own rows (D11). Own provider accounts: installation only in R1 (D14). Repository: D1. Engine: D3. Sign-in: D5, D6. Content: section 6. On-premise: section 8. Move of S73: section 7.

| # | For | Question | Until answered I assume |
|---|---|---|---|
| Q1 to Q3 | Owner | *[left out of this archive: commercial plans; full text on TICK-478]* | |

Q4 (one key or many), Q5 (index and batch row) and Q6 (saving before the final step) were answered in round 1.

## 14. Response — round 1

**Blocking: all eight accepted.**

| Point | What changed |
|---|---|
| **SEC-B1** sending key opens inboxes | Scope `token`, separate from `send`; a table of who holds what (D5, section 7) |
| **SEC-B2** wall stops at the tenant | `app_id` in every tenant row, key and policy; own role and restrictive policy for browsers (D4, 4a) |
| **SEC-B3** lookups and roles not designed | Section 4a; hash-only lookup policies; P7; P1 covers application tables |
| **SEC-B4** erased people come back | The person's row stays as a marker, a table for subjects, per-person refusals, and a delete that waits for sends in progress (section 6) |
| **DB-B1** no place for a digest | A delivery has its own id; P4 reworded (D8) |
| **DB-B2**, **TA-T3** lease | One rule, as the CTO decided (section 5) |
| **DB-B3** scheduler's rights | It only claims, expires and handles lapsed leases; `skipped` follows `claimed` (section 5, 4a) |
| **TA-T5** `resend` | Removed, not only from R1 (D9, section 12) |

**Technical Architect, "Required for rev 1":** 1 → D9. 2 → section 5, contract and table. 3 → section 5, CI-N6. 4 → P7, 4a. 5 → section 9, I9. 6 → section 7.

**Non-blocking**

| Point | Answer |
|---|---|
| SEC-N1 restore | Adopted: `after-restore`, CI-N15; the rest is NR9 |
| SEC-N2 links and text | Adopted: section 8, CI-N14 |
| SEC-N3 proxy, separate ports | Adopted, both: section 7, 4a |
| SEC-N4 token only from the sign-in | Adopted: section 7, CI-N13 |
| SEC-N5 `CONNECT` | Adopted: 4a |
| SEC-N6 token hashes, line breaks | Adopted: D6, CI-N14 |
| SEC-N7 field values | Stays: NR4 needs a new review first |
| SEC, hosted: turns and mail account per application | Recorded as conditions for hosting: D14, section 8 |
| SEC, legal hold | Answered in section 6: a hold blocks deletes, not expiry; NR8 |
| DB-N1 fixed order | Adopted: D8, CI-N5 |
| DB-N2 text in its own table | Adopted: 4a |
| DB-N3 growth, DB-N4 no partitions, DB-N5 small ids | Adopted: 4a. N4 is looked at again if SP-1 part 2 shows that deletes can't keep up |
| DB-N6 missing tenant is an error | Adopted: 4a |
| DB-N7 PostgreSQL versions | Adopted: section 10 |
| DB, shared lock for digests; index set | Adopted: section 4. The index set in the review is the starting point for R1 |
| TA-T2, T4, T6, T7 | Adopted: section 5, section 7 |
| TA, I9 for webhooks | Adopted: section 9 |

**CTO's five decisions:** all in: SP-1 before the scheduler, one test, the four pass marks, the lease rule, no `resend`.
**Licences:** React's `LICENSE` is MIT. PostgreSQL's `COPYRIGHT` is its own permissive licence. Both read on 2026-12-26.

**Checked for this revision** on PostgreSQL 16.10, all roles and policies together, correctness only (script and output attached): a late address and a late handover after an erase store nothing; a new address that waits for a running erase stores nothing; an erase that waits for a running handover cancels its mail (in both, the waiting session was confirmed); a claimed mail can't be ended after an erase; a wrong attempt number and a lapsed lease are refused; a lapsed `committing` becomes `unknown` and isn't claimed again; the scheduler can neither mark a mail as accepted nor read whose it is; a missing tenant is an error; a digest row fits R1's table. **Not checked:** the two reverse orders, subjects and tenants under the same race, the browser role together with these policies (Security checked it separately), and anything about speed.
