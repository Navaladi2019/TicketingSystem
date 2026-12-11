---
type: rfc
id: RFC-038
title: "How the platform operator lists, suspends and sees tenants"
status: Draft (rev 0)
date: 2026-12-10
issue: TICK-1479
target_adr: ADR-016 (assumed next free number)
amends: "ADR-001 A.3 (one database role, two allow-listed policies); ADR-004-A3 (Task C read route, two detail fields)"
base: main @ 9c73b72a0
---

# RFC-038: how the platform operator lists, suspends and sees tenants

> **Invariant check: incomplete.** The issue has no project, and the project's description is empty, so no invariants are defined there. Checked against ADR-001 I1–I9 instead (section 8).
>
> RFC-038 and ADR-016 are assumed numbers: the highest in the repo are RFC-037 and ADR-015.

**What changes:** our team can list every customer, suspend one, reactivate it and see its history, from a web screen.
**Why:** today a customer can only be onboarded. Nothing can list customers or switch one off.
**What you'll see when it's done:** you sign in to a separate operator site, find a customer, type its email domain and suspend it. Its users are refused on their next click. Reactivating undoes this with no data lost.
**Codes used below:** I1 = tenant isolation. A.3 = ADR-001's list of database roles, with the only policies allowed to see across tenants (the **allow-list**). D23 = the data lifecycle design (TICK-38). RLS = PostgreSQL row-level security. D1–D12 = this RFC's decisions.

## 1. Summary

- **Listing can be done with no isolation gap.** A new read-only database role sees four columns of `tenants` and the email domains, and nothing else. No existing role or policy changes.
- **The obvious shortcut is a gap.** Letting `nava_onboard` list tenants breaks `binding_onboard`: bound to tenant A, it could then bind an organization to tenant B. Measured (section 9).
- **Suspending is one database update.** API access ends on the next request. Workflows hold at their next step. Keycloak and customer data are untouched, so reactivating is one update too.
- **Main trade-off:** a suspended customer's users can still complete the Keycloak sign-in page. They get a token that opens nothing.
- **Screens:** a separate web app served by `nava-onboard`. No new service, and no operator code in the customers' console.

## 2. Decisions

### Listing

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1 · role** | New login role `nava_tenant_list`, a member of nothing, held only by the `nava-onboard` process as a third pool with `default_transaction_read_only=on`. Grants: `SELECT (id, state, state_version, display_name, created_at)` on `tenants`, and `SELECT (tenant_id, domain)` on `tenant_email_domain`. Two policies `FOR SELECT TO nava_tenant_list USING (true)`: `tenants_list` and `email_domain_list`. Both join the A.3 allow-list and are pinned by the catalogue gate (15 entries become 17). | Policies for a different role cannot widen `nava_onboard`. This is the route ADR-001 D28 requires: "cross-tenant access goes only through allow-listed, role-scoped policies". The domains are there because `display_name` may be empty, and suspending the wrong customer is the main hazard. |
| **D2 · routes** | `GET /api/v1/operator/tenants` with `state`, `domain` (exact), `limit` (default 50, max 200) and `after` (a tenant id). Order: `created_at, id`. `GET /api/v1/operator/tenants/{tenant}` returns one, with `ETag` = `state_version`. **`provisioning` tenants are shown**, with their age. Neither route returns principals, records, limits, or the binding. Each call logs one line with the operator's subject. | Stuck onboardings (AR-036) become visible. `after` is a plain id, because `nava-onboard` must not hold `nava-core`'s cursor keys, and the id reveals only a row the operator may already read. |

### Suspending

