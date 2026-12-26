---
type: adr
id: ADR-030
title: "Notifications are a separate product: one Go service and one PostgreSQL database that any application can call"
status: PROPOSED
date: 2026-12-26
issue: TICK-478
rfc: RFC-055 rev 1 (docs/adr/ADR-030/rfc/RFC-055-notification-product.md; rev 0 in rfc/rev-0/; reviewed under the number RFC-053)
supersedes: none
amends: "ADR-022 D8, D9, D12, D13, D14 and the restore runbook, through ADR-022-A2 (same PR). Needed later, not in this PR: ADR-013 D2 (the console calls the product's inbox), before the platform shows the inbox"
deciders: "vknavaladi (a separate product, usable anywhere; no GitHub pipelines, tests in InstaBox only); Solution Architect (author); Technical Architect, Security & Multi-Tenancy Reviewer, Postgres & Data Modeling Specialist (each round 1 CHANGES, re-check APPROVE); CTO (SP-1 before the scheduler, the lease rule, 5xx only from MAIL onwards, the merge rule)"
---

# ADR-030: notifications are a separate product

**Status: PROPOSED.** The verdict is on hold for one requirement added on 2026-12-26: how secret content in messages is protected. It isn't in this text yet, and Security reviews it. All three reviewers approved RFC-055 rev 1. Security and Postgres then reviewed this text, and their wording is included. No tie-break is open. Nothing is built yet.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9 instead: all hold.

## In plain words

- **What changes:** sending notifications becomes a product of its own. Any application can hand it a message for a person. It sends the email, shows the message in an inbox on that application's pages, and respects what the person has muted. Our ticket platform is its first customer.
- **Why:** the owner wants to use it anywhere. Built inside the ticket platform, that isn't possible.
- **What you'll see when it's done:** a small example application, with none of our ticket code, installs the product and sends one message. Its user gets one email and one inbox entry. Later, ticket notifications go the same way.
- **Codes used below:**
  - **The product** = the notification product, which has no name yet. **Platform** = our ticket platform. **Host** = any application that uses the product. **Tenant** = one customer of a host. **Topic** = a kind of notification, such as `ticket.updated`. **Channel** = email or inbox. **Delivery** = one message to one person on one channel. **Digest** = several notifications in one message. **Event** = one thing that happened in the host; it becomes one **notification** for each person who is told. **Handover** = a host giving an event and its people to the product. **Subscriber** = such a person, as the product stores them. **Disabled** = a person or tenant switched off by the host, which can be undone; **erased** can't. **Subject** = the thing a notification is about, such as one ticket. **Recall** = the host deletes everything about one subject. **Novu** = an existing open-source notification product, which we used as a reference.
  - **R1, R2** = the product's first and second release. **S73** = the platform story that emails customers about their tickets (tasks TICK-1734 to TICK-1736).
  - **RLS** = the database refuses rows of other tenants; *forced* = even the table's owner is refused. **SMTP** = the standard way to hand mail to a mail server; `MAIL` is the command that starts one message. **Lease** = a time-limited claim on a piece of work. **Attempt** = a counter that rises with every claim. **Key** = a secret text with which a host's server signs in. **Scope** = what a key may do. **p95** = 95 of 100 are at least this fast.
  - **D*n*** = a decision here, numbered as in the RFC. **P*n*** = a ground rule of the product. **NR*n*** = a risk. **SP-1** = the speed test. **CI-N*n*** = a test in RFC-055 section 10; the name stays, but these tests run in InstaBox. **InstaBox** = a service that lends a fresh machine in the cloud for a test run (instabox.sh). **I1–I9** = the platform's ground rules in ADR-001. **Outbox** = the platform's table of follow-up work, saved together with the change that caused it. **`nava-worker`** and **`nava-core`** = the platform's background and API services. **`nava-offboard`** = its command that deletes a departed customer. **Competitive Gate** = the check of each decision against our product goals ([ADR-008](ADR-008-competitive-gate.md)).

