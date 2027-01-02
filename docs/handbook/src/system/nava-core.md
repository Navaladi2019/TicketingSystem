---
title: "nava-core"
section: system
status: delivered
sources: [compose.yaml, internal/consolebundle/consolebundle.go, cmd/nava-core/main.go, cmd/nava-core/deps.go, internal/platform/config/config.go, db/grants.yaml, internal/platform/portalsession/portalsession.go, internal/platform/config/portal.go, internal/server/externalaccess.go, docs/architecture/portal-session.md, cmd/nava-core/secrets.go, internal/server/adapters.go, internal/server/ai_models.go, docs/operator/ai-models.md]
adrs: [ADR-001, ADR-004-A1, ADR-013, ADR-017, ADR-023, ADR-012]
packages: [cmd/nava-core, internal/server, internal/consolebundle, internal/platform/portalsession]
invariants: [I2]
tests: [TestGetMeIgnoresSuppliedTenant, TestComposeAuditReaderDSNOnNavaCoreOnly, TestComposePublishesNoAdminPort, TestPathsOnAPortalAddress, TestPortalSessionSurvivesADatabaseFailure, TestOutsideUserRaisesTenTicketsAnHour, TestNavaCoreGetsPublicKeysOnly, TestAIConfigOfTheStack, TestLoadInstallation, TestGuestSessionEndsWithItsTicket, TestGuestSessionSurvivesAFailedCheck, TestOnlyAGuestPaysForTheTicketCheck, TestRunRefusesABadPortalCodeKey]
stories: [S85, S37, S72]
operations: [listAdapters, putAdapter, listAIModels, createAIModel, getAIModel, putAIModel, getAIModelOptions, getAISettings, putAISettings]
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

### Guests (S72)

[S72](../stories/s72.md), [ADR-017-E4](../adr/adr-017-e4.md).

- **One more query for a guest who has raised their ticket:** is it still live? If not, this session is deleted and the answer is 401. If the query fails, 503 and the session stays (`TestGuestSessionEndsWithItsTicket`, `TestGuestSessionSurvivesAFailedCheck`). Nobody else pays for it (`TestOnlyAGuestPaysForTheTicketCheck`).
- **One ticket each.** `createRecord` marks the guest as used in the ticket's own transaction. A second create is 409 `guest_ticket_exists`.
- **`getMe` tells a guest which ticket is theirs,** in `guest_ticket`. For everyone else the member is absent.
- **Three operations change a code:** `reissueGuestCode` and `revokeGuestCode` for staff who may write the ticket, `claimGuestTicket` for a signed-in customer ([the rules](../../../architecture/guest-tickets.md#replace-cancel-and-claim)).
- **It needs `NAVA_PORTAL_CODE_KEY`** whenever `NAVA_PORTAL_DOMAIN` is set, and doesn't start without it.

`nava.portal.requests` counts requests by `result`. Settings: [Run the support page](../operations/support-portal.md#once-per-installation).

## Connectors and stored secrets (S85)

[S85](../stories/s85.md) (TICK-1666, TICK-1667).

- **Connectors.** `nava-core` serves `GET /api/v1/adapters` and `PUT /api/v1/adapters/{key}` for a tenant's administrators. It checks the built-in list at start-up and doesn't start if the list is wrong ([Connectors](connectors.md)).
- **Secrets.** It can lock a customer's secret, never unlock one ([Stored secrets](../security/15-stored-secrets.md)). No route stores one yet.

| Setting | File |
|---|---|
| `NAVA_SECRETS_INBOUND_PUBLIC_FILE` | Public key of the `inbound` pair |
| `NAVA_SECRETS_OUTBOUND_PUBLIC_FILE` | Public key of the `outbound` pair |
| `NAVA_INBOUND_FINGERPRINT_PEPPER_FILE` | A random value of at least 32 bytes, for the hashes of requests that carry a secret |

- **Not set:** `nava-core` starts, but can't store that kind of secret. **Set but unusable:** it doesn't start, and the error names the setting.
- **Read once, at start-up.** After changing a file, recreate the container.
- **Which key is in use:** the gauge `nava.secrets.sealing_key` (Prometheus: `nava_secrets_sealing_key`) is 1, with the labels `pair` and `kek_id`, one line per loaded key.

## AI models and settings (S37)

[S37](../stories/s37.md) (PR #1643). `nava-core` serves the seven routes under `/api/v1/ai/` for a tenant's administrators ([AI models and settings](ai-models.md)). It never calls a model.

`NAVA_AI_CONFIG_FILE` names the operator's file with the regions, installation models and currency. Unset: none of them. A missing or wrong file stops the start, and the error names every wrong entry without its value. `nava-worker` must read the same file ([operator page](../../../operator/ai-models.md)). It is read once, at the start.

## Boundary it enforces

**I2.** The tenant never comes from the client. On a staff address it comes from the validated token through `tenant_identity_binding`; on a support address, from the session row the platform wrote. `TestGetMeIgnoresSuppliedTenant` proves the first, `TestPortalSessionNeverCrossesTenants` the second.

[Back to the system map](index.md)
