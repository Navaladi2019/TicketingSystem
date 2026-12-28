---
type: adr-erratum
id: ADR-016-E1
title: "Erratum E1 to ADR-016 (corrects amendment A1): the upgrade deletes the retired Keycloak account nava-platform, and five open points get their answers"
status: ACCEPTED
date: 2026-12-27
accepted: 2026-12-27 (Solution Architect verdict, TICK-1869)
issue: TICK-1869
rfc: "none (corrects docs/adr/ADR-016/A1/upgrade-and-takeover-runbook.md)"
supersedes: none
amends: "[[ADR-016-A1-operator-service-least-access]] A1-6, A1-7, A1-9, \"Consequences\", \"Risks and residuals\", CI-A8, CI-A10, and its runbook; [[ADR-022-tenant-offboarding]] D11"
source: "Plan check of PLAN-016-A1 (TICK-1857), 2026-12-27"
evidence: "docs/adr/ADR-016/E1/spikes/ (Keycloak 26.8.1)"
---

# ADR-016 erratum E1: the upgrade deletes the retired account

**Status: ACCEPTED, 2026-12-27**, by the Solution Architect, after the comprehension check. The Technical Architect approved. The Security & Multi-Tenancy Reviewer approved on condition that two texts go in; they are in. No tie-break was needed. Nothing is built yet.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1 to I9: none changes.

**What changes:** upgrading an existing installation gets one more step. The upgrade guide already switches off an old account in our sign-in system; now it also deletes it. The guide is written, but nothing in it is built yet. Five questions that came up while planning the work get their answers here.
**Why:** the upgrade ends with a check that names every account that shouldn't be there. The switched-off account is one of those, so the check would fail on every upgrade, and no upgrade could finish.
**What you'll see when it's done:** the last check of an upgrade passes and names nothing. Without the new step it names the old account five times.

**Codes used below:**
- **Keycloak** = our sign-in system. **Realm** = a separate set of accounts in it: `nava` for customers, `nava-operators` for our staff, `master` for Keycloak's own administrator. **Client** = a program's entry in Keycloak; its **service account** is the user it signs in as, and holds its rights. **Realm file** = the settings we ship for a realm.
- **`nava-platform`** = the client that is retired. **`nava-onboard`** = the service our staff use. **`nava-directory`** = the new program that alone keeps a Keycloak secret, that of the client `nava-onboarding`, with which it sets up new customers. Today `nava-onboard` signs in as both clients. **`nava-web`** = our web page's client.
- **Runbook** = [the upgrade guide](ADR-016/A1/upgrade-and-takeover-runbook.md); steps 0 to 9 are its steps. **`realm-upgrade`** = the tool that changes an existing realm. **Drift check** = the command that compares Keycloak with what we shipped and recorded. **Expected-items file** = a reviewed file of the installation that lists deliberate exceptions for that check. **Registry** = our table of registered customer programs, `embedding_client_registry`.
- **`reconcile-auditors`** = the job that gives older tenants their auditors group, the people who may read the audit log. **`nava-offboard delete`** = the job that deletes a tenant that has left ([ADR-022](ADR-022-tenant-offboarding.md)). **Tenant** = one customer. **Operator host** = the machine our team runs such commands on.
- **A1-*n***, **CI-A*n***, **R6** = decisions, tests and a residual risk of [ADR-016-A1](ADR-016-A1-operator-service-least-access.md). **E1-*n*** = the points below. **D11** = ADR-022's rule for which organization and accounts of a tenant the delete job removes from Keycloak. **Workflow runs** = automations of the tenant that are still running; the job ends them before it deletes data. **2a to 2g** = the steps of [ADR-018](ADR-018-abandon-failed-onboarding.md) that remove a tenant from Keycloak. **AR-…** = rows in the [accepted risks register](../security/accepted-risks.md). **S64**, **S95** = the stories that build the delete job (TICK-1610) and ADR-016-A1 (TICK-1731).

## The error

