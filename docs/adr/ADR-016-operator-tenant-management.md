---
type: adr
id: ADR-016
title: "How the platform operator lists, suspends and reactivates tenants, from a separate web app"
status: ACCEPTED
date: 2026-12-10
issue: TICK-1479
rfc: RFC-038 rev 1 (docs/adr/ADR-016/rfc/RFC-038-operator-tenant-management.md)
supersedes: none
amends: "ADR-001 A.3 (D1); ADR-004-A3 A3-12 detail fields and Task C (D10), and the same-state clause of PA-4 (B) (D3)"
---

# ADR-016: Listing, suspending and seeing tenants

**Status: ACCEPTED, 2026-12-10**, by the Solution Architect. Round 1: the Postgres & Data Modeling Specialist approved; the Technical Architect, the Security & Multi-Tenancy Reviewer and the UX Design Lead each returned CHANGES, and all six blocking items were accepted. Re-check: those three approved. The CTO signed off the two new cross-tenant read policies (D1). No tie-break was outstanding.

> **Amended by [[ADR-018-abandon-failed-onboarding]]:** D2's list shows and filters `abandoned` tenants; D3's trigger also allows `provisioning→abandoned`; D4 answers 409 for an `abandoned` tenant.

> **Amended by [ADR-029](ADR-029-support-access.md)** (2026-12-26). D12: operator tokens carry name and email, only an administrator can change them, and the operators' account console is closed.

> **Amended by [ADR-016-A1](ADR-016-A1-operator-service-least-access.md)** (ACCEPTED, 2026-12-27). `nava-onboard` gives up `nava_app` and every Keycloak secret; a new program, `nava-directory`, makes the Keycloak calls (R1, D11, D12).

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001 I1–I9 instead. Touched: I1 and I3 (D1), I6 and I7 (D6). The others are unchanged.

**What changes:** our own team can see a list of all customers, switch one off, switch it back on, and see who did it and when, from a web page.
**Why:** today we can only add a customer. We cannot list customers, or stop one that has not paid or has been broken into.
**What you'll see when it's done:** you sign in to a separate site with your password and a one-time code, find a customer, type its email domain and suspend it. Its users are refused on their next click. Reactivating lets them back in with no data lost.

**Codes used below:**
- **Tenant** = one customer. **Operator** = a member of our own team who runs the platform. **Realm** = a separate set of accounts and login settings inside Keycloak, our login server; customers' is named `nava`. **IdP** (identity provider) = a customer's own company login.
- **`nava-core`** = the API customers use. **`nava-onboard`** = the separate process that serves operators; also the name, as **`nava_onboard`**, of its database role. **Relay** = the process that starts workflows. **Group sync** = the job that copies users from Keycloak. **Binding** = the row that ties a tenant to its organization and company login in Keycloak; *unbound* = no such row. **Resolver** = the code in `internal/identity` that finds which tenant a token belongs to. **`NAVA_OPERATORS`** = the setting listing who is an operator, as `issuer|subject` pairs. **Temporal** = the engine that runs workflows; its **screen** asks for no login and is reached through a tunnel opened by hand.
- **RLS** = PostgreSQL row-level security. **Allow-list** = ADR-001 A.3's list of the only policies that may see across tenants. **Catalogue gate** = the check, at the end of every migration, that the database's roles and policies are as listed.
- **ADR-001** = the ground rules, I1–I9: I1 tenants kept apart, I3 least-privilege database roles, I6 workflows replay exactly, I7 no action happens twice. **ADR-004-A3** = the operator audit log; its test **PA-4 (B)** covers the tenant tables. **ADR-011** = messages from outside systems. **ADR-013** = the customer console. **ADR-017** = outside users: customers' own customers. **CI-…** = acceptance tests in RFC-038, the archived proposal.
- **D23** = the future design for deleting a tenant (TICK-38). **S62**, **S63**, **S65** = the stories for the onboarding command (TICK-1476), list and suspend (TICK-1480) and the operator screens (TICK-1482). **AR-…** = rows in the accepted-risks register.

## Decision

