---
type: rfc
id: RFC-042
title: "Create forms send only the fields the user set; 422 field_not_writable shown on the field (ADR-010-A7 erratum E5)"
status: DRAFT (rev 0)
date: 2026-12-14
issue: TICK-1557
target: ADR-010-E5 (erratum to ADR-010-A7)
author: Solution Architect
---

# RFC-042: a desk member's ungrouped create gets 422 under ADR-010-A7

> **Invariants source.** The Ticket Management System project description is empty, so the invariant check against the project is **incomplete**. Checked against ADR-001 I1–I9, as ADR-010-A7 was.
>
> **Numbering assumed.** RFC-042 (highest in the repo is RFC-041, ADR-010-A7). Erratum id ADR-010-E5 (highest is E4).

## Recommendation

**Option 2, and no change to the server or the default ACL.** The widget and the console stop sending schema defaults the user never touched, and both show a `422 field_not_writable` as an error on the named field. Record it as **erratum ADR-010-E5**: it adds one client rule to A7-9 and corrects a wrong sentence in A7's residuals. Options 1 and 3 are rejected.

Why this is the smallest correct change: the server already stores the same row when a defaulted field is left out (`ApplyDefaults`, `internal/metadata/validate.go:94`, fills every missing top-level default; nested defaults do not exist in v1). So leaving the field out changes nothing that is stored. It only stops the client from claiming a write the user never made. The ACL stays exactly as fail-closed as it is today.

## What the console does (checked first, as asked)

**It does the same as the widget, so severity goes up.**

| Client | Code | Behaviour for a service-desk member |
|---|---|---|
| Widget create form | `widget/src/render.ts:168-201` | Seeds each control from `schema.default` and sends it. |
| Console `SchemaForm` (portal **Raise** and workspace **New ticket**) | `console/src/shared/raise/SchemaForm.tsx:91` (`defaultsOf`) seeds state; `toData` (`:108`) drops only hidden and empty fields | Sends `state: "new"` and `priority: 3`, the incident template's defaults (`internal/metadata/templates/incident.json`). |

`/capabilities` gives a desk member all seven fields (A7-6), so TICK-1551's filter draws `state` and `priority`, preselected. Results under the default incident ACL:

| Screen, desk member (not an admin) | Body sent | Answer |
|---|---|---|
| Portal **Raise** (`console/src/portal/Raise.tsx`; no group picker) | `short_description`, `state`, `priority` | **422** `field_not_writable` [`priority`, `state`] |
| Workspace **New ticket** (`console/src/workspace/new/NewTicket.tsx`), group left empty | same | **422** |
| Workspace **New ticket**, one of the member's own groups chosen | same + `assignment_group` | 201 (desk rule admits the row) |
| Widget create | same as portal | **422** |

So a service-desk agent cannot raise a ticket for themselves from the portal at all, on any tenant using the default ACL. Neither client maps `field_not_writable` to a field error today (no match in `console/src` or `widget/src`), so the user sees a generic failure. Requesters and admins are unaffected, as the issue says. **Severity: high** (a core flow is broken for a whole role on every default tenant), not an isolation issue.

## Context: why the server is right

- The default ACL says an incident with no group is triaged by admins (`internal/onboard/acl.go:51-58`). The desk rule admits only rows whose `assignment_group` is one of the caller's groups (`:69-70`).
- A desk member creating an ungrouped incident is therefore admitted only as its **requester**, by `default-requester-new`, which after A7-7 lists `short_description` and `description`.
- Choosing the priority or state of an untriaged ticket is triage. Under the default ACL that is the admins' job. The 422 is the intended answer for a deliberate write; the bug is that the clients send writes the user never made.

## Options

