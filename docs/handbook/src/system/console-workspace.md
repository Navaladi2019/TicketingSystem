---
title: "The fulfiller workspace"
section: system
status: delivered
sources: [docs/adr/ADR-013-console-frontend-stack.md, docs/delivery/plan-adr-013.md, docs/acceptance/S48/README.md, console/src/routes/router.tsx, console/src/workspace/queue/Queue.tsx, console/src/workspace/queue/data.ts, console/src/workspace/new/NewTicket.tsx, console/src/workspace/ticket/Ticket.tsx, console/src/workspace/ticket/Activity.tsx, console/src/workspace/ticket/data.ts, console/src/shared/raise/RaiseSubmission.tsx, console/src/shared/raise/SchemaForm.tsx, console/src/shared/raise/data.ts, sdk/ts/src/client.ts, console/e2e/canary/screens.ts, console/e2e/workspace/journey.ts, console/e2e/workspace-stub.spec.ts, console/e2e/workspace-ticket-stub.spec.ts, console/test/component/workspace.test.tsx, console/test/component/ticket.test.tsx, console/test/component/ticket-security.test.tsx, console/test/component/workspace-no-group.test.tsx, console/e2e/workspace-no-group-stub.spec.ts, docs/acceptance/S76/README.md, docs/acceptance/S55/README.md, console/test/component/ticket-layout.test.tsx, console/src/runs/RunsCard.tsx, console/src/runs/client.ts, console/test/component/ticket-runs.test.tsx, console/e2e/s89-kit.spec.ts]
adrs: [ADR-013, ADR-013-A1, ADR-013-A2, ADR-010-E5, ADR-014, ADR-015, ADR-024]
stories: [S48, S47, S46, S76, S60, S61, S55, S89, S88, S72]
operations: [getMe, listEntityTypes, getEntityType, getEntityTypeCapabilities, listRecords, createRecord, getRecord, patchRecord, listRecordComments, addRecordComment, getRecordHistory, listPrincipals, listGroups, listRecordRuns, reissueGuestCode]
packages: [internal/server, internal/authz]
invariants: [I1, I2, I5, I7]
---

Built by [S48](../stories/s48.md) (TICK-1371); the **No group** tab and the admin's group picker by [S76](../stories/s76.md) (TICK-1530, [ADR-013-A2](../adr/adr-013-a2.md)). This page covers the workspace's screens; [The console](console.md) covers the app they run in, and [The requester portal](console-portal.md) the requester's side of the same ticket.

## In plain words

The workspace is where a fulfiller works tickets. They open a queue of their groups' tickets, pick one, take it, talk to the requester, keep private notes with the team, and resolve it. If someone else changed the ticket in the meantime, they are asked which value to keep; nobody's change is overwritten silently.

Like the portal, it has no special API. The server decides what each person may see and do, and the screens only show the answer. Anyone with the `internal` right (work notes) on at least one type sees the workspace.

## The screens

| Screen | Address | What it shows |
|---|---|---|
| The queue | `/workspace` | Two tabs: **My groups**, the tickets of one type assigned to the caller's groups, and **No group** (`?view=none`), the tickets with no assignment group. Number, summary, state, assignee, requester, last update. 25 at a time, with **Previous** and **Next**. |
| New ticket | `/workspace/new` | A type picker when there is more than one type, then the type's form. |
| The ticket | `/workspace/tickets/<type>/<id>` | The details, the people, the conversation, and the history. |

## API calls each screen makes

Every call goes through `@nava/sdk` with the session's token. The tenant is the token's; no screen sends one.

