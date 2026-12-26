---
type: adr
id: ADR-023
title: "Connectors are built in and switched on per tenant; their secrets live in one encrypted store that the API server can lock but not unlock"
status: ACCEPTED
date: 2026-12-25
accepted: 2026-12-25 (Solution Architect verdict, TICK-1325)
issue: TICK-1325
rfc: RFC-049 rev 1 (docs/adr/ADR-023/rfc/RFC-049-adapters-and-secrets-port.md; rev 0 in rfc/rev-0/)
supersedes: none
closes: "TICK-41 (vault master key custody and rotation)"
amends: "ADR-001 A.3 (role nava_rekey, four allow-listed policies) and R1 (new trigger); ADR-011 D1 (nava_inbound may read three more tables); ADR-011-A2 A2-3 (nava-inbound compares hashes, not secret values); ADR-021 (rekey step in a move, and in its cancel); ADR-022 D9 (delete order) and D13 (revoke notice). Contracts: PLAN-012 C1, PLAN-013 C5"
deciders: "Solution Architect (author); Technical Architect (round 1 REVISE, re-check APPROVE); Security & Multi-Tenancy Reviewer (round 1 CHANGES, re-check APPROVE; check of the callback secret: its text included as written); Postgres & Data Modeling Specialist (round 1 CHANGES, re-check APPROVE); CTO (rulings on overlaps, Q2 to Q5, SET LOCAL, and one readable copy of the callback secret plus a hash)"
---

# ADR-023: adapters and secrets

**Status: ACCEPTED, 2026-12-25**, by the Solution Architect, after the comprehension check. All three reviewers approved RFC-049 rev 1, with no tenant-isolation gap. Their round 2 wording and the CTO's rulings are folded in. One owner decision is needed before go-live, not before building: **Q1**, below.

> **Amended by [ADR-023-A1](ADR-023-A1-connections.md)** (ACCEPTED, 2026-12-26). It designs TICK-704's connections: a new connector `connection.http`, off by default, and the secret kind `connection` under the outbound pair. No decision here changes.

> **Amended by [ADR-026](ADR-026-apps-platform.md)** (ACCEPTED, 2026-12-26). D9: qjs and wazero join the CI list of engines that no program able to open secrets may contain.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9: all hold. Touched are I1 (tenants walled off in the database), I2 (the tenant comes only from a verified source), I3 (least-privilege roles), I4 (a write commits with its audit entry) and I6 (only references in workflow history).

**What changes:** a customer can switch a built-in connector on or off, and can give us a password or key for an outside system, which we store encrypted.
**Why:** today there is nowhere safe to keep such a key. Incoming automated messages from other systems, and customers' own AI models, wait for this.
**What you'll see when it's done:** an admin enters the key for their AI model and never sees it again on any screen, export or log. The model works. A stolen copy of the database doesn't reveal the key.
**Codes used below:**
- **Adapter** = one connector built into our code. **Port** = the contract that all adapters of one type meet. **Pin** = the adapter version a tenant uses. **Conformance suite** = the tests every adapter of a port must pass.
- **DEK** = the random key that encrypts one version of one secret. **KEK** = a master key that encrypts ("wraps") DEKs; a **wrap** is one DEK encrypted that way. Each KEK is a **key pair**: the **public half** can only lock, the **private half** can unlock. The **inbound** pair is for webhook secrets, the **outbound** pair for keys we use to call other systems. **HPKE** = the standard for locking to a public key (RFC 9180).
- **`nava-core`** = our API server. **`nava-inbound`** = the service that receives webhooks. **`nava-worker`** = the service that runs workflow steps. **`nava-secrets`** = a new command that operators run to rotate keys. `nava_app`, `nava_inbound`, `nava_worker` and the new **`nava_rekey`** are their database roles, in that order. `nava_offboard` is the role that deletes a tenant.
- **Kind** = what a secret is for: `inbound_hmac` (a webhook's signing secret) or `ai_model_key`; later designs add theirs, such as `a2a_callback` for the secret that an external agent uses to call us back. The kind decides the key pair. **`credential_ref`** = the column in which an owner points at its secret. **`Put`**, **`Replace`**, **`Delete`**, **`Load`** and **`Open`** = the store's functions for a new secret, a new value, removal, reading the encrypted row, and decrypting it. **Two slots** = a webhook keeps a `current` and a `previous` secret, so its sender can change over without a gap (ADR-011 D13).
- **Idempotency store** = our table of replies kept for 24 hours; a repeated request gets the stored reply (a **replay**) instead of running twice. **Egress guard** = the check that an outgoing call doesn't reach our internal network. **Pod** = one copy of the platform for a group of tenants; a **move** takes a tenant from one pod to another and pauses it briefly ([ADR-021](ADR-021-customer-pods.md), not built yet). **Installation** = one running copy of the platform, ours or on a customer's site. **[ADR-022](ADR-022-tenant-offboarding.md)** = how a tenant is removed, with a deletion report at the end.
- **Owner** (of a secret) = the row that uses it, such as a webhook endpoint (a row in `inbound_endpoint`) or an AI model. An AI model's settings are kept as numbered versions, and each version points at a secret. **Catalogue gate** = the check after every migration that roles, grants and policies are exactly as listed. **Fingerprint** = a keyed hash that stops two endpoints from sharing a secret, and **pepper** = the secret value behind it, which only `nava-core` holds (both [ADR-011](ADR-011-inbound-caller-identity.md) D8).
- **S34, S37, S41, S43** = the stories for webhooks, AI models, external agents, and agents that answer later. **C1, C5** = what the webhook and AI plans need from this ADR. **TICK-702** = the overall proposal for customers' apps and scripts; its steps are **TICK-704** (customers' own outgoing connections), **TICK-705** (the test of script engines) and **TICK-706** (the design of the apps platform). **T*n*** = a case in the spikes, **CI-*n*** = an acceptance test. **"RFC"** = the archived [RFC-049](ADR-023/rfc/RFC-049-adapters-and-secrets-port.md). **AR-…** = rows in the [accepted-risks register](../security/accepted-risks.md). D*n* without a document name is a decision in this file.

