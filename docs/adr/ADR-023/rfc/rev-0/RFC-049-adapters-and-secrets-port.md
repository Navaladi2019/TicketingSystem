---
type: rfc
id: RFC-049
title: "Adapter catalogue, tenant adapter registry, and one encrypted secret store with its key custody (D21, TICK-41)"
status: DRAFT (rev 0, critique round 1 pending)
date: 2026-12-25
issue: TICK-1325
folds-in: TICK-41 (vault master key custody and rotation)
consumers: "PLAN-012 contract C1 (webhooks, S34); PLAN-013 contract C5 (AI model credentials, S37, S41)"
would-amend: "ADR-011 D1 (three more read grants for nava_inbound); ADR-001 A.3 (role nava_rekey, three allow-listed policies); ADR-001 R1 (new trigger); ADR-021 (one step in a move); ADR-022 D9 (the store is an ordinary tenant table)"
---

# RFC-049: adapters and secrets

> **Archived: superseded by [rev 1](../RFC-049-adapters-and-secrets-port.md).**

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001 I1–I9 instead (§8).

**What changes:** a customer can switch a built-in connector on or off, and can give us a password or key for an outside system, which we store encrypted.
**Why:** today there is nowhere safe to keep such a key. Incoming webhooks and customers' own AI models wait for this.
**What you'll see when it's done:** an admin enters the key for their AI model and never sees it again on any screen, export or log. The model works. A stolen copy of the database doesn't reveal the key.
**Codes used below:**
- **Adapter** = one connector built into our code. **Port** = the contract that all adapters of one type meet. **Registry** = which adapters a tenant has switched on. **Conformance suite** = the tests every adapter of a port must pass.
- **DEK** = the random key that encrypts one secret. **KEK** = the master key that encrypts ("wraps") the DEKs. Here it is a **key pair**: the **public half** can only lock, the **private half** can unlock. **HPKE** = the standard (RFC 9180) for locking to a public key.
- **C1, C5** = what the webhook and AI plans need from this RFC. **I1–I9** = the ground rules in ADR-001. **S34, S37, S41** = the webhook, AI-model and external-agent stories. **D*n*** = decisions here; another ADR's are written "ADR-011 D6".

## 1. Summary

- **One store.** Secrets are encrypted rows in PostgreSQL, one random DEK per secret, under forced row-level security. TICK-704 uses the same store.
- **The API server can lock but not unlock.** `nava-core` holds only the public half. Only `nava-inbound`, `nava-worker` and an operator command hold the private half.
- **The private half is a file on our own servers.** No vendor, no extra service, works on-premise. TICK-41 is folded in and answered in §4.
- **Adapters are Go code in our binary**, checked by a conformance suite in CI. A tenant switches one on and pins its version. The catalogue starts with **two ports**: incoming webhooks and AI models.
- **Main trade-off:** whoever controls the `nava-worker` process can read every tenant's secrets. It can already read every tenant's data (ADR-001 R8). Hence D9: no process that holds the private half may run tenant code.
- **For the owner:** nothing to buy or approve. Before production, name two people to hold the offline copies of the key (Q1).

## 2. Decisions

