---
type: rfc
id: RFC-059
title: "How people at one customer company see each other's support tickets"
status: FINAL (rev 1, approved by all three reviewers 2026-12-27; ADR-017-A1 is normative)
date: 2026-12-27
issue: TICK-1877
amends: "ADR-017 D8, D13, D14, E1-6, E1-7 (recorded as ADR-017-A1)"
---

# RFC-059: How people at one customer company see each other's support tickets

> **Invariants source.** The project description is empty, so the check against the project is **incomplete**. Checked against ADR-001 §1, I1 to I9 (§9).
> **Rev 1** answers round 1 of the reviews. §13 lists each item and where it is resolved. **All three reviewers approved rev 1.** What their re-check added is marked ▲ and listed in §14.
> **Code checked:** `main` at `f9db7ace`. `main` has since moved to `d956668a`, which changes none of the code cited here. The guest floor (TICK-1724) isn't on `main` yet, so it was read from `TICK-1507/s72-guest-tickets` at `d41ccf76`. This design builds on that version.
> **Number assumed:** RFC-058 is the highest I found in use.

**What changes:** a tenant can let named managers at a customer company read the support tickets their colleagues raise.
**Why:** a business customer often has several people raising tickets and one person who must follow them all. Today each person sees only their own.
**What you'll see when it's done:** an administrator switches sharing on for Acme and marks Ana as its manager. Bob at Acme sees a notice that Acme's managers can read what he raises. He raises a ticket, and Ana can open it but not change it. If the mark is taken away, she can't open it from her next click on.
**Codes used below:** *Tenant* = an organisation that uses our product. *Outside user* = one of its customers, signed in on its support page. *Customer company* = our record `external_customer`. *Guest* = someone who raised one ticket without an email address. *Requester* = the person a ticket is for. *Floor* = the condition added to every access rule for an outside user. *Arm* = one side of an OR in the floor. *Stamp* = the company id saved on a ticket. ADR-017 = the accepted design for outside users: D3 = identities are never linked by email, D8 = its floor, D9 = the operations and fields open to outside users, D13 = the customer company, D14 = its settings; E1, E4, E5 = its corrections; RR = its accepted risks. S72 = the guest story, S73 = email notices. I1 to I9 = the platform's invariants. CI-C*n* = this RFC's tests, N*n* = its decisions.

## 1. Summary

- **The floor gets a second arm, for reading only:** "I am the requester, **or** the ticket is stamped with the company I manage".
- **The ticket stores the company.** The stamp is written once, when a customer raises the ticket themselves and sharing is on. Later it can be cleared, never set or changed. The database enforces this too.
- **Managers only read.** Replying, reopening and cancelling stay with the requester. This needs a new check: today, anyone who can read a ticket can comment on it.
- **A manager must prove they still belong to the company:** by its own sign-in, or by a code to an address at its domain in the last 24 hours.
- **Correcting a person's company hides their tickets from the wrong manager at once,** before the cleanup of the tickets has run.
- **The tenant's administrator decides everything:** the tenant switch, the ticket types, each company, each manager. All are off by default. The customer's own administrator comes later.
- **One `Design spike` must run before any build story** (§7).
- **What we accept:** managers don't see older tickets, or ones staff raise for a customer. A manager who leaves keeps access for up to 8 hours after company sign-in, or up to 24 after a code.

## 2. The floor, as the exact condition

`me` is the caller. `K` is the company the caller manages, or nothing (N2). `P1, P2 …` are the tenant's own access rules that grant the operation.

| Caller | Operation | Condition |
|---|---|---|
| Guest, or a missing or unknown sign-in method | any | `requester_id = me AND created_by = me AND (P1 OR P2 …)`, unchanged (E4-1) |
| Customer, no `K` | any | `requester_id = me AND (P1 OR P2 …)`, unchanged, SQL byte-identical |
| Customer with `K`, type not marked for sharing | any | as the row above |
| **Customer with `K`, type marked for sharing** | **read** | **`(requester_id = me OR shared_customer_id = K) AND (P1′ OR P2′ …)`** |
| Customer with `K` | write, change state, **add a comment** | `requester_id = me AND (P1 OR P2 …)`, unchanged |
| Any outside user | `internal` | never |

**`P′` is `P` with every test on `requester_id` answered as if the requester were me,** then folded to true or false. So **a manager can read a company ticket exactly when the tenant's rules would let them read it if it were their own.** Most tenants' rule for customers is "the requester may read". Read literally, it would cancel the new arm.

