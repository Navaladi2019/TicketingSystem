---
type: rfc
id: RFC-058
title: "Staff can no longer set up a sign-in that reads a customer's tickets"
status: DRAFT (rev 0)
date: 2026-12-27
issue: TICK-1835
author: Solution Architect
would_become: "ADR-007-A3 (amends ADR-007 D4, D13, RR2; ADR-011 D5; ADR-016-A1 A1-8 and its table of nava-directory calls; ADR-025 D3)"
---

# RFC-058: Staff can no longer set up a sign-in that reads a customer's tickets

> **The project description defines no invariants**, so that check is **incomplete**. Checked against ADR-001 I1 to I9 instead (section 8).
> **Number:** RFC-056 is used twice and RFC-057 is named for backups (TICK-1732), so I assumed 058.

**What changes:** our staff can no longer create a program's sign-in for a customer. A customer connects its own software by installing an "app" and creating the app's key itself. The sign-ins our staff created earlier stop working.
**Why:** whoever creates such a sign-in sees its password. Once the customer switches it on, that person can read the customer's tickets without approval, end time or log.
**What you'll see when it's done:** a staff member who tries to create one is refused. A password from an old one is refused too, even if the customer had switched it on.

**Codes used below**
- **Tenant** = one customer. **Operator** = one of our staff. **Integration account** = a program's sign-in that an operator registers for one tenant (`kind: integration`, ADR-007 D4). **Secret** = its password.
- **App** = a program that a tenant's administrator installs, with its own account and **key** (ADR-025, accepted, not built). **S20** (TICK-684) builds app keys, **S91** (TICK-1682) lets apps reach tickets, **S92** (TICK-1683) adds the screens. All are in `backlog`.
- **`nava-core`** = the API customers use. **`nava-onboard`** = the service operators use; **`nava_onboard`** = its database role. **`nava-directory`** = the planned program that alone holds the Keycloak secret (ADR-016-A1). **S95** (TICK-1731) builds it.
- **Keycloak** = our sign-in system. **Registry** = table `embedding_client_registry`, one row per registered client. **Enable** = the administrator's row in `embedding_client`. **Client gate** = the check of both on every request (`internal/platform/clientgate`). **Group sync** = the job that copies accounts from Keycloak.
- **Two-person rule** = a second administrator must agree to wider access. **S34** (TICK-1313) = incoming webhooks (ADR-011). **S101** (TICK-1774) = staff access with a read log (ADR-029).

## 1. Summary

- **Recommendation: end integration accounts and use installed apps instead.** ADR-025 already gives a tenant what the reviewer asked for: the administrator creates the key, sees what it may do, and a second administrator agrees before it reaches tickets. No operator is involved.
- **The database enforces the end of it.** After the migration, no role can add or reactivate an integration row.
- **Existing accounts are all retired in that migration,** enabled or not. An operator may have kept any of those secrets, and nothing we store can show otherwise.
- **Main cost: a gap.** From this change until S91 ships, no program can read or write tickets with a sign-in of its own. ADR-016-A1 says no production installation exists yet. **Q1 asks whether anyone needs this sooner.**
- **Amend ADR-007 only.** ADR-029's decisions stay as they are; it gets a pointer and one test.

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
| **D2 · registration ends** | `POST /api/v1/operator/embedding-clients` with `kind: integration` answers `422 invalid_embedding_client`, pointer `/kind`, and writes nothing in Keycloak or the database. `kind: browser` is unchanged. | New accounts |
| **D3 · enforced in the database** | The registry gets `CHECK (kind <> 'integration' OR state = 'retired')`. It binds every role, so a bug in `nava-onboard`, or a takeover of it, can't add or revive one. | A way round D2 |
| **D4 · groups** | There are none to show or refuse. An app can't join a group, the admins group included (ADR-025 D1). It sees only tickets whose access rule names it (D13). The approval shows the app, who installed it and who holds its keys (ADR-012-A2 A2-8). | Hidden wide access |
| **D5 · changes afterwards** | Only the tenant's administrators can change what an app reaches. More `records:*` permission, another key for tickets, or a rule that names the app needs a second administrator while the two-person rule is on (ADR-025 D14, D16). No operator route touches apps or keys. | Access that grows after the customer agreed |
| **D6 · existing accounts** | All are retired in the migration that adds D3's check (section 5). | Secrets already seen |
| **D7 · general rule** | For a tenant that is `active` or `suspended`, **no operator route may return, set or reset a credential that can read that tenant's tickets, or widen what one reaches.** The support link of ADR-029 D6 is the one exception: it needs the tenant's approval, ends, and is logged. A test holds a reviewed list of operator operations and fails on a new one without a verdict. | The same gap in a later feature |
| **D8 · less in `nava-directory`** | It never gets the calls "create an integration client" and "bind an integration account", nor the alert `IntegrationAccountBound`. Host clients are still created with service accounts off. | Building and guarding calls nobody may use |
| **D9 · webhooks** | ADR-011 D5 lets a webhook address act only as an integration account. It becomes: an **enabled installed app** of the same tenant. ADR-011's reason against a new account kind was a second source of group membership; an app has no groups. | S34 depending on an account that can't exist |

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

1. **Before:** list the accounts. The platform log has each one with its operator and tenant. If a tenant uses one, tell its administrator the date and that an app replaces it.
2. **Migration, one transaction:** set each integration row to `retired`, write one `platform_audit_log` entry per row (an existing trigger demands it), then add D3's check.
3. **Next group sync:** the account's `principals` row is closed (`refuseNotActiveIntegration`), so its token gets 401. This is a second barrier behind the client gate.
4. **Keycloak, by hand in the upgrade:** disable the old clients, so their secrets no longer get tokens. No service account of ours can do this. The first two barriers don't depend on it.
5. **Rolling back** the migration removes the check, but leaves the rows `retired`.

