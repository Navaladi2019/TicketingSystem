---
type: rfc
id: RFC-059
title: "How people at one customer company see each other's support tickets"
status: DRAFT (rev 0, for review)
date: 2026-12-27
issue: TICK-1877
amends: "ADR-017 D8, D13, D14, E1-6, E1-7 (to be recorded as ADR-017-A1)"
---

# RFC-059: How people at one customer company see each other's support tickets

> **Invariants source.** The project description is empty, so the check against the project is **incomplete**. Checked against ADR-001 §1, I1 to I9 (§9).
> **Code checked:** `main` at `f9db7ace`, downloaded from GitHub by commit and confirmed as the newest on 2026-12-27. The guest floor (TICK-1724) isn't on `main` yet, so it was read from `TICK-1507/s72-guest-tickets` at `d41ccf76`. This design builds on that version.
> **Number assumed:** RFC-058 is the highest I found in use.

**What changes:** a tenant can let named managers at a customer company read the support tickets their colleagues raise.
**Why:** a business customer often has several people raising tickets and one person who must follow them all. Today each person sees only their own.
**What you'll see when it's done:** an administrator switches sharing on for Acme and marks Ana as its manager. Bob at Acme sees a notice that Acme's managers can read what he raises. He raises a ticket, and Ana can open it but not change it. Take the mark away, and her next click no longer shows it.
**Codes used below:** *Tenant* = an organisation that uses our product. *Outside user* = one of its customers, signed in on its support page. *Customer company* = our record `external_customer`. *Guest* = someone who raised one ticket without an email address. *Requester* = the person a ticket is for. *Floor* = the condition added to every access rule for an outside user. *Arm* = one side of an OR in the floor. *Stamp* = the company id saved on a ticket. ADR-017 = the accepted design for outside users: D3 = identities are never linked by email, D8 = its floor, D9 = the operations and fields open to outside users, D13 = the customer company, D14 = its settings; E1, E4, E5 = its corrections; RR = its accepted risks. S72 = the guest story, S73 = email notices. I1 to I9 = the platform's invariants. CI-C*n* = this RFC's tests, N*n* = its decisions.

## 1. Summary

- **The floor gets a second arm, for reading only:** "I am the requester, **or** the ticket is stamped with the company I manage".
- **The ticket stores the company.** The stamp is written once, when the ticket is created, and only if sharing is on at that moment. Later it can be cleared, never set or changed. Tickets that exist today are never shared.
- **Managers only read.** Replying, reopening and cancelling stay with the requester. This needs a new check: today, anyone who can read a ticket can comment on it.
- **The tenant's administrator decides everything:** the tenant switch, the ticket types, each company, each manager. All are off by default. The customer's own administrator comes later.
- **One `Design spike` must run before any build story** (§7).
- **What we accept:** managers see no older tickets, and a manager who leaves their company keeps access until someone tells the tenant or the session ends.

## 2. The floor, as the exact condition

`me` is the caller. `K` is the company the caller manages, or nothing (§3). `P1, P2 …` are the tenant's own access rules that grant the operation.

| Caller | Operation | Condition |
|---|---|---|
| Guest, or a missing or unknown sign-in method | any | `requester_id = me AND created_by = me AND (P1 OR P2 …)`, unchanged (E4-1) |
| Customer, no `K` | any | `requester_id = me AND (P1 OR P2 …)`, unchanged, SQL byte-identical |
| Customer with `K`, type not marked for sharing | any | as the row above |
| **Customer with `K`, type marked for sharing** | **read** | **`(requester_id = me OR shared_customer_id = K) AND (P1′ OR P2′ …)`** |
| Customer with `K` | write, change state, **add a comment** | `requester_id = me AND (P1 OR P2 …)`, unchanged |
| Any outside user | `internal` | never |

