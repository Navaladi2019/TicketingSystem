---
type: rfc
id: RFC-029
title: "D27: Inbound caller identity for webhooks, provider callbacks and inbound email"
status: REVISED (rev 1, for round-2 re-check of blocking items only)
date: 2026-12-08
issue: TICK-37
author: Solution Architect
reviewers: Security & Multi-Tenancy Reviewer (B1, B2), Technical Architect (T1), Postgres & Data Modeling Specialist (P1, P2, P3)
target-adr: ADR-011 (assumed next free number; highest in repo is ADR-010)
gates: Epic 18 (TICK-21), Epic 21 (TICK-24)
depends-on: Epic 17 (TICK-20) secrets port and tenant-local adapter registry (D21, not yet decided)
---

# RFC-029: Inbound caller identity (D27), rev 1

> **Invariants source.** The project description defines no invariants. As in ADR-004-A3 and ADR-007, this RFC is checked against [[ADR-001-platform-blueprint]] §1, **I1–I9**.
>
> **Numbering.** RFC-029 → ADR-011, the next free numbers after RFC-028 / ADR-010 in the repo.
>
> **Rev 1 changelog.** Resolves blocking B1, B2 (Security), T1 (TA), P1, P2, P3 (Postgres) under the CTO's six rulings (comment `01a25546`). New: `inbound_credential_fingerprint` (D27-15), route tombstones (D27-3), `provider-jwt` restricted to per-endpoint `aud` (D27-6), two-transaction verify (D27-4), mail attachments out of scope with a 1 MiB cap (D27-12), `unparsed` events (D27-8), the signal hop (D27-13). Dropped: dummy HMAC and CI-D10. Every round-1 item is answered in **§12 Response — round 1**. Rev 0 is archived beside this file.

## In plain words

Today every caller of the platform signs in through Keycloak and presents a token that says which customer (tenant) the call belongs to. Three kinds of caller cannot: a third-party system posting an event (webhook), an approval provider answering a request we sent (provider callback), and an email arriving at a support address. This RFC gives each a way to prove who it is, and the tenant follows from that proof, never from anything the caller writes. Rev 1 closes two holes the reviewers found: one proof could have been registered by two customers, and a retired mailbox name could have been taken over by another customer.

## 1. Summary

- **One new internet-facing service, `nava-inbound`, with role `nava_inbound`.** It verifies the caller, records the delivery once, and writes an event plus an outbox row. It never writes records, starts workflows or reads `records` (I4, I6).
- **Per-tenant, per-adapter endpoints** `POST /in/v1/{endpoint_id}`; `endpoint_id` is a v4 uuid locator. **The I2 reading ADR-011 will state:** the tenant comes from *a platform-written binding selected by a locator whose **endpoint-unique** credential the request verified.* "Endpoint-unique" is enforced in the database by a global `UNIQUE (scheme, fingerprint)` (D27-15), so one credential can never verify two endpoints, in one tenant or two.
- **One service identity per credential:** the ADR-007 D4 / S24 integration principal (`principals.kind = 'integration'`).
- **Schemes, chosen per adapter from a closed set:** `hmac-sha256` (default), `mtls-pinned` (per-endpoint certificate only), `provider-jwt` (only where each endpoint has its own `aud`). An installation-wide provider identity (one shared bot, one shared provider certificate, one shared app secret) cannot be registered: the second registration gets `409 credential_in_use`.
- **Routes are never reused across tenants.** A retired endpoint or mailbox stays as a tombstone in `inbound_binding`; no runtime role can delete it.
- **Replay:** signed timestamp ±300 s plus delivery dedup kept for `max(2 × window, provider retry horizon)`, default 7 days, in the same transaction as the effect.
- **Inbound email:** the authenticated caller is the installation's mail gateway; the tenant comes from the envelope recipient it attests. Attachment bytes are **out of scope for ADR-011**; the mail payload cap is 1 MiB.
- **Accept:** a second tenant-resolution path beside D26; one more deployable; implementation waits for the Epic 17 secrets port; shared-identity providers are excluded until a later decision; email authenticates the address, not the sender.

## 2. Context

- **G8 (TICK-2)**: six criteria, mapped in §7.
- **D26**: tenant from a validated Keycloak token via `tenant_identity_binding`. Inbound callers have no token.
- **ADR-007 D4 / S24 (TICK-804)**: the integration principal, refused on every CI-2 cross-tenant path (CI-E5).
- **ADR-004-A3**: `platform_audit_log`, written only by `nava_onboard`, closed `subject_type` / `source` sets.
- **Epic 17 (TICK-20)**: ports, tenant-local adapter registry, tenant-scoped secrets port. **Not built; D21 and KEK placement undecided.**
- **Epic 18 / Epic 21 ACs**: listed in rev 0 §2, unchanged.
- **Repo precedent used in rev 1** (confirmed by the Postgres specialist and TA): `tenant_identity_binding` with the allow-listed `binding_lookup FOR SELECT … USING (true)` and a column grant; global uniqueness on RLS tables (`tenant_identity_binding UNIQUE (issuer, org_id)`, `tenant_email_domain PRIMARY KEY (domain)`); the `idempotency_keys` purge predicate `(expires_at < now())`; `ON DELETE SET NULL (col)` in `records_pipeline`.

## 3. Bounded contexts and domain model

