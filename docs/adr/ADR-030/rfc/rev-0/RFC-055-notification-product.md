---
type: rfc
id: RFC-055
title: "Notifications as a separate product: one Go service and one PostgreSQL database that any application can call"
status: DRAFT (rev 0, before critique round 1)
date: 2026-12-26
issue: TICK-478
becomes: ADR-030
would_amend: "ADR-022 D9, D13 (offboarding reaches the product); ADR-013 D2, D4 (the inbox in the console); ADR-001 A.3 (new read rights for nava_worker)"
main_read_at: b094b135e
---

# RFC-055: Notifications as a separate product

> **Archive note.** Written and reviewed as **RFC-053**, with ADR-027 as the expected number. The CTO gave those numbers to another issue, so this is **RFC-055** and became **[ADR-030](../../../ADR-030-notification-product.md)**. Where the two differ, ADR-030 wins. Passages about commercial plans were left out here: whole passages are marked, and a few half-sentences were cut without a mark. The full text is on TICK-478. No technical decision was removed. Links and test numbers are unchanged.

**What changes:** sending notifications becomes a product of its own. Any application can hand it a message for a person. It sends the email, shows the message in an inbox on that application's pages, and respects what the person has muted. Our ticket platform is its first customer.
**Why:** the owner wants to use it anywhere. Built inside the ticket platform, that isn't possible.
**What you'll see when it's done:** a small example application, with none of our ticket code, installs the product, sends one message, and its user gets one email and one inbox entry. Later, ticket notifications go the same way.
**Codes used below:**
- **The product** = the notification product; it has no name yet (Q2). **Platform** = our ticket platform. **Host** = any application that uses the product; the platform is one. **S73** = the story that emails customers about their tickets, built in the platform. **R1, R2** = the product's first and second release.
- **Tenant** = one customer of a host, walled off from the others. **Subscriber** = a person who receives notifications. **Topic** = a kind of notification, such as `ticket.updated`. **Channel** = email, in-app and so on. **Delivery** = one message to one person on one channel. **Digest** = several notifications collected into one message.
- **Handover** = the platform giving a notification to the product. **Outbox** = the platform's table of follow-up work, saved together with the change that caused it. **Relay** = the process that sends that work on. **Temporal** = the engine that runs the platform's long processes. **`nava-core`**, **`nava-worker`**, **`nava-portal`** = the platform's API, background and support-page services. **`nava_worker`** = the background service's database role.
- **RLS** (row-level security) = the database refuses rows of other tenants; *forced* means that even the table's owner is refused. **Mask** = the ticket fields that a reader may not see. **SMTP** = the standard way to hand mail to a mail server. **Lease** = a time-limited claim on a piece of work.
- **I1 to I9** = the platform's ground rules in ADR-001. **D*n*** = a decision here; decisions of other documents carry their name. **CI-N*n*** = a test here, **NR*n*** a risk, **Q*n*** a question.

> **Invariants source.** The project description is empty, so that check is **incomplete**. Checked against ADR-001 I1 to I9 (section 9). The product needs its own invariants; I propose P1 to P6 there.

## 1. Summary

