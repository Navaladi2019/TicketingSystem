---
type: adr-erratum
id: ADR-012-E1
title: "Erratum E1 to ADR-012-A1: the person who files an access change request must be a human user, and a missing email refuses the approval"
status: ACCEPTED
date: 2026-12-17
accepted: 2026-12-17 (Solution Architect verdict, TICK-1420, PR #1344)
issue: TICK-1420
rfc: "none (found in the Security review of PR #1307)"
supersedes: none
amends: "[[ADR-012-A1-ai-drafted-access-two-person]] A1-8, A1-12 and the API scenarios for filing and approving"
evidence: "Commit 5f4f0c664 on branch TICK-1420/security-tests: TestIntegrationRequesterIsNotASecondPerson and TestMissingEmailIsNotSeparate, both fail on 728695dab. docs/adr/ADR-012/E1/critique/technical-architect-round1.md: both rules built in a throwaway copy and tested on PostgreSQL 16.10"
deciders: "Quality, Testing & CI Advisor (asked about the missing email); Security & Multi-Tenancy Reviewer (found the integration gap, proposed both rules); Solution Architect (author; verdict); Technical Architect (APPROVE, two edits included); CTO (no tie-break needed)"
---

# ADR-012 erratum E1: an integration, or an account with no email, can't complete the two-person rule

**Status: ACCEPTED, 2026-12-17** by the Solution Architect, after the Technical Architect approved and the comprehension check.

**What changes:** a change that gives someone more access needs two admins. An integration account (a program's login) no longer counts as one of them, and neither does an account with no email address when the two are compared.
**Why:** without this, one person could play both parts: file the change with a program's login or a second account that has no email, then approve it as themselves.
**What you'll see when it's done:** an integration that files a change request gets a refusal. An admin with no email address cannot approve a request, or have their own approved, until an administrator of the sign-in system sets the address.

**Codes used below:** **[A1](ADR-012-A1-ai-drafted-access-two-person.md)** = the amendment that created the two-person rule. Its **A1-8** lists the checks on an approval, and its **A1-12** is the setting that turns the rule on or off. **Requester** = who files the request. **Approver** = who approves it. **`principals`** = the table of accounts, where `kind` is `user` or `integration`. **Group sync** = the job that copies accounts from Keycloak, our sign-in service. **R1** = A1's accepted risk that one person may own two admin accounts. **Widening** = giving someone access they did not have. **`acl` request** = a request to widen one ticket type's access rules; **`setting` request** = a request to turn the two-person rule off. **Version** = one published set of access rules. **`added_at`** = when an account joined the admins group. **`CreateChangeRequest`** = the Go function that files a request. **Operator override** = our own staff turning the rule off for a customer with one human admin. **TICK-1420** = the task that builds the rule (PR #1307), and **TICK-1422** = the task that adds its API routes. **ADR-001 I1–I9** = the nine platform rules.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9: none changes. No tenant can reach another through either gap.

## What was wrong

A1-8 requires the approver to be a `user` and compares the two accounts' emails and linked logins (the outside sign-in accounts, such as a company login, that Keycloak has tied to each one; the same one on both is a match). It does not say what the requester must be, or what a missing email means. Group sync stores an integration with no linked logins and normally no email, so nothing matched and the two accounts passed as separate.

Neither gap could be used: the routes that file and approve requests arrive with TICK-1422.

## Decision

| # | Decision |
|---|---|
| **E1-1 · the requester is a person** | `CreateChangeRequest` refuses a requester whose `principals.kind` is not `user`, for `acl` and `setting` requests alike, and writes nothing. The error is `ErrRequesterNotUser`, and the API answers `403 requester_not_user`. The approval checks it again and answers the existing `403 approver_not_separate`. |
| **E1-2 · missing email** | If either account's email is missing or blank, the approval is refused with `403 approver_not_separate`. This is the rule A1-8 already has for a missing `added_at`: what cannot be shown to be separate is not separate. |
| **E1-3 · when it is read** | Emails are read when the request is approved, not when it is filed. After an admin's address is set and group sync has run (by itself, every 5 minutes by default), a request that is still pending can be approved without filing it again. |

An integration may still reject a request if it is an admin, because a rejection never widens access.

## Tests

| Test | Must show |
|---|---|
| `TestIntegrationRequesterIsNotASecondPerson` | An integration's `acl` and `setting` requests publish nothing and leave the rule on. Filing returns `ErrRequesterNotUser` |
| The same, for a stored request | A request row whose requester is an integration is refused at approval |
| `TestMissingEmailIsNotSeparate` | Both missing, either one missing, and both blank: `ErrApproverNotSeparate`, and no version is written |
| A request that waits for an address (E1-3) | Approval is refused while the approver's email is missing. After the email is set, the same request is approved and one version is written |
| TICK-1422, over HTTP | Filing as an integration gives `403 requester_not_user`. Approving with a missing email gives `403 approver_not_separate` |

## Residual

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **E1-R1** | A tenant with two admins, one without an email, cannot approve widening changes until that address is set in Keycloak. The operator override does not help, because it needs exactly one human admin. Low: users cannot clear their own address in our realm | Solution Architect | A customer whose directory has no email addresses |

R1 is unchanged: two accounts with different emails, owned by one person, still pass. The same holds for a service account created by hand in Keycloak and not registered as an integration: group sync records it as a `user`, so only the email and login checks apply to it.

## Rejected options

| Option | Why |
|---|---|
| Only E1-2 | An integration account can be given an email, and would pass again |
| Check the requester only at approval | The request could never be approved, so it would wait until it expires (7 days by default) for nothing |
| Refuse to file when the requester has no email | It would not remove the check at approval, and the address may be set while the request waits |
| Compare names when the email is missing | Names are not unique and are easy to change |

## Competitive Gate (ADR-008)

**Result:** N/A. It closes a gap in a rule that is not yet released, and moves no product axis.
