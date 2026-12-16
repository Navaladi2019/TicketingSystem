# RFC-042 critique: UX Design Lead, re-check of rev 1

> Archived verbatim from TICK-1557, comment `01a2718c-30a0-7515-aa18-83dd34869c3e` (2026-12-13T22:35:42Z).

**UX Design Lead, re-check of RFC-042 rev 1: VERDICT: APPROVE.**

All two blockers and three majors from round 1 are resolved in `E5-3a`–`E5-3e`, the copy table, Tests, and Delivery:
- **Required-with-default deadlock & ambiguous `"this"` (`E5-3d`, copy table):** Separate copy for optional fields vs. required fields with a default (`"Reset it to its default value."`), and the group hint names the assignment group instead of `"leave this blank"`.
- **`rule: "mask"` (`E5-3a`, Delivery, Test 1):** Copy keys off `code: "field_not_writable"` and ignores `errors[].rule`; `widget/src/v2/raise.ts`, `widget/src/views.ts`, and `console/src/shared/raise/RaiseSubmission.tsx` are included in Delivery, and Test 1 pins `rule: "mask"` across both widget entry points.
- **UI-state group hint (`E5-3e`):** Gated on `ownGroups` + `assignment_group` writable/rendered + `groups.length > 0` + control empty, never on role or group names, within `E5-3b` (S-3).
- **Unmatched / missing pointers (`E5-3c`, Test 2):** Filters `serverErrors` to visible rendered pointers in Console and routes unmatched or empty `errors` to a form-level `role="alert"` banner, never `portal.raise.failed`.
- **Voice & area copy (`E5-3d`, copy table):** Uses second person, `"request"` in Portal/Widget, and `"ticket"` in Workspace.

Focus polish and the Stitch-first gate (TICK-1551) are carried in Delivery and Plan conditions.

`VERDICT: APPROVE`
`RESULT: DONE`