- **One Go program and one PostgreSQL database.** No Temporal, Redis, MongoDB or Keycloak. That is all another company has to run.
- **Its own private repository from the first commit.**
- **The host decides who is told and what they may read.** It hands over a separate, already masked text for each person. The product knows nothing of tickets, roles or masks.
- **First release: SMTP email and an in-app inbox.** No paid vendor. Digests come in the second release, on tables that are ready for them.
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
| **D3 · PostgreSQL is the scheduler** | A delivery row has a due time. Workers claim due rows, at most a few per tenant per round. Section 4 compares the options. | A second system to install, secure and back up |
| **D4 · two levels of ownership** | A **host application** owns **tenants**; a tenant owns everything else. Every tenant table has `tenant_id`, forced RLS, and keys that include `tenant_id`. The API first sets the application from its key, finds the tenant row under RLS, and only then sets the tenant. Only the scheduler and purge roles see across tenants, and only ids, times and states. | One host reading another's tenants. One tenant reading another's inbox |
| **D5 · servers sign in with a key** | `Authorization: Bearer <key>`, 256 random bits, stored as a hash, two valid at once for rotation. A key has scopes: `send`, `manage`, `erase`. | A sign-in server as a requirement |
| **D6 · browsers get a short token** | The host's server asks for a token for one subscriber and passes it to its own page. It lasts 10 minutes, opens only that person's inbox and preferences, and is a row in the database, so erasing or disabling the subscriber ends it at once. | A browser holding a server key. A link that works for ever: Novu has deprecated its signed subscriber id, which never expired, in favour of tokens |
| **D7 · each person's text is handed over separately** | An event has a topic and a list of recipients, **and the data sits in each recipient's entry**. There is no place for shared data, not even as an option. | One person's hidden field reaching another through a shared payload |
| **D8 · once per event, person and channel** | `UNIQUE (tenant_id, event_id, subscriber_id)`, and one delivery per channel. **A repeated handover may name other people**, because rights can change between two tries: known people are left as they are, new ones are added, and the answer says which. It is never an error. | A retry that sends twice, or that gets stuck |
| **D9 · an unclear send isn't repeated** | Section 5. A mail whose outcome is unknown is marked `unknown`, counted and not sent again. A topic may choose `resend` instead. | Two mails for one event (I7) |
| **D10 · a topic has a short plan, not a workflow** | A closed list: which channels, a delay, "only if still unread", and in R2 a digest window. No branches, no scripts, no builder. | A second workflow engine beside the host's own |
| **D11 · preferences and templates are the product's own rows** | People mute a topic or a channel. A topic can be marked `required`, which can't be muted. Checked when sending, not at handover. Templates are published as numbered versions with a text per language (exact language, then its base, then the default); the current version is used at sending. They only insert values: no code, no expressions. | A muted person still getting a delayed mail. Customer code running in our service |
| **D12 · what is stored, and for how long** | Section 6. | Content that outlives the person or the customer |
| **D13 · provider answers come to the product** | R1 has none: SMTP tells us only that the mail server accepted the mail, so the state is called `accepted`, **never `delivered`**. The first provider with callbacks brings a signed address per tenant in the product. | A promise that SMTP can't keep |
| **D14 · provider passwords** | R1: one SMTP account per installation, read from a file, never through the API. A tenant's own account comes when a host asks, with encrypted storage designed as in ADR-023. | Customer passwords in clear text |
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
**Look again if** a topic's plan ever needs branches, or one database can't keep up.

### What a digest costs (issue question 3)

Take *P* people who each get *E* events in one window.

| | Batching table (chosen) | One Temporal workflow per person |
|---|---|---|
| Content rows | P × E | P × E as well: content may not go into Temporal's history |
| Per event | One insert, one update of the open batch row, in one transaction | One outbox row, one relay dispatch, one signal and a workflow task |
| Waiting | P rows with a due time in an index | P open workflows with timers |
| At the end | P claims, each reading E rows | P activities, each reading E rows |

The table does strictly less work per event, and nothing runs while a digest waits. **The scheduled workflow from the issue isn't needed:** the scheduler that sends delayed mail also closes digests.

**The weak spot:** events for the *same* person, topic and key queue for one row lock. That hurts only if one person gets many events per second, where a digest is most wanted. **Unverified:** throughput, the size of the due index, and the lock wait. This needs a `Design spike` with a CPU slot before R2. A bad result could change the batch table (insert only, count at closing), but not R1.

**Checked** on PostgreSQL 16.10 with two sessions (attached): an event added while a digest closes lands in that digest or in a new open one, never in neither. This is a check of correctness, not of speed.

## 5. Sending once

SMTP has no way to recognise a repeat. If the connection breaks after we end the message but before the server answers, nobody knows whether it was accepted.

```mermaid
stateDiagram-v2
  [*] --> waiting
  waiting --> skipped: muted, or already read
  waiting --> claimed: due, lease taken
  claimed --> waiting: failed before the final step, back-off
  claimed --> committing: saved just before the final step
  committing --> accepted: server said yes
  committing --> waiting: server said not now
  committing --> failed: server said no
  committing --> unknown: no answer, or worker died
  waiting --> expired: older than the topic allows
  accepted --> [*]
```

