---
title: "The requester portal"
section: system
status: in-progress
sources: [docs/adr/ADR-013-console-frontend-stack.md, docs/delivery/plan-adr-013.md, docs/acceptance/S47/README.md, console/src/routes/router.tsx, console/src/portal/MyRequests.tsx, console/src/portal/Raise.tsx, console/src/portal/RequestView.tsx, console/src/portal/RequestActions.tsx, console/src/portal/PortalTheme.tsx, console/src/portal/theme.ts, docs/acceptance/S52/README.md, console/src/shared/raise/RaiseSubmission.tsx, console/src/shared/raise/SchemaForm.tsx, console/src/shared/raise/data.ts, console/src/portal/data.ts, console/src/hooks/useMe.ts, console/src/hooks/usePrincipalNames.ts, console/src/states/blocking.ts, console/src/i18n/time.ts, forms-core/src/index.ts, sdk/ts/src/client.ts, console/e2e/canary/screens.ts, console/e2e/canary/README.md, console/e2e/portal/journey.ts, console/test/component/portal.test.tsx, console/test/component/portal-layout.test.tsx, docs/acceptance/S55/README.md]
adrs: [ADR-013, ADR-013-A1, ADR-007, ADR-007-A2, ADR-010-E5, ADR-014, ADR-015]
stories: [S47, S46, S48, S58, S60, S61, S50, S52, S55]
operations: [getMe, listEntityTypes, getEntityType, getEntityTypeCapabilities, listRecords, createRecord, getRecord, listRecordComments, addRecordComment, getRecordHistory, listPrincipals, listRecordTransitions, transitionRecord, getTenantTheme]
packages: [internal/server, internal/authz]
invariants: [I1, I2, I5, I7]
---

