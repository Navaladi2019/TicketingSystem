# API changelog

Changes to the `/api/v1` contract (`api/openapi.yaml`, `api/paths/`, `api/errors.yaml`).

## Unreleased

### Added

- Console reads (ADR-013): `GET /api/v1/principals` (`listPrincipals`), `GET /api/v1/entity-types/{key}/capabilities` (`getEntityTypeCapabilities`) and `Me.display_name`. (TICK-1375)
- `GET` and `PUT /api/v1/embedding-clients/{client_id}` (`getEmbeddingClient`, `putEmbeddingClient`): a tenant admin enables a registered host app for the tenant with its state, allowed origins and rate-limit share, and reads the row back. Both answers carry the read-only pair `organization_alias` and `idp_hint`. New problem codes `embedding_client_not_registered` (404) and `unknown_field` (400). (TICK-815)

### Removed

- The `filter_too_expensive` problem code (422) is gone from `api/errors.yaml`, from the `listRecords` description and its 422 response, and from the TypeScript SDK's generated types. No route has returned it since S22 P7-12 (TICK-752) retired the legacy JSONB scan and its 2-second data-filter timeout. A filter on a data field is now answered only through the field index: 400 `field_not_filterable` or 422 `field_not_ready`. The API version stays v1, because no response changes. Clients that still handle the code are unaffected. (TICK-1201)