| # | Option | Fixes the reported flow? | Keeps ACL fail-closed? | `/capabilities` truthful for what is sent? | Change size | Verdict |
|---|---|---|---|---|---|---|
| 1 | Create-specific `/capabilities` (TA-7) | **No.** The desk rule *can* admit a new row (one with the member's group), so `priority` is creatable for them and stays listed. The form still preselects and sends it. | Yes | No better than today: "writable" still depends on another field's value. Needs new planner work (A7 changelog: not decidable from the policy alone). | Large (authz planner, response shape) | Reject |
| **2** | **Clients send only fields the user set; show 422 on the field** | **Yes.** Untouched `state`/`priority` are left out; server defaults store the same values. | Yes, unchanged | Yes for every untouched field. A deliberate edit outside the member's rights gets 422 on that field (see residual R1). | Small: two clients, no server, no ACL, no migration | **Recommend** |
| 3 | Widen the default ACL (desk write on new ungrouped rows) | Yes | **Weakens it**: desk members could set assignee, group and priority on any untriaged ticket they raise, which is the triage right A7 just restricted. Needs an amendment and a reconcile of every tenant. | Yes | Medium + reconcile run | Reject |
| 4 | Server treats a create value equal to the schema default as "not written" | Yes, for every client including scripts | Yes (the stored row equals one already allowed) | Yes | Medium: changes A7-3 and the A7 decision table ("`state` = `new` sent explicitly → 422") that Security approved | Reject for now (see below) |

**Why not option 4.** It is safe, but it makes the field check depend on the schema's current `default`, which an admin can change: the same request would flip between 201 and 422 when a default is edited. It also reopens a security-reviewed rule for a defect that sits entirely in two of our clients. Revisit trigger: an external API caller (script, integration) reports the same 422 from echoing defaults.

## Proposed erratum ADR-010-E5 (rules)

| # | Rule |
|---|---|
| **E5-1** | **Create forms send only what the user set.** A create form (console `SchemaForm`, widget `render.ts`, requester site) may preselect a schema `default` for display, but sends a top-level field only when the user changed its control in this form. A control that still holds its untouched default is left out; the server's `ApplyDefaults` stores the same value. Hidden and empty fields stay left out as today. Changing a value and changing it back counts as untouched (compare to the seeded value, not an edit flag), so the result is the same however the user got there. |
| **E5-2** | **Required fields with a default.** A required field whose control holds its untouched default passes the client's "required" check (the server fills it). `state` is the case today (`required` + `default: "new"`). |
| **E5-3** | **422 on the field.** Both clients map `422 field_not_writable` to a field error on each named field (via the existing server-error-by-pointer path, `serverErrors` in `SchemaForm`), with copy that says the field cannot be set on this ticket by this user; they do not show a generic failure. In the workspace form the copy for a desk member adds: "Choose one of your groups, or leave this blank for the admins to triage." |
| **E5-4** | **Correction to A7 Residuals, second bullet.** Replace "Safe (the server decides) and absent from the default ACL" with: "Present in the default ACL for service-desk members creating a ticket with no assignment group (TICK-1557). Clients therefore send only fields the user set (E5-1) and show the 422 on the field (E5-3)." |

Nothing else in A7 changes. A7-6 (`/capabilities`) and A7-7 (default ACL) stand as written.

## Invariants touched (ADR-001 I1–I9; project list missing)

| Invariant | Effect |
|---|---|
| I1 tenant wall | None. No server path changes. |
| I5 one authorization layer | Kept. `CanWrite` still decides; clients only send less. |
| I8 configuration over code | Kept. No hard-coded rights; the ACL stays admin-editable. Option 3 would have changed tenant config by reconcile; option 4 would have hard-coded a "defaults are free" rule. |
| Fail-closed | Unchanged. Every 422 today stays a 422 for the same body. |

## Tests (for the plan)

1. **Widget** (`widget/test/`): desk-member capabilities (all seven writable), untouched form → body has no `state` and no `priority`; change priority to 2 → body has `priority: 2`; change to 2 and back to 3 → no `priority`. A mocked 422 `field_not_writable` [`priority`] shows on the priority field.
2. **Console** (`console/test/component/portal.test.tsx`, `workspace.test.tsx`): the same three body cases for `SchemaForm`; required `state` with its default untouched submits; 422 maps to the field.
3. **Server integration** (already the A7 table; one added row): desk member `POST` with only `short_description` → 201, `state = new`, `priority = 3`, `requester` = caller. This passes today; it pins the server behaviour the clients now rely on.
4. **E2E** (the TICK-1550 widget run that found this): desk member raises via the widget → 201.

## Assumptions not verified

- **A1.** The requester site uses the console's `SchemaForm` (portal) and nothing else seeds defaults. I read the portal and workspace paths; I did not find a third create form. Worth one grep in the plan task.
- **A2.** No tenant has a create-time `default` that must be sent to be stored (e.g. a computed value). `ApplyDefaults` says every top-level default is filled and nested defaults are refused at compile, so leaving a field out is equivalent. Confident from the code; no spike needed.
- **A3.** The workspace group picker offers only the caller's own groups (`RaiseSubmission.tsx:27,41`), so a desk member who picks a group is always admitted. Read from code, not run.

## Delivery shape (for the Technical Lead)

One task, one PR: both clients share the same rule and their tests (widget `render.ts` + console `SchemaForm.tsx`, E5-1 to E5-3), plus the one server integration test row. The erratum `.md` + `.html` is a separate docs PR from this issue after the critique.

## Open questions for reviewers

- **TA:** is comparing to the seeded value (E5-1) enough for the date-time case, where the console converts a default instant to zoned text (`SchemaForm.tsx:98`)? I believe yes if the comparison is on the seeded form value, not on the converted instant.
- **Security:** any objection to the client-side change? There is no server change, so I expect none; tagged for completeness because A7 was a security fix.
