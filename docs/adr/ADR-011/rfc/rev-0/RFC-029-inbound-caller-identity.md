---
type: rfc
id: RFC-029
title: "D27: Inbound caller identity for webhooks, provider callbacks and inbound email"
status: DRAFT (rev 0, for critique round 1)
date: 2026-12-08
issue: TICK-37
author: Solution Architect
reviewers: Technical Architect, Security & Multi-Tenancy Reviewer (round 1); Postgres & Data Modeling Specialist (data model, if the CTO routes it)
target-adr: ADR-011 (assumed next free number; highest in repo is ADR-010)
gates: Epic 18 (TICK-21), Epic 21 (TICK-24)
depends-on: Epic 17 (TICK-20) secrets port and tenant-local adapter registry (D21, not yet decided)
---

# RFC-029: Inbound caller identity (D27)

> **Invariants source.** The project description defines no invariants. As in ADR-004-A3 and ADR-007, this RFC is checked against [[ADR-001-platform-blueprint]] §1, **I1–I9**. My role brief speaks of eight invariants; ADR-001 has nine (I9 was added for G5). I check all nine.
>
> **Numbering.** The highest RFC in the repo is RFC-028 and the highest ADR is ADR-010, so this is **RFC-029**, targeting **ADR-011**. If an unmerged RFC-029 exists in another issue thread, renumber on archive.

## In plain words

Today every caller of the platform is a person or a backend that signs in through Keycloak and presents a token; the token tells us which customer (tenant) the call belongs to. Three kinds of caller cannot do that: a third-party system posting an event to us (webhook), an approval provider such as Teams answering a request we sent (provider callback), and an email arriving at a support address. This RFC gives each of them a way to prove who they are, and makes the tenant follow from that proof, never from anything the caller writes into the request.

## 1. Summary

- **One new internet-facing service, `nava-inbound`, with its own database role `nava_inbound`.** It verifies the caller, records the delivery once, and writes an event plus an outbox row. It never writes records, never starts workflows, never reads `records`. Everything after that goes through the existing outbox → workflow → write pipeline (I4, I6).
- **Per-tenant, per-adapter endpoints** `POST /in/v1/{endpoint_id}`, where `endpoint_id` is a 128-bit random **credential locator**, like a JWT `kid`. The tenant is the one on the platform-written binding row **whose credential verified the request**. A path, header or payload that names a tenant is never read for tenancy.
- **Each endpoint is bound to exactly one service identity: an existing ADR-007 D4 integration principal** (`principals.kind = 'integration'`) in the same tenant. Inbound work acts under that principal's groups, ACLs and masks, and is audited as that principal. No new principal kind.
- **Caller authentication is chosen per adapter from a closed, platform-owned set of schemes:** `hmac-sha256` (default; Standard Webhooks shape), `mtls-pinned` (client certificate pinned by SPKI hash on the endpoint) and `provider-jwt` (provider-signed token, e.g. Bot Framework). Adapters declare which schemes they support; they cannot add one.
- **Replay protection = signed timestamp window (default ±300 s) + per-endpoint delivery dedup** in a tenant table, committed in the same transaction as the event and outbox row (I7).
- **Inbound email:** the authenticated caller is the platform's **mail gateway** (installation-scoped, mTLS or HMAC); the tenant comes from the **envelope recipient** it attests, through a platform-written mailbox binding. The sender is evidence only, never identity or tenancy.
- **What the human/CTO must accept:** a second tenant-resolution path beside D26 (I2 reading in §5), one more deployable and role, an implementation that cannot start before the Epic 17 secrets port exists, and the email-gateway vendor choice (open question Q1).

## 2. Context

- **G8 (TICK-2)** lists six criteria; §7 maps each to a decision.
- **D26** resolves the tenant from a validated Keycloak token via `tenant_identity_binding`. Inbound callers have no token.
- **ADR-007 D4 / S24 (TICK-804)** delivered the integration principal: a `client_credentials` service account, member of one organization, synced as `principals.kind = 'integration'`, refused on every CI-2 cross-tenant path (CI-E5).
- **ADR-004-A3** gives `platform_audit_log` for tenantless subjects, written only by `nava_onboard`, with closed `subject_type` and `source` sets.
- **Epic 17 (TICK-20)** will provide ports, the tenant-local adapter registry and a tenant-scoped secrets port. **Not built; D21 and the KEK placement are undecided.**
- **Epic 18** ACs already require: tenant from the verified credential before the payload is read; unknown endpoint, wrong tenant and bad signature get the same response; constant-time compare; bounded timestamp window; replayed nonce rejected; email tenant from the receiving address.
- **Epic 21** ACs: a callback carrying another tenant's or another registration's request id never signals that workflow; request ids are unguessable and bound to tenant, provider registration and workflow step.
- **No inbound code exists today** (`grep` of `internal/` finds no webhook or inbound handler). M1 has no unauthenticated inbound path.

