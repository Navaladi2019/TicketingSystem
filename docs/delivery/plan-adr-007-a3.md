---
type: plan
id: PLAN-007-A3
title: Implementing ADR-007-A3 (staff can no longer create a program's sign-in that reads a customer's tickets)
adr: "[[ADR-007-A3-operators-create-no-ticket-sign-in]] (ACCEPTED 2026-12-27, TICK-1835; PR #1524, `main` at `2b58b279`); RFC-058 §13 lists the files"
issue: TICK-1897
status: APPROVED (2026-12-28, PLAN VERDICT by the Solution Architect on TICK-1897, corrections folded in)
date: 2026-12-28
owner: Technical Lead
---

# PLAN-007-A3: no more ticket sign-ins made by staff

> **Changed on 2026-12-31 by [ADR-007-E4](../adr/ADR-007-E4-agents-before-app-keys.md) ([decision](decisions/2026-12-31-agent-part-before-s40.md)):** S40 waits only for the part of S20 and S91 that the AI agent needs, in the three steps of D-7A3-8. Where this plan says that S40 waits for S20 and S91, read "for these three steps". S34 still waits for all of both.

## Summary

**Decided: two standalone PRs into `main` right after S85, no story. Then S20 and S91, behind the workflow builder and before S40.**

| Order | Work | Issue | What it does | Starts after |
|---|---|---|---|---|
| 1 | P7A3-01 | TICK-1898 | The API and the database refuse these sign-ins; the old ones are retired | S85 (TICK-1661) |
| 1 | P7A3-02 | TICK-1899 | A check for accounts left in Keycloak, our sign-in system, and three runbooks | TICK-1858 (PR #1541) |
| 2 | P7A3-03 | TICK-1900 | Handbook | both |
| 3 | S20, then S91 | TICK-684, TICK-1682 | A customer's program works with tickets again, as an installed app | the builder stories, see D-7A3-2 |
| 4 | P7A3-04, in S92 | TICK-1901 | Design of a flag and a warning on the Apps screens | S91 starts |

**The one risk that matters most: the migration on the full schema.** It was tested only with stand-ins for most tables. It opens the platform log to the role that runs migrations, for its own entries only, and a wrong word in an entry rolls everything back. P7A3-01 tests it on the full schema, before anything else in that PR.

**Until the migration has run on an installation, the risk AR-TICK-1733-01 stays open there.** No production installation exists.

```mermaid
flowchart LR
  S85["S85<br/>secret store"]:::ext --> A1["01<br/>refuse and retire"]
  T["TICK-1858<br/>PR #1541"]:::ext --> A2["02<br/>check, runbooks"]
  A1 --> A3["03<br/>handbook"]
  A2 --> A3
  A1 --> S101["S101<br/>accepted"]:::ext
  A2 --> S101
  A1 --> S95["S95<br/>TICK-1861, 1862"]:::ext
  A1 --> S20
  S81["S81<br/>rules"]:::ext --> S20["S20<br/>app keys"]
  S20 --> S91["S91<br/>apps and tickets"]
  S88["S88<br/>builder"]:::ext --> S91
  A2 --> S91
  S91 --> S40["S40<br/>AI triage"]:::ext
  S91 --> S34["S34<br/>webhooks"]:::ext
  S91 --> S92["S92<br/>Apps screens"]
  D["04<br/>Stitch"] --> S92
  classDef ext fill:#eee,stroke:#999,color:#222,stroke-dasharray: 4 3
```

## Tasks

| Task | Issue | Role | What | Reviewers |
|---|---|---|---|---|
| P7A3-01 | TICK-1898 | `core-dev` | A3-2, A3-3, A3-5, A3-7, all test changes on `main`, S24's kit withdrawn. **One PR** | Security, Postgres specialist, Technical Lead |
| P7A3-02 | TICK-1899 | `core-dev` | `realm-upgrade --check-integration-clients` and `--show-staff-sign-in`; runbooks for retiring accounts, handover and app keys | Security, Technical Lead |
| P7A3-03 | TICK-1900 | Technical Lead | Handbook, risk register | Security |
| P7A3-04 | TICK-1901 | UX Design Lead | Two additions to the Apps screens | Technical Lead, Security |

**Critical path:** S85, 01, 03. **Size, a guess from tasks of similar shape:** 1 to 3 agent runs each for 01 and 02, plus reviews. 01 is the least certain, because it touches about 15 test files. No dates: the start depends on S85. No CPU slot is needed.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-7A3-1** | **01 and 02 are standalone PRs, not a story,** as TICK-1858 was. A customer sees nothing new, and they take none of the three story places. They start beside step 1 of the builder order and delay no builder story. |
| **D-7A3-2** | **S20 starts when S85 and S81 are in `main`. S91 starts when S20 and S88 are.** S20 changes the access code that S89 and S81 change, and S91 the admin screens that S87 and S88 change, so neither can be open beside them. **S40 waits for S91** (changed by D-7A3-8). This replaces D-25-5. Both take one of the three places when one is free, and the file lists are compared again then. |
| **D-7A3-3** | **01 waits for S85** instead of going first. S85 is nearly done, and its branch changes `seed.sql` and the CI-E5 file too. Going first would cost S85 another full CI round. |
| **D-7A3-4** | **The Keycloak check is a PR of its own.** It needs another tool and another prerequisite, and works without 01. Both go out in the same release. |
| **D-7A3-5** | **The flag for keys whose issuer has left is computed in S20's API** (TICK-1686) and shown in S92, because S92 adds no API. |
| **D-7A3-6** | **Every operator operation gets its marker in 01,** where the last secret leaves the operator API. A test that came earlier would fail, and one that came later would leave a gap. |
| **D-7A3-7** | **No grooming meeting** (as D-16A1-10): three reviewers checked the design twice. Fresh readers checked 01 and 02 on 2026-12-28: one blocker (what 01 waits for) and the gaps they found are answered in the texts. The changed tasks of S20, S91, S34 and S40 get that check before their story starts. |

## Three steps before S40 (D-7A3-8, 2026-12-31)

| Step | Tasks | Starts when |
|---|---|---|
| Merge 1 | TICK-1684, then part 1 of TICK-1685: standalone PRs into `main` | TICK-1684 has started. Both reach `main` only after ADR-007-E4 is accepted |
| Model lock | TICK-1980: a standalone PR into `main` | Merge 1 and S37 are in `main` |
| Merge 2 | Part 1 of TICK-1690, 1686, 1692 and 1694, and all of TICK-1691, on `TICK-1682/ai-agent-access` | Merge 1, the model lock, S37, S72 and S88 are in `main` |

Merge 2 ships at least one release after merge 1 and after the model lock; those two may share a release. `nava-db` refuses an upgrade that skips either of them, and once merge 2 is installed nobody rolls back to a version without both. The rest of S20, then of S91, follows after S40 starts and before S34 and S41.

## Handover check (A3-11)

The customer confirms that nobody of ours kept a way in. **No customer goes live with real data before the whole check has passed** (CTO, 2026-12-28).

**It compares every setting of the staff sign-in server, not only its address.** An operator could enter the customer's real login page and put their own server in the token and key fields. Staff would notice nothing, and the operator could then sign in as any of them. The Technical Architect proved it on Keycloak 26.8.1 (TICK-1874, 2026-12-28), and it still worked with the customer's real `issuer` filled in. A3-11's text names only the address, so on this point the check goes further than the ADR (CTO on TICK-1897, reviewed by Security).

**Who and when**

| Question | Answer |
|---|---|
| **When** | 1. When our setup work for a customer ends, **before its first real ticket.** 2. **Customers that are already live: within 10 working days after P7A3-02 (TICK-1899) is installed,** without waiting for S91, because the attack works today. **One that uses SAML: at once** (CTO, 2026-12-28, [ADR-007-E3](../adr/ADR-007-E3-a4-saml-answer-issuer.md)). 3. Apps and keys, the ADR's point 4: within 10 working days after S91 is installed. Only this point waits for S91. 4. The whole check again after any change to the staff sign-in server: a passed check counts only for the settings it compared. |
| **Who asks and compares** | **An operator who did not set the customer up.** The tenant's log names who did. If only one operator is left, the Technical Lead names someone else. |
| **Whom, and how** | The customer's administrator, in writing, through a contact we had before the setup, such as the one in the contract. Never an address taken from the platform. |

**The steps, in this order**

1. **The customer sends its values first, read from its own systems:** the names and addresses of its administrators, its email domains, and the sign-in settings below. For OpenID Connect that is the issuer **and the client id** at least; for SAML, its metadata file, and whether its provider gives the `entityID` in that file to this customer alone. We never send our values first, because the customer might only repeat them.
2. **Remove every administrator who isn't the customer's, and every unused invitation it doesn't know.** An open invitation becomes an administrator at first sign-in, which could be after the list was checked. Everything below comes after this step.
3. **Read what Keycloak has now,** with `realm-upgrade --show-staff-sign-in <tenant id>` (P7A3-02), not what the operator typed at setup.
4. **Compare each setting, character by character:**

   | Type | Must match the customer's own system |
   |---|---|
   | OpenID Connect | `authorizationUrl`, `tokenUrl`, `jwksUrl`, `userInfoUrl`, `logoutUrl`, `metadataDescriptorUrl`, `issuer`, `clientId` |
   | SAML | `idpEntityId`, `entityId`, `singleSignOnServiceUrl`, `singleLogoutServiceUrl`, `metadataDescriptorUrl`, the fingerprint of every `signingCertificate`, `principalType`, `principalAttribute` |
   | Both | the email domains, the first administrator's address, invitations not used yet |

   - **Published settings are read from the issuer the customer sent,** never from the one we stored.
   - **The client id always comes from the customer.** With Google, for example, the issuer and every address are the same for all customers, so only the client id tells them apart.
   - **A matching `issuer` proves nothing.** `tokenUrl`, `jwksUrl` and `userInfoUrl` matter most: each must be exactly what the customer's own issuer publishes.
   - **An empty setting counts as a finding.** It may stay empty only if the customer's own system has no value for it either, and the record says so. A missing `issuer` is never accepted.
   - **For SAML, a missing `idpEntityId` is never accepted either.** It must equal the `entityID` in the metadata file the customer sent. It is the name of the customer's system; `entityId` is our own name. If other customers of the same provider have that `entityID` too, or nobody can say, the customer doesn't go live until Security has recorded what else tells the provider's customers apart. A customer that is already live is suspended until Security has recorded it. It must be something Keycloak checks at every sign-in, and Security records the evidence for it. The customer's or provider's word alone isn't enough. Evidence is, for example, a second account at the same provider that shows a different signing certificate. Setup can't store the setting until TICK-1936 ships, so a person enters it in Keycloak and the whole check is repeated ([ADR-007-E3](../adr/ADR-007-E3-a4-saml-answer-issuer.md)).
5. **The customer confirms the ADR's other points:** every enabled host application and company connection is one it asked for, and, once S91 is installed, every app and live key was made by one of its administrators. All others are switched off or revoked.

**The result**

| Case | What follows |
|---|---|
| **Passed** | Recorded in the form of `docs/operator/customer-handover.md`: who asked, who compared, when, a result for every setting and point, and **the version of the settings.** Until S95 is built that is the fingerprint the tool prints; after that, also the version in `tenant_idp_settings`. |
| **No answer** | The customer doesn't go live. Reminder after 5 working days, a second contact after 10. |
| **No answer from a customer that is already live** | The same reminders. After 15 working days Security records that customer's staff sign-in server as **High**, and it stays High until the check has passed. We ask again every quarter. We don't suspend a customer for not answering. |
| **Something doesn't match** | Security hears the same day. A customer that isn't live stays so; a live one is suspended. The correction is below. |

**Correcting a wrong sign-in server.** None of our services can change it for a live customer, so a person does it in Keycloak:
1. The tenant is suspended first, through the operator API.
2. Someone who holds Keycloak's own administrator sign-in, and who **did not set the customer up,** enters the values the customer sent in the identity provider `idp-<tenant id>`.
3. The same person ends all sessions of that tenant's accounts. Together with Security and the customer, they look for accounts that were created or used through the wrong server.
4. The operator who does the handover check **repeats the whole check** against the new settings. If only one person could do both, the Technical Lead names a second.
5. Only after it has passed is the suspension lifted. Once S95 is built, the new settings are also recorded in `tenant_idp_settings`.

**Rating (Security, 2026-12-28):** the staff sign-in server is **High until the customer has passed the check, then Low.** Low needs all three: every setting compared, against what Keycloak has now, by someone other than the person who did the setup.

**Not in this plan:** the customer withdrawing and repeating approvals of websites and company sign-ins made during setup. Those approvals don't exist until ADR-007-A4 (TICK-1874) is built, and it brings that step.

## Switch-over (upgrade of an installation)

1. **The operator who runs the upgrade lists the accounts first,** with the ADR's query, and attaches the result to the upgrade's issue.
2. **None enabled:** go ahead. We expect this everywhere, because no production installation exists.
3. **One that a real customer has enabled: stop, and tell the CTO,** who then looks again at removing S24 (ADR decision 2). If the removal goes ahead, that operator writes to the customer's administrators **at least 30 days before**, and again 5 working days before. The notice names the account, the date, that its program stops then, that an app replaces it, and whether apps can reach tickets yet (S91).
4. **After the migration,** the same operator tells that customer that it is done, and that we can't show whether the old password was ever misused, because reads weren't logged.
5. **Then** delete the old clients in Keycloak, and run the check until it finds none.

## What counts as a secret field (A3-7)

The test reads every reply of every operator operation: all statuses, headers and nested fields. It fails on:
- a field marked `x-nava-secret`, `writeOnly` or `format: password`, and the headers `Set-Cookie` and `Authorization`;
- a name with one of these **words**: secret, password, passwd, pwd, passphrase, passcode, token, jwt, credential, otp, bearer, cookie, assertion;
- a name with one of these **pairs**: api, app, access, private, signing, encryption, client, support or session + key; magic, invite, invitation, login, signin or reset + link, url or code.

**Two exceptions,** each with its reason in the test: `client_secret_ref` (the name of a file) and `token` in an error entry (the name of a design colour). Tried with a script on today's 17 operations (2026-12-28), the list finds only those two, and `client_secret` and `secret_note` of the old registration, which 01 removes. **What it can't find:** a secret under a harmless name. That stays with the security review of each operator route.

## Confirmed

| # | Question | Who | Answer |
|---|---|---|---|
| **C1** | A3-6 names two open routes. A third repeats the second finding: `PUT /operator/external-connections/{id}` can change the sign-in server until someone has signed in through it, and switch on `admits_new_people`. Mark it `open:TICK-1874` too? | Solution Architect | **Confirmed on 2026-12-28.** RFC-061 (TICK-1874) covers it with the `POST`. ADR-007-A4 corrects A3-6's count of two; until then CI-N6 lists three open routes |
| **C2** | `branching-strategy.md` lets a story change an existing row of `seed.sql` only after a CTO ruling. 01 changes one word: `host-b-only` from `integration` to `browser`. S80 (TICK-1569) is paused with its own additions to that file | CTO | **Allowed on 2026-12-28.** In a merge conflict on that row, `browser` wins. **Limits:** one word in one row; a merge keeps both sides' additions to every other row; `policy.go` and `registry.go` aren't covered; in CI-E5 only the registry kind in `seedIntegrationActor` changes, and no assertion. S85 merges first. S80 takes `main` in before it resumes |

## Contracts between the tasks

1. **Retired rows** (01 writes; 02's runbook, S95's drift check read): `embedding_client_registry.state = 'retired'`, and a log entry with `actor_system = 'migration:adr-007-a3'`, `action = 'state_change'`.
2. **`x-nava-operator-credential`** (01 builds; every later operator operation carries it; S100 and S101 use `approved`; TICK-1874 removes the `open` ones).
3. **`issuer_is_admin`, `has_key_of_former_admin`** (S20 builds, S92 shows).
4. **`--check-integration-clients`** (02 builds; S95's `check-drift` takes over).
5. **`--show-staff-sign-in`** (02 builds; the handover check uses it). Its fingerprint is computed as TICK-1863 describes for `check-drift`, so results stay comparable.

## Files, and who else changes them

| Files | Task | Also |
|---|---|---|
| `internal/server/operator_embedding.go`, `operator_integration.go` | 01 | S95, later |
| `internal/identity/keycloak/integrationclient.go`, `internal/identitystack`, `internal/groupsync` tests | 01 | S95, S104, S20, later |
| `api/paths/operator.yaml` and generated files; one migration | 01 | shared as `branching-strategy.md` allows |
| `internal/tenancy/isolation`: `seed.sql`, the CI-E5 file | 01 | S85 (before), S80 (C2) |
| `make/bruno.mk`, the acceptance guide | 01 | S36's kit: another target; the guide is regenerated |
| `tools/realm-upgrade` | 02 | TICK-1858 (before), S95, S104, S20 |

01 and S36, the only story open beside it, change no common hand-written code.

## Changes to issues that existed already

| Issues | Change |
|---|---|
| TICK-1861, TICK-1862 (S95) | The two integration calls and the alert are out; both also wait for 01 |
| TICK-1863, 1865, 1731 (S95) | The drift check takes over from 02; R1 is gone |
| TICK-684, 1684, 1686 (S20) | Place in the order; CI-N7; the issuer flag; E7-4 without `integration` |
| TICK-1682, 1693 (S91) | Place in the order; the runbook rule before acceptance; an app joins CI-E5 |
| TICK-1683, 1697 (S92) | Flag and warning, CI-N10, two acceptance points |
| TICK-1313, 1317, 1318, 1319, 1321, 1322 (S34) | An address acts as an installed app; CI-N8; waits for S20 and S91 |
| TICK-1333, 1360 to 1363 (S40) | An agent is an installed app without a key; CI-N9; waits for S20 and S91 |
| TICK-1774, 1788 (S101) | Names 01 and 02 as conditions; CI-N4 in the kit |
| TICK-1814 (go-live gate) | Migration, Keycloak check, and a passed handover check for each customer before it goes live |

## The cut

| Left out | Trigger to revisit | Owner |
|---|---|---|
| The three open routes (R3; C1) | TICK-1874, built before S101 is accepted | Architecture squad |
| How an installation is marked as an AI agent | **Settled 2026-12-31:** the columns `kind` and `agent_key` of `app_installation`, in TICK-1684 | Technical Lead |
| A screen that shows the customer its stored sign-in settings, and repeating the approvals made during setup | TICK-1874 (ADR-007-A4) | Solution Architect |

**Said out loud:** from 01 until S91, no customer's program can sign in to work with tickets, and S40 and S34 now wait for two more stories. **No isolation work is cut:** the refusal, the database check, the migration and CI-E5 are all in 01.

## Where each acceptance test is

| Test | Task |
|---|---|
| CI-N1, N2, N5, N6 | 01 |
| CI-N3 | 01 (database, group sync), 02 (Keycloak) |
| CI-N4 | 01; again in S101's kit (TICK-1788) |
| CI-N7 | S20 (TICK-1684) |
| CI-N8 | S34 (TICK-1318, 1319, 1321) |
| CI-N9 | S40 (TICK-1361, 1363) |
| CI-N10 | S20 (TICK-1686, API), S92 (TICK-1697, screen) |

## Invariants check (ADR-001)

| # | Where it is enforced |
|---|---|
| I1 tenants apart | 01: CI-E5 keeps running with all five tests |
| I2 tenant from a verified source | 01: one source of tokens fewer |
| I3 least privilege | 01: the check binds every database role; the marker test guards later routes |
| I4 a write commits with its log entry | 01: each retirement and its entry commit together |
| I5, I8 | 01: a retired account gets the existing 403 and 404; a documented 422 |
| I6, I7, I9 | Not touched. The refusal writes nothing, so a repeat can't write twice |
