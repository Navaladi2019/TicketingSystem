---
type: adr-erratum
id: ADR-013-E5
title: "Erratum E5 to ADR-013 D5: the ticket page draws a blank field the user may read and write"
status: ACCEPTED
accepted: 2026-12-11 (Solution Architect verdict, TICK-1371, PR #1259)
date: 2026-12-11
issue: TICK-1371
rfc: none (corrects one sentence; see docs/adr/ADR-013/E5/README.md)
supersedes: none
amends: "[[ADR-013-console-frontend-stack]] D5 ('It renders only keys that are present')"
source: "TICK-1371, whole-story review of S48 (PR #1256): a fulfiller can't fill in a blank Description."
evidence: "Code read at `61f8d5f8a`: `console/src/workspace/ticket/Ticket.tsx`, `ticket/data.ts` conflictsOf, `console/src/hooks/useMe.ts` useCapabilities; `internal/server/capabilities.go`; `internal/authz/mask.go`."
deciders: "Solution Architect (author, verdict); Technical Architect (round 1 CHANGES, text only, both blocking items applied); Security & Multi-Tenancy Reviewer (round 1 APPROVE, notes applied); CTO (no tie-break needed)"
---

# ADR-013 erratum E5: blank fields on the ticket page

> **Status: ACCEPTED** on 2026-12-11 by the Solution Architect (TICK-1371, PR #1259). The Technical Architect asked for two blocking text changes and the Security & Multi-Tenancy Reviewer approved. Every point from both is applied, neither asked to re-review, and nothing was contested.
>
> **Corrected by [[ADR-013-E6-save-again-after-412]]** (ACCEPTED 2026-12-11): after a `412`, the page saves again once if no field is in conflict (E5-5, test 9). A state of `""` counts as a missing field (E5-3).
>
> **Invariants source.** The project description lists no invariants, so this is checked against I1–I9 in [[ADR-001-platform-blueprint]] §1.

## In plain words

- **What's wrong:** support staff can't fill in an empty field on a ticket, such as a blank Description, or refill one they cleared. The page doesn't show empty fields at all.
- **Why:** an administrator can hide a field from some staff. The server then leaves that field out of the ticket, just as it does when the field is empty. Our design shows only the fields the server sends, so nothing hidden can slip out.
- **What changes:** the server already has a list of which fields the user may see and change. The page will show an empty box for each of those. A hidden field isn't on the list, so it stays off the page.
- **The catch:** the list can be out of date. An empty box could then stand for a hidden value, and typing in it would replace that value. So the page checks with the server again before it saves into an empty box.
- **What you'll see when it's done:** a ticket with no Description shows an empty Description box, and you can fill it in.

## Terms

| Term | Meaning |
|---|---|
| **Masked field** | A field the entity type's access policy hides from the caller. Masks depend on the caller, never on the ticket (`internal/authz/mask.go`). |
| **Capabilities** | `GET /api/v1/entity-types/{key}/capabilities`: `ops`, `readable` and `writable` for the caller. The console treats its copy as fresh for 60 s and does not poll for a new one. |
| **Record** | One ticket, from `GET /api/v1/records/{entity}/{id}`. The ticket page polls it every 30 s. |
| **Ticket page** | The page in the workspace, the console's area for support staff, where a fulfiller works one ticket. Its fields are in the **Details** panel. |
| **Conflict dialog** | What the page opens when a field the user is saving holds neither the value they started from nor the value they are saving. They choose **theirs** or **mine** for each. A `412` (the ticket changed first) opens it too. |
| **`x-nava-rule`** | A form rule in the schema that shows or hides a field depending on another field's value. It has nothing to do with who is asking. |
| **Blank field** | A property of the ticket type's schema that is not in the record the page holds. |

## Correction

D5's "It renders only keys that are present" still applies everywhere except the ticket page. There:

| # | Rule |
|---|---|
| **E5-1** | **When it is drawn.** The Details panel draws a blank field only if the user has access (`ops` has `write`, and the field is in both `readable` and `writable`), the page has an edit control for its type, its schema has neither `x-nava-secret` nor `writeOnly`, and no `x-nava-rule` hides it. State, assignment group, assignee and requester keep their own controls. |
| **E5-2** | **How it looks.** An ordinary empty control, in schema order. A blank yes/no field offers blank, Yes and No, so that "not answered" doesn't look like "No". There is no "hidden field" marker. |
| **E5-3** | **Check before saving.** It runs just before any `PATCH` that sets a field missing from the latest record. That includes queued saves, **Undo**, saves from the conflict dialog, **Assign to me** and the group picker. The page fetches capabilities, then the record. Both are new requests, made one after the other, never a cached or shared result. |
| **E5-4** | **When it saves.** Only if the user still has access to every such field, and no field in the save has changed since the user edited it (the conflict dialog's rule, run against the fetched record). The `PATCH` carries the `version` of the record this check fetched, in `If-Match`. |
| **E5-5** | **When it doesn't.** Access lost: nothing is saved, the field goes, and a message says so. A value changed, or the `PATCH` gets `412`: the conflict dialog opens. A fetch failed: nothing is saved and the typed text stays. |

```mermaid
flowchart LR
  A[Save into a blank field] --> B[Fetch capabilities] --> C{Still has<br/>access?}
  C -- no --> X[Don't save. Remove field, tell user]
  C -- yes --> D[Fetch record] --> E{Unchanged?}
  E -- no --> Y[Conflict dialog]
  E -- yes --> P[PATCH with that<br/>record's version]
```

**Why `If-Match` isn't enough.** It catches a changed ticket. Publishing an access policy changes no ticket, so its version stays the same:

- **A mask is added** that stops the user reading the field but not writing it. The field leaves the record, the old capabilities may still list it, and a save would replace a value the user can't see.
- **A mask is removed.** If the page refreshes capabilities before the next poll, a field that has a value looks blank, and a save would replace it.

**Assign to me** and the group picker (the assignment group control) have the first problem today: a masked assignee or group shows as "Unassigned" or no group. So E5-3 covers them.

**Why the fetched record's version.** The check adds a wait before the `PATCH`, and the 30 s poll can bring in a colleague's change meanwhile. Sending the poll's newer version would overwrite that change with no conflict. The fetched version gets a `412` instead, and the conflict dialog opens.

## Options considered

| Option | Verdict |
|---|---|
| **A. Draw blank fields from capabilities, check before saving** | **Chosen.** Two extra reads, only when a save sets a field missing from the record. No API change. |
| B. Keep D5 as written | Rejected. Users can't do ordinary work on a ticket. |
| C. Draw from capabilities with no check | Rejected. It allows the silent overwrite above. |
| D. Server refuses writes to fields the caller can't read | Rejected. An access policy may let people write a field they can't read, and it doesn't cover a removed mask. |
| E. Server lists the masked fields in each record | Rejected. It changes the API to fix one page. |

## Tests

| # | Case | Expected |
|---|---|---|
| 1 | Description blank, readable and writable | An empty box. Filling it sends one `PATCH` |
| 2 | Clear Description, then refill it | Both save |
| 3 | Blank but not readable; not writable; no `write`; `x-nava-secret`; `writeOnly`; hidden by `x-nava-rule` | Not drawn (six cases) |
| 4 | Blank yes/no field | Blank, not "No". Choosing No saves `false` |
| 5 | The policy masks the field while the cached capabilities are still fresh; then the user saves | No `PATCH`; field removed; user told |
| 6 | The same for **Assign to me** and the group picker | No `PATCH`; user told |
| 7 | The same for **Keep mine** in the conflict dialog, on a field masked while the user was typing | No `PATCH`; user told |
| 8 | The field has a value by the time of the check | Conflict dialog; no `PATCH` before the user chooses |
| 9 | A poll returns a newer version during the check | The `PATCH` carries the checked version, gets `412`, and the conflict dialog opens |
| 10 | A check request fails | No `PATCH`; typed text kept |
| 11 | Canary walk (D5) on the ticket page | Stays green: the masked field's value appears nowhere |

## Competitive Gate (ADR-008)

**Result:** N/A. A correction to one screen. It moves no product axis.

## Invariant check (ADR-001 §1)

| Inv. | Result |
|---|---|
| I1 tenant isolation, I2 tenant from token | Hold. Same two endpoints, same token. |
| I5 one authorization layer, masks on read and write | Holds. The server still decides every read and write. The page draws no name outside `readable`. |
| I3, I4, I6–I9 | Not engaged. |

## Residual risks accepted

| Id | Risk | Rating | Owner | Why accepted |
|---|---|---|---|---|
| `AR-TICK-1371-01` | A policy published after the check reads capabilities and before the `PATCH` lands can still cause the overwrite. | Low | Solution Architect | The user may write that field, so this is lost data, not a leak. The window is three requests long. The old value may be recoverable from an earlier audit entry, unless that entry was cut at 64 KB. |
| `AR-TICK-1371-02` | Until the user saves, out-of-date capabilities can show an empty box for a field that has just been hidden. | Low | Frontend Engineer | It shows only the field's name, which every tenant user can already read (`AR-TICK-1366-04`). |

Both are in `docs/security/accepted-risks.md`.
