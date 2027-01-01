---
title: "Stories"
section: stories
status: delivered
---

Every story, with its status on `main`, the verdict its acceptance kit
records, and the date. The table is generated from
`docs/handbook/src/stories/stories.yaml`. Only `delivered` stories are on
`main`; `in-progress` stories live on a story branch and `planned` ones have
no branch yet.

<!-- gen:stories -->

## Story pages

Each page says what a user can now do, shows the flow, lists the API
operations, says how to try it (Bruno requests, `seed.sh`, `tunnels.sh`) and
links the verdict and evidence. The step-by-step kit stays in the
[acceptance guide](../../../acceptance/guide/index.html).

- [S1: Local stack starts healthy and CI gates every PR](s1.md)
- [S2: A query without the right tenant returns nothing](s2.md)
- [S3: A tenant user signs in and is scoped to their tenant only](s3.md)
- [S4: An operator onboards a tenant and its admin signs in](s4.md)
- [S5: Group changes and deprovisioning take effect within 10 minutes](s5.md)
- [S6: API ground rules on the first endpoints](s6.md)
- [S7: A committed outbox row runs exactly one tenant-scoped workflow](s7.md)
- [S8: A tenant admin publishes an incident type and reads every version](s8.md)

- [S9: An agent logs an incident, updates it, sees its history; a stale update is refused](s9.md)
- [S10: A service-desk agent sees only their group's incidents; masked fields stay hidden](s10.md)
- [S11a: The workflow interpreter runs a definition on Temporal](s11a.md)
- [S11b: Creating an incident starts a workflow that waits a minute and sets its state in_progress](s11b.md)
- [S13: An auditor verifies an audit export offline, and any tampering is detected](s13.md)
- [S14: Every record and entity-type change lands in one audit log](s14.md)
- [S15: Each tenant's audit entries are sealed into a hash chain](s15.md)
- [S16: An auditor exports a filtered audit log and proves it complete](s16.md)
- [S17: Record numbers keep counting while the counter table moves](s17.md)
- [S21: Filter a large ticket type on a flagged field in milliseconds](s21.md)
- [S22: Unflag a filterable field, raise the quota with operator approval, retire the JSONB scan](s22.md)
- [S23: A tenant admin lets a registered host app call the API from its own web origin](s23.md)
- [S24: A host backend reads and writes as its own integration principal](s24.md) (withdrawn: superseded by ADR-007-A3, replaced by S91)
- [S26: Another company's page shows our records through `<nava-records>`](s26.md)
- [S29: Old tickets pick up a new default value, and filters find them before the job ends](s29.md)
- [S21c: The 40% filter under a row access rule lists within 350 ms](s21c.md)
- [S21d: An operator promotes a heavy custom field to a fast filter slot](s21d.md)
- [HB2: A first-time reader learns the product from the handbook](hb2.md)
- [S25: A developer installs the TypeScript SDK and lists, reads and creates records](s25.md)
- [S27: CI refuses a design record without its Competitive Gate, and a change that removes a step type or keyword](s27.md)
- [S30: Admins compose access rules from named conditions with AND, OR and NOT](s30.md)
- [S31: A policy can say "tickets in my region"](s31.md)
- [S32: A workflow step can check a named access policy](s32.md)
- [GO127: The platform builds on Go 1.27.4, mints only UUIDv7 ids and refuses ambiguous JSON bodies](go127.md) (in progress, story branch)
- [S33: Tenant onboarding leaves a platform-only audit record](s33.md)
- [S36: Running workflows number their signals and save their position](s36.md)
- [S37: Choose the AI model for a job, and switch AI on or off](s37.md)
- [S46: Console foundation: sign in, see who you are, sign out](s46.md)
- [S47: Requester portal: raise and follow a request](s47.md)
- [S48: Fulfiller workspace: pick up, note and resolve a ticket](s48.md)
- [S49: Admin console: ticket types, access rules, explainer and audit log](s49.md)
- [S50: A requester reopens or cancels their own request; a tenant saves its brand theme](s50.md)
- [S51: Requester widget v2: embed the requester screens in any framework](s51.md) (in progress, story branch)
- [S52: A portal in the company's own colours, where people reopen or cancel their requests](s52.md) (in progress, story branch)
- [S53: Two-person approval and the access dry run (API)](s53.md)
- [S54: Form layout in the ticket type definition](s54.md)
- [S55: Approve access changes, see their impact, and arrange the form in the console](s55.md)
- [S57: Draft screens: five future console screens to try on mock data](s57.md)
- [S58: Your own time zone in the console](s58.md)
- [S59: A ticket type's categories each add their own fields](s59.md)
- [S60: The ticket form changes with the category](s60.md)
- [S61: Set up ticket categories in the admin console](s61.md)
- [S62: Onboard a tenant with one command](s62.md)
- [S63: List tenants](s63.md)
- [S65: Operators manage customers from their own web app](s65.md)
- [S67: Suspend a tenant](s67.md)
- [S68: Group sync ignores outside users](s68.md)
- [S69: Outside users are limited to their own tickets](s69.md)
- [S70: Customers sign in on a support page with an emailed code](s70.md)
- [S71: Customers sign in through their own company](s71.md)
- [S75: Cancel a customer setup that failed halfway](s75.md)
- [S76: See and hand out tickets that no team has](s76.md)
- [S77: Workflows learn to start on a date (first release: built, not yet switched on)](s77.md)
- [S78: An administrator publishes a workflow that starts on a date, or only when a condition is true](s78.md)
- [S80: Named actions on a record type, and why a record changed](s80.md)
- [S85: A safe place for other systems' keys, and connectors a customer can switch on](s85.md)
- [S87: Draw a workflow on a screen, or build it by keyboard](s87.md)
- [S88: A board of a workflow's runs, and Retry for a failed run](s88.md)
- [S89: See a ticket's workflows, open a run, and stop it](s89.md)
- [S90: Draft, check, publish and switch off a workflow through the API](s90.md)
- [S103: Two people get an email within minutes when our workflow engine stops](s103.md)
- [S28: A new tenant's time to its first workflow-routed ticket is measured (ADR-008 X1a)](s28.md) (in progress)

- [S12: Agents comment, write internal work notes, and link records](s12.md) (in progress, story branch)
- [S19: A record number can carry a branch or other enum code](s19.md) (in progress, story branch)

S20 (planned) has no page: it is not on `main`. The table above lists it apart from the delivered stories.
