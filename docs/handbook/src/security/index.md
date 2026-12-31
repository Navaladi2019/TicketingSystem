---
title: "Security and tenant isolation"
section: security
status: delivered
sources: [docs/security/isolation-suite.md, docs/security/accepted-risks.md, internal/tenancy/isolation/registry.go, docs/adr/ADR-001-platform-blueprint.md]
evidence: [docs/acceptance/s9-evidence/isolation-report-ci2-ci8.md, docs/acceptance/s9-evidence/isolation-report-ci10.md]
adrs: [ADR-001, ADR-001-A1, ADR-004]
invariants: [I1, I2, I3, I5]
stories: [S2, S3]
packages: [internal/tenancy/isolation]
tests: [TestCI2EveryRoleEveryTenantTable, TestRegisteredPaths, TestFixturesMakeTheSuiteFail, TestStackPathsExist]
---

## Threat model

The attacker holds a **valid token for one tenant** (tenant A), and wants a
row, a field, an id or a workflow of another tenant (tenant B). Variants of
the same attacker hold tenant A's admin rights, tenant A's external IdP, or
one stolen platform credential (a database login or a Temporal certificate).
Every page in this section answers the same question for one layer: **which
request would get tenant A something of tenant B's, and what stops it?**

The pages follow a request from the edge to storage and then to what leaves
the system. Each one states the boundary, the enforcement point in the code
on `main`, the tests that prove it, the fixture or mutation that shows each
test can fail, and the accepted risks that apply to that layer.

```mermaid
flowchart TD
  T[1 Token<br/>RS256, iss, aud, exp, typ] --> R[2 Tenant resolution<br/>issuer + org binding, never the request]
  R --> X[3 Transaction<br/>InTenantTx, SET LOCAL, PgBouncer]
  X --> D[4 Database<br/>RLS FORCE, roles and grants]
  X --> O[6 Opaque tokens<br/>cursors, idempotency keys]
  D --> W[5 Temporal<br/>workflow id, workerguard, Authorizer]
  S[14 Outside-user sign-in<br/>support address, code, session cookie] --> X
  R --> I[7 Identity boundary<br/>deprovisioning, no self-service escalation]
  D --> A[9 ACL and masks on reads<br/>read, list, explain, errors]
  D --> K[15 Stored secrets<br/>locked values, key files]
  D --> E[8 Exports and erasure]
  E --> C[10 Audit chain<br/>offline nava audit verify]
```

## Pages

| # | Layer | Page |
|---|---|---|
| 1 | Token validation | [Token](01-token.md) |
| 2 | Tenant resolution | [Tenant resolution](02-tenant-resolution.md) |
| 3 | Tenant transaction | [Transaction](03-transaction.md) |
| 4 | Database floor | [Database](04-database.md) |
| 5 | Temporal | [Temporal](05-temporal.md) |
| 6 | Cursors and idempotency keys | [Opaque tokens](06-opaque-tokens.md) |
| 7 | Identity boundary and deprovisioning | [Identity boundary](07-identity-boundary.md) |
| 8 | Audit export and erasure | [Exports and erasure](08-exports-erasure.md) |
| 9 | Record ACL and field masks on the read side | [ACL and masks on reads](09-acl-masks-read.md) |
| 10 | Audit hash chain | [Audit chain](10-audit-chain.md) |
| 11 | Host apps: client gate and origin check | [Host apps](11-host-apps.md) |
| 12 | Integration principals: closed, and what keeps them closed | [Integration principals](12-integration-principals.md) |
| 13 | Console sign-in: PKCE, memory-only tokens, logout in every tab | [Console sign-in](13-console-sign-in.md) |
| 14 | Outside users: support address, emailed code, company sign-in, session cookie | [Outside-user sign-in](14-outside-user-sign-in.md) |
| 15 | Customers' stored passwords and keys: who can lock, unlock and rotate | [Stored secrets](15-stored-secrets.md) |
| | Every accepted risk | [Accepted-risk register](accepted-risks.md) |

## How isolation is proven

The isolation suite (`internal/tenancy/isolation`, `make isolation`, ADR-001
Annex B CI-2) seeds tenants A and B and runs every role against every tenant
table, plus registered SQL, HTTP, DB, API and stack paths, as tenant A against
tenant B's data. Its fixtures each break one control and must turn a PASS line
into a FAIL, so a suite that cannot fail is caught. The full description is
[isolation-suite.md](../../../security/isolation-suite.md).

## Coverage

Quoted from `Coverage()` in `internal/tenancy/isolation/registry.go`, at the
commit in this page's footer (the security-relevant ids; the function also lists the ADR-004-A1 reader cases):

