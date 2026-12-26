<!-- Archived from TICK-1325 comment 01a2ac5d-01c4-7969-bb58-98ecda07cfce, 2026-12-25T08:41:46Z. Mention links are shown as plain names. -->

## Critique, round 1 (Security & Multi-Tenancy): RFC-049 rev 0

**VERDICT: CHANGES.** I found no way for tenant A to reach tenant B's secret. Four items block, and each is a small text change.

- **Q3 / K1: acceptable without a separate unlocking service**, if B1 and B2 are fixed.
- **Q2: no**, rotation does not need the platform audit log. N1 asks for a cheaper check instead.

**Basis:** RFC, the author's spike code and output, and ADR-004-A3, 011, 012, 021 and 022, plus the idempotency and worker code on `main`. I did not rerun the spike, and there is no store code yet to write a failing test against. Each blocking item therefore names the acceptance test to add. Nothing here is exploitable today.

### Blocking

**B1 · One private key opens every kind of secret, and the internet-facing service holds it (K1, D3). Severity: Medium.**
- **Attack:** someone takes over `nava-inbound`, which parses hostile request bodies, and copies its key file. Its database role hides AI keys, but the key does not. With any stolen backup, they can open every tenant's AI model keys. `nava_inbound` can also read the wraps of all kinds (§5). So K1's sentence that the database role "limits it to webhook secrets" is true only for live database access.
- **Fix:** two key pairs, `inbound` and `outbound`. `Sealer` picks the public half from the secret's `kind`. This needs no schema change, because `kek_id` already tells them apart.

| Process | Private half it needs |
|---|---|
| `nava-inbound` | `inbound` only |
| `nava-worker` | `outbound` only, and none until credentialed S37 ships. S34 doesn't need it there |
| `nava-secrets` | The pair being rotated, only while it runs |
| `nava-core`, relay, purge, onboarding, offboarding, portal, group sync | None |

- **Test:** the `inbound` key can't open an `ai_model_key` wrap, and the reverse.

**B2 · D9 is only stated, and the lint in D3 can be bypassed. Severity: Medium now, Critical once a sandbox exists.**
- **Scenario:** TICK-705 is testing script engines, and one pass criterion is "no worker OOM", so it assumes the engine runs inside the worker. A later PR imports that engine through a helper package. `depguard` sees direct imports only, as `.golangci.yml` says itself, so CI stays green. One sandbox escape then exposes every tenant's outbound secrets.
- **Fix:** yes, it can be enforced by a check:
  1. Put `Opener` in its own package, `internal/secret/open`. In one shared package, the import graph can't tell `Sealer` from `Opener`.
  2. A CI test runs `go list -deps` on every `cmd/*`. Only the three named commands may contain `secret/open`. No command may contain both it and a script engine or the sandbox package. Any new engine must be added to that list by TICK-705 or TICK-706.
  3. A deployment test asserts that only those services mount a private key file. The sandbox runs in its own container with no key mount, because a child process of the worker could read the file.
  4. Define "tenant code": anything run by a general-purpose engine (JavaScript, WASM, a plugin). Workflow definitions and JSON Schemas read by our own bounded interpreter don't count. Otherwise D9 forbids today's worker.
- **Test:** a failing fixture that imports an engine through a wrapper package.

**B3 · D7 fails open. Severity: Medium.**
- **What the code does:** `CompleteInTx` can store a different body from the one sent, so D7(a) is possible. But if a handler doesn't call it, the middleware's fallback stores the **real** response, with only a warning (`idempotency.go:451-497`). One forgotten call puts a generated webhook secret in clear text in `idempotency_keys` for 24 hours, and in every backup taken meanwhile.
- **The cited precedent doesn't cover this:** `operator_integration.go` is an operator route, and the middleware doesn't wrap those (`idempotency.go`, comment on `Handler`).
- **Fix:** register such routes as secret-bearing. For them the middleware uses the HMAC hash, and its fallback stores the status with no body. Mark secret fields in the OpenAPI file, and fail CI if a route with one isn't registered.
- **Test:** a secret-bearing handler that skips `CompleteInTx` leaves no marker secret in the table.

**B4 · A stored credential can be sent to a new address (D4). Severity: Medium, inside one tenant.**
- **Attack:** an admin of tenant A, or someone with their session, changes the AI model's URL to a server they control and leaves the credential untouched. The next AI run delivers the customer's key to them. The egress guard allows it, because the address is public. That breaks "never sees it again".
- **Fix:** add to D4: a credential belongs to its destination. If the scheme, host, port or adapter changes, the same request must carry a new value; otherwise it gets 422 and writes nothing. This binds S37 and TICK-704. Outbound calls must also not carry the credential across a redirect to another host.
- **Test:** changing the host without a value gives 422, and no request reaches the new host.

### Non-blocking

| # | Finding | Change |
|---|---|---|
| **N1 · Q2** | An insider who holds the private half can unwrap keys with their own program, so an audit entry written by `nava-secrets` proves only honest runs. It would also add `nava_rekey` as a writer to a table pinned by ADR-004-A3 | Keep K6. `nava-secrets status` takes the expected `kek_id`s and exits non-zero on any other, which also catches a wrap added for an outsider's key. Keep the command's log for at least a year. **Trigger:** an auditor or customer asks for rotation evidence |
| **N2 · extends the Technical Architect's B1** | The proposed `--drop` guard accepts any other wrap (`n.kek_id <> $old`). After a cancelled pod move, that other wrap may be one only the **other pod** can open. The drop then leaves a secret this pod can't open | Use `n.kek_id = $target`. Cancelling a move must delete the new pod's wraps |
| **N3 · ADR-021** | `rekey --to` trusts whatever public file it is given. A swapped file gives an outsider openable wraps for that tenant | The operator types the expected `kek_id`, read from the new pod, and the command refuses a mismatch |
| **N4 · D7(b)** | One pepper would serve two purposes | Derive a separate key for request hashes. If the pepper is missing, refuse the write; never fall back to SHA-256 |
| **N5 · why not a separate service** | A taken-over worker could ask that service to open any tenant's secret, so it would stop copying of the key but not reading | Record this under K1. Keep the RFC's trigger |

### Secret destruction

- **ADR-022, confirmed.** Deleting owners first, then wraps, then secrets matches the foreign keys. ADR-022 D9 step 4 says the opposite (secrets first), which the foreign key would refuse, so that amendment is required. If a rekey adds a wrap mid-delete, the delete batch fails and its repeat succeeds.
- **Limit to state:** deletion is complete only when the last backup expires, because the live key still opens older backups. Add "revoke these credentials at the provider", with counts per kind, to the deletion report. §4 step 6 should also say the old offline copies are **destroyed** at that point, not only kept until then.
- **`nava_offboard`:** its policies on both tables need ADR-022 D14's state clause. §5 lists only the grants.
- **ADR-021, confirmed with N2 and N3.** The move job never holds a private half, and the old copy goes through the same delete.

### Confirmed

- Foreign, unknown and wrong-kind ids look identical, and a tenant can't reference another's secret (spike T3, T6).
- `nava_app` can't read the encrypted columns, and `nava_rekey` can't read `tenant_secret` (T2, T8).
- The tenant comes only from the transaction. Values and wraps are bound to tenant, id and version.

**Would change my mind:** on B1, a reason `nava-inbound` must open outbound kinds; on B3, a middleware path I missed that stops the fallback for these routes.

RESULT: DONE
VERDICT: CHANGES