- A rule that names people, such as "requester is Bob", is false in `P′` for a manager who isn't Bob. So it doesn't open Bob's tickets to them.
- Every other test in the rule still runs on the real row.
- `P′` is built as a copy. Conditions are shared between policies (`plan.go:464-483`), so changing them in place would also change the floor for writing.

**Why a tenant's rule can't widen it:** each arm sits outside the OR of the rules, as its own unit that is never split (`isFloor`), and `oneBranch` never merges two arms. A rule can only remove tickets. ▲ `shared_customer_id` isn't a column a tenant's rule can name, and publishing such a rule is refused, as for `created_by`.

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
| **Comments, adding** | `AddComment` (`internal/records/pipeline/comments.go:99`) **checks read only** | **New check: an outside user must be the requester, else 403.** Without it a manager could reply |
| History | `recordForRead`, then `historyRelated` (`records_comments.go:402`) and `outsideHistory` | Names (N8). Changes to the stamp are removed for outside users, and an entry with nothing else in it is dropped |
| Links | `readablePage` (`records_comments.go:313`) runs `canReadRow` on the other ticket. Outside users see links only in history | None: a link to a ticket outside the floor is dropped |
| State changes | `DecideTransition` → `CanWrite`, `AllowsTo` | None: the write floor. A manager gets an empty list, and 403 on a try |
| Access explainer | `Explain` → the same `plan` | Fills `K` as for a fresh sign-in, since it has no session, and says so. Says which arm granted: `via: own` or `company`. For the company arm the trace shows `P′`'s values, not `P`'s |
| Workflow step that tests a rule | `TestPolicyRef` → `PrincipalOf` | None. It asks about the requester or assignee, so the own arm decides. `PrincipalOf` never sets `K` |
| Email notices (S73) | Sent to the requester only | None: managers get no mail |

A ticket the caller can't read answers 404, the same as one that doesn't exist.

**No path is missing** (checked by the Technical Architect). Outside users reach only operations marked `x-nava-external`, and `externalGate` refuses the rest. This design marks none. Search runs inside the list's condition. Exports, links and attachments aren't open to outside users.

## 3. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **N1 · Floor** | §2. The company arm exists for reading only. | A rule written for staff opening one company's tickets to another; managers acting for others. |
| **N2 · Where `K` comes from** | A new field on `identity.Principal`: the company **and the ticket types shared now**. Only the session check (`checkSQL`, `portalsession/store.go:95`) and the explainer set it. `floor()` adds the company arm only for those types. The conditions are listed below the table and checked **on every request**. | Removing any one takes effect on the next request. Switching a type off also hides tickets that are already stamped. Forgotten code shows less, never more. |
| **N3 · The ticket stores the company** | New nullable column `records.shared_customer_id`. It is set to the requester's company only when **the requester raises the ticket themselves**, and the tenant switch, the ticket type and the company's sharing are all on. **Tickets staff raise for a customer are never stamped,** nor are guests'. | A ticket is shared only if the person who raised it was shown the notice. Someone changing company doesn't take the old company's tickets along. Staff creates pay for no lookup. |
| **N4 · Only ever cleared, and checked by the database** | The write code clears the stamp when the requester changes to someone outside the stamped company, so the audit entry shows it. Two triggers back this up (§6). A client that names the column is refused, as for `org_unit_id`. | A bug, a workflow or an older version can't show a ticket to the wrong company. A claimed guest ticket stays private, since it never had a stamp. |
| **N5 · Managers** | New table `external_customer_manager`, PK `(tenant_id, principal_id)`, with `customer_id`, `named_by`, `created_at`. A foreign key on `(tenant_id, principal_id, customer_id)` points at `external_identity`. | The database refuses a manager of a company the person isn't in, and refuses to move a manager before the mark is removed. Guests have no company, so can't be one. |
| **N6 · Who manages it** | The tenant's administrator only. They mark a person who has already signed in, is `active`, and signs in through the company's connection or with an address at its domain. Anyone else is 409 `not_company_address`. | No outside user can give access to another. A typing mistake in an address can't create a manager. |
| **N7 · What managers see** | The same field list as the requester, for ticket types marked `company_shared`. Never `internal` comments. | A sensitive type, such as complaints, stays private while others are shared. |
| **N8 · Names** | On a company ticket the manager sees the requester's and commenters' name, or their address if they have no name, **only while that person is in the same company**. Otherwise "Another person". Staff keep the tenant's support name. No ids. | A manager must know who asked. The saved address follows a person (E5), so without the limit Acme would learn a leaver's address at their next employer. |
| **N9 · People are told** | While sharing is on, the support page tells everyone in that company: "Managers at Acme can read tickets you raise here" on the form. **On a ticket, the notice follows the stamp,** not the person's company today. This is part of the build, not a setting. | Nobody finds out afterwards, and nobody replies on a shared ticket without knowing. |
| **N10 · Switches** | All off by default. Tenant: `company_sharing`, and `company_shared` for each ticket type, in the settings document. Company: `share_tickets` on `external_customer`. All use `If-Match`. | Upgrading changes nothing for any tenant. |
| **N11 · Audit** | Every switch, manager mark, removal and company change writes one entry with who did it, under the existing subjects `external_access_settings`, `external_customer` and `external_user`. A commit check covers the new table. Reads aren't logged, as today. | "Who gave Ana access, and when?" has an answer. |
| **N12 · Sharing one ticket with a person** | **Later.** | §8. |
| **N13 · One company per person** | `external_identity` gets a unique key on `(tenant_id, principal_id)`, so a person has one sign-in and one company. Today's code already makes only one. | The trigger, the manager key and the session check can't disagree on which company counts. **Linking two sign-ins (phase 2) must first settle this.** |
| **N14 · Unsharing** | Moving a person or removing a domain asks: **unshare their tickets (the default) or keep them shared.** Staff who may change a ticket can also unshare that one ticket. How it takes effect at once: §4. | Correcting a mistake really ends the exposure. |

