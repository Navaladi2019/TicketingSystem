---
type: rfc
id: RFC-058
title: "Staff can no longer set up a sign-in that reads a customer's tickets"
status: REVISED (rev 1, after critique round 1)
date: 2026-12-27
issue: TICK-1835
author: Solution Architect
would_become: "ADR-007-A3 (amends ADR-007 D4, D13, RR2; ADR-011 D5; ADR-012 D9; ADR-016-A1 A1-8 and its table of nava-directory calls; ADR-025 D3)"
---

# RFC-058: Staff can no longer set up a sign-in that reads a customer's tickets

> **The project description defines no invariants**, so that check is **incomplete**. Checked against ADR-001 I1 to I9 instead (section 8).
> **Number:** RFC-056 is used twice and RFC-057 is named for backups (TICK-1732), so I assumed 058.

**What changes:** our staff can no longer create a program's sign-in for a customer. A customer connects its own software by installing an "app" and creating the app's key itself. The sign-ins our staff created earlier stop working. **This removes something we shipped:** today a customer's own server can sign in and work with tickets (story S24). It can again when S91 ships.
**Why:** whoever creates such a sign-in sees its password. Once the customer switches it on, that person can read the customer's tickets without approval, end time or log.
**What you'll see when it's done:** a staff member who tries to create one is refused. A password from an old one is refused too, even if the customer had switched it on.

**Codes used below**
- **Tenant** = one customer. **Operator** = one of our staff. **Integration account** = a program's sign-in that an operator registers for one tenant (`kind: integration`, ADR-007 D4). **Secret** = its password.
- **App** = a program that a tenant's administrator installs, with its own account and **key** (ADR-025, accepted, not built). **S20** (TICK-684) builds app keys, **S91** (TICK-1682) lets apps reach tickets, **S92** (TICK-1683) adds the screens. All are in `backlog`.
- **`nava-core`** = the API customers use. **`nava-onboard`** = the service operators use; **`nava_onboard`** = its database role. **`nava-directory`** = the planned program that alone holds the Keycloak secret (ADR-016-A1). **S95** (TICK-1731) builds it.
- **Keycloak** = our sign-in system. **Registry** = table `embedding_client_registry`, one row per registered client. **Enable** = the administrator's row in `embedding_client`. **Client gate** = the check of both on every request (`internal/platform/clientgate`). **Group sync** = the job that copies accounts from Keycloak.
- **Two-person rule** = a second administrator must agree to wider access. **S24** (TICK-804, accepted) = the story that shipped integration accounts. **S34** (TICK-1313) = incoming webhooks (ADR-011). **S40** (TICK-1333) = the first AI agent on a ticket (ADR-012). **TICK-1874** = the separate design work on sign-in addresses that our staff set up. **S101** (TICK-1774) = staff access with a read log (ADR-029).

## 1. Summary

- **Recommendation: end integration accounts and use installed apps instead.** ADR-025 already gives a tenant what the reviewer asked for: the administrator creates the key, sees what it may do, and a second administrator agrees before it reaches tickets. No operator is involved.
- **The database enforces the end of it.** After the migration, no role can add or reactivate an integration row.
- **Existing accounts are all retired in that migration,** enabled or not. An operator may have kept any of those secrets, and nothing we store can show otherwise.
- **Main cost: S24 is withdrawn.** From this change until S91 ships, no program can read or write tickets with a sign-in of its own. ADR-016-A1 says no production installation exists yet. The CTO has asked the owner whether anyone uses S24 or was promised it.
- **AI agents and webhooks move to installed apps too** (D9, D10), because both were designed on integration accounts. **S40 then waits for S20 and S91.**
- **Two related gaps stay open** and belong to TICK-1874 (D7). This proposal doesn't close them.
- **The amendment is to ADR-007.** ADR-029's decisions stay as they are; it gets a pointer and one test.

## 2. What happens today

Read in the code on `main` (`e80e9975c`). I ran no tests. Security's test on TICK-1733 shows that an enabled account in the admins group reads admins-only tickets and fields.