Step 5 disables `nava-platform`, and nothing deletes it. The realm file no longer names it. The drift check reports any client in neither the realm file nor the registry, and any holder of an admin right that the realm file doesn't give. A disabled `nava-platform` is both: one finding for the client and four for its rights (`manage-users`, `view-users`, `query-users`, `query-groups`). So steps 7 and 8, which run the check, would fail on every upgraded installation. No installation has been upgraded yet. The first tests missed it, because their script listed the account as expected.

## Decision

| # | Corrects | Rule |
|---|---|---|
| **E1-1 · delete it** | A1-6, A1-9, runbook step 6 | **Step 6, part 1 ends with `realm-upgrade --delete-platform-client`,** before the 5-minute wait. It deletes the client `nava-platform` in the realm `nava`. While the client is enabled, it refuses and changes nothing, because step 5 hasn't run. If the client is gone, it changes nothing and succeeds. |
| **E1-2 · `reconcile-auditors`** | A1-7 | It uses **Keycloak's administrator, typed in** by the person who runs it. It works on live tenants, where `nava-directory` refuses to create a group (A1-5), and that limit stays. It signs in once and reads one user before its first change. If a renewal is refused, it stops, and the person runs it again; an existing group is left as it is. Points 1 and 5 below apply otherwise, and it ends its session afterwards. **It calls only what creating the group needs, in the realm `nava`, over the connection that [ADR-027](ADR-027-encrypted-connections-and-outage-alert.md) requires.** |
| **E1-3 · our own addresses** | Runbook, "Expected-items file" | The file also lists the redirect addresses and web origins **of our own clients**. The production realm file ships `nava-web` with both lists empty, and each installation adds its own, so the check would always report them. An address that isn't listed is a finding. |
| **E1-4 · one realm** | A1-9 | **The drift check covers only the realm `nava`.** The two accounts that `nava-onboard` uses today (`nava-platform`, `nava-onboarding`) have no right in `nava-operators` (tested: `TestNavaServiceAccountsCannotReachTheOperatorsRealm`). A change made there with Keycloak's administrator or by a staff-realm administrator isn't found; that is added to R6. |
| **E1-5 · the rating** | "Risks and residuals" | Two risks are rated **for each installation**: a takeover of `nava-onboard` (AR-TICK-1479-01, High today) and a stolen secret of our Keycloak accounts (AR-030, Medium today). They keep today's rating and text until step 8 has passed there. Then the texts in ADR-016-A1 apply, both Medium. **A new installation** has no step 8; for it, its first passed drift check counts. |
| **E1-6 · the delete job** | ADR-022 D11, A1 "Consequences" | `nava-offboard delete` uses **Keycloak's administrator, typed in on the operator host**. No new account, and no stored secret. Details below. |

### E1-1: why in step 6, and what if it stops

- **Step 5 still only disables.** Until step 6 starts, enabling the client brings it back with its four rights (tested), so going back to the old release stays possible. **After the deletion there is no way back to the old release;** if a later step fails, repair the cause and repeat that step; every step can be repeated. The realm file can't bring the account back, because an existing realm doesn't change on import and a client created again has no rights. Don't restore a backup: it would bring back the secrets and passwords that step 6 has just replaced.
- **The service account goes with the client** (tested): the account, its rights, and its tokens. A client created later under the same name gets a new account with no admin right.
- **Afterwards a `nava-platform` in this realm is a finding,** even if it is disabled.

### E1-6: how the delete job signs in

