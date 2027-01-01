---
title: "The admin console"
section: system
status: delivered
sources: [docs/adr/ADR-013-console-frontend-stack.md, docs/delivery/plan-adr-013.md, docs/acceptance/S49/README.md, docs/architecture/metadata-engine.md, console/src/routes/router.tsx, console/src/hooks/useMe.ts, console/src/admin/TypesList.tsx, console/src/admin/NewType.tsx, console/src/admin/TypeView.tsx, console/src/admin/CategoriesTab.tsx, console/src/admin/categories.ts, docs/acceptance/S61/README.md, console/src/admin/EditType.tsx, console/src/admin/DefinitionEditor.tsx, console/src/admin/Access.tsx, console/src/admin/Explainer.tsx, console/src/admin/AuditLog.tsx, console/src/admin/AuditExport.tsx, console/src/admin/audit.ts, console/src/admin/Theme.tsx, console/src/portal/theme.ts, docs/acceptance/S52/README.md, console/test/component/theme.test.tsx, console/src/admin/model.ts, console/src/admin/common.tsx, console/src/shared/CopyIdButton.tsx, sdk/ts/src/client.ts, api/paths/audit.yaml, console/test/component/admin-types.test.tsx, console/test/component/admin-access.test.tsx, console/test/component/admin-audit.test.tsx, console/test/unit/admin-model.test.ts, console/test/unit/audit.test.ts, console/test/component/admin-categories.test.tsx, console/test/unit/admin-categories.test.ts, console/e2e/category-admin-stack.spec.ts, console/e2e/admin-stub.spec.ts, console/e2e/admin-audit-stub.spec.ts, console/e2e/canary/screens.ts, console/e2e/canary/routes.ts, docs/acceptance/S55/README.md, docs/acceptance/S55/tools/seed.mjs, console/src/admin/LayoutTab.tsx, console/src/admin/layoutModel.ts, console/src/admin/ImpactPanel.tsx, console/src/admin/approval.ts, console/src/admin/ChangeRequests.tsx, console/src/admin/ChangeRequestDetail.tsx, console/src/admin/AccessView.tsx, console/src/admin/TwoPerson.tsx, console/e2e/s55-kit.spec.ts, console/src/admin/workflows/route.tsx, console/src/admin/workflows/api.ts, console/src/admin/workflows/useDraftSaving.ts, console/src/admin/workflows/CheckPage.tsx, console/src/admin/workflows/parts.tsx, docs/acceptance/S87/README.md, console/src/runs/RunPage.tsx, console/src/runs/Steps.tsx, console/src/runs/route.tsx, console/test/component/run-route.test.tsx, console/test/component/runs-screens.test.tsx, console/test/component/runs-api.test.tsx, console/src/admin/workflows/BoardPage.tsx, console/src/admin/workflows/lines.ts, console/src/runs/RetryDialog.tsx, console/src/runs/RunDiagram.tsx, docs/acceptance/S88/README.md]
adrs: [ADR-013, ADR-024, ADR-004, ADR-007-A2, ADR-007-E2, ADR-010, ADR-010-A7, ADR-012-A1, ADR-014, ADR-015, ADR-024-E4]
stories: [S49, S46, S47, S48, S16, S30, S61, S50, S52, S53, S54, S55, S87, S89, S88]
operations: [getMe, listEntityTypes, getEntityType, createEntityType, publishEntityTypeVersion, getEntityTypeVersion, listEntityTypeBackfillFailures, getEntityTypeAccess, putEntityTypeAccess, explainAccess, listAuditEntries, exportAuditEntries, listPrincipals, getTenantTheme, putTenantTheme, listGroups, evaluateEntityTypeAccess, createAccessChangeRequest, createAccessSettingChangeRequest, listAccessChangeRequests, getAccessChangeRequest, approveAccessChangeRequest, rejectAccessChangeRequest, withdrawAccessChangeRequest, getTenantAccessTwoPerson, putTenantAccessTwoPerson, listWorkflowDefinitions, listWorkflowDefinitionVersions, getWorkflowDefinitionVersion, listWorkflowStepTypes, getWorkflowDefinitionDraft, putWorkflowDefinitionDraft, deleteWorkflowDefinitionDraft, checkWorkflowDefinitionDraft, publishWorkflowDefinitionDraft, putWorkflowDefinitionState, getWorkflowRun, stopWorkflowRun, getWorkflowBoard, retryWorkflowRun]
packages: [internal/server, internal/authz, internal/audit]
invariants: [I1, I2, I5]
---

