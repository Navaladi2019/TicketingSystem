---
type: adr-amendment
id: ADR-017-A1
title: "Amendment A1 to ADR-017: customer groups inside one customer company can see, answer, or reopen and cancel their colleagues' tickets, by ticket type; the ticket stores the company"
status: ACCEPTED
date: 2026-12-28
accepted: 2026-12-28 (Solution Architect verdict, TICK-1877, PR #1532)
issue: TICK-1877
rfc: RFC-059 rev 3 (docs/adr/ADR-017/A1/rfc/RFC-059-customer-company-ticket-sharing.md; rev 0 to rev 2 in rfc/rev-0/ to rfc/rev-2/)
supersedes: none
amends: "[[ADR-017-outside-users]] D8 (floor), D13 (customer company), D14 (settings); [[ADR-017-E1-product-review-fixes]] E1-6 (adding a comment, changing state), E1-7 (names)"
evidence: "docs/adr/ADR-017/A1/spikes/ (locks and keys on PostgreSQL 16.10; run on rev 1 to rev 3); docs/adr/ADR-017/A1/critique/"
deciders: "Solution Architect (author, verdict); Technical Architect, Security & Multi-Tenancy Reviewer and Postgres & Data Modeling Specialist (all APPROVE on rev 3, nothing disputed); the owner (three product questions)"
---

# ADR-017 amendment A1: people at one customer company see each other's tickets

**Status: ACCEPTED, 2026-12-28,** by the Solution Architect. The owner agreed to [all three points](#the-owners-answers). All three reviewers approved rev 3 of RFC-059, and nothing is disputed. Their last additions are in. **Nothing is built.** A speed test on 2 million tickets (the `Design spike`) comes first. If a case misses its limit in RFC-059 §7, an index or the way lists are requested changes, by a further amendment.

> **Changed by [ADR-017-A2](ADR-017-A2-company-sharing-speed.md)** (PROPOSED, 2026-12-29), after the speed test: the session check keeps its plan and no longer reads the target states, a move reads them itself, and a stamped create needs one round trip less. The size of the indexes and RR26 now have measured values. All access conditions stay.

> **Invariants source.** The project description is empty, so the check against the project is **incomplete**. Checked against [[ADR-001-platform-blueprint]] §1, I1 to I9: all hold. Between two companies of one tenant the wall is the floor (D8), not the database's row-level security, as it already is between two customers.

## In plain words

- **What changes:** an organisation can put people of a customer company in groups. Each group can see, answer, or reopen and cancel the tickets of colleagues, depending on the kind of ticket.
- **Why:** a business customer often has several people raising tickets, and others who must follow or answer them. Today each person sees only their own.
- **What you'll see when it's done:** an administrator switches sharing on for the customer Acme and creates the group "IT team", which may see and answer incidents. Ana is in it. Bob at Acme sees a notice that chosen colleagues may read and answer what he raises. He raises an incident; Ana answers it, but can't cancel it. Taken out of the group, she can't open it from her next click on.
- **Codes used below:** *Tenant* = an organisation that uses our product. *Customer company* = a tenant's record of one company it serves. *Requester* = the person a ticket belongs to. *Customer group* = people of one customer company with rights on its tickets; nothing to do with staff groups. *Member* = a person in one. *Move* = changing a ticket's state, such as reopening. *Transition rule* = a tenant's access rule that allows a move to named states. *Access rule* (or policy) = a tenant's setting that says who may do what with which tickets. *Floor* = the condition no access rule can widen; today "I am the requester". *Arm* = one of the alternatives in the floor. *Stamp* = the company saved on a ticket, `records.shared_customer_id`. *Pause* = sharing for one company is off while the stamps of a person who was moved out of it are cleared. *Company's connection* = the company's own sign-in system, linked to ours. *`external_identity`* = the table of outside users, with each one's company. *`external_access`* = today's lock around changes to the settings for outside users. *Erasure* = deleting a person's data on request. `K` = the company whose groups the caller is in, or nothing. *Guest* = someone who gave no email. *Outbox* = the table that books follow-up work. `nava_app`, `nava_worker` = the database roles of our API and of our worker. `plan()` = the code that turns access rules into a query; `floor()` adds the floor to it, `oneBranch` merges rules into one condition, and `isFloor` marks what must stay unsplit. `CanTransition` and `DecideTransition` = the code that decides on a move. D*n* = [[ADR-017-outside-users]]; E1-*n* = [[ADR-017-E1-product-review-fixes]]; E5 = [[ADR-017-E5-current-mail-domain]]; **A1-*n*** = a decision here, the same number as N*n* in the proposal, [RFC-059](ADR-017/A1/rfc/RFC-059-customer-company-ticket-sharing.md). CI-C*n* = its tests; CI-1 = the build's check of every table's isolation. RR*n* = accepted risks.

**What is normative.** This file, plus RFC-059 §2 (the floors and every place it is enforced), §4 (events), §6 (tables, triggers, API), §7 (the spike) and §11 (tests). Where they differ, this file wins.

## Decision

**Each right has its own floor.** `K` is the caller's company. `See` and `Reply` are the ticket types on which the caller's groups give that right. `Move(T)` is the list of target states the administrator chose for type `T`. Types the tenant doesn't share now are left out of all three. For a ticket of type `T`:

| To do this | All of this must hold |
|---|---|
| **See** | `(requester_id = me OR (shared_customer_id = K AND T ∈ See)) AND (P1′ OR P2′ …)` |
| **Reply** | *See*, **and** `(requester_id = me OR (shared_customer_id = K AND T ∈ Reply))` |
| **Reopen or cancel** (move to state `s`) | *See*, **and** `(requester_id = me OR (shared_customer_id = K AND s ∈ Move(T))) AND (M1′ OR M2′ …)`, and the state model has that step. For the caller's own ticket, a `write` rule also counts, as today |
| **Write** anything else | `requester_id = me AND (P1 OR P2 …)`, unchanged |
| **See staff-only comments** (`internal`) | Never |

`P1, P2 …` are the tenant's rules that grant the operation; `M` are its transition rules that name `s`. `P′` is `P` with every test on `requester_id` answered as if the requester were me, then folded to true or false. So **a member can do to a colleague's ticket at most what the tenant's rules let them do to their own.** `P′` is built on a copy. Guests, and customers in no group, keep today's floor.

**A right to see never gives a right to act:**
- `floor()` adds the company arm for `read` from `See`, for `transition` from `Move(T)`, and for every other operation, known or new, not at all.
- **`CanTransition` itself checks reading for an outside user,** so this doesn't depend on every caller checking first.
- Transition plans are never merged with `oneBranch`. The arm is added per policy, or each policy's list of target states would be lost.
- `AddComment` gets a new check for *reply*. Today anyone who can read a ticket can comment on it.
- **A `write` rule never counts for a colleague's ticket.** Otherwise a wide one would allow every move.
- In the database the right to see is the row, and the other two are columns on it. A right to act without one to see can't be stored.

> **Why a tenant's rule can't widen it:** each arm sits outside the OR of the rules, as its own unit that is never split (`isFloor`), and `oneBranch` never merges two arms. A rule can only remove tickets.

| # | Decision |
|---|---|
| **A1-1 · Floors** | The table above. **A move needs both:** the target state is on the group's list, and a transition rule of the tenant would allow the member that move on their own ticket. A rule added later gives existing groups nothing. A move with a comment needs both rights. Changing fields isn't included: outside users can't do that even on their own tickets. |
| **A1-2 · Where `K` comes from** | The session check sets `K` and the rights, on every request, only if all conditions below hold. Code that forgets it shows less. Customer group ids never go into `Principal.Groups`. |
| **A1-3 · The stamp** | Set to the requester's company only when the requester raises the ticket themselves and the tenant, type and company switches are on. Never for guests, nor for tickets staff raise for a customer. **Tickets raised before sharing are never shared.** |
| **A1-4 · Only ever cleared** | Nobody can set or change a stamp later. The write code clears it when the requester changes to someone outside that company. Two database triggers back this up. |
| **A1-5 · Customer groups** | Three new tables: `external_customer_group`, `external_customer_group_member`, `external_customer_group_right`. A group belongs to one company, and foreign keys make the database refuse a member from another. **`customer_id` is `NOT NULL` on groups and members,** because an empty one switches the foreign key off. Rights from several groups add up. **Separate from staff groups in every table and rule.** |
| **A1-6 · Who manages them** | The tenant's administrator only. A member is active and signs in through the company's connection or with an address at its domain. |
| **A1-7 · What they see** | **All the company's stamped tickets** of the types given to the group, if the tenant's settings share that type (`company_shared`), with the requester's field list. |
| **A1-8 · Names** | Members and the requester see each other's name, or address if there is none, only while in the same company. Otherwise "Another person". No ids. |
| **A1-9 · People are told** | The form says that chosen colleagues can read the ticket, and that some may answer, reopen or cancel it. On a ticket, the notice follows the stamp. Not a setting. Once S73 is built, the requester gets a mail when a colleague acts. |
| **A1-10 · Switches** | Tenant, ticket type and company, all off by default. |
| **A1-11 · Audit** | Every switch, group, right, member and change of company writes one entry. A colleague's reply or move is logged under their own name. Reads aren't logged, as today. |
| **A1-12 · Sharing one ticket with a person** | Later. |
| **A1-13 · One company per person** | Unique key on `external_identity (tenant_id, principal_id)`. Linking two sign-ins (phase 2) must settle this first. |
| **A1-14 · Unsharing** | Changing a person's company, or removing their domain, takes them out of its groups and unshares their tickets by default; the administrator may keep the tickets shared, and then nothing is cleared and there is no pause. Staff can unshare one ticket. |
| **A1-15 · Limit on moves** | One person may make 20 moves an hour and 100 a day on colleagues' tickets. Then 429, nothing written. Their own tickets don't count. Not measured. |

**`K` is set only if** the tenant's and the company's sharing are on and the company is enabled; the person is in a group of this company that has a right; no unsharing is in progress for it; and they signed in through the company's own connection, **or** with an emailed code less than 24 hours ago at a domain the company has now. **Someone invited at a private address can't be a member.**

### The list of target states

- Stored as `move_states text[]` on the right, at most 20 states and 1,000 bytes (`octet_length`, not characters), in the key's `INCLUDE`. Empty means no right to move.
- **Settings of `external_customer_group_right`:** `autovacuum_vacuum_scale_factor = 0`, `autovacuum_vacuum_threshold = 100`, and the same two values for inserts (`autovacuum_vacuum_insert_…`). Otherwise the session check also reads the table for a long time after an edit.
- **Dropping or renaming a state:** publishing refuses both today. If that is ever allowed, a dropped state gives nothing, and a new name gives nothing until an administrator adds it. The removal must also delete the state from every list in the same transaction, so a name used again later doesn't bring the right back.

### How moves are counted

In memory in `nava-core`, as the limit on raising tickets is, by tenant and person. **Each copy of the API counts for itself, and a restart sets its count to 0.** So the most one person can do is 100 moves a day for each copy, plus 100 for each restart (RR31). It stops a script that cancels thousands; it isn't an exact quota. An exact count needs a table and one more write for each move.

### The pause

Clearing many stamps takes several batches. So the new company, one row per person in the new table `external_unshare` and an outbox message are saved in one commit, and **from that commit `K` is empty for every member of its groups.** That stops all three rights. The worker clears the stamps, one audit entry each, and then removes the row.

1. **A job deletes only the row of the person it has finished.** Sharing resumes when the company has no rows left.
2. **The final check covers every ticket type,** including ones not shared now. Otherwise, a type switched off during the cleanup could show those tickets when it is switched on again.
3. **The final check and the delete run in their own transaction, after the last batch commits.** The transaction takes the lock first, then checks in a new statement. Otherwise the check could miss a ticket committed while it waited for the lock.

`external_unshare` has `FORCE` row-level security.

**If the job stops:**

> The row, not the message, is the record of work to do. A scheduled check starts the job again for every `external_unshare` row older than 15 minutes that has no running job. Running it twice changes nothing. The alert reads the age of the oldest row and is not raised by the job itself. An erasure refused by this row is reported as "waiting for unshare", with the row's age, not as a plain failure.

### The lock

A new lock per tenant, separate from `external_access`. A stamped create, and a requester change on a stamped ticket, take it shared. Changing a person's company (here "the person's move"), a domain removal, and the final check with its delete (rule 3 of [the pause](#the-pause)) take it alone.

1. The person's move and the domain removal take the new lock **before** `external_access`, as their first lock.
2. The final check runs in its own transaction and changes no ticket. The last batch commits before it.
3. The write code takes the lock in one statement and reads the company in the next. The trigger function stays `VOLATILE`.

```mermaid
sequenceDiagram
  participant A as Administrator
  participant C as nava-core
  participant W as Worker
  participant M as Acme's IT team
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

### The lock order for changing groups

> A change to a group, its rights or its members doesn't take the sharing lock or `external_access`. It locks, in this order:
> 1. the ticket types it names, `FOR KEY SHARE`, ordered by id;
> 2. the company's row, `FOR NO KEY UPDATE`.
>
> Only then, in a new statement, does it check the limits, the person and their domain. Moving a person locks their `external_identity` row `FOR UPDATE` before it deletes memberships.

Limits: 50 groups in a company, 10 for a person, 20 ticket types in a group. They aren't measured for speed yet.

## Consequences

**Order of work**

| Step | Must be done before |
|---|---|
| **The `Design spike`** (RFC-059 §7). It can change an index or the list API. It needs a CPU slot from the owner and **has not run** | Any build story of this amendment |
| **The fix for removed domains.** When a domain is removed today, its people keep the company. A migration also clears the people already affected. It is a separate fix and can start now | Any ticket is stamped |
| Column, triggers, stamp, all three floors and the check in `AddComment`, **in one PR** | Anything can be switched on |
| Screens, drawn first by the UX Design Lead | Frontend tasks |

- **Lists:** while the company arm is in a list, only `updated_at` and `state` can be sorted by, and the count stops at 170 ms and says "unknown". Two new partial indexes, about 95 MB for 500,000 stamped tickets (an estimate).
- **`external_identity_principal`,** the index E5 relies on, is replaced by a unique one on the same columns.
- **Erasure:** a person's `external_unshare` row is never deleted early, because sharing would resume while tickets are still stamped. A foreign key refuses to erase the person until the cleanup is done. A cleanup that has stopped is started again, and the wait is reported ([The pause](#the-pause)).
- **Rollback:** older code ignores the stamp and shows less. A domain removed while it ran didn't unshare anything, so an administrator removes it again; the audit log shows which.
- **Main trade-off:** correcting one person pauses sharing for their whole old company. We have no measurement of how long, and the spike doesn't measure it. The alert fires at 15 minutes.

### Notes for the build

- **Two limits, one move.** A try refused by the hourly limit doesn't use up the daily one, and the other way round.
- **The limit counts moves only,** never the list of possible moves. That list calls `DecideTransition` once per state, so the limit can't sit inside it.
- **`floor()` is given the target state for `transition`.** Today `plan()` doesn't receive it. Without a target there is no company arm.
- **The erasure job (Epic 30, not built) treats "waiting for unshare" as "try again later"** and reports the person who is still waiting.

## API test scenarios

Every operation: each documented status; invalid input writes nothing; a replay writes once; another tenant is refused. None is newly open to outside users.

| Operation | Specific scenarios |
|---|---|
| `GET/PUT /tenant/settings/external-access` | Sharing off: a member's next request shows only their own tickets |
| `POST /external-customers`, `PUT /external-customers/{id}` | 422 `public_domain_shared`, both ways round. `removed_people`: `unshare` (default) and `keep` |
| `GET`, `POST /external-customers/{id}/groups` (new) | 409 `group_name_taken`, `group_limit`. 422 `type_not_shared`, `too_many_types`, `too_many_states`, unknown type or state. A replay makes one group |
| `GET`, `PUT`, `DELETE …/groups/{group_id}` (new) | 404 for a group of another company or tenant. 412. A right taken away is gone on the member's next request |
| `PUT …/groups/{group_id}/members/{user_id}` (new) | 200. 409 `not_in_company`, `not_active`, `not_company_address`, `group_limit` |
| `DELETE`, same path (new) | 204, also when they weren't in the group |
| `GET …/groups/{group_id}/members` (new) | In pages. Shows disabled members. 404 for a group of another company or tenant |
| `PUT /external-users/{id}/customer` (new) | `tickets`: `unshare` (default) and `keep`. Leaves the old groups. 409 `other_connection`, `unshare_in_progress`. A replay starts one job |
| `POST /external-invitations` | 409 `other_company` |
| `POST /records/{entity}/{id}:unshare` (new) | 404, 403, 412. A replay, or no stamp: 200, nothing written |
| `GET /me` | `access`: `none`, `yes`, `code_needed`, `paused`. No company for guests |
| `GET /records/{entity}` | 400 `sort_not_available`. `view=company` with no `K`: empty, count 0 |
| `GET /records/{entity}/{id}` | `shared_with` and `requester_label` hold no id. `can_reply` equals what a reply then does |
| `POST /records/{entity}/{id}/comments` | Colleague's ticket, see only: 403, nothing written. With reply: 201 |
| `GET`, `POST /records/{entity}/{id}/transitions` | See or reply only: empty list, 403 on a try. With move: exactly the states on the list that a rule allows; any other is 403. The 21st in an hour on colleagues' tickets: 429, ticket unchanged, own tickets still work. Move without reply, with a comment: 403, state unchanged |

**Isolation and behaviour:** CI-C1 to CI-C14, RFC-059 §11. The ones to know:

| # | Test |
|---|---|
| **CI-C4** | Correct Bob and Carol, and let only Bob's job finish: Acme's groups still get 404 on Carol's tickets, and `GET /me` still says `paused`. Switch a type off during the cleanup and on again afterwards: none of Bob's tickets appear. Mark the outbox message dead: the scheduled check starts the job, the row goes away, sharing resumes, and Bob's erasure then succeeds |
| **CI-C6** | Every combination of rights × every operation × own, colleague's and other company's ticket. Only the allowed cells succeed. A rule for a new state, published after the right was given: 403. The limit on moves, also with 30 at once. **Mutants that must fail:** `CanTransition` without its read check; the arm of *see* used for `transition`; `AddComment` without its check; a `write` rule counted for a colleague's ticket; an unknown operation that gets the arm |
| **CI-C14** | Rights add up across groups, for each type separately. A right on one type gives nothing on another. A staff rule can't name a customer group. `Principal.Groups` stays empty, and a person in 10 groups gets one session row |
| **CI-C10** | A group or member with an empty company is refused. An empty requester: refused on create, stamp emptied on update. **Mutant that must fail: the trigger function as `STABLE`.** It waited for the move, then read the old company and accepted the wrong stamp |

## Risks accepted

| # | Risk | Owner | Revisit when |
|---|---|---|---|
| **RR20** (Low) | A member who left, known only to their company, can still read, **and act if the group may,** for up to 8 hours after company sign-in, or 24 after a code. While their company mailbox works, they can get new codes. Security accepts this with A1-15 | Security & Multi-Tenancy Reviewer | A customer needs less |
| **RR21** (Medium) | A member's mailbox given to someone else opens the company's tickets, with the member's rights | Solution Architect | A tenant with sensitive tickets |
| **RR22** (Medium) | A domain shared by several organisations stamps a stranger's tickets for the wrong company. Its groups can see them, and act if allowed, until an administrator corrects it | Solution Architect | First report, or before joining a group is ever automatic |
| **RR23** (Low) | Groups don't see tickets from before sharing, or ones staff raised | Technical Lead | First request for older tickets |
| **RR24** (Low) | A ticket's text may name other people | Tenant | A tenant objects |
| **RR25** (Low) | The pause lasts until the job ends. If it stops, it is started again after 15 minutes, and an alert fires | Technical Lead | The alert fires, or a tenant complains |
| **RR26** (Low) | A rule that few of a company's tickets match can make a page slow: about 1.3 s for 200,000 tickets (an estimate) | Postgres & Data Modeling Specialist | Spike case 3, or a slow-query report |
| **RR27** (Low) | A form opened before sharing was switched on shows no notice until the ticket is raised | Technical Lead | A tenant objects |
| **RR28** (Medium) | A colleague answers wrongly, or cancels a ticket its requester still needs. The requester sees who did it | Solution Architect | A tenant reports it |
| **RR29** (Low) | A group may make other moves, such as approving for a colleague, if an administrator chose that state for it | Security & Multi-Tenancy Reviewer | A tenant uses such a state on a shared type |
| **RR30** (Low) | A new group or member also sees stamped tickets raised before it existed | Solution Architect | A tenant objects |
| **RR31** (Low) | The limit on moves counts in each copy of the API and starts again at a restart | Security & Multi-Tenancy Reviewer | More than 3 copies run, or a report of misuse |

They are in the [accepted-risks register](../security/accepted-risks.md) as `AR-TICK-1877-01` (RR20) to `-12` (RR31).

## Rejected

| Option | Why |
|---|---|
| Follow the requester's current company on each read | When someone moves to Globex, their Acme tickets open to Globex's groups |
| Stamp every ticket, share those after a start date | One date can't describe sharing switched off and on again |
| During a cleanup, hide only that person's tickets | One more condition per person in every list. A removed domain can affect thousands |
| Accept a stated delay instead of the pause | It leaves a known exposure open |
| Let the tenant write a rule "my company" | A wrong rule could widen access |
| Use staff groups for customers | They carry staff rights and can be named in every access rule |
| Write one share per ticket and member | 200,000 tickets would need 200,000 rows for each new member |
| Managers who only read (rev 1) | The owner asked for replies and edits by ticket type |
| Fixed roles such as "viewer" and "editor" | They can't say "see incidents, answer billing" |
| A yes/no right to move (rev 2) | A rule published later would silently give existing groups more power |
| Save the group on the ticket | A person can be in several groups, and a changed group would mean rewriting tickets |
| The customer's own administrator manages groups | An outside user could give others access. **Revisit** when a tenant has too many companies to manage |

**Dissent:** none.

## The owner's answers

The owner agreed to all three on 2026-12-28.

| Question | Answer | Another answer later |
|---|---|---|
| Which tickets does a group see? | All its company's shared tickets, of its types | "Only those its own members raised" can be added without converting data. It needs its own spike case, because such a list can't be read in order from one index (RFC-059 §5) |
| What does "edit" include? | Reply, and reopen or cancel, as two rights | Changing fields must first be opened to outside users for their own tickets, in a design of its own |
| Limit the tenant's staff to certain companies? | Not in this design | A separate design. The stamp alone isn't enough: it is empty for unshared tickets, so a second column would be needed |

## Competitive Gate (ADR-008)

**Result:** PASS with accepted risk CP-SF-02
1. **Axis moved:** X2 (change cost), not measured: sharing inside a customer company goes from "not possible" to settings only.
2. **Pain points:** avoids CP-SF-06, because the floor stops a rule from opening another company's tickets. Risks repeating CP-SF-02 (limits): the allowed sorts, the count limit, the limit on moves and the sizes of groups are the same for everyone, but not yet measured. Owner: Solution Architect. Revisit with the `Design spike`.
3. **Measured by:** CI-C1, CI-C2, CI-C12 (planned).
4. **Parity:** I1 to I9 unchanged.