| Fact | Where |
|---|---|
| The operator's 201 carries `client_secret` | `internal/server/operator_integration.go`, `registerIntegrationClient` |
| The operator chooses the groups, the admins group included | Same function: it checks only that each path belongs to the tenant |
| Enabling shows neither the groups nor who registered the account | `api/paths/embedding-clients.yaml`, `putEmbeddingClient` |
| Only staff can replace the secret, by hand in Keycloak, and they see the new one | Handbook, `operations/host-backends.md` section 3 |
| `retired` stops an account on its next request, even if the tenant enabled it | `clientgate.go`: it needs `RegistryState` = `active`, with no cache |
| No route retires an account, and `nava_onboard` has no UPDATE on the registry | `db/grants.yaml` |

## 3. Decisions

| # | Decision | What it prevents |
|---|---|---|
| **D1 · who creates the secret** | A tenant's program signs in only as an **installed app** (ADR-025). The tenant's administrator creates the key in our own console, and it is shown once, to them. They replace or revoke it themselves. | A secret that an operator has seen |
| **D2 · registration ends** | `POST /api/v1/operator/embedding-clients` with `kind: integration` answers `422 invalid_embedding_client`, pointer `/kind`, and writes nothing in Keycloak or the database. `kind: browser` is unchanged. The code behind it is **deleted in the same PR**: `registerIntegrationClient`, `EnsureIntegrationClient`, `BindServiceAccount`, `TenantGroupIDs` and the interface `identity.IntegrationClientAdmin`. | New accounts |
| **D3 · enforced in the database** | The registry gets `CHECK (kind <> 'integration' OR state = 'retired')`. It binds every role, so a bug in `nava-onboard`, or a takeover of it, can't add or revive one. | A way round D2 |
| **D4 · groups** | There are none to show or refuse. An app can't join a group, the admins group included (ADR-025 D1). It sees only tickets whose access rule names it (D13). The approval shows the app, who installed it and who holds its keys (ADR-012-A2 A2-8). | Hidden wide access |
| **D5 · changes afterwards** | Only the tenant's administrators can change what an app reaches. More `records:*` permission, another key for tickets, or a rule that names the app needs a second administrator while the two-person rule is on (ADR-025 D14, D16). No operator route touches apps or keys. | Access that grows after the customer agreed |
| **D6 · existing accounts** | All are retired in the migration that adds D3's check (section 5). | Secrets already seen |
| **D7 · general rule** | For a tenant that is `active` or `suspended`, **no operator route may return, set or reset a credential that can read that tenant's tickets, or widen what one reaches.** Support access (ADR-029 D6) is the one approved exception: it needs the tenant's approval, ends, and is logged. **Two routes on `main` break the rule today** (table below). They stay open until TICK-1874 closes them. | The same gap in a later feature |
| **D7a · checked by a machine** | Every operator operation in the OpenAPI file carries **`x-nava-operator-credential`**: `none`, `approved` (support access only) or `open:TICK-1874`. A test fails when it is missing, when a new operation is marked `open`, or when an answer has a secret-like field. | A rule that relies on memory |
| **D8 · less in `nava-directory`** | It never gets the calls "create an integration client" and "bind an integration account", nor the alert `IntegrationAccountBound`. Host clients are still created with service accounts off. | Building and guarding calls nobody may use |
| **D9 · webhooks** | ADR-011 D5 lets a webhook address act only as an integration account. It becomes: an **enabled installed app** of the same tenant. The four rules are below. | S34 depending on an account that can't exist |
| **D10 · AI agents** | ADR-012 D9 lets our agents act as an integration account. It becomes: **each agent is an installed app of the tenant, with an account of kind `app` and never an app key.** Details below. | The first agent story (S40) finding D3 in its way |
| **D11 · when staff leave a customer** | S92's app list **flags every live key whose issuer is no longer an enabled administrator.** The key keeps working, as ADR-025 R5 decided. **The customer's own administrator, not our staff, confirms the handover check** below. | Staff keeping a key, or another way in, after setup |

**D7: the two known exceptions**

| Route | What an operator could do | Rating (Security) | Owner |
|---|---|---|---|
| `POST /operator/embedding-clients`, `kind: browser` | Add a redirect address of their own, which the administrator isn't shown, and collect a user's sign-in there | Medium, exploitable today | Architecture squad, TICK-1874 |
| `POST /operator/external-connections` | Connect a company sign-in server they control for the support page. Once someone has signed in through it, sign in as them and read their own tickets | Low | Architecture squad, TICK-1874 |