| ADR test id | Coverage |
|---|---|
| CI-2 | full: generic checks on every tenant table; forged-tenant HTTP paths (T17); the forged write on POST /api/v1/records/incident, StoredUnderA (P3-18) |
| CI-8 | full: the record routes' byte-identical 404 on GET, PATCH and history, stale If-Match 412, and (e)/(f) (TICK-87); cursor cases from T23; idempotency cases from T22; the masked-field filter 400 (d) and the S10 attack rows on the record ACL, masks, admin routes and explainer (P3-37) |
| CI-9 | full: nava_relay, nava_purge, nava_onboard and nava_backup reach (T12); nava_backup through T08's pg_hba cases |
| T26 | full: deprovisioning within D-P9's 10 minutes and the Epic 03 identity boundary (TICK-82); cases 1, 2, 6 and 8 run here, cases 3, 4, 5 and 7 need the real Keycloak and run in make stack-test-identity |
| CI-A4 | full (ADR-004, P5-19, P5-42): audit_log through the parent, its DEFAULT partition, audit_chain_head and record_write_keys as every runtime role, with no tenant and with onboarding's pinned policies; GET /api/v1/audit/entries and record history for tenant B's admin, auditor and agent. export, stubs, reseed and erasure (P5-42, TICK-447): TestCIA4* in internal/server (make test-integration), tenant B against tenant A through the real handler, sealer, verifier and nava_erasure |
| CI-A5 | full (ADR-004, P5-19, P5-42): table bytes of audit_log and entity_definition_versions after record and S8 canaries, the controls uncompressed and under 1,900 bytes stored; export bytes in TestCIA5ExportBytesCarryNoCanary in internal/server (P5-42, make test-integration) |
| CI-10 | full (P3-42, CTO ruling on TICK-88, 2026-11-01): (f) the start key is per tenant, here; (a)–(e) are TestCI10_* in internal/records/pipeline, (g) the signal ping-pong between two runs on R stopped at depth 9 is TestCI10_G_SignalPingPongBetweenTwoRunsStopsAtDepth9 there, through the real EventSink, and the outbox depth limit is TestCI10_* in internal/outbox, all against real PostgreSQL in make test-integration |

### Staff can't create a sign-in to tickets (ADR-007-A3)

These gates run in other suites, not in `Coverage()`. The attacks and all their tests are on [integration principals](12-integration-principals.md#proving-tests).

| Gate | It fails when | Where |
|---|---|---|
| CI-N1 | Registering `kind: integration` is anything but 422, or writes something | `internal/server` |
| CI-N2 | A database role can add an active integration account or revive a retired one | `internal/db/dbtest` |
| CI-N3 | The migration leaves an account active or unlogged; an old token still works; a client left in Keycloak isn't reported | `internal/db/dbtest`, `internal/groupsync`; `internal/identitystack` with real Keycloak, only with the label `ci:full`, in the daily run or in a manual one |
| CI-N4 | A retired account reads a ticket | `internal/server` |
| CI-N5 | A retired id can be registered as a host app, or a host app's client has a service account | `internal/server`, `internal/identity/keycloak` |
| CI-N6 | An operator operation doesn't say whether it hands out a sign-in, or its answer can hold a secret. Three operations are listed as open until ADR-007-A4 is built | `api` |

On the S21 story branch (`TICK-739/filterable-fields`, not yet on `main`) six
more paths are registered for filterable fields: rows 1, 3, 3b, 4 and 5 under
CI-2 and row 2 under CI-8. All six run, including row 3b (TICK-975), which
drives the real coordinator and backfill. They are listed on the [S21 story
page](../stories/s21.md#attack-paths).

On the S12 story branch (`TICK-338/comments-notes-links`, not yet on
`main`) seven more paths are registered for comments, work notes and links:
rows S12 1 and 4 under CI-2, rows 2, 3, 5, 6 and 7 under CI-8. All seven run.
They are listed on [ACL and field masks](09-acl-masks-read.md#comments-work-notes-and-links-s12-story-branch).

The committed report is
[isolation-report-ci2-ci8.md](../../../acceptance/s9-evidence/isolation-report-ci2-ci8.md)
and [isolation-report-ci10.md](../../../acceptance/s9-evidence/isolation-report-ci10.md),
recorded on 2026-11-02 at `fd74f548`. It predates S10's P3-37 registrations,
so it still shows CI-8 as partial; the table above is what `main` reports.

## Accepted risks

Every risk the project has knowingly accepted is in the
[register](accepted-risks.md), rendered from
[`docs/security/accepted-risks.md`](../../../security/accepted-risks.md). Each
layer page lists the rows that apply to it.