| Context | Owns | Never does |
|---|---|---|
| **Inbound edge** (`nava-inbound`, `internal/inbound`) | Route, size cap, rate limits, binding lookup, scheme verification, replay window, dedup, event + outbox write | Parse provider semantics, write records, start or signal workflows, read `records` or fingerprints |
| **Adapter** (Epic 17, inbound side) | Declares schemes, limits, retry horizon, event schemas; **pure** `Parse` | Any I/O, DB, secret access, tenant choice |
| **Endpoint registry** (`nava-core`, `/api/v1/inbound-endpoints`) | Create, rotate, disable, retire endpoints and mailboxes; credential fingerprints; tenant audit | Verify deliveries |
| **Durable path** (relay + workflows, unchanged) | Consume `inbound_event`, write records via the write pipeline as the bound principal, resolve Epic 21 correlation and emit signal outbox rows | Trust the payload for tenancy |

```mermaid
flowchart LR
  P["Provider or host app"] -->|"POST /in/v1/{endpoint_id}"| E["nava-inbound"]
  M["Mail gateway (installation caller)"] -->|"POST /in/v1/mail"| E
  E -->|"tx1 read-only: lookup, endpoint, credential ref"| B[("inbound_binding, inbound_endpoint")]
  E -->|"verify, no connection held"| E
  E -->|"tx2 as verified tenant"| D[("inbound_delivery, inbound_event, outbox")]
  D --> R["relay"] --> W["consumer workflow"] --> WP["write pipeline as bound principal"]
  R2["registry in nava-core"] -->|"UNIQUE (scheme, fingerprint)"| F[("inbound_credential_fingerprint")]
```