| # | Decision |
|---|---|
| **D1 · list role** | A new login role, `nava_tenant_list`, member of nothing, used only by `nava-onboard`, always in read-only transactions. It may read `tenants (id, state, state_version, display_name, created_at)` and `tenant_email_domain (tenant_id, domain)`, through two new allow-listed policies, `tenants_list` and `email_domain_list` (`FOR SELECT TO nava_tenant_list USING (true)`), pinned by the catalogue gate. Nothing else; more needs a new CTO sign-off. PgBouncer gives it 2 connections. |
| **D2 · list API** | `GET /api/v1/operator/tenants`: filters `state` and exact `domain`; `limit` 50, at most 200; newest first; `after` is the last tenant id seen. `GET …/tenants/{tenant}`: one tenant, `ETag` = `state_version`. Tenants stuck in `provisioning` are shown. |
| **D3 · states** | `tenants` gains the state `suspended` and a `state_version`. A trigger on `UPDATE OF state, state_version` allows only `provisioning→active`, `active→suspended` and `suspended→active`, and adds 1 to the version. **Anything else raises `42501`, a same-state update included, for every role, superusers included.** New own-tenant policies `tenants_suspend` and `tenants_reactivate` for `nava_onboard`, which also gains `SELECT (state_version)`. The catalogue gate pins both policies and that the trigger is present and enabled: policies alone would let a tenant skip onboarding (measured). Roll forward only.<br>**Amends PA-4 (B): only its clause "`SET state = state` with no entry commits" is replaced**, by "is refused with `42501`". The rest of PA-4 (B) stands. |
| **D4 · change API** | `PUT …/tenants/{tenant}/state` with `If-Match`.<br>Suspend: `{state:"suspended", confirm_domain, reason_code, reference?}`; reason `nonpayment`, `security`, `customer_request`, `other`.<br>Reactivate: `{state:"active", reason_code, reference?}`; reason `payment_received`, `incident_resolved`, `customer_request`, `other`.<br>`reference` is a ticket id: up to 64 of `[A-Za-z0-9._/-]`. |
| **D5 · API stops** | A request whose token passes every other check, from a suspended tenant, gets **403 `tenant_suspended`** with the fixed text "Your organization's access is suspended. Contact your administrator." Any other failure stays 401, so only a real member learns of it. The resolver returns `identity.ErrTenantSuspended`; `auth.go` maps it to 403, and operator routes treat that token as any tenant token (403). |
| **D6 · workflows hold** | Before each `NextStep` or `ApplyStep`, the worker reads its tenant's state (`nava_worker` gains `SELECT (state)`, own tenant). If suspended, it returns a non-retryable `tenant_suspended` error; the interpreter (the workflow code that runs a customer's steps) then runs a new activity, `await_tenant_active`, which retries every 5 minutes with that same error, and repeats the step. The worker guard (`internal/workerguard`) replaces any error whose type is not on its list with a generic one, so tenant data cannot leak into Temporal. This type therefore joins the list (`failureTypeAllowed`); otherwise the interpreter cannot recognise it and the workflow fails for good (measured). Every registered activity is declared *held* or *exempt*; exempt are `await_tenant_active`, audit sealing, field-index and schema jobs, and `CloseWorkflowRef`. D4's route ships only after all workers are upgraded. |
| **D7 · Keycloak** | Suspending changes nothing in Keycloak: one write, nothing to repair. |
| **D8 · safety** | Suspend: `confirm_domain` must be one of the tenant's domains (its id if it has none), checked as `nava_onboard` inside the tenant's transaction (gains `SELECT (domain)`). Reactivate: a confirmation, no typed domain. One tenant per call. No second operator. Suspending raises an alert; S63's plan names the metric and rule. |
| **D9 · retries** | No `If-Match`: 428. Stale: 412, unless the state is already the target and the version is one higher; that is a retry, answered 200 with no write. No `Idempotency-Key`. |
| **D10 · audit** | Each change writes one `platform_audit_log` `state_change` entry in the same transaction; `TenantDetail` gains `reason_code` and `reference`. `GET …/tenants/{tenant}/audit` returns that tenant's entries, newest first, filtered on subject type and key. |
| **D11 · app** | A new app, `operator-console/`, with ADR-013's stack, served by `nava-onboard` on the same origin as its API, with ADR-013 D4's Content-Security-Policy. Not in `nava-core`. In development, `nava-onboard` joins its own network, `operator-edge`, published on `127.0.0.1`; never the `operator` network, whose Temporal screen asks for no login. In production the installer must expose it to the operators' network only, over TLS. |
| **D12 · sign-in** | A new realm, `nava-operators`, in the same Keycloak: no IdPs, no organizations, no service accounts from `nava`, brute-force lock on. Clients `nava-operator-web` (code flow, PKCE) and `nava-operator-cli` (moved) both require password, operator role, then one-time code. Only `nava-onboard` trusts it, and refuses to start if `NAVA_OPERATORS` names the customers' issuer. Procedure, not checked by code: an operator is added to `NAVA_OPERATORS` only after setting up their one-time code. In the shared realm, a customer's login skips the code (measured). |

