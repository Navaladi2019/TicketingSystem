---
type: rfc
id: RFC-049
title: "Adapter catalogue, tenant adapter registry, and one encrypted secret store with its key custody (D21, TICK-41)"
status: REVISED (rev 1, after critique round 1; approved by all three reviewers in round 2; archived with ADR-023)
date: 2026-12-25
issue: TICK-1325
folds-in: TICK-41 (vault master key custody and rotation)
consumers: "PLAN-012 contract C1 (webhooks, S34); PLAN-013 contract C5 (AI model credentials, S37, S41)"
would-amend: "ADR-011 D1 (three more read grants for nava_inbound); ADR-001 A.3 (role nava_rekey, four allow-listed policies); ADR-001 R1 (new trigger); ADR-021 (steps in a move and in its cancel); ADR-022 D9 and D13 (delete order, revoke notice in the report)"
---

# RFC-049: adapters and secrets

> **Archived with [ADR-023](../../ADR-023-adapters-and-secrets.md).** Rev 1 was approved by all three reviewers in round 2. ADR-023 adds their round 2 wording and wins wherever the two differ: the destination rule (D4), rekey and drop (§3), and the tests CI-K3, K5, K7 and K9.

> **Rev 1** answers all seven blocking items from round 1. §14 lists every finding and where it was handled.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001 I1–I9 instead (§8).

**What changes:** a customer can switch a built-in connector on or off, and can give us a password or key for an outside system, which we store encrypted.
**Why:** today there is nowhere safe to keep such a key. Incoming webhooks and customers' own AI models wait for this.
**What you'll see when it's done:** an admin enters the key for their AI model and never sees it again on any screen, export or log. The model works. A stolen copy of the database doesn't reveal the key.
**Codes used below:**
- **Adapter** = one connector built into our code. **Port** = the contract that all adapters of one type meet. **Registry** = which adapters a tenant has switched on. **Conformance suite** = the tests every adapter of a port must pass.
- **DEK** = the random key that encrypts one secret. **KEK** = the master key that encrypts ("wraps") the DEKs. Each KEK is a **key pair**: the **public half** can only lock, the **private half** can unlock. There are two: **inbound** (webhook secrets) and **outbound** (keys we use to call other systems). **HPKE** = the standard (RFC 9180) for locking to a public key.
- **C1, C5** = what the webhook and AI plans need from this RFC. **I1–I9** = the ground rules in ADR-001. **S34, S37, S41** = the webhook, AI-model and external-agent stories. **D*n*** = decisions here; another ADR's are written "ADR-011 D6".

## 1. Summary

- **One store.** Secrets are encrypted rows in PostgreSQL, one random DEK per secret, under forced row-level security. TICK-704 uses the same store.
- **The API server can lock but not unlock.** `nava-core` holds only public halves. `nava-inbound` can unlock webhook secrets only, and `nava-worker` outbound secrets only.
- **The private halves are files on our own servers.** No vendor, no extra service, works on-premise. TICK-41 is folded in and answered in §4.
- **Adapters are Go code in our binary**, checked by a conformance suite in CI. A tenant switches one on and pins its version. The catalogue starts with **two ports**: incoming webhooks and AI models.
- **Main trade-off:** whoever controls the `nava-worker` process can read every tenant's outbound secrets. It can already read every tenant's data (ADR-001 R8). Hence D9: no program that can unlock secrets may run tenant code, and CI checks it.
- **For the owner:** nothing to buy or approve. Before production, name two people to hold the offline copies of the keys (Q1).

## 2. Decisions

