# API changelog

Changes to the `/api/v1` contract (`api/openapi.yaml`, `api/paths/`, `api/errors.yaml`).

## Unreleased

### Removed

- The `filter_too_expensive` problem code (422) is gone from `api/errors.yaml`, from the `listRecords` description and its 422 response, and from the TypeScript SDK's generated types. No route has returned it since S22 P7-12 (TICK-752) retired the legacy JSONB scan and its 2-second data-filter timeout. A filter on a data field is now answered only through the field index: 400 `field_not_filterable` or 422 `field_not_ready`. The API version stays v1, because no response changes. Clients that still handle the code are unaffected. (TICK-1201)
