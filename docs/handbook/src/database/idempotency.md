---
title: "Idempotency"
section: database
status: delivered
tables: [idempotency_keys]
adrs: [ADR-001, ADR-023]
stories: [S78, S85]
operations: [publishWorkflowDefinitionVersion]
tests: [TestPassTrialsStoresNoKey, TestIsWorkflowTrial]
sources: [internal/platform/idempotency/idempotency.go, docs/data/idempotency-lease.md, docs/data/idempotency-response-headers.md, docs/data/purge-indexes.md, internal/platform/idempotency/secret.go]
---

`idempotency_keys` is the replay cache for the HTTP `Idempotency-Key`
header (ADR-001 D6), keyed on `(tenant_id, principal_id, key)`. The first
request inserts an `in_flight` row with its request hash. When the request
finishes, the row keeps the status, the body and the allow-listed headers, so
a retry gets the same response. `lease_until` lets a retry take over an
abandoned `in_flight` row with one conditional `UPDATE`, without holding a
transaction while the handler runs. `nava_purge` deletes rows past
`expires_at`.

## A trial run stores no key (S78)

A trial publish of a workflow (`publishWorkflowDefinitionVersion` with `dry_run=true`) needs an `Idempotency-Key` header but stores no row: it writes nothing, so there is nothing to replay. The same key may be sent again, and then used for the real publish (`Middleware.PassTrials`, `TestPassTrialsStoresNoKey`).

The request hash covers the method, the path **with its query string as sent**, and the body. A JSON body is hashed in a canonical form, so reordered keys or different whitespace still replay. The query string is not: two spellings of it are different requests. On that route, `include_already_due=false` and leaving it out hash differently, and reusing the key with the other form is 409.

## Routes that carry a secret (S85)

For a route registered with `Middleware.SecretRoutes`, the request hash is keyed, and only a reply without the secret is stored. No route is registered yet. The rules are on [Stored secrets](../security/15-stored-secrets.md#routes-that-carry-a-secret).

## Diagram

<!-- gen:er area=idempotency -->

## Tables

<!-- gen:tables area=idempotency -->