**What we can't undo or prove:** whether an operator already used a secret. Reads by integration accounts are not logged; changes are. If a real customer's account was enabled, tell that customer so. ADR-016-A1 says no production installation exists.

## 6. Order of work

This is only a recommendation; the Technical Lead plans it.

- **Must be in `main` before S101 is accepted,** because S101 promises that the customer sees every read by our staff.
- **Best before S95's TICK-1861 and TICK-1862 start.** Both are in `backlog` and include the two calls that D8 removes.
- **S34 then needs S91.** Today its kit uses an integration account.
- **It doesn't wait for S20 or S91.** The hole closes first and the replacement follows. That is the gap in Q1.

## 7. Tests

| # | Test | Catches |
|---|---|---|
| **CI-N1** | Registering `kind: integration` is 422, with no Keycloak client, registry row or log entry. The same key again gives the same answer | D2 bypassed |
| **CI-N2** | As `nava_onboard`, `nava_app` and the table owner: inserting an active integration row, or setting a retired one to active, is refused with `23514` | D3 missing |
| **CI-N3** | Upgrade with one enabled, one disabled and one never-enabled account. All are retired, each with one log entry. A token issued **before** the upgrade gets `403 client_not_enabled`, and 401 after group sync | A seen secret that still works |
| **CI-N4** | Security's TICK-1733 test, turned round: the operator's account in the admins group can't read a ticket, also after the administrator tries to enable it | The original finding |
| **CI-N5** | Registering a retired id as `browser` is 409. Every host client has service accounts off | Coming back under another kind |
| **CI-N6** | The list of operator operations has a verdict for each one, and no answer schema has a secret field | D7 broken by a later feature |
| **CI-N7** | `nava_onboard` has no right on `app_installation` or `scoped_token` (from S20 on) | An operator path to app keys |
| **CI-N8** | S34: a webhook address accepts only an enabled app of its own tenant. Another tenant's app is refused | D9 |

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
| **R1** | **Staff who are administrators at a customer.** During setup an operator enters the first administrator's address and the customer's email domains (`api/paths/operator.yaml`), so they can enter their own. As that administrator they could install an app and keep its key. The key outlives their account by up to 90 days (ADR-025 R5). The support runbook (ADR-029) must therefore also say: when staff leave a customer, revoke every key they issued. The app list shows who issued each key | Security & Multi-Tenancy Reviewer | S92 ships, or the first such key is found |
| **R2** | A customer hands its key to our staff so that they can set something up. We can't prevent it. The customer can revoke the key alone. The runbook says never to accept one | Security & Multi-Tenancy Reviewer | First case |
| **R3** | **Host applications, not covered here.** An operator also registers the web addresses of a host application, and the administrator isn't shown them when enabling it. If a customer's user signs in through a page the operator controls, that page gets the user's token (ADR-007 RR1). It needs a real user to sign in there | Q2 | Q2 |
| **R4** | No sign-in for programs until S91 | CTO | Q1 |

**AR-TICK-1733-01** closes on an installation once the migration has run there, and not when this is accepted. ADR-016-A1's text for AR-TICK-1479-01 then loses its last two sentences, about integration accounts.

**Not verified**

| # | Claim | Who checks |
|---|---|---|
| **U1** | The migration can write the platform log entry that the registry's trigger demands, and D3's check can be added in the same transaction | Technical Architect, on PostgreSQL 16.10 |
| **U2** | No service accepts a customer-realm token without passing the client gate or reading `principals` | Security & Multi-Tenancy Reviewer |
| **U3** | Built-in AI agents (ADR-012 D9, "integration principal") don't need a registry row. I found nothing that says they do. D3 restricts the registry, not `principals.kind` | Technical Architect |
| **U4** | Webhook events can run as an app, limited by its permissions and access rules | Technical Architect, by reading ADR-011 with ADR-025 |

## 10. Which ADRs change

| ADR | Change |
|---|---|
| **ADR-007** | **Amended (A3):** D4 is withdrawn, D13 registers only `browser`, RR2 closes, and D7 above is added |
| **ADR-011** | D5: an installed app instead of an integration account. IR6 (an unused secret on such an account) closes |
| **ADR-016-A1** | The two calls and the alert go. R1 closes when this ships |
| **ADR-025** | D3: "host backends keep Keycloak tokens" no longer applies |
| **ADR-029** | **Not amended.** Its decisions hold. It gets a pointer to D7, and S101's kit gets CI-N4 |

## 11. Questions

| # | Question | For |
|---|---|---|
| **Q1** | Does anyone, such as a pilot customer or a demo, need a program to reach tickets **before S91 ships**? If yes, that is a choice between time and safety for the owner: move S20 and S91 forward, or build option B for the time between | CTO |
| **Q2** | R3: fold host applications into this amendment, or give them their own issue? I recommend their own issue. The fix is different (show the addresses when enabling), and it needs its own rating | Security & Multi-Tenancy Reviewer |
| **Q3** | Is R1 acceptable with the runbook step, or should a key stop when the person who issued it is no longer an administrator? The second would also stop a customer's app whenever an employee leaves, which ADR-025 R5 accepted avoiding | Security & Multi-Tenancy Reviewer |

## 12. Competitive Gate (ADR-008)

**PASS.** It moves no axis by itself. It removes a step that needs our staff, which ADR-025 already counts (cost of change). It repeats none of the listed pain points, and security isn't traded away.