**What is normative.** This file, plus these parts of [RFC-055](ADR-030/rfc/RFC-055-notification-product.md): 4a (roles), 5 (sending), 6 (content), 7 (the platform's side), 8 (API, releases) and 10 (tests). Where they differ, this file wins.

## Decision

| # | Decision |
|---|---|
| **D1 · own repository** | The private repository `github.com/Navaladi2019/NotificationSystem`, with its own Go module and releases. **It has no workflow files; all tests, unit tests included, run in InstaBox only.** The rules are in "Tests and merging" below. No shared package in either direction. The checks fail on platform code, platform words, and any licence outside MIT, BSD, Apache-2.0 and ISC until a person approves it. No Novu name, logo or text except in licence notices, and nothing from Novu's `enterprise` folder. |
| **D2 · one program, one database** | One image with `serve`, `work` and `migrate`. PostgreSQL 16 or later. No Temporal, Redis, MongoDB or Keycloak. |
| **D3 · PostgreSQL is the scheduler** | A delivery row has a due time. Workers claim due rows, a few per tenant per round, by the database's clock. **Whenever `lease_until` is set, `due_at` is set to the same time**, so one index finds due work and lapsed leases. SP-1 can reopen this decision. |
| **D4 · two levels of ownership** | A host application owns tenants; a tenant owns the rest. Every tenant row carries `app_id` and `tenant_id` in its keys, foreign keys and policy, under forced RLS. Six narrow roles (RFC section 4a). The browser role sees one person's rows. A missing application or tenant is an error. |
| **D5 · servers use a key** | Stored as a hash; two valid at once, revoked at once. Scopes `send`, `token`, `manage`, `template`, `erase`, `tenant_delete`. `send` can't create browser tokens; `token` can do nothing else. |
| **D6 · browsers use a 10-minute token** | For one person, stored as a hash, never in a URL. It ends at once when the person is erased or disabled. |
| **D7 · no shared content** | Each recipient's data is handed over in their own entry. The host has already applied their rights. |
| **D8 · once per event, person and channel** | Unique on event and person, then on notification and channel. A delivery has its own id, so R2's digests change no key. A repeated handover adds only new people. |
| **D9 · an unclear send is never repeated** | No setting changes that. The rule and the outcomes are below. |
| **D10 · short plans** | Channels, a delay, "only if still unread", and in R2 a digest. No branches, scripts or builder. |
| **D11 · preferences and templates** | Rows of the product, checked at sending. A `required` topic can't be muted. Templates only insert values. |
| **D12 · content and deletes** | Retention as in RFC section 6. The delete rules are below. |
| **D13 · `accepted`, never `delivered`** | SMTP says only that the mail server took the mail. |
| **D14 · one mail account per installation in R1** | Read from a file, never through the API. |
| **D15 · no Novu adapter** | A host that runs Novu doesn't need this product. |

### Tests and merging (D1)

- **One command** in the repository runs every check: lint, licences, platform and Novu words, unit tests, isolation, the CI-N tests and the example host, on PostgreSQL 16 and the newest supported version. It doesn't depend on InstaBox, so the test tool can be changed later.
- **Merge rule.** The PR records the commit, the command and the result of an InstaBox run on its latest commit. The reviewer checks that the commit matches. **No run, or a run on an older commit, means no merge.**
- **Test boxes hold made-up data only,** never real customer data or production keys.
- This holds for the product only. The platform keeps its GitHub checks, and tests of the platform's side, such as CI-N13, run there.

### Sending (D9)

Directly before the step that can't be undone, the worker runs this. **If it changes 0 rows or fails, the worker closes the connection without ending the message,** and the mail server discards it. After 0 rows the worker doesn't own the delivery any more and writes nothing else to it. A delivery that was cancelled ends as `cancelled`, never as `waiting`.

```sql
UPDATE delivery SET state = 'committing',
  lease_until = clock_timestamp() + interval '11 minutes', due_at = clock_timestamp() + interval '11 minutes'
WHERE app_id = $1 AND tenant_id = $2 AND id = $3
  AND state = 'claimed' AND attempt = $4 AND lease_until > clock_timestamp() AND cancelled_at IS NULL
```

| What happened | Outcome | Next state |
|---|---|---|
| Network or TLS error, any 4xx, or the statement above failed | `retry` | `waiting`, with a growing gap |
| **5xx before `MAIL`: greeting, `EHLO`, `STARTTLS`, sign-in** | **`retry`** | **`waiting`, with a growing gap, and an alert** |
| 5xx from `MAIL` onwards, the answer to the finished message included | `refused` | `failed` |
| 2xx to the finished message | `accepted` | `accepted` |
| No answer after the message was ended, or the lease ran out in `committing` (the worker died) | `unknown` | `unknown`, counted, never sent again |

**The second row replaces RFC section 5** ("5xx at any step is final"). An error before `MAIL` is about the connection or the account, not about this mail. If it were final, one wrong password would drop every waiting mail. Retries stop at the topic's expiry, 24 hours by default.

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
- **P5** No secret, address or text in logs. **P6** No knowledge of any host.
- **P7** No running role is a superuser, has `BYPASSRLS`, owns an object or is a member of a role. No `SECURITY DEFINER` function. All grants come from one file.

## SP-1: one speed test before the scheduler is built

Label `Design spike`. It blocks the scheduler story, not this ADR. It runs in InstaBox and **needs the owner's go-ahead**: a box with 4 CPUs and 8 GB, at most 2 hours, PostgreSQL 16, with the real roles and policies. **The report states the size of the box,** because the marks depend on it.

- **Order:** the 1,000-tenant cases run first, because they decide D3. Then 10,000 tenants, then the inbox and deletes, then digests (R2 only).
- **Data:** 9 million finished and 1 million waiting deliveries, half of them in one tenant.
- **One poll means the whole round:** claiming, expiry and lapsed leases.
- **Noisy tenant:** 1,000 tenants, one with 1 million mails waiting. The other 999 start with none; their mails **arrive during the run**, 20 a second in total. 4 workers, each sending up to 10 mails at once, against a mail server that answers in 50 ms.
- **Compared:** the due index, and a small table with each tenant's next due time.

| Mark (a proposal until measured) | Limit | Can reopen D3? |
|---|---|---|
| One poll, at 1,000 **and** at 10,000 tenants | p95 at most 50 ms | Yes |
| Claimed and finished, 4 workers, without the mail server, at 1,000 **and** at 10,000 tenants | at least 100 mails a second | Yes |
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

All under `/v1`. **For every operation:** 401 without a key or token; 403 for a missing scope; 404 for another application's tenant, the same answer as for an unknown id; invalid input is 422 and writes nothing; a repeat writes once. Every scope is tried against every operation (CI-N4).

| Operation | Further scenarios |
|---|---|
| `PUT`, `GET /tenants/{t}` | Create, suspend and resume 200; 410 when deleted |
| `DELETE /tenants/{t}`, `GET /deletions/{id}` | 202, then "finished, 0 left"; a repeat returns the same deletion; `tenant_delete` only; at the same moment as a handover, in both orders |
| `PUT`, `DELETE /tenants/{t}/subscribers/{s}` | An older version changes nothing; 410 when the tenant is deleted, also at the same moment; after an erase the answer is `erased` and nothing is stored; the delete removes everything on the list above |
| `POST /tenants/{t}/events` | 202 with an answer per person (`created`, `exists`, `erased`, `recalled`, `unknown_person`); 409 suspended; 410 deleted; 422 unknown topic, older than 30 days, over 100 people or 16 KiB each |
| `GET /tenants/{t}/events/{e}` | State per person and channel; no address, no text |
| `DELETE /tenants/{t}/subjects/{ref}` | 202; a later handover gets `recalled`; both orders |
| `PUT /topics/{key}`, `PUT /tenants/{t}/topics/{key}/template` | A new version; 422 for an unknown channel or a template that does more than insert values |
| `POST /tenants/{t}/subscribers/{s}/tokens` | 201; `token` scope only; refused for an erased or disabled person |
| `GET /inbox`, `POST /inbox/{id}:read`, `POST /inbox:read-all`, `GET`, `PUT /inbox/preferences` | Own rows only, also without the `WHERE`; another person's entry 404; 401 after 10 minutes, an erase or a disable; muting a `required` topic 422 |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| NR1 | A stolen `send` key can send false notices to every tenant of the platform and change addresses. It can't open inboxes. Limited by a cap per application, a log line per change, and revocation | Security & Multi-Tenancy Reviewer | A host that runs one process per tenant |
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
| GitHub pipelines for the product (RFC rev 1) | The owner decided against them |
| 5xx final at any step (RFC rev 1) | One wrong password would drop all waiting mail |

**Dissent:** none open. The Technical Architect wanted the speed test before R2, the Postgres specialist before the scheduler is built. The CTO decided for the second.

## Competitive Gate (ADR-008)

**Result:** PASS
1. **Axis moved:** none.
2. **Pain points:** avoids none in the register. Risks repeating none.
3. **Measured by:** not applicable, no claim is made. SP-1 checks the design against its own marks.
4. **Parity:** I1–I9 unchanged.