- **The adapter saves `committing` just before it ends the message.** A crash before that is safe to retry. Only a crash or a lost answer after it is `unknown`. So the unclear moment is one server reply, not the whole send.
- **The wait for that last reply is 10 minutes,** as RFC 5321 §4.5.3.2.6 asks. A shorter one creates unclear sends; today's platform code allows 20 s for everything.
- **The lease carries a counter.** A worker whose lease was taken over can't change the row, as in `internal/relay`.
- **Every adapter answers with one of four words:** `accepted`, `retry`, `refused`, `unknown`. The conformance suite forces each of them.
- **A mail outage** means retries with growing gaps until the topic's expiry, 24 hours by default. The inbox entry isn't affected.

## 6. Content: what is stored, and how it goes away

| Data | Kept | Then |
|---|---|---|
| Subscriber: the host's id, address, language, time zone | Until the host deletes the person | Deleted |
| Text of an inbox entry | 30 days; a host can set 1 to 90 | Deleted |
| Data of an email-only notification | 7 days after its last delivery ended | Emptied |
| Event id, person, channel, state, times | 90 days, so that repeats are recognised | Deleted |
| Addresses, subjects or texts in logs, metrics and errors | Never | |

- An event says when it happened. One older than 30 days is refused, so a repeat never arrives after its row was deleted.
- **Three deletes,** each safe to repeat: a **subject** (such as one ticket: cancels what is waiting and removes inbox entries), a **subscriber**, and a **tenant**. The first two finish in one transaction for one person or subject up to a limit; beyond that, and for a tenant, the answer is 202 and a status to ask for. The status counts the rows left.
- **A deleted tenant's id is never used again.** A late handover gets `410 tenant_deleted`, so it can't bring the tenant back.
- **A mail that was sent can't be recalled.** That is why the platform puts no ticket content in it (section 7).

| Platform process | What it must do |
|---|---|
| Erasing a person | Also delete the subscriber, and keep trying until the answer is 0 rows left |
| **Offboarding (ADR-022)** | New step after D9 step 2, when no run is left that could hand over: delete the tenant in the product. D13 also requires "0 rows left" from the product. The backup period of D13 covers the product's database too |
| Suspending a tenant | Suspend it in the product: nothing is sent, tokens are refused, and waiting mail expires as usual |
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
- **The product's address and key are settings of the installation,** with the key in a file, mounted into `nava-worker` for sending and `nava-core` for tokens. Two keys with different scopes.
- **Templates edited by a tenant admin** are saved and audited in the platform in one transaction (CR-AUDIT-1), then copied to the product through the outbox. The platform's copy is the original. So the audit log is complete, and an empty product can be filled again.
- **The inbox in the console** needs an amendment to ADR-013: D2 allows calls only through `@nava/sdk`. I propose that the platform's proxy serves the product under its own origin, so that D4's content policy stays as it is.
- **ADR-019's next side effect, `notify`** (D-19-6), uses this handover.

### S73: three choices now, one move later

S73 doesn't wait. These are requests to task P17-20, all inside code it writes anyway:

| # | In S73 | Why |
|---|---|---|
| 1 | One interface, `Notify(event id, topic, person, number, link)`, with direct mail behind it | The move replaces what is behind it |
| 2 | One row per event and person saved before sending, with D9's rule. `Message` gets a stable id, used as `Message-ID`; today `render` makes a new one for each try | "Arrives once" also holds after a crash |
| 3 | The outbox row's `kind_version` is 1, for "sent by the platform" | See below |

**Cost of the move:** one adapter, three topics with their texts, and the subscriber list. S73's mail text and one table are thrown away; its event, recipient choice and rights stay.

**The switch can't send twice.** The path is fixed when the row is written: version 1 means direct mail, version 2 means the product. After the switch new rows get 2, and the worker finishes the 1s the old way. A check of a setting at sending time would be wrong: a retry across the switch could go out both ways.

**Taken from the platform:** about 170 lines of `internal/mail/smtp`, copied and extended (`committing`, four answers). From `internal/outbox` and `internal/relay`, ideas only. Both have the same owner, so copying needs no licence.

## 8. The product's API, releases and install

