---
title: "nava-core"
section: system
status: delivered
sources: [compose.yaml, internal/consolebundle/consolebundle.go, cmd/nava-core/main.go, cmd/nava-core/deps.go, internal/platform/config/config.go, db/grants.yaml]
adrs: [ADR-001, ADR-004-A1, ADR-013]
packages: [cmd/nava-core, internal/server, internal/consolebundle]
invariants: [I2]
tests: [TestGetMeIgnoresSuppliedTenant, TestComposeAuditReaderDSNOnNavaCoreOnly, TestComposePublishesNoAdminPort]
---

The core API service: every tenant-facing `/api/v1` route. It is the only platform service with a published port.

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

## Boundary it enforces

**I2.** The tenant comes from the validated token through `tenant_identity_binding`, never from the client. `TestGetMeIgnoresSuppliedTenant` proves a supplied tenant is ignored.

[Back to the system map](index.md)
