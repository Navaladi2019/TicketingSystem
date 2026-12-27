---
type: adr-amendment
id: ADR-017-A1
title: "Amendment A1 to ADR-017: named managers at a customer company can read the tickets their colleagues raise; the ticket stores the company, and managers only read"
status: PROPOSED
date: 2026-12-27
issue: TICK-1877
rfc: RFC-059 rev 1 (docs/adr/ADR-017/A1/rfc/RFC-059-customer-company-ticket-sharing.md; rev 0 in rfc/rev-0/)
supersedes: none
amends: "[[ADR-017-outside-users]] D8 (floor), D13 (customer company), D14 (settings); [[ADR-017-E1-product-review-fixes]] E1-6 (adding a comment), E1-7 (names)"
evidence: "docs/adr/ADR-017/A1/spikes/ (lock order, PostgreSQL 16.10); docs/adr/ADR-017/A1/critique/"
deciders: "Solution Architect (author); Technical Architect, Security & Multi-Tenancy Reviewer and Postgres & Data Modeling Specialist (round 1 CHANGES, re-check APPROVE)"
---

# ADR-017 amendment A1: people at one customer company see each other's tickets

**Status: PROPOSED, 2026-12-27.** All three reviewers approved RFC-059 rev 1. It can't be accepted until the owner has answered [three questions](#waiting-for-the-owner). Nothing is built.

> **Invariants source.** The project description is empty, so the check against the project is **incomplete**. Checked against [[ADR-001-platform-blueprint]] §1, I1 to I9: all hold. Between two companies of one tenant the wall is the floor (D8), not the database's row-level security, as it already is between two customers.

## In plain words

- **What changes:** an organisation can let named managers at a customer company read the support tickets their colleagues raise. They can read, but not reply.
- **Why:** a business customer often has several people raising tickets and one person who must follow them all. Today each person sees only their own.
- **What you'll see when it's done:** an administrator switches sharing on for the customer Acme and marks Ana as its manager. Bob at Acme sees a notice that Acme's managers can read what he raises. He raises a ticket, and Ana can open it but not change it. If the mark is taken away, she can't open it from her next click on.
- **Codes used below:** *Tenant* = an organisation that uses our product. *Customer company* = a tenant's record of one company it serves. *Requester* = the person a ticket belongs to. *Manager* = a person marked to read their company's tickets. *Floor* = the condition no access rule can widen; today "I am the requester". *Arm* = one of the alternatives in the floor. *Stamp* = the company saved on a ticket, `records.shared_customer_id`. *Pause* = sharing for one company is off while a correction is cleaned up. `K` = the company the caller manages, or nothing. *Move* = giving a person another company, or none. *Guest* = someone who gave no email. *Outbox* = the table that books follow-up work. `nava_app`, `nava_worker` = the database roles of our API and of our worker. `plan()`, `oneBranch`, `isFloor` = parts of the code that turns access rules into a query. D*n* = [[ADR-017-outside-users]]; E1-*n* = [[ADR-017-E1-product-review-fixes]]; E5 = [[ADR-017-E5-current-mail-domain]]; **A1-*n*** = a decision here, the same number as N*n* in the proposal, [RFC-059](ADR-017/A1/rfc/RFC-059-customer-company-ticket-sharing.md). CI-C*n* = its tests; CI-1 = the build's check of every table's isolation. RR*n* = accepted risks.

**What is normative.** This file, plus RFC-059 §2 (the floor and every place it is enforced), §4 (events), §6 (tables, triggers, API), §7 (the spike) and §11 (tests). Where they differ, this file wins.

## Decision

**The floor for reading gets a second arm.** For a customer who manages `K`, on a ticket type marked for sharing:

```
(requester_id = me OR shared_customer_id = K) AND (P1′ OR P2′ …)
```

`P1, P2 …` are the tenant's rules that grant reading. `P′` is `P` with every test on `requester_id` answered as if the requester were me, then folded to true or false. So **a manager can read a company ticket exactly when the tenant's rules would let them read it if it were their own.** `P′` is built on a copy. Writing, changing state, commenting, guests and customers with no `K` keep today's floor.

> **Why a tenant's rule can't widen it:** each arm sits outside the OR of the rules, as its own unit that is never split (`isFloor`), and `oneBranch` never merges two arms. A rule can only remove tickets.