### Secrets

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1 · store** | Two tenant tables, `tenant_secret` (encrypted value) and `tenant_secret_key` (wrapped DEK), in §5. | A second store for connections or AI. Splitting them lets key rotation run without access to the values |
| **D2 · encryption** | Value: AES-256-GCM under a new random DEK for each secret **version**. DEK: HPKE to the public half of the pair that fits the secret's kind (`MLKEM768X25519`, `HKDF-SHA256`, `AES-256-GCM`), Go standard library only. Both bind tenant, secret id and version (length-prefixed); the value also binds its kind, and the wrap also binds the KEK id. | A row copied to another tenant, id, version or kind doesn't open (spike, §9). The key exchange combines a classical and a post-quantum method, because database backups live long |
| **D3 · lock and unlock are separate, by pair** | Two key pairs. `Sealer` (package `internal/secret`, public halves) goes to `nava-core` and picks the pair from the secret's `kind`. `Opener` (package `internal/secret/open`, private halves) goes to `nava-inbound` (inbound pair only), `nava-worker` (outbound pair only, and nothing until credentialed S37 ships) and `cmd/nava-secrets` (the pair being rotated, while it runs). No other program gets a private half. In the database, `nava_app` can't read the encrypted columns, and each reading role sees only its own kinds and wraps. | A break-in at our most exposed services: `nava-core` can open nothing, and a key copied from `nava-inbound` opens no AI or connection key, not even from a stolen backup |
| **D4 · no secrets API; a credential belongs to its destination** | A secret is written only through the resource that owns it (webhook endpoint, AI model). The API takes a **value**, never a secret id, and returns only `credential_set: true` and `replaced_at`. The owner's column has a foreign key to `tenant_secret`. Deleting the owner deletes its secret in the same transaction. **If the scheme, host, port or adapter of an outbound resource changes, the same request must carry a new value.** Otherwise it gets `422 credential_required` and writes nothing. A credential is never sent on to another host by a redirect. | A caller pointing one resource at another's secret. Orphaned secrets. **An admin, or someone using their session, sending the stored key to their own server** |
| **D5 · a secret's id is stable for one destination** | `Replace` puts a new value under the same id and raises `version`. **A changed destination (D4) gets a new secret with `Put`, never `Replace`:** a run pinned to the old model version still calls the old host, and must not send it the new key. Webhooks rotate with two slots: `Put` a new secret into `current` and move the old id to `previous`. The secret that was in `previous` is deleted in the same transaction. | A run that waits for days would otherwise keep using a key the customer has already revoked. A new key reaching an old host |
| **D6 · plaintext handling** | Plaintext exists only as `secret.Value`. Printing or logging one shows `[redacted]`; **encoding one as JSON or text is an error**. The bytes come out only through `Expose(func([]byte) error)`. It is never cached or returned from a Temporal activity. A cached outbound client holds connections only, keyed by tenant, adapter, adapter version and destination; the credential is added to each request. Provider errors become a closed set of codes: their text goes neither into Temporal history nor into our logs. | Secrets in logs, traces and workflow history, also when a provider's error message repeats the key. Tenant A's client serving tenant B |
| **D7 · idempotency store fails closed** | Secret fields are marked in the OpenAPI file, and every route with one is registered as secret-bearing; CI fails if one isn't. For these routes the middleware: (a) never stores the real body. The handler stores a replay body with `secret: null` and a note; **if it doesn't, the fallback stores the status with no body.** (b) Hashes the request with HMAC, under a key derived from `nava-core`'s pepper (ADR-011 D8) for this one purpose. Without a pepper the write is refused; it never falls back to SHA-256. | Today `idempotency_keys` keeps response bodies for 24 hours, and a handler that forgets `CompleteInTx` gets its real body stored. A plain hash of a weak password can be guessed offline. RFC-048's tokens need the same |
| **D8 · audit** | `tenant_secret` is an audited table: every write needs an entry in the same transaction, containing `kind` and `version` only. `tenant_secret_key` is exempt: a wrap changes only with an audited value change or a key rotation. | Secret values in audit or export (Epic 17, CR-AUDIT-1) |
| **D9 · tenant code, enforced** | **A program that can unlock secrets never runs tenant code.** *Tenant code* is anything run by a general-purpose engine: JavaScript, WebAssembly, a plugin. Workflow definitions and JSON Schemas, read by our own bounded interpreter, are not. Two checks: **(1)** a CI test runs `go list -deps` on every `cmd/*`. Only `nava-inbound`, `nava-worker` and `nava-secrets` may contain `internal/secret/open`, and no program may contain both that package and an engine on the test's list. **(2)** A deployment test asserts that only those services mount a private key file, each its own pair. Binding on TICK-705 and TICK-706: the sandbox runs in its own container with no key mount, and any new engine joins the list. | One sandbox escape exposing every tenant's secrets. An import hidden behind a helper package, which the linter doesn't see. A child process of the worker reading its key file |

### Adapters