### Secrets

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1 · store** | Two tenant tables, `tenant_secret` (encrypted value) and `tenant_secret_key` (wrapped DEK), in §5. | A second store for connections or AI. Splitting them lets key rotation run without any access to the values |
| **D2 · encryption** | Value: AES-256-GCM under a new random DEK for each secret **version**. DEK: HPKE to the KEK's public half (`MLKEM768X25519`, `HKDF-SHA256`, `AES-256-GCM`), Go standard library only. Both bind tenant, secret id and version (length-prefixed); the value also binds its kind, and the wrap also binds the KEK id. | A row copied to another tenant, id, version or kind doesn't open (spike, §9). The key exchange combines a classical and a post-quantum method, because database backups live long |
| **D3 · lock and unlock are separate** | Two Go types. `Sealer` (public half) goes to `nava-core`. `Opener` (private half) goes to `nava-inbound`, `nava-worker` and `cmd/nava-secrets`. Lint refuses `Opener` in any other command. In the database, `nava_app` has no `SELECT` on the encrypted columns either. | Our most exposed service leaking secrets, even with SQL injection or a memory dump of its key |
| **D4 · no secrets API** | A secret is written only through the resource that owns it (webhook endpoint, AI model). The API takes a **value**, never a secret id, and returns only `credential_set: true` and `replaced_at`. The owner's column has a foreign key to `tenant_secret`. Deleting the owner deletes its secret in the same transaction. | A caller pointing one resource at another's secret. Orphaned secrets. Tenant code reading a raw credential |
| **D5 · a secret's id is stable** | `Replace` puts a new value under the same id and raises `version`. Webhooks still rotate with two slots: `Put` a new secret into `current` and move the old id to `previous` (ADR-011 D13). | An AI run that is pinned to a model configuration and waits for days would otherwise keep using a key the customer has already revoked |
| **D6 · plaintext handling** | Plaintext exists only as `secret.Value`, which prints, logs and marshals as `[redacted]`. It is never cached, returned from a Temporal activity, or put in an error. A cached outbound client is keyed by tenant, adapter, adapter version, secret id and secret version. | Secrets in logs, traces and workflow history. Tenant A's client serving tenant B |
| **D7 · idempotency store** | On a route that takes or returns a secret: (a) the stored replay body never contains it; the replay says `secret: null` with a note, as `operator_integration.go` does now. (b) The stored request hash is an HMAC with `nava-core`'s fingerprint pepper (ADR-011 D8), not plain SHA-256. | Today `idempotency_keys` keeps response bodies for 24 hours, so a generated webhook secret would sit there in clear text. A plain hash of a weak password can be guessed offline. RFC-048 found (a) for tokens too |
| **D8 · audit** | `tenant_secret` is an audited table: every write needs an entry in the same transaction, containing `kind` and `version` only. `tenant_secret_key` is exempt: a wrap changes only with an audited value change or a key rotation. | Secret values in audit or export (Epic 17, CR-AUDIT-1) |
| **D9 · tenant code** | **A process that holds the private half never runs tenant-supplied code.** Binding on TICK-705 and TICK-706: the script sandbox can't run inside today's `nava-worker` process. | One sandbox escape exposing every tenant's secrets |

### Adapters

| # | Decision | Why / what it prevents |
|---|---|---|
| **D10 · adapters are compiled in** | An adapter is a Go package listed in `internal/adapter/catalog`. Nothing is loaded at run time. | Unreviewed code beside decrypted secrets. Third-party adapters are deferred (§6) |
| **D11 · declaration** | `Descriptor{Port, Key, Version, Features, ConfigSchema, DefaultEnabled, Deprecated}`. `Key` is unique, for example `webhook.generic`. `Version` is one whole number that rises only for a breaking change to configuration, events or behaviour. `Features` come from a closed list per port. `ConfigSchema` is JSON Schema 2020-12 and may not mark a property as secret: credentials belong to the owning resource (D4). | Free-text features nobody checks. A second place for credentials |
| **D12 · conformance gate** | Each port ships `Conformance(t, adapter)`. One CI test runs it for **every** catalogue entry, so an adapter that fails can't be merged. Each suite has a deliberately broken fixture per rule that must fail. At start-up a service refuses to run if a descriptor is invalid or listed twice. | An adapter that was never tested. A suite that passes everything |
| **D13 · tenant registry** | Table `tenant_adapter` (§5): enabled, pinned version, configuration. **No row** means the descriptor's `DefaultEnabled`, at the newest version that isn't deprecated. Creating the first resource that uses the adapter writes the row, with that version pinned, so every tenant that uses an adapter has a pin. Only a tenant admin who is a person may write it, with `If-Match` and an audit entry in the same transaction. Another tenant's state is never visible. | Rows for every tenant when we ship an adapter. S37 shipping first and needing a data migration later |
| **D14 · pins never move by themselves** | A breaking version ships beside the old one. The old one is marked deprecated for at least two releases. A check in `internal/preupgrade` stops an upgrade that removes a version some tenant still uses, and names the tenants. | An upgrade silently changing a tenant's integration |
| **D15 · one call wrapper** | Every outbound adapter call goes through `adapter.Invoke`: timeout, retry only with an idempotency key, egress guard, and one structured log line `adapter_call` with tenant, adapter, version, operation, duration and outcome. Metrics carry no tenant label. Health is the recent outcome per (tenant, adapter, version). We never probe with a customer's credential. | Calls that nobody can trace. Secret values in call records |
| **D16 · operator ports stay out** | Login server, mail server, Temporal and the KEK provider are installation settings. They are not in the tenant catalogue. | A tenant switching the platform's own parts |