| # | Decision |
|---|---|
| **A1-1 · Read only** | The company arm exists for reading. **`AddComment` gets a new check: an outside user must be the requester, else 403.** Today anyone who can read a ticket can comment on it. Never `internal`. |
| **A1-2 · Where `K` comes from** | The session check sets `K` and the types shared now, on every request, only if all conditions below hold. Code that forgets it shows less. |
| **A1-3 · The stamp** | Set to the requester's company only when the requester raises the ticket themselves and the tenant, type and company switches are on. Never for guests, nor for tickets staff raise for a customer. **Tickets raised before sharing are never shared.** |
| **A1-4 · Only ever cleared** | Nobody can set or change a stamp later. The write code clears it when the requester changes to someone outside that company. Two database triggers back this up. |
| **A1-5 · Managers** | New table `external_customer_manager`. A foreign key makes the database refuse a manager of a company the person isn't in. |
| **A1-6 · Who names them** | The tenant's administrator only, for a person who is active and signs in through the company's connection or with an address at its domain. |
| **A1-7 · What they see** | The requester's field list, for types marked `company_shared`. |
| **A1-8 · Names** | A colleague's name, or address if there is none, only while they are in the same company. Otherwise "Another person". No ids. |
| **A1-9 · People are told** | The form says who can read the ticket. On a ticket, the notice follows the stamp. Not a setting. |
| **A1-10 · Switches** | Tenant, ticket type and company, all off by default. |
| **A1-11 · Audit** | Every switch, mark and move writes one entry. Reads aren't logged, as today. |
| **A1-12 · Sharing one ticket with a person** | Later. |
| **A1-13 · One company per person** | Unique key on `external_identity (tenant_id, principal_id)`. Linking two sign-ins (phase 2) must settle this first. |
| **A1-14 · Unsharing** | A move or a removed domain unshares the person's tickets by default; the administrator may keep them shared. Staff can unshare one ticket. |

**`K` is set only if** the tenant's and the company's sharing are on and the company is enabled; the person is marked for this company; no unsharing is in progress for it; and they signed in through the company's own connection, **or** with an emailed code less than 24 hours ago at a domain the company has now. **Someone invited at a private address can't be a manager.**

### The pause

Clearing many stamps takes several batches. So the move, one row per person in the new table `external_unshare` and an outbox message are saved in one commit, and **from that commit `K` is empty for every manager of that company.** The worker clears the stamps, one audit entry each, and then removes the row.

1. **A job deletes only the row of the person it has finished.** Sharing resumes when the company has no rows left.
2. **The final check covers every ticket type,** including ones not shared now. Otherwise, a type switched off during the cleanup could show those tickets when it is switched on again.
3. **The final check and the delete run in their own transaction, after the last batch commits.** The transaction takes the lock first, then checks in a new statement. Otherwise the check could miss a ticket committed while it waited for the lock.

`external_unshare` has `FORCE` row-level security.

### The lock

A new lock per tenant, separate from `external_access`. A stamped create, and a requester change on a stamped ticket, take it shared. A move, a domain removal and the final check above ("step 4") take it alone.

1. The move and the domain removal take the new lock **before** `external_access`, as their first lock.
2. Step 4 runs in its own transaction and changes no ticket. The last batch commits before it.
3. The write code takes the lock in one statement and reads the company in the next. The trigger function stays `VOLATILE`.

```mermaid
sequenceDiagram
  participant A as Administrator
  participant C as nava-core
  participant W as Worker
  participant M as Acme's manager
  A->>C: Bob belongs to Globex, unshare
  C->>C: new lock, then external_access
  C->>C: one commit: new company, unshare row, outbox message
  M->>C: next request
  C-->>M: own tickets only
  W->>W: clear Bob's Acme stamps in batches
  W->>W: own transaction: lock, check every type, delete Bob's row
  M->>C: next request
  C-->>M: Acme's tickets again, without Bob's
```

### The database check

| When | Rule |
|---|---|
| Insert with a stamp | Refused unless `created_by = requester_id` and that person's company is the stamp |
| Update that sets or changes a stamp | Refused |
| Requester changed, stamp still there | Stamp emptied unless the new requester's company is the stamp |

**An empty value is a failure.** `IF NOT (created_by = requester_id)` doesn't run when the requester is empty, so the check uses `IS DISTINCT FROM`.

## Consequences

**Order of work**

| Step | Must be done before |
|---|---|
| **The `Design spike`** (RFC-059 §7). It can change an index or the list API. It needs a CPU slot from the owner and **has not run** | Any build story of this amendment |
| **The fix for removed domains.** When a domain is removed today, its people keep the company. A migration also clears the people already affected. It is a separate fix and can start now | Any ticket is stamped |
| Column, triggers, stamp, floor and the check in `AddComment`, **in one PR** | Anything can be switched on |
| Screens, drawn first by the UX Design Lead | Frontend tasks |

- **Lists:** while the company arm is in a list, only `updated_at` and `state` can be sorted by, and the count stops at 170 ms and says "unknown". Two new partial indexes, about 95 MB for 500,000 stamped tickets (an estimate).
- **`external_identity_principal`,** the index E5 relies on, is replaced by a unique one on the same columns.
- **Rollback:** older code ignores the stamp and shows less. A domain removed while it ran must be removed again.
- **Main trade-off:** correcting one person pauses sharing for their whole old company. We have no measurement of how long.

## API test scenarios

Every operation: each documented status; invalid input writes nothing; a replay writes once; another tenant is refused. None is newly open to outside users.