| # | Decision | Why / what it prevents |
|---|---|---|
| **D10 · adapters are compiled in** | An adapter is a Go package listed in `internal/adapter/catalog`. Nothing is loaded at run time. | Unreviewed code beside decrypted secrets. Third-party adapters are deferred (§6) |
| **D11 · declaration** | `Descriptor{Port, Key, Version, Features, ConfigSchema, DefaultEnabled, Deprecated}`. `Key` is unique, for example `webhook.generic`. `Version` is one whole number that rises only for a breaking change to configuration, events or behaviour. `Features` come from a closed list per port. `ConfigSchema` is JSON Schema 2020-12 and may not mark a property as secret: credentials belong to the owning resource (D4). | Free-text features nobody checks. A second place for credentials |
| **D12 · conformance gate** | Each port ships `Conformance(t, adapter)`. One CI test runs it for **every** catalogue entry, so an adapter that fails can't be merged. Each suite has a deliberately broken fixture per rule that must fail. At start-up a service refuses to run if a descriptor is invalid or listed twice. | An adapter that was never tested. A suite that passes everything |
| **D13 · tenant registry** | Table `tenant_adapter` (§5): enabled, pinned version, configuration. **No row** means the descriptor's `DefaultEnabled`, at the newest version that isn't deprecated. Creating the first resource that uses the adapter writes the row, with that version pinned, so every tenant that uses an adapter has a pin. Two at once both succeed (`ON CONFLICT DO NOTHING`, then read back). Only a tenant admin who is a person may write it, with `If-Match` and an audit entry in the same transaction. Another tenant's state is never visible. | Rows for every tenant when we ship an adapter. S37 shipping first and needing a data migration later |
| **D14 · pins never move by themselves** | A breaking version ships beside the old one. The old one is marked deprecated for at least two releases. A check in `internal/preupgrade` stops an upgrade that removes a version some tenant still uses, and names the tenants. An activity uses the pin that is current **when it runs**; workflow inputs carry the adapter's key, never its version. | An upgrade silently changing a tenant's integration |
| **D15 · one call wrapper** | Every outbound adapter call goes through `adapter.Invoke`: timeout, retry only with an idempotency key, egress guard, and one structured log line `adapter_call` with tenant, adapter, version, operation, duration and outcome. Metrics carry no tenant label. Health is the recent outcome per (tenant, adapter, version). We never probe with a customer's credential. | Calls that nobody can trace. Secret values in call records |
| **D16 · operator ports stay out** | Login server, mail server, Temporal and the KEK provider are installation settings. They are not in the tenant catalogue. | A tenant switching the platform's own parts |

## 3. How it works

```mermaid
flowchart LR
  A["Tenant admin"] -->|"value, once"| C["nava-core<br/>public halves only"]
  C -->|"encrypted value + wrapped DEK"| P[("PostgreSQL<br/>tenant_secret<br/>tenant_secret_key")]
  P -->|"webhook secrets, tenant's RLS"| I["nava-inbound<br/>inbound private half"]
  P -->|"outbound secrets, tenant's RLS"| W["nava-worker<br/>outbound private half"]
  R["nava-secrets<br/>one pair, one-shot"] -->|"wrapped DEKs, never values"| P
  F["Key files on the hosts<br/>never in the database"] -.-> I
  F -.-> W
  F -.-> R
```

```go
package secret // write side and loading: no private half here

// Locking is local; it never calls a key service. The kind selects the pair.
func (s *Sealer) Put(ctx context.Context, tx pgx.Tx, kind Kind, v Value) (Ref, error)
func (s *Sealer) Replace(ctx context.Context, tx pgx.Tx, ref Ref, kind Kind, v Value) error
func Delete(ctx context.Context, tx pgx.Tx, ref Ref) error
func Load(ctx context.Context, tx pgx.Tx, want Kind, refs ...Ref) ([]Sealed, error) // one statement, under RLS
func (v Value) Expose(f func([]byte) error) error

var ErrNotFound // unknown, another tenant's, or the wrong kind: identical

package open // internal/secret/open: nava-inbound, nava-worker, nava-secrets only

func (o *Opener) Open(ctx context.Context, s secret.Sealed) (secret.Value, error) // no transaction needed
var ErrKeyUnavailable // no private half here fits this wrap
```

- The tenant always comes from `tenancy.TenantOf(ctx, tx)`, never from an argument (I2).
- An AI or connection call opens the secret inside the Temporal activity that uses it. Workflow inputs and results carry ids only (I6, ADR-001 CI-7).
- `nava-inbound` loads both webhook slots in one statement, and opens `previous` only if `current` doesn't verify. `ErrKeyUnavailable` gives the caller ADR-011's uniform 401 and raises an alert.

**Locking rules** (each one is needed; spike cases in §9)

| Who | Rule |
|---|---|
| `Replace` and `Delete` | First statement: `SELECT version … FROM tenant_secret … FOR UPDATE`. Then delete the wraps. `Delete` removes the row. `Replace` encrypts for `version + 1`, updates the row and inserts the new wrap. **The version is always the one read under the lock**, because it is part of the encryption |
| `Replace` and `Delete` | Refuse to run unless the transaction is `READ COMMITTED`, checked in that same first statement. Under a stricter level they would miss a wrap that rotation has just added |
| Rekey and drop | **One secret per transaction**, starting with `SET LOCAL lock_timeout = '200ms'`, then a lock that lets only one `nava-secrets` run change wraps at a time (`pg_advisory_xact_lock`) |
| Rekey and drop | A timeout, deadlock or foreign-key refusal (`55P03`, `40P01`, `23503`) means: skip this secret and try it again in the next pass |