## 3. How it works

```mermaid
flowchart LR
  A["Tenant admin"] -->|"value, once"| C["nava-core<br/>public half only"]
  C -->|"encrypted value + wrapped DEK"| P[("PostgreSQL<br/>tenant_secret<br/>tenant_secret_key")]
  P -->|"under the tenant's RLS"| I["nava-inbound<br/>private half"]
  P -->|"under the tenant's RLS"| W["nava-worker<br/>private half"]
  R["nava-secrets rekey<br/>private half, one-shot"] -->|"wrapped DEKs only"| P
  F["Key file on the host<br/>never in the database"] -.-> I
  F -.-> W
  F -.-> R
```

```go
package secret

// Write side: nava-core. Locking is local; it never calls a key service.
func (s *Sealer) Put(ctx context.Context, tx pgx.Tx, kind Kind, v Value) (Ref, error)
func (s *Sealer) Replace(ctx context.Context, tx pgx.Tx, ref Ref, kind Kind, v Value) error
func Delete(ctx context.Context, tx pgx.Tx, ref Ref) error

// Read side: nava-inbound, nava-worker.
func Load(ctx context.Context, tx pgx.Tx, ref Ref, want Kind) (Sealed, error) // one statement, under RLS
func (o *Opener) Open(ctx context.Context, s Sealed) (Value, error)           // no transaction needed

var ErrNotFound       // unknown, another tenant's, or the wrong kind: identical
var ErrKeyUnavailable // no private half here fits this wrap
```

- The tenant always comes from `tenancy.TenantOf(ctx, tx)`, never from an argument (I2).
- **`Replace` locks the `tenant_secret` row first** (`SELECT … FOR UPDATE`), then deletes the wraps, updates the row and inserts the new wrap. Without that lock, a key rotation running at the same moment makes the customer's request fail (spike T10; T11 shows the fix).
- An AI or connection call opens the secret inside the Temporal activity that uses it. Workflow inputs and results carry ids only (I6, ADR-001 CI-7).

**Adapter registry**, readable by `nava-core`, `nava-inbound` and `nava-worker`:

```go
package adapter
func Enabled(ctx context.Context, tx pgx.Tx, key string) (Pin, bool, error) // Pin{Version int, Config json.RawMessage}
```

**Webhook port** (the inbound declaration of C1): `Schemes()`, `Window()`, `RetryHorizon()`, `DiscriminatorClaim()`, the canonical-form validators, `EventSchemas()` and a pure `Parse(headers, body) ([]Event, error)`. ADR-011 stays the rule for all of them. **AI model port:** ADR-012's `ModelProvider` interface plus a descriptor.

## 4. Key custody (TICK-41's five points)

**1. Where the KEK lives and who holds it.**

| Part | Where | Held by |
|---|---|---|
| Public half | File, `NAVA_SECRETS_KEK_PUBLIC_FILE` | `nava-core` |
| Private half | File, `NAVA_SECRETS_KEK_PRIVATE_FILE`, holding one or more keys. Delivered as a Docker secret, Kubernetes secret or systemd credential, never as an environment variable | `nava-inbound`, `nava-worker`; the operator host while `nava-secrets` runs |
| Offline copy | Two copies in two places, **never stored with database backups** | Two named people (Q1) |

- `kek_id` is `local:` plus the first 128 bits of the public half's SHA-256, so a wrong file is noticed instead of guessed at.
- The file must not be on the database host or in its backup. On an on-premise single server it must at least be on a volume the backup excludes (K2).
- `nava-inbound` and `nava-worker` refuse to start if the file is set but unreadable or malformed. If `nava-core` has no public file, a write with a credential gets `422 secret_store_not_available`, the code PLAN-013 already uses.
- **If every copy is lost, the secrets can't be recovered.** Customers must enter them again. Tickets and audit are unaffected.

**2. Rotation.** Once a year, when someone with access leaves, and on any suspicion. The yearly interval is our choice, not a measured limit. A secret always has at least one wrap that running services can open:

| Step | Action |
|---|---|
| 1 | `nava-secrets keygen` creates the new pair. Store the offline copies |
| 2 | Add the new private half **beside** the old one on `nava-inbound` and `nava-worker`, then restart them |
| 3 | Switch `nava-core` to the new public half |
| 4 | `nava-secrets rekey --to <new>` adds a second wrap to every secret. It can be stopped and repeated |
| 5 | `nava-secrets status` must report 0 secrets without a new wrap. Then `rekey --drop <old>` deletes the old wraps. It refuses while any secret would be left without one |
| 6 | Remove the old private half from the services. Keep its offline copy until the last backup made before step 5 has expired |

The role `nava_rekey` sees wraps of all tenants but **has no access to `tenant_secret`**, so with the database alone it can't read a value. If a customer replaces a secret at the same moment, a foreign key refuses the outdated wrap (spike T9), and the next pass handles it.

**If the private half leaks,** rotation isn't enough: old backups still open with it. Rotate, then have every affected credential changed at its provider. `nava-secrets status --by-tenant` lists the tenants and kinds.

**3. Keys per tenant.** Each secret version has its own DEK. The KEK is per installation, and per pod once ADR-021's pods exist. One KEK per tenant in the same file would protect nothing more, because the same processes would hold all of them. Tenants are kept apart by row-level security and by the binding in D2.

**4. Customer's own key (BYOK): deferred.** `kek_id` lets one tenant's wraps use another provider without a schema change. If a customer revokes its key, `Open` returns `ErrKeyUnavailable`, its connectors stop with a clear error, and nothing falls back to our key. Trigger: a signed customer requires it.

**5. Encrypting masked fields: not done.** Secrets may not be stored in tickets at all (ADR-004-E5 D8). A masked field is ordinary data hidden by access rules, and encrypting it would break filters, sorting, workflow conditions and the audit comparison. Trigger: a contract demands field encryption. Then it gets its own RFC.

**Also settled:**
- **Encrypting Temporal history** (ADR-001 R1, whose trigger includes "TICK-41 decided"): still deferred, because histories hold references only. New trigger: the first regulated-data tenant. The key custody here would serve it.
- **Fingerprint pepper** (ADR-011 IR12): a file held only by `nava-core`. It isn't rotated on a schedule: webhook secrets have at least 192 random bits, so a leaked pepper doesn't make them guessable.

## 5. Tables

Both secret tables and `tenant_adapter` have `ENABLE` and `FORCE` row-level security and the canonical tenant policy. DDL review: Postgres & Data Modeling Specialist.

| Table | Columns and keys |
|---|---|
| **`tenant_secret`** | PK `(tenant_id, id)`, id is a random uuid. `kind` with a CHECK (`inbound_hmac`, `ai_model_key`; each later consumer adds its own). `version int`. `ciphertext bytea`, 29 to 16,412 bytes (a value of 1 byte to 16 KiB, plus 28). `created_at`, `replaced_at`. `UNIQUE (tenant_id, id, version)` |
| **`tenant_secret_key`** | PK `(tenant_id, secret_id, kek_id)`. `secret_version`, `wrapped_dek` (1,168 bytes). FK `(tenant_id, secret_id, secret_version)` to `tenant_secret (tenant_id, id, version)`, no cascade. Index `(kek_id, tenant_id, secret_id)` for rotation |
| **`tenant_adapter`** | PK `(tenant_id, adapter_key)`. `enabled`, `adapter_version`, `config jsonb` (at most 16 KiB), `version bigint` for `If-Match`, timestamps |

| Role | `tenant_secret` | `tenant_secret_key` | `tenant_adapter` |
|---|---|---|---|
| `nava_app` | `INSERT`, `DELETE`, `UPDATE (ciphertext, version, replaced_at)`; `SELECT` on all columns **except `ciphertext`** | `INSERT`, `DELETE`; `SELECT` **except `wrapped_dek`** | `SELECT`, `INSERT`, `UPDATE` |
| `nava_worker` | `SELECT` | `SELECT` | `SELECT` |
| `nava_inbound` | `SELECT`, policy limited to `kind = 'inbound_hmac'` | `SELECT` | `SELECT` |
| **`nava_rekey`** (new, one-shot) | **none** | `SELECT`, `INSERT`, `DELETE`, all tenants (three allow-listed policies) | none |
| `nava_offboard` (ADR-022) | `SELECT (tenant_id, id)`, `DELETE` | `SELECT (tenant_id, secret_id)`, `DELETE` | As any tenant table |

`nava_rekey` works across tenants like relay and purge, so it doesn't pass ADR-022's per-tenant fence. It must also cover suspended and closing tenants, or the old key could never be dropped. It changes no tenant data and no row that the export contains.

