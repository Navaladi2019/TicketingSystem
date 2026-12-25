---
title: "nava-core"
section: system
status: delivered
sources: [compose.yaml, internal/consolebundle/consolebundle.go, cmd/nava-core/main.go, cmd/nava-core/deps.go, internal/platform/config/config.go, db/grants.yaml, internal/platform/portalsession/portalsession.go, internal/platform/config/portal.go, internal/server/externalaccess.go, docs/architecture/portal-session.md]
adrs: [ADR-001, ADR-004-A1, ADR-013, ADR-017]
packages: [cmd/nava-core, internal/server, internal/consolebundle, internal/platform/portalsession]
invariants: [I2]
tests: [TestGetMeIgnoresSuppliedTenant, TestComposeAuditReaderDSNOnNavaCoreOnly, TestComposePublishesNoAdminPort, TestPathsOnAPortalAddress, TestPortalSessionSurvivesADatabaseFailure, TestOutsideUserRaisesTenTicketsAnHour]
---

The core API service: every tenant-facing `/api/v1` route. Its port is published on the host; the other platform service with one is [nava-onboard](nava-onboard.md).

| | |
|---|---|
| Networks | `default`, `internal` |
| Listeners | `:8080` public (`NAVA_HTTP_ADDR`), `:9090` admin with `/metrics`, `/healthz`, `/readyz` (`NAVA_ADMIN_ADDR`) |
| Host port | `127.0.0.1:18080` (`NAVA_CORE_PORT`); the admin port is never published (tunnel 19090) |
| DB roles | `nava_app` on pool `nava`; `nava_app` on pool `nava_alloc` (record-number allocator); `nava_audit_reader` on `nava` (the only service holding it). All through PgBouncer |
| Talks to | pgbouncer; keycloak (discovery, JWKS, health); temporal (readiness probe with the `nava-core` certificate); otel-collector |
| Introduced by | PLAN-001 T02 (TICK-51) |

`/readyz` follows PostgreSQL. It never runs migrations and answers the operator onboarding routes `501`: those live in [nava-onboard](nava-onboard.md).

## The console (S46)

When `NAVA_CONSOLE_ISSUER` is set, `nava-core` also serves the browser
console from files embedded in its binary (`internal/consolebundle`), on the
public listener, at every path outside `/api/`, `/embed/`, `/healthz`,
`/readyz` and `/metrics`, with the console's CSP. `NAVA_BUILD_ID` labels the
build for the app's reload guard. With the variable empty there is no
console. A missing or invalid bundle, or an issuer that is not a plain
`http`/`https` origin, stops `nava-core` at start-up. Details:
[The console](console.md#how-nava-core-serves-it).

`NAVA_FIRST_PARTY_CLIENTS` must hold the same list as on
[nava-onboard](nava-onboard.md#first-party-clients-s46).

## Portal addresses (S70)

[S70](../stories/s70.md) (TICK-1535, `internal/platform/portalsession`). With `NAVA_PORTAL_DOMAIN` set, `nava-core` also answers on every tenant's support address, for customers who signed in at [nava-portal](nava-portal.md). Off by default, and staff addresses don't change.

- **What it serves there:** `/api/v1` without the operator routes. `/` redirects to `/portal/`; anything else is 404.
- **Who gets in:** only the session cookie counts, never a token. One query checks the session and everything it depends on, on every request ([the checks](../security/14-outside-user-sign-in.md#enforcement-point)).
- **If the database is down,** the answer is 503 `retry_later` and the session stays.
- **Limits, per replica:** 20 requests a second from one network, 10 a second (burst 20) with one cookie, and 10 new tickets an hour per person. Past them, 429.
- **It also serves the administrator's routes** for settings, customer companies, invitations and people (TICK-1537). They work without a portal domain.

`nava.portal.requests` counts requests by `result`. Settings: [Run the support page](../operations/support-portal.md#once-per-installation).

## Boundary it enforces

**I2.** The tenant never comes from the client. On a staff address it comes from the validated token through `tenant_identity_binding`; on a support address, from the session row the platform wrote. `TestGetMeIgnoresSuppliedTenant` proves the first, `TestPortalSessionNeverCrossesTenants` the second.

[Back to the system map](index.md)