So rotation always gives way to a customer's request, which waits at most about 200 ms per secret.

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
| Public halves | `NAVA_SECRETS_INBOUND_PUBLIC_FILE`, `NAVA_SECRETS_OUTBOUND_PUBLIC_FILE` | `nava-core` |
| Inbound private half | `NAVA_SECRETS_PRIVATE_FILE` on that service, holding one or more keys **of one pair** | `nava-inbound` |
| Outbound private half | The same setting, on its own host or container | `nava-worker`, from credentialed S37 on |
| The pair being rotated | On the operator host, only while `nava-secrets` runs | `nava-secrets` |
| Offline copies | Two copies of each pair in two places, **never stored with database backups** | Two named people (Q1) |

- Private files are delivered as a Docker secret, Kubernetes secret or systemd credential, never as an environment variable.
- `kek_id` is `<pair>:<provider>:<suite>:<hash>`, for example `inbound:local:s1:` plus the first 128 bits of the public half's SHA-256. A wrong file is noticed instead of guessed at. A new encryption suite is a normal rotation, with no migration.
- No private file may be on the database host or in its backup. On an on-premise single server it must at least be on a volume the backup excludes (K2).
- `nava-inbound` and `nava-worker` refuse to start if the file is set but unreadable, malformed or of the other pair. If `nava-core` has no public file for a kind's pair, a write with that credential gets `422 secret_store_not_available`, the code PLAN-013 already uses.
- **If every copy is lost, the secrets can't be recovered.** Customers must enter them again. Tickets and audit are unaffected.

**2. Rotation.** Once a year, when someone with access leaves, and on any suspicion. The yearly interval is our choice, not a measured limit. **Each pair rotates on its own;** the other pair and its services aren't touched. A secret always has at least one wrap that running services can open. "The service" below is `nava-inbound` for the inbound pair and `nava-worker` for the outbound pair.

| Step | Action |
|---|---|
| 1 | `nava-secrets keygen --pair <pair>` creates the new pair. Store the offline copies |
| 2 | Add the new private half **beside** the old one on the service, then restart it |
| 3 | Switch `nava-core` to the new public half. Each replica reports the `kek_id`s it locks with as a metric. Go on when every replica shows the new one |
| 4 | `nava-secrets rekey --pair <pair> --to <new>` adds a second wrap to every secret of that pair. It can be stopped and repeated |
| 5 | `nava-secrets drop --old <old> --target <new>` deletes old wraps, using the guarded statement below |
| 6 | **Remove the old private half from the service only when `status` reports 0 wraps under the old `kek_id`.** If it reports any, a replica was still locking with the old key: repeat steps 3 to 5 |
| 7 | Run `status` again a day later. When it is still 0 and the last backup made before step 6 has expired, **destroy** the old offline copies |

The drop is one statement per secret, in its own transaction:

```sql
DELETE FROM tenant_secret_key o
 WHERE o.tenant_id = $1 AND o.secret_id = $2 AND o.kek_id = $old
   AND EXISTS (SELECT 1 FROM tenant_secret_key n
                WHERE n.tenant_id = o.tenant_id AND n.secret_id = o.secret_id
                  AND n.secret_version = o.secret_version AND n.kek_id = $target);
```

It never removes a wrap unless the same version already has one under `$target`. "Any other wrap" isn't enough, because that could be one only another pod can open.

**If a late replica still locks with the old key after step 6,** that one secret stops opening and the alert on `ErrKeyUnavailable` fires. Nothing is lost: the offline copy still opens it, so repeat steps 2 to 6.

**`nava-secrets status`** takes the expected `kek_id`s and exits with an error if it finds any of these:

| Finding | Meaning |
|---|---|
| A secret with no wrap | Nobody can open it; the customer must enter it again |
| A secret with no wrap under its pair's expected key | Rekey isn't finished |
| A wrap whose pair doesn't fit the secret's `kind` | The service that needs the secret can't open it |
| A wrap under any key not expected | A leftover old key, a cancelled move, or a key someone added |

With `--by-tenant` it lists tenants and kinds.

The role `nava_rekey` works across all tenants. In `tenant_secret` it can read **only** `tenant_id`, `id`, `kind` and `version`, **never the encrypted value**. So with the private half and the database alone it still can't read a secret. Rotation writes no platform audit entry: someone holding the key could use their own program, so an entry would prove only honest runs. `status` is the check instead, and the command's log is kept for at least a year.

**If a private half leaks,** rotation isn't enough: old backups still open with it. Rotate that pair, then have every affected credential changed at its provider (`status --by-tenant`).