## 4. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **D27-1 · service** | Separate binary `cmd/nava-inbound` (same Go module), own host name and listener, terminating TLS itself behind **L4 passthrough with PROXY protocol v2**, accepted only from the ingress's addresses. Role `nava_inbound`, grants: `SELECT (kind, route_key, tenant_id, endpoint_id)` on `inbound_binding` through the allow-listed policy; under tenant RLS, `SELECT` on `inbound_endpoint` and on the liveness columns of `principals`; `INSERT` on `inbound_delivery`, `inbound_event`, `outbox`. **No grant on `inbound_credential_fingerprint`.** Nothing else. | The only unauthenticated internet surface cannot read records or fingerprints. PROXY v2 keeps the real source address for the coarse per-IP ceiling (T7). |
| **D27-2 · endpoint** | Route `POST /in/v1/{endpoint_id}`. `endpoint_id` = `inbound_endpoint.id uuid DEFAULT gen_random_uuid()` (**v4**, 122 random bits; never v7). A locator, not authority. | G8-1. No tenant id in the URL; no creation time leak (P6). |
| **D27-3 · binding and tombstones** | `inbound_binding(kind text CHECK (kind IN ('endpoint','mailbox')), route_key text, tenant_id uuid NOT NULL REFERENCES tenants (no cascade), endpoint_id uuid NULL, retired_at timestamptz NULL, PRIMARY KEY (kind, route_key), FOREIGN KEY (tenant_id, endpoint_id) REFERENCES inbound_endpoint (tenant_id, id) ON DELETE SET NULL (endpoint_id), CHECK (retired_at IS NOT NULL OR endpoint_id IS NOT NULL), CHECK (kind <> 'endpoint' OR endpoint_id IS NULL OR route_key = endpoint_id::text))`. `ENABLE`+`FORCE` RLS; tenant-predicate policies for `nava_core` INSERT and UPDATE; **one** allow-listed `inbound_binding_lookup FOR SELECT TO nava_inbound USING (retired_at IS NULL)`, pinned in `AllowList()`. **No role has DELETE** on the table. Retiring = `UPDATE … SET retired_at = now()` (the tenant `WITH CHECK` stops a `tenant_id` change). Re-binding a retired mailbox within the **same** tenant = `UPDATE … SET retired_at = NULL, endpoint_id = <new>`. Another tenant's INSERT hits the PK → **`409 route_taken`**. **Chosen of P3's two options: `ON DELETE SET NULL (endpoint_id)`.** Endpoints may be hard-deleted (which also deletes their secrets, fingerprints and pending correlations); the tombstone keeps the route tied to its first tenant. | B2 / P3: a route name is never reassigned across tenants. N3: a mailbox name sent as `{endpoint_id}` never resolves because every lookup filters on `kind`. The retired filter lives in the policy, not in a `WHERE` someone can forget (P4). |
| **D27-4 · tenant rule, two transactions** | **tx1 (read-only, candidate tenant):** look up `(kind, route_key)` → `(tenant_id, endpoint_id)`; `set_config('app.tenant_id', candidate, true)` in the DB helper; read `inbound_endpoint` (state, scheme, credential refs, window, discriminator), principal liveness, and resolve credential material through the secrets port; **commit**. **Verify** with no connection held. **tx2 (verified tenant):** set `app.tenant_id` to the now-verified tenant; re-check `inbound_endpoint.state = 'enabled'` and principal liveness; insert dedup, event and outbox rows; commit. Any failure before tx2 → uniform 401 and nothing written anywhere. Headers other than those the scheme signs or needs, and the whole payload, are never read for tenancy. **I2 reading (no ADR-001 erratum, CTO ruling 3):** "the tenant comes from a platform-written binding selected by a locator whose endpoint-unique credential the request verified"; D27-15 enforces "endpoint-unique". | G8-5. T6: a slow JWKS fetch or remote KEK decrypt never holds a pooled connection or an open transaction. IR3 shrinks to a read-only transaction. Disable still applies on the next request (re-checked in tx2). |
| **D27-5 · service identity** | `inbound_endpoint.principal_id`, FK `(tenant_id, principal_id) → principals (tenant_id, id)`, must be `kind = 'integration'` (checked on write, in tx1 and in tx2). One credential → one endpoint (D27-15) → one principal; one principal may own several endpoints. Record writes caused by an inbound event run as that principal. **The write pipeline re-checks the principal is live when the activity runs** (N6); a tombstoned principal fails the activity non-retryably and the event is marked `rejected_principal`. | G8-4. Reuses ADR-007 D4. |
| **D27-6 · schemes** | Closed set in `internal/inbound/scheme`; the endpoint records exactly one; the adapter declares which it allows. **`hmac-sha256`** (Standard Webhooks v1): headers `webhook-id`, `webhook-timestamp`, `webhook-signature`; signed string `id.timestamp.body` over raw bytes; the signature header is a space-delimited list, only `v1,<base64>` entries count (others ignored), each compared with `hmac.Equal` against each of ≤ 2 secrets. Platform-generated secrets are 256 bits (`whsec_` base64); provider-issued secrets entered by an admin are accepted from 192 bits (spec minimum) up to 64 bytes. **`mtls-pinned`**: `ClientAuth: RequestAnyClientCert`; 1–2 SPKI SHA-256 pins per endpoint; no CA trust; no header carries a certificate. Go verifies `CertificateVerify` whenever a certificate is sent (TA T11, from source), so a pin proves key possession. **Only per-endpoint certificates**: a provider that presents one certificate for all its customers cannot be registered twice (D27-15). **`provider-jwt`**: kept **only** where each endpoint has its own `aud` (one provider app registration per tenant). Checks: signature from the provider's JWKS (URL is platform config per adapter, refreshed on a background schedule; a `kid` miss triggers a rate-limited refresh, never a fetch inside a request's transaction); `iss` exact; `aud` = the endpoint's app id; `exp`/`nbf` ±60 s; `alg` allow-list; and, when the adapter declares one, a **signed discriminator claim** (e.g. a tenant-id claim) equal to the value pinned on the endpoint. **An installation-wide shared identity (one bot for all tenants) is out of scope for ADR-011** and is an open item for Epic 21, settled by the TA's S2 desk check. First-party adapters may contribute a provider-specific `Verifier` through code review into this package; third-party adapters only choose. | G8-2 per adapter. T1 / B1: a credential that authenticates "the provider" rather than "the provider acting for this tenant" can no longer bind a tenant. T3 spec corrections folded. |
| **D27-7 · replay** | (a) Signed-timestamp schemes reject outside ±`window` (default 300 s; adapter may lower, max 900 s). (b) `delivery_key` (32 bytes) = SHA-256 of the provider delivery id (`webhook-id` for `hmac-sha256`), or of the signed `id.timestamp.body` if the provider has none. For `provider-jwt` the delivery id comes from the **unsigned** body, so dedup is best-effort there (residual IR8). (c) `INSERT INTO inbound_delivery … ON CONFLICT ON CONSTRAINT inbound_delivery_pkey DO NOTHING RETURNING 1` in tx2; no row returned → **200 `duplicate`**, nothing else written. (d) `expires_at = received_at + dedup_horizon` is written at insert; `dedup_horizon = max(2 × window, adapter.ProviderRetryHorizon, token lifetime for provider-jwt)`, **platform default 7 days**, adapters may declare longer and never shorter than their provider's documented retry schedule; conformance checks the declaration. `nava_purge` deletes `WHERE expires_at < now()` (the existing `keyExpired` predicate) using `INDEX (expires_at)`. | G8-3, I7. T2: Standard Webhooks retries keep `webhook-id` and refresh the timestamp for up to ~75 h, so a 10-minute horizon would double-process. Q3 answered by Security: `200 duplicate` = "not acted on". |
| **D27-8 · durable handoff** | In tx2, after dedup: `adapter.Parse` (pure) → each event validated against the adapter's JSON Schema → `inbound_event` row (`status = 'accepted'`) + outbox row with references only (CI-7) and causation `(origin = delivery, depth 0)` (I9) → 202. **A parse or schema failure after verification writes the dedup row and one `inbound_event` with `status = 'unparsed'`, the raw body, and the error code, and returns 202**; no outbox row. An operator re-drives unparsed events after a fix (re-drive runs `Parse` again and, on success, writes the outbox row in the same transaction). | I4, I6, I9. T4: returning 400 and keeping the dedup row would turn a parser bug into silent loss when the provider retries and gets `200 duplicate`. |
| **D27-9 · uniform failure and limits** | Unknown `endpoint_id`, a mailbox key on the endpoint route, retired or disabled endpoint, dead principal, wrong credential, bad signature, missing scheme headers and out-of-window timestamp → the **same 401 body** (RFC 9457, `code: inbound_unauthenticated`). **No dummy HMAC and no timing test**; the defence against an existence oracle is the 122-bit random locator. Before the lookup: size cap (default 1 MiB; adapter may lower), a coarse per-source-IP ceiling (PROXY v2 address), and a **bounded-memory limiter keyed by `endpoint_id`** as the primary pre-verification limit. After verification: per-endpoint 429. | Epic 18 AC. T5/N5 (CTO ruling 4). T7: a provider's shared egress IPs must not let one tenant's flood throttle every tenant using that provider. |
| **D27-10 · audit** | Endpoint and mailbox create / rotate / disable / retire / delete / re-bind → the tenant's `audit_log` in the same transaction. Rejected requests → metrics `inbound_requests_total{adapter,scheme,outcome}` (no tenant or endpoint label before verification) and rate-limited logs; **never** an audit row. `Authorization` headers and secrets are never logged. `platform_audit_log` is not used. | Unauthenticated callers cannot write audit rows (confirmed by Security). |
| **D27-11 · rotation and secrets** | Credentials live in the Epic 17 secrets port; `inbound_endpoint` holds references only. Two slots, `current` and `previous` (with `not_after` ≤ 7 days), for HMAC secrets and mTLS pins. Platform-generated HMAC secrets are shown once (`Cache-Control: no-store`). Provider-issued secrets are entered by the admin and never returned. Each slot has a fingerprint row (D27-15); deleting the `previous` slot at `not_after` frees its fingerprint. | Zero-downtime rotation; no secret in audit, logs or export. |
| **D27-12 · inbound email** | (a) Platform addresses `<mailbox>@<inbound mail domain>`; reply addresses `<mailbox>+r-<token>@…`; `<mailbox>` is a `route_key` with `kind = 'mailbox'`, never reassigned across tenants (D27-3). (b) The only caller of `POST /in/v1/mail` is the installation mail gateway, authenticated by `mtls-pinned` (self-hosted receiver) or `hmac-sha256` (a vendor that signs its inbound posts), configured as installation config. A vendor that cannot sign or present a client certificate is not eligible (N7). (c) **Cap and attachments (T9):** the mail request is capped at **1 MiB**. The gateway delivers the envelope, headers and text parts (`text/plain`, `text/html`; each truncated to fit, with `truncated = true`) and, for each attachment, **metadata only**: filename, content type, size, SHA-256. **Attachment bytes are out of scope for ADR-011 and are not stored** by the platform; the gateway rejects messages over its own SMTP limit (25 MiB) at `DATA`. Storing bytes waits for a blob-storage port (trigger in §8). (d) For each **envelope recipient** the gateway attests, the edge looks up `(kind = 'mailbox', route_key)` and processes one delivery per recipient, each in its own tenant transaction. (e) `delivery_key` = SHA-256(**gateway delivery id** ‖ normalized recipient), where the gateway id is the vendor's message/event id or our receiver's queue id; fallback SHA-256(raw message ‖ recipient). Never the sender's `Message-ID` (T8). (f) The mailbox endpoint is bound to an integration principal (D27-5). (g) The sender is evidence only: `From`, SPF/DKIM/DMARC results stored on the event; a contact is matched only on aligned DMARC `pass`. (h) A reply token is resolved under the tenant resolved from the mailbox. (i) Unknown or retired recipients are dropped with a metric, never bounced, and write nothing. (j) Tenant custom domains: forwarding only. | G8-6. B2 closed for mail by the tombstone. |
| **D27-13 · provider correlation (Epic 21)** | Outbound requests carry `correlation_ref` (128-bit random) stored in `inbound_correlation(tenant_id, correlation_ref, endpoint_id, target_key, step, PRIMARY KEY (tenant_id, correlation_ref), FK (tenant_id, endpoint_id) → inbound_endpoint ON DELETE CASCADE)`. **The hop (T10):** `inbound_event` → outbox → relay starts the consumer workflow → its activity resolves `correlation_ref` under the verified tenant's RLS, filtered by the event's `endpoint_id` → on a match it writes an outbox `signal` row (target, step) → the relay signals. No match → event marked `uncorrelated`, no signal. **The target workflow ignores a signal whose `step` is not the step it is waiting on.** | Epic 21 ACs; I6 (only the relay signals); a late callback after a timeout branch is not applied to the wrong step. |
| **D27-14 · registration** | Tenant admins manage endpoints and mailboxes via `/api/v1/inbound-endpoints` in `nava-core` (write pipeline, `If-Match`, `Idempotency-Key`). The adapter must be enabled for the tenant in the Epic 17 registry; the integration principal must exist (S24 operator step). Errors: `409 credential_in_use` (D27-15), `409 route_taken` (D27-3); neither names the other tenant. | Configuration, not code (I8). |
| **D27-15 · credential uniqueness (B1 / P2, CTO ruling 1)** | `inbound_credential_fingerprint(tenant_id uuid NOT NULL, endpoint_id uuid NOT NULL, slot text CHECK (slot IN ('current','previous')), scheme text NOT NULL, fingerprint bytea NOT NULL CHECK (octet_length(fingerprint) = 32), PRIMARY KEY (tenant_id, endpoint_id, slot), CONSTRAINT inbound_credential_fingerprint_key UNIQUE (scheme, fingerprint), FOREIGN KEY (tenant_id, endpoint_id) REFERENCES inbound_endpoint (tenant_id, id) ON DELETE CASCADE)`. `ENABLE`+`FORCE` RLS; tenant-predicate policies for `nava_core` only; **no grant to `nava_inbound`**. PostgreSQL enforces the unique index across RLS, so the constraint is global. Fingerprint per scheme: **`hmac-sha256`** = HMAC-SHA256(platform pepper, secret) — the pepper is installation config held only by `nava-core`, never in the database; **`mtls-pinned`** = the SPKI SHA-256, one row per pinned slot; **`provider-jwt`** = SHA-256(`iss` ‖ `aud` ‖ discriminator), where the discriminator is the signed tenant claim pinned on the endpoint (empty if the adapter declares none, in which case `(iss, aud)` alone must be unique). Written in the same transaction as the endpoint or rotation; `23505` → `409 credential_in_use`. Also refuses two endpoints **in the same tenant** with one credential. | B1: one credential can verify at most one endpoint, so possession proves the endpoint and therefore the tenant. A bare hash of a low-entropy provider secret is not an offline dictionary target. |