| # | Decision | Why / what it prevents |
|---|---|---|
| **D3 · state** | `tenants.state` gains `suspended`. A `BEFORE UPDATE OF state` trigger allows only `provisioning→active`, `active→suspended` and `suspended→active`, and adds 1 to the new `state_version`. New `nava_onboard` policies: `tenants_suspend` and `tenants_reactivate`, own tenant only. | **The policies alone are not enough.** PostgreSQL ORs them, so `provisioning→suspended→active` would pass and skip onboarding (measured). The trigger closes it. |
| **D4 · route** | `PUT /api/v1/operator/tenants/{tenant}/state` with `If-Match` and `{state, confirm_domain, reason_code, reference?}`. `reason_code` is `nonpayment`, `security`, `customer_request` or `other`. `reference` is a ticket id, 64 characters at most from `[A-Za-z0-9._/-]`. The state change and its audit entry are one transaction as `nava_onboard`. | No free text, so no personal data reaches the log. |
| **D5 · API stop** | The resolver already reads `tenants.state` on every request and refuses anything but `active`. One change: a token that passes **every other check** and whose tenant is `suspended` gets **403 `tenant_suspended`**, not 401. The state check moves after the identity-provider and principal checks. Any other state stays 401 `tenant_unresolved`. | 403 does not send the console or a host backend into a sign-in loop (ADR-013-E4). Only a real member of the tenant learns that it is suspended. |
| **D6 · workflow stop** | Before running `NextStep` or `ApplyStep`, the worker reads its own tenant's state. If `suspended`, the activity returns a non-retryable `tenant_suspended` error. The interpreter catches that one error, runs a new activity `await_tenant_active` (unlimited retries, 5-minute maximum interval), then runs the same step again. `nava_worker` gains `SELECT (state)` on `tenants`, own tenant only. Every registered activity must be declared *held* or *exempt*; a test fails on an undeclared one. Exempt: audit sealing, field-index and schema jobs, `CloseWorkflowRef`. | A plain retryable error would use up the step's 10 attempts (about 6 minutes) and **fail every due workflow**. Repeating a step is safe: `ApplyStep` writes are keyed on workflow id and step (I7). The relay is not changed, so no outbox row reaches its 24-hour age limit because of a suspension. |
| **D7 · Keycloak untouched** | No organization, user or session is changed. | One atomic write instead of two systems that can disagree. Reactivation needs no repair. |

### Safety, audit, screens

| # | Decision | Why / what it prevents |
|---|---|---|
| **D8 · safety** | Typed confirmation: `confirm_domain` must be one of the tenant's domains, checked on the server; a tenant with none uses its id. One tenant per call. **No second operator**: suspending is reversible and deletes nothing. Suspending raises an alert. D23 must require two operators for deletion. | Stops a wrong-row click and a wrong-id script. A two-person rule would lock out a one-operator installation, which is what ships today. |
| **D9 · retries** | `If-Match` is required (428 without it), and `Idempotency-Key`, as on the other operator writes. A stale `If-Match` gives 412, except when the state is already the target and the version is exactly one higher: that is a retry, answered 200 with no write. | A delayed "suspend" cannot undo a later "reactivate". |
| **D10 · audit** | Each change writes one `platform_audit_log` `state_change` entry (ADR-004-A3). `TenantDetail` gains `reason_code` and `reference`. **Yes, the operator needs the read route:** `GET /api/v1/operator/tenants/{tenant}/audit`, newest first, read as `nava_onboard` with its existing policy. No new index: 12 ms after ten years, measured in ADR-004-A3. | Otherwise "who suspended this customer, and why" needs a database login. |
| **D11 · app** | A new workspace `operator-console/` (same stack and `@nava/ui` as ADR-013), built into `nava-onboard` and served at `/` on its own listener, same origin as its API. `nava-core` never embeds it, and ADR-013 D2's ban on operator calls in `console/` stays. Development: `nava-onboard` joins the `operator` network and publishes on `127.0.0.1` only. Production: reachable only from the operator's network, behind TLS, never from the customer ingress. | A script flaw in the customer console cannot reach operator powers: different origin, different client, different tokens. |
| **D12 · sign-in** | New public Keycloak client `nava-operator-web`: code flow with PKCE, no password grant, exact redirect URIs, audience `nava-operator-api`. Its own browser flow: password, **then a one-time code**, then a check for the `nava-operator` role; no SSO-cookie step. Tokens in memory only (ADR-013 D3). `ResolveOperator` is unchanged. `tools/realm-upgrade` adds the client to existing realms. | No operator token is issued silently from an existing customer session. Cost: reloading the page means signing in again. |

## 3. What a suspension stops

| Thing | Stops | What happens to it |
|---|---|---|
| API calls, existing tokens | **Next request** | 403 `tenant_suspended`. Tokens are not revoked; they are refused. |
| Requests already running | Within 30 s (server write timeout); an audit export, within 15 min | They finish. |
| Sign-in page | Does not stop (D7) | Keycloak signs the user in; the console then shows "Your organization's access is suspended. Contact your administrator." with a retry button. No reason is shown. |
| Embedded widget, integration accounts | Next request | 403. The widget shows "unavailable". |
| Workflows | Next step | Held, not cancelled. A step already running finishes, within 10 s. |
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

**What D23 can rely on:** 15 minutes after suspension, no request or workflow step of that tenant is running or can start, and system jobs still work. D23 adds its own transition out of `suspended`, ends the held workflows and cleans up Keycloak.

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

## 5. Screens (S65)

| Screen | Shows |
|---|---|
| Customers | Table: name, domains, state, created. Filter by state and domain. |
| Customer | State, history (D10), and Suspend or Reactivate. |
| Suspend dialog | Effects in plain words, reason, typed domain. |

## 6. Risks accepted

