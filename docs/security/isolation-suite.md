# Tenant isolation suite (T11, CI-2)

`make isolation` answers one question on every PR: can a caller with tenant A's context, or no tenant context, reach a row of tenant B? Code: `internal/tenancy/isolation`. ADR-001 Annex B CI-2; PLAN-001 T11 (TICK-67).

## What runs

A throwaway PostgreSQL gets db-roles and every migration, the same as a first `docker compose up`, with the catalogue gate on. A PgBouncer sits in front of it in transaction mode, with the real `auth_query` and one server connection per role. The suite seeds tenants A and B from `testdata/seed.sql`, then runs three checks.

1. **Generic checks, no registration.** Tenant tables come from `catalog.TenantTables`, the same fail-closed rule as CI-1: every platform-schema table that is not in `db/global-tables.yaml`. Each one is checked as every manifest role, the owner included. Each SELECT, UPDATE and DELETE the role is granted runs in these states, directly and through PgBouncer, and must reach 0 rows or fail:
   - no tenant;
   - an empty `app.tenant_id`;
   - after an earlier transaction did `SET LOCAL` of tenant A. Through PgBouncer, that earlier transaction ran on another client's session, and the suite asserts the same backend PID.

   Then, with tenant A set through `tenancy.InTenantTx`, the same statements must reach no row whose tenant key is not A.