### Adapter ↔ verifier interface (for PLAN)

```go
// package internal/inbound — owned by the edge
type Scheme string // "hmac-sha256" | "mtls-pinned" | "provider-jwt" | first-party additions

type Request struct {
    EndpointID uuid.UUID
    Header     http.Header       // read-only copy
    Body       []byte            // raw, size-capped, unparsed
    PeerCert   *x509.Certificate // nil unless the listener got one
    ReceivedAt time.Time
}

type Credential struct { // loaded in tx1 via the secrets port; never leaves the edge
    Scheme        Scheme
    Secrets       [][]byte      // current, previous (hmac-sha256)
    Pins          [][32]byte    // SPKI SHA-256 (mtls-pinned)
    Trust         ProviderTrust // iss, JWKS ref, aud, discriminator claim + value (provider-jwt)
    Window        time.Duration
}

type Verifier interface {
    Scheme() Scheme
    // Verify runs with no DB connection held. Constant-time comparisons.
    // Returns ErrUnauthenticated on any failure. Only I/O: the JWKS cache.
    Verify(ctx context.Context, r *Request, c Credential) (Delivery, error)
}

type Delivery struct { Key [32]byte; SignedAt time.Time; HasSignedTime bool; KeyFromSignedData bool }

// package internal/inbound/adapter — implemented by Epic 17 adapters
type Descriptor struct {
    Name, Version        string
    Schemes              []Scheme
    MaxBody              int64          // <= 1 MiB
    Window               time.Duration  // <= 900s
    ProviderRetryHorizon time.Duration  // documented provider retry schedule; conformance-checked
    DiscriminatorClaim   string         // provider-jwt only; "" if none
    EventSchemas         map[string]json.RawMessage // JSON Schema 2020-12 per event type
}

type VerifiedRequest struct { // built by the edge after verification
    TenantID, EndpointID, PrincipalID uuid.UUID
    DeliveryKey [32]byte
    Header http.Header
    Body   []byte
}

type Event struct { Type string; CorrelationRef string; Payload json.RawMessage }

type Adapter interface {
    Descriptor() Descriptor
    Parse(v VerifiedRequest) ([]Event, error) // pure: no context, no I/O, no secrets
}
```