| # | Residual | Owner | Revisit when |
|---|---|---|---|
| R1 | A compromised `nava-onboard` reads every customer's name, domains and state. It could already onboard and bind tenants. | Security reviewer | The process gains a tenant-facing route |
| R2 | An export already running at suspension may stream for up to 15 min. | Solution Architect | A `security` suspension needs an instant stop |
| R3 | Suspended users can still sign in to Keycloak. | Security reviewer | Any second system accepts this realm's tokens |
| R4 | SLA clocks run on; overdue steps fire together at reactivation. | Technical Lead | A customer contract excludes suspended time |
| R5 | `nava-operator-cli` keeps its password grant with no second factor, and can call the new routes. | Security reviewer | Before the first production customer, or S62 moves to a browser sign-in |
| R6 | One operator can suspend any customer. Audited and alerted. | CTO | A second operator is hired |
| R7 | Publishing `nava-onboard` on the `operator` network gives it outbound internet access in development. | Security reviewer | A deployment cannot restrict its egress |

## 7. Acceptance tests

| # | Test | Catches |
|---|---|---|
| CI-1 | `nava_tenant_list` lists A and B, and gets `42501` on every other table, every other column and every write | Grant creep |
| CI-2 | With CI-1's policies in place, `nava_onboard` bound to A cannot see B or insert a binding for B; `nava_app` with no tenant sees 0 rows | Option B's gap |
| CI-3 | Every transition not in D3 fails, `provisioning→suspended` included; `state_version` cannot be set by any role | Skipping onboarding |
| CI-4 | One token: 200, suspend, 403 `tenant_suspended` on the next request, reactivate, 200. Tenant B unaffected throughout. Run for user, widget and integration tokens | D5 |
| CI-5 | Suspended tenant with a disabled user, unbound identity provider or foreign link: still 401, identical to an active tenant | State disclosure |
| CI-6 | Suspended past 10 attempts' worth of time: a due workflow does not fail, writes nothing, and completes once after reactivation. Tenant B's workflow runs meanwhile. Existing recorded histories replay | D6, I6, I7 |
| CI-7 | Every registered activity is declared held or exempt | A future activity escaping the hold |
| CI-8 | Suspend retried: one audit entry. Stale suspend after reactivate: 412, still active. Wrong domain: 422, nothing written | D8, D9 |
| CI-9 | Onboarding replay on a suspended tenant: 409, no Keycloak call, state unchanged | Accidental reactivation |
| CI-10 | Audit seal runs, and group sync removes a user, while suspended | Section 3 |
| CI-11 | Operator app calls only `/api/v1/operator/*`; `nava-core` serves neither the app nor the routes (501) | D11 |
| CI-12 | `nava-operator-web`: no token without the one-time code, without PKCE, for a non-operator, or silently from a live `nava-web` session | D12 |
| CI-13 | `TestConnectionBudgetFits` passes | Section 8 |

**API scenarios**

| Operation | Scenarios |
|---|---|
| `GET /operator/tenants` | 200 pages with no gap or repeat; each filter; `provisioning` shown; 400 bad `limit`, `state` or unknown `after`; 401; **403 tenant token, also from a suspended tenant**; 501 on `nava-core`; writes nothing |
| `GET /operator/tenants/{tenant}` | 200 + `ETag`; 404 unknown; 401; 403; 501 |
| `PUT /operator/tenants/{tenant}/state` | 200 both ways; 200 retry writes once; 404; 409 `provisioning`; 412; 428 missing `If-Match`; 422 each field; 401; 403 tenant token; 501; invalid input writes nothing |
| `GET /operator/tenants/{tenant}/audit` | 200 newest first, only that tenant's entries; 400; 404; 401; 403; 501 |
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

**Order:** S63 takes D1–D10; S65 takes D11–D12, after S63. D6 and D5 are independent of each other and of listing.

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

## 10. Not verified

| # | Assumption | How to settle | Who |
|---|---|---|---|
| V1 | Keycloak 26.8.1 accepts a per-client browser flow with a one-time code and no cookie step, with Organizations on | Spike, 2 h | Technical Architect |
| V2 | D6's catch-and-rerun replays cleanly against recorded histories | Existing replay tests on a prototype | Technical Architect |
| V3 | The shipped widget and SDK show a usable state on an unknown 403 | Read the code; adjust in S63 if not | Technical Architect |

If V1 fails: a separate operator realm, which changes `NAVA_OPERATORS` only. No other decision depends on it.

## 11. Open questions

None for the human. For reviewers:
- **Security:** are the email domains acceptable in D1's columns? Is R5 acceptable until production?
- **Postgres:** any objection to D3's trigger owning `state_version`?