## What a suspension stops

| Thing | When | Then |
|---|---|---|
| API, widget, integration accounts | Next request | 403. The console shows a full-screen notice with **Retry** and **Sign in with another account**. |
| Requests and workflow steps already running | **No guaranteed limit** | They finish. An audit export is cut off at 15 minutes. |
| Workflows | Next step | Held, not cancelled; they resume within 5 minutes of reactivation. |
| Timers and SLA deadlines | Never | **They keep running.** Overdue steps all fire at reactivation, and the Reactivate dialog says so. |
| Keycloak sign-in | Never | It completes; the token opens nothing. |
| Inbound messages (ADR-011, not built) | When built | Same 403, after the sender is verified. |
| Outside users (ADR-017, not built) | When built | Refused by that session check, with a neutral page. |
| Group sync, audit sealing, purge | Never | People removed while suspended are still removed. |

- Replaying onboarding on a suspended tenant: 409 `onboarding_tenant_suspended`, nothing changes. (Corrected 2026-12-11, TICK-1487: this said `tenant_suspended`, but D5 makes that code a 403 and `api/errors.yaml` allows one status per code.)
- **D23 can rely on** nothing new starting. It **cannot** rely on running work having ended, so it must block late writes in the database before deleting. It must also require two operators, end held workflows, and clean up Keycloak.

## Consequences

**Order.** S63: list API; then the realm move and worker upgrade; then D4; plus the console notice. S65: D11 and `nava-operator-web`. S62 goes ahead; its command must ask for a code once S63 moves the realm.

