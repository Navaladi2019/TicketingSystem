---
type: adr-erratum
id: ADR-016-E1
title: "Erratum E1 to ADR-016 (corrects amendment A1): the upgrade deletes the retired Keycloak account nava-platform, and five open points get their answers"
status: PROPOSED
date: 2026-12-27
issue: TICK-1869
rfc: "none (corrects docs/adr/ADR-016/A1/upgrade-and-takeover-runbook.md)"
supersedes: none
amends: "[[ADR-016-A1-operator-service-least-access]] A1-6, A1-7, A1-9, \"Consequences\", \"Risks and residuals\", CI-A8, CI-A10, and its runbook; [[ADR-022-tenant-offboarding]] D11"
source: "Plan check of PLAN-016-A1 (TICK-1857), 2026-12-27"
evidence: "docs/adr/ADR-016/E1/spikes/ (Keycloak 26.8.1)"
---

# ADR-016 erratum E1: the upgrade deletes the retired account

**Status: PROPOSED.** The Technical Architect reviews all points; the Security & Multi-Tenancy Reviewer reviews E1-1, E1-2 and E1-6. Nothing is built yet.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1 to I9: none changes.

**What changes:** upgrading an existing installation gets one more step. An old account in our sign-in system, which we already switch off, is now also deleted. Five questions that came up while planning the work get their answers here.
**Why:** the upgrade ends with a check that names every account that shouldn't be there. The switched-off account is one of those, so the check would fail on every upgrade, and the upgrade could never finish.
**What you'll see when it's done:** the last check of an upgrade passes and names nothing. Without the new step it names the old account five times.

**Codes used below:**
- **Keycloak** = our sign-in system. **Realm** = a separate set of accounts in it: `nava` for customers, `nava-operators` for our staff, `master` for Keycloak's own administrator. **Client** = a program's entry in Keycloak; its **service account** is the user it signs in as, and holds its rights. **Realm file** = the settings we ship for a realm.
- **`nava-platform`** = the client that is retired. **`nava-onboard`** = the service our staff use. **`nava-directory`** = the new program that alone keeps a Keycloak secret, that of the client `nava-onboarding`. **`nava-web`** = our web page's client. **Host application** = a customer's web page that shows our widget.
- **Runbook** = [the upgrade guide](ADR-016/A1/upgrade-and-takeover-runbook.md); steps 0 to 9 are its steps. **`realm-upgrade`** = the tool that changes an existing realm. **Drift check** = the command that compares Keycloak with what we shipped and recorded. **Expected-items file** = a reviewed file of the installation that lists deliberate exceptions for that check. **Registry** = our table of registered customer programs, `embedding_client_registry`.
- **`reconcile-auditors`** = the job that gives older tenants their auditors group. **`nava-offboard delete`** = the job that deletes a tenant that has left ([ADR-022](ADR-022-tenant-offboarding.md)). **Tenant** = one customer. **Operator host** = the machine our team runs such commands on.
- **A1-*n***, **CI-A*n***, **R6** = decisions, tests and a residual risk of [ADR-016-A1](ADR-016-A1-operator-service-least-access.md). **E1-*n*** = the points below. **D11** = ADR-022's rule for Keycloak. **2a to 2g** = the steps of [ADR-018](ADR-018-abandon-failed-onboarding.md) that remove a tenant from Keycloak. **AR-…** = rows in the [accepted risks register](../security/accepted-risks.md). **S64**, **S95** = the stories that build the delete job (TICK-1610) and ADR-016-A1 (TICK-1731).

## The error

Step 5 disables `nava-platform`, and nothing deletes it. The realm file no longer names it. The drift check reports any client in neither the realm file nor the registry, and any holder of an admin right that the realm file doesn't give. A disabled `nava-platform` is both: one finding for the client and four for its rights (`manage-users`, `view-users`, `query-users`, `query-groups`). So steps 7 and 8 fail on every upgraded installation. The first tests missed it, because their script listed the account as expected.

## Decision

| # | Corrects | Rule |
|---|---|---|
| **E1-1 · delete it** | A1-6, A1-9, runbook step 6 | **Step 6, part 1 ends with `realm-upgrade --delete-platform-client`,** before the 5-minute wait. It deletes the client `nava-platform` in the realm `nava`. While the client is enabled, it refuses and changes nothing, because step 5 hasn't run. If the client is gone, it changes nothing and succeeds. |
| **E1-2 · `reconcile-auditors`** | A1-7 | It uses **Keycloak's administrator, typed in** by the person who runs it. It works on live tenants, where `nava-directory` refuses to create a group (A1-5), and that limit stays. Points 1 and 5 below apply to it too. |
| **E1-3 · our own addresses** | Runbook, "Expected-items file" | The file also lists the redirect addresses and web origins **of our own clients**. The production realm file ships `nava-web` with both lists empty, and each installation adds its own, so the check would always report them. An address that isn't listed is a finding. |
| **E1-4 · one realm** | A1-9 | **The drift check covers only the realm `nava`.** The old service's two accounts have no right in `nava-operators` (tested: `TestNavaServiceAccountsCannotReachTheOperatorsRealm`). A change made there by other means isn't found; that is added to R6. |
| **E1-5 · the rating** | "Risks and residuals" | AR-TICK-1479-01 and AR-030 are rated **for each installation**: High for the first and today's Medium text for the second until step 8 has passed there, then the new texts. **A new installation** has no step 8; for it, its first passed drift check counts. |
| **E1-6 · the delete job** | ADR-022 D11, A1 "Consequences" | `nava-offboard delete` uses **Keycloak's administrator, typed in on the operator host**. No new account, and no stored secret. Details below. |

