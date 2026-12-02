---
title: "nava-onboard"
section: system
status: delivered
sources: [compose.yaml, cmd/nava-onboard/main.go, db/grants.yaml, api/paths/operator.yaml, internal/server/operator_fieldindex.go, internal/fieldindex/promote/promote.go]
adrs: [ADR-001, ADR-001-E3, ADR-006, ADR-006-A3]
packages: [cmd/nava-onboard, internal/onboard]
invariants: [I2]
tests: [TestOnboardIgnoresSuppliedTenantID, TestOnboardDeploymentSeparation, TestForgedIssuerTokenRejectedByOnboard, TestPromoteFieldAssignsTheLowestFreeSlot, TestPromoteFieldTenantQuotaAndNotPromotable, TestPromoteFieldRefusalsWriteNothing, TestPromoteFieldReplayWritesOnce, TestPromoteFieldCrossTenantAndNonOperator, TestDemoteField, TestGetFieldIndexShowsThePromotionState]
---

The operator onboarding API, `POST /api/v1/operator/tenants`, in its own process. It is the only process that holds the onboarding service account's secret and the `nava_onboard` database URL.

| | |
|---|---|
| Network | `internal` |
| Listeners | `:8081` operator API (`NAVA_ONBOARD_ADDR`), `:9090` admin |
| Host port | none: `docker compose exec`, or tunnel 18082 (API) and 19091 (admin) |
| DB roles | `nava_app` (token checks, registry reads) and `nava_onboard` (onboarding writes), both through PgBouncer |
| Talks to | keycloak (organisation and admin group, Admin API); pgbouncer; otel-collector |
| Introduced by | PLAN-001 T21b (TICK-234) |

Being unpublished means the tenant ingress (nava-core's port) cannot reach it.

## Operator routes

Every route needs an operator token (realm role `nava-operator`, audience
`nava-operator-api`); a tenant token is `403`. The tenant is the path's, never
the body's.

| Operation | Route | What it does | Since |
|---|---|---|---|
| `onboardTenant` | `POST /api/v1/operator/tenants` | creates a tenant, its organisation and admin group | S4 |
| `setTenantLimits` | `PUT /api/v1/operator/tenants/{tenant}/limits` | raises the per-type limit of flagged fields, 5 to 10, with a reason; one audited `tenant_limits` row | S22 |
| `promoteField` | `POST /api/v1/operator/tenants/{tenant}/entity-types/{type}/fields/{field}/promote` | moves a flagged scalar `num`, `text` or `ts` field into the lowest free slot of its type; `202 promoting` | S21d, story branch |
| `demoteField` | `POST .../fields/{field}/demote` | moves a promoted field back to its side table; `202 demoting` | S21d, story branch |
| `getFieldIndex` | `GET .../fields/{field}` | the field's registry row `{field, value_type, state, storage, slot}`; never a slot value; `404` once an unflag has deleted it | S21d, story branch |

**Promote and demote (S21d, ADR-006-A3 A3-3, TICK-1218).** Both run on this
process's `nava_app` pool, in one `InTenantTx` for the path's tenant
(`internal/fieldindex/promote`). The body names a reason; the request needs an
`Idempotency-Key`. One transaction claims the key (under a UUIDv5 principal
derived from the operator), takes the tenant's `field_index.promote` advisory
lock, locks the registry row, checks the published definition, picks the slot,
writes the outbox row for the workflow, and writes one config audit entry
(actor `operator:<subject>`, the row before and after, the reason). A refused
request rolls back and writes nothing, its key claim included. Refusals: unknown tenant, type or field `404`; not flagged
`400 field_not_filterable`; `bool` or array `422 field_not_promotable`; wrong
state `409 field_index_busy`; 10 promoted in the tenant, then no free slot of
the type's value type, `422 index_quota_exceeded`; a body with a duplicate
member or invalid UTF-8 `422 invalid_field_index_change`. The same key and
body replays the stored `202`; the same key with another body is `409
idempotency_key_reuse`. The workflow side is [Field-index
workflows](../workflows/field-index-backfill.md#promote-and-demote-s21d-story-branch).

## Boundary it enforces

**I2.** Only allow-listed operators from the pinned issuer may onboard, and a tenant id in the request is ignored: `TestOnboardIgnoresSuppliedTenantID`, `TestForgedIssuerTokenRejectedByOnboard`, and `TestOnboardDeploymentSeparation` for the separate process.

[Back to the system map](index.md)
