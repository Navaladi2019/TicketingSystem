---
type: adr
id: ADR-011
title: "D27: inbound callers (webhooks, provider callbacks, inbound email) get their tenant from a platform-written binding whose endpoint-unique credential the request verified"
status: ACCEPTED
accepted: 2026-12-08 (Solution Architect verdict, TICK-37 comment thread 01a25550-8b62)
date: 2026-12-08
issue: TICK-37
rfc: docs/adr/ADR-011/rfc/RFC-029-inbound-caller-identity.md (rev 1, final; rev-0/ and rev-1/ archived; thread under TICK-37 comment 01a25539-ed15-7988-937e-a6c114baf138)
supersedes: none
gates: "Epic 18 (TICK-21), Epic 21 (TICK-24)"
depends-on: "Epic 17 (TICK-20) secrets port and tenant-local adapter registry (D21)"
deciders: "Solution Architect (author); Security & Multi-Tenancy Reviewer (round 1 CHANGES B1, B2; round 2 APPROVE, B2 conditional on the mailbox canonical form, folded in as D11); Technical Architect (round 1 CHANGES T1; round 2 T1 RESOLVED, N-T1a/b folded in as D7); Postgres & Data Modeling Specialist (round 1 CHANGES P1-P3; round 2 APPROVE, notes folded in); CTO (chair; six rulings at round 1, comment 01a25546; fold-in list at round 2, comment 01a2554b)"
---

# ADR-011: Inbound caller identity (D27)

**Status: ACCEPTED** on 2026-12-08 by the Solution Architect (TICK-37), under the merge and close policy set by vknavaladi. The comprehension Goldfish was run twice; the second paraphrase was correct. All three reviewers approved RFC-029 rev 1 in round 2. Security's B2 approval depends on the mailbox canonical form in **D11**. The CTO's round-2 fold-ins (mailbox canonical form, `provider-jwt` fingerprint encoding, discriminator rule, Postgres notes, squatting residual) are written in. No tie-break was needed.

> **Amended by [ADR-023](ADR-023-adapters-and-secrets.md)** (ACCEPTED, 2026-12-25). D1: `nava_inbound` may also read `tenant_secret`, `tenant_secret_key` (inbound kinds and wraps only) and `tenant_adapter`.

> **Amended by [[ADR-011-A1-customer-labels-in-addresses]] (ACCEPTED 2026-12-17).** Addresses carry a label per tenant, bindings are keyed by it, mailbox names are unique per tenant, and HTTP/2 is off.
>
> **Amended by [[ADR-011-A2-doorbell-only-callers]] (ACCEPTED 2026-12-25).** D7 to D10: an adapter whose content is never used stores no body, and only such an adapter may use the fixed-secret scheme `a2a-bearer`.

> **Amended by [ADR-007-A3](ADR-007-A3-operators-create-no-ticket-sign-in.md)** (PROPOSED, 2026-12-27; applies once accepted). D5: a webhook address acts as an enabled installed app of its tenant, not as a `kind = 'integration'` principal. The four liveness checks stay and read the installation. IR6 no longer applies. S34 therefore waits for S20 and S91.

> **Invariants source.** The project description defines no invariants. As in ADR-004-A3 and ADR-007, this ADR is checked against [[ADR-001-platform-blueprint]] §1, I1–I9.

## In plain words

- **What changes:** outside systems that cannot sign in will be able to send us information. There are three kinds: another product reporting that something happened (a *webhook*, an automatic web request from one system to another), an approval service such as Microsoft Teams sending back a person's answer (a *provider callback*), and an email to a customer's support address. Each customer gets its own receiving web address for each connected product. Each address has its own proof of identity, which no other address may use. The proof is one of: a shared secret used to sign each message, a client certificate we have recorded in advance, or a token signed by the provider. Which customer a message belongs to is decided by which address's proof checked out, never by what the message says. Email reaches us through our own mail-receiving component (the *mail gateway*), which proves its identity to us, and the mailbox name the mail was sent to decides the customer.
- **Why:** the planned integration and approval features (work packages Epic 18 and Epic 21) need these three kinds of caller, and none of them can sign in. Without this design they would be a way into another customer's data.
- **What you'll see when it's done:** a customer admin creates a receiving address and gives it to the outside product. The product's messages then arrive under that customer's *integration account*, a non-human account with its own permissions. A message with a wrong or missing proof, an unknown address or a timestamp more than five minutes off gets one identical "not authenticated" answer and is not stored. A copy of a message we already accepted is answered "OK, duplicate" and has no effect. Mail to an unknown mailbox is discarded.
- **Codes used below:** I1–I9 are the platform's nine invariants (ADR-001 §1); **I2** says the tenant may come only from a platform-verified source. D26 is how today's token callers get their tenant. S24 / ADR-007 D4 is the *integration principal* (the integration account above). B*n*, T*n*, P*n*, N*n* are review findings from the Security, Technical Architect and Postgres reviewers, kept in the archived RFC-029. CI-D*n* are this ADR's isolation tests; IR*n* are residual risks; S1–S3 are planned spikes. A *locator* is the random `endpoint_id` in the URL: it says which endpoint's proof to check and grants nothing by itself.