## 3. Bounded contexts and domain model

| Context | Owns | Never does |
|---|---|---|
| **Inbound edge** (`nava-inbound`, package `internal/inbound`) | Route, size cap, binding lookup, scheme verification, replay window, delivery dedup, event + outbox write | Parse provider semantics, write records, start workflows, read `records` |
| **Adapter** (Epic 17, inbound side) | Declares schemes, limits and event schema; **pure** `Parse` of a verified request into typed events | Any I/O, DB access, secret access, tenant choice |
| **Endpoint registry** (`nava-core`, `/api/v1/inbound-endpoints`) | Create / rotate / disable endpoints, bind to an integration principal; tenant audit | Verify deliveries |
| **Durable path** (relay + workflows, unchanged) | Turn `inbound_event` into record writes via the write pipeline under the bound principal; Epic 21 correlation → signal | Trust anything in the event payload for tenancy |

**Domain terms.** *Endpoint*: one tenant's configured receiver for one adapter. *Credential*: the secret, pinned certificate or provider trust configuration an endpoint verifies against. *Delivery*: one verified HTTP request (or one recipient of one email). *Inbound event*: a typed, schema-validated fact the adapter extracted from a delivery.

```mermaid
flowchart LR
  P["Provider / host app"] -->|"POST /in/v1/{endpoint_id}"| E["nava-inbound"]
  M["Mail gateway (installation caller)"] -->|"POST /in/v1/mail"| E
  E -->|"lookup (allow-listed)"| B[("inbound_binding")]
  E -->|"tenant tx: verify, dedup"| D[("inbound_delivery")]
  E -->|"same tx"| V[("inbound_event")]
  E -->|"same tx"| O[("outbox")]
  O --> R["relay"] --> W["workflow"] --> WP["write pipeline as bound integration principal"]
```