The edge owns everything above `Parse`; adapters own `Descriptor` and `Parse` only. Conformance (Epic 17) adds: `Parse` is deterministic, does no I/O (static check), ignores tenant fields in the body, rejects events that fail their schema, and `ProviderRetryHorizon` is not shorter than the provider's documented schedule.

### Data model summary

| Table | Keys and FKs | RLS / grants | Notes |
|---|---|---|---|
| `inbound_binding` | PK `(kind, route_key)`; FK `(tenant_id, endpoint_id) → inbound_endpoint ON DELETE SET NULL (endpoint_id)`; FK `tenant_id → tenants` **no cascade** | Tenant policies for `nava_core` INSERT/UPDATE; allow-listed `inbound_binding_lookup FOR SELECT TO nava_inbound USING (retired_at IS NULL)`; column grant `SELECT (kind, route_key, tenant_id, endpoint_id)`; **no DELETE for any role** | Tombstones forever |
| `inbound_endpoint` | PK `(tenant_id, id)`, `id uuid DEFAULT gen_random_uuid()`; FK `(tenant_id, principal_id) → principals` | Tenant; `nava_core` CRUD; `nava_inbound` SELECT | `CHECK` by kind (P8): a `mailbox` endpoint has no scheme, credential refs, pins or trust; a webhook endpoint has exactly what its scheme needs |
| `inbound_credential_fingerprint` | PK `(tenant_id, endpoint_id, slot)`; `UNIQUE (scheme, fingerprint)`; FK → `inbound_endpoint ON DELETE CASCADE` | Tenant; `nava_core` only | D27-15 |
| `inbound_delivery` | PK `(tenant_id, endpoint_id, delivery_key)`; FK → `inbound_endpoint ON DELETE CASCADE`; `INDEX (expires_at)` | Tenant; `nava_inbound` INSERT; `nava_purge` via two allow-listed `keyExpired` entries | Conflict target of D27-7(c) |
| `inbound_event` | PK `(tenant_id, id)`; FK `(tenant_id, endpoint_id) → inbound_endpoint ON DELETE SET NULL (endpoint_id)`; `delivery_key` a plain column, **no FK to `inbound_delivery`** | Tenant; `nava_inbound` INSERT; read only with the explicit permission `inbound_event.read` (N4); excluded from exports | Outlives the dedup row (P1); `status ∈ {accepted, unparsed, uncorrelated, rejected_principal, processed}`; `(tenant_id, endpoint_id, received_at DESC)` index only when a list API exists; no GIN |
| `inbound_correlation` | PK `(tenant_id, correlation_ref)`; FK `(tenant_id, endpoint_id) → inbound_endpoint ON DELETE CASCADE` | Tenant; workflow activity role | Epic 21 |

## 5. Invariants touched

| Inv. | Effect | Status |
|---|---|---|
| **I1** | Five new tenant tables with `tenant_id` in every PK and FK (composite FKs stop a wrong candidate tenant at the lowest layer, N2). `inbound_binding` adds one CI-1 allow-list entry; `inbound_delivery` adds two `nava_purge` entries reusing `keyExpired`. | Holds |
| **I2** | Reading stated in D27-4: a platform-written binding selected by a locator whose **endpoint-unique** credential the request verified. D27-15 enforces uniqueness. No ADR-001 erratum (CTO ruling 3). For email, the trusted fact is the gateway-attested envelope recipient on a never-reassigned route. | Holds |
| **I3** | New role `nava_inbound` in `db/grants.yaml` with column grants; no grant on fingerprints; no DELETE on bindings for anyone; CI-3, CI-4 cover it. | Holds |
| **I4** | The edge writes no records; the activity writes through the pipeline as the bound principal, re-checking liveness. | Holds |
| **I5** | Derived records obey the bound principal's ACLs and masks. Raw `inbound_event` payloads need `inbound_event.read` and are excluded from exports (N4). | Holds |
| **I6** | The edge only inserts outbox rows; correlation produces an outbox `signal` row; the relay alone starts and signals. | Holds |
| **I7** | Dedup + event + outbox in one transaction, kept for the provider's retry horizon; duplicate is a no-op 200; unparsed events are re-driven, not re-received. | Holds |
| **I8** | Pure adapters behind a contract; schemes are platform code; endpoints are configuration. | Holds |
| **I9** | Each inbound event starts a causation chain at depth 0. | Holds |