**D9: four rules for webhooks**

| Rule | Decision |
|---|---|
| **Rights** | The installation's permissions ∩ access rules and masks. No key is involved. A rule must still name the app (ADR-025 D13), so widening it needs the second administrator (D14) |
| **Alive** | The installation is `enabled` and its account isn't closed. Checked at ADR-011's four points; otherwise the event ends as `rejected_principal` |
| **In the audit log** | `source = 'inbound'`, a new word that S34 adds, and `source_ref` = the installation id. ADR-025 D9 takes the source from the credential, and here that is the webhook's own secret, so `plugin` would be wrong |
| **Limits** | Only the address's own limits (ADR-011 D12). The installation's share counts calls to our API, and a webhook makes none |

**D10: how an agent gets its identity**

- **Made by `nava-core`,** when an administrator installs the agent. The account has no Keycloak id, so group sync neither makes nor closes it.
- **No app key, ever.** Installing an agent returns none, and issuing one is refused. Our own agents run inside our worker. A customer's agent uses its run token (ADR-012 D6), tied to the same account.
- **Rights:** the installation's permissions ∩ the step's tools and its one ticket (ADR-012 D6, D8) ∩ access rules and masks. "A role in the access rules" becomes "a rule that names the agent", so a second administrator must agree. ADR-012's list of things AI can never change stays.
- **In the audit log:** `source = 'ai'`, as ADR-012 decided.
- **It counts towards the 50 installations per tenant.** How a row is marked as an agent is settled in TICK-1361, with the Postgres specialist.
- **Rejected: a separate kind `agent`.** It looks quicker, but it needs its own copy of three protections that apps already have: no groups, "a rule must name it", and "naming it needs a second administrator". It would wait for the same code in S91.
- **Cost:** S40 waits for S20 and S91. Today its plan waits only for S85 and S86 on this side.

**D11: the handover check.** The customer's administrator confirms each line in writing, through a contact we already had and not one taken from the platform. The runbook says to keep their answer. It isn't a screen yet:

1. Every administrator is one of theirs. An operator who creates two during setup would meet the two-person rule alone.
2. The staff sign-in server is theirs. They read its address from their own system, because no customer screen shows ours yet (TICK-1874).
3. Every enabled host application and company connection is one they asked for.
4. Every app and live key was issued by one of their administrators; all others are revoked.

```mermaid
flowchart LR
  subgraph T["Today"]
    O1["Operator registers,<br/>sees the secret, picks groups"] --> E1["Administrator enables,<br/>groups not shown"] --> R1["Anyone with the secret<br/>reads tickets"]
  end
  subgraph N["Proposed"]
    A1["Administrator installs an app,<br/>sees the key once"] --> A2["Second administrator approves<br/>the rule that names the app"] --> R2["The customer's program<br/>reads those tickets"]
  end
```

## 4. Options, and the ways round each

| Option | Verdict |
|---|---|
| **A. Installed apps replace integration accounts** | **Recommended** |
| **B. Keep the accounts; the tenant's administrator gets the secret.** Registration drops it, and `nava-core` asks `nava-directory` for a new one. Show the groups, refuse the admins group | **Runner-up, and the fallback if Q1 says "sooner".** It closes the operator's path, but opens a connection from the customer-facing `nava-core` to the program that can reset any password. ADR-016-A1 A1-4 lets only `nava-onboard` connect. It would also leave two ways to do one job |
| **C. The customer supplies a public key, and the account signs in with it** | No secret is sent. But an operator can register their own key, and then only a person comparing fingerprints would notice |
| **D. Only show the groups and refuse the admins group** | The operator keeps a working secret and reads whatever the other groups allow |
| **E. Keep the accounts and log every read** | The customer would see reads by "its" program, not by our staff. There is still no approval and no end |

**After the customer has enabled or installed it, can an operator still get in?**