| Screen | Calls | Why |
|---|---|---|
| Every screen | `getMe`, `listEntityTypes`, `getEntityTypeCapabilities` | Who the caller is, their groups, and what they may do with each type |
| The queue | `listRecords` with `filter[assignment_group][in]=<my groups>`, `filter[state][in]=…`, `sort` and `cursor` | One page of tickets and the count |
| The queue, **No group** tab and its count | `listRecords` with `filter[assignment_group][empty]=true` and the same states, sort and cursor | One page of tickets with no group, and the tab's number (S76) |
| New ticket | `getEntityType`, `createRecord` | The form; the submission |
| The ticket | `getRecord`, `getEntityType` | The fields, their labels, and the published states and transitions |
| The ticket | `patchRecord` with `If-Match` | Every edit, assignment, group move and state change |
| The ticket, tenant admins only | `listGroups` | Every live group of the tenant, for the group picker (S76) |
| The ticket | `listRecordComments`, `addRecordComment` | Public replies and work notes |
| The ticket | `getRecordHistory` | Who changed what |
| The ticket | `listRecordRuns` | The **Workflows** card (S89) |
| The queue and the ticket | `listPrincipals` | People's names for the ids |

<!-- gen:operations ids=getMe,listEntityTypes,getEntityType,getEntityTypeCapabilities,listRecords,createRecord,getRecord,patchRecord,listRecordComments,addRecordComment,getRecordHistory,listPrincipals,listGroups,listRecordRuns -->

The queue and the ticket refresh every 30 seconds and when the window gets focus.

## The queue