## Decision

**A separate service, `nava-inbound`, verifies each inbound caller against a credential that is unique to one endpoint. The tenant is the one on the platform-written binding that endpoint belongs to. The service only records the delivery and hands it to the outbox.** The full rationale and the interface code are in RFC-029 rev 1 §4, and the RFC D27-*n* numbers are given in brackets.

| # | Decision |
|---|---|
| **D1 · service** (D27-1) | `cmd/nava-inbound` runs in the same Go module, on its own host name. It terminates TLS itself behind L4 passthrough and accepts PROXY protocol v2 only from the ingress. Its role `nava_inbound` has: column `SELECT (kind, route_key, tenant_id, endpoint_id)` on `inbound_binding` through the allow-listed policy; under tenant RLS, `SELECT` on `inbound_endpoint` and on the liveness columns of `principals`; and `INSERT` on `inbound_delivery`, `inbound_event` and `outbox`. It has no other grant, and none on `inbound_credential_fingerprint`. |
| **D2 · I2 reading** (D27-4) | **Webhooks and callbacks:** the tenant comes from *a platform-written binding selected by a locator whose **endpoint-unique** credential the request verified*; D8 enforces "endpoint-unique". **Email:** the verified credential is the installation mail gateway's (D11c), and the tenant comes from the platform-written mailbox binding for the envelope recipient that gateway attests; mailbox names are canonical and never reassigned (D4), which plays the role "endpoint-unique" plays above. No ADR-001 erratum is needed. The URL path (apart from the locator), the headers (apart from those the scheme signs) and the payload are never read for tenancy. |
| **D3 · endpoints** (D27-2, D27-14) | The route is `POST /in/v1/{endpoint_id}`, where the segment must parse as a uuid (so it never collides with the fixed `/in/v1/mail` route), where `endpoint_id = inbound_endpoint.id uuid DEFAULT gen_random_uuid()` (v4, never v7). Tenant admins manage endpoints through `/api/v1/inbound-endpoints` in `nava-core`, using the write pipeline with `If-Match` and `Idempotency-Key`. The adapter must be enabled in the Epic 17 registry. |
| **D4 · bindings are tombstones** (D27-3) | `inbound_binding(kind ∈ {endpoint, mailbox}, route_key, tenant_id NOT NULL → tenants (no cascade), endpoint_id NULL, retired_at NULL)` has these constraints: `PRIMARY KEY (kind, route_key)`; FK `(tenant_id, endpoint_id) → inbound_endpoint ON DELETE SET NULL (endpoint_id)`; `CHECK (retired_at IS NOT NULL OR endpoint_id IS NOT NULL)`; `CHECK (kind <> 'endpoint' OR endpoint_id IS NULL OR route_key = endpoint_id::text)`; and **`CHECK (kind <> 'mailbox' OR route_key ~ '^[a-z0-9][a-z0-9-]{0,62}$')`**. The table has `ENABLE` and `FORCE` RLS, tenant policies for `nava_core` INSERT and UPDATE, and one allow-listed `inbound_binding_lookup FOR SELECT TO nava_inbound USING (retired_at IS NULL)` pinned in `AllowList()`. **No role may DELETE.** Every lookup filters on `kind`. Another tenant's INSERT on a taken key returns `409 route_taken`. A route can be re-bound only by the tenant that already holds it. **A route is retired before its endpoint is deleted, in the same transaction.** The CHECK rejects the delete otherwise. |
| **D5 · service identity** (D27-5) | `inbound_endpoint.principal_id` has an FK `(tenant_id, principal_id) → principals` and must point to a `kind = 'integration'` principal (S24). Liveness is checked when the endpoint is written, in tx1, in tx2 and again by the write pipeline when the activity runs. A dead principal fails the activity non-retryably and sets the event to `rejected_principal`. One credential leads to one endpoint, and one endpoint to one principal. |
| **D6 · two transactions** (D27-4) | **tx1** is read-only and runs under the *candidate tenant*: the `tenant_id` on the binding row the locator found, not yet trusted. It reads the binding, the endpoint, principal liveness and the credential (through the secrets port), then commits. **Verify** runs with no connection held. **tx2** runs under the verified tenant: it re-checks endpoint state and liveness, then inserts the dedup, event and outbox rows. Any failure before tx2 commits returns the uniform 401 and writes nothing. **This includes an FK violation (`23503`) in tx2, for example when the endpoint was deleted between tx1 and tx2.** |
| **D7 · schemes** (D27-6) | The set of schemes is closed. The endpoint records one scheme and the adapter declares which schemes it allows.<br/>**`hmac-sha256`** follows Standard Webhooks v1. The signed string is `webhook-id.webhook-timestamp.body`. Only `v1,` entries of the space-delimited list count. Each entry is compared with `hmac.Equal` against at most two secrets. Platform-generated secrets are 256 bits. Provider-issued secrets are accepted from 192 bits up to 64 bytes.<br/>**`mtls-pinned`** uses `RequestAnyClientCert` and one or two SPKI SHA-256 pins. There is no CA trust and no certificate header. Only per-endpoint certificates qualify.<br/>**`provider-jwt`** is allowed only where each endpoint has its own `aud`. The verifier checks: a JWKS signature, using JWKS refreshed in the background (a `kid` miss triggers a rate-limited refresh); exact `iss`; `aud` equal to the endpoint's value; `exp`/`nbf` within ±60 s; and the `alg` allow-list. **If the adapter declares a `DiscriminatorClaim`, registration requires a non-empty pinned value (otherwise 422), and the verifier returns 401 when the claim is missing or not byte-equal.** `iss`, `aud` and the discriminator are validated at registration against the adapter's declared canonical form (for example, a lower-case GUID for a Bot Framework app id). The verifier compares bytes exactly and case-sensitively. A single installation-wide bot is out of scope (Epic 21, S2). |
| **D8 · credential uniqueness** (D27-15) | `inbound_credential_fingerprint(tenant_id, endpoint_id, slot ∈ {current, previous}, scheme, fingerprint bytea(32))` has `PRIMARY KEY (tenant_id, endpoint_id, slot)`, **`UNIQUE (scheme, fingerprint)`** and an FK to `inbound_endpoint` `ON DELETE CASCADE`. RLS policies exist for `nava_core` only. The fingerprint depends on the scheme:<br/>• `hmac-sha256`: HMAC-SHA256(platform pepper, secret). The pepper is installation config held only by `nava-core`.<br/>• `mtls-pinned`: the SPKI SHA-256.<br/>• `provider-jwt`: SHA-256 over the **length-prefixed** (4-byte big-endian length, then the bytes) `iss`, `aud` and `discriminator`, each in the exact byte form the verifier compares.<br/>A `23505` returns `409 credential_in_use` and names nobody. The constraint also refuses the same credential on two endpoints of one tenant. |
| **D9 · replay** (D27-7) | The timestamp window is ±300 s by default; an adapter may lower it, up to a ceiling of 900 s. `delivery_key` is the SHA-256 of the provider's delivery id when the scheme carries one (`webhook-id` for `hmac-sha256`), otherwise of the signed string. tx2 runs `INSERT … ON CONFLICT ON CONSTRAINT inbound_delivery_pkey DO NOTHING RETURNING 1`. If no row comes back, the response is `200 duplicate` and nothing else is written. `expires_at = received_at + dedup_horizon`, where `dedup_horizon = max(2 × window, provider retry horizon, token lifetime)`, and the platform default is **7 days**. `nava_purge` deletes `WHERE expires_at < now()`, the existing `keyExpired` predicate, using `INDEX (expires_at)`. |
| **D10 · hand-off** (D27-8, D27-13) | `adapter.Parse` is pure. Each resulting event is schema-validated and written as an `inbound_event` (`accepted`) with an outbox row carrying references only and causation depth 0, and the response is 202. A parse failure after verification produces an `unparsed` event with the raw body and no outbox row, still returns 202. An operator *re-drives* it after a fix: an operator-only action (route defined in the edge story) runs `Parse` again and, on success, writes the outbox row in the same transaction. Epic 21 callbacks follow this path: event → relay → consumer activity resolves `correlation_ref` under the tenant's RLS, filtered by `endpoint_id` → outbox `signal` row → relay. A workflow ignores a signal for a step it is not waiting on. |
| **D11 · inbound email** (D27-12) | **(a)** Mailbox `route_key`s match `^[a-z0-9][a-z0-9-]{0,62}$` (D4), so they are lower-case and contain no `+` or `.`. **(b) Lookup normalization, one shared function `inbound.NormalizeMailbox` used by the gateway adapter and the edge:** lower-case the local part, cut it at the first `+` (the rest, when it starts with `r-`, is the *reply token*: a 128-bit random value the platform put in the reply-to address of an outgoing email, used to attach the reply to its ticket within the same tenant), and require the domain to be the installation's inbound mail domain. Then look up `(mailbox, key)`. A key that fails the pattern is dropped. **(c)** The only caller of `POST /in/v1/mail` is the installation mail gateway. It authenticates with `mtls-pinned` or `hmac-sha256`, configured in installation config. A vendor that cannot do either is not eligible. **(d)** The request cap is 1 MiB. It carries the envelope, the headers, the text parts (truncated with `truncated = true` if needed) and **attachment metadata only** (name, type, size, SHA-256). Attachment bytes are not stored under this ADR, and the gateway rejects anything over 25 MiB at SMTP `DATA`. **(e)** Each gateway-attested envelope recipient becomes its own delivery in its own tenant transaction. `delivery_key = SHA-256(gateway delivery id ‖ normalized recipient)`, never derived from the sender's `Message-ID`. **(f)** The sender is evidence only. A contact is matched only on an aligned DMARC `pass`. **(g)** Unknown and retired recipients are dropped with a metric. They are never bounced and nothing is written. |
| **D12 · failures and limits** (D27-9) | Every authentication failure listed in D6 and CI-D1 returns one byte-identical 401 (RFC 9457 `inbound_unauthenticated`). There is no dummy work and no timing test. The defence is the random 122-bit locator. Before the lookup, three limits apply: a size cap, a coarse per-source-IP ceiling and a bounded limiter keyed by `endpoint_id`. After verification, a per-endpoint 429 applies. |
| **D13 · audit and secrets** (D27-10, D27-11) | Endpoint and mailbox lifecycle changes are written to the tenant's `audit_log` in the same transaction. Rejections go to metrics and rate-limited logs and never to audit. `Authorization` headers and secrets are never logged. `platform_audit_log` is not used. Credentials live in the Epic 17 secrets port. Rotation uses two slots, and the `previous` slot lasts at most 7 days. Platform-generated secrets are shown once. Reading `inbound_event` needs the `inbound_event.read` permission, and the table is excluded from exports. |