**What is normative.** This file, plus RFC §3 (interfaces), §4 (rotation steps, `status`), §5 (tables, grants, API), §6 (catalogue) and §12 (tests). Where they differ, this file wins.

## Decision

### Secrets

| # | Decision |
|---|---|
| **D1 · one store** | Two tenant tables under forced row-level security: `tenant_secret` (encrypted value) and `tenant_secret_key` (wraps). TICK-704 uses the same store. |
| **D2 · encryption** | Value: AES-256-GCM under a new random DEK per secret version. DEK: HPKE (`MLKEM768X25519`, `HKDF-SHA256`, `AES-256-GCM`, Go standard library). Both are bound to tenant, id and version; the value also to its kind, the wrap also to the KEK's id. A copied row doesn't open elsewhere. |
| **D3 · who can unlock** | `nava-core` holds public halves only, so it can lock but not unlock. `nava-inbound` holds the inbound private half. `nava-worker` holds the outbound one, once S37 lets customers enter model keys (until then, models run without one). `nava-secrets` holds the pair being rotated, while it runs. Nobody else holds one. Each database role reads only its own kinds and wraps, and `nava_app` can't read the encrypted columns. |
| **D4 · a credential belongs to its destination** | A secret is written only through its owner's API, as a value, never as an id. The answer says only `credential_set: true` and `replaced_at`. **If the adapter or any part of the base URL (scheme, host, port or path) changes, the request must carry a new value.** Otherwise it gets `422 credential_required` and writes nothing. A redirect to another host never carries the credential. **Deleting an owner deletes the secrets of all its versions** in the same transaction. |
| **D5 · stable ids** | `Replace` keeps the id and raises `version`, so a waiting run picks up the new key. A changed destination gets a **new** secret, so a run pinned to the old address never sends the new key there. Webhooks rotate with two slots; the secret pushed out of `previous` is deleted in the same transaction. |
| **D6 · plaintext** | Exists only as `secret.Value`: printing shows `[redacted]`, encoding is an error, and the bytes come out only through `Expose`. It is never cached or returned from a workflow step. A provider's error text goes neither into workflow history nor into our logs; we keep only a code from a closed list. |
| **D7 · replay store** | Routes with a secret field are marked in the API file, and CI fails if one isn't registered. For these the idempotency store never keeps the real response: if the handler supplies no safe body, only the status is kept. The request hash is an HMAC under a key derived from the pepper. No pepper: the write is refused. |
| **D8 · audit** | `tenant_secret` is audited, with kind and version only. `tenant_secret_key` is exempt: it holds no tenant content, and a wrap changes only with an audited value change or a key rotation. If someone deletes wraps, `nava-secrets status` reports the secret as having none. |
| **D9 · no tenant code beside a private key** | **A program that can unlock secrets never runs tenant code**, meaning anything run by a general-purpose engine (JavaScript, WebAssembly, a plugin). Our own workflow definitions and JSON Schemas aren't tenant code in this sense. CI enforces it twice. (1) `go list -deps`, **with the release build's tags and target OS**, on every `cmd/*`: only `nava-inbound`, `nava-worker` and `nava-secrets` may contain `internal/secret/open`, and none may contain both that and an engine on the test's own list, which TICK-705's choice joins. (2) A deployment test: only those services mount a private key file, each its own pair. |