## 6. Options considered

| # | Option | Why it lost |
|---|---|---|
| **A (chosen)** | Separate edge, locator + endpoint-unique credential, integration principal, outbox handoff | — |
| **R1** | Routes inside `nava-core` | Pre-auth parsing beside a role that reads `records`. |
| **R2** | Token-exchange gateway minting Keycloak tokens | One credential store that acts as any tenant. |
| **R3** | Tenant id in the path | G8-5 forbids it; leaks tenant ids. |
| **R4** | Audit every rejection in `platform_audit_log` | Attacker-driven audit writes; A3 writer and sets would need an amendment. |
| **R5** | New principal kind `inbound` | A second source of group membership. |
| **R6** | mTLS at the shared ingress with a cert header | Header trust is a forgery path. |
| **R7** | CA-based client-cert trust | Any cert from that CA passes. |
| **R8** | Email tenant from headers or sender | Sender-controlled. |
| **R9** | 409 on duplicate | Providers retry non-2xx. |
| **R10 (rev 1)** | Tenantless fingerprint registry table | Needs a `global-tables.yaml` entry and a new allow-listed writer; a global `UNIQUE` on an RLS table already enforces cross-tenant uniqueness (P2). |
| **R11 (rev 1)** | Random suffix on every mailbox name instead of tombstones | Ugly addresses; the tombstone closes B2 alone. Product may add a suffix later. |
| **R12 (rev 1)** | "Endpoints are never hard-deleted" (P3 option 2) | Keeps secret refs and pending correlations alive forever for nothing; `SET NULL` lets endpoint data go while the route tombstone stays. |
| **R13 (rev 1)** | One installation-wide Teams bot under `provider-jwt` | The credential proves "Microsoft sent this", not which tenant; the tenant would come from the URL. Out of scope (CTO ruling 2). |
| **R14 (rev 1)** | 400 on post-verify parse failure | Silent loss after a parser fix (T4). |
| **R15 (rev 1)** | Store attachment bytes in `inbound_event` | Tens of MB TOASTed per mail in a tenant table; needs a blob port first. |

## 7. G8 coverage

| G8 criterion | Where |
|---|---|
| Per-tenant, per-adapter endpoints | D27-2, D27-3, D27-14 |
| HMAC or mTLS, chosen per adapter | D27-6 (plus `provider-jwt` for per-tenant app registrations) |
| Replay protection | D27-7 |
| Credential bound to one service identity | D27-5, D27-15 |
| Tenant from the verified credential only | D27-4, D27-9, D27-15 |
| Inbound email on the same terms | D27-12 |

## 8. Risks and residuals

| # | Residual | Mitigation | Owner | Revisit trigger |
|---|---|---|---|---|
| **IR1** | A leaked endpoint secret injects events into that one tenant as its principal. | Per-endpoint credentials (D27-15), two-slot rotation, disable on next request, per-endpoint limits. | Security reviewer | A request to share one credential (refused by constraint) |
| **IR2** | Email authenticates the address, not the sender. | Sender gets no ACLs; DMARC-gated contact match. | Solution Architect | Authenticated email submission required |
| **IR3** | tx1 sets a candidate tenant before verification. | tx1 is read-only and commits nothing; tx2 uses the verified tenant; CI-D1 asserts zero rows on every 401 path. | Technical Architect | Any write placed in tx1 |
| **IR4** | `nava-inbound` decrypts tenant secrets (KEK access). | Separate role and deployable. | CTO (D21) | D21 RFC |
| **IR5** | One more service. | Same module and pipeline. | Technical Lead | — |
| **IR6** | Unused `client_credentials` secret on a pure-inbound integration principal. | Operator may discard it. | Technical Lead | — |
| **IR7** | Tenant custom domains need forwarding. | Deferred. | Solution Architect | First tenant that cannot forward |
| **IR8 (N1)** | `provider-jwt` tokens are bearer tokens (Bot Framework: ~1 h lifetime, body unsigned). Anyone who sees one can post arbitrary bodies with new delivery ids into **that one tenant's** endpoint until it expires. | Never log `Authorization`; `dedup_horizon ≥ token lifetime`; endorsement and `serviceUrl` checks in the verifier (to confirm in S2); damage bounded to one tenant by D27-15. Severity Medium. | Security reviewer | Any provider-jwt adapter whose provider signs the body (then prefer that) |
| **IR9** | `409 credential_in_use` / `409 route_taken` tell tenant A that someone holds that credential or name. | Same oracle `tenant_email_domain` already exposes; one stable code that names nobody. | Security reviewer | — |
| **IR10** | Providers that present one certificate or one app identity for all customers cannot use `mtls-pinned` / `provider-jwt`. | Use `hmac-sha256` with a per-endpoint secret; shared Teams bot is an Epic 21 open item. | Solution Architect | Epic 21 S2 desk check |
| **IR11 (offboarding guard, P3)** | If tenant offboarding deletes `inbound_binding` rows, B2 returns one step later (offboard B, A takes `acme-support`). | FK to `tenants` without `ON DELETE CASCADE`; no runtime role has DELETE on `inbound_binding`. **The offboarding RFC must keep `inbound_binding` tombstones.** This is deliberately the opposite of `email_domain_release`, which frees domains: do not copy that pattern here. | Solution Architect | The tenant offboarding RFC |
| **IR12** | Pepper rotation needs every HMAC fingerprint recomputed from the secrets port. | Rare operator job; documented with D21. | Technical Lead | D21 RFC |
| **IR13** | Mail attachments are not stored. | Metadata and hash recorded; sender can re-send. | Solution Architect | A blob-storage port decision, or the first tenant requiring attachments |