**3. Keys per tenant.** Each secret version has its own DEK. The two KEK pairs are per installation, and per pod once ADR-021's pods exist. One KEK per tenant in the same file would protect nothing more, because the same processes would hold all of them. Tenants are kept apart by row-level security and by the binding in D2.

**4. Customer's own key (BYOK): deferred.** `kek_id` lets one tenant's wraps use another provider without a schema change. If a customer revokes its key, `Open` returns `ErrKeyUnavailable`, its connectors stop with a clear error, and nothing falls back to our key. Trigger: a signed customer requires it.

**5. Encrypting masked fields: not done.** Secrets may not be stored in tickets at all (ADR-004-E5 D8). A masked field is ordinary data hidden by access rules, and encrypting it would break filters, sorting, workflow conditions and the audit comparison. Trigger: a contract demands field encryption. Then it gets its own RFC.

**Also settled:**
- **Encrypting Temporal history** (ADR-001 R1, whose trigger includes "TICK-41 decided"): still deferred, because histories hold references only. New trigger: the first regulated-data tenant. It would need a third key pair.
- **Fingerprint pepper** (ADR-011 IR12): a file held only by `nava-core`. It isn't rotated on a schedule: webhook secrets have at least 192 random bits, so a leaked pepper doesn't make them guessable.

## 5. Tables

Both secret tables and `tenant_adapter` have `ENABLE` and `FORCE` row-level security and the canonical tenant policy. DDL review: Postgres & Data Modeling Specialist.

| Table | Columns and keys |
|---|---|
| **`tenant_secret`** | PK `(tenant_id, id)`, id is a random uuid. `kind` with a CHECK (`inbound_hmac`, `ai_model_key`; each later consumer adds its own). `version int`. `ciphertext bytea`, 29 to 16,412 bytes (a value of 1 byte to 16 KiB, plus 28). `created_at`, `replaced_at`. `UNIQUE (tenant_id, id, version)` |
| **`tenant_secret_key`** | PK `(tenant_id, secret_id, kek_id)`. `secret_version`, `wrapped_dek` (1,168 bytes). A CHECK on the form of `kek_id`. FK `(tenant_id, secret_id, secret_version)` to `tenant_secret (tenant_id, id, version)`, no cascade. No further index: rotation pages by the primary key |
| **`tenant_adapter`** | PK `(tenant_id, adapter_key)`. `enabled`, `adapter_version`, `config jsonb` (at most 16 KiB), `version bigint` for `If-Match`, timestamps |

**Owner columns.** Each `credential_ref` has the foreign key, and `UNIQUE (tenant_id, credential_ref)` where one row owns the secret, as for webhook slots. AI model configurations store one row per version, and versions with the same destination share a secret (D5). There it is a plain index, and the write path plus a test make sure two models never share one.

**Changing existing tables:** a new `kind`, the audit subject type and a foreign key on an existing table are each added `NOT VALID`, then validated in the next migration, with `lock_timeout` set.

| Role | `tenant_secret` | `tenant_secret_key` | `tenant_adapter` |
|---|---|---|---|
| `nava_app` | `INSERT`, `DELETE`, `UPDATE (ciphertext, version, replaced_at)`; `SELECT` on all columns **except `ciphertext`** | `INSERT`, `DELETE`; `SELECT` **except `wrapped_dek`** | `SELECT`, `INSERT`, `UPDATE` |
| `nava_worker` (both secret tables only from credentialed S37 on) | `SELECT`, policy limited to outbound kinds | `SELECT`, policy limited to `kek_id` starting `outbound:` | `SELECT` |
| `nava_inbound` | `SELECT`, policy limited to `kind = 'inbound_hmac'` | `SELECT`, policy limited to `kek_id` starting `inbound:` | `SELECT` |
| **`nava_rekey`** (new, one-shot; four allow-listed policies for all tenants) | `SELECT (tenant_id, id, kind, version)`, **never `ciphertext`** | `SELECT`, `INSERT`, `DELETE` | none |
| `nava_offboard` (ADR-022), only in the tenant states ADR-022 D14 allows | `SELECT (tenant_id, id, kind)`, `DELETE` | `SELECT (tenant_id, secret_id)`, `DELETE` | As any tenant table |

`nava_rekey` works across tenants like relay and purge, so it doesn't pass ADR-022's per-tenant fence. It must also cover suspended and closing tenants, or the old key could never be dropped. It changes no tenant data and no row that the export contains.