**`P′` is `P` with the test "the requester is me" counted as true.** Most tenants' rule for customers is "the requester may read". Read literally, it would cancel the new arm, and a manager would see nothing extra. With this, **a manager can read a company ticket exactly when the tenant's rules would let them read it if it were their own.** For their own tickets the test is true already, so nothing changes there. Every other test in the rule still runs on the real row.

**Why a tenant's rule can't widen it:** both arms sit outside the OR of the rules, as one unit that is never split (`isFloor` in S72's `plan.go`). A rule can only remove tickets. `shared_customer_id` isn't a column a tenant's rule can name, and publishing such a rule is refused, as for `created_by`.

**As SQL**, the list reads two branches, so each can walk its own index:

```sql
-- branch 1: my own
r.requester_id = $me AND (P1' OR P2')
-- branch 2: my company's, without repeating my own
r.shared_customer_id IS NOT NULL AND r.shared_customer_id = $K
  AND NOT (r.requester_id IS NOT NULL AND r.requester_id = $me) AND (P1' OR P2')
```

Both run inside the tenant's row-level security and the list's filter on one ticket type.

### Where it is enforced

`plan()` (`internal/authz/plan.go:163`) adds the floor before anything is rendered, so SQL and Go use the same condition.

| Place a ticket can appear | Enforced by | Change |
|---|---|---|
| List | `ReadListShaped` → `plan` → `oneBranch` (`plan.go:210`) | `oneBranch` returns the two branches above |
| Count | The same `ListRead` (`CountBranches`) | None of its own: one plan feeds both |
| One ticket | `canReadRow` (`internal/server/records.go:349`) → `CanRead` → `Allows` | `authz.Row` gains `SharedCustomerID` |
| Comments, reading | `recordForRead` (`records_comments.go:43`), then public ones only | None |
| **Comments, adding** | `AddComment` (`internal/records/pipeline/comments.go:99`) **checks read only** | **New check: an outside user must be the requester, else 403.** Without it a manager could reply |
| History | `recordForRead`, then `historyRelated` (`records_comments.go:402`) and `outsideHistory` | Names (N8) |
| Links | `readablePage` (`records_comments.go:313`) runs `canReadRow` on the other ticket. Outside users see links only in history | None: a link to a ticket outside the floor is dropped |
| State changes | `DecideTransition` → `CanWrite`, `AllowsTo` | None: the write floor. A manager gets an empty list, and 403 on a try |
| Access explainer | `Explain` → the same `plan` | Fills `K` by the session check's rule, and says which arm granted: `via: own` or `company` |
| Workflow step that tests a rule | `TestPolicyRef` → `PrincipalOf` | None. It asks about the requester or assignee, so the own arm decides. `PrincipalOf` never sets `K` |
| Email notices (S73) | Sent to the requester only | None: managers get no mail |

A ticket the caller can't read answers 404, the same as one that doesn't exist.

## 3. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **N1 · Floor** | §2. The company arm exists for reading only. | A rule written for staff opening one company's tickets to another; managers acting for others. |
| **N2 · Where `K` comes from** | A new field on `identity.Principal`, set only by the session check (`checkSQL`, `portalsession/store.go:95`) and the explainer. All must hold **on every request**: tenant sharing on, company enabled, company sharing on, and a manager row for this person and this company. Otherwise it is empty, which gives today's floor. | Removing any one takes effect on the next request. Forgotten code shows less, never more. |
| **N3 · The ticket stores the company** | New nullable column `records.shared_customer_id`. On create it is set to the requester's company if the tenant switch, the ticket type and the company's sharing are all on then. Otherwise, and always for guests and staff, it is empty. | A ticket is shared only if the requester's page said so when it was raised. Someone changing company doesn't carry the old company's tickets along. |
| **N4 · Only ever cleared** | If the requester changes to someone who isn't in the stamped company, the same write clears the stamp. Nothing sets it after creation. A trigger refuses any update except to empty. A client that names the column is refused, as for `org_unit_id`. | A ticket that moves between companies is shown to neither company's managers. A claimed guest ticket stays private, since it never had a stamp. |
| **N5 · Managers** | New table `external_customer_manager`, PK `(tenant_id, principal_id)`, with `customer_id`, `named_by`, `created_at`. A foreign key on `(tenant_id, principal_id, customer_id)` points at `external_identity`. | The database refuses a manager of a company the person isn't in, and refuses to move a manager before the mark is removed. Guests have no company, so can't be one. |
| **N6 · Who manages it** | The tenant's administrator only. They mark a person who has already signed in and is `active`, never an address. | No outside user can give access to another. A typing mistake in an address can't create a manager. |
| **N7 · What managers see** | The same field list as the requester, for ticket types marked `company_shared`. Never `internal` comments. | A sensitive type, such as complaints, stays private while others are shared. |
| **N8 · Names** | On a company ticket the manager sees the requester's and commenters' name, or their address if they have no name, **only while that person is in the same company**. Otherwise "Another person". Staff keep the tenant's support name. No ids. | A manager must know who asked. The saved address follows a person (E5), so without the limit Acme would learn a leaver's address at their next employer. |
| **N9 · People are told** | While sharing is on, the support page tells everyone in that company: "Managers at Acme can read tickets you raise here", on the form and on each stamped ticket. This is part of the build, not a setting. | Nobody finds out afterwards. |
| **N10 · Switches** | All off by default. Tenant: `company_sharing`, and `company_shared` for each ticket type, in the settings document. Company: `share_tickets` on `external_customer`. All use `If-Match`. | Upgrading changes nothing for any tenant. |
| **N11 · Audit** | Every switch, manager mark, removal and company change writes one entry with who did it, under the existing subjects `external_access_settings`, `external_customer` and `external_user`. A commit check covers the new table. Reads aren't logged, as today. | "Who gave Ana access, and when?" has an answer. |
| **N12 · Sharing one ticket with a person** | **Later.** | §8. |

```mermaid
flowchart LR
  A["Tenant: company_sharing on"] --> S{"At creation:<br/>all on?"}
  B["Ticket type: company_shared"] --> S
  C["Company: share_tickets on"] --> S
  S -->|yes| T["Ticket gets the company's stamp"]
  S -->|no| N["No stamp, requester only"]
  T --> R{"On each read:<br/>switches still on, and<br/>caller manages that company?"}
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

**One fault to fix.** When a domain is removed from a company, its people go back to waiting for approval but **keep `customer_id`** (`removedDomainSQL`, `customers.go:183`). Once approved again, they would still count as that company's. So removing a domain also:

- removes the manager mark from **everyone** at that domain;
- clears the company of everyone there who has no personal invitation naming that company.

| Event | Tickets already raised | New tickets |
|---|---|---|
| Moves to another company (administrator sets it, new `PUT /external-users/{id}/customer`) | Stay with the old company's managers. The person still sees their own | The new company's |
| Leaves (administrator disables them) | Stay with the company's managers | None |
| Changes employer and signs in with a new address | They are a new person (D3 of ADR-017) and see none of the old ones | The new company's |
| Has no company | Not shared | Not shared, until an administrator gives them one |
| Loses the manager mark | Their next request shows only their own | No change |
| Company sharing switched off, then on | Hidden from managers while off. Stamped ones come back | Those raised while off are never shared |
| Staff change the requester to a colleague at the same company | Stay shared | – |
| Staff change it to anyone else | Stamp cleared for good, even if they change it back | – |

**Tickets that exist today are never shared, and we don't backfill.** Their requesters weren't told. A backfill would also need one audit entry per ticket, because every change to a ticket's owner columns must have one (`records_audit_commit_check`).

**How fast:** a change applies to the next request. A request already running finishes with the access it started with.

## 5. The three points the owner still has to confirm

| Question | This draft assumes | If the owner answers differently |
|---|---|---|
| **Everyone, or only managers?** | **Only managers** | **Everyone:** `K` comes from the person's own company, not the manager table. The floor, stamp, column, index and tests stay the same. **What changes is the risk:** joining a company then gives access to all its shared tickets at once. So a domain match alone must no longer be enough. A person would count only after company sign-in, an invitation naming the company, or an administrator's approval. That adds a "confirmed" mark on `external_identity`. The spike also gets many more readers. If some companies want one and some the other, it is one more setting for each company |
| **Smaller groups in a company?** | **No** | **Yes:** a table of groups, a group on each person, a second stamp on the ticket, an optional group on the manager row, one more condition in the arm and probably a second index. Added later, it needs no rewrite, but older tickets have no group and stay visible to whole-company managers only |
| **Limit the tenant's staff to some companies?** | **Not in this design** | **The data supports it only in part.** Staff rules would need a new test, "the ticket's company is …", in the rule format, its publish check and its database check. The stamp isn't enough, because it is empty for unshared tickets. That needs a second column that always holds the requester's company. It should be its own design |

## 6. Data and API

| Object | Change |
|---|---|
| `records` | `shared_customer_id uuid NULL`, foreign key `(tenant_id, shared_customer_id)` to `external_customer`, added `NOT VALID`, then validated. Added to the list of columns the audit commit check watches. Adding it rewrites nothing |
| `records` index | `records_list_shared_customer (tenant_id, entity_definition_id, shared_customer_id, updated_at DESC, id DESC) WHERE shared_customer_id IS NOT NULL`, built online. **The spike confirms or changes it** |
| `external_customer` | `share_tickets boolean NOT NULL DEFAULT false` |
| `external_customer_manager` | N5. `FORCE` row-level security, `tenant_id` first. `nava_app`: SELECT, INSERT, DELETE. `nava_erasure`: DELETE, before it deletes the identity |
| `external_identity` | Unique `(tenant_id, principal_id, customer_id)` for N5's key. `nava_app` may update `customer_id`. `nava_worker` may read it, because a workflow can change the requester |

**Order:** migration first, then the code. Code from before this design ignores the new column and shows less. **Rolling back the code while sharing is on is not fully safe:** the old code wouldn't clear a stamp when the requester changes. So switch `company_sharing` off first and leave it off until the new code is back. Any requester change made in between must be checked for a stale stamp before it goes on again.

| Operation | Change | Scenarios beyond the standard set |
|---|---|---|
| `GET/PUT /tenant/settings/external-access` | `company_sharing`; `company_shared` per type | Off: a manager's next request shows only their own tickets |
| `POST /external-customers`, `PUT /external-customers/{id}` | `share_tickets` | 422 `public_domain_shared`, both ways round |
| `PUT /external-customers/{id}/managers/{user_id}` (new) | Mark a manager | 200; a replay writes one audit entry; 409 `not_in_company`, `not_active` |
| `DELETE` on the same path (new) | Remove the mark | 204, also when there was none |
| `PUT /external-users/{id}/customer` (new) | Set or clear a person's company | 409 `is_manager`; 404 for another tenant's person or company |
| `POST /external-invitations` | – | 409 `other_company` |
| `GET /me` | `company: {name, manager}`, only while sharing is on for that company | Absent for guests |
| `GET /records/{entity}` | Optional `view=mine` or `view=company`, which only ever narrows | `view=company` with no `K`: empty list, count 0 |
| `GET /records/{entity}/{id}` | `shared_with_company`; `requester_label` on a company ticket | Neither holds an id |
| `POST /records/{entity}/{id}/comments` | N1 | Manager on a colleague's ticket: 403, nothing written |

The standard set for each: every documented status, invalid input writes nothing, a replay writes once, another tenant is refused. No new operation is marked `x-nava-external`.

## 7. Speed: a `Design spike` is needed first

**Yes. It could change an index and the list API, so it runs before any build story. It needs a CPU slot from the owner, and I haven't run it.**

What we know: a similar two-branch list took 2.0 to 4.0 ms, against 38 to 166 ms as an OR (`docs/data/records-list-indexes.md`). That was for people with at most 5,568 tickets. In the same file, a state filter on a large group took 192.6 ms until it got its own index. A company can be as large as such a group, so the first result can't be assumed to hold.

**Query:** `store.List` with §2's two branches as `nava_app`, under row-level security, plus its capped count.

**Data:** 1,000,000 tickets in one tenant and 1,000,000 spread over 99 others. In the large tenant, 500,000 are stamped: one company with 200,000, twenty with 10,000, and 1,000 with 100. The manager has 50 tickets of their own. These sizes are my assumption of a large case, not a measurement of any customer.

| # | Case | Passes if | If it fails, the design changes |
|---|---|---|---|
| 1 | Largest company, default order, pages 1 and 20, and the count | p95 ≤ 50 ms in the database each, both branches read in index order | The API drops the combined list: `view` becomes required, one index per view |
| 2 | The same with `sort=-created_at` and with a state filter | p95 ≤ 50 ms | A second index, or those options are refused for `view=company` |
| 3 | A rule that only 1 in 1,000 of the company's tickets meets | p95 ≤ 150 ms | The state goes into the index |
| 4 | Creating tickets, with and without the index and the lookup of the requester's company | p95 at most 10% higher | The lookup moves into an existing read, or the index is reduced |
| 5 | Case 1 with 20 readers at once | p95 ≤ 150 ms | As case 1. This decides whether "everyone" is affordable |

The 150 ms is the existing list target. The 50 ms, 10% and 1 in 1,000 are my proposals for the Postgres specialist to confirm. The spike's own issue states cores and duration when it asks for the slot.

## 8. Options considered

| Option | Why it lost |
|---|---|
| **The ticket follows its requester:** join to the person's current company on each read | When someone moves from Acme to Globex, all their Acme tickets open to Globex's managers. It also needs a join in every list and count |
| **Stamp every ticket, and share those created after a start date** | After an off and on again, one date either exposes tickets raised while sharing was off or hides older shared ones. The list must also skip every older ticket. Its advantage, a company on every ticket, matters only if staff are to be limited |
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
| I3 roles | Holds. `nava_portal` gets nothing new, so the sign-in service can't make a manager |
| I4, I6, I7 | Hold. The stamp is written in the one write pipeline, in the ticket's own transaction |
| I5 one access layer, inside the query | Holds. One planner, one floor, SQL and Go from the same tree |
| I8 | Holds. Configuration only |
| I9 | Unchanged |

## 10. Risks and accepted residuals

| # | Risk | Owner | Revisit when |
|---|---|---|---|
| **RR20** (Medium) | A manager who leaves, when only their company knows, keeps reading its tickets for up to 8 hours after a company sign-in, or 7 days after an emailed code. This is RR1 with a whole company exposed. Removing the mark ends it at once | Security & Multi-Tenancy Reviewer | See open question 1 |
| **RR21** (Medium) | A manager's mailbox given to someone else opens the company's tickets (RR2, larger) | Solution Architect | A tenant with sensitive tickets. Company sign-in avoids it |
| **RR22** (Medium) | An accepted domain can belong to several organisations, such as a group of companies or an internet provider our list doesn't name. A stranger's tickets would then be stamped for the wrong company. With "managers only" they don't see others' tickets, but a manager sees theirs | Solution Architect | Before "everyone" is ever switched on |
| **RR23** (Low) | Managers see no tickets from before sharing, nor ones staff later moved to a colleague from outside the company | Technical Lead | First request for older tickets: an audited, explicit job |
| **RR24** (Low) | A ticket may name other people in its text. A manager reads it as written | Tenant | A tenant objects. It can leave that ticket type unshared |

## 11. Tests that prove it

All run over HTTP against PostgreSQL unless stated. "Everywhere" means the list, its count, one ticket, comments, history, a linked ticket in history, and the explainer, and all must agree.

| # | Test | Catches |
|---|---|---|
| **CI-C1** | Acme and Globex in tenant A, and a company in tenant B. Acme's manager sees Acme's stamped tickets and their own, and nothing else, everywhere | A leak between companies or tenants |
| **CI-C2** | CI-C1 with the rules "everyone may read", "the requester may read", both in both orders, and one with a state condition. The SQL and Go answers agree for each row. Mutants that must fail: company arm inside the OR; floor added after `AllRows`; `P` used instead of `P′` | A tenant's rule widening the floor |
| **CI-C3** | With an open session, remove the mark, then separately switch off the type, the company's sharing, the tenant's sharing and the company: the next request no longer shows the ticket, everywhere. A page cursor from before gives nothing either | Access that outlives its removal |
| **CI-C4** | Ana moves from Acme to Globex. Her Acme tickets stay with Acme's manager, and Globex's sees none of them. Her new ones go to Globex. Moving her while she is a manager: 409 | The wrong company after a move |
| **CI-C5** | Staff move a stamped ticket to a Globex person, to staff and to a guest: the stamp is empty and neither manager sees it. Moved back: still empty. Moved to an Acme colleague: kept. The same through a workflow step | Tickets crossing companies |
| **CI-C6** | As manager on a colleague's ticket: comment and state change 403, nothing written, no allowed moves listed. No `internal` comment anywhere, whatever the rules grant | Managers writing; staff notes leaking |
| **CI-C7** | A guest's ticket, before and after it is claimed by an Acme person, never has a stamp and no manager sees it. A guest is never a manager. CI-X29 (the guest floor) still passes | Guests' tickets shared |
| **CI-C8** | Remove a domain, approve a person again: they have no company and no mark, and their next ticket has no stamp. Personal invitation naming the company: they keep the company, not the mark | The fault in §4 |
| **CI-C9** | Tickets raised before sharing, while it was off, or of an unshared type have no stamp and never appear to a manager, also after it is switched on again | Sharing without notice |
| **CI-C10** | In the database, as `nava_app`: setting or changing a stamp, a manager outside the company, another tenant's company, and a guest as manager are all refused. As `nava_portal`: no access to the manager table | A bug in our code |
| **CI-C11** | Names: colleague shown; one who has since left is "Another person", with no address; staff show the support name; no id in any answer | Personal data leaking |
| **CI-C12** | A customer with no `K`: SQL snapshots unchanged. `EXPLAIN` of the manager's list uses both indexes | A change for everyone else; a slow list |

## 12. Open questions

| # | Question | For | Until then |
|---|---|---|---|
| 1 | Should a manager who signed in by emailed code need a new code every 24 hours to see company tickets? It cuts RR20 from 7 days to 1, at the cost of a daily code | Security & Multi-Tenancy Reviewer | No |
| 2 | Is the trigger in N4 enough, or should the database also check that a new stamp matches the requester's company? That adds a lookup to each stamped ticket | Security & Multi-Tenancy Reviewer, Postgres & Data Modeling Specialist | The trigger only |
| 3 | The two-branch SQL, the index and the spike's limits | Postgres & Data Modeling Specialist | As written |
| 4 | Can `oneBranch` return two branches that both keep the floor whole, with S72's `isFloor`? | Technical Architect | Assumed yes from reading the code, **not tested** |

The owner's three points are in §5 and have already been asked.

**Order of work I suggest to the Technical Lead:** the spike; then the column, stamp, floor and comment check together, because each is unsafe without the others; then the administrator's part, including the fault in §4; then the screens, after the UX Design Lead has drawn them. Nothing can be switched on until all of it is in.
