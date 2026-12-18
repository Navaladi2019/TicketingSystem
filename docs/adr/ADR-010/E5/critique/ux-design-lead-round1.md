# RFC-042 critique: UX Design Lead, round 1 (E5-3)

> Archived verbatim from TICK-1557, comment `01a270f0-f7c9-76e6-994b-a310e77e2020` (2026-12-13T19:46:09Z).

UX critique of **E5-3** (portal/widget and workspace flows).

*Skill note:* `impeccable` is not available in this runtime; used the fallback checklist alongside `apple-design` and `antislop-design`, plus Stitch read-only check on `"Nava Platform — Unified UX"` (`4532982388408271109`).

### What works
- **Inline field error routing:** Keeping form data intact and mapping `422 field_not_writable` onto the named field via `schemaPointer` (`console/src/shared/raise/RaiseSubmission.tsx:56-59`, `widget/src/v2/raise.ts:83-88`, `widget/src/views.ts:297-303`) avoids a generic failure and preserves `aria-invalid` / `aria-describedby` linkage (`SchemaForm.tsx:165`, `widget/src/render.ts:221,308`).
- **Constructive recovery in workspace:** Suggesting an assignment group when one is missing gives fulfillers an actionable way forward instead of a dead-end refusal.

### Findings (E5-3)

| Severity | Flow | Problem & User Impact | Fix |
|---|---|---|---|
| **Blocker** | Workspace & Portal/Widget | **Required-with-default deadlock & ambiguous `"this"`:** E5-3 workspace copy says *"leave this blank for the admins to triage"*. Under `Priority` or `State`, `"this"` is ambiguous (the failing field vs. `assignment_group`), and if the 422 is on `state` (`required: true, default: "new"` in `internal/metadata/templates/incident.json:26,30`), clearing `State` to blank (`""` / `Choose`) triggers client-side `"This field is required."` (`SchemaForm.tsx:136,269`, `widget/src/render.ts:104,220`), trapping the user. Under E5-1, a required field with a default only clears by resetting to its default value (`new`). | Distinguish optional vs. required-with-default recovery copy, and name the control explicitly instead of `"leave this blank"` (proposed copy below). |
| **Blocker** | Widget (`nava-raise`, `nava-records`) | **Real server sends `rule: "mask"`, not `"not writable"`:** `internal/server/records.go:55,479` emits `errors: [{ pointer, rule: "mask" }]` for `field_not_writable`. `widget/src/render.ts:306` displays `fe.rule` literally (`"mask"`), and `widget/src/v2/raise.ts:83` / `widget/src/views.ts:297` pass only `problem.fields` (not `problem.code`) to `form.setErrors(...)`. (`widget/test/writable.test.ts:82` mocked `rule: "not writable"`, masking this.) Also, RFC-042's Delivery section omits `v2/raise.ts`, `views.ts`, and `RaiseSubmission.tsx`. | Pass `problem.code` (or a message map) into `setErrors` from `widget/src/v2/raise.ts` and `widget/src/views.ts`, map `field_not_writable` in `RaiseSubmission.tsx:56-57` (instead of `t("form.invalid")` = `"This value is not valid."`), and test with `rule: "mask"`. |
| **Major** | Workspace (`NewTicket` / `SchemaForm`) | **Impossible group hint when group is set, absent, or empty:** E5-3 specifies adding the group hint *"for a desk member"*. The client cannot infer roles from group names (`console/src/hooks/useMe.ts:24`), fulfillers can have 0 groups (`workspace.queue.noGroups.title`), `assignment_group` may not be writable, or the user may have already selected a group and hit a custom ACL 422. Telling them *"Choose one of your groups"* in those cases is false or impossible. | Gate the workspace group hint on UI state (`ownGroups` flow where `assignment_group` is rendered with `groups.length > 0` and currently empty), not on role/group names. |
| **Major** | Portal & Workspace (`RaiseSubmission` / `SchemaForm`) | **Unmatched 422 pointers produce an empty summary:** `RaiseSubmission.tsx:57` writes all `error.fields` into `serverErrors` without checking if a pointer matches a visible rendered field. If `field_not_writable` names a hidden or non-rendered field, `SchemaForm.tsx:260,278` announces `"Fix the 1 field marked below."` with zero fields marked. (Widget handles this via `unmatched` in `v2/raise.ts:84` and `views.ts:299`.) Also, a `422` without `fields` falls into `failed = true`, showing `"Check your connection"` (`portal.raise.failed`). | Filter `serverErrors` against visible rendered pointers in `SchemaForm` / `RaiseSubmission`; route any unmatched `422 field_not_writable` (or empty `fields`) to a form-level `role="alert"` banner with permission copy, never `portal.raise.failed`. |
| **Major** | Portal / Widget & Workspace | **Copy voice and area mismatch:** E5-3 prose (*"cannot be set on this ticket by this user"*) uses third person and `"ticket"` across all clients. `console/src/i18n/en.json` uses direct second person (`"You cannot..."`), calls portal/widget submissions **"request"** (`en.json:92-102`, `v2/raise.ts:77`), and reserves **"ticket"** for Workspace (`en.json:181`). | Use second-person copy tuned to each surface (`request` in Portal/Widget, `ticket` in Workspace). |
| **Polish** | Console (`SchemaForm.tsx`) | **Repeated 422 submit focus:** `SchemaForm.tsx:262-264` focuses `summary` only when `count` changes. Resubmitting without editing (same `count`) leaves focus on the submit button. | Key the focus effect on a submission/error revision counter rather than `count` alone. |
| **Note** | Stitch-first gate (TICK-1551) | **Missing Stitch error state screens:** Existing screens (`Portal / Raise a request / Validation error` `bc89d3a61ba144e7b8c48906f7c07b03`, `Portal / Raise a request / Service desk` `d2ee7c0f6a37414d8cccdf963cf090e6`, `Workspace / Raise request / Service desk` `4ec06cf9d1c54594ab668755e2bf5a7e`, `Widget / Raise / Requester` `3b5ec54b41694bb8bd9c48c1e05da265`, `Widget / Raise / Capabilities fallback` `b7cca440ccb74497b31ff5f81e8edce6`) do not show the `422 field_not_writable` field error or workspace group recovery copy. | Include Stitch state design before frontend implementation per TICK-1551. |

### Proposed E5-3 copy (final)
- **Portal / Widget (and Workspace when `assignment_group` is set, absent, or empty):**
  - Optional field: `"You cannot set this field on this request."` (Workspace: `"You cannot set this field on this ticket."`)
  - Required field with a default (e.g. `state`): `"You cannot change this field on a new request. Reset it to its default value."` (Workspace: `"... on a new ticket. Reset it to its default value."`)
- **Workspace when `assignment_group` is rendered (`groups.length > 0`) and empty:**
  - Optional field: `"You cannot set this field without an assignment group. Choose one of your groups, or leave this field unset for admins to triage."`
  - Required field with a default: `"You cannot change this field without an assignment group. Choose one of your groups, or reset this field to its default value for admins to triage."`
- **Unmatched / hidden field fallback (`role="alert"` banner):**
  - Portal / Widget: `"You cannot set one or more fields on this request."`
  - Workspace: `"You cannot set one or more fields on this ticket."`

`VERDICT: CHANGES`
`RESULT: DONE`
