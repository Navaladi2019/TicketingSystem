---
type: rfc
id: RFC-038
title: "How the platform operator lists, suspends and sees tenants"
status: rev 1, final (approved by all four reviewers, 2026-12-10)
date: 2026-12-10
issue: TICK-1479
target_adr: ADR-016
amends: "ADR-001 A.3 (one database role, two allow-listed policies, signed off by the CTO); ADR-004-A3 (Task C read route, two detail fields, PA-4 (B) same-state update)"
base: main @ 9c73b72a0
---

# RFC-038: how the platform operator lists, suspends and sees tenants

> **Rev 1.** What changed and why is in [Response, round 1](#response-round-1), at the end.
>
> **Invariant check: incomplete.** The issue has no project, and the project's description is empty, so no invariants are defined there. Checked against ADR-001 I1–I9 instead (section 8).
>
> RFC-038 and ADR-016 are assumed numbers: the highest in the repo are RFC-037 and ADR-015.

**What changes:** our team can list every customer, suspend one, reactivate it and see its history, from a web screen.
**Why:** today a customer can only be onboarded. Nothing can list customers or switch one off.
**What you'll see when it's done:** you sign in to a separate operator site with a one-time code, find a customer, type its email domain and suspend it. Its users are refused on their next click. Reactivating undoes this with no data lost.
**Codes used below:** I1 = tenant isolation. A.3 = ADR-001's list of database roles, with the only policies allowed to see across tenants (the **allow-list**). D23 = the data lifecycle design (TICK-38). RLS = PostgreSQL row-level security. D1–D12 = this RFC's decisions.

## 1. Summary

- **Listing can be done with no isolation gap.** A new read-only database role sees four columns of `tenants` and the email domains, and nothing else. No existing role or policy changes.
- **The obvious shortcut is a gap.** Letting `nava_onboard` list tenants breaks `binding_onboard`: bound to tenant A, it could then bind an organization to tenant B. Measured (section 9).
- **Suspending is one database update.** API access ends on the next request. Workflows hold at their next step. Keycloak and customer data are untouched, so reactivating is one update too.
- **Main trade-off:** a suspended customer's users can still complete the Keycloak sign-in page. They get a token that opens nothing.
- **Screens:** a separate web app served by `nava-onboard`. No new service, and no operator code in the customers' console.
- **Operators move to their own Keycloak realm** (a separate set of accounts and login settings in the same Keycloak). In the shared realm, a customer's company login skips the one-time code (measured). Each operator is set up again once.

## 2. Decisions

### Listing

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1 · role** | New login role `nava_tenant_list`, a member of nothing, held only by the `nava-onboard` process as a third pool. Go opens every transaction on it read-only. Grants: `SELECT (id, state, state_version, display_name, created_at)` on `tenants`, and `SELECT (tenant_id, domain)` on `tenant_email_domain`. Two policies `FOR SELECT TO nava_tenant_list USING (true)`: `tenants_list` and `email_domain_list`. Both join the A.3 allow-list (15 entries become 17) and are pinned by the catalogue gate. **The CTO signed these off as listed here; any other column, table or write needs a new sign-off.** | Policies for a different role cannot widen `nava_onboard`. This is the route ADR-001 D28 requires: "cross-tenant access goes only through allow-listed, role-scoped policies". The domains are there because a tenant admin sets `display_name`, so it can be empty or copy another customer's name. |
| **D2 · routes** | `GET /api/v1/operator/tenants` with `state`, `domain` (exact), `limit` (default 50, max 200) and `after` (a tenant id). Order: newest first (`created_at DESC, id DESC`). `GET /api/v1/operator/tenants/{tenant}` returns one, with `ETag` = `state_version`. **`provisioning` tenants are shown**, with their age. Neither route returns principals, records, limits, or the binding. Each call logs one line with the operator's subject. | Stuck onboardings (AR-036) become visible. `after` is a plain id, because `nava-onboard` must not hold `nava-core`'s cursor keys, and the id reveals only a row the operator may already read. |

### Suspending

| # | Decision | Why / what it prevents |
|---|---|---|
| **D3 · state** | `tenants.state` gains `suspended`, and `tenants` gains `state_version bigint`. A `BEFORE UPDATE OF state, state_version` trigger allows only `provisioning→active`, `active→suspended` and `suspended→active`, and adds 1 to `state_version` itself. **Anything else, a same-state update included, raises `42501`.** New `nava_onboard` policies, own tenant only: `tenants_suspend` and `tenants_reactivate`. `nava_onboard` gains `SELECT (state_version)`. The catalogue gate pins the two policies, and **pins the trigger as present and enabled**. Roll forward only: the old state check rejects a suspended row. | **The policies alone are not enough.** PostgreSQL ORs them, so `provisioning→suspended→active` would pass and skip onboarding (measured). Only the trigger stops it, so the trigger must be pinned. `42501` is what the isolation suite accepts (`internal/tenancy/isolation/role_paths.go:367`). |
| **D4 · route** | `PUT /api/v1/operator/tenants/{tenant}/state` with `If-Match`.<br/>**Suspend:** `{state: "suspended", confirm_domain, reason_code, reference?}`, reason `nonpayment`, `security`, `customer_request` or `other`.<br/>**Reactivate:** `{state: "active", reason_code, reference?}`, reason `payment_received`, `incident_resolved`, `customer_request` or `other`. No domain.<br/>`reference` is a ticket id, 64 characters at most from `[A-Za-z0-9._/-]`. The state change and its audit entry are one transaction as `nava_onboard`. | No free text, so no personal data reaches the log. Reactivating stays quick, to undo a wrong suspend. |
| **D5 · API stop** | The resolver already reads `tenants.state` on every request and refuses anything but `active`. One change: a token that passes **every other check** and whose tenant is `suspended` gets **403 `tenant_suspended`**, not 401. The state check moves after the identity-provider and principal checks. The resolver returns a new error, `identity.ErrTenantSuspended`. `internal/platform/auth/auth.go` maps it to 403, `operatorAuth` treats it as a tenant token, and the identity contract test covers it. Any other state stays 401 `tenant_unresolved`. `api/errors.yaml` gets the code with the fixed text *"Your organization's access is suspended. Contact your administrator."* | 403 does not send the console or a host backend into a sign-in loop (ADR-013-E4). Only a real member of the tenant learns that it is suspended. An unmapped error would become a 500. |
| **D6 · workflow stop** | Before running `NextStep` or `ApplyStep`, the worker reads its own tenant's state. If `suspended`, the activity returns a non-retryable `tenant_suspended` error. The interpreter catches that one error, runs a new activity `await_tenant_active`, then runs the same step again. `await_tenant_active` returns the same error type as **retryable** while suspended, with a 5-minute maximum interval and `MaximumAttempts` set to 2³⁰ explicitly. **The type joins the worker guard's list (`failureTypeAllowed` in `internal/workerguard/results.go`) as a constant with fixed text.** `nava_worker` gains `SELECT (state)` on `tenants`, own tenant only. Every registered activity must be declared *held* or *exempt*; a test fails on an undeclared one. Exempt: `await_tenant_active`, audit sealing, field-index and schema jobs, `CloseWorkflowRef`. **All workers are upgraded before the state route is turned on.** | Without the guard entry the guard rewrites the error, the interpreter never sees it, and **every due workflow fails for good** (measured); with it, a 24-hour hold ended in 1 write and 0 alerts. A plain retryable error would use up the step's 10 attempts. Repeating a step is safe: `ApplyStep` writes are keyed on workflow id and step (I7). The relay is not changed, so no outbox row reaches its 24-hour age limit because of a suspension. |
| **D7 · Keycloak untouched** | Suspending changes no organization, user or session. | One atomic write instead of two systems that can disagree. Reactivation needs no repair. |

### Safety, audit, screens

| # | Decision | Why / what it prevents |
|---|---|---|
| **D8 · safety** | **Suspend:** typed confirmation. `confirm_domain` must be one of the tenant's domains; a tenant with none uses its id. `nava_onboard` checks it inside the tenant's transaction, so row-level security scopes the check; it gains `SELECT (domain)` on `tenant_email_domain`. **Reactivate:** a confirmation in the app that warns overdue steps will fire together; no typed domain. One tenant per call. **No second operator**: both directions are reversible and delete nothing. Suspending raises an alert. D23 must require two operators for deletion. | Stops a wrong-row click and a wrong-id script. A two-person rule would lock out a one-operator installation, which is what ships today. |
| **D9 · retries** | `If-Match` is required (428 without it). There is no `Idempotency-Key` on this route. A stale `If-Match` gives 412, except when the state is already the target and the version is exactly one higher: that is a retry, answered 200 with no write. | A delayed "suspend" cannot undo a later "reactivate". |
| **D10 · audit** | Each change writes one `platform_audit_log` `state_change` entry (ADR-004-A3). `TenantDetail` gains `reason_code` and `reference`. **Yes, the operator needs the read route:** `GET /api/v1/operator/tenants/{tenant}/audit`, newest first with a `LIMIT`, read as `nava_onboard`. Its policy there sees every entry, so the query filters on `subject_type = 'tenant'` and `subject_key`. No new index: 13 ms at 100,000 entries, measured. | Otherwise "who suspended this customer, and why" needs a database login. |
| **D11 · app** | A new workspace `operator-console/` (same stack and `@nava/ui` as ADR-013), built into `nava-onboard` and served at `/` on its own listener, same origin as its API, with ADR-013 D4's Content-Security-Policy. `nava-core` never embeds it, and ADR-013 D2's ban on operator calls in `console/` stays. Development: `nava-onboard` joins **a new network of its own, `operator-edge`**, and publishes on `127.0.0.1` only. It never joins `operator`. Production: reachable only from the operator's network, behind TLS, never from the customer ingress. | A script flaw in the customer console cannot reach operator powers: different origin, client and tokens. The `operator` network holds the Temporal UI, which asks for no login and can end any tenant's workflows. |
| **D12 · sign-in** | **A separate Keycloak realm, `nava-operators`, in the same Keycloak.** It has no customer logins, no organizations and none of the `nava` realm's service accounts. Brute-force lock is on.<br/>**Clients:** a new public `nava-operator-web` (code flow with PKCE, no password grant, exact redirect URIs), and `nava-operator-cli`, moved here. **Both require password and one-time code**, and both check the `nava-operator` role.<br/>**Trust:** only `nava-onboard` trusts the new issuer; `nava-core` never does. `nava-onboard` refuses to start if an entry in `NAVA_OPERATORS` uses the customers' issuer. Tenant bindings keep the `nava` issuer.<br/>**New operators:** set up the one-time code first; only then is their account added to `NAVA_OPERATORS`.<br/>Tokens in memory only (ADR-013 D3). | In the shared realm, Keycloak offers every customer's company login on the operator's page and skips the code and the role check (measured). A stolen `nava-platform` secret could also reset an operator's password there (AR-030). Cost: reloading the page means signing in again, and waiting up to 30 s because a code works once. |

**Moving operators to the new realm** (once per installation, before the state route is turned on):
1. Import the realm file. Development and production each get one.
2. Create each operator and have them set up their code.
3. **Finish stuck onboardings first.** A tenant's id is derived from the operator's Keycloak id, which changes, so a retry after the move would start a second tenant. D2's list shows what is stuck. One that cannot be finished stays stuck (AR-036), and its domains stay claimed.
4. Switch `NAVA_OPERATORS` and the trusted issuers.
5. `tools/realm-upgrade` removes the operator role, user and clients from `nava`.

Audit entries written before the move keep the old operator id. Tests and acceptance kits that fetch an operator token must send a code. The development realm lets a code be reused so they need not wait 30 s; a test pins that off in the production file.

## 3. What a suspension stops

| Thing | Stops | What happens to it |
|---|---|---|
| API calls, existing tokens | **Next request** | 403 `tenant_suspended`. Tokens are not revoked; they are refused. |
| Requests already running | **No guaranteed limit** for ordinary requests | They finish, usually in seconds. The 30 s write timeout does not cancel a running handler. An audit export is cut off at 15 min. |
| Sign-in page | Does not stop (D7) | Keycloak signs the user in. The console then shows the suspended screen (section 5). |
| Embedded widget, integration accounts | Next request | 403. The widget shows the error's fixed text (D5) and keeps what the user typed. |
| Workflows | Next step | Held, not cancelled. A step already running finishes; no guaranteed limit. |
| Timers, SLA clocks | They keep running | A timer that expires is acted on at reactivation. **Clocks do not pause**, so overdue work runs then, all at once. |
| Inbound events (ADR-011, not built) | When built: next delivery | After verifying the caller, same 403. An unverified caller gets the usual answer. |
| User and group sync, purge, audit sealing | Never | People removed during a suspension are still removed. The audit chain stays verifiable. |

**Reactivating:** API at the next request; held workflows within 5 minutes. No data is changed by either direction except `state` and `state_version`.

```mermaid
stateDiagram-v2
  [*] --> provisioning
  provisioning --> active: onboarding completes
  active --> suspended: operator suspends
  suspended --> active: operator reactivates
  suspended --> removal: later, D23
```

**Onboarding replayed on a suspended tenant** returns 409 `tenant_suspended` and changes nothing. Today it would go on to Keycloak, because it treats every state but `active` as unfinished.

**Other operator actions on a suspended tenant:** changing limits and field promotion still work. Registering an integration client and repairing the auditors group are refused, as today; reactivate first.

**What D23 can rely on:** once suspended, no *new* request or workflow step of that tenant starts, and system jobs still work. **It cannot rely on running ones having ended.** D23 must block late writes in the database before it deletes. It also adds its own transition out of `suspended`, ends the held workflows and cleans up Keycloak.

## 4. Options considered

**Listing**

| Option | Verdict |
|---|---|
| **A. A new list-only role** | **Chosen** (D1). |
| B. Let `nava_onboard` list (`USING (true)`) | **Rejected: isolation gap.** Several onboarding policies ask "is this tenant provisioning?" through that role's own view of `tenants`. `binding_onboard` has no other check, so widening the view lets a call bound to A bind B. |
| C. A copied directory table | Rejected. `display_name` is changed by the tenant's own admin, so the copy would drift. |
| D. Read `platform_audit_log` or Keycloak | Rejected. The log has no entries for tenants onboarded before it (R-A3-4). Keycloak does not know `tenants.state`. |

**Stopping workflows**

| Option | Verdict |
|---|---|
| **A. Hold at the next step** | **Chosen** (D6). |
| B. Cancel or terminate | Rejected. Cannot be undone. |
| C. Relay stops dispatching | Rejected. Running workflows and timers go on, and `nava_relay` would need to read `tenants` across tenants. |
| D. Wait inside every workflow before each step | Rejected. Adds history events to every run, suspended or not, and needs versioning for running workflows. |

**Screens**

| Option | Verdict |
|---|---|
| **A. A separate app served by `nava-onboard`** | **Chosen** (D11). |
| B. Pages in the customer console | Rejected. `nava-core` would have to proxy operator calls or the two would share an origin. |
| C. A new service | Rejected: one more thing to ship and run, for no isolation beyond A. |

**Sign-in stop:** also disabling the Keycloak organization was rejected (D7).

## 5. Screens

**Operator app (S65, TICK-1482)**

| Screen | Shows |
|---|---|
| Customers | Newest first: name as plain text ("Unnamed customer" if empty), domains beside it, state, created, copyable id. `provisioning` rows show their age, with Suspend disabled ("Finish onboarding first"). Filter by state and exact domain. "Show more". |
| **Onboard tenant** | A form on the existing `POST /api/v1/operator/tenants`, with its existing `Idempotency-Key` kept across retries, and field errors for 409 `domain_claimed` and 422 `invalid_idp_config`. Field detail is TICK-1482's. |
| Customer | State, history (D10), and Suspend or Reactivate. Empty history says so; entries from before ADR-004-A3 do not exist. |
| Suspend dialog | Effects in plain words, reason, reference, and the domain to type, shown in the dialog (the first, or the id if none). Paste allowed. |
| **Reactivate dialog** | Warns: *"Timers and deadlines kept running. Overdue steps will all fire now."* Reason, reference. No typed domain. |

A 412 in either dialog says someone else changed this customer, offers "Reload latest state", and keeps what was typed.

**Customer console (S63, TICK-1480).** On **any** 403 `tenant_suspended`, at sign-in or mid-session, the console clears its cached tenant data and shows one full-screen page with D5's text and no reason. **Retry** calls `/me` again, so reactivation needs no new sign-in. **Sign in with another account** is the second button. Today it says "This account has no access here" or "Check your connection", both wrong.

## 6. Risks accepted

| # | Residual | Owner | Revisit when |
|---|---|---|---|
| R1 | A compromised `nava-onboard` reads every customer's name, domains and state. It could already onboard and bind tenants. | Security reviewer | The process gains a tenant-facing route |
| R2 | A request or step already running at suspension may finish, and has no guaranteed limit. An export may stream for up to 15 min; it holds only that tenant's own audit log. | Solution Architect | D23 is designed, or a `security` suspension needs an instant stop |
| R3 | Suspended users can still sign in to Keycloak. | Security reviewer | Any second system accepts this realm's tokens |
| R4 | SLA clocks run on; overdue steps fire together at reactivation. | Technical Lead | A customer contract excludes suspended time |
| R5 | One operator can suspend any customer. Audited and alerted. | CTO | A second operator is hired |
| R6 | Held workflows poll every 5 min: 10,000 held is about 33 polls a second (calculated, not measured). | Technical Lead | A customer with over 10,000 workflows due at once |

## 7. Acceptance tests

| # | Test | Catches |
|---|---|---|
| CI-1 | `nava_tenant_list` lists A and B, and gets `42501` on every other table, every other column and every write | Grant creep |
| CI-2 | With CI-1's policies in place, `nava_onboard` bound to A cannot see B or insert a binding for B; `nava_app` with no tenant sees 0 rows | Option B's gap |
| CI-3 | All nine state pairs: only D3's three pass, the rest raise `42501`; `state_version` cannot be set alone, even by a superuser; the catalogue gate fails if the trigger is missing or disabled. Replaces ADR-004-A3 PA-4 (B)'s "`SET state = state` commits" | Skipping onboarding |
| CI-4 | One token: 200, suspend, 403 `tenant_suspended` on the next request, reactivate, 200. Tenant B unaffected throughout. Run for user, widget and integration tokens | D5 |
| CI-5 | Suspended tenant with a disabled user, unbound identity provider or foreign link: still 401, identical to an active tenant | State disclosure |
| CI-6 | Through the real worker guard: a workflow held for 24 simulated hours completes once after reactivation, with 1 write and 0 guard alerts. Tenant B's workflow runs meanwhile. All recorded histories replay, and a held run is added to them | D6, I6, I7 |
| CI-7 | Every registered activity is declared held or exempt | A future activity escaping the hold |
| CI-8 | Suspend retried: one audit entry. Stale suspend after reactivate: 412, still active. Wrong domain, or **another tenant's** domain: 422, nothing written | D8, D9 |
| CI-9 | Onboarding replay on a suspended tenant: 409, no Keycloak call, state unchanged | Accidental reactivation |
| CI-10 | Audit seal runs, and group sync removes a user, while suspended | Section 3 |
| CI-11 | Operator app calls only `/api/v1/operator/*`; `nava-core` serves neither the app nor the routes (501) | D11 |
| CI-12 | No operator token, from either client, without the code, without PKCE (web), for a non-operator, or silently from a live customer session. **The operator realm has no identity provider**, in both realm files. Repeated wrong codes lock the account. A `nava` realm token carrying the operator audience and role is refused by `nava-onboard`; `nava-core` refuses an operator-realm token | D12 |
| CI-13 | `TestConnectionBudgetFits` passes | Section 8 |
| CI-14 | `temporal_operator_reach.sh`, extended to probe from `nava-onboard`: it cannot reach the Temporal UI | D11 |
| CI-15 | Console: 403 `tenant_suspended` at sign-in and mid-session gives the suspended page, no tenant data left on screen, no redirect loop; Retry works after reactivation. Widget: shows the fixed text, keeps the form | D5, section 5 |

**API scenarios**

| Operation | Scenarios |
|---|---|
| `GET /operator/tenants` | 200 pages with no gap or repeat; each filter; `provisioning` shown; 400 bad `limit`, `state` or unknown `after`; 401; **403 tenant token, also from a suspended tenant**; 501 on `nava-core`; writes nothing |
| `GET /operator/tenants/{tenant}` | 200 + `ETag`; 404 unknown; 401; 403; 501 |
| `PUT /operator/tenants/{tenant}/state` | 200 both ways; 200 retry writes once; 404; 409 `provisioning`; 412; 428 missing `If-Match`; 422 each field, and `confirm_domain` sent on reactivate; 401; 403 tenant token; 501; invalid input writes nothing |
| `GET /operator/tenants/{tenant}/audit` | 200 newest first, only that tenant's entries (two tenants seeded); 400; 404; 401; 403; 501 |
| Any tenant route | 403 `tenant_suspended` |

## 8. Invariants and cost

| # | Effect |
|---|---|
| I1 | One more role-scoped, allow-listed read (D1). No existing policy widened; CI-2 proves it. **No isolation gap.** |
| I2 | Unchanged. The path's tenant id is the operator's target, as on the existing limits route. |
| I3 | The new role owns nothing, belongs to nothing, and cannot write. |
| I4, I7 | `If-Match`, and retries that write once (D9). |
| I5 | Suspension refuses before authorization; CI-5 keeps the refusal uniform. |
| I6 | No new way to start or signal a workflow. The new interpreter branch is reached only by an error old histories cannot contain. |
| I8, I9 | Unchanged. |

**Connections:** PgBouncer gives an unlisted role 20 server connections. The stack uses 238 of 247, so that would overflow. `nava_tenant_list` gets `pool_size=2` (total 240).

**Competitive Gate (ADR-008):** N/A. Operator tooling; no tenant-facing axis changes.

**Order.**
- **S63 (TICK-1480):** D1–D10, the console change, and D12's realm with `nava-operator-cli`. Inside it: list route, then realm move and worker upgrade, then the state route.
- **S65 (TICK-1482):** D11 and `nava-operator-web`, after S63.
- **S62 (TICK-1476)** does not wait. Its command will need to ask for a one-time code once S63 moves the realm.

## 9. Evidence

Desk spike, throwaway `postgres:16.10`, reduced copies of the real policies:

```text
T1 today: nava_onboard on tenant 1 binds tenant 2     -> ERROR row-level security   (safe)
T2 option B, USING (true) TO nava_onboard, same       -> INSERT 0 1                 (GAP)
T3 D1: list role reads 3 tenants                      -> 3 rows
       reads an ungranted column / updates / reads binding -> permission denied (each)
       nava_onboard on tenant 1 binds tenant 2        -> ERROR row-level security   (still safe)
       nava_app with no tenant                        -> 0 rows
T4 D3 policies, no trigger: provisioning->suspended->active -> UPDATE 1, UPDATE 1   (GAP)
T5 D3 with trigger: provisioning->suspended           -> refused
       active->suspended->active                      -> UPDATE 1, UPDATE 1
       active->provisioning                           -> refused
       on tenant 1, suspend tenant 3                  -> UPDATE 0
```

Read in the code, not run: the resolver reads state per request with no cache (`internal/identity/pgstore/pgstore.go`, `internal/identity/keycloak/keycloak.go:224`); the interpreter's retry cap (`internal/workflow/interp/workflow.go:25`); `ApplyStep`'s key (`internal/workflow/interp/activities.go:312`); the pool budget (`docs/budgets.md`).

**Round 1 measurements** (Technical Architect and Postgres reviews on TICK-1479, 2026-12-10; code in `rfc-038-spike-code.txt` there):

| Claim | Result |
|---|---|
| V1: one-time code in the shared realm | **Failed.** A customer's login got an operator-audience token with no code. A separate realm passed, and locks after repeated wrong codes. |
| V2: D6 replay | **Passed.** All 8 recorded histories replay. Needs the guard entry. |
| V3: widget, SDK, console | Widget and SDK show the server's text. The console is misleading; section 5 fixes it. |
| D3, D1 on PostgreSQL 16.10 | All 9 pairs, concurrent suspends and every ungranted read behave as written. |
| List cost | 8.7 ms for a 200-row page at 10,000 tenants. No new index. Plain join. |

## 10. Not verified

| # | Assumption | How to settle | Who |
|---|---|---|---|
| V4 | `nava-onboard` fetches keys for two issuers through its back channel | The first integration test in S63 | Implementer |
| V5 | The order in D6's rollout: an old worker does not hold, and cannot replay a run that was held (inferred) | Covered by upgrading workers first | Implementer |

## 11. Open questions

None.

## Response, round 1

**Blocking**

| Item | Answer |
|---|---|
| **B1, S1** · operator sign-in | **Accepted.** D12 is now a separate realm meeting all five of Security's conditions. The move's real cost is listed after D12. |
| **B2** · workflow hold | **Accepted.** D6 adds the type to the guard's list and makes the poll retryable with it. |
| **S2** · network | **Accepted.** D11 uses its own network; CI-14 probes it. |
| **U1** · suspended users | **Accepted.** Console change assigned to S63; fixed text in D5; widget wording corrected. |
| **U2** · reactivate | **Accepted** with the CTO's ruling: own reasons, a warning, no typed domain. |
| **U5** · onboard screen | **Accepted.** Section 5; detail in TICK-1482. |

**Required text:** P1 (`42501`, same-state refused) and P2 (pinned) in D3; P3 in D3's grants; S3 in section 3 and R2.

**Non-blocking**

| Item | Answer |
|---|---|
| N1, N2, N3 | Accepted, part of S1 (D12). R5 of rev 0 is closed. |
| N4 | Accepted: D12's cost. |
| N5 | Accepted: workers first (D6); held run in CI-6. |
| N6 | Accepted: D5. |
| N7, S4 | Accepted, per the CTO: `nava_onboard` checks (D8). |
| N8, P5 | P5, per the CTO: read-only from Go. `ALTER ROLE` declined. |
| P4 | Declined, per the CTO: S4 instead. |
| P6 | Accepted: the trigger also fires on `state_version`. |
| P7 | Accepted: roll forward only (D3). |
| P8 | Accepted, per the CTO (D9). |
| P9 | Accepted: section 3. |
| S5 | Accepted: D10. |
| S6, U8 | Accepted: section 5; CSP in D11. |
| U3 | Accepted: one domain shown, paste allowed. The server still accepts any of the tenant's domains. |
| U4 | Accepted: section 5. |
| U6, U10 | Accepted as build rules for TICK-1482. |
| U7 | Accepted: section 5; newest first in D2. |
| U9 | Accepted: section 5; the rendering detail is TICK-1482's. |
