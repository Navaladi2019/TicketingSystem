---
type: adr-erratum
id: ADR-026-E2
title: "Erratum E2 to ADR-026: at most three app handlers per ticket type and event, saved with one statement"
status: ACCEPTED
date: 2027-01-01
accepted: 2027-01-01 (Solution Architect verdict, TICK-1748, PR #1690)
issue: TICK-1748
rfc: "none (results of spike SP-1, and the decisions on them in TICK-1748)"
supersedes: none
amends: "[[ADR-026-apps-platform]] D6; RFC-052 D6, §4 (`app_trigger`, API), §5, §8 (SP-1) and §10"
evidence: "docs/adr/ADR-026/spikes/sp1/README.md; docs/adr/ADR-026/E2/critique/"
deciders: "Solution Architect (author); Technical Architect (decided the limit, the single statement and the open 1 ms line on SP-1's results; round 1 APPROVE, one clarification, included)"
---

# ADR-026 erratum E2: three handlers, one statement

**Status: ACCEPTED, 2027-01-01** by the Solution Architect, after the Technical Architect approved, their clarification went in, and the comprehension check.

**What changes:** when a ticket is created, at most three functions of customers' own programs ("apps") can react to it. When a ticket is changed, again at most three. We had planned ten for each kind of ticket. All the follow-up work for one save will be written down in one go, not piece by piece.
**Why:** every function that reacts makes saving the ticket a little slower, for the person who presses Save. We measured how much. Three cost little; for ten we couldn't show that.
**What you'll see when it's done:** an administrator who installs or switches on an app that would bring a fourth function for the same kind of ticket and the same event gets a message with the limit, and nothing is changed. Saving a ticket is never refused because of this limit.
**Codes used below:**
- **[ADR-026](ADR-026-apps-platform.md)** = the design of the apps platform; **D*n*** and **CI-A*n*** are its decisions and acceptance tests. **[RFC-052](ADR-026/rfc/RFC-052-apps-platform.md)** = its proposal, which holds the details. **[SP-1](ADR-026/spikes/sp1/README.md)** = the measurement of what apps add to saving a ticket.
- **Installation** = an app added to one customer's workspace; it is enabled or disabled. **Tenant** = one customer. **Handler** = one function of an app. An **event handler** starts when a ticket is created (`record.created`) or changed (`record.updated`), the two **events**. A handler is **booked** once its run is noted down in the two tables below. Its **`when`** is a condition on the ticket. It **matches** if the event, the type, the changed fields it names and `when` all fit.
- **`app_trigger`** = the table of event handlers that a save looks at. **`app_execution`** = one row per run of a handler. **Outbox** = the table where a change books follow-up work. **Relay** = the process that hands that work to Temporal, our workflow system. **Origin** = the change that began a chain of automatic changes.
- **Second administrator** = while a customer's two-person rule is on, new code or settings for an app that can reach tickets need another administrator's approval (D4). An approval can be used once.
- **Large tenant** = 400,000 tickets, **small tenant** = 1,000, in SP-1's test data.
- **p95** = the time that 95 of 100 saves stay within. **Today** = the code without apps, measured in the same table. **Reference machine** = the one behind our budget of 50 ms; there a save takes 47.2 ms, so **2.8 ms** are left. **`gaps`**, **`gapless`** = ticket types whose numbers may, or may not, skip a value. Saves of one `gapless` type wait for each other.
- **Steal** = processor time that the host takes away from a virtual machine. **5% rule** = a table counts only if steal stayed at or below 5% in every round. **Noise** = how much "today" differs from itself within one table. **Not resolved** = too close to the line, given the noise.
- **TICK-1753** = the task for installing and changing apps. **TICK-1758** = the task that makes a ticket save book runs.

> **Invariants source.** The project's description is empty, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1 to I9 instead: all hold. E2-3 keeps I7 (nothing happens twice): a run that is already booked gets no second outbox row.

## Decision

| # | Replaces | Now |
|---|---|---|
| **E2-1 · three handlers** | RFC-052 §5: 10 event handlers per ticket type | **At most 3 event handlers per tenant, ticket type and event**, over all apps together. So a type can have 3 for `record.created` and 3 for `record.updated`. Handlers whose `when` is false count too, because every save must check them. 20 apps and 50 handlers per tenant stay |
| **E2-2 · only enabled apps count** | Not said | The limit counts the rows of `app_trigger`, and only enabled installations have rows there. **So enabling an app again can be refused.** It is checked when those rows are written, never when a ticket is saved |
| **E2-3 · one statement** | D6: one `app_execution` row and one outbox row per matching handler, without saying how | The same rows, **all inserted by one SQL statement**, in the ticket's own transaction |
| **E2-4 · `app_trigger.app_id`** | RFC-052 §4 | One more column, `app_id uuid NOT NULL` |
| **E2-5 · the budget** | RFC-052 §5 and §8: "Unmeasured (SP-1)" | **Saves that start handlers:** 16.8 ms with 1 and 17.1 ms with 3, under the 50 ms line. The test machine is about three times as fast as the reference machine, so the added 1.58 ms say more than this pass. **Saves that start none: the line of 1 ms stays and is still open.** TICK-1758 measures it |

### More on E2-1: why three

- **Milliseconds decide, not percent,** because apps add a fixed amount of work to each save. With one statement, 3 handlers add 1.58 ms, which is below the 2.8 ms that are left. 5 and 10 are not resolved: they are closer to 2.8 ms than the noise of their table.
- **That margin is thin.** The noise of that table is 1.19 ms, so 3 handlers clear 2.8 ms by only 0.03 ms more than the noise. The stronger reason is that raising a limit later breaks nothing, while lowering it breaks customers' apps.
- **The relay sets a second limit.** It started 176 to 190 rows a second for one tenant. With 3 handlers, one tenant can keep up about 59 saves a second before runs queue up (worked out, not measured).
- **It is one constant in the code.** Raising it needs a measurement on the reference machine and a change to this decision.

### More on E2-2: how the limit is checked

- **When:** in every transaction that adds `app_trigger` rows, so at install, at a version change and when an app is enabled again. That transaction first takes the lock per tenant that RFC-052 §4 names for limits, so two installs at once can't both pass.
- **Nothing else adds rows.** If a handler names a ticket type that doesn't exist yet, it gets no row. A type created later gets handlers only when the app's version changes or the app is enabled again. So creating a ticket type is never refused by this limit.
- **What is counted:** the rows as they would be after the change. A new version replaces its own old rows, so an app can be updated while the limit is full.
- **Not counted:** handlers started by a schedule, by a workflow or by hand. They add nothing to a save.
- **The answer is 422 `too_many_event_handlers`,** and nothing is written. It names each ticket type and event that is over, the limit, and the count that the change would give. An approval by a second administrator that was sent along stays unused.
- **Disabling and uninstalling are never refused** by this limit. So an administrator can always make room, alone.
- **Why not count disabled apps:** they cost a save nothing. An app that is switched off would block another one, and only uninstalling it, which deletes its stored data, would make room.

### More on E2-3: what the statement must do

- It inserts the `app_execution` rows first. If a handler is already booked for this ticket and origin, for example because a chain of automatic changes comes back to the same ticket, the unique index refuses that row (`ON CONFLICT … DO NOTHING`).
- **It writes outbox rows only for the execution rows that it really inserted,** with the same id (D11). So 3 matching handlers of which 1 is already booked give 2 and 2.
- It runs in the ticket's transaction. If the save is rolled back, no row is left.
- It is a data-modifying `WITH … RETURNING`. SP-1's patch has a working example, which is throwaway code.

### More on E2-4: where `app_id` comes from

`app_execution.app_id` must be filled by the save. Without the column, every save would also have to join `app_installation`. The value is copied from the installation in the transaction that writes the `app_trigger` row, never from the request.

### More on E2-5: what is open

- SP-1 missed the 1 ms line with **10** handlers whose `when` was false, on small tenants (+1.46 ms). Every save parsed all ten conditions again.
- **TICK-1758 parses each condition once** and keeps it in a cache with a size limit. The key holds the tenant, the other columns of the `app_trigger` primary key and the app version, so tenants never share an entry.
- **It then measures 3 handlers whose `when` is false**, on a small and a large tenant. That this costs less than 10 is an inference. If it misses 1 ms, TICK-1758 isn't done until the lookup is fast enough, and the line isn't widened to 2 ms.

## What SP-1 measured

On 31 December 2026 and 1 January 2027, on a virtual machine with 4 processors. There, a save takes about 15 ms today, so compare only the added time. Full tables: [SP-1](ADR-026/spikes/sp1/README.md).

**Creates with matching handlers,** `gaps` type, 8 clients, large tenant. Added p95:

| Matching handlers | One statement each | **One statement for all** | Checked against the 5% rule |
|---|---|---|---|
| 1 | +3.16 ms | **+1.58 ms** | No |
| 3 | +4.54 ms | **+1.58 ms** | Yes, at most 1.6% |
| 5 | +6.68 ms | **+2.23 ms** | Yes, at most 1.6% |
| 10 | +13.04 ms | **+2.75 ms** | No |

With one statement for all, a create keeps its 4 round trips to the database at every count. With one each, 10 handlers need 25.

**Creates without a matching handler,** in pairs against today, line 1 ms. None of these was checked against the 5% rule, so the miss is a reason to fix the lookup and to measure again, not a final figure:

| Case | Small tenants | Large tenant |
|---|---|---|
| No handler on the type | -0.25 ms: pass | +0.46 ms: not resolved |
| 10 handlers, every `when` false | **+1.46 ms: miss** | +0.89 ms: not resolved |

**What these numbers don't show:**
- **The first evening was not checked against the 5% rule,** because steal wasn't logged yet: the table for 1 and 10 handlers, and all pairs. In one pair, saves fell to 62% and 53% of normal for 40 s, and the host's own record didn't show it. The decisions rest on the table for 3 and 5 handlers, which was checked.
- **The limit of 3 rests on the large tenant and on `gaps` types.** For `gapless` types it is assumed: only the round trips were counted, and no valid time exists.
- **Small tenants with matching handlers** were measured only while steal was above 5%. Those figures are extra information, not a result.
- **Updates weren't timed,** only counted: 20 round trips, as today.
- **The reference machine wasn't used.** That the added milliseconds are the same there is reasoned, not measured.

## Tests and API scenarios

| # | Added |
|---|---|
| **CI-A13** · the limit | The fourth event handler for one type and event is refused at install, at a version change and when an app is enabled again: 422 `too_many_event_handlers`, nothing written, an approval sent along stays unused. Three for `record.created` and three for `record.updated` on one type pass. A handler with a `when` that is never true counts. Of two installs at once that together exceed the limit, one succeeds. With the limit full: a new version with the same handlers passes, and disabling one app makes room for another. Another tenant's handlers don't count. Creating a ticket type that an installed app names adds no `app_trigger` row |
| **CI-A14** · one statement | 3 matching handlers give 3 executions and 3 outbox rows with the same ids, in one statement and with no extra round trip. 1 of 3 already booked: 2 and 2. A rolled-back save: none |

| Operation | Added to RFC-052 §4 |
|---|---|
| `POST /app-installations` | 422 `too_many_event_handlers` |
| `PUT /app-installations/{id}` | 422 `too_many_event_handlers`, for a version change and for enabling. Disabling: never |

The other scenarios of both operations stay as they are in RFC-052 §4.

## Consequences

- **Nothing to migrate:** no app table exists yet. TICK-1753 and TICK-1758 build with these rules.
- **A customer with several apps reaches the limit sooner.** Three apps that each react to a new incident fill it.
- **One app can react in several ways with one handler:** its code can decide what to do, instead of having one handler per case.

## Risks

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **E2-R1** | The limit of 3 isn't measured for small tenants, for `gapless` types or on the reference machine. A save there could slow down by more than 2.8 ms | Postgres & Data Modeling Specialist | Before the limit is raised, or when saves of a type with apps go over 50 ms p95. TICK-1758's timed check doesn't cover this |
| **E2-R2** | A customer may need more than 3, or can't switch an app on again until another one is switched off | Solution Architect | The first customer who reaches the limit. Then measure 5 on the reference machine |

## Rejected options

| Option | Why |
|---|---|
| Keep 10 handlers | Nothing shows that they fit: +2.75 ms, not resolved against 2.8 ms and not checked against the 5% rule. And a limit is hard to lower later |
| 5 handlers | +2.23 ms, not clear of 2.8 ms given the noise |
| One statement per handler | 3 handlers already add 4.54 ms, and every handler costs more round trips |
| One outbox row per save, and our background service looks for matches later | It adds 0.56 ms less at 1 handler, which is less than the noise. But the match would leave the ticket's transaction (D6), and an app installed or removed in between would change what runs |
| Check the limit when a ticket is saved | A person's save would fail because an administrator installed one app too many |
| Count disabled apps too | See E2-2 |
| Allow 2 ms for 0 matching handlers | It widens a budget because a measurement missed it. Nothing in the design needs the second millisecond |

**Dissent:** none.

## Competitive Gate ([ADR-008](ADR-008-competitive-gate.md))

**Result:** N/A. It corrects limits of a design that no user can reach yet. ADR-026's own gate names SP-1 as a reason to look again: the limit on handlers is now stricter, and it is checked at install, before any side effect.
