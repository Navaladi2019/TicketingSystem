---
title: "Registering a host app"
section: operations
status: delivered
sources: [api/paths/operator.yaml, api/paths/embedding-clients.yaml, internal/server/operator_embedding.go, internal/server/embeddingclients.go, internal/identity/keycloak/hostclient.go, compose.yaml, .env.example, docs/acceptance/S23/tools/kit.mjs, docs/acceptance/S23/README.md]
adrs: [ADR-007, ADR-007-A1, ADR-007-A3]
stories: [S23, S24]
operations: [registerEmbeddingClient, getEmbeddingClient, putEmbeddingClient]
tables: [embedding_client_registry, embedding_client, platform_audit_log]
---

How an operator registers a **host app** (another web application that calls the API from its own pages with the user's token) and how a tenant admin switches it on. The security model is on the [host apps](../security/11-host-apps.md) page.

## Before you start

- `NAVA_FIRST_PARTY_CLIENTS` (in `.env`, default `nava-web,nava-api,nava-test` in `compose.yaml`; `nava-test` is the dev and CI client, leave it out in production) lists the platform's own Keycloak clients. nava-core and nava-onboard do not start without it. Never add a host app to it: a first-party client skips the tenant opt-in and the origin check.
- The realm must have S23's changes (the onboarding account's `create-client` and `view-clients` roles and the client-registration policy). A fresh stack has them. An upgraded stack needs the realm upgrade step: see [keycloak](../system/keycloak.md#upgrading-the-realm).
- The operator route is on `nava-onboard`, which publishes no port. Reach it through the tunnel (`sh docs/acceptance/guide/tools/tunnels.sh up`, `127.0.0.1:18082`; see [unpublished listeners](listeners.md)) with an operator token (from realm `nava-operators`, with a one-time code; realm role `nava-operator`, audience `nava-operator-api`).

## 1. The operator registers the host app (once)

`POST /api/v1/operator/embedding-clients` with an `Idempotency-Key` header:

```json
{
  "client_id": "acme-portal",
  "display_name": "Customer portal",
  "kind": "browser",
  "redirect_uris": ["https://portal.example/callback"],
  "web_origins": ["https://portal.example"]
}
```

- It creates a public PKCE client in Keycloak (or adopts the one a failed earlier attempt created), then inserts the `embedding_client_registry` row and one `platform_audit_log` entry (`create`, actor `operator:<sub>`) in one transaction. No tenant's audit log changes.
- **Retry safely.** The same key and body after a failure part way completes the registration and answers 201. A different request for a registered `client_id` is 409 `embedding_client_exists`, and so is a Keycloak client the platform did not create. Nothing is ever deleted.
- **`display_name` is visible to every tenant.** Use a neutral product label. A UUID, `t-<uuid>` or `idp-<uuid>` in it is 422 `invalid_embedding_client`.
- **Only `kind: browser` works.** `kind: integration`, once a sign-in for a customer's server, is 422 `invalid_embedding_client` at `/kind` ([ADR-007-A3](../adr/adr-007-a3.md)). The ids of [retired accounts](host-backends.md) stay taken: 409.
- `tenant_id` and `groups` belonged to that kind and are deprecated. With `browser` they are 400.

## 2. A tenant admin switches it on

`PUT /api/v1/embedding-clients/{client_id}` with the tenant admin's own token:

```json
{ "state": "enabled", "allowed_origins": ["https://portal.example"], "rate_limit_share": 0.5 }
```

- `allowed_origins` are exact `https` origins in lowercase (`scheme://host[:port]`; no path, query, userinfo, wildcard or trailing slash), at most 20. `http://localhost` is accepted only when `NAVA_ENV=dev`.
- `rate_limit_share` is the host app's fraction of the tenant's request rate, above 0 and at most 1, default 0.5.
- The first PUT creates the row. Later ones need `If-Match: W/"<version>"` from the last response (428 without it, 412 when stale). `state: disabled` switches the app off on the next request. A host app that is not registered, or is retired, is 404 `embedding_client_not_registered`.
- `GET` reads the row back. Both routes are tenant-admin only and audited (`create`, `update`, `read`).

## 3. Give the host app its sign-in pair

The `GET` and `PUT` responses carry `organization_alias` (`t-<tenant uuid>`) and `idp_hint` (`idp-<tenant uuid>`). The host app's sign-in sends `scope=openid organization:<organization_alias>` and `kc_idp_hint=<idp_hint>` with the PKCE authorization-code flow, then calls the API with the user's token and its own `Origin`. The pair is read-only: a PUT that sends it is 400 `unknown_field`.

## When something is refused

| Answer | Meaning | Fix |
|---|---|---|
| 403 `client_not_enabled` | This tenant has no enabled row for the host app, or the app is retired | The tenant admin PUTs `state: enabled` |
| 403 `origin_not_allowed` | The page's origin is not exactly on `allowed_origins` | Add the exact origin |
| 401 `tenant_unresolved` | The token names no organization (wrong alias, or no `organization:<alias>` scope) | Use the pair from the GET of this tenant |
| 429 `rate_limited` | The host app used up its share; the tenant's own users are not affected | Wait `Retry-After`, or raise `rate_limit_share` |
| 500 on the operator POST, Keycloak `403 insufficient_scope` in the log | The realm lacks S23's changes | Run the realm upgrade step |

The client gate logs each refusal (`client gate refused`, with the code and the client id) and records `embedding_client_gate_seconds` by outcome. The [S23 kit](../../../acceptance/S23/README.md) runs the whole flow end to end. To show records on the host page, see [Embedding records in your app](embedding.md).