1. **It asks on the terminal** for the user name (`admin` is only the default), the password, and a one-time code, which stays empty if the account has none. It has to ask for the code, because Keycloak gives the same answer to a missing code as to a wrong password (tested). It takes the password and code from no argument, setting or file, keeps them in memory only, and never logs them.
2. **It signs in before its first delete,** and reads one user of the realm `nava`. A wrong password, or an account without rights there, stops it with nothing deleted. An account that may only read passes this and is stopped at the first change of the Keycloak step.
3. It ends that session. Ending the workflow runs comes next and has no time limit, and the job keeps the password in memory for all of it.
4. **It signs in again when its Keycloak step starts,** with the same read before the first change. If the person gave a code in point 1, it asks for a new one, because Keycloak accepts a code only once (tested), and stops if nobody answers within 10 minutes. When the step has succeeded, or the job stops, it ends the Keycloak session with `logout` and forgets the password. After that its tokens are refused (tested).
5. **It renews its token during the step,** when less than half of the token's lifetime is left, and once after a 401. The administrator's token lasts 60 seconds. In our first test the calls took longer, and every later call got 401; with renewal, all 32 calls worked. If the renewal is refused, it signs in once more, as in point 4. If that fails too, it stops.
6. **Repeating is safe.** A delete that finds nothing counts as done, but only if the "not found" is Keycloak's own; **any other 404 stops the job** (ADR-018, 2g). `internal/identity/keycloak/removetenant.go` already tells the two apart for a cancelled setup. A search that finds nothing goes on as ADR-018 says. After any stop the person runs the job again. It goes through its steps from the start, and what is already deleted counts as done.
7. It calls only what steps 2a to 2g and D11 need, in the realm `nava`, over the connection that [ADR-027](ADR-027-encrypted-connections-and-outage-alert.md) requires.

A finished delete that is run again only prints its report, and asks for nothing. **The drift check asks for the same three things** as point 1. `realm-upgrade` reads the user name and password from its environment and can't send a one-time code yet. S95 adds that together with the options of steps 2 to 6, so it is there before the new command is needed.

## Tests

| Test | Change |
|---|---|
| **CI-A8** (whole upgrade) | After step 5 the client is disabled and still there. After step 6, part 1, the client and `service-account-nava-platform` are gone. Step 8 passes |
| **CI-A10** (drift check) | A disabled `nava-platform` is named. An address of `nava-web` that isn't in the expected-items file is named; a listed one isn't. The web origin `+` is compared as that text, not as the addresses it stands for |
| **CI-A12** (new, S95) | `--delete-platform-client`: refused while enabled, and nothing changed; a second run changes nothing. A client whose name only starts with `nava-platform` stays |
| **CI-A13** (new, S95) | `reconcile-auditors` gives a live tenant its group with a typed-in password, and with a wrong one, or an account without rights in `nava`, changes nothing. It never reads the `nava-onboarding` secret. Tenant B's organization, IdP, groups and users, and the realm `nava-operators`, are the same before and after. It refuses an `http` Keycloak address, apart from the exemption in ADR-027 D4. |
| **CI-A14** (new, S64) | Wrong password, or an account without rights in `nava`: nothing deleted in the database, the workflow engine or Keycloak. The second sign-in fails: the job stops, and a new run finishes. A Keycloak step longer than 60 seconds finishes. A renewal is refused in the middle of the step: the job signs in again and finishes. An account with a one-time code: the job asks for a new code at the second sign-in. Afterwards the job's session is gone. A 404 that isn't Keycloak's own stops the job. Tenant B's organization, IdP, groups and users, and the realm `nava-operators`, are the same before and after. It refuses an `http` Keycloak address, apart from the exemption in ADR-027 D4. The password isn't in the log, the arguments or the report |

No API operation is added or changed, so there are no API scenarios.

## Risk accepted

**E1-R1 (AR-TICK-1869-01), Medium. Owner: Security & Multi-Tenancy Reviewer.** While the delete job or `reconcile-auditors` runs, the operator host holds a password that can change everything in Keycloak, for every tenant and for our staff. **The delete job holds it for as long as ending the workflow runs takes, which has no limit.** That is more than either job needs, and a fault in the job isn't held back by Keycloak. If people share the account `admin`, Keycloak's log doesn't show which person it was. `realm-upgrade` and the drift check already use the same password on the same machine, so no new place holds it. **Revisit** before either job runs without a person, or when Keycloak gains rights for a single tenant.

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

**Dissent:** none. One proposed line was changed after a test: the job can't wait for Keycloak to ask for a one-time code, because Keycloak doesn't.

## Competitive Gate (ADR-008)

**Result:** N/A. It corrects an upgrade step and names credentials. No limit or feature that a tenant is sold changes.
