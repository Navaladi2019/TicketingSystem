---
title: "The admin console"
section: system
status: delivered
sources: [docs/adr/ADR-013-console-frontend-stack.md, docs/delivery/plan-adr-013.md, docs/acceptance/S49/README.md, docs/architecture/metadata-engine.md, console/src/routes/router.tsx, console/src/hooks/useMe.ts, console/src/admin/TypesList.tsx, console/src/admin/NewType.tsx, console/src/admin/TypeView.tsx, console/src/admin/CategoriesTab.tsx, console/src/admin/categories.ts, docs/acceptance/S61/README.md, console/src/admin/EditType.tsx, console/src/admin/DefinitionEditor.tsx, console/src/admin/Access.tsx, console/src/admin/Explainer.tsx, console/src/admin/AuditLog.tsx, console/src/admin/AuditExport.tsx, console/src/admin/audit.ts, console/src/admin/Theme.tsx, console/src/portal/theme.ts, docs/acceptance/S52/README.md, console/test/component/theme.test.tsx, console/src/admin/model.ts, console/src/admin/common.tsx, console/src/shared/CopyIdButton.tsx, sdk/ts/src/client.ts, api/paths/audit.yaml, console/test/component/admin-types.test.tsx, console/test/component/admin-access.test.tsx, console/test/component/admin-audit.test.tsx, console/test/unit/admin-model.test.ts, console/test/unit/audit.test.ts, console/test/component/admin-categories.test.tsx, console/test/unit/admin-categories.test.ts, console/e2e/category-admin-stack.spec.ts, console/e2e/admin-stub.spec.ts, console/e2e/admin-audit-stub.spec.ts, console/e2e/canary/screens.ts, console/e2e/canary/routes.ts]
adrs: [ADR-013, ADR-004, ADR-007-A2, ADR-007-E2, ADR-010, ADR-010-A7, ADR-015]
stories: [S49, S46, S47, S48, S16, S30, S61, S50, S52]
operations: [getMe, listEntityTypes, getEntityType, createEntityType, publishEntityTypeVersion, getEntityTypeVersion, listEntityTypeBackfillFailures, getEntityTypeAccess, putEntityTypeAccess, explainAccess, listAuditEntries, exportAuditEntries, listPrincipals, getTenantTheme, putTenantTheme]
packages: [internal/server, internal/authz, internal/audit]
invariants: [I1, I2, I5]
---