**Moving operators (once per installation).** Import the realm; create each operator; **finish stuck onboardings**, because a tenant's id derives from the operator's Keycloak id, so a later retry would start a second tenant (D2's list shows which; replay `POST /tenants` for each; one that cannot finish stays stuck, its domains claimed, AR-036); switch `NAVA_OPERATORS` and the trusted issuers; remove the operator role, user and clients from `nava` with `tools/realm-upgrade`. Development allows a code to be reused, so tests need not wait; a test pins that off in production.

**Existing tests S63 must fix.** D3's trigger applies to superusers too. **Fix the tests; add no superuser exemption.**

| Test (under `internal/`) | Change |
|---|---|
| `db/dbtest/resolver_test.go:211`, `:242`; `db/dbtest/platform_tables_test.go:421`; `server/me_onboard_integration_test.go:414` | Move an active tenant back to `provisioning`: start from a provisioning tenant instead |
| `db/dbtest/resolver_test.go:224` | Expects `tenants_state_check` and lists `suspended` as invalid: expect `42501`, drop `suspended` |
| `db/dbtest/platform_tables_test.go:312` | Expects 0 rows and no error: expect `42501` |
| `db/dbtest/tenant_platform_audit_test.go:47` | The replaced PA-4 (B) clause: expect `42501` |

**Handbook:** `database/audit.md`, roles and grants, Keycloak and `nava-onboard` pages, with S63 and S65.

## Acceptance tests

CI-1 to CI-15 are in [RFC-038 §7](ADR-016/rfc/RFC-038-operator-tenant-management.md#7-acceptance-tests). Those that guard isolation: CI-1 and CI-2 (the list role reads only its columns; `nava_onboard` and `nava_app` see no more than before), CI-3 (all nine state pairs), CI-6 (a held workflow completes once, through the real guard), CI-12 (neither realm's tokens work on the other's API) and CI-14 (`nava-onboard` cannot reach the Temporal screen).

## API test scenarios

All paths start `/api/v1/operator`. **Every row also tests** 401 with no token, 403 with a tenant token (a suspended tenant's too), 403 or 401 with a `nava`-realm token carrying the operator audience, and 501 on `nava-core`.

| Operation | Scenarios |
|---|---|
| `GET /tenants` | 200: pages with no gap or repeat, each filter, `provisioning` shown. 400: bad `limit` or `state`, unknown `after`. Writes nothing |
| `GET /tenants/{tenant}` | 200 with `ETag`; 404 |
| `PUT /tenants/{tenant}/state` | 200 each way, one audit entry; 200 retry writes nothing more; 404; 409 `provisioning`; 412 stale, state unchanged; 428; 422 bad reason, reference or domain, **another tenant's domain**, or `confirm_domain` on reactivate. Every refusal writes nothing. Suspending A leaves B working |
| `GET /tenants/{tenant}/audit` | 200 newest first, two tenants seeded, only its own; 400; 404 |
| `POST /tenants` (existing) | 409 replay on a suspended tenant, no Keycloak call |
| Any tenant route | 403 `tenant_suspended`; 401, unchanged, for a disabled user or unbound IdP of a suspended tenant |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| R1 (`AR-TICK-1479-01`) | A compromised `nava-onboard` reads every customer's name, domains and state. | Security & Multi-Tenancy Reviewer | It gains a tenant-facing route |
| R2 (`AR-TICK-1479-02`) | Work already running at suspension may finish, with no guaranteed limit. | Solution Architect | D23 is designed, or a security suspension must be instant |
| R3 (`AR-TICK-1479-03`) | A suspended customer's users can still sign in to Keycloak. | Security & Multi-Tenancy Reviewer | Another system accepts the `nava` realm's tokens |
| R4 (`AR-TICK-1479-04`) | Deadlines run on; overdue steps fire together. | Technical Lead | A contract excludes suspended time |
| R5 (`AR-TICK-1479-05`) | One operator alone can suspend any customer. Audited and alerted. | CTO | A second operator is hired |
| R6 (`AR-TICK-1479-06`) | Held workflows poll every 5 minutes: 10,000 is about 33 a second (calculated). | Technical Lead | Over 10,000 due at once |
| R7 (`AR-TICK-1479-07`) | In development, `operator-edge` gives `nava-onboard` a route to the internet. | Security & Multi-Tenancy Reviewer | A deployment cannot restrict its outbound traffic |

**AR-007 (the accepted risk of the Temporal screen's tunnel) now names `nava-onboard` too:** while the Temporal screen's tunnel is open, it may reach that screen through the host. CI-14 runs with the tunnel closed, so it does not show this.

## Rejected options

| Option | Why |
|---|---|
| Let `nava_onboard` list | **Isolation gap** (measured): `binding_onboard` relies on that role seeing one tenant, so a call for tenant A could bind tenant B. |
| A copied directory table; reading the audit log or Keycloak | The copy drifts (tenants edit their own name). The log misses older tenants. Keycloak does not know the state. |
| Cancel workflows, or stop the relay | Cancelling cannot be undone. Stopping the relay leaves running workflows going. |
| Disable the customer in Keycloak too | Two systems that can disagree. |
| A second operator to suspend | Locks out a one-operator installation; suspending is reversible. |
| Operator pages in the customer console; a new service | A shared origin or a proxy; one more thing to run for no added isolation. |
| A one-time code in the shared realm | Bypassed by any customer's IdP (measured). |

**Dissent:** none.

## Competitive Gate (ADR-008)

**Result:** N/A. Operator tooling: no axis, limit, API or configuration that tenants use changes, beyond the refusal a suspended tenant gets. Parity: I1–I9 unchanged.