## 4. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **D27-1 · service** | Inbound verification runs in a separate binary `cmd/nava-inbound` (same Go module), on its own host name and listener, with DB role `nava_inbound`. Grants: `SELECT (route_key, kind, tenant_id, endpoint_id)` on `inbound_binding` via an allow-listed cross-tenant policy; under tenant RLS `SELECT` on `inbound_endpoint` and the principal-liveness columns of `principals`, `INSERT` on `inbound_delivery`, `inbound_event`, `outbox`. Nothing else. | Keeps the only unauthenticated internet surface away from `nava-core`'s grants. A bug in pre-auth parsing cannot read records (CI-9 style test). |
| **D27-2 · endpoint** | Route `POST /in/v1/{endpoint_id}`. `endpoint_id` is 128 bits from `crypto/rand`, base32, generated by the platform, never chosen by a caller. It is a **locator, not authority**: it selects which credential to try, as `kid` does for a JWT. | Per-tenant, per-adapter endpoints (G8-1) without a tenant id in the URL. Guessing an id gains nothing without the credential. |
| **D27-3 · binding** | Platform table `inbound_binding(route_key text PK, kind {endpoint, mailbox}, tenant_id uuid NOT NULL, endpoint_id uuid NOT NULL)`, `ENABLE`+`FORCE` RLS: tenant policy for `nava_core` writes (`WITH CHECK tenant_id = app.tenant_id`), plus one allow-listed `FOR SELECT TO nava_inbound USING (true)` policy (CI-1 allow-list grows by one, with `FOR` and `TO`). The row is written by `nava-core` in the same transaction as `inbound_endpoint`. | The pre-verification lookup is one enumerable cross-tenant path, the same shape as `tenant_identity_binding` in D26. |
| **D27-4 · tenant rule** | Resolution, in one transaction: (1) look up `route_key` → candidate `(tenant_id, endpoint_id)`; (2) `set_config('app.tenant_id', candidate, true)` in the DB helper; (3) read `inbound_endpoint` and its credential under RLS; (4) verify. **Only a successful verification makes the candidate the tenant.** On any failure the transaction rolls back having written nothing, and the response is the uniform 401 (D27-9). Path segments other than `endpoint_id`, all headers except those the scheme signs or needs, and the whole payload are ignored for tenancy. A payload `tenant_id` is data for the adapter, never read by the edge. | G8-5. A request signed with A's credential lands in A whatever it names; B's `endpoint_id` with A's secret fails verification. |
| **D27-5 · service identity** | `inbound_endpoint.principal_id` references `principals(tenant_id, id)` (composite FK) and must have `kind = 'integration'`, checked on write and on every delivery (a tombstoned or disabled principal → uniform 401). One credential binds to exactly one principal; one principal may own several endpoints. Record writes caused by an inbound event run as that principal (ACLs, masks, audit actor, `via_client_id` = its client). | G8-4. Reuses ADR-007 D4: no new principal kind, groups still come from Keycloak via group sync, CI-E5 already proves the principal stays in one tenant. |
| **D27-6 · schemes** | Closed set, implemented in `internal/inbound/scheme`, each a `Verifier`: **`hmac-sha256`** (Standard Webhooks shape: `webhook-id`, `webhook-timestamp`, `webhook-signature` over `id.timestamp.body`; secret ≥ 256 bits; `hmac.Equal`); **`mtls-pinned`** (the `nava-inbound` listener terminates TLS itself with `RequestAnyClientCert`; the endpoint holds 1–2 SHA-256 SPKI pins; no CA trust, no proxy header); **`provider-jwt`** (provider JWKS URL is platform config per adapter, not tenant input; `iss`, `aud` = the endpoint's configured provider app id, `exp` ±60 s, `alg` allow-list). First-party adapters may contribute a provider-specific `Verifier` (e.g. Slack `v0=` HMAC) through code review into this package; third-party adapters choose only from the set. The endpoint records exactly one scheme; the adapter declares which it allows. | G8-2, chosen per adapter. A tenant or plugin cannot weaken verification. Pinning stops "any cert from a public CA" acceptance. |
| **D27-7 · replay** | (a) Schemes with a signed timestamp reject outside `±window` (default 300 s, adapter may lower, never raise above 900 s). (b) Every scheme yields a `delivery_key` = SHA-256 of the provider delivery id, or of the signed `id.timestamp.body` when the provider has none. (c) `INSERT INTO inbound_delivery(tenant_id, endpoint_id, delivery_key, received_at) ON CONFLICT DO NOTHING` in the **same transaction** as the event and outbox rows. Conflict → **200 `duplicate`, nothing written**. (d) `nava_purge` deletes rows older than the adapter's declared `dedup_horizon` (≥ 2 × window, and ≥ the provider's retry horizon for `mtls-pinned` which has no signed time). | G8-3 and I7. A replay inside the window is not acted on; outside it is refused. 200 on duplicate stops a legitimate provider retrying after a lost ack. |
| **D27-8 · durable handoff** | After verification and dedup, `adapter.Parse` (pure) returns typed events; each is validated against the adapter's JSON Schema and written to `inbound_event` (tenant table) with an outbox row carrying references only (CI-7) and causation `(origin = delivery id, depth 0)` (I9). Response 202. A parse or schema failure after verification is 400 with a stable `code` (the caller is authenticated, so detail is safe) and writes only the dedup row. | I4, I6, I9. The edge never becomes a second write pipeline. |
| **D27-9 · uniform failure** | Unknown `endpoint_id`, disabled endpoint, dead principal, wrong credential, bad signature, missing scheme headers and an out-of-window timestamp all return the **same 401 body** (RFC 9457, `code: inbound_unauthenticated`). An unknown `endpoint_id` still runs one HMAC over the body against a fixed dummy key so timing does not separate "unknown" from "wrong". Size cap (default 1 MiB, adapter may lower) and per-source-IP rate limit apply **before** the lookup; per-endpoint rate limit after verification (429). | Epic 18 AC (same response); no endpoint-existence oracle. |
| **D27-10 · audit** | Endpoint create / rotate / disable / re-bind → the tenant's `audit_log` in the same transaction (A3-1 row "tenant admin's change"). Accepted deliveries are recorded by `inbound_delivery` and `inbound_event`; the records they cause are audited by the write pipeline as the bound principal. **Rejected requests are not audit entries**: they go to metrics `inbound_requests_total{adapter,scheme,outcome}` (no tenant or endpoint label before verification) and rate-limited structured logs. `platform_audit_log` is **not used** (see §6, option R4). | An attacker must not be able to write audit rows at line rate. A3's writer, `subject_type` and `source` sets stay untouched. |
| **D27-11 · rotation and secrets** | Credentials live in the Epic 17 tenant-scoped secrets port; `inbound_endpoint` stores secret references, never values. Up to two active credentials per endpoint (`current`, `previous` with `not_after` ≤ 7 days) for rotation; same for mTLS pins. Platform-generated HMAC secrets are shown once on create/rotate (`Cache-Control: no-store`), as S24 does. Provider-issued secrets (e.g. Slack signing secret) are entered by the tenant admin and never returned. | Zero-downtime rotation; no secret in audit, logs or export (Epic 17 AC). |
| **D27-12 · inbound email** | (a) Platform addresses `<mailbox>@<inbound mail domain>` and reply addresses `<mailbox>+r-<token>@…`; `<mailbox>` is a `route_key` in `inbound_binding` with `kind = mailbox`. (b) The **only caller** of `POST /in/v1/mail` is the installation's mail gateway, authenticated by `mtls-pinned` (self-hosted) or `hmac-sha256` (provider inbound-parse), configured as **installation config, not a DB row** (like Temporal certificates). It carries no tenant. (c) For each **envelope recipient** (`RCPT TO` as attested by the gateway; never `To`/`Cc`/`Delivered-To` headers) the edge resolves the mailbox binding and processes one delivery per recipient, each in its own tenant transaction; `delivery_key` = SHA-256(`Message-ID` ‖ normalized recipient). (d) The mailbox is bound to an integration principal (D27-5), which is the acting identity. (e) The sender is evidence: `From`, SPF/DKIM/DMARC results are stored on the event; a contact is matched only on DMARC `pass` with alignment, otherwise the requester is "unverified sender". The sender never gains ACLs. (f) A reply token is looked up under the tenant already resolved from the mailbox, so another tenant's token is simply not found. (g) Unknown recipients are dropped with a metric, never bounced. (h) Tenant custom domains: **forwarding only** in the first cut; direct MX for a tenant domain is deferred (trigger in §8). | G8-6. Email has no caller authentication; we authenticate the gateway and bind the tenant to the attested recipient, which is a platform-written row. |
| **D27-13 · provider correlation (Epic 21)** | Outbound requests to a provider carry `correlation_ref` = 128-bit random, stored in a tenant table with `(tenant_id, endpoint_id, workflow target, step)`. A callback event's `correlation_ref` is resolved by the workflow activity that consumes the event (not by the edge), **under the verified tenant's RLS and filtered by the `endpoint_id` that verified the delivery**; no match → event recorded as `uncorrelated`, nothing signalled. | Epic 21 ACs: another tenant's or another registration's request id never signals. |
| **D27-14 · registration** | Tenant admins manage endpoints and mailboxes via `/api/v1/inbound-endpoints` in `nava-core` (write pipeline, `If-Match`, `Idempotency-Key`). The adapter must be enabled for the tenant in the Epic 17 registry; the integration principal must already exist (operator step from S24). | Configuration, not code (I8); no operator ticket per webhook once the principal exists. |

