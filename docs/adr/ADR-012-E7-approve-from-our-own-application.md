---
type: adr-erratum
id: ADR-012-E7
title: "Erratum E7 to ADR-012-A1 and A2: an access change request is approved, and an app key handed out, only through a first-party client"
status: ACCEPTED
date: 2026-12-26
accepted: 2026-12-26 (Solution Architect verdict, TICK-1730, PR #1490)
issue: TICK-1730
rfc: "none (found by code reading in the TICK-40 review; the fix is decided in TICK-1730)"
supersedes: none
amends: "[[ADR-012-A1-ai-drafted-access-two-person]] A1-8, A1-12 and the API scenarios for approving; [[ADR-012-A2-app-keys-need-second-admin]] A2-3, A2-5; [[ADR-025-app-principal-and-scoped-tokens]] D2, D15"
evidence: "PR #1487: TestTick1730ApprovalThroughAHostApplicationIsRefused fails on c65f5a3fe (200 instead of 403, all four cases) and passes with the fix, on PostgreSQL 16.10. docs/adr/ADR-012/E7/critique/"
deciders: "Technical Lead (decided the fix in TICK-1730; approved the code of PR #1487); Solution Architect (author); Technical Architect (APPROVE; found the app-key gap and worded E7-4); Security & Multi-Tenancy Reviewer (APPROVE of the rule in PR #1487 and of E7-4; its gap is in E7-R2); CTO (no tie-break needed)"
---

# ADR-012 erratum E7: approve only from our own application

**Status: ACCEPTED, 2026-12-26** by the Solution Architect, after the Technical Architect and Security approved and the comprehension check. The code for E7-1 to E7-3 is merged (PR #1487). E7-4 is for app keys, which aren't built yet.

**What changes:** an administrator can approve a request for wider access only while signed in to our own application. An approval sent through another company's web page or program is refused. Once customers can install apps (add-on programs with a key of their own), giving an app a key or more permissions will work only from our own application too.
**Why:** some customers show our ticket screens inside another company's web page. A script on that page can copy the sign-in token (the pass that proves who someone is) of an administrator who uses it. With that token the script could approve a request in their name, so the second administrator's check protected nothing. It could also get an app key, which keeps working long after the stolen token has expired.
**What you'll see when it's done:** an approval sent through another company's page is refused with "Forbidden". The request stays pending and nobody's access changes. Approving in our own admin screens works as before.

**Codes used below:** **[ADR-012](ADR-012-ai-in-workflows.md)** = the decision on AI in workflows, which this rule was added to. **Tenant** = one customer. **Wider access** = more people can see or change tickets or some of their fields. **[A1](ADR-012-A1-ai-drafted-access-two-person.md)** = the amendment that created the two-person rule: a change that gives more access needs a second administrator's approval. Its **A1-8** lists the checks on an approval, and its **A1-12** is the setting that turns the rule on or off. **[E1](ADR-012-E1-requester-is-a-person-missing-email.md)** = an earlier correction to A1-8. **[A2](ADR-012-A2-app-keys-need-second-admin.md)** = the amendment that adds a third kind of request, `app_access`, for app keys and other changes to installed apps (not built yet). **`acl` request** = a request to widen one ticket type's access rules; **`setting` request** = a request to turn the two-person rule off. **Host application** = another company's web page (kind `browser`) or server program (kind `integration`) that a tenant has enabled to call our API. **Installation** = one app installed for one tenant. **App key** = the password such an app uses, designed in **[ADR-025](ADR-025-app-principal-and-scoped-tokens.md)** (its **D15** = the one function that issues, rotates and revokes keys). **Scope** = one permission of an installation or key. **First-party client** = one of our own applications, listed in `NAVA_FIRST_PARTY_CLIENTS`. **Client gate** = the check in `internal/platform/clientgate` on which application a request came from. It reads the application's id from the signed token (`azp`), never from a header. For a host application it stores an `embedding.Client` in the request's context, and for a first-party client it stores nothing. **`checkApprover`** = the Go function that runs the checks on the approver. **AR-TICK-792-01** = the [accepted risk](../security/accepted-risks.md) that a script on a host page can read the user's token. **[TICK-1730](https://github.com/Navaladi2019/TicketingSystem/pull/1487)** = the bug this corrects; PR #1487 is its code fix. **ADR-001 I1–I9** = the nine platform rules.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9: none changes. The gap did not cross tenants: a token reaches only its own tenant.

## What was wrong

A1-8 checks who the approver is, and never which application the approval came from. The client gate lets an enabled host application call every tenant route. So a token taken from an administrator on a host page passed every check, and the approval took effect. PR #1487 reproduced this for `acl` and `setting` requests, from both kinds of host application.

## Decision

| # | Decision |
|---|---|
| **E7-1 · where an approval comes from** | An approval is accepted only through a first-party client. `checkApprover` refuses when `embedding.FromContext(ctx)` returns a client, whatever its kind, and nothing is written. The error is `ErrApproverClient`, and the API answers the existing `403 forbidden`. The application log's `reason` names the cause. |
| **E7-2 · every kind of request** | The check is in `checkApprover`, not in the route. It covers `acl` and `setting` requests, and `app_access` (A2) must use the same function. The story that builds `app_access` also adds a test that fails if `ApproveChangeRequest` has a caller, outside tests, other than the approve route. |
| **E7-3 · what stays open** | Filing, rejecting and withdrawing still work through a host application, because none of them widens access. |
| **E7-4 · calls that give an app power** | Through a host application, these calls are refused with `403 forbidden` and nothing is written: installing an app; issuing or rotating a key; adding any scope to an installation, also when the same call removes another; and setting a disabled installation back to `enabled`. This holds whether the two-person rule is on or off, and also when the call carries an approved `change_request_id`. **What stays open**, because it stops a leak: revoking a key, disabling, uninstalling and removing a scope. The check reads `embedding.FromContext(ctx)` as E7-1 does. It is in D15's shared key function and in the functions that install an app and change its scopes or state, not in the routes. It runs before D15 raises the installation's `version` number and depends on the action, so it never refuses a revoke. |

An application that is neither first-party nor enabled for the tenant never gets this far: the client gate answers `403 client_not_enabled`.

**The check needs the client gate.** "No client stored" counts as first-party, so code that skipped the gate would pass. Today `ApproveChangeRequest`, the function that calls `checkApprover`, has one caller, the approve route, and that route is always behind the gate. A new caller must be too.

**It also depends on setup.** The operator of each deployment of the product must keep host applications out of `NAVA_FIRST_PARTY_CLIENTS`, and must give `nava-web` (our web application's registration in Keycloak, our sign-in service) exact redirect addresses on our own origin. Otherwise another page could obtain a token that counts as ours. We have not checked existing deployments for this.

## Tests

E7-1 to E7-3 have integration tests over HTTP on PostgreSQL, in `internal/server/accessrequests_hostclient_integration_test.go` (PR #1487).

| Test | Must show |
|---|---|
| `TestTick1730ApprovalThroughAHostApplicationIsRefused` | For `acl` and `setting` requests, from a `browser` and an `integration` host application: `403 forbidden`, nothing written, request still `pending`, rule still on. The same again with the same `Idempotency-Key`. Then the same person approves through a first-party client: `200` |
| `TestTick1730FirstPartyApprovalOfAnotherTenantsRequest` | Another tenant's request: `404`, still `pending` |
| `TestTick1730RejectThroughAHostApplication` | A rejection succeeds and publishes nothing |

**For E7-4, in the story that builds app keys** (added to ADR-025's CI-P15): an administrator's token from a `browser` and from an `integration` host application, with the two-person rule on and off.

| Call | Must show |
|---|---|
| Install, issue, rotate, add a scope, enable | `403 forbidden`; the installation's `version` is unchanged and no audit entry is written |
| The same with an approved request | `403`; `used_at` stays empty. Then the same call works through a first-party client |
| Revoke, disable, uninstall, remove a scope | Succeed |

## Residual

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **E7-R1** | A stolen administrator token can still file, reject or withdraw requests from a host application. It can keep rejecting pending requests. It can also withdraw its owner's request and file a wider one in their name, which the second administrator may take for the original. That administrator sees the exact rules and why they widen access, but not which application filed the request; only the audit log has that. Low, also for app keys, because E7-4 stops the script from using such an approval to issue or rotate a key or add a scope. Part of AR-TICK-792-01 | Security & Multi-Tenancy Reviewer | A tenant whose administrators use a host application reports a request they did not file: then show the filing application on the request |
| **E7-R2** | Where a tenant has the rule off, there is no approval to protect: a stolen administrator token can publish wider rules directly. Where the two-person rule is off, a host application's token could still change an installed app's code version, settings or connections, and so keep access to tickets after the token expires. The stories that build those calls must decide whether to refuse them through a host application before they ship. Medium. Part of AR-TICK-792-01 | Security & Multi-Tenancy Reviewer | A tenant with the rule off enables a host application that its administrators use |

Approvals made before the fix are not undone. An operator can list those that came through a host application with the read-only query in the description of [PR #1487](https://github.com/Navaladi2019/TicketingSystem/pull/1487), and a tenant administrator can then publish narrower rules where an approval was wrong. The query cannot see approvals made before the audit log recorded the application (column `via_client_id`, migration `20261204100000`).

## Rejected options

| Option | Why |
|---|---|
| Check it in the route | A later kind of request, or another caller of `ApproveChangeRequest`, could miss it |
| Refuse only `browser` host applications | A server program can hold a person's token too, and that also doesn't show that a second person agreed |
| A new error code | The caller can do nothing different with it, and `403` is already documented for this route |
| Refuse filing, rejecting and withdrawing too | None of them widens access, so refusing them would break host applications without protecting the rule |

| Refuse only the call that uses an `app_access` approval | Installing returns a key without an approval, and so do issue and rotate while the two-person rule is off |
| Limit E7-4 to `records:*` keys | Every key outlives the stolen token, and an install key can read tickets once a rule names the app |

## Competitive Gate (ADR-008)

**Result:** N/A. It closes a gap in an existing rule and moves no product axis.
