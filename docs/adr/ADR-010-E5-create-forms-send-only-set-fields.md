---
type: adr-erratum
id: ADR-010-E5
title: "Erratum E5 to ADR-010-A7: create forms send only the fields the user set, and show 422 field_not_writable on the named field; server and default ACL unchanged"
status: ACCEPTED
date: 2026-12-14
accepted: "2026-12-14 (Solution Architect verdict, TICK-1557 thread 01a27188-af70-7e1c-953a-53b1a4e42e13; PR #1300)"
issue: TICK-1557
rfc: "docs/adr/ADR-010/E5/rfc/RFC-042-create-forms-send-only-set-fields.md (rev 1; rev 0 under rfc/rev-0/); TICK-1557 threads 01a270e7-662b-764f-9bb4-cb3a8426d52a and 01a27188-af70-7e1c-953a-53b1a4e42e13"
supersedes: none
amends: "[[ADR-010-A7-write-field-allow-list]] A7-9 (create screens: what they send and how they show a 422), Residuals bullet 2 (corrected)"
source: "TICK-1550 (first live widget e2e run on PR #1298), reported by the Principal Software Engineer"
evidence: "docs/adr/ADR-010/E5/critique/ (Security round 1 APPROVE; Technical Architect round 1 CHANGES, re-check APPROVE; UX Design Lead round 1 CHANGES, re-check APPROVE); code read of widget/src/render.ts:168-201, console/src/shared/raise/SchemaForm.tsx:91,108, internal/metadata/validate.go:94, internal/onboard/acl.go:51-70, internal/server/records.go:55,479, records_write_fields_integration_test.go:96,108-111"
deciders: "Solution Architect (author; verdict ACCEPTED); Technical Architect (TA-42-1 blocking, taken verbatim in rev 1; re-check APPROVE); UX Design Lead (two blockers and three majors on E5-3, taken in rev 1; re-check APPROVE); Security & Multi-Tenancy Reviewer (round 1 APPROVE with S-1 to S-3); CTO (no tie-break needed)"
---

# ADR-010 erratum E5: create forms send only what the user set

