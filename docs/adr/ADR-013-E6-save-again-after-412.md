---
type: adr-erratum
id: ADR-013-E6
title: "Erratum E6 to ADR-013-E5: the ticket page saves again, once, when someone else changed only other fields"
status: ACCEPTED
accepted: 2026-12-11 (Solution Architect verdict, TICK-1528, PR #1267)
date: 2026-12-11
issue: TICK-1528 (asked on TICK-1371)
rfc: none (corrects one rule; see docs/adr/ADR-013/E6/README.md)
supersedes: none
amends: "[[ADR-013-E5-blank-fields-on-the-ticket-page]] E5-5 ('or the PATCH gets 412: the conflict dialog opens'); RFC-031 ('412 → reload-and-merge dialog')"
source: "TICK-1371, S48 acceptance kit (PR #1262): a workflow's edit to a new ticket makes the user's next save open 'Someone else changed this ticket'."
evidence: "S48 kit run and code read at `61f8d5f8a`: `console/src/workspace/ticket/Ticket.tsx` send, `ticket/data.ts` conflictsOf, `internal/records/pipeline/pipeline.go` version check, `sdk/ts/src/client.ts` records.update."
deciders: "Solution Architect (author, verdict); Technical Architect (round 1 APPROVE); Security & Multi-Tenancy Reviewer (round 1 APPROVE); CTO (no tie-break needed)"
---

# ADR-013 erratum E6: save again when someone else changed only other fields

> **Status: ACCEPTED** on 2026-12-11 by the Solution Architect (TICK-1528, PR #1267). The Technical Architect and the Security & Multi-Tenancy Reviewer approved in round 1, and their text changes are applied. Nothing was contested.
>
> **Invariants source.** The project description lists no invariants, so this is checked against I1–I9 in [[ADR-001-platform-blueprint]] §1.

## In plain words

- **What's wrong:** someone raises a ticket and a few seconds later clicks **Assign to me**. A warning says "Someone else changed this ticket", although nobody did: an automatic rule (a workflow) had just put the ticket in a support group.
- **Why:** the server refuses any save made from an out-of-date copy of the ticket, and the page then always asks the user what to do. When the other change was to a different field, there is nothing to choose. The only options are **Save** and **Discard my change**.
- **What changes:** in that case the page saves again by itself, once. If the same field changed to something else, it still asks.
- **What you'll see when it's done:** clicking **Assign to me** on a new ticket just saves.

## Terms

| Term | Meaning |
|---|---|
| **`412`** | The server's refusal of a save whose ticket version is out of date. Nothing is written. |
| **Conflict** | A field being saved now holds neither the value the user started from nor the value they are saving. This is the conflict dialog's existing rule (`conflictsOf`). State counts as a field. |
| **E5 check** | The check from [[ADR-013-E5-blank-fields-on-the-ticket-page]]: fetch the user's permissions (capabilities), then the ticket, as new requests (E5-3). Save only if the user still has access to every field missing from that ticket and no field is in conflict (E5-4). A field can be missing because it is blank or because it is hidden from the user. The server sends a hidden state as `""`, so **a state of `""` counts as missing**. |

## Correction

E5-5's "or the `PATCH` gets `412`: the conflict dialog opens" becomes:

| # | Rule |
|---|---|
| **E6-1** | **After a `412`, run the E5 check**, whether or not a field is blank. This applies to every save on the ticket page: fields, state, **Assign to me**, the group picker, **Resolve**, **Undo** and the conflict dialog's **Save**. |
| **E6-2** | **Check passes: save again, once.** Once per save the user makes; **Save** in the conflict dialog counts as a new one. The page sends the same change with the version of the ticket it just fetched and a new `Idempotency-Key`. |
| **E6-3** | **Check fails: don't save.** The first of these that applies decides: (1) a fetch failed (a `404` included), so nothing is saved and the typed text stays; (2) access lost, so nothing is saved, the field is removed from the page and a message says so; (3) a conflict, so the conflict dialog opens. |
| **E6-4** | **Second `412`:** run the E5 check once more, because the ticket it fetched before is now out of date. If it fails, E6-3 applies. If it passes, the page opens the conflict dialog instead of saving a third time, even with nothing to choose. |
| **E6-5** | **No extra message.** The user sees the normal "Saved", and the page shows both changes. History lists both. |

```mermaid
flowchart LR
  A[Save] -->|412| B[Fetch permissions,<br/>then ticket] --> C{Fetched, and<br/>access kept?}
  C -- no --> F[Don't save]
  C -- yes --> G{Conflict?}
  G -- yes --> E[Conflict dialog]
  G -- no --> D[Save again with<br/>the fetched version]
  D -->|second 412| H[Same check, but<br/>never saves] --> E
```

**Why this is safe**

- **It can't overwrite blindly.** The second save also carries a version, so the server refuses it if the ticket changed yet again.
- **The page already does this in another case.** If the 30-second refresh brings in the other change first, a save to a different field goes through without asking. Today the dialog depends only on timing.

## Options considered

| Option | Verdict |
|---|---|
| **A. Save again once if there is no conflict** | **Chosen.** Two reads and one more `PATCH`, only after a `412`. No API change. |
| B. Keep asking every time | Rejected. Any workflow that edits new tickets sets it off, and people learn to click through the warning that matters. |
| C. Keep saving again until it works | Rejected. A rule that edits the ticket repeatedly could make it loop. |
| D. Refresh more often than every 30 s | Rejected. It makes the race rarer, costs requests all day, and doesn't remove it. |
| E. Server merges changes to different fields itself | Rejected. It breaks invariant I4 ([[ADR-001-platform-blueprint]] §1): the server must refuse every save made from an out-of-date version. |
| F. Ask anyway when state, assignee or group changed | Rejected. A workflow setting the group is the reported case. |

## Tests

| # | Case | Expected |
|---|---|---|
| 1 | Another field changed since the page loaded; the user saves | Two `PATCH`es, the second with the new version. No dialog. Both changes kept |
| 2 | The same field changed to another value | One `PATCH`, then the dialog |
| 3 | The same field changed to the value being saved | No dialog |
| 4 | The ticket changes again between the check and the second save | Two `PATCH`es, then the dialog, showing the ticket as it is now. No third without the user |
| 5 | The field is masked while the user edits it: (a) it was blank, (b) it had a value | One `PATCH`, no dialog. Nothing saved, field removed, user told |
| 6 | The check's fetch fails, or the ticket is no longer readable | One `PATCH`. Nothing saved; typed text kept |
| 7 | **Resolve** gets a `412` from another field | The reply is posted once and the state saved once |
| 8 | Two queued saves, the first gets a `412` from another field | Both saved, in order |
| 9 | The state is masked (`""`) while the conflict dialog is open on a state change; the user picks **Keep mine** | No `PATCH`; user told |
| 10 | **Undo** after another field changed | Saved, no dialog |
| 11 | **Undo** after the same field changed | The dialog |

Two existing tests change. The first half of "S48 conflict (stub)" expects a dialog for a change to another field; it becomes case 1. E5's test 9 must use a newer version that changed the same field. The S48 kit's AC3 test already does, so it is unaffected.

## Competitive Gate (ADR-008)

**Result:** N/A. A correction to one screen. It moves no product axis.

## Invariant check (ADR-001 §1)

| Inv. | Result |
|---|---|
| I4 optimistic concurrency, never last-writer-wins | Holds. Every `PATCH` carries an expected version, and a stale one is still refused. |
| I5 masks on read and write | Holds. The E5 check runs before the second save, and the server still decides. |
| I1, I2 | Hold. Same endpoints, same token. |
| I3, I6–I9 | Not engaged. |

## Residual risks accepted

| Id | Risk | Rating | Owner | Why accepted |
|---|---|---|---|---|
| `AR-TICK-1528-01` | Two changes to different fields can each be right alone and wrong together: one person assigns a ticket to themselves while another moves it to a different group, or someone resolves it just after it was moved. Nobody is warned. | Low | Solution Architect | This already happens whenever the refresh arrives first. Both changes are in History and can be undone. |

It is in `docs/security/accepted-risks.md`.