**Audit exemption of `tenant_secret_key`** (`db/audited-tables.yaml` states this reason): wraps hold no tenant content, but `nava_app` could delete a secret's wraps without an entry, which makes that secret unusable. `status` detects it as "no wrap".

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
| `Resolve(ctx, ref) ([]byte, error)` | **Changed:** split into `Load` (in the transaction) and `Open` (after it). ADR-011 D6 verifies with no connection held, and a remote key service must never hold one. `Load` takes several refs, for the two slots. Returns `Value`, whose `Expose` hands the bytes to `verify.VerifyHMAC` (C2) |
| A foreign or unknown ref fails identically | **Met** (spike T3); a wrong kind too |
| `nava-core` puts and rotates, `nava-inbound` only resolves | **Met,** and stricter: `nava-core` can't resolve, and `nava-inbound` resolves webhook secrets only |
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

PLAN-012 and PLAN-013 need these signature changes, `Expose`, and for S37 D4's destination rule, before S34 or a credentialed S37 is released (Technical Lead).

**Neighbours**

| Design | What this RFC assumes or requires |
|---|---|
| **TICK-704** connections | A connection holds `credential_ref uuid` with the foreign key, and creates it through D4, whose destination rule binds it too. Hosts, paths, limits and AR-033 stay there |
| **TICK-703** (RFC-048, draft) app identity | App tokens are stored as hashes, so they never enter this store. Assumed: an app is a principal of kind `app` and can't call §5's routes. An app's outgoing credential belongs to a TICK-704 connection, which checks that the installation is enabled before `Load` and deletes the secret on uninstall |
| **TICK-16** capability contract (Epic 13) | Assumed: tenant code names an adapter and an operation, and never gets a `Ref` or `Value`. Nothing here waits for Epic 13, because both first consumers are platform code |
| **ADR-021** pods | Each pod has its own KEK pairs. For a move, the **old** pod's `nava-secrets rekey --tenant <id> --to <new pod's public half> --expect <kek_id>` adds wraps the new pod can open, once per pair, and the move copies only those. The operator types the `kek_id` as read from the new pod, and the command refuses a file that doesn't match. The move job never holds a private half. It repeats this after the pause for secrets replaced meanwhile, and can't finish while one lacks a new wrap. **Cancelling a move deletes the new pod's wraps.** Built with moves, not now |
| **ADR-022** tenant removal | The store is in the tenant's own tables: `delete: rows`, `export: none`. **Order: owners, then wraps, then secrets.** ADR-022 D9 step 4 says secrets first, which the foreign keys refuse, so it is amended. If a rekey interferes, the batch fails and its repeat succeeds. **Deletion is complete only when the last backup expires,** because the live key still opens older ones (ADR-022 R1). The deletion report therefore says "revoke these credentials at the provider", with a count per kind |

## 8. Invariants

| | Check |
|---|---|
| **I1, I2** | Forced RLS on all three tables. Tenant only from the transaction. Four cross-tenant policies, for `nava_rekey`: three on wraps, one on four columns of `tenant_secret` without the value |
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
| An outdated wrap is refused | T9 |
| Without the row lock, `Replace` (T10) and `Delete` (T16a, Postgres specialist) fail when a rotation has just added a wrap | T10, T16a |
| Rotation beside `Replace` and `Delete`, on the **revised** SQL: the customer's request succeeded in every case. Without the timeout it was cancelled by a deadlock, 3 of 3 runs (Postgres specialist, T15d) | Rev 1 spike, using the Postgres specialist's scripts: T14, T15b and T15e (3 runs each), T16b, T17b |
| Under `REPEATABLE READ`, `Replace` fails late; the check refuses it at the first statement | T12a, T12b (a division by zero stands in for the typed error) |
| Late replica: the guarded drop keeps the old wrap, `status` reports 1, and a second rekey and drop end with only the new one | T13, T15f |
| After a cancelled pod move, the drop keeps the old wrap | T24 |
| **New finding:** two drops in opposite directions at once delete **every** wrap; the one-run lock prevents it | T25, T25b |
| `status` finds a missing wrap, a wrong pair and an unexpected key. `nava_rekey` can't read `ciphertext` | T22 |
| `nava_inbound` and `nava_worker` each see only their own kind and wraps | T26 |
| `TenantOf` exists; `idempotency_keys` stores bodies and a plain SHA-256; the replay-without-secret pattern exists | `internal/tenancy/tenancy.go`, `internal/platform/idempotency/{idempotency,hash}.go`, `internal/server/operator_integration.go` |
| OpenBao's transit engine offers encrypt, decrypt, key versions and re-wrap, and is MPL-2.0. AWS KMS costs $1 per key a month plus requests, and its `Encrypt` takes at most 4,096 bytes | Vendor pages, read 2026-12-25 |
| **Unverified:** time to open a secret; opening through OpenBao or a cloud KMS with a public-key scheme; the Go binaries' FIPS status | The first has a proposed budget of 1 ms at p99, checked in S34's existing latency check. The whole encryption test took 0.01 s, so it can't change the design. The others belong to their triggers |

The rev 0 rows (T2 to T9 and the encryption test) weren't rerun. Rev 1 changes neither the encryption nor the foreign keys. Code and output of both: `RFC-049-spike-rev1.zip`.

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
| Only a new `nava-egress` service may open secrets | It would stop a key from being copied, but not from being used: a taken-over worker could ask it to open any tenant's secret. One more service before the first outgoing connector exists. Trigger: TICK-705 or TICK-706 can't satisfy D9 otherwise |
| One key pair for everything (rev 0) | A key copied from the internet-facing `nava-inbound` would open every AI key found in a backup |
| An advisory lock taken by every writer, instead of rotation's timeout | It works (T15c), but every future writer would have to remember it |
| Adapters as separate processes now | Needed for third-party code, and there is none yet |
| Text versions such as `1.4.2` as the pin | Only breaking changes matter to a tenant. The release number already identifies the rest |
| Split TICK-41 out | The store can't be accepted without knowing where its key lives |

## 11. Risks

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **K1** | A compromised `nava-worker`, or root on its host, can read every tenant's outbound secrets. The same on `nava-inbound` gives every tenant's webhook secrets, and nothing else. A separate unlocking service would stop copying but not reading | Security & Multi-Tenancy Reviewer | Tenant code or a third-party adapter is planned; a customer requires a key that can't be copied |
| **K2** | On a single-server on-premise site, one stolen disk image holds both key and database | Solution Architect | The on-premise packaging design |
| **K3** | Old backups open with an old key until they expire | Solution Architect | A leaked key |
| **K4** | The public half isn't secret, so someone who can already write to the database could plant a secret of their own. They couldn't read one | Security & Multi-Tenancy Reviewer | A database write path outside the services |
| **K5** | Go can't guarantee that plaintext is wiped from memory | Technical Architect | Go offers a stable way to do it |
| **K6** | Rotation isn't in the audit log, only in the command's log (kept at least a year) and a metric. `status` shows the result | Security & Multi-Tenancy Reviewer | An auditor or customer asks for rotation evidence |
| **K7** | The CI check knows only the script engines on its list | Security & Multi-Tenancy Reviewer | TICK-705 chooses an engine |

## 12. Acceptance tests

| # | Must show |
|---|---|
| **CI-K1** | Tenant A loading B's id, an unknown id and a wrong kind get the same error. No tenant set: no rows |
| **CI-K2** | A value or wrap copied to another tenant, id, version or kind doesn't open. Two versions of one secret never share a DEK. The inbound key can't open an `ai_model_key` wrap, and the reverse |
| **CI-K3** | Effective grants equal §5. D9's two checks, each with a failing fixture: an engine imported through a wrapper package, and a key file mounted on the wrong service |
| **CI-K4** | A marker secret, entered, generated, used and failing, appears in no log, trace, metric, audit entry, export, Temporal history, API answer except the one that creates it, or `idempotency_keys` row. Includes a provider stub that repeats the key in its error, and a secret-bearing handler that skips `CompleteInTx` |
| **CI-K5** | Rotation of each pair, steps 1 to 6, while secrets are read, replaced and deleted: no request fails, and the other pair is untouched. Includes T12, T13, T15d, T16a, T17, T24 and T25 as regression cases, and a late `nava-core` replica. Killing `nava-secrets` anywhere and repeating it ends in the same state |
| **CI-K6** | Restore a backup made before a rotation: it opens with the old offline key and not with the new one |
| **CI-K7** | Deleting the owner deletes its secret, and rotating a webhook secret deletes the old `previous`. A failed write leaves nothing. There is one audit entry per audited **row** changed |
| **CI-K8** | With no or a wrong key file: the start-up behaviour and errors of §4, and no plaintext stored |
| **CI-K9** | Changing an outbound resource's scheme, host, port or adapter without a value gives 422, writes nothing, and no request reaches the new host. With a value, a run pinned to the old version still uses the old host and old secret. A redirect to another host never carries the credential |
| **CI-K10** | `status` exits with an error for each of its four findings |
| **CI-A1** | Each broken fixture fails its suite. A catalogue entry without a suite fails CI |
| **CI-A2** | Enabling, pinning or configuring for A changes nothing for B, including cached clients |
| **CI-A3** | Disabling takes effect on the next request on a second replica |
| **CI-A4** | The pre-upgrade check names the tenants that still use a removed version |

## 13. Open questions

| # | Question | Answer |
|---|---|---|
| **Q1** | Which two people hold the offline key copies? | **Open, for the owner.** Go-live waits for it; building doesn't |
| **Q2** | Platform audit entry for a rotation? | Closed: no. `status` checks the result (§4, K6) |
| **Q3** | A separate unlocking service from the start? | Closed: no, given two key pairs (D3) and D9's checks |
| **Q4** | Two tables, foreign key on `version`, audit exemption? | Closed: no objection |
| **Q5** | Encryption suite, time to open? | Closed: suite confirmed, and the time can't change the design |

**Suggested order for the plan:** the secret store and `nava-secrets` first, then the registry with the webhook port, then S34. Credentialed S37 needs only the store and the outbound pair.

## Competitive Gate (ADR-008)

**Result:** N/A at this stage. This is groundwork for S34 and S37, whose ADRs carry their own gate. The ADR will state it in the template's form.

## 14. Response, round 1

**Blocking: all seven accepted.**

| Item | Resolution | Where |
|---|---|---|
| **Technical Architect B1:** a late replica leaves a secret nobody can open | One guarded `DELETE` per secret with `n.kek_id = $target`. The old private half is removed only at 0 old wraps. Added: replicas report their key before step 4, and a second `status` a day later | §4 steps 3, 5 to 7; T13, T15f; CI-K5 |
| **Security B1:** one private key opens everything | Two key pairs, chosen by `kind`. Each rotates on its own, and `status` flags a wrong pair. Added: the database roles also see only their own pair's wraps | D3, §4, §5; T22, T26; CI-K2 |
| **Security B2:** D9 is only stated | `Opener` in its own package, a `go list -deps` test, a key-mount test, and a definition of tenant code | D9; CI-K3 |
| **Security B3:** the idempotency fallback stores the real response | Routes are registered from marked API fields, and the fallback stores no body | D7; CI-K4 |
| **Security B4:** a stored key can be sent to a new address | A changed destination needs a new value. Added: it becomes a **new** secret, so a run pinned to the old address never sends the new key there | D4, D5; CI-K9 |
| **Postgres B1:** rotation and `Replace` can deadlock | All four rules adopted, for `Delete` too. This replaces the Technical Architect's R4 | §3 locking rules; T15b, T15e, T16b, T17b |
| **Postgres B2:** `nava_rekey` can't see kinds or missing wraps | Four-column read and a fourth policy | §4, §5; T22 |

> **For Security's re-check:** round 1 confirmed that `nava_rekey` can't read `tenant_secret` at all. **That is no longer true.** It now reads `tenant_id`, `id`, `kind` and `version` for all tenants, so it can see which tenant has how many secrets of which kind. It still can't read `ciphertext` (T22).

**Found while rerunning:** two drops in opposite directions at the same time delete every wrap of a secret (T25). `nava-secrets` now takes a one-run lock (T25b).

**Non-blocking**

| Item | Answer |
|---|---|
| Technical Architect R1 (isolation level) | Accepted, for `Delete` too; read in the locking statement instead of cached |
| R2 (version read under the lock) | Accepted, §3 |
| R3 (rekey conflicts) | Accepted: `ON CONFLICT DO NOTHING`, and `23503` means skip |
| R4 (one secret per transaction) | Accepted, extended by Postgres B1 |
| N1 (cache connections, not credentials) | Accepted, D6 |
| N2 (provider errors) | Accepted, but the provider's text isn't logged either: we can't reliably redact a partly repeated key |
| N3 (`Value` encoding fails, `Expose`) | Accepted, D6 |
| N4 (pin at call time) | Accepted, D14 |
| N5 (suite in `kek_id`) | Accepted, §4 |
| N6 (first pin) | Accepted, D13 |
| Two slots in one `Load`; budget line; DEK test | Accepted: §3, §9, CI-K2 |
| Security N1 (`status` instead of audit) | Accepted, §4, K6 |
| N2 (drop guard, cancelled move) | Accepted, §4, §7 |
| N3 (expected `kek_id` typed in) | Accepted, §7 |
| N4 (separate hash key, no fallback) | Accepted, D7 |
| N5 (reason against a separate service) | Accepted, §10, K1 |
| ADR-022 order, state clause, revoke notice, destroying old copies | Accepted, §4, §5, §7 |
| Postgres N1 (drop the index) | Accepted, §5 |
| N2 (reason for the exemption) | Accepted, §5 |
| N3 (one entry per audited row) | Accepted, CI-K7 |
| N4 (old `previous` secret) | Accepted, D5 |
| N5 (`UNIQUE` on owner columns) | Accepted for single-row owners. **Rejected for AI model configurations:** their versions share one secret on purpose (D5) |
| N6 (`NOT VALID`, then validate) | Accepted, §5 |