**Tables** (all tenant tables with `ENABLE` and `FORCE` RLS, and `tenant_id` leading every PK and FK):

| Table | Keys and indexes |
|---|---|
| `inbound_endpoint` | PK `(tenant_id, id)`. `CHECK`s by kind: a mailbox endpoint has no credential, and a webhook endpoint has exactly what its scheme needs. |
| `inbound_delivery` | PK `(tenant_id, endpoint_id, delivery_key)`. FK to `inbound_endpoint` `CASCADE`. Index `(expires_at)`. |
| `inbound_event` | PK `(tenant_id, id)`. FK `(tenant_id, endpoint_id)` to `inbound_endpoint` `SET NULL (endpoint_id)`. `delivery_key` is a plain column with no FK to deliveries. Index **`(tenant_id, endpoint_id, received_at DESC)`, unconditional**. No GIN index. |
| `inbound_correlation` | PK `(tenant_id, correlation_ref)`. FK to `inbound_endpoint` `CASCADE`. Index **`(tenant_id, endpoint_id)`**. |

## Context it rests on

- **G8 (TICK-2)** requires all six of: per-tenant per-adapter endpoints; HMAC or mTLS per adapter; replay protection; one service identity per credential; tenant from the credential only; and email on the same terms. They map to D3, D7, D9, D5, D2/D8 and D11.
- **D26** covers token callers only. **ADR-007 D4 / S24** supplies the integration principal, whose isolation is proven by CI-E5. **ADR-004-A3** restricts `platform_audit_log` to `nava_onboard`.
- The repo already has the precedents used here: `tenant_identity_binding` with `binding_lookup`, global uniqueness on RLS tables, the `keyExpired` purge, and `ON DELETE SET NULL (col)`.
- The Technical Architect confirmed from Microsoft's Bot Connector documentation that its token is a bearer token with a fixed `iss` and an unsigned body, which led to T1 and IR8. The Technical Architect also confirmed from Go source that `crypto/tls` verifies `CertificateVerify` whenever the client sends a certificate (T11).