Delivered by [S47](../stories/s47.md) (TICK-1370, story PR #1226). The [tenant's theme](#the-tenants-theme-s52) and [Reopen and Cancel](#reopen-and-cancel-s52) are [S52](../stories/s52.md), on its story branch. This page covers the portal's screens; [The console](console.md) covers the app they run in.

## In plain words

The portal is where a requester asks for something and follows it. They pick what to raise, fill in the form their tenant published, and submit it. Then they see it in a list, open it, add a comment and read what changed and who changed it.

The portal has no special API. It calls the same public API as everyone else with the signed-in person's token, so the server decides what that person may see and do. The screens only show the answer.

## The screens

| Screen | Address | What it shows |
|---|---|---|
| My requests | `/portal` (also `/`) | The caller's own requests of one type: number, summary, state, last update. 25 at a time, with **Show more**. A type menu appears when the caller may raise more than one type. |
| Pick a type | `/portal/raise` | The types the caller may create, and no others. |
| The form | `/portal/raise/<type>` | The type's published form. |
| The request | `/portal/requests/<type>/<id>` | The request's fields (the requester and assignee by name, or "User" and a short id when a name does not resolve), its public comments with a box to add one, its history with people's names, and buttons for the [actions](#reopen-and-cancel-s52) the server allows (S52). |

## API calls each screen makes

Every call goes through `@nava/sdk` with the session's token. The tenant is the token's; no screen sends one.

| Screen | Calls | Why |
|---|---|---|
| Every screen | `getMe` | Who the caller is, their tenant, their time zone |
| Every screen | `listEntityTypes`, then `getEntityTypeCapabilities` for each type | Which types the caller may raise, and which areas the side menu shows |
| Every portal screen | `getTenantTheme` | The tenant's colours, corners and font (S52) |
| My requests | `listRecords` with `filter[requester]=<my id>`, `getEntityType` | The list; the schema says which field is the summary |
| The form | `getEntityType`, then `createRecord` | The form; the submission |
| The request | `getRecord`, `getEntityType` | The fields and their labels |
| The request | `listPrincipals` | Names for the requester and assignee ids |
| The request | `listRecordComments`, `addRecordComment` | The comments, read through to the last page |
| The request | `getRecordHistory`, `listPrincipals` | The history; names for the ids, at most 100 per call |
| The request | `listRecordTransitions`, `transitionRecord` | The actions the person may take now; taking one (S52) |

<!-- gen:operations ids=getMe,listEntityTypes,getEntityType,getEntityTypeCapabilities,listRecords,createRecord,getRecord,listRecordComments,addRecordComment,getRecordHistory,listPrincipals,listRecordTransitions,transitionRecord,getTenantTheme -->

The list and the request refresh every 30 seconds and when the window gets focus. If a refresh fails, the screen keeps what it has, so a half-written comment is not lost. The exceptions are `401`, `403` and `404`: someone who lost access, or whose record is gone, stops seeing it.

## One submission, one record

Each submission carries one `Idempotency-Key`, a random UUID (invariant I7).

```mermaid
sequenceDiagram
    participant U as Requester
    participant B as Form
    participant C as nava-core
    U->>B: Submit (twice, quickly)
    Note over B: the second click is ignored while the first is in flight
    B->>C: createRecord, Idempotency-Key K1
    C--xB: the answer is lost
    U->>B: Submit again, nothing changed
    B->>C: createRecord, Idempotency-Key K1
    C-->>B: the record the first call created
    B->>U: opens the request
```

- A retry of the same content keeps the key, so it cannot create a second record.
- Editing a field starts a new submission with a new key. So does a `422`, because a refused body stores nothing against the key.
- A comment works the same way, with its own key.

## The form

`@nava/forms-core` ([Design system](design-system.md#the-form-model-navaforms-core)) reads the type's JSON Schema and says which control each field gets and which SHOW/HIDE rules apply. `console/src/shared/raise/SchemaForm.tsx` draws it, here and for the workspace's [New ticket](console-workspace.md#new-ticket).

| Case | What the form does |
|---|---|
| A field the caller may not write (`capabilities.writable`) | Not offered |
| A `readOnly` field, or an optional `uuid` reference (requester, assignee) | Not offered: the platform or a fulfiller sets it |
| An optional field of a kind the form cannot draw | Left out |
| A required field of a kind the form cannot draw | The form is replaced by a message: it could never be submitted |
| A required field left empty | "This field is required." under it, and a summary at the top that takes focus |
| A `422 field_not_writable` | Under each field the server named: "You cannot set this field on this request.", or for a required field with a default "You cannot change this field on a new request. Reset it to its default value." If it named no field, or one not on the form, a banner: "You cannot set one or more fields on this request." |
| Any other `422` that names fields | "invalid" under each named field on the form. If none of them is on the form, the "could not be submitted" message |
| A top-level field with a schema `default` the user did not change, or changed back | Shown, not sent: the server stores the same default ([ADR-010-E5](../adr/adr-010-e5.md)). It counts as filled when required |
| A hidden or empty field | Not sent |
| A date and time | Read in the zone the portal shows times in ([your own time zone](console.md#your-own-time-zone-s58)) and sent as an instant in UTC |

After every `422` the summary or the banner takes focus again, even when the errors are the same as before. The summary counts only the fields marked on the form.

Without a layout the form follows the schema's order. With one, it follows [the layout](#a-form-with-a-layout-s55).

### A form with a layout (S55)

Added in [S55](../stories/s55.md). An administrator arranges the form on the [Layout tab](console-admin.md#layout-s55). When the type's [layout](core-metadata.md#form-layout-s54) has a portal part, the form asks for those fields only.

| Case | What the form does |
|---|---|
| The layout has more than one step | One step at a time, with the step titles, "Step 1 of 2", **Next: Device** and **Back**. **Submit request** is on the last step only. |
| A pinned field that is on the portal | First in the first step |
| **Next** | Checks this step's required fields and dates. It never submits. |
| **Back** | Keeps what was typed |
| A step whose fields the chosen category hides | Leaves the list and the count, and comes back with the category |
| A field the person may not read or may not write | Not drawn, and not named |
| A refused submit that names a field on an earlier step | Opens the first step with a refused field, marks it, and keeps what was typed |
| A required Yes/No field | A checkbox. One nobody touched counts as "No", so it never blocks a step. |

Fields left out of the portal part are not asked for, and are not sent: a Yes/No left off the portal is not sent as "No", and neither is a field masked from the requester. If no field is left to draw (all masked, or none on the portal), the page shows "This request type cannot be raised here" with no form and no **Submit request**; the workspace form says "This ticket type cannot be created here". The server refuses a layout that leaves out a required field with no default.

The request page does not follow the layout: it lists its fields in schema order, without the masked ones.

### Types with categories (S60)

Added in [S60](../stories/s60.md). When the type has [categories](core-metadata.md#categories-s59), the form is drawn from `form_schema` instead of `schema` and follows the chosen category. A type without categories draws as before. The portal and the workspace's **New ticket** share this code.

| Case | What the form does |
|---|---|
| A category is chosen | Its fields appear after the shared ones; the other categories' fields go. A show rule the form cannot read leaves the field shown. |
| The chosen category's required fields | Marked "(required)", from `categories`. An empty one stops the submit, with the error on the field; the server checks again. |
| A field not in `capabilities.readable` | Not drawn. Without Category in the list, neither it nor any category field is drawn, and the shared fields still work. If the capabilities are missing, nothing is drawn. |
| A field that is readable but not writable | Drawn disabled, never sent, and never stops the submit |
| The category requires a field this form can't fill in (S61) | Under the category: "Can't submit Hardware: "Asset id" is required, but this form can't show it. Choose another category or ask a tenant admin." Submit is off until another category is chosen. This covers a kind the form can't draw, a `uuid`, a read-only field, and a field the person may not read. A field they may not read is never named: "this category needs a field that can't be filled in here". |
| A retired category | Not offered |
| What is sent | Only the fields on the form, as the table above says. A value typed and then hidden is not sent; if its category is chosen again before submitting, it is back. |
| A `422` when none of the refused fields is on the form | One general message that does not name them. If at least one is on the form, only those on it are marked. |
| Accessibility | The focus stays on the category. A polite live region reads "Now shown: Device model." or "No longer shown: Device model." |

The request page takes its field labels from the same schema, so it says "Device model", not `device_model`.

## Reopen and Cancel (S52)

Added by [S52](../stories/s52.md). The request page has a button for each move `listRecordTransitions` returns, in the server's order, and no others. The page works nothing out itself: the server decides from the [`transition` rules](core-acl.md#the-op-transition-s50), and decides again when the button is used. With the default rules, a resolved request offers **Reopen**, and a new or in-progress one offers **Cancel request**.

The button text is the tenant's own label, in the person's language when the tenant has one. It is always drawn as plain text, so markup in a label shows as typed (SEC-S3).

| The move leads to | What opens |
|---|---|
| `cancelled` | "Cancel request INC-0412?", with **Keep request**, which sends nothing. No comment box. |
| Any other state | A box for an optional comment, which is public. An empty box, or one with only spaces, sends none. |

The target state picks the dialog, not the label, so a renamed label can't hide a cancellation.

| Answer | What the person sees |
|---|---|
| `200` | The dialog closes. The request, its actions, comments and history are read again. |
| `412`: the request changed since it was read | The dialog closes. "This request changed since you opened it. Reloaded the latest version and available actions." |
| `403`: no longer allowed | The same, with "You can no longer take that action on this request." |
| `404` | "We can't find that", and nothing of the request stays on the page. |
| Any other answer, or none | The dialog stays open with what was typed: "We couldn't complete that action. Try again." |

- Each submission carries the version last read in `If-Match` and one `Idempotency-Key`. Trying again after a server error or no answer reuses both, so a move can't happen twice. Editing the comment, or any other refusal, starts a new submission.
- Both dialog buttons are off while a request is running, and a double click sends one.
- If the list of actions can't be read, the request shows without buttons.
- The list is read again with the request, every 30 seconds. If that picks up a change while a dialog is open, confirming acts on the new version, with no "changed" message.

## The tenant's theme (S52)

Added by [S52](../stories/s52.md). After sign-in the portal reads the [tenant's theme](tenant-theme.md) and uses its colours, corner sizes and font (`console/src/portal/PortalTheme.tsx`). An administrator sets it on the [Portal theme](console-admin.md#portal-theme-s52) screen.

| Where or when | Look |
|---|---|
| Portal pages after sign-in | The tenant's. Light or dark follows the operating system. |
| Dark mode, when the tenant set no dark values | Our standard dark look. Light values never fill in for dark. |
| The sign-in page | Ours: before sign-in the tenant isn't known. |
| The workspace and the admin area | Ours. |
| The theme can't be read | Ours, with no error message. |

**How a value reaches the page.** The browser checks every value again with the server's rules (`console/src/portal/theme.ts`) and leaves out any that fails, so our standard value stays. It sets the rest one by one with `setProperty` on a style sheet built in code. A value is never joined into CSS text, and the page's CSP still allows no inline style. The same corpus, `tokens/test/theme-corpus.json`, tests both the server's rules and the browser's.

**One tenant's theme never shows for another.** The server takes the tenant from the token, and the browser's cached copy is kept per tenant. Signing out, switching tenant or leaving the portal removes the style sheet at once. A late answer for the old tenant is not used.

## What a requester never sees

- **Work notes.** The server sends a caller without the `internal` right public comments only ([Comments and work notes](../database/comments-links.md)). The portal also drops anything not marked `public`, and always posts `public`.
- **Masked fields.** The server leaves them out of the answer, so the portal has nothing to hide and shows no placeholder. See [ACL and masks on reads](../security/09-acl-masks-read.md).
- **Another tenant's request, or one they may not read.** Both give the same "not found" screen.

The browser canary (CI-C5) proves the second point on My requests, the form and the request screen. It runs against a stub API and on the real stack, as the seeded requester through Keycloak (TICK-1470). Since S49 (TICK-1389) the real-stack run covers every console screen in three browsers. Forms with categories have [their own walk](../security/09-acl-masks-read.md#types-with-categories-s60).

## Copy a person's id (S49)

Each person's name in the request's comments and history has a small **Copy id** button beside it. It copies that person's full id, which a tenant admin can paste into [Explain access](console-admin.md#explain-access). It says "Copied" only after the copy worked, and says so when it did not. System entries have no button, and neither do people named inside a changed value.

The code is `console/src/shared/CopyIdButton.tsx`, shared by the portal and the workspace. Stitch: [comment and history rows](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=e6f435ed70b3444d9280c1b1125cfb55), [the button's states](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=a476a4e936004a7fae24aea536d685c7).

## Who gets which area

The side menu and the role label come from the caller's capabilities (`console/src/hooks/useMe.ts`). They are display only: the server decides every request.

| Area | Shown to |
|---|---|
| Portal | Everyone |
| Workspace | Anyone with the `internal` right (work notes) on at least one type: a fulfiller |
| Admin | Members of the `admins` group |

`write` cannot tell the two roles apart, because a requester needs it to raise a request.

## The Stitch screens

The look comes from the Stitch project `Nava Platform — Unified UX`. It is private: you need to be signed in to an account that has access.

| Screen | Stitch |
|---|---|
| My requests | [Portal / My Requests](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=2b352531fe6147d3ab1599a9ac3835fa), [second version](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=282cf65414ac4a58b7990e142f77cde0) |
| Pick a type, the form | [Portal / Raise a Request](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=c49f91e403214ce7b555462fd89c9842), [second version](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=acf18f097b9e4cbfb91389bb6815645d) |
| The form: a category picked (S60) | [Category picked, fields shown](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=950ec7e0f2194f50b80cb86cb07bb66a), [Required category field missing](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=a886bf341ba040a2ba5b25cf6c184326) |
| The form: a category needs a field it can't show (S61) | [Category has a required field the form can't show](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=f9995cc4a64c419cb494b3ff1b8957de) |
| The form with a layout (S55) | [Step 1](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=db57338086e4481187482a706519064a), [Step 2](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=338d16a5e5564edc872198ef1e3c5973), [Step 3](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=af34feaf565846268270c38cd4f68e7e), [Missing required field](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=c382c84522794875aeaa58a581cd2736), [Phone width](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=6fcc068dc43341f4a7080cd131c30b87) |
| The request | No owner-drawn screen. It follows `epic26-ux-spec.md`, attached on TICK-1367. |
| The request: actions and states (S52) | [Actions available](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=22d9802d30db4c60a66d78856e569357), [Cancel confirmation](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=4ab6a946ab9c4d80b0e8fd4249a44943), [Reopen with optional comment](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=45088f5972f94978a2e1995a27c99932), [Action refused](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=7136584a5be4474fb0f0298c6ac45bd1), [Loading](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=5000d6f57b8e471e9fc43c929f31e001), [Not found](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=c5006796d0c149d1b37eda3a58f37926). They also draw the summary as title, a state pill, tabs and two columns, which are not built. |
| The tenant's theme (S52) | [Branded light](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=93cdc93257214bb2923e83eec3dcbc62), [Branded dark](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=88dc1b1f196e44bba1b86fad896cab7e) |

Empty, loading and error states follow the same spec. Features a Stitch screen shows beyond S47's scope are not built here.

## Proving tests

| What | Where |
|---|---|
| Each screen's states, keys, retries, time zone, masked fields, comments and history | `console/test/component/portal.test.tsx` |
| The whole journey, with accessibility checks, in three browsers on the stub and on the real stack | `console/e2e/portal-stub.spec.ts`, `console/e2e/portal-stack.spec.ts` (CI-C8) |
| Raising a request by keyboard alone | `console/e2e/portal-stub.spec.ts` (CI-C7) |
| Category fields: shown, hidden, required, announced, masked, refused (S60) | `console/test/component/category-forms.test.tsx`, `category-masking.test.tsx`; on the real stack in three browsers, `console/e2e/category-stack.spec.ts` (CI-C8) |
| A category that needs a field the form can't fill in, and never naming a hidden one (S61) | `console/test/component/admin-categories.test.tsx`, `admin-categories-masked.test.tsx`, `category-masking.test.tsx` |
| Reopen and Cancel: what is listed and sent, every answer, labels as text (S52) | `console/test/component/portal-actions.test.tsx` |
| Reopen, cancel, and tenant B's "not found", on the real stack in three browsers (S52) | `console/e2e/portal-stack.spec.ts` (CI-C8) |
| The theme: applied per mode, bad values left out, removed on leaving, never on another tenant (S52) | `console/test/component/theme.test.tsx`, `theme-isolation.test.tsx`, `console/test/unit/theme.test.ts`; in three browsers on the stub, `console/e2e/theme-stub.spec.ts`; on the real stack in Chromium, `console/e2e/theme-stack.spec.ts` |
| The layout: steps, Next and Back, a refusal on an earlier step, masked fields, category steps (S55) | `console/test/component/portal-layout.test.tsx`; on a real stack, step 4 of `console/e2e/s55-kit.spec.ts` |
| No masked value on any portal screen | `console/e2e/canary/` (CI-C5) |

**Known gap:** the accessibility scan skips the request screen in Firefox only, because Firefox crashes when the scan runs there. Chromium and WebKit scan it in full.

## Related

- **Not this page:** a tenant's customers use a separate app, the [support page](nava-portal.md#the-page), and sign in with an emailed code or through their company (S71), or raise one ticket as a guest (S72).
- [The console](console.md), [The fulfiller workspace](console-workspace.md), [The admin console](console-admin.md), [Design system](design-system.md), [Embedding records in your app](../operations/embedding.md) (the widget, which shares the form model), [Embedding the requester screens](../operations/requester-widget.md) (these screens on a company's own site, S51)
- [S47](../stories/s47.md), [S52](../stories/s52.md), [S55](../stories/s55.md), [S60](../stories/s60.md), [ADR-013](../adr/adr-013.md), [ADR-015](../adr/adr-015.md)

[Back to the system map](index.md)