### Rotation and locking

| # | Decision |
|---|---|
| **D10 · `Replace` and `Delete`** | First statement: `SELECT version … FOR UPDATE`, which also checks that the transaction is `READ COMMITTED` and refuses otherwise. The version used is the one read under that lock. |
| **D11 · rekey and drop** | One secret per transaction, `READ COMMITTED`, checked the same way. In this order: (1) **`SET LOCAL`** `lock_timeout = '200ms'`, `idle_in_transaction_session_timeout = '5s'`, `statement_timeout = '5s'`; never a session-level `SET`, which can leak to other clients through PgBouncer. (2) `pg_advisory_xact_lock(<key>)` **as its own statement**; the key is a fixed `bigint` constant named in the code, not `hashtext(…)`. (3) The statement that changes wraps. The lock means **one wrap-changing transaction at a time**. It isn't a lock on a whole run and must not become one. `55P03`, `40P01` and `23503` mean: skip this secret until the next pass. |
| **D12 · what a customer waits** | At most about 200 ms per secret, and about 5 s if `nava-secrets` freezes. `nava-secrets` also sets TCP keepalive to 10 s idle, 5 s interval, 3 probes. It does so in its Go dialer, because `pgx` would pass libpq's `keepalives_*` settings on to the server, which doesn't know them. |
| **D13 · guarded drop** | An old wrap is deleted only if the same secret version already has a wrap under the named **target** key (SQL in RFC §4). An old private half leaves a service only when `nava-secrets status` counts 0 wraps under it. |
| **D14 · `nava_rekey`** | One-shot role for all tenants, credential on the operator host only. On `tenant_secret` it reads exactly `tenant_id, id, kind, version`, never the value. **The catalogue gate pins those four columns.** |

### Adapters