| Operation | Specific scenarios |
|---|---|
| `GET/PUT /tenant/settings/external-access` | Sharing off: a manager's next request shows only their own tickets |
| `POST /external-customers`, `PUT /external-customers/{id}` | 422 `public_domain_shared`, both ways round. `removed_people`: `unshare` (default) and `keep` |
| `PUT /external-customers/{id}/managers/{user_id}` (new) | 200. 409 `not_in_company`, `not_active`, `not_company_address` |
| `DELETE`, same path (new) | 204, also when there was no mark |
| `PUT /external-users/{id}/customer` (new) | `tickets`: `unshare` (default) and `keep`. 409 `is_manager`, `other_connection`, `unshare_in_progress`. A replay starts one job |
| `POST /external-invitations` | 409 `other_company` |
| `POST /records/{entity}/{id}:unshare` (new) | 404, 403, 412. A replay, or no stamp: 200, nothing written |
| `GET /me` | `manager`: `no`, `yes`, `code_needed`, `paused`. No company for guests |
| `GET /records/{entity}` | 400 `sort_not_available`. `view=company` with no `K`: empty, count 0 |
| `GET /records/{entity}/{id}` | `shared_with` and `requester_label` hold no id |
| `POST /records/{entity}/{id}/comments` | A manager on a colleague's ticket: 403, nothing written |

**Isolation and behaviour:** CI-C1 to CI-C13, RFC-059 §11. Added by the re-check:

| # | Test |
|---|---|
| **CI-C4** | Correct Bob and Carol, and let only Bob's job finish: Acme's manager still gets 404 on Carol's tickets, and `GET /me` still says `paused`. Switch a type off during the cleanup and on again afterwards: none of Bob's tickets appear |
| **CI-C10** | An empty requester: refused on create, stamp emptied on update. **Mutant that must fail: the trigger function as `STABLE`.** It waited for the move, then read the old company and accepted the wrong stamp |

## Risks accepted if this is approved

| # | Risk | Owner | Revisit when |
|---|---|---|---|
| **RR20** (Low) | A manager who left, known only to their company, reads on for up to 8 hours after company sign-in, or 24 after a code. While their company mailbox works, they can get new codes | Security & Multi-Tenancy Reviewer | A customer needs less |
| **RR21** (Medium) | A manager's mailbox given to someone else opens the company's tickets | Solution Architect | A tenant with sensitive tickets |
| **RR22** (Medium) | A domain shared by several organisations stamps a stranger's tickets for the wrong company, until an administrator corrects it | Solution Architect | Before "everyone" is ever switched on |
| **RR23** (Low) | Managers don't see tickets from before sharing, or ones staff raised | Technical Lead | First request for older tickets |
| **RR24** (Low) | A ticket's text may name other people | Tenant | A tenant objects |
| **RR25** (Low) | The pause lasts until the job ends. An alert fires at 15 minutes | Technical Lead | The alert fires, or a tenant complains |
| **RR26** (Low) | A rule that few of a company's tickets match can make a page slow: about 1.3 s for 200,000 tickets (an estimate) | Postgres & Data Modeling Specialist | Spike case 3, or a slow-query report |
| **RR27** (Low) | A form opened before sharing was switched on shows no notice until the ticket is raised | Technical Lead | A tenant objects |

They go into the accepted-risks register when this is accepted.

## Rejected

| Option | Why |
|---|---|
| Follow the requester's current company on each read | When someone moves to Globex, their Acme tickets open to Globex's managers |
| Stamp every ticket, share those after a start date | One date can't describe sharing switched off and on again |
| During a cleanup, hide only that person's tickets | One more condition per person in every list. A removed domain can affect thousands |
| Accept a stated delay instead of the pause | It leaves a known exposure open |
| Let the tenant write a rule "my company" | A wrong rule could widen access |
| Make the company a group, or write one share per ticket | Groups carry staff rights. 200,000 tickets would need 200,000 rows for each new manager |
| Managers may reply | The new arm would also cover writing. **Revisit** when a tenant asks |
| The customer's own administrator names managers | An outside user could give others access. **Revisit** when a tenant has too many companies to manage |

**Dissent:** none.

## Waiting for the owner

| Question | This amendment assumes | Otherwise |
|---|---|---|
| Who sees all of a company's tickets? | Only managers the tenant's administrator names, reading only | "Everyone" needs stricter rules on joining a company and a new Security review |
| Smaller groups inside a company? | No | The design is extended |
| Limit the tenant's staff to certain companies? | Not here | A separate design |

## Competitive Gate (ADR-008)

**Result:** PASS with accepted risk CP-SF-02
1. **Axis moved:** X2 (change cost), not measured: sharing inside a customer company goes from "not possible" to settings only.
2. **Pain points:** avoids CP-SF-06, because the floor stops a rule from opening another company's tickets. Risks repeating CP-SF-02 (limits): the allowed sorts and the count limit are the same for everyone, but not yet measured. Owner: Solution Architect. Revisit with the `Design spike`.
3. **Measured by:** CI-C1, CI-C2, CI-C12 (planned).
4. **Parity:** I1 to I9 unchanged.