Built by [S49](../stories/s49.md) (TICK-1372, story PR #1312); the [Categories tab](#categories-s61) by [S61](../stories/s61.md). The [Portal theme](#portal-theme-s52) screen is [S52](../stories/s52.md), on its story branch. This page covers the admin screens; [The console](console.md) covers the app they run in.

## In plain words

A tenant's administrators get their own part of the console. There they look at and change the fields of each ticket type, decide who may see and do what, ask why a given person can or can't see a given ticket, and read and download the log of every change. They also choose the portal's colours, corners and font (S52). Before this, all of it needed a developer and the API.

The screens have no special rights. The server already had every route, and it checks every request again.

## Who can open it

Members of the tenant's `admins` group see **Admin** in the side menu (`areasFor`, `console/src/hooks/useMe.ts`). Anyone else who opens an `/admin` address gets the permission-denied page. That only decides what is drawn: each route has its own check on the server.

The audit API also accepts members of the tenant's auditors group. The console does not: an auditor who is not an admin uses the API.

## The screens

| Screen | Address | What it shows |
|---|---|---|
| Entity types | `/admin` | Every type: name, key, number prefix, version. 50 at a time, with **Load more**. |
| New entity type | `/admin/types/new` | Name, key and number prefix, then the field editor on a starting definition. All three stay editable after **Continue to fields**. The key `new` is refused, because `/admin/types/new` is this page. A refused create shows the server's message above the form (with its `Reference`) and marks the key or prefix that is already in use; everything typed and every field added is kept. |
| One entity type | `/admin/types/<key>` | Tabs **Fields**, **Categories** (S61), **States** and **Versions**, and the backfill banner. |
| Edit fields | `/admin/types/<key>/edit` | The field editor. |
| Access rules | `/admin/types/<key>/access` | The rules, the masks, and **Explain access**. |
| Audit log | `/admin/audit` | The timeline, one entry's details, and **Export**. |
| Portal theme (S52) | `/admin/theme` | The portal's colours, corner sizes and font, with a preview and a contrast check. In the side menu under **Embedding & settings**. |

## API calls each screen makes

Every call goes through `@nava/sdk` with the session's token. The tenant is the token's; no screen sends one.

| Screen | Calls |
|---|---|
| Entity types | `listEntityTypes` |
| New entity type | `createEntityType` |
| One entity type | `getEntityType`; `getEntityTypeAccess` for the **Masked** tags; `getEntityTypeVersion` for each version you open; `listEntityTypeBackfillFailures`; `publishEntityTypeVersion` with `If-Match` from the Categories tab |
| Edit fields | `getEntityType`, `publishEntityTypeVersion` with `If-Match` |
| Access rules | `getEntityType` for the fields and states, `getEntityTypeAccess`, `putEntityTypeAccess` with `If-Match`, `explainAccess`, `listPrincipals` for the names in rules and masks |
| Audit log | `listAuditEntries`, `exportAuditEntries`, `listPrincipals` for names |
| Portal theme | `getTenantTheme`, `putTenantTheme` with `If-Match` |

<!-- gen:operations ids=listEntityTypes,getEntityType,createEntityType,publishEntityTypeVersion,getEntityTypeVersion,listEntityTypeBackfillFailures,getEntityTypeAccess,putEntityTypeAccess,explainAccess,listAuditEntries,exportAuditEntries,listPrincipals,getTenantTheme,putTenantTheme -->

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
| `invalid_layout` for a required category field | Three steps: publish it as optional, place it on the portal form, then require it. Until S55 adds the Layout tab, the second step needs the API |
| `index_quota_exceeded` | Too many filterable fields; turn one off |
| `schema_breaking_change` | The change would break existing tickets |
| Anything else | The server's text, on the field it names or at the top |

A refusal saves nothing. The draft survives a switch to another tab, and leaving the page by an in-app link asks first.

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

Groups are shown by path when you are in them, and people by name, in the rule's sentence as well as in its editor. Anything else is a short id, with the full id on hover. To name someone else, paste their id; the server refuses an id from outside the tenant.

### Masks

A mask hides a field from everyone its **Can read** list doesn't name. **Can change** says who may write it, and may only name people who can read it.

**Leaving a mask out of a save would expose the hidden field.** The server replaces the whole list, so the editor is built around that:

- Every save sends the full `masks` list, even when only a rule changed.
- A mask on a field the schema doesn't have is shown as **Unknown field** and goes back unchanged. Only **Remove mask** takes it out. Since S61 the picker also lists the fields of every category, in a group of their own and tagged **Category field**, so a mask on one is no longer unknown.
- A mask that is already published can't be moved to another field. Remove it and add a new one.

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

## Audit log

Every change to tickets and to configuration, newest first, 50 at a time. Filter by domain (`record`, `config`, `audit`), by subject, or by "After seq #", which keeps only sealed entries above that number. The title, **Export** and the filters stay in place while a new filter loads or fails; only the list below them shows the loading or the error. A signed-out answer still replaces the page.

Opening an entry shows who did it, when, its hash, and the change. **Integrity** reads *Sealed*, *Not sealed yet* or *Redacted* ([Audit chain](../security/10-audit-chain.md)).

**"hidden" appears only where the server sent `{"redacted": ...}`.** The server removes values the reader may not see before they leave it ([Audit](../database/audit.md)), so the page has nothing to hide. One exception: the audit log shows work-note bodies to anyone who may read it, whether or not they may read work notes on the ticket (AR-S12-01). By default only admins may read it.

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

The [browser canary](../security/09-acl-masks-read.md#the-browser-canary-ci-c5) opens the Fields page, the audit log and both export formats as an admin the mask hides the field from: on the stub in Chromium, and on the real stack in Chromium, Firefox and WebKit. The other admin screens load no ticket data; `console/e2e/canary/routes.ts` lists each with its reason.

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
| Audit log | [Default](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=11e102a6f27148718514adbddafd35c7), [Audit Log & Verifiable Export](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=2eaa120faead493d957abc742443c263) |
| Export | [Export dialog](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=1b47d593b9234cf6ab4001b516e98e32) |
| Portal theme (S52) | [Default](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=56003028db944e1b892b9b6da9b5b8de), [Contrast failure](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=034a3e9372c54084acf22043ec5cc568), [Server refusal](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=ee92c71aef38481e9eced96dea2d0986), [Changed elsewhere](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=a3369648753948eba06f9e19d713c2fd), [Saved](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=b4b845db597c420e96bb182b1a009921), [Loading](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=0a501ba7f8764dc1b8a319dcf87ebe73), [Error](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=c8a68d627aed46a9b135fa6ceb5d0bdf) |
| Permission denied | [Permission denied](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=ba70f0f463ea40919f422ded5405f964) |
| The Copy id button | [States](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=a476a4e936004a7fae24aea536d685c7) |

Stitch has no screen for New entity type, the rule and mask forms, or the States and Versions tabs. Those, and the loading, empty and conflict states, follow `epic26-ux-spec.md`, attached on TICK-1367.

Some things Stitch draws are not built: number formats, workflows and host apps in the menu; "Retry" on failed backfill records; a page-wide date filter on the audit log; picking a person by name in Explain access.

## Known limits

- **A rule's `fields` list is not shown.** It limits which fields a `write` rule covers ([ADR-010-A7](../adr/adr-010-a7.md)). The page keeps it when it saves. If you take `write` off such a rule, the server refuses the save, because `fields` needs `write`.
- **In the other editors, leaving by an in-app link loses unsaved edits without asking.** Only a reload or closing the browser tab warns. The Categories tab asks.
- **The Fields tab shows shared fields only.** A category's fields are on the Categories tab.
- States and transitions are read-only.
- A type with the key `new`, created through the API, can't be opened in the console: `/admin/types/new` is the create page. The console refuses the key; the API does not.
- There is no dry run of a rules change: **Explain access** answers for one person and one ticket, from the published rules.

## Proving tests

| What | Where |
|---|---|
| Types, New entity type, the field editor, the backfill banner, refusals, the `412` | `console/test/component/admin-types.test.tsx` |
| Rules, masks, the unknown-field mask in every kind of save, the `412`, the explainer | `console/test/component/admin-access.test.tsx` |
| The Categories tab: setup, retire, lock, limits, every refusal, what is sent (S61) | `console/test/component/admin-categories.test.tsx`, `console/test/unit/admin-categories.test.ts` |
| The Categories journey by keyboard, on the real stack in three browsers (S61) | `console/e2e/category-admin-stack.spec.ts`. The switched-off and tenant B checks run only in the S61 kit |
| The log, the diff, filters, every export state, the 31-day cap | `console/test/component/admin-audit.test.tsx` |
| Portal theme: preview, every check and refusal, the `412`, keyboard (S52) | `console/test/component/theme.test.tsx`, `console/test/unit/theme.test.ts` |
| Portal theme saved, then seen in the portal and not by tenant B (S52) | `console/e2e/theme-stub.spec.ts` in three browsers; on the real stack in Chromium, `console/e2e/theme-stack.spec.ts` |
| The editors' rules and the date checks | `console/test/unit/admin-model.test.ts`, `console/test/unit/audit.test.ts` |
| The admin's journey, with a rule edited by keyboard alone, in three browsers on the stub | `console/e2e/admin-stub.spec.ts` |
| Log, entry, 31-day export, 32 days refused, "already running", no token in any address, in three browsers on the stub | `console/e2e/admin-audit-stub.spec.ts` |
| No masked value on any screen or in either export format | `console/e2e/canary/` (CI-C5) |

"Already running" is also tried on a real stack by the S49 kit, which holds the export lease in the database as a running export does. The server's side of it has its own tests ([Audit export and erasure](../security/08-exports-erasure.md)).

## Related

- [The console](console.md), [Access API](access-api.md), [Record access rules](core-acl.md), [Field masks](core-masks.md), [The metadata engine](core-metadata.md), [Audit](../database/audit.md), [The tenant theme](tenant-theme.md)
- [S49](../stories/s49.md), [S52](../stories/s52.md), [S61](../stories/s61.md), [ADR-015](../adr/adr-015.md), [ADR-013](../adr/adr-013.md)

[Back to the system map](index.md)
