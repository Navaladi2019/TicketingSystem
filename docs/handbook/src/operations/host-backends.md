---
title: "Registering a host backend (integration client)"
section: operations
status: delivered
sources: [api/paths/operator.yaml, internal/groupsync/groupsync.go, deploy/compose/keycloak/import/realm-nava.json, tools/realm-upgrade/realm-upgrade.mjs, docs/data/identity.md, docs/acceptance/S24/README.md]
adrs: [ADR-007]
stories: [S24]
operations: [registerEmbeddingClient, putEmbeddingClient]
tables: [embedding_client_registry, embedding_client, principals, platform_audit_log]
---

**Staff can no longer register a program's sign-in ([ADR-007-A3](../adr/adr-007-a3.md)).**

How an operator registers a **host backend**: a host app's server that calls the API on its own, with no user present, as its own **integration principal** (ADR-007 D4). It signs in with `client_credentials` on a confidential Keycloak client bound to exactly one tenant. The security model is on the [integration principals](../security/12-integration-principals.md) page; a browser host app is on [registering a host app](host-apps.md).

## Before you start

- Everything in [registering a host app: before you start](host-apps.md#before-you-start) applies: the operator tunnel to `nava-onboard`, an operator token, and a realm with S23's changes.
- S24 adds `manage-users` to `service-account-nava-onboarding` (Keycloak 26.8.1 needs it to add an organization member; AR-030). A fresh stack has it. **An upgraded stack runs the realm upgrade step once** (`node tools/realm-upgrade/realm-upgrade.mjs`, see [keycloak](../system/keycloak.md#upgrading-the-realm)); it reads the role list from the shipped realm file, so it adds `manage-users` too. Without it the registration answers 500 at the membership step.
- The tenant must be `active`, and its organization must use the derived alias `t-<tenant_id>`. The seed tenants `tenant-a` and `tenant-b` do not (AR-TICK-843-05): registering for them is 400 `/tenant_id unknown`.
- Create the groups the backend should belong to first, in Keycloak under `/t/<tenant_id>/` (for example `/t/<tenant_id>/s24-integration`), and let one group sync cycle run. The backend sees exactly what those groups may see under the tenant's access policies and masks.

## 1. The operator registers the backend (once)

`POST /api/v1/operator/embedding-clients` with an `Idempotency-Key` header:

```json
{
  "client_id": "acme-sync",
  "display_name": "Ticket sync",
  "kind": "integration",
  "tenant_id": "<tenant uuid>",
  "groups": ["/t/<tenant uuid>/s24-integration"],
  "redirect_uris": [],
  "web_origins": []
}
```

- `tenant_id` is required; `redirect_uris` and `web_origins` must be empty. Every `groups` path must exist in Keycloak under `/t/<tenant_id>/`; a path outside the tenant, or with a `.` or `..` segment, is 400.
- **Order of writes:** the confidential Keycloak client (created, or adopted when an earlier attempt of the platform created it), then the `embedding_client_registry` row (`kind = integration`) with one `platform_audit_log` entry (`create`, actor `operator:<sub>`, `tenant_id` in the detail), then the service account joins the tenant's organization and groups. No tenant's `audit_log` changes.
- **The 201 carries `client_secret` once**, with `Cache-Control: no-store`. Store it in the backend's secret store at once. It is never stored or logged by the platform.
- **Retry safely.** The same key and body answers 201 again, **without** `client_secret` and with a `secret_note`. Only the call that created the Keycloak client ever had the secret. If you lost it (a timeout, a crash part way), [rotate it](#3-rotate-the-secret).
- **Refusals.** The same `client_id` for a second tenant, or a different body, is 409 `embedding_client_exists`. A `client_id` whose service account is already a member of another tenant's organization or groups is 409 and adds nothing: no registry row, no audit entry, no membership. A tenant token is refused.
- **Never edit the memberships by hand.** This route is the only place the service account's organization and groups are set. Group sync refuses an account found in a second organization or in another tenant's `/t/` group (see below).

## 2. The principal appears, and the tenant admin switches it on

- The principal is created by the **next group sync cycle**, not by the route: up to `NAVA_GROUPSYNC_INTERVAL` (5 minutes on the compose stack). The kit runs `nava-groupsync --once` to skip the wait. Sync records it as a `principals` row with `kind = 'integration'`, `federated_links = []` and no email.
- Until the tenant admin enables it, every call is 403 `client_not_enabled`. The registration never creates the tenant's row. The admin sends, with their own token:

```json
PUT /api/v1/embedding-clients/acme-sync
{ "state": "enabled", "allowed_origins": [] }
```

  A server sends no `Origin`, so `allowed_origins` stays empty. `rate_limit_share` works as for a browser host app (default 0.5).
- The backend then gets a token with `grant_type=client_credentials` (no refresh token is issued) and calls the API. Its token's `organization` claim names exactly its one tenant. `GET /api/v1/me` shows its principal id and groups; `/me` does not show `kind` (see the S24 known limits).
- `state: disabled` refuses it on the next request, including with a token issued while it was enabled.

## 3. Rotate the secret

No route rotates a secret in S24. It is an operator runbook step in Keycloak, and it changes nothing the platform trusts: the `clientId`, the service-account user, its organization and groups stay the same.

1. In the Keycloak admin console of realm `nava`: **Clients → `<client_id>` → Credentials → Regenerate** (admin REST: `POST /admin/realms/nava/clients/{id}/client-secret`, with an admin that holds `manage-clients`; the platform's own service accounts do not).
2. Put the new secret in the backend's secret store and restart or reload it. The old secret stops working for new tokens at once.
3. Tokens already issued with the old secret stay valid until they expire (`accessTokenLifespan` 300 s in the compose realm). To cut the backend off before that, the tenant admin sets `state: disabled` first; it takes effect on the next request.
4. Rotate whenever the 201's secret was lost, a replay answered with `secret_note`, or the secret may have leaked.

## Retiring, deleting or renaming

**Retire before delete or rename.** Set the registry row to `state = retired` before anyone deletes the Keycloak client or changes its `clientId`. Group sync trusts the username `service-account-<clientId>` only while Keycloak holds it for a registered, active client; a retired row makes the next sync cycle tombstone the principal, even if Keycloak did not change. S24 ships no retire route; it is a runbook step on the registry row.

## When something is refused

| Answer or sign | Meaning | Fix |
|---|---|---|
| 403 `client_not_enabled` | The tenant has no enabled row for the backend, or the client is retired | The tenant admin PUTs `state: enabled` with `allowed_origins: []` |
| 401 `tenant_unresolved` | The token names no organization: the service account sits in a second organization, or the token asked for another tenant's `organization:<alias>` | Remove the extra membership (it was added by hand) |
| `/me` refused right after registering, no `principals` row yet | The sync cycle has not run yet | Wait one `NAVA_GROUPSYNC_INTERVAL` |
| 400 `/tenant_id unknown` | The tenant is not active, or its organization is not `t-<tenant_id>` | Use an onboarded tenant |
| 409 `embedding_client_exists` | The `client_id` is registered with another body or tenant, or its service account is in another tenant | Pick another `client_id` |
| 500 at the membership step, Keycloak 403 in the log | The realm lacks S24's `manage-users` on the onboarding account | Run the realm upgrade step |
| `groupsync_integration_principals_refused` rises, warning `tenant`, `client_id` | Sync refused the account: a second organization, another tenant's group, a retired or browser client, a case collision, or a principal recorded with the other kind | Fix the membership; a refused row revives on the next clean cycle. A kind-mismatch row needs an operator |

The [S24 kit](../../../acceptance/S24/README.md) runs the whole flow end to end. The sync rules are in [`docs/data/identity.md`](../../../data/identity.md#integration-principals-tick-821).
