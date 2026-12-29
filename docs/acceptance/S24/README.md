# S24 acceptance kit: a host backend reads and writes as its own integration principal (TICK-804)

> **Superseded by ADR-007-A3; replaced by S91.** Since TICK-1898 no operator can register an integration account and the existing ones are retired, so this kit no longer runs and `make acceptance-s24` and the Bruno folder `S24` are gone. The rest of this page and `evidence/` are the record of the run on 2026-12-05.

Kit task TICK-824 (PLAN-008 P8-19). Design: ADR-007 D4 (machine-to-machine sign-in) and D13 (the one-time secret). The test list is RFC-017 §8 (CI-E5 for isolation). Story branch: `TICK-804/integration-principal`.

**Status (2026-12-05): S24 PASSES on a fresh stack: all 5 criteria.** Fresh stack `nava-s24`, 20:58Z to 21:09Z (631 s, images built from scratch), from `d3dd5d26`, which is `TICK-804/integration-principal` after `main` was merged into it (PR #1122). Bruno S24: 35/35 requests, 88/88 tests. Every database check in `run-kit.sh` passed, including the Kit B checks (no `embedding_client` row and no audit row via kit-backend in Kit B). Evidence: `evidence/` (`result.txt`, `build.txt`, `timings.txt`, one JSON file per request). The evidence holds no credential: no token, and not kit-backend's secret (`run-kit.sh` fails if the secret appears in it). The image tag reads `-dirty` only because `evidence/` was cleared during the run.

The previous run on `e51bd5ec` (the story branch before the `main` merge, plus the kit) also passed: 35/35 requests, 88/88 tests.

An earlier run on its own fresh stack (`ac6b47e1`) passed every criterion too. It failed 6 kit assertions: S24.20, S24.24 and S24.28 expected an `instance` member on the record 404. That 404 is the platform's single 404 body, which has no `instance` (D-8-16, as S23.7 asserts). The kit was wrong, not the product, and it was fixed in `e51bd5ec`.

## What you can now do

- As the operator, register a host app's server for one tenant. You get its secret once.
- The server signs in on its own, with no user present. Once the tenant admin switches it on, it lists and creates tickets in that tenant under its own name and groups.
- It sees only what its groups may see. A hidden field stays hidden from it. Switching it off works on its next call.
- The audit log names the server's own account and the app it came through, never a person's.

## Try it (about 15 minutes, most of it one image build)

From the repository root, on the story branch, Docker running, Git Bash or any POSIX shell, Node.js 22 and Go:

```sh
sh docs/acceptance/S24/tools/run-kit.sh     # or: make acceptance-s24
```

`run-kit.sh` deletes the stack's volumes (`docker compose down -v`), then:

1. starts a fresh stack from this checkout (`scripts/acceptance/fresh-stack.sh`) and opens the operator tunnel;
2. runs the kit fixture `scripts/acceptance/embedding-tenants.sh`, which onboards **Kit A** and **Kit B**;
3. creates the Keycloak group `/t/<Kit A>/s24-integration` (`tools/kit.mjs group`) and syncs it once;
4. registers `kit-backend` as the operator (`tools/kit.mjs register`, `POST /api/v1/operator/embedding-clients`, `kind: integration`, `tenant_id` Kit A, `groups` that group). The 201 carries the one-time `client_secret` with `Cache-Control: no-store`. The secret goes only to a git-ignored file, which is deleted when the run ends. `register.json` shows `"(redacted)"`. The script then checks there is exactly one `platform_audit_log` row (`create`, `kit-backend`, `operator:<sub>`, `tenant_id` = Kit A), read as `nava_onboard`, and that neither kit tenant's `audit_log` got a new row;
5. runs one directory sync cycle. The service account becomes a principal of kind `integration` in Kit A, with `federated_links = []` and no email;
6. runs Bruno folder **S24 integration principal** (`docs/acceptance/guide/bruno/S24/`);
7. reads the database: kit-backend's audit rows, both tenants' `embedding_client` rows, and still one `platform_audit_log` row.

You should see `s24: PASS`. The folder runs once per fresh stack, because the first PUT creates Kit A's row without `If-Match`.

The seeded `tenant-a` and `tenant-b` are not used. The operator route finds a tenant's organization by the alias `t-<tenant_id>`, and the seeded organizations are named `tenant-a` and `tenant-b`, so registering for them answers 400 `/tenant_id unknown`.

| Story user | Kit user | What they do here |
|---|---|---|
| operator | `operator@nava.test` (client `nava-operator-cli` in realm `nava-operators`, password and one-time code) | registers `kit-backend` |
| tenant A admin | `admin@kit-a.test` (brokered by `kit-idp-a`, PKCE through `nava-web`) | enables and disables `kit-backend`; publishes its access policy and mask; creates the AC3 records; reads the audit log |
| host backend | `kit-backend`, `client_credentials` | everything AC1–AC5 ask of it, with no user present |
| tenant B admin | `admin@kit-b.test` | creates a Kit B record; tries to see `kit-backend` and its record |

The fixture prints the dev-stack passwords (`dev-only-kit-a`, `dev-only-kit-b`). The PKCE helper is `lib/s23.js`, shared with S23. `lib/s24.js` (source `docs/acceptance/guide/build/kits_s24.py`) gets kit-backend's tokens. It reads the secret from the run's file into a runtime variable for each token request only, and clears it afterwards. The evidence leaves out every token request.

## Acceptance criteria

| # | Criterion | Steps | Result |
|---|---|---|---|
| 1 | `POST /api/v1/operator/embedding-clients` with `kind: integration` for tenant A answers 201. The `client_credentials` token lists exactly one organization. `GET /api/v1/me` answers with a principal of kind `integration` in tenant A. | run-kit steps 4–5; S24.2, S24.7, S24.12. Opt-in: S24.8–S24.11, S24.12, S24.29–S24.31 | ✅ First call: 201 with `client_secret`, `Cache-Control: no-store`, `tenant_id` Kit A (`register.json`). One `platform_audit_log` row naming Kit A; Kit A and Kit B `audit_log` stayed at 4 → 4 (`platform-audit.txt`). S24.2 (replay): 201, no `client_secret`, a `secret_note`, `no-store`, and still one platform row afterwards. S24.7: `azp` kit-backend, no refresh token, `organization` = exactly `[t-<Kit A>]`. S24.12: `/me` 200, tenant Kit A, `user_id` `01a24778-8ab3-…`, group `/s24-integration`, `idp_alias` empty. `principal.txt`: that id is `kind = integration`, links `[]`, no email, live, and the only integration principal (none outside Kit A). |
| 1 (opt-in) | Before the tenant admin's `PUT /api/v1/embedding-clients/kit-backend` with `allowed_origins = []`, a call answers 403 `client_not_enabled`. After it, 200. After `state = disabled`, 403 again. | S24.8–S24.12, S24.29–S24.31 | ✅ S24.8 `/me` 403 `client_not_enabled`; S24.9 incident list 403 `client_not_enabled`. S24.10: the admin's GET is 404 (registration created no tenant row). S24.11: PUT `{enabled, []}` → 200, version 1, `W/"1"`. S24.12: `/me` 200. S24.29: disabled, version 2. S24.30: **the token issued before the disable** → 403 `client_not_enabled` on its next use. S24.31: a new token → 403 `client_not_enabled`. |
| 2 | With `kit-backend` enabled in A, it lists and creates incidents in A. The audit entry's actor is the integration principal and `via_client_id = kit-backend`. | S24.15–S24.17; run-kit step 7 | ✅ S24.15: list 200. S24.16: create 201 (INC0000001). S24.17: the admin's audit read shows the `create` entry with `actor_principal_id` = the integration principal. `db-after.txt`: Kit A has 1 `record/create` row with `via_client_id = kit-backend` and the integration principal as actor; no entry by that principal lacks `via_client_id`; Kit B has 0 rows via kit-backend. |
| 3 | It cannot see a record its groups have no access to (404, same as any principal), and a masked field comes back masked. | S24.13–S24.14, S24.18–S24.23 | ✅ S24.14: the admin publishes policy `s24_integration` (members of `/s24-integration` read and write incidents assigned to one of their groups) and masks `description` to `/admins`. The existing policies are kept. S24.20: the admins' incident → 404 `not_found`, the one 404 body. S24.21: its group's incident → 200, `description` left out. S24.22: the list has its own and its group's incident, not the admins', and no `description`. S24.23 (control): the admin sees the `description`. |
| 4 | Every cross-tenant path in the isolation registry refuses it. Adding the same service account to a second organization makes its next token answer 401. | S24.24–S24.28, S24.32–S24.35; CI-E5 | ✅ S24.24: Kit B's incident with kit-backend's token → 404. S24.25: asking Keycloak for `organization:t-<Kit B>` gives a token with **no** `organization` claim; S24.26: `/me` with it → 401 `tenant_unresolved`, and Kit B is never named. S24.27: Kit B's admin → GET kit-backend 404. S24.28: Kit B's admin → kit-backend's record 404. S24.32: a Keycloak admin adds the service account to Kit B's organization (201). S24.33: the next token has no `organization` claim. S24.34: `/me` → 401 `tenant_unresolved`. S24.35: the membership is removed (204). Every registry path is covered in CI by `internal/tenancy/isolation/ci_e5_integration_principal_isolation_test.go` (TICK-823, PR #1116: `isolation`, `integration` and `stack` green). The kit samples it on the real stack. |
| 5 | Disabling `kit-backend` in A takes effect on the next request (403 `client_not_enabled`). | S24.29–S24.31 | ✅ See the opt-in row. The token issued while it was enabled is refused on its very next request; `db-after.txt` shows Kit A's row `disabled`, version 2. |

**Isolation check.** Kit B never sees kit-backend: its GET is 404 and the body names nothing of Kit A (S24.27). It cannot read the record kit-backend wrote in Kit A (S24.28). Kit B has no `embedding_client` row and no audit row via kit-backend (`db-after.txt`). kit-backend cannot read Kit B's record (S24.24). It cannot get a token that names Kit B (S24.25), and a token without one organization resolves to no tenant (S24.26, S24.34). The adversarial suite over every registered path, including forged headers and tenant B's opt-in to the same client id, is CI-E5 (TICK-823). The kit does not repeat it.

## Not included

- **The directory-sync side of a second organization.** On the next sync the service account's principal is tombstoned (and revived when it is back to one). TICK-821's `TestIntegrationPrincipalSync` proves this against the compose Keycloak. The kit removes the second membership before any sync runs, so `principal.txt` still shows the principal live after the run.
- **Secret rotation, and retiring or renaming an integration client.** The API description documents them as operator runbook steps. No route does them in S24.
- **Browser host apps.** They are S23's kit.

## Known limits

- **Spec drift (minor): `/me` has no `kind` member.** AC1 says `/me` "answers with a principal of kind `integration`". The `Me` schema has no `kind`, so the kit shows the `/me` `user_id` and reads `principals.kind = integration` for that id from the database. The behaviour is right; only the API cannot show it. Whether `Me` should expose `kind` is the Solution Architect's call.
- **`via_client_id` is not in the audit read API** (decision 2026-12-04, TICK-817), so `run-kit.sh` checks it in `audit_log`.
- **Runs once per fresh stack.** A second run on the same stack fails at S24.11, because the row exists and the PUT needs `If-Match`.
- **The principal appears after a directory sync cycle**, not right away (documented on the route). `run-kit.sh` runs `nava-groupsync --once` after the registration. On a stack left to itself that takes up to `NAVA_GROUPSYNC_INTERVAL` (5 min).
- **Docker on Windows:** run from Git Bash. The scripts set `MSYS_NO_PATHCONV` (TICK-623).