## Consequences

- One more internet-facing deployable and role to run. Implementation cannot start before Epic 17's secrets port and registry exist.
- The CI-1 allow-list gains `inbound_binding_lookup`, and `nava_purge` gains two `keyExpired` entries for `inbound_delivery`.
- A provider that uses one certificate, app secret or bot for all its customers cannot be registered more than once. Such providers use a per-endpoint `hmac-sha256` secret instead.
- Mailbox names and endpoint routes are never released. The tenant offboarding design must keep these tombstones (IR11).
- **Planned spikes:**
  - **S1** (mTLS listener: resumption and HTTP/2 reuse). Technical Architect, about 1 h, no CPU slot.
  - **S2** (Teams registration model). Epic 21.
  - **S3** (mail vendor envelope and signing). Runs after Q1.
- **Open, not blocking:** Q1, self-hosted SMTP receiver versus a signing vendor. It is the human's call before the Epic 18 email story starts. The contract in D11(c) holds either way.
- **Handbook:** the Technical Lead adds an ADR-011 page. Later stories update the security and database pages.

## API test scenarios

| Operation | Scenarios |
|---|---|
| `POST /api/v1/inbound-endpoints` | 201 returns the secret once, with `no-store`. 400/422 for an invalid scheme, a short secret, a non-canonical `iss`/`aud`, an empty discriminator when the adapter declares one, a mailbox key that fails the pattern (`X`, `x+r-1`, `x.`), or a non-integration or foreign principal. 409 `credential_in_use` for the same tenant or another tenant. 409 `route_taken`. An idempotent replay writes once. Invalid input writes nothing, including no audit row. Cross-tenant `principal_id` is refused. |
| `GET` / `PUT /api/v1/inbound-endpoints/{id}` (disable, rotate, re-bind) | 200. 412 on a stale `If-Match`. Rotation keeps `previous` for at most 7 days, and a fingerprint clash returns 409. Re-binding a retired mailbox works for the same tenant; for another tenant it returns 409. Another tenant's `id` gets the same 404 as an unknown one. One audit row per change. |
| `DELETE /api/v1/inbound-endpoints/{id}` | Retires the route and deletes the endpoint in one transaction. Afterwards the route returns 401 and mail to it is dropped. The fingerprint is freed, but the route never is. |
| `POST /in/v1/{endpoint_id}` | 202, 200 `duplicate`, 401 (uniform), 413, 429. See tests CI-D1, CI-D2, CI-D4, CI-D5 and CI-D13. |
| `POST /in/v1/mail` | Gateway only. One delivery per recipient. See CI-D6. |