### Adapter ↔ verifier interface (what the Technical Lead cuts stories along)

```go
// package internal/inbound — owned by the edge
type Scheme string // "hmac-sha256" | "mtls-pinned" | "provider-jwt" | first-party additions

type Request struct {
    EndpointID string
    Header     http.Header        // read-only copy
    Body       []byte             // raw, size-capped, unparsed
    PeerCert   *x509.Certificate  // nil unless the listener got one
    ReceivedAt time.Time
}

type Credential struct { // resolved under tenant RLS via the secrets port; never leaves the edge
    Scheme  Scheme
    Secrets [][]byte  // current, previous (hmac)
    Pins    [][32]byte // SPKI SHA-256 (mtls-pinned)
    Trust   ProviderTrust // issuer, JWKS ref, audience (provider-jwt)
    Window  time.Duration
}

type Verifier interface {
    Scheme() Scheme
    // Verify returns the delivery key and signed time, or ErrUnauthenticated.
    // Constant-time; no I/O except the JWKS cache for provider-jwt.
    Verify(ctx context.Context, r *Request, c Credential) (Delivery, error)
}

type Delivery struct { Key [32]byte; SignedAt time.Time; HasSignedTime bool }

// package internal/inbound/adapter — implemented by Epic 17 adapters
type Descriptor struct {
    Name, Version string
    Schemes       []Scheme      // allowed; endpoint picks one
    MaxBody       int64         // <= 1 MiB
    Window        time.Duration // <= 900s
    DedupHorizon  time.Duration
    EventSchemas  map[string]json.RawMessage // JSON Schema 2020-12 per event type
}

type VerifiedRequest struct { // built by the edge AFTER verification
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

The edge owns everything above `Parse`; adapters own only `Descriptor` and `Parse`. The conformance suite (Epic 17) adds: `Parse` is deterministic, ignores any tenant field in the body for routing, and rejects events that fail their schema.

## 5. Invariants touched

| Inv. | Effect | Status |
|---|---|---|
| **I1** | New tenant tables `inbound_endpoint`, `inbound_delivery`, `inbound_event`, correlation table: `tenant_id`, RLS + FORCE, `tenant_id` in every unique and foreign key. `inbound_binding` adds **one** entry to the CI-1 allow-list. | Holds; allow-list change is the I1 procedure, not a waiver |
| **I2** | The tenant comes from a **platform-written row** (`inbound_binding`, written by `nava-core` under RLS) **whose credential the request proved possession of**. This is I2's second source ("a row the platform wrote under RLS") plus proof of possession. The `endpoint_id` only selects the row; it is not trusted until the credential verifies. For email, the trusted fact is the gateway-attested envelope recipient. | Holds as I read it; **Q2 asks the reviewers to confirm this reading needs no ADR-001 erratum** |
| **I3** | New role `nava_inbound`, in `db/grants.yaml`; CI-3 and CI-4 cover it. No `BYPASSRLS`, no ownership. | Holds |
| **I4** | The edge writes no records. Record changes go through the write pipeline in a workflow activity, under the bound principal. | Holds |
| **I5** | Records written from inbound events obey the bound principal's ACLs and masks. `inbound_event` is readable only by tenant admins and the workflow activity role. | Holds |
| **I6** | The edge only inserts outbox rows; the relay is still the only starter/signaller. | Holds |
| **I7** | Dedup row + event + outbox in one transaction; duplicate is a no-op 200. | Holds |
| **I8** | Adapters are pure parsers behind a contract; schemes are platform code; endpoints are configuration. | Holds |
| **I9** | Every inbound event starts a causation chain at depth 0 with origin = delivery id. A workflow that sends outbound and receives its own echo is caught by the cycle rule. | Holds |

## 6. Options considered

| # | Option | Why it lost |
|---|---|---|
| **A (chosen)** | Separate `nava-inbound` edge, locator + verified credential, bound to an integration principal, outbox handoff | — |
| **R1** | Inbound routes inside `nava-core` under its role | The pre-auth parser shares a process and role that can read `records`. A parsing bug becomes a cross-tenant read. Cheaper to run (no new deployable), which is the real cost of A. |
| **R2** | Token-exchange gateway: a proxy verifies the provider, mints a Keycloak token for the integration principal, calls `/api/v1` | Reuses D26 fully, but the gateway must hold every tenant's client secret: one credential store that acts as any tenant. Adds a Keycloak round trip per webhook. |
| **R3** | Tenant id in the path (`/in/v1/{tenant_id}/{endpoint}`), set as candidate, then verify | Same security after verification, but G8-5 forbids the URL as a source, it leaks tenant ids to providers, and it invites a later "fast path" that trusts the segment. |
| **R4** | Audit every rejected request in `platform_audit_log` (TL brief suggestion) | Rejections are attacker-driven, so audit rows would be written at line rate by an unauthenticated party. A3 restricts the writer to `nava_onboard` and closes `subject_type`/`source`; extending it adds an amendment for no investigative value that metrics plus logs lack. Kept for endpoint lifecycle only, which is tenant-scoped and goes to `audit_log`. |
| **R5** | New principal kind `inbound` with no Keycloak account | Group membership would have to be platform-owned for these principals, breaking "Keycloak is the source of groups" (A.4). Saves one operator step per tenant; not worth a second membership source. |
| **R6** | mTLS terminated at the shared ingress, client cert passed in a header | Header trust between ingress and service is a forgery path if any route bypasses the ingress. `nava-inbound` terminates TLS itself on its own host name (TLS passthrough). |
| **R7** | CA-based client-cert trust per tenant | Any certificate from that CA passes, including a public CA's. Pins are per endpoint. |
| **R8** | Email tenant from `To:`/`Delivered-To:` headers or sender domain | Sender-controlled. Envelope recipient from the authenticated gateway only. |
| **R9** | Return 409 on a duplicate delivery | Providers retry non-2xx; a lost ack would loop until the provider gives up and may disable the endpoint. The duplicate is still not acted on. |

## 7. G8 coverage

| G8 criterion | Where |
|---|---|
| Per-tenant, per-adapter endpoints | D27-2, D27-3, D27-14 |
| HMAC or mTLS, chosen per adapter | D27-6 (plus `provider-jwt`, needed for Epic 21's Teams-style providers) |
| Replay protection | D27-7 |
| Credential bound to one service identity | D27-5 |
| Tenant from the verified credential only | D27-4, D27-9 |
| Inbound email on the same terms | D27-12 (gateway is the authenticated caller; recipient binding gives the tenant) |

## 8. Risks and residuals

| # | Residual | Mitigation | Owner | Revisit trigger |
|---|---|---|---|---|
| **IR1** | A leaked endpoint HMAC secret lets an attacker inject events into that one tenant as its integration principal, within that principal's ACLs. | Per-endpoint secrets, two-slot rotation, disable takes effect on the next request (no cache), per-endpoint rate limit. | Security reviewer | A request to share one secret across endpoints or tenants (refused) |
| **IR2** | Email is address-level, not sender-level, authentication: anyone can email a tenant's public mailbox. | Same as a public web form; sender never gains ACLs; DMARC-gated contact match. | Solution Architect | A requirement for authenticated email submission |
| **IR3** | The candidate tenant is set **before** verification in order to read the credential under RLS. | The transaction reads only `inbound_endpoint` and the secret, writes nothing until verification succeeds, and rolls back on failure. CI test asserts no row is written on any 401 path. | Technical Architect | Any write placed before `Verify` |
| **IR4** | `nava-inbound` must decrypt tenant HMAC secrets, so it holds KEK access (Epic 17). | Separate role and deployable; KEK decision (D21) must state it. | CTO (D21) | D21 RFC |
| **IR5** | One more service to run and patch. | Same module and pipeline; health/readiness per `service-observability`. | Technical Lead | — |
| **IR6** | The S24 integration principal for a pure-inbound provider has an unused `client_credentials` secret. | Operator may discard it at registration (shown once, never stored). | Technical Lead | — |
| **IR7** | Tenant custom domains need forwarding; no direct MX. | Deferred. | Solution Architect | First tenant that cannot forward, then a verified-domain binding RFC |

## 9. Test and acceptance spec (isolation suite, CI-2 style; every route in `boundary_paths.go`)

| # | Test | Catches |
|---|---|---|
| **CI-D1** | Signed with A's secret, payload names tenant B → lands in A. A's `endpoint_id` with B's secret, B's `endpoint_id` with A's secret, unknown `endpoint_id`, disabled endpoint, tombstoned principal, out-of-window timestamp → byte-identical 401, and zero rows written in any table | D27-4, D27-9, IR3 |
| **CI-D2** | Same delivery twice in the window → one event, one outbox row, second response 200 `duplicate`; same body with a new timestamp outside the window → 401 | D27-7, I7 |
| **CI-D3** | `nava_inbound` cannot `SELECT` `records`, `audit_log`, `principals` beyond liveness columns, or any other tenant's `inbound_*` rows; cannot `UPDATE`/`DELETE` anything | D27-1, I3 |
| **CI-D4** | mTLS: unpinned cert, pinned cert on another endpoint, no cert, header `X-Client-Cert` forged → 401 | D27-6 |
| **CI-D5** | `provider-jwt`: wrong `aud`, foreign `iss`, expired, `alg=none`, key from another provider's JWKS → 401 | D27-6 |
| **CI-D6** | Email: two recipients in tenants A and B → two deliveries, one per tenant; `To:` header naming B with envelope recipient A → A only; reply token of tenant B sent to A's mailbox → `uncorrelated`, nothing signalled; non-gateway caller on `/in/v1/mail` → 401 | D27-12 |
| **CI-D7** | Epic 21 callback with tenant B's `correlation_ref`, or A's ref through a different A endpoint → no signal | D27-13 |
| **CI-D8** | Rejected requests write no `audit_log` or `platform_audit_log` row; endpoint create/rotate/disable write exactly one `audit_log` row; no secret value in audit, logs, metrics or export | D27-10, D27-11 |
| **CI-D9** | Adapter conformance: `Parse` is deterministic, does no I/O (static check), ignores tenant fields in the body | D27-8, I8 |
| **CI-D10** | Timing: unknown vs known-wrong endpoint response time distributions indistinguishable within noise (unit-level, no CPU slot) | D27-9 |

## 10. Unverified assumptions (verify-by-spike candidates)

1. **Go `crypto/tls` with `ClientAuth: RequestAnyClientCert`** on a dedicated listener lets one listener serve both mTLS and non-mTLS endpoints and expose `PeerCertificates` for pinning, with no renegotiation needed. Unverified; 1-hour spike.
2. **Mail gateway envelope recipient.** I assume SES receipt notifications, SendGrid Inbound Parse (`envelope` field) and Mailgun routes (`recipient`) all report the SMTP envelope recipient, and that a self-hosted Go SMTP receiver can attest it. Unverified per vendor; desk check plus one spike on the chosen vendor.
3. **Bot Framework / Teams callback JWT** fits `provider-jwt` (issuer, JWKS, `aud` = app id). Unverified against current Microsoft docs; check when Epic 21 picks its first provider.
4. **Secret decrypt cost per request** through the Epic 17 port. I don't have the data. If it matters, a per-process cache keyed by `(tenant, endpoint, secret version)` with a short TTL; that is a `Performance pending` item, not a design spike, because it changes no schema or API.
5. **Standard Webhooks** header names and signing string as stated in D27-6. Desk check against the spec before the ADR.

## 11. Open questions

| # | Question | Who answers |
|---|---|---|
| **Q1** | Email gateway: self-hosted SMTP receiver (no vendor, we run port 25 and spam filtering) or a provider inbound-parse service (new vendor, recurring cost)? The design works for both; the choice is a business tradeoff. | Human, via CTO |
| **Q2** | Does D27-4 fit I2 as written ("a row the platform wrote under RLS"), or do you want an ADR-001 erratum that names "a credential verified against a platform-written binding" as a source? I think it fits; an erratum is cheap if you disagree. | Security reviewer, Technical Architect |
| **Q3** | Is 200 `duplicate` (R9) acceptable against Epic 18's "a replayed inbound event is rejected"? I read "rejected" as "not acted on". | Security reviewer |
| **Q4** | `inbound_binding` as an RLS table with one allow-listed `TO nava_inbound` SELECT policy, versus a tenantless table like `tenant_identity_binding`. Which matches the CI-1 allow-list conventions better? | Postgres & Data Modeling Specialist |

## Sequencing note for PLAN

Implementation cannot start before Epic 17 delivers the secrets port and the tenant-local adapter registry. The seam for stories is the interface above:
1. **Endpoint registry** (`nava-core`): `inbound_endpoint`, `inbound_binding`, API, tenant audit, grants.
2. **Inbound edge with `hmac-sha256`**: `nava-inbound`, role, lookup, verify, dedup, event + outbox, uniform 401, CI-D1–D3, D8, D10.
3. **`mtls-pinned` and `provider-jwt` schemes**: CI-D4, D5 (independent of 4).
4. **Mail ingress**: gateway adapter, mailbox bindings, per-recipient fan-out, CI-D6 (after Q1).
5. **Epic 21 correlation**: correlation table and resolution, CI-D7 (belongs to Epic 21's plan).

Stories 1 and 2 touch disjoint packages (`internal/server` + migrations vs. `cmd/nava-inbound` + `internal/inbound`); 2 depends on 1's migrations merged.