Built by [S49](../stories/s49.md) (TICK-1372, story PR #1312); the [Categories tab](#categories-s61) by [S61](../stories/s61.md). The [Portal theme](#portal-theme-s52) screen is [S52](../stories/s52.md). The [impact panel and approvals](#the-impact-of-a-change-s55) and the [Layout tab](#layout-s55) are [S55](../stories/s55.md). The [workflow builder](#workflows-s87) is [S87](../stories/s87.md), the [board](#the-board-of-a-workflow-s88) and **Retry** are [S88](../stories/s88.md). This page covers the admin screens; [The console](console.md) covers the app they run in.

## In plain words

A tenant's administrators get their own part of the console. There they look at and change the fields of each ticket type, decide who may see and do what, ask why a given person can or can't see a given ticket, and read and download the log of every change. They also build the workflows that run by themselves (S87) and choose the portal's colours, corners and font (S52). Before this, all of it needed a developer and the API.

The screens have no special rights. The server already had every route, and it checks every request again.

## Who can open it

Members of the tenant's `admins` group see **Admin** in the side menu (`areasFor`, `console/src/hooks/useMe.ts`). Anyone else who opens an `/admin` address gets the permission-denied page. That only decides what is drawn: each route has its own check on the server.

**Auditors** are members of the tenant's `auditors` group itself, not of a group below it, who aren't also in `admins` (`isAuditor`, same file). Since [S88](../stories/s88.md) (PR #1633) **Admin** in their account menu opens the audit log, and the side menu there has only **Workflows** and **Audit log**. They change nothing.

| Page | What an auditor gets |
|---|---|
| Audit log | The whole page, with **Export** |
| Workflows (S87) | The published workflows, without drafts |
| A workflow's [board](#the-board-of-a-workflow-s88) (S88) | The runs on tickets they may read |
| A [workflow run](#one-workflow-run-s89) (S89) | The page, without **Stop run** and **Retry** |
| Any other admin page, a workflow's builder included | "Only tenant admins can open this page". The page's data isn't asked for |

For the workflow list, the board and a run, the server's answer alone decides, so their addresses ask it for everyone. Other staff get the permission-denied page for the first two and "not found" for a run.

## The screens

| Screen | Address | What it shows |
|---|---|---|
| Entity types | `/admin` | Every type: name, key, number prefix, version. 50 at a time, with **Load more**. |
| New entity type | `/admin/types/new` | Name, key and number prefix, then the field editor on a starting definition. All three stay editable after **Continue to fields**. The key `new` is refused, because `/admin/types/new` is this page. A refused create shows the server's message above the form (with its `Reference`) and marks the key or prefix that is already in use; everything typed and every field added is kept. |
| One entity type | `/admin/types/<key>` | Tabs **Fields**, **Categories** (S61), **Layout** (S55), **States** and **Versions**, and the backfill banner. |
| Edit fields | `/admin/types/<key>/edit` | The field editor. |
| Access rules | `/admin/types/<key>/access` | The rules, the masks, the impact of the change (S55), and **Explain access**. It opens from a button on the type's page; it is not one of the tabs. |
| Access change requests (S55) | `/admin/access-change-requests` | Changes waiting for a second administrator, and the decided ones. The side menu shows how many can be approved now. |
| One request (S55) | `/admin/access-change-requests/<id>` | What would change, the impact, and the buttons this person may use. |
| Two-person approval (S55) | `/admin/settings/two-person` | The switch for the rule. In the side menu under **Embedding & settings**. |
| Workflows (S87) | `/admin/workflows` | Every workflow: what starts it, its version, whether it is on, and how many of its runs failed (S88). **New workflow**, and a menu on each row. An auditor can read it, without drafts. |
| One workflow (S87) | `/admin/workflows/<key>` | The builder, with **Check and publish**. Only in a window at least 1024 pixels wide. |
| A workflow's board (S88) | `/admin/workflows/<key>/board` | How many runs failed and how many are at each step, with their tickets. Opened with **See runs** in the list. |
| One workflow run (S89) | `/admin/workflow-runs/<id>` | The run's state and steps, as a list or a diagram, **Stop run** and **Retry** (S88). Opened from the [ticket's card](console-workspace.md#workflows-on-a-ticket-s89) or the board, not from the menu. |
| Audit log | `/admin/audit` | The timeline, one entry's details, and **Export**. |
| Portal theme (S52) | `/admin/theme` | The portal's colours, corner sizes and font, with a preview and a contrast check. In the side menu under **Embedding & settings**. |

## API calls each screen makes

Every call goes through `@nava/sdk` with the session's token. The tenant is the token's; no screen sends one.

| Screen | Calls |
|---|---|
| Entity types | `listEntityTypes` |
| New entity type | `createEntityType` |
| One entity type | `getEntityType`; `getEntityTypeAccess` for the **Masked** tags; `getEntityTypeVersion` for each version you open; `listEntityTypeBackfillFailures`; `publishEntityTypeVersion` with `If-Match` from the Categories and Layout tabs |
| Edit fields | `getEntityType`, `publishEntityTypeVersion` with `If-Match` |
| Access rules | `getEntityType` for the fields and states, `getEntityTypeAccess`, `putEntityTypeAccess` with `If-Match`, `explainAccess`, `listPrincipals` and `listGroups` for the names in rules and masks; `evaluateEntityTypeAccess` while you edit, `createAccessChangeRequest` (S55) |
| Access change requests | `listAccessChangeRequests`, 50 a page; `listPrincipals` |
| One request | `getAccessChangeRequest`, `getEntityTypeAccess`, `getEntityType`, `evaluateEntityTypeAccess`, then `approveAccessChangeRequest`, `rejectAccessChangeRequest` or `withdrawAccessChangeRequest` |
| Two-person approval | `getTenantAccessTwoPerson`, `putTenantAccessTwoPerson` to turn it on, `createAccessSettingChangeRequest` to turn it off |
| Workflows | `listWorkflowDefinitions`, `putWorkflowDefinitionDraft` to create, `getWorkflowDefinitionDraft` and `deleteWorkflowDefinitionDraft` to discard, `putWorkflowDefinitionState`; `listEntityTypes`, `getEntityType` and `listGroups` for the record types, fields and teams; `getMe` |
| A workflow's board | `getWorkflowBoard`: once for the numbers, then with `runs` for each page of tickets |
| One workflow run | `getWorkflowRun`; `stopWorkflowRun` for **Stop run**; `retryWorkflowRun` for **Retry**; `getWorkflowDefinitionVersion` for the diagram, only when it is opened, and `getEntityType` if the workflow starts on a date |
| One workflow | `getWorkflowDefinitionDraft`, or without a draft `listWorkflowDefinitionVersions` and `getWorkflowDefinitionVersion`; `listWorkflowStepTypes`; `putWorkflowDefinitionDraft` with `If-Match`; `checkWorkflowDefinitionDraft`, and with each check `listWorkflowDefinitions`, for whether the workflow is on and what starts the live version; `publishWorkflowDefinitionDraft` with `If-Match`; the same type and team calls |
| Audit log | `listAuditEntries`, `exportAuditEntries`, `listPrincipals` for names |
| Portal theme | `getTenantTheme`, `putTenantTheme` with `If-Match` |

<!-- gen:operations ids=listEntityTypes,getEntityType,createEntityType,publishEntityTypeVersion,getEntityTypeVersion,listEntityTypeBackfillFailures,getEntityTypeAccess,putEntityTypeAccess,explainAccess,listAuditEntries,exportAuditEntries,listPrincipals,getTenantTheme,putTenantTheme,listGroups,evaluateEntityTypeAccess,createAccessChangeRequest,createAccessSettingChangeRequest,listAccessChangeRequests,getAccessChangeRequest,approveAccessChangeRequest,rejectAccessChangeRequest,withdrawAccessChangeRequest,getTenantAccessTwoPerson,putTenantAccessTwoPerson,listWorkflowDefinitions,listWorkflowDefinitionVersions,getWorkflowDefinitionVersion,listWorkflowStepTypes,getWorkflowDefinitionDraft,putWorkflowDefinitionDraft,deleteWorkflowDefinitionDraft,checkWorkflowDefinitionDraft,publishWorkflowDefinitionDraft,putWorkflowDefinitionState -->

## Entity types

### Looking at a type

- **Fields**, in schema order, each with its kind and its tags: Required, Filterable, Unique, Immutable, Secret, and **Masked** when an access mask names it.
- **States** lists the states, the initial one and the transitions. It is read-only.
- **Versions**, newest first. Opening one shows when it was published, its compatibility class and its fields.

**The backfill banner.** Some field changes make the platform rewrite old tickets in the background ([The metadata engine](core-metadata.md)). While that runs, the banner shows how many are rewritten and how many remain ("more than 1,000" above that) and refreshes every 5 seconds. If some tickets could not be rewritten, it lists their record ids and error codes. No banner means nothing is running.

### Changing fields

- **Add** a top-level field: text, whole number, number, yes/no, date and time, or drop-down.
- **Edit** a field's title, description, choices, default, whether it is required, and its four tags.
- A field can't be removed and its kind can't change; the server would refuse both.
- Before you publish, the page **predicts** "safe", "needs a backfill" or "will probably be refused". It is a hint from the rules in [metadata-engine.md](../../../architecture/metadata-engine.md) and never blocks. The server decides.
- A refusal puts each message on the field it is about, or at the top. What you typed stays.

**What the editor doesn't know, it leaves alone.** An unknown schema keyword goes back exactly as it was read. The [form layout](core-metadata.md#form-layout-s54), the categories and the number format are not sent, and the server keeps what a publish leaves out.

## Categories (S61)

Added by [S61](../stories/s61.md). The **Categories** tab gives each category of a ticket type its own fields ([ADR-015](../adr/adr-015.md)). Every control edits a draft; nothing changes until **Publish new version**. What the server accepts is in [The metadata engine](core-metadata.md#categories-s59).

**The selector** is the drop-down whose choice is the ticket's category. The tab offers shared text drop-downs that have no default, no show rule, no secret or write-only flag and no fixed column. With none, it says so and links to **Edit fields**. After the first publish the selector can't be changed.

| You can | How it works |
|---|---|
| Set up a category | Each choice of the drop-down is listed. One without an entry of its own reads "Shared fields only". Publish is off until one category is set up, and the page says why. |
| Add a category | The new choice and its fields go in one publish. At most 50 categories; the count leaves out choices that are "Shared fields only". |
| Add a field | A name a shared field has is refused at once. A name another category has reuses that category's definition. |
| Edit a field used in several categories | The change applies to all of them, and the page says which. **Required** is set per category. |
| Make a field required | Not offered where staff couldn't always fill the field in: a date and time, a `uuid`, a read-only field, or a kind without a control. The page says why. Turning it on for a published field leaves existing tickets as they are. |
| Retire a category, bring it back | The whole category, never one field. New tickets stop offering it; tickets in it still work. |
| Lock the category | "Allow the category to be changed on a saved ticket", on at first. Off sets `x-nava-immutable` on the selector. A ticket without a category can still be given one. |
| Delete | Only what has not been published yet. The page says why: existing tickets may hold data in published fields. |

**What a publish sends.** The whole schema, fixed columns and states, plus `categories`, in one request with the opened version in `If-Match`. It never sends `layout`, so the server keeps the current one, and never `categories: null`. Members of `categories` the tab doesn't know go back as they were read.

| Refusal | What the page shows |
|---|---|
| `412`: someone else published | Says so, keeps what was typed, and offers **Load the latest version**, which discards it |
| `categories_not_enabled` | "Categories are not turned on for this installation" ([Turn on categories](../operations/categories.md)) |
| `category_field_conflict` | On the field: the name is a shared field's, or another category defines it differently |
| `invalid_layout` for a required category field | Three steps: publish it as optional, place it on the portal form, then require it. The second step is on the [Layout tab](#category-fields-on-the-layout-tab) (S55) |
| `index_quota_exceeded` | Too many filterable fields; turn one off |
| `schema_breaking_change` | The change would break existing tickets |
| Anything else | The server's text, on the field it names or at the top |

A refusal saves nothing. The draft survives a switch to another tab and a publish on the Layout tab, and leaving the page by an in-app link asks first.

## Layout (S55)

Added by [S55](../stories/s55.md). The **Layout** tab arranges a ticket type's form ([ADR-014](../adr/adr-014.md)). The [portal form](console-portal.md#a-form-with-a-layout-s55) and the [ticket page](console-workspace.md#a-ticket-with-a-layout-s55) follow it. Every control edits a draft; nothing changes until **Publish layout**. Every move has a button, so nothing needs a mouse or dragging.

| You can | How it works |
|---|---|
| **Pin** a field | At most 6. They show at the top of the ticket, and first on the portal if they are on it. **Unpin** puts the field first in the first section. |
| **Add section**, **Rename**, **Remove** | At most 50, with a title of 1 to 80 characters. Removing one moves its fields to **Other (unplaced)** and off the portal. |
| **Move to section**, **Move up**, **Move down** | For fields. Sections have Move up and Move down too. |
| **On portal** | Whether the portal asks for the field. Only a pinned field or one in a section can be on it; for a field under **Other** the switch is off and can't be used. |
| **Include as portal step** | Puts all of the section's fields on the portal, or takes them all off. A section with at least one portal field is a step; steps follow the order of the sections. |

- **No layout yet:** the tab starts with the fields in one section, "Details", and on the portal. Fields that fill fixed columns, such as the state, start under **Other (unplaced)**, unless the portal must ask for them.
- **Live preview** shows the **Portal** or the **Workspace**. It uses the same rules as the real pages, with empty controls and no ticket data.
- **Checks while you edit:** a required field without a default must be on the portal, except the state and the requester, as on the server. Until it is, **Publish layout** is off and the field's row says why.
- **Masked fields** are tagged "Masked for you" and left out of the preview. The tab does this for every field that has a mask, even one you may read. If the masks can't be loaded, the tab shows an error, not an unmasked preview.

**Publishing** makes a new version of the type, with the opened version in `If-Match`. It changes no ticket. A refusal (`422 invalid_layout`) is shown on the field it names, or at the top. If someone else published first, the page says the type has a newer version. The draft stays in both cases. The tab keeps the whole version it opened with while it holds edits, so a background refresh never moves the `If-Match` version under your draft. A tab with no edits moves to the newest version by itself. Categories and Layout each keep their own draft: publishing on one does not discard edits on the other. After a Layout publish the tab shows a spinner until the full type has been read again, or the error panel with **Try again** if that read fails (the publish answer has no category fields, so the tab is never drawn from it); "Layout published as version N" stays visible meanwhile.

### Category fields on the Layout tab

On a type with [categories](#categories-s61) the tab lists the shared fields and every category's fields. A category's field has the tag **Category field** and is placed like any other.

- **Required in a category:** the field is tagged "Required in Hardware". Without a default it must be on the portal, even when that category is retired. Until it is, **Publish layout** is off, a message at the top counts such fields, and each one's row says what to do.
- **The preview has its own category.** Change the category field in the preview to see each category's form. This choice is never saved or published. Retired categories are not offered.
- **When the preview shows no category fields:** in both previews when the category field is masked or every category is retired, and in the **Portal** preview also when the category field is not on the portal.
- **Other show and hide rules** don't hide a field in the preview. They do on the real form and ticket.

### Before you put a field on the portal

A requester is only asked for fields they may write. The default access rule lets them write **Short description** and **Description**, so any other field stays off their form even when it is **On portal**. The tab does not warn about this. First:

1. Add the field to the `fields` list of the rule that lets requesters write (`default_requester_new` in the default rules). The access page doesn't show that list, so this step needs the API ([Access API](access-api.md), [ADR-010-A7](../adr/adr-010-a7.md)).
2. This gives people more access. While the two-person rule is on, file it as a change request and have a second administrator approve it.
3. Then put the field on the portal here and publish.

## Access rules

The page edits the type's access document ([Access API](access-api.md)). With none published, it says nobody can see these tickets yet, and starts from an empty one.

### Rules

Each rule is a card: a sentence, and its operations as tags (`read`, `write`, `internal`, `transition`).

| In the form | Choices |
|---|---|
| Who (any one is enough, at least one needed) | Members of the named groups or users; the requester; the assignee; people the ticket is shared with |
| Conditions (all must hold) | State, requester, assignee or assignment group, compared with a list of values, the signed-in person or their groups |
| May move tickets to | Target states, only when `transition` is the rule's only operation |

A rule of any other shape is edited as JSON, and so are the named conditions. Bad JSON blocks the save. A rule you don't touch goes back as it was read.

When a rule lists several "member of" entries in one "any", the page shows them as one list (all groups and all users, each once) and saves them as one entry once you edit the rule. A rule you don't edit goes back as it was read. The values of a condition can be typed with commas: `new, closed` is two values.

Groups are shown by path, and people by name, in the rule's sentence as well as in its editor. Anything else is a short id, with the full id on hover. **Search groups** finds any group of the tenant by part of its path (S55). To name a person, paste their id; the server refuses an id from outside the tenant.

### Masks

A mask hides a field from everyone its **Can read** list doesn't name. **Can change** says who may write it, and may only name people who can read it.

**Leaving a mask out of a save would expose the hidden field.** The server replaces the whole list, so the editor is built around that:

- Every save sends the full `masks` list, even when only a rule changed.
- A mask on a field the schema doesn't have is shown as **Unknown field** and goes back unchanged. Only **Remove mask** takes it out. Since S61 the picker also lists the fields of every category, in a group of their own and tagged **Category field**, so a mask on one is no longer unknown.
- A mask that is already published can't be moved to another field. Remove it and add a new one.

### The impact of a change (S55)

While you edit, the **Dry-run impact** panel asks the server what the draft would do (`access:evaluate`, 300 ms after the last change). Nothing is written and no ticket is read.

| The panel shows | Meaning |
|---|---|
| **Narrowing** | Only takes access away. Publishes at once. |
| **Widening** | Gives someone more access, or can't be shown not to. Needs a second administrator while the two-person rule is on. The reasons are listed in words. |
| **First version** | The type had no rules. Publishes at once. |
| A row per operation | People before and after: "all" tickets, "some" (depends on the ticket) or "none" |
| A line per masked field | How many people can use it before and after, such as "Read: 1,840 people can use it → 14". Counts only, never a value. |
| "About" | Above 256 group combinations the counts are approximate |

A rule the server would refuse shows its message on the rule or mask, and **Publish access** is off until it is fixed. If the check fails or too many run at once, the panel says so; you can keep editing and publish.

### A change that needs a second approval (S55)

While the [two-person rule](core-acl.md#two-person-approval-s53) is on, **Publish access** on a widening change publishes nothing. The page says why and offers:

- **Request approval:** files the change. The page shows **Request filed**, when it expires (7 days) and a link, and goes back to the published rules.
- **Keep editing.**

```mermaid
flowchart TD
    A[Publish access] --> Q{Does it give<br/>anyone more access?}
    Q -- no --> P[Published at once]
    Q -- "yes, rule on" --> N[Nothing published:<br/>the reasons, and Request approval]
    N --> R[Pending, for 7 days]
    R -- "another admin approves" --> V[New access version,<br/>published by the approver]
    R -- "another admin rejects" --> X[Closed]
    R -- "the requester withdraws" --> X
    R -- "7 days pass" --> E[Expired: file a new one]
    R -- "other rules are published first" --> S[Stale: file a new one]
```

### Access change requests (S55)

The list has the tabs **Pending**, **All**, **Approved**, **Rejected** and **Withdrawn**. Each row shows what it changes, the first reason, who asked, how old it is and when it expires. "Pending · Stale" and "Pending · Expired" can't be approved.

One request shows **What changes**: the whole before and after of every rule, condition and mask that differs. Groups and people are labelled apart, because a person could name themselves like a group. The impact is worked out again when the page opens, not read from the request.

| Who | Buttons |
|---|---|
| The person who asked | **Withdraw request** only |
| Another administrator, while it can be approved | **Approve** and **Reject** |
| Another administrator, stale or expired | **Reject** only |

- **Approve stays off until both the comparison and the impact have loaded.** If either can't be loaded, the page says the request can't be approved from here.
- A stale or decided request shows the rules it holds, without a comparison.
- The server decides who may approve, and checks again on the click. The page puts its refusals in words: it is your own request; you became an administrator after it was filed, or share an email address or sign-in identity with the person who asked; it expired; it is stale; it was already decided.
- After an approval the page shows "Applied as access version N" and "Published by (approver)".

### The two-person rule (S55)

**Two-person approval** has one switch. Turning it on takes effect at once. Turning it off files a request: the switch stays **On** and can't be used, and the page links to the request until another administrator decides. A tenant with one administrator asks the operator ([nava-onboard](nava-onboard.md#turning-the-two-person-rule-off-for-a-one-admin-tenant-s53)).

### When someone else saved first

Both editors send the version they opened in `If-Match`. If a newer one exists the server answers `412`, and nothing is overwritten.

```mermaid
sequenceDiagram
    participant A as Admin A
    participant P as Access rules page
    participant C as nava-core
    participant B as Admin B
    A->>P: opens the rules (version 4), starts editing
    B->>C: saves version 5
    A->>P: Save
    P->>C: putEntityTypeAccess, If-Match W/"4"
    C-->>P: 412 version_conflict
    P->>A: "Someone else published a newer version", the edits stay
    A->>P: Load the latest version (discards the edits)
```

- The page never sends the edits again by itself.
- A background refresh never replaces what you are editing, and never moves the version that will be sent.
- A message from a refused save stays with the rule or mask it was returned for, even after another one is removed. It goes when that rule or mask is removed, or at the next save.
- Pressing Save again after a network error reuses the same `Idempotency-Key`, so it can't publish twice. The same goes for a server error (5xx) and for `409 idempotency_in_flight`, when the first request may still be running. Any edit makes a new key, and so does any other refusal (4xx): the server repeats a stored refusal for its key, so the next try needs a new one (S61, PR #1341).

## Explain access

Give it a record id and a user id. It answers for the type of the page:

| Line | Meaning |
|---|---|
| Decision | `allow` or `deny`, for reading the ticket |
| Policy | The rule that allowed it |
| Masked fields | Fields hidden from that person, among those you may read yourself |
| Internal notes | Whether they may see work notes |
| Access version | The version it read |
| Trace | Each named condition it reached, and whether it held |
| Voided policies | Rules that grant nothing because they are no longer valid |

- The answer clears as soon as either id changes or the rules are saved; a slow answer for old ids is never shown.
- It reads the **published** rules only, and says so while you have unsaved edits.
- An unknown id and another tenant's id get the same answer: "No such record or person in this tenant".

**Where the ids come from.** The record id is the last part of the ticket's address. A person's id comes from **Copy id**, the small button beside each name in a ticket's history and comments, in the [portal](console-portal.md) and the [workspace](console-workspace.md#copy-a-persons-id-s49). There is no people search.

## Workflows (S87)

Built by [S87](../stories/s87.md) on the API of [S90](../stories/s90.md) ([ADR-024](../adr/adr-024.md) D1 to D5). The code is in `console/src/admin/workflows/`.

### Canvas and outline

Both edit the same draft in memory (`model.ts`), so a change in one is in the other.

- **Canvas:** the only component that uses React Flow (`WorkflowCanvas.tsx`). **+** on a line adds a step there. Since S88 a line goes around the steps, never behind one, and each label sits on its own line (`lines.ts`). The run's [diagram](#one-workflow-run-s89) is the same component, read-only.
- **Outline:** a tree of the same steps, for the keyboard. A step that two paths lead to appears once; the other path says "Continues at: …".
- **No loops:** "Next, go to" doesn't list a step that would make one.
- **The start** is named with its day: "Contract End date is due", or "30 days before Contract End date" for an offset set through the API. If the builder can't read the offset, it names only the date field. The list shows "–" for such a draft. A `when` condition isn't mentioned.
- **See runs** in the row's menu opens the [board](#the-board-of-a-workflow-s88) (S88). **See versions** is there but off: its page comes later.
- **Undo and redo** work on every change. A workflow has at most 200 steps.

**Step forms** are drawn from what `listWorkflowStepTypes` says about each type, not written for each type. The page shows a step read-only if it has a [policy test](../tour/08-workflows.md#the-named-policy-test) or a control this console doesn't know. The fields to choose from are the record type's own. A field of a category isn't offered, whatever its type; nor is a person, a secret field, another id, a list or an object. If one was set through the API, its value is shown in a read-only box and kept. A secret field's value isn't in the page: the box says "Hidden value". A workflow that sets or tests one can't be published.

- **"is one of":** a blank row or an empty list isn't stored, so the check asks for the value. A chosen value that is no longer an option stays as a ticked box, "(no longer an option)", and can be ticked again.
- **A text field left empty in "Fields to set":** the form says that the step clears the field, if the field can be empty.
- **A number field with other text,** such as "5 days": the form says "Enter only a number, such as 5." once you leave the box, and the check page lists it as a problem. The API doesn't check this.
- **An operator this console doesn't know** reads "Choose…".

### Saving

There is one draft per workflow, on the server, shared by the tenant's administrators. The builder saves it one second after the last change, with `If-Match`.

| What happens | What the page does |
|---|---|
| No answer, or a server error | "Not saved. Trying again.", three more tries, then **Try again** |
| A colleague saved first (412) | Says who and when, and stops saving. Their draft is never overwritten |
| A colleague published or discarded the draft (404) | "This draft no longer exists". **Keep as a new draft** saves your edits |
| 500 drafts already, or the draft is too large (422) | Says so, and doesn't send it again by itself |
| You leave after a save has failed or was refused | Asks first |
| You follow a link in the console while the page says "Saving" | Sends the change and leaves, without asking |
| You reload or close the page before the change is saved | The browser asks first |
| The window gets narrower than 1024 pixels | Opens the list. If a save has failed, or a publish has no answer yet, asks you to widen the window instead |
| The address of a workflow that doesn't exist, or of another tenant's | "We can't find this workflow". Both look the same |

Long numbers stay exactly as they were written, because the page reads and sends the workflow as text ([SDK](../operations/sdk.md#workflow-calls-s87)).

### Check and publish

| What the server answers | What the page shows |
|---|---|
| Problems | One row each, with the step's name and a sentence. **Go to step** opens the step and marks it. **Publish** is off |
| No problems | "No problems found", and **Publish version N** |
| No problems, and the workflow is switched off | Also "This workflow is switched off": version N starts nothing until you switch it on, in the list |
| No problems, and the warning `result_hidden_for_some` (S89) | That some people can't see how the workflow ended, and at which step. Publishing is still possible |
| Records already due, for a start on a date | How many, and the choice to start for them too. Only if no version is live, or the live one has another start, date field or number of days: otherwise the server ignores the choice |
| A step or the start uses a secret field (`secret_field`) | The field's name, and to remove it or choose another. For the start: save the draft through the API without it, or create a new workflow |
| A condition compares with `null` (`null_comparison`), which only a draft saved through the API can do | The field's name, and to set a value or choose another field; for a branch step also the number of the case. For the start: save the draft through the API without it, or create a new workflow. The step's form shows such a value as an empty box, as "Choose…", or as "Empty value" |
| The start's date field can't be used (`date_field_required`) | Create a new workflow with another date field, because the start can't be changed here |
| The check or the list of workflows can't be read | "We couldn't check the draft", and **Check again** |
| Someone published meanwhile (409 `version_changed`) | Who and which version. Nothing was published and the draft stays |
| A value looks like a secret (422 `config_secret_in_content`) | Where it is, one place at a time. The page shows no name from the draft, because the same secret could be in a name |
| The change is too large (422 `change_too_large`) | Nothing was published; remove steps or shorten values |
| You are no longer an administrator (403) | Nothing was published; ask an administrator |
| No clear answer | "We couldn't confirm that version N was published". **Try again** sends the same `Idempotency-Key`, so it can't publish twice |

Codes: [API errors](api-errors.md#workflow-draft-codes-s90).

## The board of a workflow (S88)

Built by [S88](../stories/s88.md) ([ADR-024](../adr/adr-024.md) D8, [ADR-024-E4](../adr/adr-024-e4.md); PRs #1642 and #1647). The code is `console/src/admin/workflows/BoardPage.tsx`. For tenant admins and auditors.

Entries are on one side, and the tickets of the chosen one, oldest first, on the other. The entry and the version are in the address, so a link opens the same list.

| Entry | Counts |
|---|---|
| **Failed** | Every failed run, wherever it failed. Always first, and chosen when the page opens |
| Each step | The open runs that stand there, also "0". In the order of the workflow |
| **Hidden step** | Open runs at a step that depends on something hidden from you, or that went on from such a choice, and open retried runs if any choice in their version is hidden from you ([rules](core-masks.md#the-board-and-retried-runs-s88)). Only there if something is hidden from you |
| **Not in the current version** | Steps that only an older version has, if runs are still there |

- **Only records you can open are counted.** The page says so.
- **"Not all counted"** stands in place of a number if there are more than 1,000 runs ([why](../database/workflow-state.md#the-board-and-retry-s88)). If you may read every ticket of the type and no field is masked from you in any type, you get exact numbers, as long as all versions are shown together. The list goes on with **Load more**.
- **Version** limits the board to the runs of one version. It starts at **All versions**.
- **A failed run's row** says when it failed and at which step, or "at or after" a step if that is all we know. If a decision in the workflow is hidden from you, the time is left out, and so is the step if the run may have failed at a hidden one.
- **The ticket's number** is a link only if you have the workspace. The link to the builder is only for admins, in a window at least 1024 pixels wide.
- **An address with an entry that isn't on your board** opens **Failed**.
- **The board doesn't refresh by itself.**

## One workflow run (S89)

Built by [S89](../stories/s89.md) ([ADR-024](../adr/adr-024.md) D8). The code is in `console/src/runs/`.

The page shows the workflow and its version, the ticket, when the run started and ended, and its steps in order with the time and the way out of each. For a wait it says until when; for a failed run, at which step and why.

| Who | Sees |
|---|---|
| Tenant admin | Everything above, **Stop run** while the run is open, and **Retry** if it failed and can be retried |
| Auditor | The same page, without **Stop run**, **Retry** and the link to the workflow. The ticket's number is a link only if they have the workspace |
| Anyone else | The "not found" page, for every address |

**Notices**

| When | The page says |
|---|---|
| Temporal keeps failing to continue the run | "This run isn't moving" |
| The tenant is suspended | "This run is on hold" |
| The workflow decides on a field hidden from you | "Further steps hidden. They depend on information you can't see." ([rules](core-masks.md#workflow-runs-s89)) |
| The run began during the upgrade to S89, on a worker that didn't record steps yet | "Earlier steps not recorded." |

**Stopping one.** "Stop this workflow run?" asks first; **Keep running** goes back.

| What the server answers | What the page shows |
|---|---|
| Stopped | "Run stopped." |
| 409 `run_closed` | "This run had already ended. Nothing was changed." |
| Another error, or nothing within 15 seconds | "We couldn't confirm that the run stopped. Try again." It sends the same `Idempotency-Key`, so it can't stop twice |

**Retrying one (S88, PR #1632).** The dialog names the step the new run starts at, or says "at the step that failed" if the page doesn't tell you which. It warns that the ticket may have changed and that earlier conditions aren't checked again. If a newer version is published, it says that the retry still uses the old one.

| What the server answers | What the page shows |
|---|---|
| Started | The new run's page: "Retry started." While the run is "Starting", the page asks again every 2 seconds, for at most 20 seconds |
| 409 `already_retried` | "The retry didn't start. This run had already been retried.", with a link to the retry |
| 409 `workflow_off` or `not_retryable` | "The retry didn't start.", and that the workflow is switched off or the run can't be retried |
| 403 or 404 | The dialog closes, and the permission-denied or "not found" page takes the place of the run |
| Any other error, or nothing within 15 seconds | "We couldn't confirm that the retry started. Trying again won't start a second run." It sends the same `Idempotency-Key` |

A run that can't be retried has no **Retry**. The page says why, unless [the reason is hidden from you](core-masks.md#the-board-and-retried-runs-s88). A retried run says "Started by: Retry" and links to the failed one.

**List or diagram (S88, PR #1630).** **List** is the default and shows the steps the run reached. **Diagram** draws the whole of the run's own version of the workflow, read-only, and marks each step it reached: done, running, waiting, not finished (the run isn't moving), failed, stopped, or how the workflow ended. Lines the run took are solid, the others dashed. It is marked only from the steps in the server's answer: if later steps are hidden from you, they stay unmarked, with "Further progress hidden. It depends on information you can't see." In a window narrower than 1024 pixels there is only the list.

## Audit log

Every change to tickets and to configuration, newest first, 50 at a time. Filter by domain (`record`, `config`, `audit`), by subject, or by "After seq #", which keeps only sealed entries above that number. The title, **Export** and the filters stay in place while a new filter loads or fails; only the list below them shows the loading or the error. A signed-out answer still replaces the page.

Opening an entry shows who did it, when, its hash, and the change. **Integrity** reads *Sealed*, *Not sealed yet* or *Redacted* ([Audit chain](../security/10-audit-chain.md)).

**"hidden" appears only where the server sent `{"redacted": ...}`.** The server removes values the reader may not see before they leave it ([Audit](../database/audit.md)), so the page has nothing to hide. One exception: the audit log shows work-note bodies to anyone who may read it, whether or not they may read work notes on the ticket (AR-S12-01). Tenant admins and auditors may read it.

The subject filter offers workflow runs since S88. It doesn't offer actions (`action_run`, `entity_actions`) yet; the API does.

### Export

| Choice | Default | Note |
|---|---|---|
| Range | Last 7 days | Last 31 days, or Custom. Days are UTC and both ends count. |
| Format | JSON Lines | Or CSV |
| Keep the file verifiable | On | Off leaves out the hash-only entries, so the file may not verify |

**At most 31 days per export.** The page enforces this: a longer range disables **Download export** and nothing is sent. The API itself has no such limit. The export covers every entry in the range; the filters on the page don't apply to it.

```mermaid
sequenceDiagram
    participant A as Admin
    participant D as Export dialog
    participant C as nava-core
    A->>D: picks a range, Download export
    D->>C: exportAuditEntries, token in the Authorization header
    alt another export is running for the tenant
        C-->>D: 409 export_in_progress
        D->>A: "already running"
    else
        C-->>D: the file, streamed
        D->>A: KB so far
        D->>D: the whole file as a Blob, then a blob: link
        D->>A: the file is saved
    end
```

- **No token in an address.** A plain download link can't carry the `Authorization` header, so the SDK fetches the file and the page saves it from memory. The `blob:` link is dropped after 10 seconds.
- **Stop**, or closing the dialog, cancels the request.
- The file is held in memory until it is complete, which is one reason for the 31-day cap.
- Check a file with `nava audit verify <file>` ([Audit chain](../security/10-audit-chain.md)). Every export is itself an audit entry.

## Portal theme (S52)

Added by [S52](../stories/s52.md). The screen sets the [tenant's theme](tenant-theme.md): ten colours, three corner sizes and one of four fonts. The [portal](console-portal.md#the-tenants-theme-s52) uses it after sign-in. Status colours, spacing and motion can't be changed.

- **Light** and **Dark** are separate tabs. Dark mode keeps our standard colours, corners and font until dark values are set: a value set only on the Light tab does not apply in dark mode.
- Each row shows the value in use: the tenant's, or our default. **Reset** puts one row back to our default. **Reset unsaved** goes back to the last saved theme.
- The **live preview** is a picture of a portal page in the mode of the open tab. Only that box takes the edited colours, not the admin screen around it.

**Checks while you edit.** The browser makes the server's checks on both tabs: the format of each value, then the 15 [contrast pairs](design-system.md#the-contrast-pairs). While anything fails, **Save theme** is off, and the page says why and lists every problem. A problem on the other tab is listed with that tab's name, and the tab gets a warning icon. With `color-accent` at `#ffd400`, for example, it lists `on-accent/accent` at 1.43:1, which needs 4.5:1.

The message sits under the colour to change. For button text that is the background, so a pair that fails only under the mouse shows under `color-accent-hover` ([ADR-007-E2](../adr/adr-007-e2.md)).

**Saving** sends the whole theme, with the version that was read in `If-Match`. The form is locked until the answer comes.

| Answer | What the page shows |
|---|---|
| `200` | "Theme saved", with a link to the portal. **Save theme** is off until the next edit. |
| `412`: someone else saved first | The latest saved values **replace what was typed**, and the page says so. The type and access editors keep the edits instead ([above](#when-someone-else-saved-first)). |
| `422 theme_invalid` or `theme_contrast` | The server's reason, on the field and at the top, with that mode's tab opened |
| Anything else | "We couldn't save the theme. Try again." The edits stay, and trying again after a server error reuses the same `Idempotency-Key`. |

## Hidden fields on these screens

The [browser canary](../security/09-acl-masks-read.md#the-browser-canary-ci-c5) opens the Fields page, the audit log and both export formats as an admin the mask hides the field from: on the stub in Chromium, and on the real stack in Chromium, Firefox and WebKit. The Access change requests screens are walked too, [on the stub only](../security/09-acl-masks-read.md#access-change-requests-s55). The other admin screens load no ticket data; `console/e2e/canary/routes.ts` lists each with its reason.

## The Stitch screens

The look comes from the Stitch project `Nava Platform — Unified UX`. It is private: you need to be signed in to an account that has access.

| Screen | Stitch |
|---|---|
| Entity types | [Entity types, Default](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=6f06c6dea38248dfb5d287303c36e582) |
| One entity type | [Fields](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=c9b948f56c994dc6ab45e14d508c0ae5), [Entity Types & Schema Backfill](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=d86529a98e814b9cbb3d832d356b9ad8) |
| One entity type: backfill | [Backfill running](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=9845fe579055496ab487e3edf90eab5c) |
| Edit fields | [Needs backfill](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=68634ece3f65484a88811f6b3fe56d47), [Publish refused](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=129a9f61d0c84f9e879c114bb732acde) |
| One entity type: Categories (S61) | [No usable selector](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=ba28753287c046e8b7fd42d04ec8b64b), [First setup](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=a51b86926ca04ece8814f7e38cae9c8b), [Published](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=be53b36e89884a848c4c03269cde8d47), [Retired category](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=2c1e5095339b4e45827dab1096bb008d), [Category locked](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=f7c4cb3148824413b7126c3f96c26e28), [Field used in two categories](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=3a5e8b7372124895be5239b7ea099a75), [Refusal on a field](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=6a40784ed51d404683e8f1b188e83a60), [Refusal at the top](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=2126b7e57e6a489b9ee600ec9398caa3), [Conflict](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=e21ae1fa1d6b4c1cbf536102e176ce3e), [Categories not enabled](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=7a460bd7643e4324be8901e4eae68bfe), [Required not available](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=93b03899c79a4a0c8e0d61144fbd768c) |
| Access rules: the mask picker (S61) | [Category field listed](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=feaa0114b71b4bf18f742d4c92a9502c) |
| Access rules and Explain access | [Explain allowed](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=de3844cc662e4b31a46a3b69c56bfb5d), [Explain denied](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=d479e919161c44efb606a020fdd8f79c), [Access Explain](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=4cbd981f98874101892b980630d753c9) |
| One entity type: Layout (S55) | [No layout yet](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=f24322cf22d840ea9a25f18a2cd5996d), [Arranged](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=dcd156b957aa4c1c8669d4da331f674b), [Invalid layout](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=c3039e79ea084305b775acf8cfc3affe), [Published](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=c9e4f0dde20d44898333413d9899ba50), [Category fields](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=6d1cf3264dcf49a381c99379aa27a91b), [Preview by category](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=ad9479e5f7f34e5d81856051351dc82d), [Required category field not on the portal](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=b2691d18791048ad87d93823de5442ba) |
| Access rules: impact and approval (S55) | [Editing](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=481dad0881be46a58a6d36bb064f9d25), [Narrowing](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=bb950d189e4d45458dac004185cbbcb2), [Rule problem](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=6fbe4fa814ce4b3a98ecbea93688e53d), [Needs second approval](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=ee109e955ff54af6a7398b2af627c115), [Request filed](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=241fc6cb05244bb6b46a83cd270f08e1) |
| Access change requests (S55) | [List](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=9efa0e2cbc0a4dc7b50ff78351f7bcd9), [Empty](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=f53f19322eca419a8d95adf23a041d26), [One request](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=989e0da0920345d5ba89f4db1edff886), [As the requester](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=54091ac12fb84cffa0d6647f0a776cfa), [Stale or expired](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=544ccbec3b28492499e1c0563f7737ad), [Error](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=2ee824871e104966902e5f048b96f908), [Approved](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=a1dcb25687c6426db990fd3010378ce0) |
| Two-person approval (S55) | [Default](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=6923f5edb9824691aafea48c55b1b9b5), [Pending](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=9ea87460fb0a4084bd280718dee275fd) |
| Workflows (S87) | [List](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=839a32227b02497d83097b6821ec9ced), [List, starts on a date](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=eaef5fd310df4bf493b9845a388ee8b6), [Empty](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=dd6d7a135dd74efdad7ad49be263c60c), [Row menu](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=6b2322b4c3d643f8aaf28a54f20b4ceb), [New workflow](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=9c6c850d09494ff3a2bc1cbff31ca132), [Switch off](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=9449e2d55a7841a0a5631db1a3b696a8), [Discard draft](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=1311a37a0b484553b544477652526d26) |
| One workflow: the builder (S87) | [Canvas](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=e8d0989f9663482b88e05016247c6497), [Outline](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=33952fc42f3b4a5ea47d17d4e91a5cca), [Step forms](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=670dcdc659ca472a8fbdb123c937b16c), [Save and limit states](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=bbf57a4270c94686baac903259c833ad), [Draft changed by someone else](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=996a6de26dd44dd69af8debc2be3f960), [Field can't be edited](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=14c7bb3fd07b40fc9180dd39556dec82), [Step forms, values](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=d266b364fb2047ee84f845982abb1c72), [Not found](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=d256209d3e45476285e02146c04a8eae) |
| One workflow: check and publish (S87) | [Problems](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=b2892d459e5b42e4956e47cd7da28bb7), [Ready](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=d18b6e99edfc4268b7ae0f6d162afb4d), [Someone else published](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=d452cb9b6aca44beae356f2e34907502), [Secret found](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=623dac27674d4c6dac1047a349b76ae8), [Change too large](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=98ab2cc53d23413dbe6279ad9d97ee2c), [Publish refused](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=b967fe4aae9749f199dd6d99cfaf3318), [Switched off](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=ff6bbd132c76426b8bba8b1f45e48bb5), [Problems, values and secret fields](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=1d2a5111aa9648c689906eb32477d3da) |
| Audit log | [Default](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=11e102a6f27148718514adbddafd35c7), [Audit Log & Verifiable Export](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=2eaa120faead493d957abc742443c263) |
| Export | [Export dialog](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=1b47d593b9234cf6ab4001b516e98e32) |
| Portal theme (S52) | [Default](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=56003028db944e1b892b9b6da9b5b8de), [Contrast failure](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=034a3e9372c54084acf22043ec5cc568), [Server refusal](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=ee92c71aef38481e9eced96dea2d0986), [Changed elsewhere](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=a3369648753948eba06f9e19d713c2fd), [Saved](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=b4b845db597c420e96bb182b1a009921), [Loading](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=0a501ba7f8764dc1b8a319dcf87ebe73), [Error](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=c8a68d627aed46a9b135fa6ceb5d0bdf) |
| Permission denied | [Permission denied](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=ba70f0f463ea40919f422ded5405f964) |
| The Copy id button | [States](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=a476a4e936004a7fae24aea536d685c7) |
| A workflow's board (S88) | [Failed selected](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=65b1f133316549e58a82efb75d1a3d62), [Step selected](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=ffeafd5ac8364c92a068ace76c7d6f3c), [Hidden and older steps](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=c22d07321a044ea2b9baea4da78e2f08), [No runs](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=fb2f01885d15493e84045e88166f3b5c), [Loading](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=35c8753265f5483f98679d15bd1a9293), [Could not load](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=793b96b2b86645a2ad690a457790bf53) |
| One workflow run: Retry (S88) | [Dialog](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=df257f9c9b65458ab8f2dfd9525e1cb1), [Dialog, hidden step](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=cfc1aff9abc94f33bb128486c2b37039), [Not confirmed](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=05c4555e241e4e229ec67ff3cf36b878), [Refused](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=6d8e96428fe2405abeff8a51a2f51a8f), [Starting](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=1628d0dd72cb4732a2a3fb66c467f0f0), [Started](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=2c80a77d46de41dfaa240b1b96927e3b), [Retried run, steps hidden](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=a663c5ca965745b2a0883cbcc3e1c083) |
| One workflow run: diagram (S88) | [Waiting](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=532ead86bc7a4f0292cf1e80c04493e2), [Failed](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=151307aa495844648109223735ba3cf7), [Stopped](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=728096e29c4d4fec97cf1a0b9296951b), [Further progress hidden](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=cf1225c18f0d426eaac46970a7144682), [States](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=c9867a01c32a4ed39cab0b60d05389b3) |
| What an auditor sees (S88) | [Audit log](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=11e252cccaf946a2b224ee7e93dfa2d9), [Account menu](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=1162f0a2dad24baf96de55207a90c553), [Permission denied](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=25fa836271a4443d82eb28706cd9f228) |
| One workflow run (S89) | [Waiting](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=888402ef810c47049d6153464bb4e08f), [Stop dialog](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=a72d298d8a234e949a912af2fe50dd7b), [Stop not confirmed](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=d390cd54c01a426fa038159240532680), [Stopping](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=b44cfbffcc7f44fc996563cda93cd29b), [Stopped](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=66ee01c2914041d9954ddab50011b974), [Failed](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=ba93798b6ebc46a6955bff8119ec26ab), [Failed, on a phone](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=e8a575b046d843b3aba4f339c1cef3fe), [Failed at a hidden step](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=94a49205e96548adb4f9c4bc71ff6a77), [Further steps hidden](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=23f6139179fe41e8b42cf7433823ce09), [Earlier steps not recorded](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=fbca498031024e3090ad9d691c3a0d33), [Finished with a result](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=fbdd2af955814fcb9b63744191436241), [Needs attention](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=20d21aa8aeb543eca64bd355b6b15d41), [Notices and step rows](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=d94bc0ea9b124d078461056886848a62), [Auditor](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=f0a7fc8df8224ee1ba6205cb396de3f5), [Loading](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=fdb4366b3c1c47179af49082526b8632), [Not found](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=3079a056f8f547c8be4df43aa979254a), [Could not load](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=dc6d6da817644cc094d669bad1e63106) |

Stitch has no screen for New entity type, the rule and mask forms, or the States and Versions tabs. Those, and the loading, empty and conflict states, follow `epic26-ux-spec.md`, attached on TICK-1367.

Some things Stitch draws are not built: number formats and host apps in the menu; the read-only page of an old workflow version, and the workflow steps **Action** and **Rules**; "Retry" on failed backfill records; a page-wide date filter on the audit log; picking a person by name in Explain access.

## Known limits

- **A rule's `fields` list is not shown.** It limits which fields a `write` rule covers ([ADR-010-A7](../adr/adr-010-a7.md)). The page keeps it when it saves. If you take `write` off such a rule, the server refuses the save, because `fields` needs `write`.
- **In the other editors, leaving by an in-app link loses unsaved edits without asking.** Only a reload or closing the browser tab warns. The Categories tab asks.
- **The Fields tab shows shared fields only.** A category's fields are on the Categories tab.
- States and transitions are read-only.
- A type with the key `new`, created through the API, can't be opened in the console: `/admin/types/new` is the create page. The console refuses the key; the API does not.
- **In the workflow builder** you can't choose a person or a field of a category, or edit the start; [the rest](../stories/s87.md#known-limits).
- **Explain access** answers for one person and one ticket, from the published rules only, never from the draft.
- An administrator who loses the role keeps seeing the type's definition already on screen until they reload (`AR-S55-01`). The server checks their rights on every read of the masks and every publish.

## Proving tests

| What | Where |
|---|---|
| Types, New entity type, the field editor, the backfill banner, refusals, the `412` | `console/test/component/admin-types.test.tsx` |
| Rules, masks, the unknown-field mask in every kind of save, the `412`, the explainer | `console/test/component/admin-access.test.tsx` |
| The Categories tab: setup, retire, lock, limits, every refusal, what is sent (S61) | `console/test/component/admin-categories.test.tsx`, `console/test/unit/admin-categories.test.ts` |
| The Categories journey by keyboard, on the real stack in three browsers (S61) | `console/e2e/category-admin-stack.spec.ts`. The switched-off and tenant B checks run only in the S61 kit |
| Impact panel, second approval, the requests list and one request, the setting (S55) | `console/test/component/admin-approval.test.tsx`, `admin-approval-adversarial.test.tsx`, `admin-approval-adversarial2.test.tsx`, `admin-approval-adversarial3.test.tsx`, `console/test/unit/approval.test.ts` |
| The Layout tab: moves, limits, refusals, a failed refresh, masked fields (S55) | `console/test/component/admin-layout.test.tsx`, `admin-layout-categories.test.tsx` (category fields), `console/test/unit/admin-layout-model.test.ts` |
| Both journeys on a real stack, as two administrators, a requester and tenant B (S55) | `console/e2e/s55-kit.spec.ts`, run by the `acceptance-s55` workflow |
| The log, the diff, filters, every export state, the 31-day cap | `console/test/component/admin-audit.test.tsx` |
| Workflows: editing, forms, saving, refusals, check and publish (S87) | `console/test/component/admin-workflows.test.tsx`, `admin-workflow-forms.test.tsx`, `admin-workflow-recovery.test.tsx`, `admin-workflow-refusals.test.tsx`, `admin-workflow-publish.test.tsx`, `admin-workflow-review.test.tsx`, `admin-workflow-start.test.tsx`, `admin-workflow-promises.test.tsx`; `console/test/unit/workflow*.test.ts` |
| The workflow builder in a browser (S87) | on the stub, `console/e2e/admin-workflows-stub.spec.ts`; on the real stack, by mouse and by keyboard alone, with tenant B, `console/e2e/s87-kit.spec.ts` |
| Portal theme: preview, every check and refusal, the `412`, keyboard (S52) | `console/test/component/theme.test.tsx`, `console/test/unit/theme.test.ts` |
| Portal theme saved, then seen in the portal and not by tenant B (S52) | `console/e2e/theme-stub.spec.ts` in three browsers; on the real stack in Chromium, `console/e2e/theme-stack.spec.ts` |
| The editors' rules and the date checks | `console/test/unit/admin-model.test.ts`, `console/test/unit/audit.test.ts` |
| The admin's journey, with a rule edited by keyboard alone, in three browsers on the stub | `console/e2e/admin-stub.spec.ts` |
| Log, entry, 31-day export, 32 days refused, "already running", no token in any address, in three browsers on the stub | `console/e2e/admin-audit-stub.spec.ts` |
| No masked value on any screen or in either export format | `console/e2e/canary/` (CI-C5) |
| The board (S88) | `console/test/component/admin-workflow-board.test.tsx`; the lines around the steps, `admin-workflow-lines.test.tsx` |
| Retry and the diagram (S88) | `console/test/component/run-retry.test.tsx`, `run-diagram.test.tsx`; on a real stack, `console/e2e/workflow-retry-stack.spec.ts` and `s88-kit.spec.ts` |
| What an auditor can open (S88) | `console/test/component/auditor.test.tsx` |
| The run page: every state, who gets which links, the stop and its answers (S89) | `console/test/component/run-route.test.tsx`, `runs-screens.test.tsx`, `runs-api.test.tsx`; on a real stack, `console/e2e/s89-kit.spec.ts` |

"Already running" is also tried on a real stack by the S49 kit, which holds the export lease in the database as a running export does. The server's side of it has its own tests ([Audit export and erasure](../security/08-exports-erasure.md)).

## Related

- [The console](console.md), [Access API](access-api.md), [Record access rules](core-acl.md), [Field masks](core-masks.md), [The metadata engine](core-metadata.md), [Audit](../database/audit.md), [The tenant theme](tenant-theme.md)
- [S49](../stories/s49.md), [S52](../stories/s52.md), [S55](../stories/s55.md), [S61](../stories/s61.md), [ADR-012-A1](../adr/adr-012-a1.md), [ADR-014](../adr/adr-014.md), [ADR-015](../adr/adr-015.md), [ADR-013](../adr/adr-013.md)

[Back to the system map](index.md)