## 9. Test and acceptance spec (isolation suite, CI-2 style; every route in `boundary_paths.go`)

| # | Test | Catches |
|---|---|---|
| **CI-D1** | Signed with A's secret, payload names B → lands in A. A's `endpoint_id` with B's secret; B's with A's; unknown id; a mailbox `route_key` sent as `endpoint_id`; disabled, retired or deleted endpoint; tombstoned principal; out-of-window timestamp → byte-identical 401 and zero rows written in any table | D27-3, D27-4, D27-9, IR3 |
| **CI-D2** | Same delivery twice → one event, one outbox row, second response `200 duplicate`; a retry with the same `webhook-id` and a fresh timestamp 48 h later → still `200 duplicate`; an old timestamp outside the window → 401 | D27-7, T2 |
| **CI-D3** | `nava_inbound` cannot read `records`, `audit_log`, `inbound_credential_fingerprint`, `principals` beyond liveness columns, or another tenant's `inbound_*` rows; cannot UPDATE or DELETE anything. No role can DELETE from `inbound_binding`. | D27-1, D27-3, I3 |
| **CI-D4** | mTLS: unpinned cert, another endpoint's pin, no cert, forged `X-Client-Cert` → 401 (plus TA spike S1: resumed TLS 1.3 session, HTTP/2 reuse across endpoint ids) | D27-6 |
| **CI-D5** | `provider-jwt`: wrong `aud`, foreign `iss`, expired, `alg=none`, key from another JWKS, wrong discriminator claim → 401 | D27-6 |
| **CI-D6** | Email: recipients in A and B → one delivery each; `To:` naming B with envelope recipient A → A only; B's reply token to A's mailbox → `uncorrelated`; non-gateway caller → 401; a 3 MiB message → text truncated with `truncated = true`, attachments as metadata only; two mails with the same sender `Message-ID` → two events | D27-12, T8, T9 |
| **CI-D7** | Callback with B's `correlation_ref`, or A's ref through a different A endpoint → no signal; a correlated callback for a step the workflow no longer awaits → ignored | D27-13 |
| **CI-D8** | Rejected requests write no audit row; endpoint lifecycle writes exactly one `audit_log` row; no secret or `Authorization` value in audit, logs, metrics or export; `inbound_event` absent from export and unreadable without `inbound_event.read` | D27-10, D27-11, N4 |
| **CI-D9** | Adapter conformance: deterministic, no I/O, ignores tenant fields, declared retry horizon ≥ documented | D27-8, I8 |
| **CI-D11** | Same SPKI pin, same `(iss, aud, discriminator)` or same HMAC secret on a second endpoint — in another tenant **or the same tenant** → `409 credential_in_use`; after the `previous` slot expires, the fingerprint is free | D27-15, B1 |
| **CI-D12** | Bind mailbox `x` to B, retire it, delete B's endpoint → A binding `x` gets `409 route_taken`; mail to `x` is dropped and writes no row in A; B re-binds `x` → works | D27-3, B2 |
| **CI-D13** | Post-verify parse failure → 202, one `unparsed` event, no outbox row; re-drive after fix → one outbox row; a provider retry of the same delivery → `200 duplicate` with no second event | D27-8, T4 |
| **CI-D14** | Principal tombstoned between edge and activity → activity fails non-retryably, event `rejected_principal`, no record written | D27-5, N6 |

CI-D10 (timing) is removed (CTO ruling 4).

## 10. Unverified assumptions and spikes

| # | Assumption | Spike |
|---|---|---|
| 1 | One Go 1.27.4 listener with `RequestAnyClientCert` serves HMAC and pinned-mTLS endpoints, including resumed TLS 1.3 sessions and HTTP/2 reuse across endpoint ids. `CertificateVerify` is confirmed from source (T11). | **S1** (TA), ~1 h, no CPU slot |
| 2 | The chosen mail vendor (or our receiver) reports the envelope recipient and a stable delivery id, and can sign its posts or present a client certificate. SendGrid Inbound Parse does not sign (N7). | **S3** on the vendor Q1 picks |
| 3 | Bot Framework per-tenant registration: `aud` unique per tenant, endorsement and `serviceUrl` checks feasible; or the shared-bot model, which is out of scope here. | **S2** (TA desk check), owned by Epic 21 |
| 4 | Secret decrypt cost per request through the Epic 17 port. | `Performance pending` once story 2 runs |
| 5 | Standard Webhooks details | **Confirmed** by the TA (T3); folded into D27-6 |

**Budgets (proposed, unverified):** `nava-inbound` request → 202 committed p95 ≤ 300 ms, p99 ≤ 1 s (`Performance pending` once story 2 runs). `inbound_delivery` rows ≤ deliveries/day × 7 days per tenant. Story 1's PR includes `EXPLAIN (ANALYZE, BUFFERS)` for the binding lookup and the dedup insert at ~1M deliveries and 10k endpoints (integration test, no CPU slot).

## 11. Open questions

| # | Question | Who answers |
|---|---|---|
| **Q1** | Mail gateway: self-hosted SMTP receiver or a vendor that signs its inbound posts? Business tradeoff (vendor, cost). | Human, via CTO |
| **Q5** | Epic 21: one Teams bot per tenant or one for the installation? If one, Teams needs its own tenant-binding decision. | Epic 21 (S2), not ADR-011 |