| # | Decision |
|---|---|
| **D15 · built in and tested** | Adapters are Go packages listed in `internal/adapter/catalog`; nothing loads at run time. CI runs the port's conformance suite on every entry, and each rule has a broken fixture that must fail. |
| **D15a · doorbell-only adapters** | The `inbound.webhook` declaration (RFC §3) gains **`DoorbellOnly() bool`**. True means that the adapter's content is never used, so **no part of the body is stored or logged** ([ADR-011-A2](ADR-011-A2-doorbell-only-callers.md) A2-1). **The registry refuses at start-up any adapter whose `Schemes()` contains `a2a-bearer` while `DoorbellOnly()` is false** (A2-3). `a2a-bearer` is a fixed secret that doesn't protect the message, so it is safe only where the content is ignored. |
| **D16 · registry** | `tenant_adapter` holds enabled, pin and configuration. No row means the adapter's default at its newest version that isn't deprecated; when an admin creates the first resource that uses the adapter, `nava-core` writes the row with that version pinned. Only a tenant admin who is a person may change it, with `If-Match` and an audit entry. |
| **D17 · pins don't move** | A breaking version ships beside the old one, which stays for at least two releases. The pre-upgrade check (`internal/preupgrade`) stops an upgrade that would remove a version in use, and names the tenants. |
| **D18 · one call path** | Outbound calls go through `adapter.Invoke`: timeout, retry only with an idempotency key, egress guard, one log line. We never test a connector with a customer's credential unasked. |
| **D19 · two ports now** | `inbound.webhook` (`webhook.generic`, off by default) for S34 and `ai.model` (`ai.openai_compatible`, on by default, behind [ADR-012](ADR-012-ai-in-workflows.md)'s own AI opt-in) for S37. The others are deferred, each with a trigger (RFC §6). Login, mail, Temporal and the KEK provider are installation settings, not tenant adapters. |

## TICK-41: all five points closed

| Point | Answer |
|---|---|
| 1. Where the master key lives, who holds it | Files on the installation's own servers, mounted only into the services in D3; never in an environment variable, on the database host or in its backups. No vendor, no extra service, works on-premise. Two offline copies of each pair, held by two named people (**Q1**). Each installation has its own pairs, so whoever runs an on-premise site keeps that site's copies. If all copies are lost, customers enter their secrets again; nothing else is lost |
| 2. Rotation | Each pair on its own: yearly, when someone with access leaves, or on suspicion. Seven steps (RFC §4): create the new pair, give it to the services beside the old one, switch `nava-core` to it, add new wraps, drop old wraps, remove the old private half, destroy its offline copies. There is no downtime, because services hold the old and the new private half together until no wrap needs the old one. After a leak, also change every affected credential at its provider, because old backups still open with the old key |
| 3. Keys per tenant | A DEK per secret version; the KEK pairs are per installation, and per pod once pods exist |
| 4. Customer's own master key | Deferred until a signed customer requires it. The KEK id leaves room for it without a schema change |
| 5. Encrypting masked fields (ticket fields that access rules hide from some users) | Not done: it would break filters, sorting and workflow conditions. Trigger: a contract demands it |

**Q1, owner decision, required before go-live:** which two people hold the offline key copies of the installation we run?

## Consequences

**Required of other designs**

| Design | Requirement |
|---|---|
| **TICK-702, TICK-705** (scripts) | **D9 matters most here: TICK-705 is testing engines on the opposite assumption, that the engine runs inside `nava-worker`.** It can't. The engine runs in its own program and container, with no key file mounted, and never receives a secret or its id. TICK-705 must therefore also measure the call to that separate process. The chosen engine joins D9's list |
| **TICK-706** (apps) | The same rule for app code. Uninstalling an app deletes its secrets |
| **TICK-704** (connections) | A connection holds a `credential_ref` to this store, adds the kind `connection`, and follows D4. It checks that an app's installation is enabled before loading a secret |
| **[ADR-011-A2](ADR-011-A2-doorbell-only-callers.md)**, S43 | We generate an external agent's callback secret (256 random bits). It is stored **once**, as kind `a2a_callback` under the outbound pair, and only `nava-worker` can open it. `nava-inbound` holds only its SHA-256, in `inbound_endpoint`, and compares the SHA-256 of the presented secret in constant time with the current and previous hash. The secret, hash, fingerprint and audit entry are written in one transaction. Rotation uses `Put`; `Replace` is refused for this kind. The previous slot is a hash with an end time of at most 7 days, and the old encrypted secret is deleted at rotation. A changed agent address generates a new secret with no previous slot, instead of D4's `422`. Deleting the endpoint deletes all of it. A `CHECK` requires both a hash and a `credential_ref` for `a2a-bearer`, and no hash for any other scheme. No API answer, log, audit entry or export contains the hash |

**Amendments**

| Document | Change |
|---|---|
| **[PLAN-012](../delivery/plan-adr-011.md) C1** | `Put` takes the open transaction. `Resolve` becomes `Load` (inside it) and `Open` (after it). `Enabled` returns the pin and an error. The adapter declaration has `DoorbellOnly()` and the registry the start-up rule of D15a (already in PR #1450) |
| **[PLAN-013](../delivery/plan-adr-012.md) C5** | The same signatures, `Expose`, and D4's destination rule. Both plans change before S34, or S37 with customer keys, is released (Technical Lead) |
| **ADR-021** | One extra step per move: the operator copies the new pod's public halves to the old pod, whose `nava-secrets` adds wraps for them, once per pair. The operator also types in the `kek_id` read from the new pod, and the command refuses a file that doesn't match. It runs again after the pause. Cancelling a move deletes the new pod's wraps |
| **ADR-022** | Its D9 step 4 deletes **owners, then wraps, then secrets**; its present order, secrets first, fails on the foreign keys. Its D13 report adds "revoke these credentials at the provider", with a count per kind |
| **ADR-011 D1** | `nava_inbound` may read the three new tables, limited to inbound kinds and wraps on the two secret tables |
| **ADR-011-A2 A2-3** | `nava-inbound` compares hashes, not the secret values (row above). Only `nava-worker` reads the secret from the store |
| **ADR-001** | A.3 gains `nava_rekey` and its four policies. R1 (encrypting workflow history) stays deferred; new trigger: the first tenant with regulated data |

**Build order:** the store and `nava-secrets`, then the registry with the webhook port, then S34. S37 with customer keys needs only the store.

## API test scenarios

| Operation | Scenarios |
|---|---|
| `GET /api/v1/adapters` | 200; 401; 403 for a non-admin; tenant B's change isn't visible to A |
| `PUT /api/v1/adapters/{key}` | 200; 403 for non-admins and apps; 404 unknown key; 412 stale; 422 for an unsupported version or invalid configuration writes nothing; a replay writes once; A's write leaves B unchanged |
| Owner routes (S34, S37) | A new base URL, **path only included**, without a value: 422, nothing written, no request to the new address. Replays never return the secret. Tenant B's id, an unknown id and a wrong kind give the same answer |

All of RFC §12 applies (CI-K1 to K10, CI-A1 to A4), with these additions:
- **CI-K3:** the dependency test uses the release build's tags and target OS, and a table-wide grant to `nava_rekey` fails the catalogue gate.
- **CI-K5:** T28c (two drops in `REPEATABLE READ` lose every wrap, so the check must refuse them), and a `nava-secrets` session killed or frozen mid-transaction while a `Replace` waits (T29).
- **CI-K7:** deleting an owner whose versions used several destinations leaves none of their secrets.
- **CI-K9:** a change of path only.
- **CI-D9** (ADR-011-A2's row, built in S34, TICK-1319): a fake adapter with `a2a-bearer` and `DoorbellOnly()` false is refused at start-up; with true it is accepted.
- **Callback secret (ADR-011-A2), owned by S43:** (1) the secret sent by the worker passes at `nava-inbound`, before and after a rotation; (2) the old one passes until its end time, then gets the uniform `401`, and gets it at once after a rotation without `previous`; (3) sending the stored hash itself as the secret gets the `401`; (4) a failure at any point of a rotation leaves the old secret and hash both working; (5) `nava_inbound` can't read a secret of kind `a2a_callback`.

**Evidence** is in RFC §9 and [`ADR-023/spikes`](ADR-023/spikes/README.md). Not measured: the time to open a secret (budget 1 ms at p99, checked in S34).

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| K1 | Whoever controls `nava-worker`, or root on its host, can read every tenant's outbound secrets; on `nava-inbound`, every webhook secret. AR-TICK-1325-01 | Security & Multi-Tenancy Reviewer | A plan to run tenant code or a third-party adapter inside one of these services; a customer requires a key that can't be copied |
| K2 | On a single-server site, one stolen disk image holds both key and database. AR-TICK-1325-02 | Solution Architect | The on-premise packaging design |
| K3 | Old backups open with an old key until they expire. AR-TICK-1325-03 | Solution Architect | A leaked key |
| K4 | Someone who can already write to the database could plant a secret, but not read one. AR-TICK-1325-04 | Security & Multi-Tenancy Reviewer | A database write path outside the services |
| K5 | Go can't guarantee that plaintext is wiped from memory. AR-TICK-1325-05 | Technical Architect | Go offers a stable way to do it |
| K6 | Rotation is in the command's log (kept at least a year), not in the audit log. AR-TICK-1325-06 | Security & Multi-Tenancy Reviewer | An auditor asks for rotation evidence |
| K7 | D9's check knows only the engines on its list. AR-TICK-1325-07 | Security & Multi-Tenancy Reviewer | TICK-705 chooses an engine |

## Rejected options

| Option | Why |
|---|---|
| OpenBao, a self-hosted key service | One more critical service in every installation. Trigger: a customer requires a key that can't be copied |
| Cloud key service or hardware module | Paid, so the owner's decision, and not for offline sites. Same trigger |
| Key in the database or an environment variable | A database copy would reveal everything; environment variables show up in process listings |
| One shared key that both locks and unlocks | The API server could open everything |
| One key pair for all secrets (rev 0) | A key copied from the internet-facing service would open AI keys too |
| A separate service that opens secrets | Stops copying a key, not using it: a taken-over worker could still ask for any secret |
| One DEK per tenant; one table; a new row per rotation | Shares a key with old values; rotation would need write access to the values; waiting runs would keep a revoked key |
| Session-level timeouts | Can leak to other clients through PgBouncer (CTO ruling) |
| Adapters as separate processes now | Only third-party code needs that, and there is none yet |

**Dissent:** none. Two reviewer points were not taken as proposed, and the CTO accepted both. AI model versions may share one secret, so they are exempt from the "one owner per secret" constraint. Provider error text isn't logged at all, instead of being redacted.

## Competitive Gate (ADR-008)

**Result:** N/A. Groundwork with no tenant-facing measure of its own: S34 and S37 carry the gates of ADR-011 and ADR-012.
