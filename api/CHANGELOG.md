# API changelog

Changes to the `/api/v1` contract (`api/openapi.yaml`, `api/paths/`, `api/errors.yaml`).

## Unreleased

### Added

- `GET` and `POST /api/v1/records/{entity}/{id}/transitions` (`listRecordTransitions`, `transitionRecord`; ADR-007-A2, ADR-010-A6): the list answers `[{to, label}]`, the target states the caller may move the record to now, with the label picked from `Accept-Language` (exact locale, language only, `en`, the state name); `POST` takes `{to, comment?}` and no other member (400 `unknown_field`), needs `If-Match` and `Idempotency-Key`, and answers `{record_id, state, version}` with an `ETag`, never the record. 403 `forbidden` when the edge is not published or neither `write` on both rows nor a `transition` rule holds; 404 as `getRecord`. A state-model transition accepts an optional `label` (`{<BCP-47>: <text>}`, up to 16 locales, 1 to 60 characters each); the `incident` template gains the state `cancelled`. The default incident ACL of a new tenant gains two requester `transition` rules (Reopen, Cancel request); existing tenants are unchanged. Both routes sit behind the client gate. The spec diff is additive. (TICK-1405)
- Access policies accept the op `transition` with a `to` list of target states (ADR-010-A6): `AccessDocument.policies[].ops` gains the value and `policies[].to` is new, in `GET` and `PUT /api/v1/entity-types/{key}/access`. New `errors[].rule` value `unknown_state` under `invalid_access_policy`. No route uses the grant yet. A client that treats `ops` as a closed enum must accept the new value. (TICK-1404)
- `Me.tenant_time_zone` (`string`, an IANA zone, required, never null; read by every member): the console takes the tenant time zone from `GET /api/v1/me` for every role (ADR-013-E2). `GET` and `PUT /api/v1/tenant/settings/time-zone` are unchanged and stay tenant-admin only. The spec diff is additive, so `api/approved-breaking-changes.txt` has no entry. (TICK-1440)

- Tenant display name (ADR-013-E1): `GET` and `PUT /api/v1/tenant/settings/display-name` (`getTenantDisplayName`, `putTenantDisplayName`), tenant admin only; `Me.tenant_display_name` (`string | null`, read by every member); an optional `display_name` on `POST /api/v1/operator/tenants` (`OnboardTenantRequest`). New problem code `invalid_display_name` (422, pointer `/display_name`, the value is never echoed). Both `GET` answers and every `PUT` 200 carry an `ETag` header, and `PUT` needs `If-Match`. (TICK-1393)
- Console reads (ADR-013): `GET /api/v1/principals` (`listPrincipals`), `GET /api/v1/entity-types/{key}/capabilities` (`getEntityTypeCapabilities`) and `Me.display_name`. (TICK-1375)
- `GET` and `PUT /api/v1/embedding-clients/{client_id}` (`getEmbeddingClient`, `putEmbeddingClient`): a tenant admin enables a registered host app for the tenant with its state, allowed origins and rate-limit share, and reads the row back. Both answers carry the read-only pair `organization_alias` and `idp_hint`. New problem codes `embedding_client_not_registered` (404) and `unknown_field` (400). (TICK-815)

### Changed (breaking)

- `PUT /api/v1/tenant/settings/time-zone` now answers `428 if_match_required` without an `If-Match` header (or with `*`), and `412 version_conflict` with the current `ETag` when it is stale. Take the `ETag` from `GET /api/v1/tenant/settings/time-zone` (or from the last `PUT`'s 200) and send it. ADR-013-E1 and ADR-001 I4 (optimistic concurrency on every mutable resource). The spec diff is additive, so `api/approved-breaking-changes.txt` has no entry; this PR updates the in-repo callers (Bruno S18-TZ, S18N.5, S19F.4, S19F.11, the integration tests). The `if_match_required` and `version_conflict` detail text now says "resource", not "record"; the codes do not change. (TICK-1393)

### Removed

- The `filter_too_expensive` problem code (422) is gone from `api/errors.yaml`, from the `listRecords` description and its 422 response, and from the TypeScript SDK's generated types. No route has returned it since S22 P7-12 (TICK-752) retired the legacy JSONB scan and its 2-second data-filter timeout. A filter on a data field is now answered only through the field index: 400 `field_not_filterable` or 422 `field_not_ready`. The API version stays v1, because no response changes. Clients that still handle the code are unaffected. (TICK-1201)