- **Which tickets.** Under **My groups**, those whose `assignment_group` is one of the caller's groups; under **No group**, those with none ([below](#no-group-s76)). The state boxes start with every state ticked except `resolved`, `closed` and `cancelled`.
- **Order.** Latest update first. State and last update can be sorted, by the server.
- **The address holds the view.** Type, states, sort and the tab (`view=none`) are in the URL, so **Back**, and **Cancel** on a new ticket, return to the same view.
- **The count** comes from `describeTotal` ([SDK](../operations/sdk.md#list-totals-describetotal)), so a capped or unknown count is never shown as an exact one.

| Case | What the caller sees |
|---|---|
| Nothing matches the filter | An empty state with **Clear filters** |
| `422 field_not_ready`: a filtered field is still being indexed | "Still indexing, NN%", from the answer's `index_progress` |
| The caller is in no group | "You are not in a group yet", under **My groups** only |
| The caller may not read `state`, `assignee` or `requester` on this type | That column is not drawn. Without `state` there is no state filter or sort either, because the API refuses them with `400 masked_field`. |
| The caller may not read `assignment_group` on this type | "This queue is not available", with no tabs, even with `view=none` in the URL. The type menu and **New** stay. |

### No group (S76)

[ADR-013-A2](../adr/adr-013-a2.md) A2-1. A portal ticket has no group, so without this tab it was in nobody's queue.

- **Two tabs above the state filter:** **My groups** (the default) and **No group**. The URL carries `view=none` for the second; anything else means My groups. Changing the type, the states or the sort, and **Clear filters**, keep the tab. The tabs follow the ARIA tabs pattern and work from the keyboard.
- **Which rows.** `filter[assignment_group][empty]=true` with the same states, sort, columns and paging. It ignores the caller's groups, so someone in no group can open it. The access policy decides which rows each person sees: by default tenant admins see them all, and a service-desk member sees at most the tickets they raised.
- **The count** is on the tab in both views: "No group (12)", or "No group (1,000+)" when capped. It is the `total` of the No group list for the chosen states; under My groups the tab runs the same first-page query, so switching is instant. No number while it loads, when it is `unknown`, or on an error, never 0. It refreshes with the queue. With no state ticked there is no request and no number.
- **Empty:** "No tickets without a group" / "Every ticket in these states has been given to a group", with **Clear filters**.
- **Masked assignment group:** no tabs and no count request; the queue shows its "not available" panel.
- **Nobody is notified** of a ticket that lands here (`AR-TICK-1529-01`): tenant admins have to look.

## New ticket

**New** shows only when the caller may create at least one type. The form is the portal's ([how it works](console-portal.md#the-form)), now shared from `console/src/shared/raise`, with the same [one submission, one record](console-portal.md#one-submission-one-record) rule. Three differences:

- If the caller may write `assignment_group`, the form offers their own groups.
- On success it opens the new ticket.
- A refused field (`422 field_not_writable`, [ADR-010-E5](../adr/adr-010-e5.md)) says "ticket" instead of "request". When the group field is on the form and empty, and the caller is in at least one group, the line tells them to choose one of their groups, or to leave the field unset (or at its default) for admins to triage. This depends only on what the form shows, never on a role or group name.

A service-desk member can raise a ticket with no group: the form leaves out the `state` and `priority` defaults they did not touch, and the server fills them in.

The form sends no requester: the server sets it to the signed-in person.

On a type with categories the form follows the category, [as in the portal](console-portal.md#types-with-categories-s60).

## The ticket

### Who may do what

| Control | Shown when |
|---|---|
| Any edit | The caller's `ops` on the type include `write`. Otherwise the page says it is view only. |
| A field's control | The field is in `capabilities.writable` and is of a kind the page can draw. Text fields save when you leave them; menus and tick boxes save at once. |
| **Assign to me** | `assignee` is readable and writable, and the ticket is not already yours. There is no other people picker (ADR-013 D8). |
| **Group** menu | `assignment_group` is writable. A tenant admin is offered every live group of the tenant; everyone else their own groups only ([below](#the-admins-group-picker-s76)). A group not in the list reads "Another group". |
| **State** menu | `state` is readable and writable. It offers only the next states the type publishes. |
| **Resolve** | `state` is writable and a closing state is a legal next one: `resolved` if it can be, else `closed` or `cancelled`. |
| **Replace ticket code** | The requester is a guest (`guest: true` in `GET /principals`) and the caller may write the ticket ([below](#replace-a-guests-ticket-code-s72)) |
| **Work note** | `ops` includes `internal` |

These only decide what is drawn. The server checks every request again.

### The admin's group picker (S76)

[ADR-013-A2](../adr/adr-013-a2.md) A2-3: a tenant admin can give a ticket to a group they are not in.

- **Who is an admin:** `/admins` is in `me.group_paths`, as `areasFor` decides. For them the options come from `GET /api/v1/groups` ([The console](console.md#tenant-groups-s76)), in the order returned, even when their own group list is empty.
- **While it loads, or if it fails (a 403 included),** the picker offers the caller's own groups, as before. No error panel.
- **More than 1,000 groups** (`truncated: true`): "Showing the first 1,000 groups" under the picker.
- **Everyone else:** unchanged, and no request to `/groups`.
- **Names.** For an admin the same list also names groups in **History** and in the read-only group line.
- **Saving is unchanged:** one `PATCH` with `If-Match`, after the check below. Afterwards both queue tabs are refetched.

### Saving, and the conflict dialog

Every save is one `PATCH` whose `If-Match` is the version on screen. The server refuses it with `412` if the ticket has changed since. The page saves again by itself at most once, and only when nothing the user is saving was changed by someone else (below).

```mermaid
sequenceDiagram
    participant A as Fulfiller A
    participant P as Ticket page
    participant C as nava-core
    A->>P: edits a field (the page shows version 4)
    Note over C: meanwhile someone else saves version 5
    P->>C: patchRecord, If-Match W/"4"
    C-->>P: 412 version_conflict
    P->>C: getRecord
    C-->>P: version 5
    P->>A: dialog: use theirs, or keep mine
    A->>P: keep mine, Save
    P->>C: patchRecord, If-Match W/"5"
    C-->>P: 200, version 6
```

- **Different fields changed:** no dialog. After the `412` the page runs the check below, and if it passes it sends the same change again with the version it just fetched and a new `Idempotency-Key` ([ADR-013-E6](../../../adr/ADR-013-E6-save-again-after-412.md)). Both changes are kept and History lists both. A second `412` runs the check again but never saves a third time: the dialog opens.
- **The same field changed:** you choose theirs or yours for each field. Choosing theirs for all of them sends nothing.
- **Discard my change** sends nothing.
- If the ticket changes again before you save, you get the dialog again.

**The check** ([ADR-013-E5](../../../adr/ADR-013-E5-blank-fields-on-the-ticket-page.md)) runs before a `PATCH` that sets a field missing from the latest record (a blank field, or one the server masked, or a masked state `""`), and after every `412`. It fetches the capabilities, then the record, both as new requests. The save then uses the fetched version. Order of decisions: a failed fetch saves nothing and keeps the typed text; lost access saves nothing, removes the field and tells the user; a changed value opens the dialog; otherwise the save goes ahead. This covers queued saves, **Undo**, **Keep mine**, **Assign to me** and the group picker.

After a save, a message offers **Undo** for ten seconds. Undo is a `PATCH` like any other, so it can meet the same dialog. A field marked `x-nava-immutable` or `readOnly` gets no Undo.

### Changing the category (S60)

Added in [S60](../stories/s60.md) ([ADR-015](../adr/adr-015.md) D4, D5, D11). On a type with [categories](core-metadata.md#categories-s59), the Details panel shows the shared fields, then the fields of the ticket's category. Required fields carry "(required)". Labels, in History too, come from `form_schema`.

Choosing another category saves at once, like any menu, and sends **only the category**. The server puts the old category's values aside and brings back the new one's, if it has any. The note under the field says so: "Changing the category puts this category's fields aside. They come back if you change back." **Undo** also sends the category alone.

**A change that waits.** If the new category has a required field with no value, the server refuses with a `422`. The page doesn't go back: it stays on the new category, draws its fields and puts the error on each missing one. The ticket is still saved in its old category until those fields are filled in.

```mermaid
flowchart TD
    A[Choose another category] --> S[PATCH: the category alone]
    S -- 200 --> OK[Saved]
    S -- "422: a required field is missing" --> W[The change waits:<br/>new category's fields, errors on the missing ones]
    W -- "fill in one of its fields" --> P[PATCH: the category and<br/>everything filled in so far]
    P -- 200 --> OK
    P -- "422: another is missing" --> W
    W -- "choose the saved category" --> D[The change is dropped, nothing is sent]
    P -- "a colleague changed the category" --> C{Conflict dialog}
    C -- "keep mine" --> P
    C -- "use theirs, or Discard my change" --> D
```

**A change that can't be completed (S61).** If the server refuses the change because a required field is missing that this page can't fill in (a date and time, a `uuid`, a read-only field, a kind with no edit control, or a field the person may not read or write), the whole change is dropped. The category goes back to the saved one, and the page says why: "Can't switch to Hardware: "Installed at" is required, and it can't be filled in here. Switched back to Software." A field the person may not read is not named. The change is always sent first, because the server may bring back a value set aside earlier. The Categories tab doesn't offer Required for such fields, so this needs a category published through the API, or a field the person has no right to.

| While a change waits | What happens |
|---|---|
| Another field, such as the summary, is edited | It saves on its own. The waiting category, what was typed for it and its errors stay. |
| A value typed for the new category is cleared | It is taken out of the change and not sent |
| Another category is chosen | The waiting change is dropped, with what was typed for it, and the new choice is sent |
| A colleague changes the category | The save is checked against the category the user started from, so the [conflict dialog](#saving-and-the-conflict-dialog) opens, even if the page has refreshed since |

| Category field | When |
|---|---|
| Editable, with the note | The caller may write it |
| Disabled, "The category can't be changed after it is set." | The type marks it `x-nava-immutable` and the ticket has a category. A ticket without one can still get one. |
| Shows "(Retired)" after the name | The ticket is in a retired category. It can be kept or left; retired categories are never offered otherwise. |
| Not drawn, and no category field either | The caller may not read it |

A `422` on a field that is not on the page shows the general message, without the field's name. A polite live region reads out the category fields that appear or go.

### A ticket with a layout (S55)

Added in [S55](../stories/s55.md). When the type has a [layout](core-metadata.md#form-layout-s54), the ticket page follows it:

- **Pinned** fields are in a bar above the conversation.
- The fields at the side are grouped in the layout's **sections**, in its order. A field the layout doesn't place is under **Other**.
- **A field the person may not read is not drawn**, and a section with no field left disappears. The same holds for fields the chosen category hides; they come back with the category.
- Saving, conflicts and who may edit work as before.

Without a layout the page is unchanged. **New ticket** does not use the layout: it offers every field the person may write. A section title can repeat a built-in heading: one called "Details" shows under the panel's own "Details".

### Resolve

Resolve asks for a message to the requester, then does two things in this order:

1. Posts the message as a public reply.
2. Moves the state.

If the first fails, the ticket is not resolved. If the second fails, the dialog says the reply was sent, and **Retry** moves the state without posting it twice. Undo is offered only if the type publishes a transition back.

### Replies and work notes

A **public reply** goes to the requester. A **work note** is for the team; it is tinted and carries a lock and "team only".

- The server sends work notes only to callers with the `internal` right ([Comments and work notes](../database/comments-links.md)), so a requester without that right never receives one.
- **A note never turns into a reply.** If the caller loses `internal` while writing one, the text stays, sending is switched off, and the page says why.

The page does not lose your work when you leave. While there is unsaved field text, an unsent reply, work note or Resolve message, a save running or waiting, or an open conflict, both a reload (the browser's own warning) and in-app links such as **Back to the queue** are held. In-app, a prompt asks **Stay on the ticket** or **Leave and discard**; it works from the keyboard (Escape stays). If the only thing pending is a save that then succeeds, the page leaves without asking. No draft is stored.

A field's text stays in the box when its save fails, so you can try again by leaving the field again. A background refresh never removes a field you have typed into, unless you may no longer read it; then it is removed with a notice and its stored value is not shown.

### Workflows on a ticket (S89)

Built by [S89](../stories/s89.md). The **Workflows** card is under the dates. It lists the workflow runs on this ticket, newest first, each with its state.

| What the server answers | What the card shows |
|---|---|
| Runs | Name and state. **View run** only for a tenant admin or auditor (`can_open`); it opens the [run page](console-admin.md#one-workflow-run-s89) |
| A failed run, and you can't open it | "A tenant admin can see why." |
| No runs | "No workflow runs in the last 30 days" |
| 403 or 404 | No card |
| No answer | The error and **Try again**. If you raised the ticket, no card, because you may not be meant to have one |

**Earlier attempts (S88, PR #1632).** If a failed run was [retried](console-admin.md#one-workflow-run-s89), the card shows the newest run, with the failed ones under it as "Earlier attempts". Tenant admins and auditors see when each began and get **View run**. Other staff read "Earlier attempt", without a time or a link. Attempts that come on different pages of the list stay rows of their own.

The card asks once, when the page opens. A run that starts later shows after a reload.

### Replace a guest's ticket code (S72)

Added by [S72](../stories/s72.md) (TICK-1728). A [guest](nava-portal.md#guests-s72) who lost their code phones or visits. Staff check who they are speaking to, press **Replace ticket code** under Requester, and pass the new code on.

| The server answers | The dialog shows |
|---|---|
| 201 | The new code, once, with **Copy code**. Only **Done** closes it |
| 409 `guest_ticket_closed` | This ticket's code can't be replaced: it is finished and hasn't changed for 30 days, or its type is no longer on the support page |
| 409 `not_a_guest_ticket` | The ticket has no code: its requester didn't raise it as a guest, or it has moved to an account |
| 409 `code_already_issued` | The code was replaced, but can't be shown. **Replace again** gives another |
| 403 or 404 | You can't replace this ticket's code. Closing it reads the ticket again |
| Anything else | We couldn't replace the code. Trying again sends the same `Idempotency-Key` |

- **The code is in the dialog's state only** (`console/src/workspace/ticket/GuestCode.tsx`): never in the query cache, a toast, the address or browser storage.
- **Cancelling a code without a new one has no screen.** It is an API call ([how](../operations/support-portal.md#a-guests-code-s72)).

### Masked fields

The server leaves a masked field out of the record, the `PATCH` answer and the history, and it leaves out an empty field too. The page draws what it received, plus a blank field (an empty control, in schema order) when the caller's capabilities say it may read and write it, the type has an edit control for it, and it is neither `x-nava-secret` nor `writeOnly` nor hidden by an `x-nava-rule` (E5-1). A blank yes/no field offers blank, Yes and No. A masked field is not in the capabilities, so it shows no placeholder. The browser canary (CI-C5) checks the queue, the No group tab, New ticket and the ticket, on a stub API and on the real stack (TICK-1389, S49); types with categories have [their own walk](../security/09-acl-masks-read.md#types-with-categories-s60). See [ACL and masks on reads](../security/09-acl-masks-read.md).

When a save conflicts, the page looks up people's names by id only. Edited text never goes into a URL.

## Copy a person's id (S49)

Each person's name in the ticket's conversation and history has a small **Copy id** button beside it. It copies that person's full id, which a tenant admin can paste into [Explain access](console-admin.md#explain-access). It says "Copied" only after the copy worked, and says so when it did not. System entries have no button, and neither do people named inside a changed value.

The code is `console/src/shared/CopyIdButton.tsx`, shared by the portal and the workspace. Stitch: [conversation and history rows](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=1bcc38d42844469c9bf12a760f7a3104), [the button's states](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=a476a4e936004a7fae24aea536d685c7).

## The Stitch screens

The look comes from the Stitch project `Nava Platform — Unified UX`. It is private: you need to be signed in to an account that has access. Where Stitch holds two versions of a screen, both are linked.

| Screen | Stitch |
|---|---|
| The queue | [Workspace / Queue](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=dbe3d9bd59e94fba8426779d6faab035) |
| The queue: capped count | [Count capped](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=875f3d6087734fc28d887e3020192523), [second version](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=97ac6fbf8d1e4dd49f52aa0a903c73cb) |
| The queue: still indexing | [Field not ready](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=0214e1a1e2c1439ebb70044286566aab), [second version](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=bc1111cf9b7e4f838883b2c4231d6ece) |
| The queue: error | [Error](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=730ff964e4c14b63a74967e01fb351b1), [second version](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=d7b05843990e45ae947e5a5b24eb8228) |
| New ticket | [Portal / Raise a Request](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=c49f91e403214ce7b555462fd89c9842): it reuses the portal's form |
| The ticket | [Workspace / Record Detail](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=6f05bcbe39e04890ae6af9b2fec922c1), [Default (unassigned)](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=ff2703d75f9c405fb60362324c44f844), [second version](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=6f2f0eec511e41ae9438c6c35ff63fe2) |
| The ticket: category (S60) | [Category changed](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=ffbd607167b342388ff4c1ffed7d872f), [Retired category, locked](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=e0a5f6e1c83a4ffbbccbe7b669241cc0). The waiting change has no screen of its own. |
| The ticket: a category that can't be chosen (S61) | [A required field can't be filled in here](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=ecb8055aeddf4fb1b0b6bdc59e407e27) |
| The ticket with a layout (S55) | [Pinned, sections and Other](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=fcd150643e474c38a0e6aa085db277d8) |
| The ticket: work note | [Work note](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=11c9bac901544bc5b11b342464fc6cff), [second version](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=0dea6dec4ee54383aab6d02d29e92dcb) |
| The ticket: history | [History](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=95891c7016014540ac366bf4c96f2506), [second version](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=136a345ab4a04792af496415d51fa6b1) |
| The ticket: conflict | [Record Detail, Edit Conflict](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=742a8259b3de419c9e0ab36407fe15bd), [Edit conflict](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=16b483bcf8a34354ab7c0ce5621d59ee), [second version](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=d9fbc4bde4664488ad72c2a23ba951f1) |
| The ticket: workflows (S89) | [Running](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=542cad413b234bbaa2b9d5108238e0ec), [Several runs](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=e4c305f3bfaa454e810b5215a04c2a33), [Card states](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=798b7642743b4d8f964f7b41402cea5d) |
| The ticket: a guest's code (S72) | [Action shown](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=45d993c76dc146c698811db822f842a2), [Confirm](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=8ad5d9d0f3cd459b85dd16dd56bac57b), [New code](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=d34db6c2a7f145f295bf601c6ec5b4dc), [Ticket finished](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=cb99aaa520244afc8e5b2d65a05d00c8), [Not a guest](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=6e0b3e2bb96f41f798ee7ea86c035acf), [Could not replace](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=3595c1813bb14a72a5318b24274d2e47), [New code not shown](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=6b40718243cd4d4dac393bb86456e939), [Can't replace](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=bcddf1b29ced4c9da0536aa474a1b593) |
| The ticket: view only | [View only](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=b19e5a810dc44a668e79008f57e6ec3d), [second version](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=54aeae32e6ef4d20bf41059ccf6b2c57) |
| The ticket: resolving | [Resolve dialog](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=359242f3c3b342abbbaa4a0ee3550d53), [second version](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=3f94076226e34cb1ab015faace23f5c8) |
| The ticket: resolved | [Resolved toast](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=3099fe907d514cff819e1a2f29c61ac4), [second version](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=3e4232056b1c4df3b2409838355330c6) |

Differences left for later, by the UX Design Lead's ruling on TICK-1384: the queue has no table card, state dots, initials or filter chips, and "Still indexing" is a centred panel rather than an amber banner. Search, bulk select and a column picker, which Stitch also shows, are outside S48.

## Proving tests

| What | Where |
|---|---|
| Every queue state, masked columns, New ticket | `console/test/component/workspace.test.tsx` |
| Both tabs, the count (exact, capped, unknown, error), no group, masked group with and without `view=none`, the view kept, the admin's picker (loaded, failed, truncated) and the non-admin's (no request), both lists refetched after a save (S76) | `console/test/component/workspace-no-group.test.tsx` |
| ADR-013-A2 tests 1, 2, 3 and 8 in three browsers on the stub, with accessibility checks on both tabs | `console/e2e/workspace-no-group-stub.spec.ts` |
| Every ticket state: conflict, Undo, resolve, work notes, history, view only | `console/test/component/ticket.test.tsx` |
| Blank fields and the check before saving (ADR-013-E5) | `console/test/component/ticket-blank-fields.test.tsx` |
| Save again after a `412` (ADR-013-E6) | `console/test/component/ticket-save-again.test.tsx` |
| Changing category: the waiting change, its conflict, the lock, retired, labels (S60) | `console/test/component/category-forms.test.tsx`; on the real stack in three browsers, `console/e2e/category-stack.spec.ts` (CI-C8) |
| A category change that can't be completed, and never naming a hidden field (S61) | `console/test/component/admin-categories.test.tsx`, `admin-categories-masked.test.tsx` |
| The layout: pinned bar, sections, a masked section gone, category sections (S55) | `console/test/component/ticket-layout.test.tsx`; on a real stack, step 4 of `console/e2e/s55-kit.spec.ts` |
| Resolve hidden once resolved, a failed save with a queued edit, lost write access, a hanging save | `console/test/component/ticket-s48-fixes.test.tsx` |
| The **Workflows** card, every state and who gets it (S89) | `console/test/component/ticket-runs.test.tsx`; on a real stack, `console/e2e/s89-kit.spec.ts` |
| Replacing a guest's code: every answer, who sees the button, and that the code stays nowhere (S72) | `console/test/component/ticket-guest-code.test.tsx`; on a real stack, `portal/e2e/guest-kit.spec.ts` |
| A note never becomes a reply; edited text never reaches a URL | `console/test/component/ticket-security.test.tsx` |
| The fulfiller's journey and the two-session conflict, in three browsers on the stub, with accessibility checks | `console/e2e/workspace-ticket-stub.spec.ts` (CI-C8) |
| The queue and New ticket, in three browsers on the stub | `console/e2e/workspace-stub.spec.ts` |
| Keyboard only: the queue, New ticket and resolving | Both stub specs (CI-C7) |
| No masked value on any workspace screen, the No group tab included | `console/e2e/canary/` (CI-C5) |

**Known gaps:** the journey runs against a stub in CI; the real stack is covered by the [S48 kit](../../../acceptance/S48/README.md) and the [S76 kit](../../../acceptance/S76/README.md) only. In Firefox the ticket journey skips the group move and the accessibility scan, because Firefox crashes on them under Playwright. Chromium and WebKit run both.

## Related

- [The console](console.md), [The requester portal](console-portal.md), [The admin console](console-admin.md), [Design system](design-system.md), [Using the TypeScript SDK](../operations/sdk.md)
- [S48](../stories/s48.md), [S76](../stories/s76.md), [S60](../stories/s60.md), [ADR-013](../adr/adr-013.md), [ADR-015](../adr/adr-015.md), [ADR-013-A2](../adr/adr-013-a2.md)

[Back to the system map](index.md)