**API**

| Operation | Behaviour | Test scenarios |
|---|---|---|
| `GET /api/v1/adapters` | Catalogue with this tenant's state: key, port, versions, features, config schema, enabled, pinned version | 200; 401; 403 for a non-admin; tenant B's change isn't visible to A |
| `PUT /api/v1/adapters/{key}` | `{enabled, adapter_version, config}`, `If-Match`, `Idempotency-Key` | 200; 404 unknown key; 412 stale; 422 unsupported version or invalid config, writes nothing; replay writes once; 403 for non-admins and apps; A's write leaves B unchanged |

Disabling an adapter takes effect on the next request: its webhook endpoints give the uniform 401, and its AI model calls fail with `adapter_disabled`. Nothing is deleted. Secret-bearing routes belong to S34 and S37. They add D7's checks to their own scenarios.

## 6. Port catalogue

| Port | Adapter at first | Chosen by | Needed by |
|---|---|---|---|
| **`inbound.webhook`** | `webhook.generic` v1, off by default | Tenant | S34 (C1) |
| **`ai.model`** | `ai.openai_compatible` v1, on by default; ADR-012's own AI opt-in still applies | Tenant | S37 |

| Deferred | Trigger |
|---|---|
| External agents (A2A) | S41 is released. Its contract is ADR-012 D4; it adds a descriptor and the kind `agent_credential` |
| Connections (outgoing calls) | TICK-704's design. It adds the kind `connection` |
| Azure OpenAI, Bedrock | S44: adapters of `ai.model`, no new port |
| Chat approvals, notifications | The Epic 21 or notification plan |
| Files, search, events (Kafka), SLA providers, web hosting | The first epic that needs a second implementation |
| Tenant-chosen external vaults (HashiCorp Vault, Azure Key Vault, AWS Secrets Manager) | A signed customer requires it |
| Third-party adapters | Epic 29, in a separate process (D9, D10) |

## 7. Answers to the contracts and neighbours

**C1 (webhooks, PLAN-012)**

| Clause | Answer |
|---|---|
| `Put(ctx, kind, value) (SecretRef, error)` | **Changed:** takes the open transaction, so the secret, its owner and the audit entry commit together. Tenant from that transaction, as asked |
| `Resolve(ctx, ref) ([]byte, error)` | **Changed:** split into `Load` (in the transaction) and `Open` (after it). ADR-011 D6 verifies with no connection held, and a remote key service must never hold one. Returns `Value`, not bytes |
| A foreign or unknown ref fails identically | **Met** (spike T3); a wrong kind too |
| `nava-core` puts and rotates, `nava-inbound` only resolves | **Met,** and stricter: `nava-core` can't resolve |
| `SecretRef` is a uuid column | **Met,** with a foreign key |
| `Enabled(ctx, adapterKey) (version string, ok bool)` | **Changed:** takes the transaction, returns a whole-number version with the config, and an error. A database failure must not look like "disabled" |
| Readable by `nava-core` and `nava-inbound` | **Met.** ADR-011 D1 lists `nava_inbound`'s grants as complete, so it needs an amendment for these three tables |
| Inbound declaration | **Met** as listed (§3) |
| Conformance hook for CI-D9 | **Met:** the `inbound.webhook` suite. CI-D9 is its first content |

**C5 (AI credentials, PLAN-013)**

| Clause | Answer |
|---|---|
| `Put` / `Resolve` as in C1, tenant from the RLS context | **Met,** with C1's changes. The worker resolves |
| `credential_ref` nullable until the port exists | **Met.** The foreign key is added with the store |
| `422 secret_store_not_available` until then | **Kept,** also for an installation without a key file |

PLAN-012 and PLAN-013 need these signature changes before S34 or a credentialed S37 is released (Technical Lead).

**Neighbours**

