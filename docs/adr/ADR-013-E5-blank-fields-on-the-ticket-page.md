---
type: adr-erratum
id: ADR-013-E5
title: "Erratum E5 to ADR-013 D5: the ticket page draws a blank field the user may read and write"
status: PROPOSED
date: 2026-12-11
issue: TICK-1371
rfc: none (corrects one sentence; see docs/adr/ADR-013/E5/README.md)
supersedes: none
amends: "[[ADR-013-console-frontend-stack]] D5 ('It renders only keys that are present')"
source: "TICK-1371, whole-story review of S48 (PR #1256): a fulfiller can't fill in a blank Description."
evidence: "Code read at `61f8d5f8a`: `console/src/workspace/ticket/Ticket.tsx`, `ticket/data.ts` conflictsOf, `console/src/hooks/useMe.ts` useCapabilities; `internal/server/capabilities.go`; `internal/authz/mask.go`."
deciders: "Solution Architect (author). Review requested: Technical Architect; Security & Multi-Tenancy Reviewer"
---

# ADR-013 erratum E5: blank fields on the ticket page

> **Status: PROPOSED** on 2026-12-11 by the Solution Architect (TICK-1371, PR #1259).
>
> **Invariants source.** The project description lists no invariants, so this is checked against I1–I9 in [[ADR-001-platform-blueprint]] §1.

## In plain words

- **What's wrong:** support staff can't fill in an empty field on a ticket, such as a blank Description, or refill one they cleared. The page doesn't show empty fields at all.
- **Why:** an administrator can hide a field from some staff. The server then leaves that field out of the ticket, just as it does when the field is empty. Our design shows only the fields the server sends, so nothing hidden can slip out.
- **What changes:** the server can also list which fields the user may see and change. The page will show an empty box for each of those. A hidden field isn't on the list, so it stays off the page.
- **The catch:** the list can be out of date. An empty box could then stand for a hidden value, and typing in it would replace that value. So the page checks with the server again before it saves into an empty box.

## Terms

| Term | Meaning |
|---|---|
| **Masked field** | A field the entity type's access policy hides from the caller. Masks depend on the caller, never on the ticket (`internal/authz/mask.go`). |
| **Capabilities** | `GET /api/v1/entity-types/{key}/capabilities`: `ops`, `readable` and `writable` for the caller. The console treats its copy as fresh for 60 s and does not poll for a new one. |
| **Record** | One ticket, from `GET /api/v1/records/{entity}/{id}`. The ticket page polls it every 30 s. |
| **Blank field** | A property of the ticket type's schema that is not in the record the page holds. |

## Correction

D5's "It renders only keys that are present" keeps applying everywhere except the Details panel of the workspace ticket page. There:

| # | Rule |
|---|---|
| **E5-1** | **When it is drawn.** A blank field is drawn when `ops` has `write`, the field is in both `readable` and `writable`, the page has an edit control for its type, and no `x-nava-rule` hides it. Otherwise it stays absent. State, assignment group, assignee and requester keep their own controls. |
| **E5-2** | **How it looks.** An ordinary empty control, in schema order. A blank yes/no field offers blank, Yes and No, so that "not answered" doesn't look like "No". There is no "hidden field" marker. |
| **E5-3** | **Check before saving.** When a save sets a field that was blank, the page first fetches capabilities, then the record. It sends the `PATCH` only if the field still meets E5-1's access conditions and is still blank. |
| **E5-4** | **When the check fails.** Access lost: nothing is saved, the field goes, and the user is told. Value now present: the conflict dialog opens. Fetch failed: nothing is saved and the typed text stays. |

```mermaid
flowchart LR
  A[Save into a blank field] --> B[Fetch capabilities] --> C{Still readable<br/>and writable?}
  C -- no --> X[Don't save. Remove field, tell user]
  C -- yes --> D[Fetch record] --> E{Still blank?}
  E -- no --> Y[Conflict dialog]
  E -- yes --> P[PATCH with If-Match]
```

**Why `If-Match` isn't enough.** It catches a changed ticket. Publishing an access policy changes no ticket, so its version stays the same:

- **A mask is added** that stops the user reading the field but not writing it. The field leaves the record, the old capabilities still list it, and a save would replace a value the user can't see.
- **A mask is removed.** Until the next poll, a field that has a value looks blank, and a save would replace it.

## Options considered

| Option | Verdict |
|---|---|
| **A. Draw blank fields from capabilities, check before saving** | **Chosen.** Two extra reads, only on a save into a blank field. No API change. |
| B. Keep D5 as written | Rejected. Users can't do ordinary work on a ticket. |
| C. Draw from capabilities with no check | Rejected. It allows the silent overwrite above. |
| D. Server refuses writes to fields the caller can't read | Rejected. A policy may allow write-only fields on purpose, and it doesn't cover a removed mask. |
| E. Server lists the masked fields in each record | Rejected. It changes the API to fix one page. |

## Tests

| # | Case | Expected |
|---|---|---|
| 1 | Description blank, readable and writable | An empty box. Filling it sends one `PATCH` |
| 2 | Clear Description, then refill it | Both save |
| 3 | Blank but not readable; not writable; no `write`; hidden by `x-nava-rule` | Not drawn (four cases) |
| 4 | Blank yes/no field | Blank, not "No". Choosing No saves `false` |
| 5 | Field stops being readable after the page loads, then the user saves | No `PATCH`; field removed; user told |
| 6 | Field has a value by the time of the check | Conflict dialog; no `PATCH` before the user chooses |
| 7 | A check request fails | No `PATCH`; typed text kept |
| 8 | Canary walk (D5) on the ticket page | Stays green: the masked field's value appears nowhere |

## Competitive Gate (ADR-008)

**Result:** N/A. A correction to one screen. It moves no product axis.

## Invariant check (ADR-001 §1)

| Inv. | Result |
|---|---|
| I1 tenant isolation, I2 tenant from token | Hold. Same two endpoints, same token. |
| I5 one authorization layer, masks on read and write | Holds. The server still decides every read and write. The page draws no name outside `readable`. |
| I3, I4, I6–I9 | Not engaged. |

## Residual risks accepted

| Risk | Rating | Owner | Why accepted |
|---|---|---|---|
| A policy published between the check and the `PATCH` can still cause the overwrite. | Low | Solution Architect | The window is one or two requests long, and the audit log keeps the old value. |
| Until the user saves, an out-of-date list can show an empty box for a field that has just been hidden. | Low | Frontend Engineer | It shows only the field's name, which every tenant user can already read (ADR-013 RC4). |