**Isolation and acceptance tests** (RFC-029 §9, with the round-2 additions):
- **CI-D1:** every 401 cause is byte-identical and writes zero rows. This includes a mailbox key sent as `endpoint_id`, and **an endpoint deleted between tx1 and tx2 (`23503`)**.
- **CI-D2:** replay and the 7-day retry case.
- **CI-D3:** the grants of `nava_inbound`, and that no role can DELETE from `inbound_binding`.
- **CI-D4:** mTLS.
- **CI-D5:** `provider-jwt`, **including a missing or unequal discriminator claim, and a case-changed `aud`**.
- **CI-D6:** email.
- **CI-D7:** correlation.
- **CI-D8:** audit, secrets and export.
- **CI-D9:** adapter conformance.
- **CI-D11:** credential uniqueness, same and cross tenant, **plus an empty discriminator for a declaring adapter, which returns 422**.
- **CI-D12:** route tombstones. **B holds `x`. A registering `X`, `x+r-1` or `x.` is refused by the CHECK. Mail to `X@…` and to `x+r-1@…` resolves to B, and mail to `x.@…` is dropped.**
- **CI-D13:** unparsed events and re-drive.
- **CI-D14:** principal liveness at activity time.

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **IR1** | A leaked endpoint secret injects events into that one tenant as its principal. Mitigation: per-endpoint credentials, rotation, disable on the next request. | Security reviewer | A request to share a credential (refused by D8) |
| **IR2** | Email authenticates the address, not the sender. Anyone can write to a public mailbox. | Solution Architect | Authenticated email submission becomes a requirement |
| **IR3** | tx1 runs under a candidate tenant before verification. It is read-only and commits nothing, and CI-D1 proves it. | Technical Architect | Any write is added to tx1 |
| **IR4** | `nava-inbound` decrypts tenant secrets and so needs KEK access. | CTO | The D21 RFC |
| **IR8** | `provider-jwt` tokens are bearer tokens: about 1 h, with an unsigned body. Anyone who sees a token can post any body to **that one tenant's** endpoint until it expires. Severity Medium. | Security reviewer | A provider-jwt adapter whose provider signs the body |
| **IR9** | `409 credential_in_use` and `409 route_taken` tell a tenant that someone else holds a credential or name. Bounded: the response names nobody. | Security reviewer | — |
| **IR14** | **Squatting (Low).** SPKI pins and provider app ids are public, so tenant A can register tenant B's credential first and block B with a 409. This is denial of service, not a data leak, because the provider still posts to B's URL. Fix options: an operator release path, or proof of possession at registration. | Security reviewer | The first squatting report, or the first `mtls-pinned` or `provider-jwt` adapter going live |
| **IR11** | If tenant offboarding deletes `inbound_binding` rows, a later tenant could take a removed tenant's mailbox name and receive its customers' mail (B2). Mitigation: the FK to `tenants` does not cascade and no role has DELETE. **The offboarding RFC must keep these tombstones.** Do not copy `email_domain_release`. | Solution Architect | The tenant offboarding RFC |
| **IR12** | Rotating the pepper means recomputing every HMAC fingerprint from the secrets port. | Technical Lead | The D21 RFC |
| **IR13** | Mail attachment bytes are not stored, only their metadata and hash. | Solution Architect | A blob-storage port, or the first tenant that needs attachments |