**`K` is set only if all of these hold:**

- the tenant's and the company's sharing are on, and the company is enabled;
- there is a manager row for this person and this company;
- **no unsharing is in progress for this company** (§4);
- **and one of these:**
  - they signed in through a connection that belongs to this company;
  - they used an emailed code, `external_session.created_at` is less than 24 hours ago by the database's clock, and their address is at a domain this company has now.

Otherwise the person sees only their own tickets. `GET /me` then says why, and the page offers a new code. **Someone invited at a private address can't be a manager.** Allowing that would have no time limit, so it needs the owner's agreement.

```mermaid
flowchart LR
  A["Tenant: company_sharing on"] --> S{"Raised by the requester,<br/>and all on?"}
  B["Ticket type: company_shared"] --> S
  C["Company: share_tickets on"] --> S
  S -->|yes| T["Ticket gets the company's stamp"]
  S -->|no| N["No stamp, requester only"]
  T --> R{"On each read:<br/>all of N2 holds?"}
  R -->|yes| V["Manager can read it"]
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

- removes the manager mark from everyone at that domain;
- clears the company of everyone there who has no personal invitation naming that company.

Someone at `acme.com` who was invited to Globex keeps Globex. Ending sessions stays as it is today.

**People already affected:** a migration clears the company of anyone whose saved domain that company no longer has, unless a personal invitation names it. It must check how many rows it saw, because row-level security hides rows from the migration role and would make it do nothing silently. **This fix is separate from sharing, can start now, and must be live before any ticket can be stamped.**

### Unsharing takes effect at once

Clearing the stamps of many tickets takes several batches, because each needs an audit entry. Until the last one, the wrong manager could still read the rest. So **the company's whole sharing pauses first**:

1. In one transaction, the change of company or domain is saved with one row per person in a new table `external_unshare`, and an outbox message.
2. **From that commit, `K` is empty for every manager of that company.** On their next request they see only their own tickets.
3. The worker clears the stamps where the requester is that person and the stamp is that company, in batches, one audit entry each. Running it twice changes nothing more.
4. When none is left, it deletes that person's row. Sharing resumes when the company has no rows left. ▲

**Three rules for the pause ▲ (Security):**
1. **A job deletes only the row of the person it has finished.** Sharing resumes when the company has no rows left.
2. **The final check covers every ticket type,** including ones not shared now. Otherwise, a type switched off during the cleanup could show those tickets when it is switched on again.
3. **The final check and the delete run in their own transaction, after the last batch commits.** The transaction takes the lock first, then checks in a new statement. Otherwise the check could miss a ticket committed while it waited for the lock.

```mermaid
sequenceDiagram
  participant A as Administrator
  participant C as nava-core
  participant W as Worker
  participant M as Acme's manager
  A->>C: Bob belongs to Globex, unshare
  C->>C: one commit: new company, unshare row, outbox message
  M->>C: next request
  C-->>M: own tickets only
  W->>W: clear Bob's Acme stamps in batches
  W->>W: none left, delete the unshare row
  M->>C: next request
  C-->>M: Acme's tickets again, without Bob's