Q2 (I2 reading) is settled by CTO ruling 3; Q3 (`200 duplicate`) by Security; Q4 (binding shape) by the Postgres specialist.

## 12. Response — round 1

### Blocking

| Item | Resolution | Where |
|---|---|---|
| **B1** shared provider credential → cross-tenant injection | **Accepted.** `inbound_credential_fingerprint` with global `UNIQUE (scheme, fingerprint)`, per-scheme fingerprints (peppered HMAC, SPKI, `iss‖aud‖discriminator`), no grant to the edge. Shared-certificate and shared-app providers cannot register twice. CI-D11. | D27-6, D27-15, IR10 |
| **B2** reused mailbox `route_key` | **Accepted.** `inbound_binding` rows are tombstones: `retired_at`, PK `(kind, route_key)`, no DELETE for any role, cross-tenant INSERT → `409 route_taken`, retired routes invisible via the pinned lookup policy. CI-D12. | D27-3, IR11 |
| **T1** `provider-jwt` with a shared `aud` | **Accepted per CTO ruling 2.** `provider-jwt` only where each endpoint has its own `aud`; uniqueness via D27-15; bearer-token replay recorded as IR8; shared bot out of scope, open item Q5 for Epic 21. | D27-6, IR8, Q5 |
| **P1** event→delivery FK vs purge | **Accepted.** `inbound_event` FK to `inbound_endpoint`, `delivery_key` plain column, PK `(tenant_id, id)`. | §4 data model |
| **P2** fingerprint registry shape | **Accepted as written** (CTO ruling 1). | D27-15 |
| **P3** tombstone and endpoint FK | **Accepted; chose `ON DELETE SET NULL (endpoint_id)`** with `CHECK (retired_at IS NOT NULL OR endpoint_id IS NOT NULL)`; FK to `tenants` without cascade; offboarding guard IR11. | D27-3, IR11, R12 |

### Non-blocking

| Item | Resolution |
|---|---|
| **N1** provider-jwt bearer replay | Folded: IR8, `dedup_horizon ≥ token lifetime`, never log `Authorization`, checks added to S2. |
| **N2** composite keys | Folded, with P1's change (§4 data model). |
| **N3** `(kind, route_key)` | Folded (D27-3); every route filters on `kind`; CI-D1 case added. |
| **N4** `inbound_event` bypasses field ACLs | Folded: explicit `inbound_event.read` permission, excluded from exports (I5, CI-D8). |
| **N5** timing test | Folded per CTO ruling 4: dummy HMAC and CI-D10 removed. |
| **N6** liveness at activity time | Folded (D27-5, CI-D14). |
| **N7** unsigned inbound-parse vendors | Folded: such vendors are not eligible (D27-12b); added to S3 and Q1. |
| **T2** dedup horizon | Folded: `max(2 × window, provider retry horizon, token lifetime)`, default 7 days, every scheme (D27-7, CI-D2). |
| **T3** Standard Webhooks details | Folded: `v1,` list parsing, 192-bit minimum for provider secrets, 256 bits for ours (D27-6). |
| **T4** parse failure | Folded: `unparsed` event, 202, operator re-drive (D27-8, CI-D13). |
| **T5** dummy HMAC | Folded (same as N5). |
| **T6** verify inside the transaction | Folded: two transactions, verify with no connection held, background JWKS refresh (D27-4). |
| **T7** per-IP limit behind passthrough | Folded: PROXY v2, endpoint-keyed bounded limiter as primary pre-verify limit (D27-1, D27-9). |
| **T8** `Message-ID` dedup | Folded: gateway delivery id ‖ recipient (D27-12e, CI-D6). |
| **T9** mail cap and attachments | Folded per CTO ruling 5: 1 MiB mail cap; attachment bytes out of scope, metadata only; gateway SMTP limit 25 MiB (D27-12c, IR13). |
| **T10** signal hop | Folded (D27-13, CI-D7). |
| **T11** `RequestAnyClientCert` | Confirmed; S1 kept for resumption and HTTP/2. |
| **T12** `kind` filter | Folded (D27-3). |
| **T13** `RETURNING 1` | Folded (D27-7c). |
| **T14** I2 reading | Settled by CTO ruling 3 and D27-15. |
| **P4** retired filter in policy | Folded (D27-3). |
| **P5** column grant | Folded (D27-1). |
| **P6** v4 uuid + `route_key` CHECK | Folded (D27-2, D27-3); base32 encoding dropped. |
| **P7** `expires_at` purge | Folded (D27-7d). |
| **P8** CHECK by kind | Folded (§4 data model). |

The Postgres specialist offered to write story 1's DDL; I accept, for the Technical Lead to route at PLAN.

## Sequencing note for PLAN

Implementation waits for Epic 17's secrets port and tenant-local adapter registry. Stories along the interface:
1. **Endpoint registry** (`nava-core`, migrations; DDL by the Postgres specialist): `inbound_endpoint`, `inbound_binding`, `inbound_credential_fingerprint`, API, tenant audit, grants, CI-D3 (grant part), CI-D11, CI-D12.
2. **Inbound edge with `hmac-sha256`** (`cmd/nava-inbound`, `internal/inbound`): two-transaction verify, dedup, events, outbox, limits, uniform 401, CI-D1, D2, D8, D13, D14. Depends on 1.
3. **`mtls-pinned` and `provider-jwt`** (`internal/inbound/scheme`): S1, CI-D4, D5. Depends on 2.
4. **Mail ingress** (gateway adapter, mailbox fan-out): S3, CI-D6. Depends on 2 and Q1.
5. **Epic 21 correlation**: `inbound_correlation`, signal hop, CI-D7. In Epic 21's plan.