2. **Registered paths** (`registry.go`): named SQL, HTTP and in-process cases. Each is tagged with its ADR test id and run as tenant A against tenant B's data.
   CI-9 (T12, TICK-71) adds `DB` paths (`role_paths.go`), one per system-actor bullet. Each drives the database through `Cluster` (a role's pool, and the superuser for seeding), proves a positive control first, and removes what it seeded:
   - `nava_relay` gets 42501 on `records` by name, count, join and `EXISTS`, with and without a tenant set; it still reads `outbox`.
   - `nava_purge` gets rows past and inside each window, for both tenants. It sees exactly the expired keys, gets 42501 on every data column, and `purge.Purger.Once` deletes exactly the expired rows.
   - `nava_onboard` activates a provisioning tenant P (the control). It reaches 0 rows of an active tenant (A from A, B from A, A from P), and cannot insert one.
   - `nava_onboard` binds P (the control), but cannot bind P once activated, or A or B.
   - `nava_onboard` cannot move A, or P once activated in the same transaction, back to `provisioning`.
   - `nava_backup` runs T08's `pg_hba` cases (`internal/db/hba.BackupCases`, which `db/pg_hba_test.go` runs too) on the embedded `db/pg_hba.conf`, and gets 42501 connecting to `nava` (no CONNECT, under the `pg_hba` reject). `make stack-test-hba` proves the reject on the running stack.
   T26 (TICK-82) adds the eight deprovisioning and identity-boundary cases (`boundary_paths.go`, case `T26`; see [deprovisioning-identity-boundary.md](deprovisioning-identity-boundary.md)). Two new path kinds:
   - `API` paths drive the database (`Cluster`) and the real handler (`Server`: mint test-realm tokens, call `/api/v1`, ask the operator resolver) together. Cases 1 and 2 run a real `nava-groupsync` cycle between two calls with the same token. Cases 6 and 8 hold the operator boundary.
   - `Stack` paths name an `internal/identitystack` test that needs the real Keycloak (cases 3, 4, 5 and 7). They run in `make stack-test-identity`, the report lists them as `STACK`, and `TestStackPathsExist` fails when the named test is missing.
3. **Fixtures.** Each one breaks a single control and must turn a PASS line into a FAIL:
   - `NO FORCE` on `records`, which the owner line catches;
   - RLS disabled on `outbox`;
   - a fail-open policy;
   - a session-wide `SET` through PgBouncer.

   CI-9 has its own fixtures (`TestCI9FixturesMakePathsFail`). Each widens one role's grant or policy and must turn its path from PASS to FAIL: a `records` column granted to the relay; a data column granted to purge; a purge SELECT policy that stops testing expiry; a purge DELETE policy that matches nothing; `tenants_activate` without its state test, or with any target state; `binding_onboard` open to any tenant; CONNECT granted to `nava_backup`. `internal/db/hba`'s unit test edits `pg_hba.conf` five ways, and each edit must fail the `nava_backup` cases.

The report goes to `isolation-report.md`, which CI keeps as the `isolation-report` artifact. It has one line per role × table, grouped by ADR test id, with each id's coverage note, so CI-8 shows as partial (CI-10 is full since P3-42). CI-9 lists its fixtures under its paths.

```mermaid
sequenceDiagram
    participant A as Client (tenant A's token)
    participant B as PgBouncer (transaction mode)
    participant P as PostgreSQL (RLS + FORCE)
    A->>B: tx1: SET LOCAL app.tenant_id = A, COMMIT
    Note over B: server connection returned to the pool
    A->>B: tx2 (another client, same role): SELECT * FROM records
    B->>P: same backend PID as tx1
    P-->>A: 0 rows (the setting ended with tx1)
    Note over A,P: a session-wide SET here is the "pool bleed" fixture: rows come back and the suite fails
```

## Fail-closed rules

- A tenant table with no seed rows for both tenants fails, because 0 rows from an empty table proves nothing. A migration that adds a tenant table also adds its rows to `seed.sql`.
- A role that may touch rows of a table but cannot read its tenant key fails, because "other tenants' rows" cannot be expressed for it.
- Cross-tenant reach is accepted only through `Exemptions()`, and only for an allow-listed policy whose `USING` is `true`, or `retired_at IS NULL` for `portal_address_lookup` alone (`TestExemptionsAreAllowListed`). Today those are `outbox_relay_select`, `outbox_relay_update`, `binding_lookup`, and the operator's tenant list, `tenants_list` and `email_domain_list` (ADR-016 D1), `portal_address_lookup`, which gives `nava_portal` the host and tenant of every live portal address (ADR-017 D3), `workflow_ref_purge_select`, which shows `nava_purge` every run so that it keeps a signal its run has not taken (ADR-021, TICK-1589; the columns in `db/grants.yaml` only), and the key rotation's `tenant_secret_rekey_select`, `tenant_secret_key_rekey_select` and `tenant_secret_key_rekey_delete` (ADR-023 D14): `nava_rekey` handles every tenant's wraps, and of a secret reads four columns, never the value. The other purge policies are not exempt: the seed has no expired rows, so a purge policy that stops testing expiry fails.
- HTTP paths run through the real API handler (T17): the Keycloak adapter, trusting a test realm whose organization is bound to tenant A for the run, reads bindings and principals as `nava_app` through PgBouncer. A baseline `GET /api/v1/me` must answer 200 for tenant A first, so no path can pass on a 401. A path passes only on a 200 whose body names tenant A and never tenant B. A path marked `NoRoute` (its route lands in a later task) passes only on 404 or 405.
- Pending paths use no `t.Skip`. The skip guard in `docs/delivery/review-paths.yaml` stays meaningful.

## Registering a path (later epics)

Add a `Path` to `Paths()` with `Case` set to its ADR id. SQL paths run as `Role` inside `InTenantTx(TenantA)` and are rolled back. Pick one of two expectations:

- `OwnRowsOnly`: every row's first column is tenant A.
- `Denied`: an error or 0 rows. Aim UPDATE and DELETE where an integrity error cannot hide a reached row.

Editing `registry.go` needs CTO sign-off (D-P10).

## CI-5 (T19)

Every CI-5 id is registered (`ci5_paths.go`), so the report lists all fourteen. Some run here:

- the token shapes: an `HTTPCall` with `Token` set. The runner mints it, from a second, untrusted realm for CI-5.03. It passes only on 401, and only when the resolver refuses the same token with the path's `WantErr` sentinel and `WantReason`.
- the duplicate binding: a DB path, with a fresh binding as its control.

The cases only Keycloak can show (its broker, the organization picker, its keys and ID tokens) are `Stack` paths on `TestCI5`, with `StackTarget` naming `make identity-attacks`, so `TestStackPathsExist` covers them. That suite runs the whole catalogue against the compose Keycloak and writes `ci5-report.md`; see [identity-ci5.md](identity-ci5.md).

## CI-E5: the integration principal (TICK-823)

`actors.go` lists the callers that hold a valid token for tenant A (`Actors`): tenant A's user through the first-party client, and tenant A's integration principal (ADR-007 D4), a service account with `principals.kind = 'integration'` and no federated links, through its own client. That client is registered as a browser client and enabled by tenant A: since ADR-007-A3 no integration client is active, and the gate reads the state, never the kind. Tenant B has also enabled the same client id, and tenant B holds a look-alike principal with the same Keycloak id. The integration principal's token goes through the real resolver and the real client gate, with no first-party wrapper. `ci_e5_integration_principal_isolation_test.go` has one named test per case:

| Test | What must hold |
| --- | --- |
| `TestCIE5IntegrationPrincipalRunsEveryCI2HTTPPath` | Every registered HTTP path passes for it as it must for the user. Every `/api/v1/` operation with tenant B's ids (and, on the record routes, a real shared type key with tenant B's record id) answers it with the user's status and problem code, never a 2xx write, and never with tenant B data in the body. |
| `TestCIE5IntegrationPrincipalACLAndMasks` | A record its groups cannot see is a random UUID's 404, byte for byte, on GET, history and PATCH, and the list never names it. Masked fields are absent. |
| `TestCIE5NoHeaderOrParameterActsAsAnotherPrincipal` | `X-On-Behalf-Of` and similar headers, `?actor=`, and a body or data `created_by` never change the actor. `/me`, `records.created_by` and the audit actor all stay the integration principal. |
| `TestCIE5IntegrationWritesAreAuditedAsItself` | A create and a PATCH each write one v2 audit entry whose actor is the integration principal, with `via_client_id` set to its client. |
| `TestCIE5TenantBEnablingAsClientStaysInert` | Tenant B's opt-in to the same client id does nothing for this token. It resolves to tenant A's principal only, and reads tenant A's opt-in only; tenant B's origin is refused. With tenant A's row disabled, the token gets 403 even though tenant B's row is enabled. With tenant A set, RLS alone limits a lookup by client id or Keycloak id to tenant A's row. |