| Design | What this RFC assumes or requires |
|---|---|
| **TICK-704** connections | A connection holds `credential_ref uuid` with the foreign key, and creates it through D4. Hosts, paths, limits and AR-033 stay there |
| **TICK-703** (RFC-048, draft) app identity | App tokens are stored as hashes, so they never enter this store. Assumed: an app is a principal of kind `app` and can't call §5's routes. An app's outgoing credential belongs to a TICK-704 connection, which checks that the installation is enabled before `Load` and deletes the secret on uninstall |
| **TICK-16** capability contract (Epic 13) | Assumed: tenant code names an adapter and an operation, and never gets a `Ref` or `Value`. Nothing here waits for Epic 13, because both first consumers are platform code |
| **ADR-021** pods | Each pod has its own KEK. For a move, the **old** pod's `nava-secrets rekey --tenant <id> --to <new pod's public half>` adds wraps the new pod can open, and the move copies only those. The move job never holds a private half. It repeats this after the pause for secrets replaced meanwhile, and can't finish while one lacks a new wrap. Built with moves, not now |
| **ADR-022** tenant removal | The store is in the tenant's own tables, so ADR-022's delete covers it: `delete: rows`, `export: none`, owners first. Its separate "through the secrets port" step has nothing to do. Encrypted copies stay in backups until they expire (ADR-022 R1). The departing customer should still revoke the credentials at each provider |

## 8. Invariants

| | Check |
|---|---|
| **I1, I2** | Forced RLS on all three tables. Tenant only from the transaction. Three cross-tenant policies, for `nava_rekey`, on wraps only |
| **I3** | One new role, in the grants manifest, member of nothing. `nava_app` can't read encrypted columns |
| **I4, I5** | Secrets and registry commit with their audit entry; `If-Match` on the owner or registry row. Foreign, unknown and wrong-kind give one answer |
| **I6, I7** | Opened only in activities. Outbound retries only with an idempotency key. Rekey is repeatable |
| **I8, I9** | Enabling an adapter is configuration, with no DDL. Tenant code never sees a credential. I9 isn't touched |

## 9. Evidence

| Claim | Basis |
|---|---|
| Moving a value to another tenant, id, version or kind, or a wrap to another tenant, fails to open. Another private key fails. Re-wrapping needs only the wrap | Spike, Go 1.27.5 `crypto/hpke`: pass. Public half 1,216 bytes, wrap 1,168 bytes |
| `nava_app` can't read encrypted columns. A foreign and an unknown id both give 0 rows. No tenant gives 0 rows. `nava_inbound` sees only its kind | Spike, PostgreSQL 16.10, T2 to T5 |
| A's row can't name B's secret. A secret in use can't be deleted | T6, T7 |
| `nava_rekey` can't read `tenant_secret`. An outdated wrap is refused | T8, T9 |
| Without the row lock, `Replace` fails during a rotation; with it, it works | T10, T11 |
| `TenantOf` exists; `idempotency_keys` stores bodies and a plain SHA-256; the replay-without-secret pattern exists | `internal/tenancy/tenancy.go`, `internal/platform/idempotency/{idempotency,hash}.go`, `internal/server/operator_integration.go` |
| OpenBao's transit engine offers encrypt, decrypt, key versions and re-wrap, and is MPL-2.0. AWS KMS costs $1 per key a month plus requests, and its `Encrypt` takes at most 4,096 bytes | Vendor pages, read 2026-12-25 |
| **Unverified:** time to open a secret; opening through OpenBao or a cloud KMS with a public-key scheme; the Go binaries' FIPS status | Measure the first within S34's existing latency check. The others belong to their triggers |

Spike code and output: attached (`RFC-049-spike.zip`).

## 10. Options considered

**Where the KEK lives**

| Option | Cost, on-premise | Result |
|---|---|---|
| **A. Key pair in files** | No vendor, no service; works offline | **Recommended.** Fewest parts that can fail. Weakness: whoever has root on a service host can copy the key (K1) |
| B. OpenBao, self-hosted | No licence fee; works offline | Not now. It never releases the key and logs each use. But it is one more critical service, with its own storage, unsealing and an owner, for every installation. Trigger: a customer or auditor requires that the key can't be copied |
| C. Cloud KMS or HSM | **Paid; the owner's decision.** Not for offline sites | Not recommended now. Same trigger as B, for cloud-hosted installations |
| D. Key in the database, or in an environment variable | Free | Rejected. The first breaks Epic 17's rule; the second shows up in process listings and container inspection |

B or C would be a second implementation of the KEK provider. Values stay as they are; only wraps are added.

**Other choices**

| Option | Why it lost |
|---|---|
| One shared (symmetric) KEK, the usual envelope scheme | `nava-core` would hold a key that opens everything. A pod move would need both pods' keys in one place. Its one advantage is K4 |
| One DEK per tenant | A replaced secret would share its key with old ones. It adds a key row to manage and protects nothing more under the same KEK |
| A new row for every rotation | Pinned AI runs would keep a revoked key (D5) |
| One table, with the wrap as a column | Rotation would need `UPDATE` on the audited table, and two wraps couldn't exist at once |
| Only a new `nava-egress` service may open secrets | The best isolation, but one more service before the first outgoing connector exists. Trigger: TICK-705 or TICK-706 can't satisfy D9 otherwise, or K1 is refused |
| Adapters as separate processes now | Needed for third-party code, and there is none yet |
| Text versions such as `1.4.2` as the pin | Only breaking changes matter to a tenant. The release number already identifies the rest |
| Split TICK-41 out | The store can't be accepted without knowing where its key lives |

## 11. Risks

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **K1** | A compromised `nava-worker`, or root on its host, can read every tenant's secrets. `nava-inbound`'s database role limits it to webhook secrets | Security & Multi-Tenancy Reviewer | Tenant code or a third-party adapter is planned; a customer requires a key that can't be copied |
| **K2** | On a single-server on-premise site, one stolen disk image holds both key and database | Solution Architect | The on-premise packaging design |
| **K3** | Old backups open with an old key until they expire | Solution Architect | A leaked key |
| **K4** | The public half isn't secret, so someone who can already write to the database could plant a secret of their own. They couldn't read one | Security & Multi-Tenancy Reviewer | A database write path outside the services |
| **K5** | Go can't guarantee that plaintext is wiped from memory | Technical Architect | Go offers a stable way to do it |
| **K6** | Rotation isn't in the audit log, only in the command's log and a metric | Security & Multi-Tenancy Reviewer | Q2 |

## 12. Acceptance tests

| # | Must show |
|---|---|
| **CI-K1** | Tenant A loading B's id, an unknown id and a wrong kind get the same error. No tenant set: no rows |
| **CI-K2** | A value or wrap copied to another tenant, id, version or kind doesn't open |
| **CI-K3** | Effective grants equal §5. `nava-core` contains no `Opener` (lint, with a failing fixture) |
| **CI-K4** | A marker secret, entered, generated, used and failing, appears in no log, trace, metric, audit entry, export, Temporal history, API answer except the one that creates it, or `idempotency_keys` row |
| **CI-K5** | Rotation steps 1 to 6 while secrets are read and replaced: no read or write fails. Killing `rekey` anywhere and repeating it ends in the same state. `--drop` refuses while a secret would lose its last wrap |
| **CI-K6** | Restore a backup made before a rotation: it opens with the old offline key and not with the new one |
| **CI-K7** | Deleting the owner deletes its secret. A failed write leaves neither. Each change has exactly one audit entry |
| **CI-K8** | With no or a wrong key file: the start-up behaviour and errors of §4, and no plaintext stored |
| **CI-A1** | Each broken fixture fails its suite. A catalogue entry without a suite fails CI |
| **CI-A2** | Enabling, pinning or configuring for A changes nothing for B, including cached clients |
| **CI-A3** | Disabling takes effect on the next request on a second replica |
| **CI-A4** | The pre-upgrade check names the tenants that still use a removed version |

## 13. Open questions

| # | Question | Who | Default |
|---|---|---|---|
| **Q1** | Which two people hold the offline key copies? Needed before production, not before building | The owner | Go-live waits until they are named |
| **Q2** | Must a key rotation write to the platform audit log? That widens the set of writers that ADR-004-A3 pins | Security & Multi-Tenancy Reviewer | No |
| **Q3** | Is K1 acceptable with D9, or must a separate service hold the private half from the start? | Security & Multi-Tenancy Reviewer | Acceptable |
| **Q4** | Two tables, the composite foreign key on `version`, and the exemption of `tenant_secret_key` from audit: any objection? | Postgres & Data Modeling Specialist | As in §5 |
| **Q5** | Confirm the HPKE suite, and that opening takes well under ADR-011's 300 ms budget | Technical Architect | As in D2 |

**Suggested order for the plan:** the secret store and `nava-secrets` first, then the registry with the webhook port, then S34. Credentialed S37 needs only the store.

## Competitive Gate (ADR-008)

**Result:** N/A at this stage. This is groundwork for S34 and S37, whose ADRs carry their own gate. The ADR will state it in the template's form.
