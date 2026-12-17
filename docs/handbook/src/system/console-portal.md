---
title: "The requester portal"
section: system
status: in-progress
sources: [docs/adr/ADR-013-console-frontend-stack.md, docs/delivery/plan-adr-013.md, docs/acceptance/S47/README.md, console/src/routes/router.tsx, console/src/portal/MyRequests.tsx, console/src/portal/Raise.tsx, console/src/portal/RequestView.tsx, console/src/shared/raise/RaiseSubmission.tsx, console/src/shared/raise/SchemaForm.tsx, console/src/shared/raise/data.ts, console/src/portal/data.ts, console/src/hooks/useMe.ts, console/src/hooks/usePrincipalNames.ts, console/src/states/blocking.ts, console/src/i18n/time.ts, forms-core/src/index.ts, sdk/ts/src/client.ts, console/e2e/canary/screens.ts, console/e2e/canary/README.md, console/e2e/portal/journey.ts, console/test/component/portal.test.tsx]
adrs: [ADR-013, ADR-013-A1, ADR-007, ADR-010-E5, ADR-015]
stories: [S47, S46, S48, S58, S60, S61]
operations: [getMe, listEntityTypes, getEntityType, getEntityTypeCapabilities, listRecords, createRecord, getRecord, listRecordComments, addRecordComment, getRecordHistory, listPrincipals]
packages: [internal/server, internal/authz]
invariants: [I1, I2, I5, I7]
---

Delivered by [S47](../stories/s47.md) (TICK-1370, story PR #1226). This page covers the portal's screens; [The console](console.md) covers the app they run in.

## In plain words

The portal is where a requester asks for something and follows it. They pick what to raise, fill in the form their tenant published, and submit it. Then they see it in a list, open it, add a comment and read what changed and who changed it.

The portal has no special API. It calls the same public API as everyone else with the signed-in person's token, so the server decides what that person may see and do. The screens only show the answer.

## The screens

| Screen | Address | What it shows |
|---|---|---|
| My requests | `/portal` (also `/`) | The caller's own requests of one type: number, summary, state, last update. 25 at a time, with **Show more**. A type menu appears when the caller may raise more than one type. |
| Pick a type | `/portal/raise` | The types the caller may create, and no others. |
| The form | `/portal/raise/<type>` | The type's published form. |
| The request | `/portal/requests/<type>/<id>` | The request's fields (the requester and assignee by name, or "User" and a short id when a name does not resolve), its public comments with a box to add one, and its history with people's names. |

## API calls each screen makes

Every call goes through `@nava/sdk` with the session's token. The tenant is the token's; no screen sends one.

| Screen | Calls | Why |
|---|---|---|
| Every screen | `getMe` | Who the caller is, their tenant, their time zone |
| Every screen | `listEntityTypes`, then `getEntityTypeCapabilities` for each type | Which types the caller may raise, and which areas the side menu shows |
| My requests | `listRecords` with `filter[requester]=<my id>`, `getEntityType` | The list; the schema says which field is the summary |
| The form | `getEntityType`, then `createRecord` | The form; the submission |
| The request | `getRecord`, `getEntityType` | The fields and their labels |
| The request | `listPrincipals` | Names for the requester and assignee ids |
| The request | `listRecordComments`, `addRecordComment` | The comments, read through to the last page |
| The request | `getRecordHistory`, `listPrincipals` | The history; names for the ids, at most 100 per call |

<!-- gen:operations ids=getMe,listEntityTypes,getEntityType,getEntityTypeCapabilities,listRecords,createRecord,getRecord,listRecordComments,addRecordComment,getRecordHistory,listPrincipals -->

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

The form follows the schema's order. It does not read `definition.layout` ([S54](../stories/s54.md)) yet.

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
| The request | No owner-drawn screen. It follows `epic26-ux-spec.md`, attached on TICK-1367. |

Empty, loading and error states follow the same spec. Features a Stitch screen shows beyond S47's scope are not built here.

## Proving tests

| What | Where |
|---|---|
| Each screen's states, keys, retries, time zone, masked fields, comments and history | `console/test/component/portal.test.tsx` |
| The whole journey, with accessibility checks, in three browsers on the stub and on the real stack | `console/e2e/portal-stub.spec.ts`, `console/e2e/portal-stack.spec.ts` (CI-C8) |
| Raising a request by keyboard alone | `console/e2e/portal-stub.spec.ts` (CI-C7) |
| Category fields: shown, hidden, required, announced, masked, refused (S60) | `console/test/component/category-forms.test.tsx`, `category-masking.test.tsx`; on the real stack in three browsers, `console/e2e/category-stack.spec.ts` (CI-C8) |
| A category that needs a field the form can't fill in, and never naming a hidden one (S61) | `console/test/component/admin-categories.test.tsx`, `admin-categories-masked.test.tsx`, `category-masking.test.tsx` |
| No masked value on any portal screen | `console/e2e/canary/` (CI-C5) |

**Known gap:** the accessibility scan skips the request screen in Firefox only, because Firefox crashes when the scan runs there. Chromium and WebKit scan it in full.

## Related

- [The console](console.md), [The fulfiller workspace](console-workspace.md), [The admin console](console-admin.md), [Design system](design-system.md), [Embedding records in your app](../operations/embedding.md) (the widget, which shares the form model), [Embedding the requester screens](../operations/requester-widget.md) (these screens on a company's own site, S51)
- [S47](../stories/s47.md), [S60](../stories/s60.md), [ADR-013](../adr/adr-013.md), [ADR-015](../adr/adr-015.md)

[Back to the system map](index.md)
