---
title: "What the product is"
section: vision
sources: [docs/product/vision.md, docs/handbook/examples/README.md, docs/handbook/src/stories/stories.yaml]
adrs: [ADR-001]
stories: [S2, S4, S5, S8, S9, S10, S11a, S11b, S13, S16, S17, S88, S89]
status: delivered
---

## What it is for

A generic ticket and case platform. It is not an IT service management (ITSM) product. Each tenant, meaning each customer organisation, defines its own record types, the fields on them, who may see and change them, and the workflow each record follows. The platform keeps tenants apart, records every change in an audit log, and runs the workflow a tenant publishes for a record type. The tenant decides what a "ticket" is.

The product direction is the product owner's decision, recorded in [the product vision](../../../product/vision.md). This page follows it and says, for each part, whether it is built.

## Three example domains

None of these is built into the platform as code. Each is configuration a tenant would publish.

| Domain | A ticket is | Fields it needs | Workflow |
|---|---|---|---|
| IT service management | An incident (something broke) or a request (someone needs something). | Summary, priority, affected service, assignment group, resolution notes. | new, assigned, in progress, resolved, closed. An unresolved high-priority incident is escalated after a set time. |
| Loan applications | One application for credit from one applicant. | Applicant, amount, term, purpose, income, credit decision. Income and identity documents are visible to underwriters only. | submitted, documents checked, underwriting, approved or declined, disbursed. A decision above a set amount needs a second approver. |
| Visa applications | One application by one traveller for one visa category. | Applicant, passport number, nationality, visa category, travel dates, decision. Passport details are hidden from front-desk staff. | received, biometrics booked, under review, decision, passport returned. A missing document pauses the case until it arrives. |

This table is the intent. What is built is in the next section. The three record types you can load today are in [the examples folder](../../examples/README.md) and are smaller than the table above.

## Intent and delivered

Checked against `main` on 2026-12-11. "Delivered" means it works on `main`. Nothing is described as working unless it is in the "Delivered on `main`" column.

| Capability | Delivered on `main` | Not built yet |
|---|---|---|
| Generic record types | A tenant admin publishes versioned record types with their fields; a breaking change is refused. See [entity types](../database/entity-definitions.md) and [S8](../stories/s8.md), [tour step 6](../tour/06-create-an-entity-type.md). New tenants start with `incident`, `request` and `change`. | |
| Per-type access rules, masks and numbering | Users see only their group's records, and masked fields stay hidden ([S10](../stories/s10.md), [tour step 7](../tour/07-access-rules-and-masks.md), [access rules and masks](../database/acl.md)). Every type numbers its records `<prefix><7 digits>` ([S17](../stories/s17.md)). | Tenant-defined number formats (S18, S19, planned). |
| ITSM, loan and visa examples | Three example types, `incident`, `loan_application` and `visa_application`, with a seed script: [examples](../../examples/README.md). Each uses only the fields, states, access rules and masks that exist today. | Documents, approvals, decision rules and typed checks, listed on the examples page. |
| Records | Create, update, history, and a stale update is refused ([S9](../stories/s9.md), [tour step 9](../tour/09-create-and-work-with-records.md), [records](../database/records.md)). | Comments, work notes and links ([S12](../stories/s12.md), on its story branch, not yet on `main`). |
| Workflows | A tenant admin builds a workflow on a screen ([S87](../stories/s87.md)) or sends it to the API, and publishes it as a version for a record type; creating or updating a record starts it, and it can wait, branch and update the record through the write pipeline. A tenant admin sees a workflow's runs, stops one ([S89](../stories/s89.md)) and retries a failed one ([S88](../stories/s88.md)) ([S11a](../stories/s11a.md), [S11b](../stories/s11b.md), [tour step 8](../tour/08-workflows.md)). | An API to signal a running workflow (approvals). |
| Tenants, groups and users | An operator onboards a tenant with one command, `nava-operator tenant create` ([S62](../stories/s62.md)), or one API call ([S4](../stories/s4.md), [tour step 1](../tour/01-onboard-a-tenant.md)). Groups, users and organisation units arrive as a sync from the identity provider and apply within 10 minutes ([S5](../stories/s5.md), tour steps [3](../tour/03-create-groups.md), [4](../tour/04-add-users-to-groups.md) and [5](../tour/05-organisation-units.md)). Operators list tenants and look one up with `nava-operator tenant list` and `show` ([S63](../stories/s63.md)), and suspend or reactivate one with `tenant suspend` and `tenant reactivate` ([S67](../stories/s67.md)). | A platform API to manage groups and users. Removing a tenant (planned). |
| Tenant isolation | A query without the right tenant returns nothing ([S2](../stories/s2.md)). | |
| Audit log and export | One audit log, hash-chained per tenant, and a filtered export an auditor can verify offline ([S13](../stories/s13.md), [S16](../stories/s16.md), [tour step 10](../tour/10-audit.md), [audit](../database/audit.md)). | |
| User interface | A web [console](../system/console.md) with a [requester portal](../system/console-portal.md), a [fulfiller workspace](../system/console-workspace.md) and an [admin area](../system/console-admin.md) ([S49](../stories/s49.md)), a [widget](../operations/embedding.md) that shows records on another company's page, and the [requester's screens on another company's page](../operations/requester-widget.md) ([S51](../stories/s51.md)). | |
| Embedding SDK | A [TypeScript SDK](../operations/sdk.md) over the API. | |

## Embedding

Other applications embed the platform in two ways: a ready-made [UI widget](../operations/embedding.md) the host application drops into its own pages, and the API and [SDK](../operations/sdk.md), on which the host builds its own screens. How a host signs users in, styles the widget and stays within its tenant is decided in [ADR-007](../adr/adr-007.md) and [ADR-007-A2](../adr/adr-007-a2.md).

## Who uses it

| Who | What they do |
|---|---|
| Tenant end users | Create, update and view the history of records: agents, underwriters, case officers, applicants. |
| Tenant administrators | Define record types, fields, access rules and workflows for their tenant. |
| Host applications | Embed the platform through the widget, or the API and SDK. |
| Platform operators | Onboard tenants, run the platform, answer audits. |

## Read next

- [Goals and non-goals](goals-and-non-goals.md)
- [Glossary](../glossary/index.md)
- How the platform keeps tenants apart is in [the nine invariants](invariants.md), one page each, under "How it works".
- [Known technical risks](../../../cto/risks.md), kept by the CTO outside the handbook.