| Operation (`/v1`) | Key scope | Purpose |
|---|---|---|
| `PUT`, `GET`, `DELETE /tenants/{t}` | `manage`; `erase` | Create, suspend, delete, status of a delete |
| `PUT`, `DELETE /tenants/{t}/subscribers/{s}` | `send`; `erase` | Address, language, zone, with a version so that an older update can't win |
| `POST /tenants/{t}/events` | `send` | Hand over; at most 100 people per call, 16 KiB each; longer lists repeat the event id |
| `GET /tenants/{t}/events/{e}` | `send` | State per person and channel |
| `DELETE /tenants/{t}/subjects/{ref}` | `erase` | Recall |
| `PUT /topics/{key}`, `PUT /tenants/{t}/topics/{key}/template` | `manage` | Plan, template |
| `POST /tenants/{t}/subscribers/{s}/tokens` | `send` | Browser token |
| `GET /inbox`, `POST /inbox/{id}:read`, `POST /inbox:read-all`, `GET`, `PUT /inbox/preferences` | Browser token | The person's own only; tenant and person come from the token |

- **Inbox component:** a React package. It takes an address and a function that returns a token. It asks for new entries every 30 s while the page is visible; live updates wait until someone needs them.
- **Versions:** semantic versions for the product. `/v1` only grows. Image, OpenAPI file and React package are released together. An upgrade runs `migrate`, then the new image; one version back keeps working during the change.
- **Added to the platform's on-premise package:** one image, one database with five roles, two key files, one proxy route. No new kind of server.
- **Rules for Novu as a reference:** the issue's six rules go into every provider task.

*[left out of this archive: commercial plans; full text on TICK-478]*

### Licences and Novu

**Licences.** CI allows only MIT, BSD, Apache-2.0 and ISC, and fails on anything else until a person approves it. It writes `THIRD_PARTY_NOTICES` for each release. The planned direct dependencies, from the licence files of the versions the platform uses:

| Part | Dependencies | Licence |
|---|---|---|
| Service | `pgx`, `goose`, `kin-openapi` | MIT |
| | `google/uuid`, `golang.org/x/text`, `golang.org/x/time` | BSD 3-clause |
| | `oapi-codegen` runtime and middleware, `otelpgx`, OpenTelemetry, Prometheus client | Apache-2.0 |
| **Inbox component** | **None at run time.** React is the host's own copy (peer dependency) | MIT |
| Database | PostgreSQL, installed by whoever runs the product | PostgreSQL licence |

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
| Delay and "email only if still unread" | **Digest: R2**, after its spike |
| State per delivery, the three deletes, retention | One-click unsubscribe: with the first optional mail that goes to a large list |
| **Example host in Node, run by CI** as the second customer | Tenant's own mail account: a host asks |

**Channels after that, in order:**

| Order | Channel | Trigger | Paid vendor? |
|---|---|---|---|
| 1 | Signed webhook to the host | A host wants its own channel, or states without asking | No |
| 2 | Slack and Teams, by incoming webhook | A customer asks | No |
| 3 | Mail service with an API, such as SES or SendGrid | Someone needs `delivered` and `bounced` | **Yes, owner decides** |
| 4 | Browser and mobile push | A host has a mobile app or asks for browser push | Unverified |
| 5 | SMS, such as Twilio | A contract needs it | **Yes, per message, owner decides** |

No vendor is needed for R1 or R2, so I haven't collected prices.

**Suggested order of work:** (1) repository, database, sign-in, tenant wall and its test suite; (2) events, scheduler, SMTP; (3) inbox and preferences; (4) deletes, example host, first release; then, in the platform, (5) the move of S73 and the inbox. The Technical Lead decides and sizes it. **Epic 19 becomes step 5 only.**

## 9. Invariants

| Platform | Effect |
|---|---|
| I1 tenant wall | Holds. No platform table is shared. The product has its own wall |
| I2 tenant source | Holds: the outbox row at handover, the signed-in user for a token |
| I3 least rights | `nava_worker` gets the columns it needs to address people. Security reviews the grant, in S73 |
| I4, I5 | Rights are checked in the platform before handover. No field values at first |
| I6 | Holds: ids only in Temporal; the text is built inside the activity |
| I7 | Holds, with the unclear sends of section 5 (NR2) |
| I8 | Holds: reached only through its API; templates can't run code |
| I9 | Holds: the product never calls back, so it can't start a loop |

**The product's own, proposed:** **P1** every tenant row under forced RLS. **P2** the tenant comes from the key's application and its own tenant row, or from the browser token. **P3** no shared content between recipients. **P4** one send per event, person and channel. **P5** secrets, addresses and texts never in logs. **P6** no knowledge of any host.

## 10. Tests that prove it

