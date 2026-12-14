---
type: rfc
id: RFC-042
title: "Create forms send only the fields the user set; 422 field_not_writable shown on the field (ADR-010-A7 erratum E5)"
status: "APPROVED rev 1 (Security round 1; Technical Architect and UX Design Lead re-check), archived for ADR-010-E5"
date: 2026-12-14
issue: TICK-1557
target: ADR-010-E5 (erratum to ADR-010-A7)
author: Solution Architect
---

# RFC-042: a desk member's ungrouped create gets 422 under ADR-010-A7

> **Invariants source.** The Ticket Management System project description is empty, so the invariant check against the project is **incomplete**. Checked against ADR-001 I1–I9, as ADR-010-A7 was.
>
> **Numbering assumed.** RFC-042 (highest in the repo is RFC-041, ADR-010-A7). Erratum id ADR-010-E5 (highest is E4).
>
> **Sequencing.** This builds on merged A7 (PR #1298, TICK-1550, now on `main`). The server behaviour E5 relies on (the A7-3 field check on the caller's map before `ApplyDefaults`) is on `main`.

## Recommendation

**Option 2, with no change to the server or the default ACL.** The widget and the console stop sending schema defaults the user never touched. Both clients show a `422 field_not_writable` as an error on each field it names, or as a form-level alert when it names no visible field. Record it as **erratum ADR-010-E5**: it adds client rules to A7-9 and corrects a wrong sentence in A7's residuals. Options 1, 3 and 4 are rejected.

Why this is the smallest correct change: the server already stores the same row when a defaulted field is left out (`ApplyDefaults`, `internal/metadata/validate.go:94`, fills every missing top-level default and never overwrites a present key; nested defaults are refused at compile). So leaving an untouched defaulted field out changes nothing that is stored. It only stops the client from claiming a write the user never made. The ACL stays exactly as fail-closed as it is (Security round 1: every body that gets 422 today still gets 422).

## What the console does (checked first, as asked)

**It does the same as the widget, so severity goes up.**

| Client | Code | Behaviour for a service-desk member |
|---|---|---|
| Widget create form (`view="create"` and `<nava-raise>`, both via `renderCreateForm`) | `widget/src/render.ts:168-201` | Seeds each control from `schema.default` and sends it. |
| Console `SchemaForm` (portal **Raise** and workspace **New ticket**) | `console/src/shared/raise/SchemaForm.tsx:91` (`defaultsOf`) seeds state; `toData` (`:108`) drops only hidden and empty fields | Sends `state: "new"` and `priority: 3`, the incident template's defaults (`internal/metadata/templates/incident.json`). |

`/capabilities` gives a desk member all seven fields (A7-6), so TICK-1551's filter draws `state` and `priority`, preselected. Results under the default incident ACL:

| Screen, desk member (not an admin) | Body sent | Answer |
|---|---|---|
| Portal **Raise** (`console/src/portal/Raise.tsx`; no group picker) | `short_description`, `state`, `priority` | **422** `field_not_writable` [`priority`, `state`] |
| Workspace **New ticket** (`console/src/workspace/new/NewTicket.tsx`), group left empty | same | **422** |
| Workspace **New ticket**, one of the member's own groups chosen | same + `assignment_group` | 201 (desk rule admits the row) |
| Widget create | same as portal | **422** |

So a service-desk agent cannot raise a ticket for themselves from the portal or the widget, on any tenant using the default ACL. Neither client shows `field_not_writable` on the field today: the widget prints the raw `rule` (`"mask"`, from `internal/server/records.go:55,479`), and the console shows the generic `form.invalid` or `portal.raise.failed`. **Severity: high** (a core flow is broken for a whole role on every default tenant). It is not an isolation issue.

## Context: why the server is right

- The default ACL says an incident with no group is triaged by admins (`internal/onboard/acl.go:51-58`). The desk rule admits only rows whose `assignment_group` is one of the caller's groups (`:69-70`).
- A desk member creating an ungrouped incident is therefore admitted only as its **requester**, by `default-requester-new`, which after A7-7 lists `short_description` and `description`.
- Choosing the priority or state of an untriaged ticket is triage. Under the default ACL that is the admins' job. The 422 is the intended answer for a deliberate write. The bug is that the clients send writes the user never made.

## Options

| # | Option | Fixes the reported flow? | Keeps ACL fail-closed? | `/capabilities` truthful for what is sent? | Change size | Verdict |
|---|---|---|---|---|---|---|
| 1 | Create-specific `/capabilities` (TA-7) | **No.** The desk rule *can* admit a new row (one with the member's group), so `priority` is creatable for them and stays listed (`writableOf` uses "covered on some row", `internal/authz/writefields.go`). The form still preselects and sends it. | Yes | No better than today. Needs new planner work. | Large | Reject |
| **2** | **Clients send only fields the user set; show 422 on the field** | **Yes.** Untouched `state`/`priority` are left out; server defaults store the same values. | Yes, unchanged | Yes for every untouched field. A deliberate edit outside the member's rights gets 422 on that field. | Small: two clients, no server, no ACL, no migration | **Recommend** |
| 3 | Widen the default ACL (desk write on new ungrouped rows) | Yes | **Weakens it**: desk members could set assignee, group and priority on any untriaged ticket they raise, the triage right A7 just restricted. Needs an amendment and a reconcile of every tenant. | Yes | Medium + reconcile | Reject |
| 4 | Server treats a create value equal to the schema default as "not written" | Yes, for every client including scripts | No (see below) | Yes | Medium: changes A7-3 and the A7 decision table | Reject |

**Why not option 4.** Three reasons.
1. **It opens a masked-field oracle (TICK-633 B1).** `CheckWriteFields` (`internal/authz/mask.go`) treats "unchanged is not a write" only for fields the caller can read. If "equal to the default" were not a write, then on a field masked for the caller the answer would be 201 when their guess matches the default and 422 when it does not, so the status code would disclose a value they may not read. That breaks the B1 rule and is not fail-closed.
2. It makes the field check depend on the schema's current `default`, which an admin can edit: the same request would flip between 201 and 422 when a default changes.
3. It reopens a security-reviewed rule (A7-3, and the A7 table row "`priority` sent as the default → 422", `records_write_fields_integration_test.go:96`) for a defect that sits entirely in two of our clients.

Revisit trigger: an external API caller reports the same 422 from echoing defaults; the answer then is client guidance, not option 4, unless the oracle is closed first.

## Proposed erratum ADR-010-E5 (rules)

| # | Rule |
|---|---|
| **E5-1** | A create form may preselect a schema `default` for display. For a top-level field **whose schema has a `default`**, the form sends the field only when its normalized current value differs from its normalized seeded value. The seed is captured once, when the form's values are seeded (for a date-time, the zoned text; it is not recomputed at submit). An untouched field is left out, and the server's `ApplyDefaults` stores the same value. **Fields with no `default` are sent exactly as today** (an unchecked checkbox still sends `false`, and hidden or empty fields are still left out). *(TA-42-1 replacement text, verbatim.)* |
| **E5-2** | **Required fields with a default.** A required field whose control holds its untouched default passes the client's "required" check (the server fills it). `state` is the case today (`required` + `default: "new"`). |
| **E5-3** | **A 422 `field_not_writable` is shown on the fields it names.** See E5-3a to E5-3e. |
| E5-3a | **Key off the problem code, never the field rule.** Both clients decide the copy from the problem's `code: "field_not_writable"`. They never display or branch on `errors[].rule` (the server sends `rule: "mask"` for this code). Widget: `widget/src/v2/raise.ts` and `widget/src/views.ts` pass `problem.code` into `form.setErrors(...)`, and `render.ts` maps it to the copy below. Console: `RaiseSubmission.tsx` maps this code to the copy below instead of `form.invalid`. |
| E5-3b | **Only the names in the 422 body (Security S-3).** A field error is shown only on a field whose pointer is in the 422's `errors`. The client never works out refused fields from `/capabilities` or from its own reading of the ACL. |
| E5-3c | **Unmatched or missing pointers.** If a 422 `field_not_writable` has no `errors`, or some of its pointers match no visible rendered field, the form shows a form-level banner with `role="alert"` (copy below), never `portal.raise.failed`. Matched pointers still get their field errors. The console filters `serverErrors` against visible rendered pointers so the summary count never names fields that are not marked. |
| E5-3d | **Copy.** Second person, "request" in the portal and widget, "ticket" in the workspace. Which line is used depends on the field's schema: *optional* (not in `required`) or *required with a default*. The copy sits under the named field's control; the group hint names the assignment group control. See the table below. |
| E5-3e | **Group hint from UI state, never role.** The workspace uses the group-hint lines only when all of these hold: the assignment group control is rendered (the `ownGroups` flow and `assignment_group` is writable), the user has at least one group (`groups.length > 0`), and the control is currently empty. Otherwise it uses the plain lines. The client never infers a role from group names. |
| **E5-4** | **Correction to A7 Residuals, second bullet.** Replace "Safe (the server decides) and absent from the default ACL" with: "Present in the default ACL for service-desk members creating a ticket with no assignment group (TICK-1557). Clients therefore send only fields the user set (E5-1) and show the 422 on the field (E5-3)." |

### E5-3 copy (UX Design Lead's final copy)

| Case | Portal / widget | Workspace |
|---|---|---|
| Optional field | You cannot set this field on this request. | You cannot set this field on this ticket. |
| Required field with a default (e.g. `state`) | You cannot change this field on a new request. Reset it to its default value. | You cannot change this field on a new ticket. Reset it to its default value. |
| Optional field, group hint (E5-3e holds) | n/a | You cannot set this field without an assignment group. Choose one of your groups, or leave this field unset for admins to triage. |
| Required field with a default, group hint (E5-3e holds) | n/a | You cannot change this field without an assignment group. Choose one of your groups, or reset this field to its default value for admins to triage. |
| Form-level banner (`role="alert"`, E5-3c) | You cannot set one or more fields on this request. | You cannot set one or more fields on this ticket. |

Nothing else in A7 changes. A7-6 (`/capabilities`) and A7-7 (default ACL) stand as written. The A7 table row "`priority` sent as the default → 422" stays (Security S-2).

## Invariants touched (ADR-001 I1–I9; project list missing)

| Invariant | Effect |
|---|---|
| I1 tenant wall | None. No server path changes. |
| I5 one authorization layer | Kept. `CanWrite` still decides; clients only send less, and show only what the server named (E5-3b). |
| I8 configuration over code | Kept. No hard-coded rights; the ACL stays admin-editable. |
| Fail-closed | Unchanged. Every 422 today stays a 422 for the same body. |

## Tests (for the plan)

1. **Widget** (`widget/test/`), run through both `view="create"` and `<nava-raise>`: desk-member capabilities (all seven writable), untouched form → no `state`, no `priority`; priority changed to 2 → `priority: 2`; changed to 2 and back → no `priority`. A mocked 422 with `code: field_not_writable` and `rule: "mask"` shows the E5-3d copy on the field (never the text "mask"); a 422 with an unmatched pointer shows the banner.
2. **Console** (`console/test/component/portal.test.tsx`, `workspace.test.tsx`): the same body cases for `SchemaForm`; required `state` with its default untouched submits; 422 maps to the field with the right optional / required-with-default line; group-hint line only when the group control is rendered, the user has a group and it is empty; unmatched or missing pointers → `role="alert"` banner, not `portal.raise.failed`.
3. **Server integration** (Security S-1), with a **service-desk member**: (a) only `short_description` → 201 with `state = new`, `priority = 3`, `requester` = caller; (b) the same member sending `priority: 3` explicitly → 422 `field_not_writable` [`priority`]. Case (b) pins the option 4 rejection.
4. **TA-42 tests:** required boolean with no default, untouched → body has `false`, 201 (console and widget); number default 3, typed 2 then 3 → no key (console); `zone` changed after mount with an untouched date-time default → no key (console).
5. **E2E** (the TICK-1550 widget run that found this): desk member raises via the widget → 201.

## Assumptions

- **A1 (confirmed by TA-42-5).** The only seeders are `SchemaForm.tsx:91` and `render.ts:168-201`; submit sites are `RaiseSubmission.tsx`, `widget/src/views.ts` and `widget/src/v2/raise.ts`. Not covered: `examples/` HTML and host pages outside the repo.
- **A2 (confirmed by TA-42-3).** Omitting an untouched defaulted field stores the same value for every field type the forms draw.
- **A3.** The workspace group picker offers only the caller's own groups (`RaiseSubmission.tsx:27,41`). Read from code, not run.

## Delivery shape (for the Technical Lead)

One task, one PR, building on merged A7. Files: `widget/src/render.ts`, `widget/src/v2/raise.ts`, `widget/src/views.ts`, `console/src/shared/raise/SchemaForm.tsx`, `console/src/shared/raise/RaiseSubmission.tsx`, the console i18n strings (`console/src/i18n/en.json`) and the widget strings, plus the tests above. Stitch error-state screens come first (TICK-1551 gate). The erratum `.md` + `.html` is a separate docs PR from this issue.

**Plan conditions (not blocking this RFC):** Security S-1 to S-3; TA-42-2 (seed captured once, compare zoned text), TA-42-4 (compare `normalized()` values in the console, a `raw()` snapshot in the widget), TA-42-5 (both widget entry points); UX focus polish (refocus the summary on every 422, keyed on a submission counter, not `count`); Stitch error-state screens for portal, widget and workspace, including the group-hint and banner states.

## Critique — round 1 (summary)

- **Security & Multi-Tenancy Reviewer: APPROVE.** Add the masked-field oracle to option 4. Plan conditions S-1 to S-3.
- **Technical Architect: CHANGES.** TA-42-1 blocking (E5-1 as worded drops no-default booleans). TA-42-2, -3, -5, -8 confirmed; TA-42-4, -6, -7 non-blocking.
- **UX Design Lead: CHANGES.** Two blockers (required-with-default deadlock and ambiguous "this"; `rule: "mask"` shown literally), three majors (group hint by role; unmatched pointers; voice and "request"/"ticket"), one polish, one Stitch note.

## Response — round 1

| Item | Label | Resolution |
|---|---|---|
| TA-42-1 | blocking | **Accepted.** E5-1 replaced with the Technical Architect's text verbatim. |
| UX blocker: required field with a default, ambiguous "this" | blocking | **Accepted.** E5-3d separates optional and required-with-default copy; required-with-default lines say "Reset it to its default value"; "leave this blank" removed; the group hint names the assignment group. UX's final copy used, second person, "request"/"ticket" by surface. |
| UX blocker: `rule: "mask"` shown literally | blocking | **Accepted.** E5-3a keys off `code: field_not_writable`, never `errors[].rule`. `widget/src/v2/raise.ts`, `widget/src/views.ts`, `console/src/shared/raise/RaiseSubmission.tsx` added to Delivery. Widget test uses `rule: "mask"`. |
| UX major: group hint by role | major | **Accepted.** E5-3e: UI state only (control rendered, at least one group, control empty). |
| UX major: unmatched or missing pointers | major | **Accepted.** E5-3c: `role="alert"` banner, never `portal.raise.failed`; console filters `serverErrors` to visible pointers. |
| UX major: voice and area | major | **Accepted** in E5-3d. |
| S-3 bound on both majors | condition | **Accepted.** E5-3b: field errors only for names in the 422 body. |
| Security: option 4 masked-field oracle | requested | **Accepted.** Added as reason 1 under "Why not option 4". |
| TA-42-6 sequencing | non-blocking | **Resolved by events.** PR #1298 is merged; the RFC now says it builds on merged A7. |
| TA-42-2, -4, -5, tests; S-1 to S-3; UX polish; Stitch | non-blocking | **Carried** into the plan conditions and the test list. |
| TA-42-7 default edited while the form is open | non-blocking | **Recorded.** The untouched field gets the new default; intended. |

## Changelog

- **rev 1 (2026-12-14).** E5-1 replaced (TA-42-1). E5-3 split into E5-3a–e with code-keyed mapping, S-3 bound, unmatched-pointer banner, UI-state group hint and UX's final copy table. Option 4 gains the masked-field oracle. Sequencing now "builds on merged A7". Delivery adds `v2/raise.ts`, `views.ts`, `RaiseSubmission.tsx`, strings and Stitch-first. Tests merged with S-1 and TA-42 lists. Critique summary and Response added.
- **rev 0 (2026-12-14).** First draft.