| Way round | A | B | C | D |
|---|---|---|---|---|
| Keep the secret from registration | **No.** None exists | No, if registration drops it | No secret, but **yes** with a planted key | **Yes** |
| Reset the secret | **No.** Keys are in our database, and `nava_onboard` has no right on that table | No operator route. **Yes** by hand in Keycloak | **Yes** by hand in Keycloak | **Yes** by hand in Keycloak |
| Register it again, same id | **No.** 422, and the retired row keeps the id: 409 as `browser` | No. The replay returns no secret | No, the id is taken | No secret returned |
| Register another account | **No.** 422, and D3 | It needs a new enable | It needs a new enable | It needs a new enable |
| Add groups later | **No.** Apps have none | No, once ADR-016-A1 is built | Same as B | Same as B |
| Choose wide groups before enabling | **No.** Apps have none | Shown, so it depends on the administrator | Same as B | Same as B |
| Turn off the two-person rule (operators can) | **Not alone.** One administrator of the tenant must still act | No effect | No effect | No effect |
| Take over `nava-directory` | **Not through an app,** but it can forge a person's sign-in (AR-030, unchanged) | Yes, both ways | Yes, both ways | Yes, both ways |

"By hand in Keycloak" means Keycloak's own administrator, whom ADR-016-A1 already treats as able to do anything there. In A, even that person can't revive an old account: the client gate reads our registry.

**What A gives up**
- Access through groups. A rule must name the app.
- Operations with no app permission, such as `getRecordHistory`, access rules and publishing ticket types.
- Secrets with no end date. App keys last at most 90 days (ADR-025 R4).

## 5. Existing accounts

**Rule: treat every secret an operator has seen as known to our staff.** Replacing it by hand doesn't help, because the person who replaces it sees the new one.

| State today | What happens | Effect |
|---|---|---|
| Registered, never enabled | Retired | It could read nothing before, and now can't be enabled (`404 embedding_client_not_registered`) |
| **Enabled** | Retired in the same transaction | Refused from the next request, tokens already issued included. The tenant's row stays, without effect |
| Enabled, then disabled | Retired | It can't be enabled again |

1. **Before:** list the accounts. This needs the database superuser, because no service role can read both tables. For accounts never enabled, the tenant is in the platform log.
   ```sql
   SELECT r.client_id, r.display_name, r.created_by, r.created_at, c.tenant_id, c.state
   FROM embedding_client_registry r LEFT JOIN embedding_client c USING (client_id)
   WHERE r.kind = 'integration';
   ```
   If a tenant uses one, tell its administrator the date and that an app replaces it.
2. **Stop the old `nava-onboard`,** then migrate, then start the new one. The old one would create a Keycloak client and only then be refused by the database.
3. **Migrate,** in one transaction and in the order below.
4. **Next group sync:** the account's `principals` row is closed (`refuseNotActiveIntegration`), so its token gets 401. This is a second barrier behind the client gate.
5. **Delete the old clients in Keycloak, by hand,** with Keycloak's own administrator; no service account of ours can. Disabling isn't enough: I expect group sync to warn about the account on every run. **`tools/realm-upgrade` then lists any client left over and fails while there is one.** Once S95 is built, its drift check does this.
6. **Never delete a retired registry row.** It keeps the id taken, and without it group sync would treat a leftover account as a person.

**The migration (U1, settled).** The Postgres specialist showed on PostgreSQL 16.10 that rev 0's order fails and that this one commits, without a superuser:

| Step | What | Why here |
|---|---|---|
| 1 | `SET LOCAL lock_timeout = '5s'`, then add D3's check as `NOT VALID` | Locks the registry, so no registration slips in |
| 2 | Create temporary SELECT and INSERT policies for `nava_migrator` on `platform_audit_log` | The log forces row-level security; without them, `42501` |
| 3 | Retire the active integration rows, and write one `state_change` entry for each | The registry's trigger demands the entry |
| 4 | `SET CONSTRAINTS embedding_client_registry_platform_audit_commit_check IMMEDIATE` | The trigger must run while it can still see the entries (`23514` otherwise) and before the table is altered again (`55006` otherwise) |
| 5 | Drop both policies, then `VALIDATE` the check | Nothing of the migrator's is left |

**The temporary policies are narrow.** Both use this condition instead of `true`, so the migrator can read and write only its own entries of this transaction:

```sql
subject_type = 'embedding_client_registry' AND action = 'state_change'
AND actor_system = 'migration:adr-007-a3' AND txid = pg_current_xact_id()
```

I ran the whole order with this condition on PostgreSQL 16.10, using the specialist's setup (real registry and log tables, stubs around them). It committed: three rows retired, three entries, no policy left. The migrator saw 0 of the 4 older entries, and an entry for another subject or another actor was refused with `42501`. The script and its output are attached.

**Rolling back** removes the check and leaves the rows `retired`. **It also reopens registration:** an older `nava-onboard` can then register new accounts. So the runbook says to roll back only together with a plan to go forward again.

**What we can't undo or prove:** whether an operator already used a secret. Reads by integration accounts are not logged; changes are. If a real customer's account was enabled, tell that customer so. ADR-016-A1 says no production installation exists.

## 6. Order of work

This is only a recommendation; the Technical Lead plans it.

- **Must be in `main` before S101 is accepted,** because S101 promises that the customer sees every read by our staff.
- **D2, D3 and section 13 are one PR.** Apart, CI fails or registration breaks halfway.
- **Best before S95's TICK-1861 and TICK-1862 start.** Both are in `backlog` and include the two calls that D8 removes.
- **S34 and S40 then need S20 and S91** (D9, D10). S34's kit uses an integration account today.
- **It doesn't wait for S20 or S91.** The hole closes first and the replacement follows. That is the time without S24's feature.

## 7. Tests

| # | Test | Catches |
|---|---|---|
| **CI-N1** | Registering `kind: integration` is 422, with no Keycloak client, registry row or log entry. The same key again gives the same answer | D2 bypassed |
| **CI-N2** | As `nava_onboard`, `nava_app` and the table owner: inserting an active integration row, or setting a retired one to active, is refused, with the code in the table below | D3 missing |
| **CI-N3** | Upgrade with one enabled, one disabled and one never-enabled account. All are retired, each with one log entry. A token issued **before** the upgrade gets `403 client_not_enabled`, and 401 after group sync. With the Keycloak account still there, group sync never records it as a person. No policy of the migrator is left. The upgrade step fails while an old client is left in Keycloak | A seen secret that still works |
| **CI-N4** | Security's TICK-1733 test, turned round: the operator's account in the admins group can't read a ticket, also after the administrator tries to enable it | The original finding |
| **CI-N5** | Registering a retired id as `browser` is 409. Every host client has service accounts off | Coming back under another kind |
| **CI-N6** | D7a's checks. The two known routes are reported as **open**, never as passed | D7 broken by a later feature |
| **CI-N7** | `nava_onboard` has no right on `app_installation` or `scoped_token` (from S20 on) | An operator path to app keys |
| **CI-N8** | S34: a webhook address accepts only an enabled app of its own tenant. Another tenant's app is refused. Switching the app off ends the event as `rejected_principal` | D9 |
| **CI-N9** | S40: an agent has no app key, issuing one is refused, it can't join a group, and it sees no ticket until a rule names it. Group sync leaves it alone | D10 |
| **CI-N10** | S92: a live key is flagged once its issuer is disabled, deleted or no longer an administrator, and it still works | D11 |

**CI-N2, expected codes** (measured by the Postgres specialist; permissions are checked before the check constraint):

| Role | Insert an active integration row | Set a retired row to active |
|---|---|---|
| `nava_onboard` | `23514` | `42501` |
| `nava_app` | `42501` | `42501` |
| Table owner | `23514` | `23514` |

**API scenarios.** `registerEmbeddingClient`: `kind: integration` 422; `browser` keeps every scenario it has. `putEmbeddingClient` and `getEmbeddingClient` for a retired account: 404. For another tenant: unchanged.

## 8. Invariants (ADR-001)

| Invariant | Effect |
|---|---|
| I1 tenant wall | Unchanged. The finding never crossed tenants |
| I2 tenant from a verified source | One token source fewer. App keys are already covered by ADR-001-A8 |
| I3 least rights | Stronger: no operator path to ticket credentials |
| I4 one write path | Holds: each retirement commits with its log entry |
| I5 one authorization layer | Holds: apps pass the same access rules |
| I6, I7, I9 | Not touched |
| I8 contracts | One operator operation refuses a value it accepted. Its documented 422 is reused |