| # | Test | Catches |
|---|---|---|
| CI-N1 | Build, install and pass everything in an empty environment, with the example host only | A hidden dependency on the platform |
| CI-N2 | Import, word and licence checks of D1 and section 8, each with a fixture that must fail; the inbox package has no run-time dependency | Platform terms, or a licence that isn't on the list, creeping in |
| CI-N3 | For every table and route: application A against B's tenant, and tenant A against B. The same answer as for an unknown id. An unlisted table fails the suite | A gap in the wall |
| CI-N4 | A browser token of person A: B's inbox, any server route, after 10 minutes, after A was deleted | Reading someone else's inbox |
| CI-N5 | The same event twice, at once, and with one person more: one mail each, the new person added | Doubles, stuck retries |
| CI-N6 | Kill the worker before and after `committing`; mail server silent after the final step | A lost or doubled mail |
| CI-N7 | Mail server down for an hour: one mail afterwards. Over the expiry: none | An outage losing or flooding |
| CI-N8 | Mute between handover and sending: nothing is sent. `required` still is | Late checks |
| CI-N9 | One tenant with 10,000 waiting mails doesn't stop another tenant's one mail (order only, no timing) | A noisy neighbour |
| CI-N10 | Marker text and address appear in no log, metric or error | Leaks |
| CI-N11 | Each delete twice; a late handover gets 410; a scan finds 0 rows | Data left behind |
| CI-N12 | R2: section 4's two-session check, as a test | An event lost when a digest closes |
| CI-N13 | Platform: a person without access is never handed over; the number is the only ticket data; a retry across the S73 switch sends once | Leaks and doubles at the seam |

**API scenarios:** every operation with each documented status; 401 without a key; 403 for a missing scope; 404 for another application's tenant; invalid input writes nothing; a repeat writes once. `POST …/events` also: 410 deleted tenant, 409 suspended tenant, 422 unknown topic, too old, too many people or too large.

## 11. Risks

| # | Risk | Owner | Look again when |
|---|---|---|---|
| NR1 | The platform's `send` key can address every one of its tenants. A stolen key could send false notices and create inbox tokens. `nava-worker` could already read every tenant (ADR-001 R8), but this is a second key with wide reach | Security & Multi-Tenancy Reviewer | Before the move; keys per tenant are the alternative |
| NR2 | An `unknown` mail may never have arrived. It is counted, and the inbox entry is there. **Customers on the support page have email only,** so they could miss one | Solution Architect | More than 1 in 10,000 mails |
| NR3 | A second product to run, patch and release | Technical Lead | No second host a year after R1 |
| NR4 | Ticket numbers and links sit in a second database for up to 90 days | Security & Multi-Tenancy Reviewer | Field values are requested |
| NR5 | A leaver keeps the inbox for up to 10 minutes, unless the platform also disables the subscriber | Solution Architect | A customer needs less |
| NR6 | We write our own scheduler | Technical Architect | The R2 spike misses its target |
| NR7 | *[left out of this archive: commercial plans; full text on TICK-478]* | Owner | |

**Not verified:** all speed and size claims; retries against real mail servers; whether mailboxes hide two mails with one `Message-ID`; the React package outside our console.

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
| Always resend unclear mails | Two mails for one event. A topic can choose it |

## 13. Open questions

**The issue's questions, answered:** Novu adapter: out (D15). Provider order: section 8. Digests: batching table (section 4). Preferences: the product's own rows (D11). Own provider accounts: installation only in R1 (D14). Repository: D1. Engine: D3. Sign-in: D5, D6. Content: section 6. On-premise: section 8. Move of S73: section 7.

| # | For | Question | Until answered I assume |
|---|---|---|---|
| Q1 to Q3 | Owner | *[left out of this archive: commercial plans; full text on TICK-478]* | |
| Q4 | Security & Multi-Tenancy Reviewer | One wide key or one per tenant (NR1)? Is a link and a number the right limit? | One, with separate scopes |
| Q5 | Postgres & Data Modeling Specialist | Is one row per delivery with a partial index on the due time right, and does the batch row need to be insert only? | As written |
| Q6 | Technical Architect | Can `committing` be saved between the last data and the final step in Go's `net/smtp`? In Go's source, `Close` on the writer from `Data()` ends the message and waits for the answer, so the save goes just before it | Yes |
