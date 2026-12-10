# API changelog

Changes to the `/api/v1` contract (`api/openapi.yaml`, `api/paths/`, `api/errors.yaml`).

## Unreleased

### Added

- Form layout (ADR-014 L1-L3): an optional `definition.layout` on `POST /api/v1/entity-types/{key}/versions` (and the coupled publish of `PUT .../access`), returned as `EntityTypeVersion.layout` (`EntityTypeLayout | null`). A publish without it keeps the current layout, `null` removes it; a layout-only publish is `compatible`. Creating a type with a layout answers 422. New code `invalid_layout` (422). (TICK-1425)
- Your own display time zone (ADR-013-A1): `GET` and `PUT /api/v1/me/time-zone` (`getMyTimeZone`, `putMyTimeZone`), open to every signed-in user for their own value; `Me.time_zone` (`string | null`, required, null when none is set). Both answers carry an `ETag` (`{"principal_time_zone": value}`, a no-row and a null value are the same), `PUT` needs `Idempotency-Key` and `If-Match` (428 missing, 412 stale), refuses any body member but `time_zone` with 400 `unknown_field`, a bad zone with 422 `invalid_time_zone`, and an integration principal with 403. No new problem code. The spec diff is additive, so `api/approved-breaking-changes.txt` has no entry. (TICK-1451)
- `Me.tenant_time_zone` (`string`, an IANA zone, required, never null; read by every member): the console takes the tenant time zone from `GET /api/v1/me` for every role (ADR-013-E2). `GET` and `PUT /api/v1/tenant/settings/time-zone` are unchanged and stay tenant-admin only. The spec diff is additive, so `api/approved-breaking-changes.txt` has no entry. (TICK-1440)

- Tenant display name (ADR-013-E1): `GET` and `PUT /api/v1/tenant/settings/display-name` (`getTenantDisplayName`, `putTenantDisplayName`), tenant admin only; `Me.tenant_display_name` (`string | null`, read by every member); an optional `display_name` on `POST /api/v1/operator/tenants` (`OnboardTenantRequest`). New problem code `invalid_display_name` (422, pointer `/display_name`, the value is never echoed). Both `GET` answers and every `PUT` 200 carry an `ETag` header, and `PUT` needs `If-Match`. (TICK-1393)
- Console reads (ADR-013): `GET /api/v1/principals` (`listPrincipals`), `GET /api/v1/entity-types/{key}/capabilities` (`getEntityTypeCapabilities`) and `Me.display_name`. (TICK-1375)
- `GET` and `PUT /api/v1/embedding-clients/{client_id}` (`getEmbeddingClient`, `putEmbeddingClient`): a tenant admin enables a registered host app for the tenant with its state, allowed origins and rate-limit share, and reads the row back. Both answers carry the read-only pair `organization_alias` and `idp_hint`. New problem codes `embedding_client_not_registered` (404) and `unknown_field` (400). (TICK-815)

### Changed

- The audit entry of an entity type version covers the whole version, not only its schema (ADR-004 R3). On entries written from now on, the `diff` paths start with the member (`/schema/...`, `/fixed_columns/...`, `/states/...`, `/layout/...`, `/number_format/...`; before, a path started at the schema) and `content_sha256` covers all five. Older entries are unchanged. `422 config_secret_in_content` now also covers the layout, the states, the fixed columns and the number format; a schema secret keeps its pointer. No schema in the spec changes. (TICK-1455)

### Changed (breaking)

- `PUT /api/v1/tenant/settings/time-zone` now answers `428 if_match_required` without an `If-Match` header (or with `*`), and `412 version_conflict` with the current `ETag` when it is stale. Take the `ETag` from `GET /api/v1/tenant/settings/time-zone` (or from the last `PUT`'s 200) and send it. ADR-013-E1 and ADR-001 I4 (optimistic concurrency on every mutable resource). The spec diff is additive, so `api/approved-breaking-changes.txt` has no entry; this PR updates the in-repo callers (Bruno S18-TZ, S18N.5, S19F.4, S19F.11, the integration tests). The `if_match_required` and `version_conflict` detail text now says "resource", not "record"; the codes do not change. (TICK-1393)

### Removed

- The `filter_too_expensive` problem code (422) is gone from `api/errors.yaml`, from the `listRecords` description and its 422 response, and from the TypeScript SDK's generated types. No route has returned it since S22 P7-12 (TICK-752) retired the legacy JSONB scan and its 2-second data-filter timeout. A filter on a data field is now answered only through the field index: 400 `field_not_filterable` or 422 `field_not_ready`. The API version stays v1, because no response changes. Clients that still handle the code are unaffected. (TICK-1201)