## 9. Risks and what stays open

| # | Residual | Proposed owner | Revisit trigger |
|---|---|---|---|
| **R1** | **Staff who set up a customer can keep a way in.** During setup an operator enters the first administrator's address, the email domains and the staff sign-in server (`api/paths/operator.yaml`). (a) As that administrator, they could install an app and keep its key for up to 90 days. (b) If they control the sign-in server, they could sign in as staff long after every key is revoked. (c) With two administrators of their own, they meet the two-person rule alone. D11 makes this visible to the customer; it doesn't prevent it. **(a) is Medium once S91 ships, and not possible today.** (b) isn't rated yet (TICK-1874) | Security & Multi-Tenancy Reviewer | S92 ships, TICK-1874 is accepted, or the first such key is found |
| **R2** | A customer hands its key to our staff so that they can set something up. We can't prevent it. The customer can revoke the key alone. The runbook says never to accept one | Security & Multi-Tenancy Reviewer | First case |
| **R3** | **The two open routes of D7.** For host applications, the user may only have to open a link: Security expects Keycloak to return a code to the extra address without asking. That step isn't tested | Architecture squad | TICK-1874, before S101 is accepted |
| **R4** | No sign-in for programs until S91 (S24 withdrawn) | CTO | The owner names someone who needs it |

**AR-TICK-1733-01** closes on an installation once the migration has run there, and not when this is accepted. ADR-016-A1's text for AR-TICK-1479-01 then loses its last two sentences, about integration accounts.

**What was unverified in rev 0**

| # | Result |
|---|---|
| **U1** | **Was false, now settled:** section 5's new order |
| **U2** | **Holds** (Security, by reading): every place that accepts a customer token checks `principals` and the client gate |
| **U3** | **Was false:** agents were designed on integration accounts. D10 |
| **U4** | **Holds with D9's four rules** (Technical Architect) |

**Still not verified:** the migration against the full schema and the repo's own tests; that deleting a client in Keycloak stops group sync's warning; and that CI-E5 passes with the change in section 13.

## 10. Which ADRs change

| ADR | Change |
|---|---|
| **ADR-007** | **Amended (A3):** D4 is withdrawn, D13 registers only `browser`, RR2 closes, and D7 and D11 above are added |
| **ADR-011** | D5: an installed app instead of an integration account. IR6 (an unused secret on such an account) closes |
| **ADR-012** | D9: each agent is an installed app without a key (D10), not an integration account |
| **ADR-016-A1** | The two calls and the alert go. R1 closes when this ships |
| **ADR-025** | D3: "host backends keep Keycloak tokens" no longer applies. D2: an installation can be an agent, and then never has a key. R5 stays, with D11's flag in S92 |
| **ADR-029** | **Not amended.** Its decisions hold. It gets a pointer to D7, and S101's kit gets CI-N4 |

## 11. Questions

| # | Question | Answer |
|---|---|---|
| **Q1** | Does anyone need a program to reach tickets before S91? | **Open, with the owner.** The CTO plans on "nobody". If someone does: build S20 and S91 sooner, or option B after its own Security review |
| **Q2** | Host applications: here or in their own issue? | **Own issue:** TICK-1874 (CTO) |
| **Q3** | Should a key stop when its issuer leaves? | **No.** Flag it, and the customer confirms the handover: D11 (Security, CTO) |

## 12. Competitive Gate (ADR-008)

**PASS.** It moves no axis by itself. It removes a step that needs our staff, which ADR-025 already counts (cost of change). It repeats none of the listed pain points, and security isn't traded away.

## 13. What changes on `main`

Mostly from the Technical Architect's list, read at `bb975a6`. All of it goes in the PR with D2 and D3.

**CI-E5 stays and keeps running.** It proves that an account that isn't a person can't cross tenants. It never needed the registry kind:
- It writes its `principals` rows itself, with `kind = 'integration'`, and D3 doesn't restrict those.
- It needs an active registry row only to pass the client gate, and the gate reads the row's state, never its kind.
- **So one word changes** in `seedIntegrationActor`: the client is registered as `browser`. All five tests and their assertions stay. I read this in the code and haven't run it. When S91 ships, an app is added as a further kind of caller.