Plus IR5 (one more service), IR6 (an unused S24 secret on an inbound-only principal), IR7 (custom domains forward only) and IR10 (shared-identity providers excluded), unchanged from RFC-029 §8.

## Rejected options

| Option | Why |
|---|---|
| Inbound routes inside `nava-core` | Unauthenticated parsing would sit next to a role that can read `records`. |
| A gateway that mints Keycloak tokens | One credential store that can act as any tenant. |
| Tenant id in the URL | G8-5 forbids it, and it leaks tenant ids. |
| Audit every rejected request | Attackers would choose what gets written to the audit log. |
| A new `inbound` principal kind | It would create a second source of group membership besides Keycloak. |
| mTLS at the ingress with a certificate header, or CA-based trust | Header forgery, or any certificate from that CA would pass. |
| Email tenant from headers or the sender | The sender controls both. |
| 409 on a duplicate, or 400 on a parse failure | Providers retry, and the second case would silently lose the delivery after a fix. |
| A tenantless fingerprint table | A global `UNIQUE` on an RLS table already gives the same guarantee. |
| Freeing retired routes, or "never hard-delete endpoints" | Freeing routes lets a new tenant receive a retired tenant's mail (review finding B2). Never deleting endpoints keeps secrets and correlations alive for no purpose. |
| One installation-wide bot under `provider-jwt` | The token proves only that the provider sent it, not which tenant. |
| Attachment bytes in `inbound_event` | Multi-MB TOAST rows in a tenant table, before any blob port exists. |
| Dummy HMAC plus a timing test | The gap it measures is DB and KEK time, so the test would be flaky. The random locator is the defence. |

**Dissent:** none. All blocking items were resolved in rev 1, and the round-2 notes are folded in above.

## Competitive Gate (ADR-008)

**Result:** PASS
1. **Axis moved:** X2 (change cost). Connecting an outside product becomes tenant configuration: one API call to create an endpoint, with zero code and zero DDL. Today it is not possible at all.
2. **Pain points:**
   - Avoids CP-FW-05 (silos, basic one-way connectors): providers post typed events into the tenant's own workflow.
   - Avoids CP-SF-06 (permissions broadened across tenants): the tenant can only come from an endpoint-unique credential (D2, D8), and CI-D1, D11 and D12 prove it.
   - Risks repeating none: the 1 MiB and 900 s limits are published, the same at every tier, and refused with typed errors.
3. **Measured by:** CI-D1 to CI-D14 (planned), spikes S1 to S3 (planned), and the `Performance pending` budget of p95 ≤ 300 ms from request to 202 (unverified).
4. **Parity:** I1–I9 are unchanged. I2 is applied as stated in D2.
