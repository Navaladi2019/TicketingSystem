---
type: rfc
id: RFC-059
title: "How people at one customer company see each other's support tickets"
status: ACCEPTED (rev 3 with the additions in §16, recorded as ADR-017-A1, 2026-12-28)
date: 2026-12-28
issue: TICK-1877
amends: "ADR-017 D8, D13, D14, E1-6, E1-7 (recorded as ADR-017-A1)"
---

# RFC-059: How people at one customer company see each other's support tickets

> **Invariants source.** The project description is empty, so the check against the project is **incomplete**. Checked against ADR-001 §1, I1 to I9 (§9).
> **Rev 2** replaces managers who could only read with **customer groups**, whose members can see, reply to, or reopen and cancel tickets, by ticket type. The owner asked for this on 2026-12-28. Rev 1 was approved by all three reviewers. §14 lists what rev 2 changed.
> **Rev 3** answers the reviews of rev 2, item by item, in §15. The owner agreed to all three points of §5. Earlier revisions are in `rev-0/`, `rev-1/` and `rev-2/`.
> **Accepted on 2026-12-28.** All three reviewers approved rev 3. §16 lists what was added after that.
> **Code checked:** `main` at `f9db7ace`. `main` has since moved to `d956668a`, which changes none of the code cited here. The guest floor (TICK-1724) isn't on `main` yet, so it was read from `TICK-1507/s72-guest-tickets` at `d41ccf76`. This design builds on that version. For rev 2, replying and changing state were read again in that code: `AddComment`, `DecideTransition`, `AllowsTo`, `TransitionRecord`.
> **Number assumed:** RFC-058 is the highest I found in use.

**What changes:** a tenant can put people of a customer company in groups, and let each group see, reply to, or reopen and cancel their colleagues' tickets, depending on the ticket type.
**Why:** a business customer often has several people raising tickets, and others who must follow or answer them. Today each person sees only their own.
**What you'll see when it's done:** an administrator switches sharing on for Acme and creates the group "IT team", which may see and reply to incidents. Ana is in it. Bob at Acme sees a notice that chosen colleagues may read and answer what he raises. He raises an incident; Ana opens it and replies, but can't cancel it. Taken out of the group, she can't open it from her next click on.

**Codes used below:** *Tenant* = an organisation that uses our product. *Outside user* = one of its customers, signed in on its support page. *Customer company* = our record `external_customer`. *Guest* = someone who raised one ticket without an email address. *Requester* = the person a ticket is for. *Floor* = the condition added to every access rule for an outside user. *Arm* = one side of an OR in the floor. *Stamp* = the company id saved on a ticket. *Customer group* = people of one customer company with rights on that company's tickets; it has nothing to do with staff groups. *Member* = a person in one. *Move* = changing a ticket's state. *Transition rule* = a tenant's access rule that allows a move to named states. `K` = the company whose groups the caller is in, or nothing. ADR-017 = the accepted design for outside users: D3 = identities are never linked by email, D8 = its floor, D9 = the operations and fields open to outside users, D13 = the customer company, D14 = its settings; E1, E4, E5 = its corrections; RR = its accepted risks. S72 = the guest story, S73 = email notices. I1 to I9 = the platform's invariants. CI-C*n* = this RFC's tests, N*n* = its decisions.

## 1. Summary

- **Customer groups, inside one company.** The tenant's administrator creates them. For each ticket type a group may **see**, **see and reply**, **see and reopen or cancel**, or all three. A person can be in several groups, and the rights add up.
- **Three rights, three floors.** Each right has its own exact condition (§2). A right to see never gives a right to act.
- **A group sees all its company's shared tickets** of its types. The owner agreed to this (§5).
- **The ticket stores the company.** The stamp is written once, when a customer raises the ticket themselves and sharing is on. Later it can be cleared, never set or changed. The database enforces this too. The ticket stores no group.
- **A member must prove they still belong to the company:** by its own sign-in, or by a code to an address at its domain in the last 24 hours.
- **Correcting a person's company hides their tickets from the wrong company at once,** before the cleanup of the tickets has run.
- **The tenant's administrator decides everything,** and all of it is off by default. The customer's own administrator comes later.
- **One `Design spike` must run before any build story** (§7).
- **What we accept:** groups don't see older tickets, or ones staff raise for a customer. A member who leaves keeps access for up to 8 hours after company sign-in, or up to 24 after a code, and now they can also act in that time. A colleague can cancel someone's ticket if the tenant allows it, but only up to a limit: 20 moves an hour on colleagues' tickets (N15).

## 2. The floors, as exact conditions

`me` is the caller. `K` is the company whose groups the caller is in, or nothing (N2). `T` is the ticket's type. `See` and `Reply` are the types on which the caller's groups give that right. `Move(T)` is the list of **target states** the administrator chose for `T`, added up over the caller's groups. **Types the tenant doesn't share now are left out of all three.** A type in `Reply`, or with a list in `Move`, is always in `See`. `P1, P2 …` are the tenant's own access rules that grant the operation.

| Caller | Operation | Condition |
|---|---|---|
| Guest, or a missing or unknown sign-in method | any | `requester_id = me AND created_by = me AND (P1 OR P2 …)`, unchanged (E4-1) |
| Customer, no `K` | any | `requester_id = me AND (P1 OR P2 …)`, unchanged, SQL byte-identical |
| **Customer with `K`** | **see** (`read`) | `(requester_id = me OR (shared_customer_id = K AND T ∈ See)) AND (P1′ OR P2′ …)` |
| **Customer with `K`** | **reply** (`AddComment`) | the condition for *see*, **AND** `(requester_id = me OR (shared_customer_id = K AND T ∈ Reply))` |
| **Customer with `K`** | **reopen, cancel** (`transition` to state `s`) | the condition for *see*, **AND** `(requester_id = me OR (shared_customer_id = K AND s ∈ Move(T))) AND (M1′ OR M2′ …)`, where `M` are the tenant's **transition rules** that name `s`. For the caller's own ticket, a `write` rule also counts, as today. Also, as today: the state model has that step, and outside users may read and write the state field |
| Customer with `K` | `write` | `requester_id = me AND (P1 OR P2 …)`, unchanged |
| Any outside user | `internal` | never |

**How a right to see can't become a right to act:**

- `floor()` takes the operation. It adds the company arm for `read` from `See`, for `transition` from `Move(T)`, and **for every other operation, known or new, not at all**.
- `AllowsTo` knows the target state, so it adds the company arm only if that state is in `Move(T)`. A plan for `transition` without a target gets no company arm.
- **Transition plans are never merged with `oneBranch`. The arm is added per policy.** Merging would lose each policy's list of target states.
- **`CanTransition` itself checks reading for an outside user,** on the row before the move, and refuses if the condition for *see* doesn't hold. So "no acting without seeing" doesn't depend on each caller checking first. The callers' own checks stay, because they give the 404.
- Replying has no operation of its own in the rules today: whoever can read can comment. A new check in `AddComment` (`authz.CanReply`) applies the row above to every outside user. A tenant can't write a rule about it.
- The three sets are separate fields, all empty unless filled. Code that forgets one gives less.
- In the database, a right is one row per group and type. The row means *see*; `can_reply` and `move_states` are two more columns on it. So a right to act without a right to see can't be stored.

**A `write` rule never counts for a colleague's ticket.** `DecideTransition` accepts either a `write` rule or a transition rule. `write` keeps the own-tickets floor, so for a colleague's ticket only transition rules are left. Without this, a wide rule such as "everyone may write" would let a colleague make any move. For the caller's own tickets both still count, as today.

**So "reopen and cancel" means:** the target states that the administrator ticked for this group and type. A move needs both: the state is on the group's list, **and** a transition rule of the tenant would allow the member that move on a ticket of their own. The screen offers only states that such a rule reaches now, by name, and says so when a type has none.