| File | Change |
|---|---|
| `internal/tenancy/isolation/ci_e5_integration_principal_isolation_test.go` | As above |
| `internal/tenancy/isolation/testdata/seed.sql:495` | `host-b-only` becomes `browser`. Otherwise the whole isolation suite fails to load |
| `internal/groupsync/integration_principal_integration_test.go` | Keep the refusal and closing cases, with `retired` rows. Turn round the cases that expect an account to be recorded |
| `internal/identitystack/integration_principal_test.go`, run by `scripts/ci/identity-attacks.sh` | Row `retired`; expect refusal. It stays in the script |
| `internal/server/operator_integration_integration_test.go` | Replaced by CI-N1 |
| `internal/server/clientgate_integration_test.go`, `tenant_suspended_integration_test.go` | Cases that need an active client use `browser`; one retired integration case is added |
| `internal/server/operator_embedding_test.go`, `operator_embedding_validate_test.go` | Expect the 422 at `/kind` |
| `TestTick810RegistryOperatorPath` in `internal/db/dbtest` | Uses `browser`; CI-N2 is added |
| `internal/identity/keycloak/integrationclient_test.go`, `internal/identitystack/integrationclient_test.go` | Deleted with the code (D2) |
| `api/paths/operator.yaml` | `integration` stays in the list of kinds, described as refused. D7a's marker on every operator operation |

**What stays:** group sync's checks (`filterIntegrations`, `refuseNotActiveIntegration`), and `integration` as a kind in `principals`, because closed accounts and their history keep it.

**S24 is withdrawn, not broken.** It is marked "superseded by ADR-007-A3; replaced by S91", and its history stays:
- **Removed:** the make target `acceptance-s24`, the Bruno folder and its builder (`docs/acceptance/guide/build/kits_s24.py`, and its parts in `collection.py`), and the S24 pages of the guide.
- **Marked superseded:** `docs/acceptance/S24/`, and the mention in `docs/acceptance/S23/README.md`.
- **Handbook** (Technical Lead): the S24 story page, `operations/host-backends.md` and `security/12-integration-principals.md`.

## 14. Response, round 1

**All blocking items are accepted, and so are all the non-blocking ones.** Two of those are done differently, with the reason.

| Item | Result | Where |
|---|---|---|
| **TA-F1** agents | Accepted. **Decision: your option (a), an account of kind `app`.** Option (b) would need its own copy of S91's protections | D10, section 10, CI-N9 |
| **TA-F2** changes on `main` | Accepted | Section 13 |
| **TA-F3** S24 | Accepted: withdrawn openly | Header, sections 1 and 13, R4 |
| **PG-B1** migration order | Accepted. The temporary policies are narrower than the tested ones, and I tested that | Section 5 |
| **PG-B2** error codes | Accepted | CI-N2 |
| **SEC-B1** D7's exceptions | Accepted | D7, D7a, CI-N6, R3 |
| **CTO, CI-E5** | Kept running, with one word changed | Section 13 |
| **CTO, Q3** and the gaps in R1 | Accepted | D11, R1, CI-N10 |
| TA-F4 webhooks | Accepted, all four. On limits I chose the address's own | D9 |
| TA-F5 Keycloak clients | Accepted: delete | Section 5, step 5 |
| TA-F6 marker | Accepted, with a third value for open routes | D7a |
| TA-F7 dead code | Accepted | D2, section 13 |
| PG-N1 query, PG-N2 order, PG-N3 rows, PG-N4 tests | Accepted | Sections 5 and 13 |
| SEC-N1 rows, SEC-N2 rolling back | Accepted | Section 5, CI-N3 |
| SEC-N3 list old clients | Accepted, **but in `tools/realm-upgrade` first.** The drift check of ADR-016-A1 isn't built yet; it takes over in S95 | Section 5, step 5 |

**New in rev 1, so please check these with your items:** D10 (Technical Architect), the condition on the temporary policies (Security, Postgres), and CI-E5's one-word change (Security).