### E1-1: why in step 6, and what if it stops

- **Step 5 still only disables.** Until step 6 starts, enabling the client brings it back with its four rights (tested), so going back to the old release stays possible. After the deletion, it would have to be created again from the old release's realm file.
- **The service account goes with the client** (tested): the account, its rights, and its tokens. A client created later under the same name gets a new account with no admin right.
- **Afterwards a `nava-platform` in this realm is a finding,** even if it is disabled.

### E1-6: how the delete job signs in

1. It asks for the password once, on the terminal, and keeps it in memory only. It never takes it from an argument, a setting or a file, and never logs it.
2. **It signs in before its first delete.** A wrong password stops it with nothing deleted.
3. It forgets that sign-in. Ending the workflow runs comes next and has no time limit.
4. **It signs in again when its Keycloak step starts,** and forgets the password when that step has succeeded. If this sign-in fails, the job stops. The person runs it again, and it resumes.
5. **It renews its token during the step.** The administrator's token lasts 60 seconds. In our first test the calls took longer, and every later call got 401; with renewal, all 32 calls worked.
6. It calls only what steps 2a to 2g and D11 need, in the realm `nava`, over the connection that [ADR-027](ADR-027-encrypted-connections-and-outage-alert.md) requires.

A finished delete that is run again only prints its report, and asks for nothing.

## Tests

| Test | Change |
|---|---|
| **CI-A8** (whole upgrade) | After step 5 the client is disabled and still there. After step 6, part 1, the client and `service-account-nava-platform` are gone. Step 8 passes |
| **CI-A10** (drift check) | A disabled `nava-platform` is named. An address of `nava-web` that isn't in the expected-items file is named; a listed one isn't |
| **CI-A12** (new, S95) | `--delete-platform-client`: refused while enabled, and nothing changed; a second run changes nothing |
| **CI-A13** (new, S95) | `reconcile-auditors` gives a live tenant its group with a typed-in password, and with a wrong one changes nothing. It never reads the `nava-onboarding` secret |
| **CI-A14** (new, S64) | Wrong password: nothing deleted in the database, the workflow engine or Keycloak. The second sign-in fails: the job stops, and a new run finishes. A Keycloak step longer than 60 seconds finishes. The password isn't in the log, the arguments or the report |

No API operation is added or changed, so there are no API scenarios.

## Risk accepted

**E1-R1 (AR-TICK-1869-01), Medium. Owner: Security & Multi-Tenancy Reviewer.** While the delete job or `reconcile-auditors` runs, the operator host holds a password that can change everything in Keycloak, for every tenant and for our staff. That is more than either job needs, and a fault in the job isn't held back by Keycloak. Keycloak's own log names only "admin", not the person. `realm-upgrade` and the drift check already use the same password on the same machine, so no new place holds it. **Revisit** before either job runs without a person, or when Keycloak gains rights for a single tenant.

**R6 (AR-TICK-1733-04) grows:** the drift check doesn't see changes in the realm `nava-operators`.

## Rejected options

| Option | Why |
|---|---|
| Delete `nava-platform` in step 5 | Going back to the old release would then need the client created again, at a point where the runbook still promises a way back |
| Delete it after the 5-minute wait | It works too. Doing it first leaves nothing old in place when the wait starts |
| Keep it, and list it as expected | An account with `manage-users` would stay for good, one switch away from working, and the check would say nothing when somebody switches it on |
| Let the drift check ignore disabled clients | An attacker could hide a client by disabling it, and enable it after the check |
| For the delete job: a Keycloak account of its own | It needs `manage-users` and the right to change company logins, each enough to forge a sign-in for any tenant. That secret would exist all the time, for a job that runs rarely |
| For the delete job: go through `nava-directory` | That program would have to accept tenants that are leaving and delete their users, in a service that is always on |
| For the delete job: a copy of the `nava-onboarding` secret | A1-4 leaves it in one place |

**Dissent:** none so far.

## Competitive Gate (ADR-008)

**Result:** N/A. It corrects an upgrade step and names credentials. No limit or feature that a tenant is sold changes.