- **A rule added later gives existing groups nothing.** If someone lets requesters approve in March, a group that got "reopen, cancel" in January can't approve until an administrator adds that state.
- **The list limits the target, not where the ticket comes from.** If a rule later allows cancelling from one more state, a group with "cancel" can do that too.
- **Dropping or renaming a state can't happen today.** Publishing refuses it as a breaking change (`classifyStates`), and a rename is a drop and an add. If that is ever allowed: the dropped state gives nothing, because the state model has no step to it. The new name gives nothing until an administrator adds it. **Whoever builds state removal must also delete the state from every `move_states` in the same transaction,** so a name used again later doesn't bring the right back.

**Changing fields isn't included.** `patchRecord` isn't open to outside users, even for their own tickets.

**`P′` is `P` with every test on `requester_id` answered as if the requester were me,** then folded to true or false. So **a member can see a company ticket exactly when the tenant's rules would let them see it if it were their own.** `M′` is the same for a transition rule. Most tenants' rule for customers is "the requester may read". Read literally, it would cancel the new arm.

- A rule that names people, such as "requester is Bob", is false in `P′` for a member who isn't Bob. So it doesn't open Bob's tickets to them.
- Every other test in the rule still runs on the real row.
- `P′` is built as a copy. Conditions are shared between policies (`plan.go:464-483`), so changing them in place would also change the floor for `write`.

**Why a tenant's rule can't widen it:** each arm sits outside the OR of the rules, as its own unit that is never split (`isFloor`), and `oneBranch` never merges two arms. A rule can only remove tickets. `shared_customer_id` isn't a column a tenant's rule can name, and publishing such a rule is refused, as for `created_by`.