```

- **No time limit has to be accepted for the exposure.** What the batches cost is a pause for that company's managers. I have no measurement of its length. If the job stops, the pause lasts and nothing leaks. An alert fires when an unshare row is 15 minutes old.
- **A ticket raised at the same moment can't slip through.** A stamped create, and a requester change on a stamped ticket, take a new shared lock for the tenant before reading the company. The move, the domain removal and step 4 take it exclusively. It is **not** the existing `external_access` lock: publishing a ticket type holds the type's row when it takes that one, and could then deadlock with a create.

**Three rules for the lock ▲ (Postgres, tested):**
1. The move and the domain removal take the new lock **before** `external_access`, as their first lock.
2. Step 4 runs in its own transaction and changes no ticket. The last batch commits before it.
3. The write code takes the lock in one statement and reads the company in the next. The trigger function stays `VOLATILE`.

- **One ticket:** staff unshare it in one ordinary write, with no pause.

| Event | Tickets already raised | New tickets |
|---|---|---|
| Moves to another company, or their company is corrected | **Unshared, unless the administrator chooses to keep them.** The person still sees their own | The new company's |
| Their domain is removed from the company | The same choice, the same default | Not shared, until an administrator gives them a company |
| Leaves the company (administrator disables them) | Stay shared with the company's managers | None |
| Changes employer and signs in with a new address | They are a new person (D3 of ADR-017) and see none of the old ones | The new company's |
| Has no company | Not shared | Not shared, until an administrator gives them one |
| Asks staff, who raise the ticket for them | – | Not shared (N3) |
| Loses the manager mark | Their next request shows only their own | No change |
| Company sharing switched off, then on | Hidden from managers while off. Stamped ones come back | Those raised while off are never shared |
| Staff change the requester to a colleague at the same company | Stay shared | – |
| Staff change it to anyone else | Stamp cleared for good, even if they change it back | – |

A company sign-in person can only be given their own connection's company (409 `other_connection`).

**Tickets that exist today are never shared, and we don't backfill.** Their requesters weren't told. A backfill would also need one audit entry per ticket, because every change to a ticket's owner columns must have one (`records_audit_commit_check`).

**How fast:** a change applies to the next request. A request already running finishes with the access it started with.

## 5. The three points the owner still has to confirm

| Question | This draft assumes | If the owner answers differently |
|---|---|---|
| **Everyone, or only managers?** | **Only managers** | **Everyone:** `K` comes from the person's own company, not the manager table. The floor, stamp, column, index and tests stay the same. **What changes is the risk:** joining a company then gives access to all its shared tickets at once. So a domain match alone must no longer be enough. A person would count only after company sign-in, an invitation naming the company, or an administrator's approval. That adds a "confirmed" mark on `external_identity`. **The 24-hour rule would also apply to every customer, so Security must rule again.** The spike also gets many more readers. If some companies want one and some the other, it is one more setting for each company |
| **Smaller groups in a company?** | **No** | **Yes:** a table of groups, a group on each person, a second stamp on the ticket, an optional group on the manager row, one more condition in the arm and probably a second index. Added later, it needs no rewrite, but older tickets have no group and stay visible to whole-company managers only |
| **Limit the tenant's staff to some companies?** | **Not in this design** | **The data supports it only in part.** Staff rules would need a new test, "the ticket's company is …", in the rule format, its publish check and its database check. The stamp isn't enough, because it is empty for unshared tickets. That needs a second column that always holds the requester's company. It should be its own design |

## 6. Data and API

| Object | Change |
|---|---|
| `records` | `shared_customer_id uuid NULL`, with its foreign key `(tenant_id, shared_customer_id)` to `external_customer` in the same statement. Added to the columns the audit commit check watches. Nothing is rewritten. `nava_app` and `nava_worker` may update it |
| `records` indexes | Two, built online, both `WHERE shared_customer_id IS NOT NULL`: `records_list_shared_customer (tenant_id, entity_definition_id, shared_customer_id, updated_at DESC, id DESC)` and `records_list_shared_customer_state (…, shared_customer_id, state DESC, updated_at DESC, id DESC)`. About 95 MB for 500,000 stamped tickets (Postgres's estimate); unstamped ones add nothing |
| `records` statistic | MCV on `(entity_definition_id, shared_customer_id)`, as `records_acl_group_mcv` does for groups. Without it the planner counts the empty share twice and expects too few rows |
| `records` triggers | Below |
| `external_customer` | `share_tickets boolean NOT NULL DEFAULT false` |
| `external_customer_manager` | N5. `FORCE` row-level security, `tenant_id` first. `nava_app`: SELECT, INSERT, DELETE. `nava_erasure`: DELETE, before it deletes the identity |
| `external_identity` | Two unique keys, built online: `(tenant_id, principal_id)` for N13, which replaces the index `external_identity_principal`, and `(tenant_id, principal_id, customer_id)` as the target of N5's key. `nava_app` may update `customer_id`. `nava_worker` may read it |
| `external_unshare` | Primary key `(tenant_id, customer_id, principal_id)`, `requested_by`, `created_at`. `FORCE` row-level security ▲. `nava_app`: SELECT, INSERT. `nava_worker`: SELECT, DELETE |

**The triggers on `records`** (one design for Security's B2 and Postgres's B1). Both act only on stamped rows, through their `WHEN`, and take the lock of §4 before looking anything up:

| When | Rule |
|---|---|
| `BEFORE INSERT`, stamp not empty | Refuse unless `created_by = requester_id` and that person's `external_identity.customer_id` is the stamp |
| `BEFORE UPDATE`, stamp set to a new non-empty value | Refuse |
| `BEFORE UPDATE`, requester changed and the stamp still there | Empty the stamp unless the new requester's `customer_id` is the stamp |

They run as the caller, under row-level security, with one lookup by `(tenant_id, principal_id)`. ▲ **An empty value is a failure:** the checks use `IS DISTINCT FROM`, because `IF NOT (created_by = requester_id)` does not run when the requester is empty. The function is `VOLATILE`.

**Order:** migration first, then the code. **Rolling back the code is safe for tickets:** the older version ignores the column and shows less, and the trigger clears the stamp if it changes a requester. One step remains by hand: a domain removed while the older version ran did not unshare anything, so remove it again afterwards or unshare those people.

| Operation | Change | Scenarios beyond the standard set |
|---|---|---|
| `GET/PUT /tenant/settings/external-access` | `company_sharing`; `company_shared` per type | Off: a manager's next request shows only their own tickets |
| `POST /external-customers`, `PUT /external-customers/{id}` | `share_tickets`; `removed_people: unshare` (default) or `keep` | 422 `public_domain_shared`, both ways round |
| `PUT /external-customers/{id}/managers/{user_id}` (new) | Mark a manager | 200; a replay writes one audit entry; 409 `not_in_company`, `not_active`, `not_company_address` |
| `DELETE` on the same path (new) | Remove the mark | 204, also when there was none |
| `PUT /external-users/{id}/customer` (new) | Set or clear a person's company; `tickets: unshare` (default) or `keep` | 409 `is_manager`, `other_connection`, or `unshare_in_progress` while an earlier change is still being cleaned up; a replay starts one job; 404 for another tenant's person or company |
| `POST /external-invitations` | – | 409 `other_company` |
| `POST /records/{entity}/{id}:unshare` (new) | Staff who may change the ticket. Nobody can share it again | As `patchRecord`: 404, 403, 412. A replay, or a ticket with no stamp: 200, nothing written |
| `GET /me` | `company: {name, manager}`, where `manager` is `no`, `yes`, `code_needed` or `paused`; only while sharing is on for that company | Absent for guests |
| `GET /records/{entity}` | Optional `view=mine` or `view=company`, which only ever narrows. **While the company arm is in the list, only `updated_at` and `state` can be sorted by,** both ways; anything else is 400 `sort_not_available`. `view=mine` keeps every sort | `view=company` with no `K`: empty list, count 0 |
| `GET /records/{entity}/{id}` | `shared_with`: the stamped company's name, for its requester, its managers and staff; `requester_label` on a company ticket | Neither holds an id |
| `POST /records/{entity}/{id}/comments` | N1 | Manager on a colleague's ticket: 403, nothing written |

The standard set for each: every documented status, invalid input writes nothing, a replay writes once, another tenant is refused. No new operation is marked `x-nava-external`.

## 7. Speed: a `Design spike` is needed first

**Yes. It could change an index and the list API, so it runs before any build story. It needs a CPU slot from the owner, and I haven't run it.**

What we know: a similar two-branch list took 2.0 to 4.0 ms, against 38 to 166 ms as an OR (`docs/data/records-list-indexes.md`). That was for people with at most 5,568 tickets. In the same file, a state filter on a large group took 192.6 ms until it got its own index. From that plan, Postgres calculates about 320 ms for one page with rev 0's single index and a rare state. So both indexes are now part of the design, and the spike tests them.

**What it times:** `store.List` and its count as `nava_app`, under row-level security. **The SQL must come from the engine** through a golden test on the Technical Architect's prototype, not from the text of this RFC.

**Data:** 1,000,000 tickets in one tenant and 1,000,000 spread over 99 others. In the large tenant, 500,000 are stamped, **all created after the unstamped ones**, as they would be in real use. One company has 200,000, twenty have 10,000 and 1,000 have 100. The manager has 50 of their own. The statistic is in place. These sizes are my assumption of a large case, not a measurement of any customer.

| # | Case | Passes if | If it fails, the design changes |
|---|---|---|---|
| 1 | Companies with 200,000, 10,000 and 100 tickets; default order; pages 1 and 20; count | Page and count p95 ≤ 50 ms each. No sort inside a branch for the largest. Page ≤ 1,000 buffers, count ≤ 2,500. Row estimate within 10 times | `view` becomes required: no combined list |
| 2 | 200,000 company: sorted by `state` and by `updated_at`, both ways; state filters matching 50%, 1.6% and 0.1% | p95 ≤ 50 ms | That sort or filter is refused for the company arm, or the index changes |
| 3 | A state rule matching 1 in 1,000, and a group rule matching 1 in 1,000 | State: page and count ≤ 150 ms. Group: the count stops at 170 ms; page time is recorded, not judged (RR26) | The state index changes |
| 4 | Creating stamped and unstamped tickets, before and after, with the trigger, the lock and the lookup | From `EXPLAIN (ANALYZE, WAL)` without full-page images: stamped at most 700 bytes more, unstamped at most 2% more. p50 at most 1 ms higher | An index is dropped or merged, or the check moves out of the trigger |
| 5 | Case 1 with 20 readers at once | p95 ≤ 150 ms | As case 1. This decides whether "everyone" is affordable |

The cases and limits are the Postgres specialist's. The spike's own issue states cores and duration when it asks for the slot.

## 8. Options considered

| Option | Why it lost |
|---|---|
| **The ticket follows its requester:** join to the person's current company on each read | When someone moves from Acme to Globex, all their Acme tickets open to Globex's managers. It also needs a join in every list and count |
| **Stamp every ticket, and share those created after a start date** | After an off and on again, one date either exposes tickets raised while sharing was off or hides older shared ones. The list must also skip every older ticket. Its advantage, a company on every ticket, matters only if staff are to be limited |
| **While old tickets are being unshared, hide only that person's** | Every list would need one more condition per person. Removing a domain can affect thousands, so the condition could grow without limit. Pausing the company needs no change to the list |
| **Accept a stated delay while the batches run** | It leaves an exposure we already know about open, and its length depends on how busy the worker is |
| **A foreign key from the ticket to the requester's company, instead of a trigger** | It would refuse to move a person while any of their tickets is stamped, even when the tickets are meant to stay shared, and it would block erasure |
| **Stamp tickets staff raise for a customer** | The customer wasn't shown the notice. **Revisit** if tenants log many tickets by phone |
| **Make the company a group or an organisation unit** | The database refuses both for outside users (`group_members_insert`, `org_unit_members_insert`), because groups carry staff rights |
| **Write one share per ticket and manager** (`record_shares`) | A new manager of a company with 200,000 tickets needs 200,000 rows, and removing them takes as many deletes. Shares were also the slowest part of the list (`records-list-count.md`) |
| **Let the tenant write a rule "my company"** | Forgetting the rule shows nothing, and a wrong one could widen access. The floor must not depend on a tenant's rule |
| **Managers may reply, reopen and cancel** | Useful, but then the new arm also covers writing. Reading alone answers the request. **Revisit** when a tenant asks: replying would then be its own setting |
| **The customer's own administrator names managers** | An outside user could then give others access, so it needs its own screens, limits and abuse review. The table is ready: `named_by` can hold an outside user. **Revisit** when a tenant has more companies than its administrators can manage |
| **Sharing one ticket with a person, now** | It needs a third arm on `record_shares`, a way to name someone without revealing who is registered, and an end date. It shares no code with company sharing beyond the floor. **Revisit** when a tenant asks for partners |

## 9. Invariants

| Invariant | Effect |
|---|---|
| I1 tenant wall | Holds. Every new key starts with `tenant_id`, so a stamp or manager can't point at another tenant. **Between two companies of one tenant the wall is the floor, not row-level security.** That is already so between two customers today |
| I2 tenant source | Unchanged: the session row |
| I3 roles | Holds. `nava_worker` gains reading `customer_id`, clearing the stamp and deleting finished unshare rows. `nava_portal` gets nothing new, so the sign-in service can't make a manager |
| I4, I6, I7 | Hold. The stamp is written in the one write pipeline, in the ticket's own transaction. Unsharing starts from the outbox and can safely run twice |
| I5 one access layer, inside the query | Holds. One planner, one floor, SQL and Go from the same tree |
| I8 | Holds. Configuration only |
| I9 | Unchanged |

## 10. Risks and accepted residuals

| # | Risk | Owner | Revisit when |
|---|---|---|---|
| **RR20** (Low) | A manager who leaves, when only their company knows, keeps reading its tickets for up to 8 hours after company sign-in, or 24 after a code. While their company mailbox still works, they can get new codes. Security accepted the 8 hours. Removing the mark ends it at once | Security & Multi-Tenancy Reviewer | A customer needs less |
| **RR21** (Medium) | A manager's mailbox given to someone else opens the company's tickets (RR2, larger) | Solution Architect | A tenant with sensitive tickets. Company sign-in avoids it |
| **RR22** (Medium) | An accepted domain can belong to several organisations, such as a group of companies or an internet provider our list doesn't name. A stranger's tickets would then be stamped for the wrong company. With "managers only" they don't see others' tickets, but a manager sees theirs until an administrator corrects it, which unshares them | Solution Architect | Before "everyone" is ever switched on |
| **RR23** (Low) | Managers see no tickets from before sharing, none that staff raised, and none that staff moved to a colleague from outside the company | Technical Lead | First request for older tickets: an audited, explicit job |
| **RR24** (Low) | A ticket may name other people in its text. A manager reads it as written | Tenant | A tenant objects. It can leave that ticket type unshared |
| **RR25** (Low) | Correcting one person's company pauses sharing for that whole company until the job ends. If the job stops, it stays paused | Technical Lead | The alert fires, or a tenant complains |
| **RR26** (Low) | With a rule few of the company's tickets match, other than on state, a page can be slow. The estimate for reading a company's 200,000 tickets is about 1.3 seconds | Postgres & Data Modeling Specialist | Spike case 3, or a slow-query report |
| **RR27** (Low) | Someone who opened the form before sharing was switched on sees the notice only once the ticket is raised | Technical Lead | A tenant objects. Staff can unshare the ticket |

## 11. Tests that prove it

All run over HTTP against PostgreSQL unless stated. "Everywhere" means the list, its count, one ticket, comments, history, a linked ticket in history, and the explainer, and all must agree.

| # | Test | Catches |
|---|---|---|
| **CI-C1** | Acme and Globex in tenant A, and a company in tenant B. Acme's manager sees Acme's stamped tickets and their own, and nothing else, everywhere | A leak between companies or tenants |
| **CI-C2** | CI-C1 with the rules "everyone may read", "the requester may read", both in both orders, and one with a state condition. The SQL and Go answers agree for each row. Mutants that must fail: company arm inside the OR; floor added after `AllRows`; `P` used instead of `P′`; **today's `oneBranch`, which merges the two arms and loses the manager's own tickets**; `P′` that leaves "requester is Bob" on the real row. `oneBranch` run twice gives the same result. A rule naming `shared_customer_id` is refused by the planner, at publish and by the database | A tenant's rule widening the floor |
| **CI-C3** | With an open session, remove the mark, then separately switch off the type (with tickets already stamped), the company's sharing, the tenant's sharing and the company: the next request no longer shows the ticket, everywhere. A page cursor from before gives nothing either. **Emailed-code session at 23 hours: company tickets; at 25: own only, and `code_needed`. Private address: never. Domain removed during the session: own only** | Access that outlives its removal |
| **CI-C4** | Bob is corrected from Acme to Globex. **With the worker stopped, Acme's manager already gets 404 on all his tickets**; after the job, still 404 on his, and 200 on other colleagues'. Globex's manager sees none of the old ones and all the new. With `keep`: Acme's manager still sees the old ones and Bob sees the notice on them. The job stopped halfway and run again gives the same result, one audit entry per ticket. A ticket raised at the same moment as the move is not left stamped, whichever commits first. Moving a manager: 409. ▲ Correct Bob and Carol and let only Bob's job finish: Acme's manager still gets 404 on Carol's tickets, and `GET /me` still says `paused`. ▲ Switch a type off during the cleanup and on again afterwards: none of Bob's tickets appear | The wrong company after a move |
| **CI-C5** | Staff move a stamped ticket to a Globex person, to staff and to a guest: the stamp is empty and neither manager sees it. Moved back: still empty. Moved to an Acme colleague: kept. The same through a workflow step, and with an update that leaves the stamp alone, as older code would. A ticket staff raise for Ana has no stamp. Unsharing one ticket hides it on the next request | Tickets crossing companies |
| **CI-C6** | As manager on a colleague's ticket: comment and state change 403, nothing written, no allowed moves listed. No `internal` comment anywhere, whatever the rules grant | Managers writing; staff notes leaking |
| **CI-C7** | A guest's ticket, before and after it is claimed by an Acme person, never has a stamp and no manager sees it. A guest is never a manager. CI-X29 (the guest floor) still passes | Guests' tickets shared |
| **CI-C8** | Remove a domain, approve a person again: they have no company and no mark, and their next ticket has no stamp. Personal invitation naming the company: they keep the company, not the mark. **Someone at `acme.com` invited to Globex keeps Globex.** People already affected before the fix are cleared by the migration, which fails if it can't see the rows | The fault in §4 |
| **CI-C9** | Tickets raised before sharing, while it was off, or of an unshared type have no stamp and never appear to a manager, also after it is switched on again | Sharing without notice |
| **CI-C10** | In the database, **as `nava_app` and as `nava_worker`**: creating a ticket stamped with a company that isn't the requester's, or raised by someone else, and setting or changing a stamp are refused. A changed requester empties it. ▲ An empty requester: refused on create, stamp emptied on update. ▲ Mutant that must fail: the trigger function as `STABLE`, which waits for a move and then accepts the old company. As `nava_app`: a manager outside the company, another tenant's company, a guest as manager and a second identity for one person are refused. As `nava_portal`: no access to the manager table | A bug in our code |
| **CI-C11** | Names: colleague shown; one who has since left is "Another person", with no address; staff show the support name; no id in any answer. History shows an outside user nothing about the stamp, and no empty entry | Personal data leaking |
| **CI-C12** | A customer with no `K`: SQL snapshots unchanged. `EXPLAIN` of the manager's list uses the requester index and the new ones. A forbidden sort is 400. A count past its limit is "unknown" and the page is still returned | A change for everyone else; a slow list |
| **CI-C13** | On a stamped ticket, a staff reply, a state change and a requester's reply send the manager no mail. The list of operations marked `x-nava-external` equals the agreed one | A new way out for ticket data |

## 12. Open questions

Only the owner's three points (§5), already asked. Rev 0's four questions are answered in §13.

**Order of work I suggest to the Technical Lead:**
1. The fault in §4 with its migration. It can start now.
2. The spike.
3. The column, triggers, stamp, floor and the comment check in `AddComment`, **in one PR**, because each is unsafe without the others.
4. The administrator's part and unsharing.
5. The screens, after the UX Design Lead has drawn them.

Nothing can be switched on until all of it is in.

## 13. Response — round 1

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

## 14. Added at the re-check ▲

All three reviewers approved rev 1 on 2026-12-27 and asked for these additions. No decision changed.

| From | Added | Where |
|---|---|---|
| Technical Architect | The sentence on why a rule can't widen the floor | §2 |
| Security | Three rules for the pause, empty values as failures, `FORCE` on `external_unshare`, tests | §4, §6, CI-C4, CI-C10 |
| Postgres | Three rules for the lock, tested with concurrent sessions. The `STABLE` mutant | §4, §6, CI-C10 |

**Notes for the build, neither changes the design.** The own arm may keep `P` instead of `P′`: on a ticket the caller requested, both give the same answer, and the SQL stays as it is today. Step 4's check goes through `records_list_requester`, one ticket type at a time, once without the lock and then again with it.