> **Status: ACCEPTED (2026-12-14)** by the Solution Architect on TICK-1557 (PR #1300), from RFC-042 rev 1, under the merge policy set by vknavaladi. All three reviewers approve: Security in round 1, the Technical Architect and the UX Design Lead on re-check of rev 1. No dissent is outstanding.
>
> **Invariants source.** The Ticket Management System project description is empty, so the invariant check is **incomplete** against the project. Checked against ADR-001 I1–I9: E5 touches I5 (one authorization layer: `CanWrite` still decides; clients only send less and show only what the server named) and I8 (configuration over code: the ACL stays admin data). I1 (tenant wall) is untouched: no server path changes.
>
> **Sequencing.** Builds on merged A7 (PR #1298, TICK-1550, on `main`).

## In plain words

- **Problem:** after A7, a service-desk member who raises a ticket with no assignment group gets `422 field_not_writable`. The widget and the console fill `state` and `priority` with their schema defaults and send them, though the user never touched them. On an ungrouped ticket the desk member writes only as its requester, and the requester may set only the short description and description. So a desk agent cannot raise a ticket for themselves in the portal or the widget.
- **Decision:** the server is right and stays as it is. The forms leave out a defaulted field the user did not change; the server fills in the same default, so the stored ticket is identical. When the server does refuse a field, the form shows the reason on that field, in plain words.
- **Not affected:** tenant isolation, requesters, admins, and every request that is refused today (it is still refused).

## Decision

| # | Rule |
|---|---|
| **E5-1** | A create form may preselect a schema `default` for display. For a top-level field **whose schema has a `default`**, the form sends the field only when its normalized current value differs from its normalized seeded value. The seed is captured once, when the form's values are seeded (for a date-time, the zoned text; it is not recomputed at submit). An untouched field is left out, and the server's `ApplyDefaults` stores the same value. **Fields with no `default` are sent exactly as today** (an unchecked checkbox still sends `false`, and hidden or empty fields are still left out). |
| **E5-2** | A required field whose control holds its untouched default passes the client's "required" check; the server fills it. `state` (`required`, `default: "new"`) is the case today. |
| **E5-3a** | Both clients choose the copy from the problem's `code: "field_not_writable"`, never from `errors[].rule` (the server sends `rule: "mask"`). Widget: `widget/src/v2/raise.ts` and `widget/src/views.ts` pass `problem.code` to `form.setErrors(...)`; `render.ts` maps it. Console: `RaiseSubmission.tsx` maps the code instead of `form.invalid`. |
| **E5-3b** | A field error is shown only on a field whose pointer is in the 422's `errors` (Security S-3). The client never works out refused fields from `/capabilities` or its own reading of the ACL. |
| **E5-3c** | A 422 `field_not_writable` with no `errors`, or with pointers that match no visible rendered field, shows a form-level `role="alert"` banner, never `portal.raise.failed`. Matched pointers still get field errors. The console filters `serverErrors` to visible pointers, so the summary never counts unmarked fields. |
| **E5-3d** | Copy is second person, "request" in the portal and widget, "ticket" in the workspace, and depends on whether the field is optional or required with a default (table below). |
| **E5-3e** | The workspace uses the group-hint lines only when the assignment group control is rendered (the `ownGroups` flow, `assignment_group` writable), the user has at least one group, and the control is empty. Never from role or group names. |
| **E5-4** | **Correction to A7 Residuals, bullet 2.** Replace "Safe (the server decides) and absent from the default ACL" with: "Present in the default ACL for service-desk members creating a ticket with no assignment group (TICK-1557). Clients therefore send only fields the user set (ADR-010-E5 E5-1) and show the 422 on the field (E5-3)." |

Unchanged: A7-1 to A7-8, the A7 decision table, including the row "`priority` sent as the default → 422" (Security S-2), A7-6 (`/capabilities`) and A7-7 (default ACL).

### E5-3 copy

| Case | Portal / widget | Workspace |
|---|---|---|
| Optional field | You cannot set this field on this request. | You cannot set this field on this ticket. |
| Required field with a default | You cannot change this field on a new request. Reset it to its default value. | You cannot change this field on a new ticket. Reset it to its default value. |
| Optional field, group hint (E5-3e) | n/a | You cannot set this field without an assignment group. Choose one of your groups, or leave this field unset for admins to triage. |
| Required with a default, group hint (E5-3e) | n/a | You cannot change this field without an assignment group. Choose one of your groups, or reset this field to its default value for admins to triage. |
| Banner (E5-3c) | You cannot set one or more fields on this request. | You cannot set one or more fields on this ticket. |

## Conditions for the plan

| Id | Condition |
|---|---|
| **S-1** | Server integration test with a **service-desk member**: (a) only `short_description` → 201, `state = new`, `priority = 3`, `requester` = caller; (b) the same member sending `priority: 3` explicitly → 422 `field_not_writable` [`priority`]. (b) pins the option 4 rejection. In the E5 PR. |
| **S-2** | The A7 row "`priority` sent as the default → 422" stays; E5 does not change or delete it. |
| **S-3** | = E5-3b. |
| **TA-42-2** | Date-time: compare the seeded zoned text with the current form value, before `toData`. Capture the seed once with `values` (`SchemaForm.tsx:256`), never recompute with `defaultsOf(fields, zone)` at submit. |
| **TA-42-4** | Console compares `normalized(f, current)` with `normalized(f, seed)` (the number control stores a string). Widget compares `raw()` with a `raw()` snapshot taken right after the control is built, not with `schema.default`. |
| **TA-42-5** | Both widget entry points, `view="create"` (`widget/src/views.ts`) and `<nava-raise>` (`widget/src/v2/raise.ts`), are covered by every widget test. |
| **Tests (TA)** | (1) Console and widget: required `{"type":"boolean"}` with no default, untouched → body has `false`, 201. (2) Console: number default 3, typed 2 then 3 → no key. (3) Widget: the three body cases (untouched, changed, changed and back) through both entry points. (4) Console: `zone` changed after mount, date-time default untouched → no key. |
| **Tests (E5-3)** | Widget: mocked 422 with `code: field_not_writable` and `rule: "mask"` shows the E5-3d line, never "mask"; unmatched pointer shows the banner. Console: optional vs required-with-default lines; group hint only under E5-3e; unmatched or missing pointers → banner, not `portal.raise.failed`. E2E: desk member raises via the widget → 201. |
| **Focus** | The console refocuses the error summary on every 422, keyed on a submission counter, not on `count` (`SchemaForm.tsx:262-264`). |
| **Stitch first** | Stitch error-state screens (portal, widget, workspace; field error, group hint, banner) come before frontend code, as TICK-1551 requires. |
| **Delivery** | One task, one PR: `widget/src/render.ts`, `widget/src/v2/raise.ts`, `widget/src/views.ts`, `console/src/shared/raise/SchemaForm.tsx`, `console/src/shared/raise/RaiseSubmission.tsx`, console and widget strings, the tests above. The PR description flags the handbook pages on create forms and access errors. |

**Note (TA-42-7, not a bug).** If an admin publishes a new default while a form is open, an untouched field gets the **new** default, because `ApplyDefaults` reads the current version. That matches "the user did not set it". Today the client sends the stale value.

## Competitive Gate (ADR-008)

**Result:** N/A. A client-only correction: the create forms stop sending defaults the user did not set and show the server's existing refusal on the field. It moves no product axis and changes no server, ACL or API behaviour; showing a permission refusal on the field it concerns is table stakes for any form.

## Options rejected

| Option | Why not |
|---|---|
| 1. A create-specific `/capabilities` list (TA-7) | Does not fix the bug: the desk rule can admit a new row that carries the member's group, so `priority` stays creatable and listed, and the form still sends it. Needs new planner work. |
| 3. Widen the default ACL so desk members write new ungrouped rows | Gives desk members back the triage right A7 restricted (assignee, group, priority on any untriaged ticket they raise); needs an amendment and a reconcile of every tenant. |
| 4. Server treats a create value equal to the schema default as "not written" | (1) Opens a masked-field oracle (TICK-633 B1): `CheckWriteFields` treats "unchanged is not a write" only for readable fields; on a masked field, 201 vs 422 would tell the caller whether their guess equals the default. (2) The same request would flip between 201 and 422 when an admin edits a default. (3) Reopens the security-reviewed A7-3 and its decision table for a defect that is entirely in two clients. Revisit only if an external API caller reports it, and only after the oracle is closed. |

## Residuals

- **Scripts and integrations that echo defaults** still get 422. Correct (clients are not a trust boundary); the answer names the field. No new accepted risk.

## Changelog

- **2026-12-14** Competitive Gate section added (N/A), required by `adrgate` CI-1; the decision is unchanged.
- **2026-12-14** ACCEPTED (Solution Architect verdict; no CTO tie-break).
- **2026-12-14** PROPOSED from RFC-042 rev 1.