**As SQL**, the list reads two branches, so each can walk its own index. This is what the engine produces for the rule "open tickets, for everyone" (`$3` = me, `$5` = `K`; from the Technical Architect's prototype):

```sql
-- branch 1: my own
(((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) AND (r.state = ANY($4::text[]))))
-- branch 2: my company's, without what branch 1 already returned
(((r.shared_customer_id IS NOT NULL AND r.shared_customer_id = $5::uuid) AND (r.state = ANY($6::text[])))
  AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) AND (r.state = ANY($4::text[]))))
```

Both run inside the tenant's row-level security and the list's filter on one ticket type.

### Where it is enforced

`plan()` (`internal/authz/plan.go:163`) adds the floor before anything is rendered, so SQL and Go use the same condition.

| Place a ticket can appear | Enforced by | Change |
|---|---|---|
| List | `ReadListShaped` → `plan` → `oneBranch` (`plan.go:210`) | **`oneBranch` keeps one branch per arm.** It merges policies only under the same arm, own arm first, and never merges two arms. `readBranches`, `readList` and `compileRead` each call it again, so running it twice must give the same result. `isFloor` now means "one arm, never taken apart". Each arm carries an explicit id |
| Count | The same `ListRead` (`CountBranches`) | Always under the existing 170 ms limit (`CountBudget`) when the company arm is present. Past it, the total is "unknown", which the API already has |
| One ticket | `canReadRow` (`internal/server/records.go:349`) → `CanRead` → `Allows` | `authz.Row` gains `SharedCustomerID`, set in `rowOf`, `RowOf` and `RowWith`. One that forgets it shows less |
| Comments, reading | `recordForRead` (`records_comments.go:43`), then public ones only | None |
| **Replying** | `AddComment` (`internal/records/pipeline/comments.go:99`) **checks read only** | **New check `CanReply`: §2, else 403.** Without it, everyone who can see could reply |
| History | `recordForRead`, then `historyRelated` (`records_comments.go:402`) and `outsideHistory` | Names (N8). Changes to the stamp are removed for outside users, and an entry with nothing else in it is dropped |
| Links | `readablePage` (`records_comments.go:313`) runs `canReadRow` on the other ticket. Outside users see links only in history | None: a link to a ticket outside the floor is dropped |
| **Reopening, cancelling** | `DecideTransition` → `CanWrite`, `CanTransition` → `AllowsTo` → `plan` | The company arm for `transition`, only for a listed target. `CanTransition` checks reading for outside users. The list of moves and the move itself use the same function, so they agree. The limit of N15 applies to the move, not to the list. **A move with a comment** (`TransitionRecord`) calls `AddComment` in the same transaction, so it needs both rights. Without *reply*: 403, nothing written |
| Access explainer | `Explain` → the same `plan` | Fills `K` and the rights as for a fresh sign-in, since it has no session, and says so. Says which arm granted: `via: own` or `company`. For the company arm the trace shows `P′`'s values, not `P`'s |
| Workflow step that tests a rule | `TestPolicyRef` → `PrincipalOf` | None. It asks about the requester or assignee, so the own arm decides. `PrincipalOf` never sets `K` |
| Email notices (S73) | Sent to the requester only | Members get no mail. **A colleague's reply, reopening or cancelling is a reason to tell the requester,** with the same mail without ticket content |

A ticket the caller can't read answers 404, the same as one that doesn't exist.

**No path is missing** (checked by the Technical Architect). Outside users reach only operations marked `x-nava-external`, and `externalGate` refuses the rest. This design marks none. Search runs inside the list's condition. Exports, links and attachments aren't open to outside users.

## 3. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **N1 · Floors** | §2. One condition for each right. | A rule written for staff opening one company's tickets to another; seeing turning into acting. |
| **N2 · Where `K` comes from** | A new field on `identity.Principal`: the company **and `See`, `Reply` and `Move`**, already limited to the types shared now. Only the session check (`checkSQL`, `portalsession/store.go:95`) and the explainer set it. `floor()` adds the company arm only from the set of that operation. The conditions are listed below the table and checked **on every request**. | Removing any one takes effect on the next request. Switching a type off also hides tickets that are already stamped. Forgotten code shows less, never more. **Customer group ids never go into `Principal.Groups`,** or rules on `my_groups` and `member_of` and group shares would start to answer for outside users. |
| **N3 · The ticket stores the company** | New nullable column `records.shared_customer_id`. It is set to the requester's company only when **the requester raises the ticket themselves**, and the tenant switch, the ticket type and the company's sharing are all on. **Tickets staff raise for a customer are never stamped,** nor are guests'. | A ticket is shared only if the person who raised it was shown the notice. Someone changing company doesn't take the old company's tickets along. Staff creates pay for no lookup. |
| **N4 · Only ever cleared, and checked by the database** | The write code clears the stamp when the requester changes to someone outside the stamped company, so the audit entry shows it. Two triggers back this up (§6). A client that names the column is refused, as for `org_unit_id`. | A bug, a workflow or an older version can't show a ticket to the wrong company. A claimed guest ticket stays private, since it never had a stamp. |
| **N5 · Customer groups** | Three new tables (§6): the group, its members, its rights. A group belongs to one company for good. Foreign keys tie a member's company to the group's. **They share nothing with `groups` and `group_members`,** and no staff rule can name them. | The database refuses a member from another company or a guest. A customer group can never carry staff rights. |
| **N6 · Who manages them** | The tenant's administrator only: groups, rights and members. A member must have signed in already, be `active`, and sign in through the company's connection or with an address at its domain. Anyone else is 409 `not_company_address`. | No outside user can give access to another. A typing mistake in an address can't create a member. |
| **N7 · What members see** | The same field list as the requester, for ticket types that are marked `company_shared` **and** given to one of their groups. Never `internal` comments. A right on a type that isn't shared is refused, 422 `type_not_shared`; if the type is switched off later, the right stays stored but gives nothing. | A sensitive type, such as complaints, stays private while others are shared. |
| **N8 · Names** | On a stamped ticket the members **and the requester** see each other's name, or address if there is no name, **only while that person is in the same company**. Otherwise "Another person". Staff keep the tenant's support name. No ids. | Bob must know which colleague answered or cancelled. The saved address follows a person (E5), so without the limit Acme would learn a leaver's address at their next employer. |
| **N9 · People are told** | While a type is shared, the form tells everyone in that company: "Colleagues chosen by {tenant} can read tickets you raise here. Some may also answer, reopen or cancel them." It shows even if no group has the type yet, because one may get it later. **On a ticket, the notice follows the stamp,** not the person's company today. This is part of the build, not a setting. | Nobody finds out afterwards, and nobody replies on a shared ticket without knowing. |
| **N10 · Switches** | All off by default. Tenant: `company_sharing`, and `company_shared` for each ticket type, in the settings document. Company: `share_tickets` on `external_customer`. All use `If-Match`. | Upgrading changes nothing for any tenant. |
| **N11 · Audit** | Every switch, group, right, member and company change writes one entry with who did it. Groups and rights get a new subject, `external_customer_group`; the rest use `external_access_settings`, `external_customer` and `external_user`. A commit check covers all three new tables. **A reply or a move by a colleague is logged under their own name,** as every write is. Reads aren't logged, as today. | "Who gave Ana access, and when?" and "Who cancelled Bob's ticket?" have answers. |
| **N12 · Sharing one ticket with a person** | **Later.** | §8. |
| **N13 · One company per person** | `external_identity` gets a unique key on `(tenant_id, principal_id)`, so a person has one sign-in and one company. Today's code already makes only one. | The trigger, the member key and the session check can't disagree on which company counts. **Linking two sign-ins (phase 2) must first settle this.** |
| **N14 · Unsharing** | Moving a person or removing a domain **takes them out of the old company's groups in the same commit** and asks: **unshare their tickets (the default) or keep them shared.** Staff who may change a ticket can also unshare that one ticket. How it takes effect at once: §4. | Correcting a mistake really ends the exposure. |
| **N15 · Limit on moves** | One person may make **20 moves an hour and 100 a day on colleagues' tickets.** After that: 429 `rate_limited` with `Retry-After`, nothing written. Moves on their own tickets don't count and aren't stopped. Replies stay under the general limit. How it counts: below. The numbers are Security's proposal, not measured. | Someone who left, or a stolen session, can't cancel a company's tickets by script. |

**How N15 counts.** In memory, in `nava-core`, with the same `ratelimit.Window` as the limit on raising tickets, and no new table. The key is tenant and person, so a new session or another browser doesn't start a new count. A place is taken before the write and given back if the move fails, so parallel requests can't pass the limit.

| Event | What happens to the limit |
|---|---|
| Several copies of the API run | Each copy counts for itself. With `n` copies, one person can make at most `20 × n` moves an hour and `100 × n` a day |
| A copy restarts | Its counts start again at 0. That adds at most 20 for the hour and 100 for the day, for each restart |

**What that means for Security:** our compose set-up runs one copy. With 3 copies and no restart, someone who left can make at most 300 moves in the 24 hours their code lasts. Without the limit it could be thousands. An outside user has no intended way to restart the API. This is the same weakness as RR8 of ADR-017, and it is RR31.

**If Security doesn't accept it,** the exact version is one table with a counter for each person and hour, raised in the move's own transaction. It costs one more write for each such move, a purge, and a new Postgres review. I don't recommend it for release 1, because the limit is there to stop thousands, not the 101st.

**`K` is set only if all of these hold:**

- the tenant's and the company's sharing are on, and the company is enabled;
- the person is in at least one group of this company that has a right;
- **no unsharing is in progress for this company** (§4);
- **and one of these:**
  - they signed in through a connection that belongs to this company;
  - they used an emailed code, `external_session.created_at` is less than 24 hours ago by the database's clock, and their address is at a domain this company has now.

Otherwise the person sees only their own tickets. `GET /me` then says why, and the page offers a new code. **Someone invited at a private address can't be a member.** Allowing that would have no time limit, so it needs the owner's agreement.

```mermaid
flowchart LR
  A["Tenant: company_sharing on"] --> S{"Raised by the requester,<br/>and all on?"}
  B["Ticket type: company_shared"] --> S
  C["Company: share_tickets on"] --> S
  S -->|yes| T["Ticket gets the company's stamp"]
  S -->|no| N["No stamp, requester only"]
  T --> R{"On each request:<br/>all of N2 holds?"}
  R -->|yes| V["Member can do what<br/>their groups allow"]
  R -->|no| O["Requester only"]
```

## 4. Who is in a company, and what happens when that changes

Today a wrong company does little harm: only the off switch uses it. With sharing, it decides who reads a person's tickets.

| Way in today | Risk with sharing | Rule |
|---|---|---|
| **Company sign-in** through that company's own connection | Lowest: the company's own system vouches for the person, and the domain must be the company's | Unchanged |
| **Company sign-in** through the tenant's own connection | None: the person gets no company | Unchanged |
| **Email domain** | Public or shared domains put strangers together. A tenant can accept `gmail.com` if it allows public domains | **Sharing can't be on for a company with a public mail domain, nor can one be added while it is on** (422 `public_domain_shared`). The list is `PublicMailDomain`, 33 names in code, so it isn't complete: RR22 |
| **Invitation** | The invitation's company wins over the domain's. An invitation to someone who already signs in **doesn't change their company**, so the screen can say Acme while the record doesn't | An invitation that names another company than the person's own is refused, 409 `other_company` |

**One fault to fix first.** When a domain is removed from a company, its people go back to waiting for approval but **keep `customer_id`** (`removedDomainSQL`, `customers.go:183`). Once approved again, they would still count as that company's. So removing a domain also does this, **only for people whose company is the one being edited**:

- takes everyone at that domain out of that company's groups;
- clears the company of everyone there who has no personal invitation naming that company.

Someone at `acme.com` who was invited to Globex keeps Globex. Ending sessions stays as it is today.

**People already affected:** a migration clears the company of anyone whose saved domain that company no longer has, unless a personal invitation names it. It must check how many rows it saw, because row-level security hides rows from the migration role and would make it do nothing silently. **This fix is separate from sharing, can start now, and must be live before any ticket can be stamped.**

### Unsharing takes effect at once

Clearing the stamps of many tickets takes several batches, because each needs an audit entry. Until the last one, the wrong colleagues could still read and answer the rest. So **the company's whole sharing pauses first**:

1. In one transaction, the change of company or domain is saved with one row per person in a new table `external_unshare`, and an outbox message.
2. **From that commit, `K` is empty for every member of that company's groups.** On their next request they see only their own tickets.
3. The worker clears the stamps where the requester is that person and the stamp is that company, in batches, one audit entry each. Running it twice changes nothing more.
4. When none is left, it deletes that person's row. Sharing resumes when the company has no rows left.

**Three rules for the pause (Security):**
1. **A job deletes only the row of the person it has finished.** Sharing resumes when the company has no rows left.
2. **The final check covers every ticket type,** including ones not shared now. Otherwise, a type switched off during the cleanup could show those tickets when it is switched on again.
3. **The final check and the delete run in their own transaction, after the last batch commits.** The transaction takes the lock first, then checks in a new statement. Otherwise the check could miss a ticket committed while it waited for the lock.

```mermaid
sequenceDiagram
  participant A as Administrator
  participant C as nava-core
  participant W as Worker
  participant M as Acme's IT team
  A->>C: Bob belongs to Globex, unshare
  C->>C: one commit: new company, unshare row, outbox message
  M->>C: next request
  C-->>M: own tickets only
  W->>W: clear Bob's Acme stamps in batches
  W->>W: none left, delete the unshare row
  M->>C: next request
  C-->>M: Acme's tickets again, without Bob's
```

- **No time limit has to be accepted for the exposure.** What the batches cost is a pause for that company's groups. I have no measurement of its length. If the job stops, the pause lasts and nothing leaks. An alert fires when an unshare row is 15 minutes old.
- **A job that has stopped for good is started again.** The outbox relay gives up on a message that has failed for 24 hours (`MaxRedeliveryAge`), and the administrator can't start the job a second time (409). So:
  > The row, not the message, is the record of work to do. A scheduled check starts the job again for every `external_unshare` row older than 15 minutes that has no running job. Running it twice changes nothing. The alert reads the age of the oldest row and is not raised by the job itself. An erasure refused by this row is reported as "waiting for unshare", with the row's age, not as a plain failure.
- **A ticket raised at the same moment can't slip through.** A stamped create, and a requester change on a stamped ticket, take a new shared lock for the tenant before reading the company. The move, the domain removal and step 4 take it exclusively. It is **not** the existing `external_access` lock: publishing a ticket type holds the type's row when it takes that one, and could then deadlock with a create.

**Three rules for the lock (Postgres, tested):**
1. The move and the domain removal take the new lock **before** `external_access`, as their first lock.
2. Step 4 runs in its own transaction and changes no ticket. The last batch commits before it.
3. The write code takes the lock in one statement and reads the company in the next. The trigger function stays `VOLATILE`.

- **One ticket:** staff unshare it in one ordinary write, with no pause.
**The lock order for changing groups (Postgres, tested):**

> A change to a group, its rights or its members doesn't take the sharing lock or `external_access`. It locks, in this order:
> 1. the ticket types it names, `FOR KEY SHARE`, ordered by id;
> 2. the company's row, `FOR NO KEY UPDATE`.
>
> Only then, in a new statement, does it check the limits, the person and their domain. Moving a person locks their `external_identity` row `FOR UPDATE` before it deletes memberships.

`FOR UPDATE` on the company's row would deadlock with a move and make every stamped create of that company wait. Publishing a ticket type holds the type's row and waits for `external_access`, so a group change must take the type first and `external_access` not at all.

- **Adding someone to a group while they are being moved** can't leave them in the old company's group. The move locks the person's `external_identity` row `FOR UPDATE`, then deletes their memberships, then changes the company. Adding a member waits for that row through its foreign key, and then fails with 409 `not_in_company`.

| Event | Tickets already raised | New tickets |
|---|---|---|
| Moves to another company, or their company is corrected | **Unshared, unless the administrator chooses to keep them.** The person still sees their own | The new company's |
| Their domain is removed from the company | The same choice, the same default | Not shared, until an administrator gives them a company |
| Leaves the company (administrator disables them) | Stay shared with the company's groups | None |
| Changes employer and signs in with a new address | They are a new person (D3 of ADR-017) and see none of the old ones | The new company's |
| Has no company | Not shared | Not shared, until an administrator gives them one |
| Asks staff, who raise the ticket for them | – | Not shared (N3) |
| Taken out of a group, or the group loses a right or is deleted | Applies to their next request | No change |
| A new group, or a new right | Also covers tickets that are already stamped. Their requesters saw the notice | Covered |
| Company sharing switched off, then on | Hidden from groups while off. Stamped ones come back | Those raised while off are never shared |
| Staff change the requester to a colleague at the same company | Stay shared | – |
| Staff change it to anyone else | Stamp cleared for good, even if they change it back | – |

A company sign-in person can only be given their own connection's company (409 `other_connection`).

**Tickets that exist today are never shared, and we don't backfill.** Their requesters weren't told. A backfill would also need one audit entry per ticket, because every change to a ticket's owner columns must have one (`records_audit_commit_check`).

**How fast:** a change applies to the next request. A request already running finishes with the access it started with. For a reply or a move, that is the same as if it had come just before the change.

## 5. The three points the owner confirmed

**The owner agreed to all three on 2026-12-28.** The last column stays as a record of what another answer would have meant.

| Question | Agreed | What another answer would change |
|---|---|---|
| **Which tickets does a group see?** | **All its company's shared tickets** of the types it is given | **Only those its own members raised:** below |
| **What does "edit" include?** | **Reply, and reopen or cancel,** as two separate rights | **Changing fields too:** `patchRecord` must first be opened to outside users for their own tickets, with its own field list and tests. That amends E1-6 and is a design of its own. The group right would then be a fourth column |
| **Limit the tenant's staff to some companies?** | **Not in this design** | **The same data supports it only in part.** Staff rules would need a new test, "the ticket's company is …", in the rule format, its publish check and its database check. The stamp isn't enough, because it is empty for unshared tickets. That needs a second column that always holds the requester's company. It should be its own design |

**If a group sees only its own members' tickets,** the company arm gets one more condition, for all three rights:

```
shared_customer_id = K AND T ∈ See AND requester_id ∈ (members of my groups that have the right on T)
```

| What | Effect |
|---|---|
| **Stays the same** | The stamp, the triggers, the pause, the lock, the tables, the three rights. The ticket still stores no group, because a person can be in several |
| **Changes in meaning** | The group follows its members. When Bob leaves the IT team, the team loses his tickets; when he joins, it gets his stamped ones. It never reaches outside the company, because the stamp still applies |
| **Changes in the code** | The sets become pairs of type and people. Each request reads the members of the caller's groups, up to an agreed maximum |
| **Speed** | A list of many people's tickets, sorted by date, can't be read in order from one index. Postgres would sort, or merge one read for each person. **This needs its own spike case and may need another index or a small maximum group size.** It is the main cost |
| **Reviews** | Postgres and the Technical Architect for the new condition |
| **Later instead of now** | Possible without converting data, as a setting on each group: "all tickets" or "only our own". Existing groups would stay on "all" |

I recommend "all the company's tickets" first. It answers the request, and "only our own" can be added.

## 6. Data and API

| Object | Change |
|---|---|
| `records` | `shared_customer_id uuid NULL`, with its foreign key `(tenant_id, shared_customer_id)` to `external_customer` in the same statement. Added to the columns the audit commit check watches. Nothing is rewritten. `nava_app` and `nava_worker` may update it |
| `records` indexes | Two, built online, both `WHERE shared_customer_id IS NOT NULL`: `records_list_shared_customer (tenant_id, entity_definition_id, shared_customer_id, updated_at DESC, id DESC)` and `records_list_shared_customer_state (…, shared_customer_id, state DESC, updated_at DESC, id DESC)`. About 95 MB for 500,000 stamped tickets (Postgres's estimate); unstamped ones add nothing |
| `records` statistic | MCV on `(entity_definition_id, shared_customer_id)`, as `records_acl_group_mcv` does for groups. Without it the planner counts the empty share twice and expects too few rows |
| `records` triggers | Below |
| `external_customer` | `share_tickets boolean NOT NULL DEFAULT false` |
| `external_customer_group` | Primary key `(tenant_id, id)`, **`customer_id uuid NOT NULL`**, `name`, `version`. Foreign key `(tenant_id, customer_id)` to `external_customer`. Unique on `(tenant_id, customer_id, lower(name))`, and on `(tenant_id, id, customer_id)` as a target. `customer_id` can't be updated |
| `external_customer_group_member` | Primary key `(tenant_id, group_id, principal_id)`, **`customer_id uuid NOT NULL`**, `added_by`, `created_at`. Foreign keys `(tenant_id, group_id, customer_id)` to the group and `(tenant_id, principal_id, customer_id)` to `external_identity`. Index on `(tenant_id, principal_id)` for the session check. **`NOT NULL` matters:** PostgreSQL skips a foreign key when one of its columns is empty, so a member of another company would be accepted |
| `external_customer_group_right` | Primary key `(tenant_id, group_id, entity_definition_id) INCLUDE (can_reply, move_states)`, so the session check reads the index only. `can_reply boolean NOT NULL DEFAULT false`. **`move_states text[] NOT NULL DEFAULT '{}'`**: the target states; empty means no right to move. The row itself is the right to see. Foreign keys `(tenant_id, group_id)` to the group and `(tenant_id, entity_definition_id)` to `entity_definitions`. `CHECK`: at most 20 states, none empty (`NULL`), and at most 1,000 bytes together, measured with `octet_length`, not in characters, so the row always fits in the index. **Table settings:** `autovacuum_vacuum_scale_factor = 0`, `autovacuum_vacuum_threshold = 100`, and the same two values for inserts (`autovacuum_vacuum_insert_…`). With the defaults, the index alone isn't enough for a long time after an edit |
| All three | `FORCE` row-level security, `tenant_id` first. `nava_app`: SELECT, INSERT, UPDATE of `name`, `version`, `can_reply` and `move_states`, DELETE. `nava_portal`, `nava_worker`: nothing. `nava_erasure`: `SELECT (tenant_id, principal_id)` and DELETE on members, before it deletes the identity |
| Limits | 50 groups in a company, 10 groups for a person: 409 `group_limit`. **20 ticket types in a group,** the number the spike uses: 422 `too_many_types`. Checked under the locks of §4. Not measured for speed yet |
| `external_identity` | Two unique keys, built online: `(tenant_id, principal_id)` for N13, which replaces the index `external_identity_principal`, and `(tenant_id, principal_id, customer_id)` as the target of the member key. `nava_app` may update `customer_id`. `nava_worker` may read it |
| `external_unshare` | Primary key `(tenant_id, customer_id, principal_id)`, `requested_by`, `created_at`. Foreign keys `(tenant_id, customer_id)` to `external_customer` and `(tenant_id, principal_id)` to `external_identity`. `FORCE` row-level security. `nava_app`: SELECT, INSERT. `nava_worker`: SELECT, DELETE. **`nava_erasure`: nothing.** Deleting the row early would resume sharing while tickets are still stamped. So while it exists, the foreign key refuses to delete the person's identity, and the erasure job tries again after the cleanup |

**The triggers on `records`** (one design for Security's B2 and Postgres's B1). Both act only on stamped rows, through their `WHEN`, and take the lock of §4 before looking anything up:

| When | Rule |
|---|---|
| `BEFORE INSERT`, stamp not empty | Refuse unless `created_by = requester_id` and that person's `external_identity.customer_id` is the stamp |
| `BEFORE UPDATE`, stamp set to a new non-empty value | Refuse |
| `BEFORE UPDATE`, requester changed and the stamp still there | Empty the stamp unless the new requester's `customer_id` is the stamp |

They run as the caller, under row-level security, with one lookup by `(tenant_id, principal_id)`. **An empty value is a failure:** the checks use `IS DISTINCT FROM`, because `IF NOT (created_by = requester_id)` does not run when the requester is empty. The function is `VOLATILE`.

**Order:** migration first, then the code. **Rolling back the code is safe for tickets:** the older version ignores the column and shows less, and the trigger clears the stamp if it changes a requester. One step remains by hand: a domain removed while the older version ran did not unshare anything, so remove it again afterwards or unshare those people.

| Operation | Change | Scenarios beyond the standard set |
|---|---|---|
| `GET/PUT /tenant/settings/external-access` | `company_sharing`; `company_shared` per type | Off: a member's next request shows only their own tickets |
| `POST /external-customers`, `PUT /external-customers/{id}` | `share_tickets`; `removed_people: unshare` (default) or `keep` | 422 `public_domain_shared`, both ways round |
| `GET`, `POST /external-customers/{id}/groups` (new) | List, create: `name` and `rights`, a list of `{entity, reply, move_to: [states]}`. An entry means see | 409 `group_name_taken`, `group_limit`; 422 `type_not_shared`, `too_many_types`, `too_many_states`, an unknown type, or a state that the type doesn't have. A replayed create makes one group |
| `GET`, `PUT`, `DELETE /external-customers/{id}/groups/{group_id}` (new) | `PUT` replaces name and rights, with `If-Match`. `DELETE` removes members and rights too | 404 for another company's or tenant's group; 412; a right taken away: the member's next request loses it |
| `PUT /external-customers/{id}/groups/{group_id}/members/{user_id}` (new) | Add a member | 200; a replay writes one audit entry; 409 `not_in_company`, `not_active`, `not_company_address`, `group_limit` |
| `DELETE` on the same path (new) | Take them out | 204, also when they weren't in it |
| `GET /external-customers/{id}/groups/{group_id}/members` (new) | The members, in pages, in the order of the primary key. Each with name and state, so the screen shows that a disabled person is still a member and gets the rights back when enabled | 404 for another company's or tenant's group; a cursor from another group is 400 |
| `PUT /external-users/{id}/customer` (new) | Set or clear a person's company; `tickets: unshare` (default) or `keep` | Leaves the old company's groups in the same commit. 409 `other_connection`, or `unshare_in_progress` while an earlier change is still being cleaned up; a replay starts one job; 404 for another tenant's person or company |
| `POST /external-invitations` | – | 409 `other_company` |
| `POST /records/{entity}/{id}:unshare` (new) | Staff who may change the ticket. Nobody can share it again | As `patchRecord`: 404, 403, 412. A replay, or a ticket with no stamp: 200, nothing written |
| `GET /me` | `company: {name, access}`, where `access` is `none`, `yes`, `code_needed` or `paused`; only while sharing is on for that company | Absent for guests. No group names |
| `GET /records/{entity}` | Optional `view=mine` or `view=company`, which only ever narrows. **While the company arm is in the list, only `updated_at` and `state` can be sorted by,** both ways; anything else is 400 `sort_not_available`. `view=mine` keeps every sort | `view=company` with no `K`: empty list, count 0 |
| `GET /records/{entity}/{id}` | `shared_with`: the stamped company's name, for its requester, group members and staff; `requester_label` on a company ticket; `can_reply` for an outside user | No ids. `can_reply` equals what the next operation does |
| `POST /records/{entity}/{id}/comments` | §2, reply | See only: 403, nothing written. With reply: 201, author is the member. Unshared, other company: 404 |
| `GET`, `POST /records/{entity}/{id}/transitions` | §2, reopen and cancel | See or reply only: empty list, and 403 on a try. With move: exactly the states on the group's list that a transition rule allows. A state that isn't on it: 403. The 21st move in an hour on colleagues' tickets: 429, the ticket is unchanged, and a move on their own ticket still works. With move but not reply: a comment in the body is 403, and the state doesn't change |

The standard set for each: every documented status, invalid input writes nothing, a replay writes once, another tenant is refused. No new operation is marked `x-nava-external`.

## 7. Speed: a `Design spike` is needed first

**Yes. It could change an index and the list API, so it runs before any build story. It needs a CPU slot from the owner, and I haven't run it.**

What we know: a similar two-branch list took 2.0 to 4.0 ms, against 38 to 166 ms as an OR (`docs/data/records-list-indexes.md`). That was for people with at most 5,568 tickets. In the same file, a state filter on a large group took 192.6 ms until it got its own index. From that plan, Postgres calculates about 320 ms for one page with rev 0's single index and a rare state. So both indexes are now part of the design, and the spike tests them.

**What it times:** `store.List` and its count as `nava_app`, under row-level security. **The SQL must come from the engine** through a golden test on the Technical Architect's prototype, not from the text of this RFC.

**Data:** 1,000,000 tickets in one tenant and 1,000,000 spread over 99 others. In the large tenant, 500,000 are stamped, **all created after the unstamped ones**, as they would be in real use. One company has 200,000, twenty have 10,000 and 1,000 have 100. The member has 50 of their own. The statistic is in place. These sizes are my assumption of a large case, not a measurement of any customer.

| # | Case | Passes if | If it fails, the design changes |
|---|---|---|---|
| 1 | Companies with 200,000, 10,000 and 100 tickets; default order; pages 1 and 20; count | Page and count p95 ≤ 50 ms each. No sort inside a branch for the largest. Page ≤ 1,000 buffers, count ≤ 2,500. Row estimate within 10 times | `view` becomes required: no combined list |
| 2 | 200,000 company: sorted by `state` and by `updated_at`, both ways; state filters matching 50%, 1.6% and 0.1% | p95 ≤ 50 ms | That sort or filter is refused for the company arm, or the index changes |
| 3 | A state rule matching 1 in 1,000, and a group rule matching 1 in 1,000 | State: page and count ≤ 150 ms. Group: the count stops at 170 ms; page time is recorded, not judged (RR26) | The state index changes |
| 4 | Creating stamped and unstamped tickets, before and after, with the trigger, the lock and the lookup. **Also a move on a stamped ticket,** which writes to both new indexes | From `EXPLAIN (ANALYZE, WAL)` without full-page images: stamped at most 700 bytes more, unstamped at most 2% more. p50 at most 1 ms higher, for a move too | An index is dropped or merged, or the check moves out of the trigger |
| 5 | Case 1 with 20 readers at once | p95 ≤ 150 ms | As case 1. A company may put everyone in a group, so many readers at once are likely |
| 6 | The session check for a person in no group, in 1 and in 10 groups, **each group with 20 types** | At most 0.5 ms more at p50 and 1 ms at p95. **Two sizes: 5 states of about 9 bytes, at most 50 more pages; and the cap, 20 states and 1,000 bytes, at most 130. Both are measured after a vacuum and must meet the same time limits. The cap is also timed right after an edit; that is recorded, not judged** | Fewer groups for a person, or fewer types in a group |

Cases 1 to 5 and their limits are the Postgres specialist's. Case 6 and the move in case 4 follow Postgres's review of rev 2. For 10 groups with 20 types, Postgres counted 39 more pages with 5 states of 9 bytes and 79 to 86 at the cap, after a vacuum. Right after an edit it was up to 321, because Postgres then also reads the table. The spike's own issue states cores and duration when it asks for the slot.

## 8. Options considered

| Option | Why it lost |
|---|---|
| **The ticket follows its requester:** join to the person's current company on each read | When someone moves from Acme to Globex, all their Acme tickets open to Globex's groups. It also needs a join in every list and count |
| **Stamp every ticket, and share those created after a start date** | After an off and on again, one date either exposes tickets raised while sharing was off or hides older shared ones. The list must also skip every older ticket. Its advantage, a company on every ticket, matters only if staff are to be limited |
| **While old tickets are being unshared, hide only that person's** | Every list would need one more condition per person. Removing a domain can affect thousands, so the condition could grow without limit. Pausing the company needs no change to the list |
| **Accept a stated delay while the batches run** | It leaves an exposure we already know about open, and its length depends on how busy the worker is |
| **A foreign key from the ticket to the requester's company, instead of a trigger** | It would refuse to move a person while any of their tickets is stamped, even when the tickets are meant to stay shared, and it would block erasure |
| **Stamp tickets staff raise for a customer** | The customer wasn't shown the notice. **Revisit** if tenants log many tickets by phone |
| **Use the staff groups for customers** | Groups there carry staff rights, come from the tenant's staff directory, and can be named in every access rule. One wrong rule would give customers staff access. The database refuses outside users in them (`group_members_insert`, `org_unit_members_insert`), and that stays |
| **Managers who can only read** (rev 1) | The owner asked for replies and edits, by ticket type. One group with *see* on every type gives the same result |
| **Fixed roles, such as "viewer" and "editor"** | They can't say "see incidents, answer billing", which is what the owner asked for |
| **A yes/no right to move** (rev 2) | A rule published later would silently give existing groups more power |
| **Count moves in the database** | Exact, but it adds a table, a write for each move and a purge, to stop a flood that the simple count also stops (N15) |
| **One right to act instead of two** | Answering a colleague's question is harmless next to cancelling their ticket |
| **Let `write` rules count for colleagues** | A wide `write` rule meant for own tickets would allow every move (§2) |
| **Save the group on the ticket** | A person can be in several groups, and changing a group would mean rewriting tickets |
| **Write one share per ticket and member** (`record_shares`) | A new member at a company with 200,000 tickets needs 200,000 rows, and removing them takes as many deletes. Shares were also the slowest part of the list (`records-list-count.md`) |
| **Let the tenant write a rule "my company"** | Forgetting the rule shows nothing, and a wrong one could widen access. The floor must not depend on a tenant's rule |

| **The customer's own administrator manages the groups** | An outside user could then give others access, so it needs its own screens, limits and abuse review. The table is ready: `added_by` can hold an outside user. **Revisit** when a tenant has more companies than its administrators can manage |
| **Sharing one ticket with a person, now** | It needs a third arm on `record_shares`, a way to name someone without revealing who is registered, and an end date. It shares no code with company sharing beyond the floor. **Revisit** when a tenant asks for partners |

## 9. Invariants

| Invariant | Effect |
|---|---|
| I1 tenant wall | Holds. Every new key starts with `tenant_id`, so a stamp, group or member can't point at another tenant. **Between two companies of one tenant the wall is the floor, not row-level security.** That is already so between two customers today |
| I2 tenant source | Unchanged: the session row |
| I3 roles | Holds. `nava_worker` gains reading `customer_id`, clearing the stamp and deleting finished unshare rows. `nava_portal` gets nothing new, so the sign-in service can't make a member |
| I4, I6, I7 | Hold. The stamp is written in the one write pipeline, in the ticket's own transaction. Unsharing starts from the outbox and can safely run twice |
| I5 one access layer, inside the query | Holds. One planner, one floor for each operation, SQL and Go from the same tree |
| I8 | Holds. Configuration only |
| I9 | Unchanged |

## 10. Risks and accepted residuals

| # | Risk | Owner | Revisit when |
|---|---|---|---|
| **RR20** (Low) | A member who leaves, when only their company knows, keeps seeing its tickets, **and answering or cancelling them if the group may,** for up to 8 hours after company sign-in, or 24 after a code. While their company mailbox still works, they can get new codes. Security accepts both times, with the limit of N15. Taking them out of the group ends it at once | Security & Multi-Tenancy Reviewer | A customer needs less |
| **RR21** (Medium) | A member's mailbox given to someone else opens the company's tickets, with the member's rights (RR2, larger) | Solution Architect | A tenant with sensitive tickets. Company sign-in avoids it |
| **RR22** (Medium) | An accepted domain can belong to several organisations, such as a group of companies or an internet provider our list doesn't name. A stranger's tickets would then be stamped for the wrong company. They see no one else's tickets unless an administrator puts them in a group, but members see theirs, and may answer or cancel them, until an administrator corrects it | Solution Architect | First report, or before joining a group is ever automatic |
| **RR23** (Low) | Groups see no tickets from before sharing, none that staff raised, and none that staff moved to a colleague from outside the company | Technical Lead | First request for older tickets: an audited, explicit job |
| **RR24** (Low) | A ticket may name other people in its text. A member reads it as written | Tenant | A tenant objects. It can leave that ticket type unshared |
| **RR25** (Low) | Correcting one person's company pauses sharing for that whole company until the job ends. If the job stops, it stays paused | Technical Lead | The alert fires, or a tenant complains |
| **RR26** (Low) | With a rule few of the company's tickets match, other than on state, a page can be slow. The estimate for reading a company's 200,000 tickets is about 1.3 seconds | Postgres & Data Modeling Specialist | Spike case 3, or a slow-query report |
| **RR27** (Low) | Someone who opened the form before sharing was switched on sees the notice only once the ticket is raised | Technical Lead | A tenant objects. Staff can unshare the ticket |
| **RR28** (Medium) | A colleague answers wrongly or cancels a ticket its requester still needs. The requester sees who did it, can reopen it if the tenant's rules allow that, and gets a mail once S73 is built | Solution Architect | A tenant reports it |
| **RR29** (Low) | A group may make moves other than reopening and cancelling, such as approving for a colleague, **if an administrator chose that state for it.** Security accepts this for chosen states | Security & Multi-Tenancy Reviewer | A tenant uses such a state on a shared type |
| **RR30** (Low) | A new member or group also sees tickets raised before it existed, if they are stamped | Solution Architect | A tenant objects |
| **RR31** (Low) | The limit on moves is counted in each copy of the API and starts again when it restarts (N15) | Security & Multi-Tenancy Reviewer | More than 3 copies run, or a report of misuse |

## 11. Tests that prove it

All run over HTTP against PostgreSQL unless stated. "Everywhere" means the list, its count, one ticket, comments, history, a linked ticket in history, and the explainer, and all must agree.

| # | Test | Catches |
|---|---|---|
| **CI-C1** | Acme and Globex in tenant A, and a company in tenant B. A member of an Acme group sees Acme's stamped tickets of the group's types and their own, and nothing else, everywhere | A leak between companies or tenants |
| **CI-C2** | CI-C1 with the rules "everyone may read", "the requester may read", both in both orders, and one with a state condition. The SQL and Go answers agree for each row. Mutants that must fail: company arm inside the OR; floor added after `AllRows`; `P` used instead of `P′`; **today's `oneBranch`, which merges the two arms and loses the member's own tickets**; `P′` that leaves "requester is Bob" on the real row. `oneBranch` run twice gives the same result. A rule naming `shared_customer_id` is refused by the planner, at publish and by the database | A tenant's rule widening the floor |
| **CI-C3** | With an open session, take the person out of the group, then separately remove the right, delete the group, switch off the type (with tickets already stamped), the company's sharing, the tenant's sharing and the company: the next request no longer shows the ticket, everywhere. A page cursor from before gives nothing either. **Emailed-code session at 23 hours: company tickets; at 25: own only, and `code_needed`. Private address: never. Domain removed during the session: own only** | Access that outlives its removal |
| **CI-C4** | Bob is corrected from Acme to Globex. **With the worker stopped, Acme's member already gets 404 on all his tickets, also when replying or cancelling**; after the job, still 404 on his, and 200 on other colleagues'. Globex's member sees none of the old ones and all the new. With `keep`: Acme's member still sees the old ones and Bob sees the notice on them. The job stopped halfway and run again gives the same result, one audit entry per ticket. A ticket raised at the same moment as the move is not left stamped, whichever commits first. **Erasing Bob before the cleanup has finished is refused, and sharing stays paused. No deadlock, forced three times each: a group change against publishing a type, against an edit of the company, and against a move of the person.** Adding them to a group at the same moment leaves no membership in the old company, whichever commits first. Moving a member takes them out of Acme's groups in the same commit, and their open session loses `K`. Correct Bob and Carol and let only Bob's job finish: Acme's member still gets 404 on Carol's tickets, and `GET /me` still says `paused`. Switch a type off during the cleanup and on again afterwards: none of Bob's tickets appear. **Mark the outbox message dead: the scheduled check starts the job, the row goes away, sharing resumes, and Bob's erasure then succeeds** | The wrong company after a move; a cleanup that never ends |
| **CI-C5** | Staff move a stamped ticket to a Globex person, to staff and to a guest: the stamp is empty and no member of either company sees it. Moved back: still empty. Moved to an Acme colleague: kept. The same through a workflow step, and with an update that leaves the stamp alone, as older code would. A ticket staff raise for Ana has no stamp. Unsharing one ticket hides it on the next request | Tickets crossing companies |
| **CI-C6** | **Every combination of rights** (none, see, see and reply, see and move, all) × every operation (see, reply, each move, a move with a comment, change fields) × whose ticket (own, colleague's, other company's), over HTTP. Only the allowed cells succeed; a refused one writes nothing. The allowed moves listed, `can_reply` and the answer to the real request agree. **A state added later:** give the right, then publish a rule for a new state: the move isn't listed, and a try is 403. **A listed state that the model doesn't have** gives nothing, and publishing a type without a listed state is refused. **Limit:** the 21st move in an hour and the 101st in a day are 429 with the ticket unchanged; own tickets still work; a failed move doesn't count; 30 at once let 20 through. **Mutants that must fail:** `CanTransition` without its read check, reached directly; the arm of *see* used for `transition`; `AddComment` without its check; a `write` rule counted for a colleague's ticket; an operation unknown to `floor()` that gets the arm. No `internal` comment anywhere, whatever the rules grant | A right to see that lets someone act; staff notes leaking |
| **CI-C7** | A guest's ticket, before and after it is claimed by an Acme person, never has a stamp and no group sees it. A guest is never a member. CI-X29 (the guest floor) still passes | Guests' tickets shared |
| **CI-C8** | Remove a domain, approve a person again: they have no company and no group, and their next ticket has no stamp. Personal invitation naming the company: they keep the company, not their groups. **Someone at `acme.com` invited to Globex keeps Globex.** People already affected before the fix are cleared by the migration, which fails if it can't see the rows | The fault in §4 |
| **CI-C9** | Tickets raised before sharing, while it was off, or of an unshared type have no stamp and never appear to a group, also after it is switched on again | Sharing without notice |
| **CI-C10** | In the database, **as `nava_app` and as `nava_worker`**: creating a ticket stamped with a company that isn't the requester's, or raised by someone else, and setting or changing a stamp are refused. A changed requester empties it. An empty requester: refused on create, stamp emptied on update. Mutant that must fail: the trigger function as `STABLE`, which waits for a move and then accepts the old company. As `nava_app`: a member from another company, **a member or group with an empty company**, a group of another tenant, a right on another tenant's type, a guest as member, 21 states or an empty one, a group moved to another company, and a second identity for one person are refused. As `nava_portal`: no access to the three group tables | A bug in our code |
| **CI-C11** | Names: a colleague shown, to members and to the requester; one who has since left is "Another person", with no address; staff show the support name; no id in any answer. History shows an outside user nothing about the stamp, and no empty entry | Personal data leaking |
| **CI-C12** | A customer with no `K`: SQL snapshots unchanged. `EXPLAIN` of the member's list uses the requester index and the new ones. A forbidden sort is 400. A count past its limit is "unknown" and the page is still returned | A change for everyone else; a slow list |
| **CI-C13** | On a stamped ticket, a staff reply, a state change and a requester's reply send the members no mail. The list of operations marked `x-nava-external` equals the agreed one | A new way out for ticket data |
| **CI-C14** | Ana in two groups gets the sum of their rights, for each type separately. A right on one type gives nothing on another. A type switched off gives nothing in any group; on again, the rights are back. Someone in no group sees only their own. **A person in 10 groups still gets one session row. `Principal.Groups` stays empty with any number of customer groups.** Someone disabled and enabled again has their groups back. A staff rule can't name a customer group, and a customer group never appears in a staff group list | Rights leaking between types or groups |

## 12. Open questions

**None.** The owner answered three (§5), and the reviewers approved rev 3 (§16).

**Order of work I suggest to the Technical Lead:**
1. The fault in §4 with its migration. It can start now.
2. The spike.
3. The column, triggers, stamp, all three floors and the check in `AddComment`, **in one PR**, because each is unsafe without the others.
4. The administrator's part (groups, rights, members) and unsharing.
5. The screens, after the UX Design Lead has drawn them.

Nothing can be switched on until all of it is in.

## 13. Response — round 1 (about rev 1)

*This is the record of rev 1, with its words. "Manager" is now "member of a customer group".*

**All nine blocking items are accepted.** None is rejected or deferred.

| Item | Answer | Where |
|---|---|---|
| **Technical Architect F1** | Accepted as proposed: one branch per arm, the same result when run twice. An explicit arm id replaces the prototype's key by column name | §2, CI-C2 |
| **Security B1** | Accepted: company connection, or a code within 24 hours at a domain the company has now. A private address can't be a manager, and can't be marked as one | N2, N6, RR20, CI-C3 |
| **Security B2, Postgres B1** | Accepted, designed once. It also refuses a stamp on a ticket someone else raised | §6, N4, CI-C10 |
| **Security B3** | Accepted: unshare by default, one-ticket unshare, and a notice that follows the stamp | N9, N14, §4, CI-C4 |
| **Security B4** | Accepted: migration for people already affected, and only people of the edited company | §4, CI-C8 |
| **Postgres B2** | Accepted: two indexes | §6 |
| **Postgres B3** | Accepted: `updated_at` and `state` only while the company arm is in the list. No third index | §6, CI-C12 |
| **Postgres B4** | Accepted: the count is always limited. The slow page is RR26 | §2, CI-C12 |
| **Postgres B5** | Accepted: data order, statistic, cases and limits | §6, §7 |

**The conflict between Security's B3 and the batches: hidden all at once.** The company's sharing pauses in the same commit as the correction and resumes when the last ticket is cleared (§4). Security has no delay to accept. The cost is the pause, RR25.

**Also settled**

| Item | Answer |
|---|---|
| **F2** | Accepted. Every requester test in `P′` is answered as if the requester were me, on a copy (§2) |
| **F3** | Accepted. The types shared now travel with `K`, and the arm is added only for them (N2) |
| **Two identities for one person** | One per person, by a unique key (N13). S72's test with two rows that disagree must change, because the database will refuse the second row |
| **Tickets staff raise for a customer** | Not stamped (N3), and the trigger refuses it |

**Other notes**

| From | Note | Answer |
|---|---|---|
| Technical Architect | F4, the trace | Accepted: shows `P′`, marked `via: company` (§2) |
| | F5, time the engine's SQL | Accepted (§7) |
| | Every place that builds a `Row` | Accepted (§2) |
| | CI-C13 and the sentence on `x-nava-external` | Accepted (§2, §11) |
| Security | Company sign-in people keep their connection's company | Accepted: 409 `other_connection` (§4) |
| | Hide the stamp in history | Accepted (§2, CI-C11) |
| | Comment check in the same PR | Accepted (§12) |
| Postgres | One query for bulk creates | Not needed: only tickets an outside user raises are looked up, one at a time |
| | Unshare by `records_list_requester`, one type at a time, in batches | Accepted (§4) |
| | Foreign key in the same statement | Accepted (§6) |
| | Unique keys built online, and `customer_id` kept in one | Accepted (§6) |

## 14. What changed in rev 2

| Part of rev 1 | In rev 2 |
|---|---|
| The stamp, when it is written, and that it is only ever cleared (N3, N4) | **Kept** |
| The database check, `IS DISTINCT FROM`, `VOLATILE` (§6) | **Kept** |
| The pause and Security's three rules (§4) | **Kept.** It now also stops replying and moving, because all three rights hang on `K` |
| The lock and Postgres's three rules (§4) | **Kept.** Replying, moving and changing a group don't take it: none of them writes a stamp or a person's company |
| Proof of belonging to the company, 24 hours (N2) | **Kept** |
| The reading floor, `P′`, one branch per arm (§2) | **Kept.** The set of shared types becomes the set `See` |
| The two indexes, allowed sorts, count limit (§6) | **Kept.** The spike gets case 6 |
| The fix for removed domains (§4) | **Kept,** and it also empties group memberships |
| Manager table and mark (N5, N6) | **Replaced** by three tables: groups, members, rights |
| "Managers only read" (N1) | **Replaced** by separate conditions for replying and for moves |
| Comment check: "must be the requester" | **Changed** to `CanReply` |
| Moving a manager: 409 | **Changed:** the move takes them out of the groups |
| Names, notice, audit (N8, N9, N11) | **Extended** to colleagues who act |
| Mail to the requester | **New:** also when a colleague acts, once S73 is built |
| RR28 to RR30, CI-C6 as a matrix, CI-C14 | **New** |

**Reviewed on 2026-12-28.** The Technical Architect approved. Security and Postgres asked for the changes in §15.

**Notes for the build from rev 1's re-check still apply.** The own arm may keep `P` instead of `P′`: on a ticket the caller requested, both give the same answer, and the SQL stays as it is today. Step 4's check goes through `records_list_requester`, one ticket type at a time, once without the lock and then again with it.

## 15. Response — round 1 of rev 2

**All four blocking items are accepted.** None is rejected or deferred.

| Item | Answer | Where |
|---|---|---|
| **Security B1** · limit on moves | Accepted with Security's numbers: 20 an hour, 100 a day, colleagues' tickets only. Counted in memory, with its limits stated | N15, RR31, CI-C6 |
| **Security B2** · target states instead of yes/no | Accepted. `move_states` replaces `can_move`. A state gives nothing until an administrator adds it | §2, §6, RR29, CI-C6 |
| **Postgres B1** · lock order for group changes | Accepted, word for word | §4, CI-C4 |
| **Postgres B2** · `customer_id` `NOT NULL` | Accepted, on groups and members | §6, CI-C10 |

**Where they affect each other**

| Question | Answer |
|---|---|
| Restarts and several copies | Each copy counts for itself, and a restart sets its count to 0. At most `100 × copies` a day, plus 100 for each restart. Security decides (N15) |
| Length of the list of states | At most 20 states and 1,000 bytes, in the key's `INCLUDE` (§6) |
| A listed state is dropped or renamed | Publishing refuses that today. If it is ever allowed, the old name gives nothing, the new one nothing until chosen, and the removal must also clean the lists (§2) |

**Non-blocking items, all taken in**

| From | Item | Where |
|---|---|---|
| Technical Architect | **T1**, as the CTO decided: the read check is part of `CanTransition` for outside users, and there is a mutant | §2, CI-C6 |
| | **T2**: transition plans are never merged with `oneBranch` | §2 |
| | **T3**: customer groups never enter `Principal.Groups` | N2, CI-C14 |
| Security, Postgres | Missing foreign keys: group to company, right to group and type, `external_unshare` to company. I added `external_unshare` to the person | §6 |
| | `FOR UPDATE` on the person's row during a move | §4 |
| Security | Disabled people keep their groups, and the screen shows it | §6, CI-C14 |
| Postgres | A paged list of members | §6 |
| | Erasure: `SELECT` on two columns of members. A person's `external_unshare` row is never erased early; erasure waits for the cleanup | §6, CI-C4 |
| | The session check must return one row | CI-C14 |
| | Spike case 4 also times a move. Case 6: 20 types in a group, p95, pages, and a new fallback | §7 |

**Added by me, so please look at it:** at most 20 ticket types in a group. Without it, the spike would measure a smaller case than the design allows.

## 16. After the last re-check

**All three reviewers approved rev 3 on 2026-12-28.** Added at their request, without another round:

| From | Added | Where |
|---|---|---|
| Postgres | Vacuum settings for `external_customer_group_right`; the cap counts bytes | §6 |
| | Case 6 has two sizes. Postgres corrected its own limit of 50 pages: it was meant for short lists | §7 |
| | A scheduled check restarts a cleanup that has stopped, and a waiting erasure is reported as such | §4, CI-C4 |
| Security, Technical Architect | The four notes below | here |

**Notes for the build**

- **Two limits, one move.** A try refused by the hourly limit doesn't use up the daily one, and the other way round.
- **The limit counts moves only,** never the list of possible moves. That list calls `DecideTransition` once per state, so the limit can't sit inside it.
- **`floor()` is given the target state for `transition`.** Today `plan()` doesn't receive it. Without a target there is no company arm.
- **The erasure job (Epic 30, not built) treats "waiting for unshare" as "try again later"** and reports the person who is still waiting.

Security also accepts that the list of states limits the target, not the starting state. A rule that later allows cancelling from one more state applies to a group that already has "cancel".