The last case is the one that rests on RLS alone. The gate and resolver queries also name the tenant, so an HTTP case stays green when a single policy is opened up. Opening `embedding_client_select` (`USING (true)`) turns that case red (TICK-823 PR).

## Write-chain tripwire (TICK-326, R2)

The idempotency key is scoped to `(tenant_id, principal_id, key)` only if the middleware runs behind authentication, and it must run behind the per-tenant limit so a throttled tenant cannot fill `idempotency_keys`. `internal/server/write_chain_test.go` fails when any tenant write route (POST, PUT, PATCH or DELETE outside `/api/v1/operator/`) is not wrapped in `authn → ratelimit → idempotency`, in that order. It runs in the `unit` job (`make test`), with no containers.

- **Routes** come from the embedded `api/openapi.yaml`, the contract the generated router mounts. The operator prefix is the one `routeAuth` uses. Operator routes are out of scope: they carry no tenant and do their own idempotency (T21).
- **Probes** drive the real handler (`server.NewHandler`) and look for each middleware's own signature, so naming a layer is not enough:
  - P1, no token: 401 with `WWW-Authenticate`. The limiter is never asked, and the idempotency counter does not move.
  - P2, tenant A's token over its limit, no `Idempotency-Key`: 429 `rate_limited`. The limiter is asked for tenant A only, and the idempotency counter does not move.
  - P3, tenant A's token within its limit, no key, a malformed body: 400 `validation_failed` on `/header/Idempotency-Key` alone, and `nava.idempotency.requests{result="rejected"}` goes up by one.
- **Fixtures** (`TestWriteChainTripwireFixtures`) put the real auth, ratelimit and idempotency middleware around one write route. The correct chain must pass. Each of these must fail: idempotency missing; idempotency before ratelimit; idempotency outside authn; ratelimit outside authn; authn only; no middleware. `TestWriteChainTripwireIsRedOnTheRealHandler` probes today's handler as if `POST /api/v1/me` were a write route, and P3 must fail.
- **Contract for later work:** any task that adds a tenant write route keeps this test green. Mount idempotency in `newTripwireHandler` with the same option `cmd/nava-core` uses, built on the handler's `MeterProvider`.

```mermaid
sequenceDiagram
    participant A as Client (tenant A's token)
    participant N as authn
    participant L as ratelimit
    participant I as idempotency
    participant H as handler
    A->>N: POST /api/v1/... (no token)
    N-->>A: 401, nothing inside runs (P1)
    A->>N: POST with token A, over the limit
    N->>L: principal = tenant A
    L-->>A: 429, no idempotency row (P2)
    A->>N: POST with token A, no Idempotency-Key
    N->>L: tenant A
    L->>I: allowed
    I-->>A: 400 /header/Idempotency-Key, handler never runs (P3)
    Note over I,H: with idempotency missing, the validator or the handler answers P3 and the tripwire fails
```

## Not covered here (owner)

- Byte-identical 404 and `If-Match` 412: CI-8 rest, TICK-87. The masked-field filter (CI-8 (d)) and the S10 ACL and mask attacks are registered here since P3-37: see [s10-acl-attacks.md](s10-acl-attacks.md).
- S30 format-2 access documents (TICK-943): the attacks run as integration tests of `internal/server` and as the `legacyACLInsert` checks of this package; see [s30-composable-access-rules.md](s30-composable-access-rules.md).
- Write cascades: CI-10, TICK-88.
- Generic INSERT probes. `WITH CHECK` is covered by the registered insert paths for every table a runtime role may insert into.
